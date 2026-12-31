package audit

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/eolapi"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ---- audit.kube.eol ----
//
// The other four kube.* audits grade configuration; this one grades age. A
// cluster runs a control plane at some version, kubelets at some version,
// and a few hundred containers each pulled from an image whose tag says
// which release of which product it is — and every one of those has an
// end-of-life date on endoflife.date, the same public API the eol built-in
// reads. The question a platform team gets at every review, "is anything
// we run out of support", is otherwise answered by somebody pasting image
// tags into a browser one at a time, which is why it gets asked yearly
// rather than weekly.
//
// What it reads is two `kubectl get` calls and `kubectl version`, the same
// shell-out as its siblings (kubectl.go), plus one request to endoflife.date
// per distinct product found — never per pod: a hundred postgres pods at
// one tag are one lookup and one row. Recognising an image is deliberately
// no cleverer than the catalogue: the image's name (postgres, redis, nginx)
// is looked up among the products' own names and aliases — after the
// operator's `images` setting and a short built-in table have said which
// pieces of a product are that product (kubeeolimages.go) — and an image
// that is not there is not graded rather than guessed at. The
// tag is read as a release the way a person reads it — 15.4 is cycle 15,
// 1.35.3 is cycle 1.35, bookworm is the cycle codenamed Bookworm — and a
// tag that names no cycle, or no tag at all, is not graded either.
//
// An image that is not graded is not silent: it is counted in the overall line
// and listed with a reason on the detail page (kubeeolcoverage.go).

var (
	grpKubeEOLCluster = findings.Group{ID: "cluster", Title: "cluster"}
	grpKubeEOLImages  = findings.Group{ID: "images", Title: "images"}
	kubeGroupOrder5   = []findings.Group{grpKubeEOLCluster, grpKubeEOLImages}
)

// maxEOLProducts bounds the lookups one call makes. endoflife.date has no
// batch endpoint, so every distinct product in the cluster is one request;
// the eol built-in's watchlist stops at twenty for the same reason. A
// cluster runs a handful of distinct tracked products in practice, so
// thirty is room rather than a limit anybody meets — and one that does is
// graded on the first thirty, the images of the rest listed as not graded,
// instead of a call that runs for a minute.
const maxEOLProducts = 30

// defaultEOLWarnWithin is the eol built-in's own window, for the same reason
// it is wider than cert.expiry's: a major-version upgrade is not something
// anybody does in an afternoon.
const defaultEOLWarnWithin = "90d"

func warnWithinField() plugin.Field {
	return plugin.Field{Name: "warn-within", Type: plugin.Duration, Config: "warn-within",
		Default: defaultEOLWarnWithin, Min: "1d", Max: "730d",
		Help: "warn about a release whose end of life is within this long, such as 90d"}
}

// imagesField is the operator's mapping of images to products, Local so no
// caller supplies one: it picks which page of a fixed host is asked about, and
// that choice is policy. See kubeeolimages.go for the grammar.
func imagesField() plugin.Field {
	return plugin.Field{Name: "images", Type: plugin.StringSlice, Config: "images", Local: true,
		Help: "<repository suffix>=<product>, or =- to leave an image out, repeatable — usually from `plugins: audit: images:`"}
}

type serverVersion struct {
	ServerVersion struct {
		GitVersion string `json:"gitVersion"`
	} `json:"serverVersion"`
}

type nodeVersionItem struct {
	Metadata meta `json:"metadata"`
	Status   struct {
		NodeInfo struct {
			KubeletVersion string `json:"kubeletVersion"`
		} `json:"nodeInfo"`
	} `json:"status"`
}

type imageCtn struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

type podImageItem struct {
	Metadata podMeta `json:"metadata"`
	Spec     struct {
		Containers          []imageCtn `json:"containers"`
		InitContainers      []imageCtn `json:"initContainers"`
		EphemeralContainers []imageCtn `json:"ephemeralContainers"`
	} `json:"spec"`
}

func runKubeEOL(ctx context.Context, req plugin.Request) (view.View, error) {
	return runKubeEOLAt(ctx, req, eolapi.APIBase)
}

func runKubeEOLAt(ctx context.Context, req plugin.Request, base string) (view.View, error) {
	kubeContext := req.String("context")
	// The operator's setting is read before anything else is: a line that is
	// not one is theirs to fix, and needs neither a cluster nor the network.
	rules, verr := parseImageRules(req.StringSlice("images"))
	if verr != nil {
		return nil, verr.WithInput("images")
	}
	sc, verr := scopeOf(ctx, req)
	if verr != nil {
		return nil, verr
	}
	ns := sc.ns
	r := &findings.Report{}
	sc.note(r, grpKubeEOLCluster)

	// The cluster first, the API second: kubectl failing is about this
	// machine's access and the likelier of the two, and nothing is asked of
	// endoflife.date until there is something to ask about.
	var sv serverVersion
	if verr := kubeVersionJSON(ctx, kubeContext, &sv); verr != nil {
		return nil, verr
	}
	var nodes list[nodeVersionItem]
	if ns == "" {
		if verr := kubeGetJSON(ctx, kubeContext, "", "nodes", &nodes); verr != nil {
			return nil, verr
		}
	} else {
		// The same shape as runKubeRBAC's note, for the same reason: a
		// narrowed run that silently skipped the kubelets would read as a
		// cluster whose nodes are all in support.
		r.AddUnchecked(grpKubeEOLCluster, "kubelets not examined",
			"narrowed to namespace "+ns+", so the nodes' kubelet versions were not checked — "+
				"they belong to no namespace. Run without a namespace to include them.", refUnmaintained)
	}
	var pods list[podImageItem]
	if verr := kubeGetJSON(ctx, kubeContext, ns, "pods", &pods); verr != nil {
		return nil, verr
	}

	catalogue, verr := eolapi.FetchCatalogue(ctx, eolapi.Client, base)
	if verr != nil {
		return nil, verr
	}
	index := productIndex(catalogue)
	// Checked against the catalogue before a single page is asked for, so a
	// product named wrongly costs one request and not thirty.
	images, verr := newImageMap(rules, index)
	if verr != nil {
		return nil, verr.WithInput("images")
	}
	g := &grader{ctx: ctx, base: base, within: req.Duration("warn-within"), now: time.Now(),
		index: index, images: images, fetched: map[string]*eolapi.Product{}, skipped: map[string]bool{},
		unanswered: map[string]*view.Error{}}

	if verr := g.gradeControlPlane(r, sv.ServerVersion.GitVersion); verr != nil {
		return nil, verr
	}
	if ns == "" {
		if verr := g.gradeKubelets(r, nodes.Items); verr != nil {
			return nil, verr
		}
	}
	running := collectImages(pods.Items)
	ungraded, verr := g.gradeImages(r, running, ns == "")
	if verr != nil {
		return nil, verr
	}
	extra := append(reportNotGraded(r, ungraded, len(running), ns == ""), workloadTable(running)...)

	return r.Answer(finishKube(ctx, req, r, kubeGroupOrder5, sc, extra...), "audit.kube.eol.incomplete")
}

// grader looks each product up once and grades versions against it.
type grader struct {
	ctx    context.Context
	base   string
	within time.Duration
	now    time.Time
	// index is every catalogue name and alias, lowercased, to the product
	// it names — what turns an image called postgres into postgresql.
	index map[string]string
	// images is which image is which product, where its name alone does not say.
	images imageMap
	// fetched caches one lookup per product; nil for a product the
	// catalogue lists but the API has no page for.
	fetched map[string]*eolapi.Product
	// skipped names the products past maxEOLProducts.
	skipped map[string]bool
	// unanswered is a product whose page could not be fetched, kept so the
	// second image of it is not another request to a host that just refused.
	unanswered map[string]*view.Error
}

// product is the page for one product. A nil page with no error is a product
// the catalogue lists and the API has no page for, or one past the cap
// (skipped says which). An error is that this one request failed — the caller
// decides what a failed product costs; it is not a reason to stop.
func (g *grader) product(name string) (*eolapi.Product, *view.Error) {
	if p, ok := g.fetched[name]; ok {
		return p, nil
	}
	if verr, ok := g.unanswered[name]; ok {
		return nil, verr
	}
	if len(g.fetched) >= maxEOLProducts {
		g.skipped[name] = true
		return nil, nil
	}
	p, verr := eolapi.FetchProduct(g.ctx, eolapi.Client, g.base, name)
	if verr != nil {
		if verr.Code == "eol.product.notfound" {
			g.fetched[name] = nil
			return nil, nil
		}
		g.unanswered[name] = verr
		return nil, verr
	}
	g.fetched[name] = p
	return p, nil
}

// grade is the verdict on one version of one product: a status and the
// sentence beside it, with the end-of-life date where there is one.
//
// The date is as near to the front as it can be, and the days after it: a list cuts the
// end of a sentence, and "postgresql 12 reached end of life…" beside a status of fail
// said what the status had. A supported release has words of its own, so that no row
// says EOL beside an ok once its date is off the line.
func (g *grader) grade(p *eolapi.Product, version string) (status, detail string) {
	rel, ok := cycleFor(p.Releases, version)
	if !ok {
		return findings.Info, fmt.Sprintf("%s names no release cycle of %s that endoflife.date knows (%s)",
			plugin.ListedName(version), p.Name, cycleNames(p.Releases))
	}
	label := p.Name + " " + rel.Name
	switch eolapi.Grade(rel, g.within, g.now) {
	case eolapi.Ended:
		if d, ok := eolapi.EolDate(rel); ok {
			return findings.Fail, fmt.Sprintf("%s EOL %s, %s", label, *rel.EolFrom, away(d, g.now))
		}
		return findings.Fail, label + " is past its end of life"
	case eolapi.Ending:
		d, _ := eolapi.EolDate(rel)
		// The date can be behind us while isEol is still false: the site
		// regenerates daily, and the API's own verdict is what Grade trusts.
		// Warn, as the verdict says, but not "in -3 days".
		if d.Before(g.now) {
			return findings.Warn, fmt.Sprintf("%s passed its announced end-of-life date, %s, %s; endoflife.date has not marked the cycle EOL yet",
				label, *rel.EolFrom, away(d, g.now))
		}
		return findings.Warn, fmt.Sprintf("%s EOL %s, %s", label, *rel.EolFrom, away(d, g.now))
	}
	if rel.EolFrom == nil {
		return findings.OK, label + " supported, no end-of-life date announced"
	}
	return findings.OK, label + " supported until " + *rel.EolFrom
}

func (g *grader) gradeControlPlane(r *findings.Report, gitVersion string) *view.Error {
	version := releaseOf(gitVersion)
	// A version nobody reported, or one the API has no page to grade against,
	// is a check that could not run: the control plane is the point of this
	// audit, and an Info row left the overall reading "no issues found" about
	// a support window nobody read.
	if version == "" {
		r.AddUnchecked(grpKubeEOLCluster, "control plane", "the API server reported no version to grade", refUnmaintained)
		return nil
	}
	p, verr := g.kubernetes()
	if verr != nil {
		return verr
	}
	// The API server and every kubelet report their own version string, so a
	// compromised one chooses what this row says: it is listed, not trusted.
	shown := plugin.ListedName(gitVersion)
	if p == nil {
		r.AddUnchecked(grpKubeEOLCluster, "control plane: "+shown, noKubernetesPage, refUnmaintained)
		return nil
	}
	status, detail := g.grade(p, version)
	r.AddLinked(grpKubeEOLCluster, "control plane: "+shown, status, detail, refUnmaintained, productPage(p))
	return nil
}

// noKubernetesPage is the row a version gets when the API has no page for
// kubernetes itself — which it has had since the site began, so this is a
// statement about the API being unreachable in a novel way rather than a
// case anybody expects. Said rather than skipped: a report with no control
// plane row at all reads as a control plane that was not asked about.
const noKubernetesPage = "endoflife.date has no release data for kubernetes, so this version cannot be graded"

// kubernetes is the product every cluster row grades against, looked up
// ahead of the cap: the images are numerous and optional, the control plane
// is one and the point.
func (g *grader) kubernetes() (*eolapi.Product, *view.Error) {
	if p, ok := g.fetched["kubernetes"]; ok {
		return p, nil
	}
	p, verr := eolapi.FetchProduct(g.ctx, eolapi.Client, g.base, "kubernetes")
	if verr != nil {
		if verr.Code == "eol.product.notfound" {
			g.fetched["kubernetes"] = nil
			return nil, nil
		}
		return nil, verr
	}
	g.fetched["kubernetes"] = p
	return p, nil
}

// gradeKubelets groups nodes by kubelet version — a fleet at one version is
// one row, not one per node — and names the nodes beside it. How many they are
// is no part of the check, for the reason gradeImages has.
func (g *grader) gradeKubelets(r *findings.Report, nodes []nodeVersionItem) *view.Error {
	byVersion := map[string][]string{}
	for _, n := range nodes {
		v := n.Status.NodeInfo.KubeletVersion
		byVersion[v] = append(byVersion[v], n.Metadata.Name)
	}
	if len(byVersion) == 0 {
		return nil
	}
	p, verr := g.kubernetes()
	if verr != nil {
		return verr
	}
	for _, v := range slices.Sorted(maps.Keys(byVersion)) {
		names := byVersion[v]
		sort.Strings(names)
		for i, n := range names {
			names[i] = plugin.ListedName(n)
		}
		check := "kubelets at " + plugin.ListedName(v)
		switch {
		case v == "":
			r.AddUnchecked(grpKubeEOLCluster, "kubelets reporting no version", "there is nothing to grade", refUnmaintained)
		case p == nil:
			r.AddUnchecked(grpKubeEOLCluster, check, noKubernetesPage, refUnmaintained)
		default:
			status, detail := g.grade(p, releaseOf(v))
			r.AddLinked(grpKubeEOLCluster, check, status, detail, refUnmaintained, productPage(p))
		}
		r.FoundIn(strings.Join(names, ", "))
	}
	return nil
}

// imageUse is one distinct image reference and where it runs.
type imageUse struct {
	// repo is the image's identity, its repository without the registry
	// (splitImage); name is the last segment of it, the part a catalogue
	// recognises; fulls are the spellings of the repository as pods wrote them,
	// registry and mirror included, which an operator's entry may name.
	repo, name string
	fulls      []string
	tag        string
	digest     bool
	places     []*usedIn
	// status is the verdict on it, in the words of the report's Status column.
	status string
}

// collectImages folds every container of every pod — init and ephemeral
// included, since an init container's image is as much a release somebody
// runs as a main one's — into one entry per distinct repository and tag, so a
// hundred replicas of one image are one row with a count.
//
// Per repository and not per last path segment: bitnami/redis and the official
// redis are two projects with a name in common, and one row for both graded a
// fork as the product it was forked from.
func collectImages(pods []podImageItem) []*imageUse {
	byRef := map[string]*imageUse{}
	for _, p := range pods {
		workload := p.Metadata.workload()
		counted := map[*usedIn]bool{}
		for _, c := range p.everyContainer() {
			full, repo, tag, digest := splitImage(c.Image)
			if repo == "" {
				continue
			}
			key := repo + ":" + tag
			if digest {
				key += "@"
			}
			u, ok := byRef[key]
			if !ok {
				u = &imageUse{repo: repo, name: repo[strings.LastIndex(repo, "/")+1:], tag: tag, digest: digest}
				byRef[key] = u
			}
			if !slices.Contains(u.fulls, full) {
				u.fulls = append(u.fulls, full)
			}
			at := u.at(p.Metadata.Namespace, workload, imageAs(full, tag, digest))
			if !slices.Contains(at.containers, c.Name) {
				at.containers = append(at.containers, c.Name)
			}
			// Once for the pod, however many of its containers run the image.
			if !counted[at] {
				counted[at] = true
				at.pods++
			}
		}
	}
	out := make([]*imageUse, 0, len(byRef))
	for _, u := range byRef {
		sort.Strings(u.fulls)
		inorder.By(u.places, comparePlaces)
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].repo != out[j].repo {
			return out[i].repo < out[j].repo
		}
		return out[i].tag < out[j].tag
	})
	return out
}

// gradeImages adds a row for each image it can give a verdict on and returns
// the ones it cannot, each with the reason: the caller counts them in one row
// and lists them on the detail page (reportNotGraded).
//
// What is out of support comes first, and then what is about to be. In the order
// of their names, the one image of a cluster that had to be moved was the twelfth
// of thirty-five that were well.
//
// **The check is the image, and nothing of how many pods run it.** A check is
// what a finding goes by from one run to the next: a code host keeps an alert
// under it (render/sarif), and a script picks a row by it. It read
// `image redis:6.2.1 (3 pods in 2 namespaces)`, so a Deployment scaled up by
// one was a new alert, and the one somebody had dismissed came back as another.
func (g *grader) gradeImages(r *findings.Report, images []*imageUse, clusterWide bool) ([]notGraded, *view.Error) {
	type verdict struct {
		use          *imageUse
		detail, link string
	}
	var verdicts []verdict
	var ungraded []notGraded
	skip := func(u *imageUse, reason ungradedReason, next string) {
		u.status = findings.Unchecked
		if reason == reasonExcluded {
			u.status = findings.Info
		}
		ungraded = append(ungraded, notGraded{use: u, reason: reason, next: next})
	}
	for _, u := range images {
		var product string
		if rule, mapped := g.images.resolve(u); mapped {
			if rule.exclude {
				skip(u, reasonExcluded, "left out by the images setting ("+rule.text+")")
				continue
			}
			product = rule.product
		} else if name, tracked := g.index[u.name]; tracked {
			product = name
		} else {
			reason, next := g.untracked(u)
			skip(u, reason, next)
			continue
		}
		p, verr := g.product(product)
		if verr != nil {
			// One product's page failing costs the images of that product and
			// not the report; a run that was cancelled is not a page that failed.
			if g.ctx.Err() != nil {
				return nil, verr
			}
			skip(u, reasonUnanswered, verr.Message+"; run the audit again to grade it")
			continue
		}
		if p == nil {
			if g.skipped[product] {
				skip(u, reasonNotLookedUp, fmt.Sprintf("%s is past the %d products one call looks up; "+
					"narrow the audit to a namespace to reach it", product, maxEOLProducts))
			} else {
				// Listed in the catalogue with no page behind it, which is
				// the API's own inconsistency.
				skip(u, reasonNoData, "endoflife.date lists "+product+" in its catalogue but has no release data for it")
			}
			continue
		}
		switch {
		case u.digest && u.tag == "":
			skip(u, reasonDigestOnly, "a digest names bytes, not a release, so "+p.Name+
				"'s support window cannot be read from it; deploy by tag to grade it")
		case u.tag == "" || strings.EqualFold(releaseOf(u.tag), "latest"):
			skip(u, reasonFloating, "a floating tag names no release, so nothing can be said about "+p.Name+
				"'s support window; pin a version to grade it")
		default:
			version := releaseOf(u.tag)
			if _, ok := cycleFor(p.Releases, version); !ok {
				skip(u, reasonNoCycle, noCycle(p, version))
				continue
			}
			status, detail := g.grade(p, version)
			u.status = status
			verdicts = append(verdicts, verdict{u, detail, productPage(p)})
		}
	}
	inorder.By(verdicts, func(a, b verdict) int { return byStatus(a.use.status, b.use.status) })
	for _, v := range verdicts {
		r.AddLinked(grpKubeEOLImages, "image "+plugin.ListedName(imageAs(v.use.repo, v.use.tag, false)), v.use.status, v.detail,
			refUnmaintained, v.link)
		r.FoundIn(v.use.where(clusterWide))
	}
	return ungraded, nil
}

// imageRef splits a container image reference into the name people know it
// by and the version its tag claims: "ghcr.io/cloudnative-pg/postgresql:16.4-3"
// is (postgresql, 16.4-3). The registry and the path above the last segment
// say where it came from, not what it is. A digest is not a version — "@sha256:…"
// pins bytes, and the bytes' release is nobody's to read off the reference —
// so it is reported as such rather than mistaken for a tag.
func imageRef(ref string) (name, tag string, digest bool) {
	full, _, tag, digest := splitImage(ref)
	return full[strings.LastIndex(full, "/")+1:], tag, digest
}

// releaseOf reads the release out of a tag or a build version the way a
// person does: "15.4-alpine" is 15.4, "v1.35.3+k3s1" is 1.35.3, "16.4-3" is
// 16.4, "bookworm-slim" is bookworm. Everything after the first separator is
// the variant or the build, which no support window is about.
func releaseOf(tag string) string {
	v := tag
	if i := strings.IndexAny(v, "-_+"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimPrefix(v, "v")
}

// cycleFor picks the release cycle a version belongs to: the cycle whose
// name the version equals or extends — 15.4 is cycle 15, 1.35.3 is cycle
// 1.35, 24.04.2 is cycle 24.04 — with the longest name winning, so 1.35
// beats 1 for 1.35.3. Failing that, the cycle whose codename the version
// is, for debian:bookworm and its kind.
func cycleFor(releases []eolapi.Release, version string) (eolapi.Release, bool) {
	var best eolapi.Release
	found := false
	for _, rel := range releases {
		if strings.EqualFold(rel.Name, version) || strings.HasPrefix(version, rel.Name+".") {
			if !found || len(rel.Name) > len(best.Name) {
				best, found = rel, true
			}
		}
	}
	if found {
		return best, true
	}
	for _, rel := range releases {
		if rel.Codename != "" && strings.EqualFold(rel.Codename, version) {
			return rel, true
		}
	}
	return eolapi.Release{}, false
}

// productIndex maps every catalogue name and alias, lowercased, to the
// product it names. A name wins over an alias of another product: the
// catalogue lists "postgres" as an alias of postgresql, and were some other
// product ever named postgres its own page is the right answer.
func productIndex(entries []eolapi.CatalogueEntry) map[string]string {
	index := map[string]string{}
	for _, e := range entries {
		for _, a := range e.Aliases {
			if a = strings.ToLower(a); a != "" {
				if _, taken := index[a]; !taken {
					index[a] = e.Name
				}
			}
		}
	}
	for _, e := range entries {
		if n := strings.ToLower(e.Name); n != "" {
			index[n] = e.Name
		}
	}
	return index
}

func productPage(p *eolapi.Product) string { return "https://endoflife.date/" + p.Name }

func cycleNames(releases []eolapi.Release) string {
	names := make([]string, len(releases))
	for i, r := range releases {
		names[i] = r.Name
	}
	return strings.Join(names, ", ")
}

// away is how far a date of the API is from now, in the days of a calendar: "in 40 days",
// "today", "3 days ago".
//
// The calendar of UTC, where those dates are read. Counted in hours, a release that ends
// tomorrow ended "in 0 days" for the whole of the day before.
func away(date, now time.Time) string {
	days := int(date.Sub(now.UTC().Truncate(24*time.Hour)).Hours() / 24)
	switch {
	case days < 0:
		return findings.Plural(-days, "day") + " ago"
	case days > 0:
		return "in " + findings.Plural(days, "day")
	}
	return "today"
}
