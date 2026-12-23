package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/mcp"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/render/syntax"
	"github.com/this-is-tobi/rta/internal/render/theme"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The docs state two numbers that nothing generates: how many built-in plugins
// there are, and how many capabilities they carry between them. Both were
// wrong, and had been for two releases — README.md said 18 and 115 while
// docs/01-readme.md, which is the same paragraph, said 16 and 106, having
// missed `lock` and `operator` entirely. A reader comparing either against
// `rta plugin list` would have found a third answer.
//
// Nobody is going to notice this by reading. The number is in prose, it is
// plausible at any value, and the commit that makes it wrong is a commit about
// something else — which is the definition of what a drift test is for, and
// why this package already has several. The fix is not to recount by hand once
// more; it is to make the recount CI's job, so the next plugin either updates
// the sentence or fails here with the number to put in it.
func TestTheDocsCountTheBuiltInPluginsCorrectly(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("building the built-in registry: %v", err)
	}
	wantPlugins := len(reg.Plugins())
	wantCaps := len(reg.Capabilities())

	// One sentence, two numbers, repeated verbatim in the root README and the
	// docs copy of it. Matched rather than templated because these are prose
	// files a person edits, not generated ones.
	sentence := regexp.MustCompile(`\*\*(\d+) built-in plugins, (\d+) capabilities\*\*`)

	root := repoRoot(t)
	for _, rel := range []string{"README.md"} {
		body := readDoc(t, root, rel)
		m := sentence.FindStringSubmatch(body)
		if m == nil {
			t.Errorf("%s no longer states the built-in plugin and capability counts; "+
				"if the sentence moved, move this test with it", rel)
			continue
		}
		if got, _ := strconv.Atoi(m[1]); got != wantPlugins {
			t.Errorf("%s says %d built-in plugins, the registry has %d", rel, got, wantPlugins)
		}
		if got, _ := strconv.Atoi(m[2]); got != wantCaps {
			t.Errorf("%s says %d capabilities, the registry has %d", rel, got, wantCaps)
		}
	}
}

// The same sentence also names every built-in plugin, and that list drifted in
// its own way: docs/01-readme.md carried fourteen names for sixteen plugins,
// so `lock` and `operator` — the two that take a principal's access away —
// were absent from the only place a reader is told they exist. A count alone
// would not have caught it, because a wrong count and a short list are the
// same edit.
func TestTheDocsNameEveryBuiltInPlugin(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("building the built-in registry: %v", err)
	}
	root := repoRoot(t)

	for _, rel := range []string{"README.md"} {
		body := readDoc(t, root, rel)
		var missing []string
		for _, p := range reg.Plugins() {
			// The list renders as `name` · `name` · …, so the backticks are
			// what make this a list entry rather than a prose mention.
			if !strings.Contains(body, "`"+p.Name+"`") {
				missing = append(missing, p.Name)
			}
		}
		if len(missing) > 0 {
			t.Errorf("%s never names %s %s", rel,
				format.Plural(len(missing), "the built-in plugin", "the built-in plugins"),
				strings.Join(missing, ", "))
		}
	}
}

// The README names the built-in plugins and `rta plugin list` prints them, but
// no page said what `http`, `time`, `keys` or `debug` are for, or how to start
// with one: a reader of the docs alone met their names and nothing else. The
// plugins page carries a table of them, and it says what each is for in the
// plugin's own words, held here to the declaration rather than to a copy of it
// that a rewording would leave behind.
func TestThePluginsPageSaysWhatEveryBuiltInPluginIsFor(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("building the built-in registry: %v", err)
	}
	body := readDoc(t, repoRoot(t), "docs/40-plugins/10-plugins.md")
	for _, p := range reg.Plugins() {
		if !strings.Contains(body, "| `"+p.Name+"` | "+p.Summary+" | `rta "+p.Name+" ") {
			t.Errorf("docs/40-plugins/10-plugins.md has no row for the built-in plugin %s saying %q and giving a first command", p.Name, p.Summary)
		}
	}
}

// The whole-store backups the first-party plugins declare, listed by hand now
// that their source lives in rta-plugins and cannot be read from this tree.
// The other half of the old check — that each receipt carries a `does not
// carry` row — is enforced there, by that repository's `make docs-check`. A
// plugin that ships a new <plugin>.dump or <plugin>.snapshot is added here,
// and this test then fails until the recipes table plans for it.
var wholeStoreBackups = []string{
	"etcd.snapshot",
	"mariadb.dump",
	"mysql.dump",
	"pg.dump",
	"qdrant.dump",
	"vault.snapshot",
}

func TestEveryWholeStoreBackupNamesWhatItLeavesBehind(t *testing.T) {
	root := repoRoot(t)
	body := readDoc(t, root, "docs/90-recipes/01-readme.md")
	const heading = "Know what your dump does not carry"
	_, table, ok := strings.Cut(body, heading)
	if !ok {
		t.Fatal("docs/90-recipes/01-readme.md no longer has the " + heading +
			" table; if it moved, move this test with it")
	}

	for _, capID := range wholeStoreBackups {
		if !strings.Contains(table, "`"+capID+"`") {
			t.Errorf("%s is absent from the %q table in docs/90-recipes/01-readme.md, which is "+
				"where a backup strategy gets planned", capID, heading)
		}
	}
}

// The hosting chapter says what a remote server leaves out twice over: a
// paragraph naming the capabilities, and the startup line quoted under it
// with their count. Both had drifted from HostSpecific — net.listen joined
// the hidden set and the paragraph never named it, and the quoted line kept
// a count of 28, and a "(28 total)" suffix, long after the binary printed
// neither. The commit that marks a capability HostSpecific is about that
// capability, and nothing in it sends anyone to reread this page.
//
// A bare namespace names its capabilities only when the gate hides every
// one of them, the way it hides sys, fs and git. The paragraph also says
// "the parts of `net`", and counting that as naming net.listen is exactly
// the reading that let the omission through.
func TestTheHostingChapterNamesWhatARemoteServerHides(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("building the built-in registry: %v", err)
	}
	hidden := mcp.Options{Remote: true}.RemoteBlocked(reg)
	const rel = "docs/30-boundary/65-hosting-a-server.md"
	body := readDoc(t, repoRoot(t), rel)

	m := regexp.MustCompile(`remote transport hides (\d+) capabilities`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("%s no longer quotes the startup line naming what a remote server hides; "+
			"if it moved, move this test with it", rel)
	}
	if got, _ := strconv.Atoi(m[1]); got != len(hidden) {
		t.Errorf("%s quotes a remote server hiding %d capabilities, the locality gate hides %d",
			rel, got, len(hidden))
	}

	const marker = "answer for the machine rta happens to run on"
	var paragraph string
	for _, p := range strings.Split(body, "\n\n") {
		if strings.Contains(p, marker) {
			paragraph = p
			break
		}
	}
	if paragraph == "" {
		t.Fatalf("%s no longer has the paragraph saying what %q; if it was reworded, "+
			"move this test with it", rel, marker)
	}
	isHidden := map[string]bool{}
	for _, id := range hidden {
		isHidden[id] = true
	}
	partly := map[string]bool{}
	for _, c := range reg.Capabilities() {
		if !isHidden[c.ID] {
			partly[plugin.Namespace(c.ID)] = true
		}
	}
	var unnamed []string
	for _, id := range hidden {
		if !namesCapability(paragraph, id, !partly[plugin.Namespace(id)]) {
			unnamed = append(unnamed, id)
		}
	}
	if len(unnamed) > 0 {
		t.Errorf("%s hides %s from a remote caller and never says so: name each by ID, by a "+
			"`prefix.*` that covers it, or by its plugin when every capability of that plugin is hidden",
			rel, strings.Join(unnamed, ", "))
	}
}

// A person who sets out to run rta for a team is led through the hosting page,
// the operator page and the containers page, and is told on the third that one
// shared server is the thing not to build: the reason was a link at the foot of
// the hosting page's first paragraph, and the answer to "for a team" — share the
// image and the configuration, run one instance each — was a section nobody
// had been sent to. The page that is read first for a hosted server says in its
// first paragraph that the instance is one person's, and links both the section
// that answers a team and the table of what a shared one costs.
func TestTheHostingChapterSendsATeamToItsAnswerInTheFirstParagraph(t *testing.T) {
	const rel = "docs/30-boundary/65-hosting-a-server.md"
	_, afterTitle, _ := strings.Cut(readDoc(t, repoRoot(t), rel), "\n\n")
	first, _, _ := strings.Cut(afterTitle, "\n\n")
	for _, want := range []string{
		"(./67-containers-and-images.md#a-team-share-the-configuration-not-the-process)",
		"(./67-containers-and-images.md#why-not-one-server-for-everyone)",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("%s's first paragraph does not link %s; a team that came to host a server has to be sent to what it should do instead before it configures tokens", rel, want)
		}
	}
}

// The indexes page says what install does with the plugin it fetches, and the
// sentence that was meant to say what the report shows had lost its verb: a
// paragraph about registries ended on "Capability by capability, safety class
// and grant flag, and every credential location the plugin asks for", the
// remainder of a sentence from the paragraph above it, while the report itself is
// one row of what the plugin declares and one row for each place it asks to
// read. A reader deciding whether to trust an artifact is told what to look for
// on the screen that decides it: the rows that carry what the plugin declares and
// what it asks for are named where install is described.
func TestTheIndexesPageNamesTheRowsOfTheInstallReportThatSayWhatAPluginDeclaresAndAsks(t *testing.T) {
	const rel = "docs/40-plugins/12-indexes-and-upgrades.md"
	report := installView(plugindist.Report{
		Name: "kube", Index: "ix", URL: "https://example.test/rta-plugin-kube", Version: "1.0.0",
		Digest: strings.Repeat("ab", 32), Path: "/store/kube/rta-plugin-kube",
		Declared: plugin.Plugin{
			Name: "kube", Needs: []plugin.Need{plugin.NeedKubeconfig},
			Capabilities: []plugin.Capability{{ID: "kube.pod.list", Safety: plugin.Read}},
		},
	}, false)
	rows, ok := report.(view.KeyValue)
	if !ok {
		t.Fatalf("the install report is %T, want a key/value page", report)
	}
	shown := map[string]bool{}
	for _, p := range rows.Pairs {
		shown[p.Key] = true
	}

	_, section, found := strings.Cut(readDoc(t, repoRoot(t), rel), "\n## Installing\n")
	if !found {
		t.Fatalf("%s no longer has an Installing section; if it moved, move this test with it", rel)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, row := range []string{"declares", "asks to read"} {
		if !shown[row] {
			t.Fatalf("the install report no longer has a %q row; if it was renamed, move this test and the page with it", row)
		}
		if !strings.Contains(section, "`"+row+"`") {
			t.Errorf("%s's Installing section never names the `%s` row of the install report", rel, row)
		}
	}
}

// The record page told a reader that `agent overview` keeps two kinds of
// refusal apart because only one is yours to answer, and the command prints a
// third row for everything else — a lock, a path outside the roots, a
// connection that cannot be used — which is where the refusals an operator
// can fix land. A reader who met `refused otherwise` on the screen had nothing
// on the page to look it up in. The rows are read from what the command prints
// over a record holding one refusal of each kind, so a row added to it has to be
// named where the page says what the rows are.
func TestTheRecordPageNamesEveryRefusalRowAgentOverviewPrints(t *testing.T) {
	isolate(t)
	for _, code := range []string{"core.grant.required", "core.mcp.badargs", "core.mcp.path.outside"} {
		if err := agentlog.Append(agentlog.Entry{
			At: time.Now(), Cap: "pg.query", Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: code,
		}); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("building the built-in registry: %v", err)
	}
	c, ok := reg.Capability("agent.overview")
	if !ok {
		t.Fatal("agent.overview is not registered")
	}
	answer, err := c.Run(context.Background(), plugin.NewRequest(map[string]any{}, false, false))
	if err != nil {
		t.Fatalf("agent overview: %v", err)
	}
	pairs, ok := answer.(view.KeyValue)
	if !ok {
		t.Fatalf("agent overview answers %T, want a key/value page", answer)
	}

	const rel = "docs/30-boundary/40-audit-trail.md"
	page := readDoc(t, repoRoot(t), rel)
	var refusals []string
	between := false
	for _, p := range pairs.Pairs {
		switch p.Key {
		case "waiting on you":
			between = true
		case "connected now":
			between = false
		default:
			if between {
				refusals = append(refusals, p.Key)
			}
		}
	}
	if len(refusals) != 3 {
		t.Fatalf("agent overview printed %d rows between the calls waiting and who is connected, want the three kinds of refusal: %v", len(refusals), refusals)
	}
	for _, key := range refusals {
		if !strings.Contains(page, "`"+key+"`") {
			t.Errorf("%s never names the `%s` row of agent overview", rel, key)
		}
	}
}

// namesCapability reports whether prose names id in backticks: the ID itself,
// a `prefix.*` covering it, or — when wholeNamespace says the gate takes all
// of it — the bare plugin name.
func namesCapability(prose, id string, wholeNamespace bool) bool {
	if strings.Contains(prose, "`"+id+"`") {
		return true
	}
	if wholeNamespace && strings.Contains(prose, "`"+plugin.Namespace(id)+"`") {
		return true
	}
	parts := strings.Split(id, ".")
	for i := len(parts) - 1; i >= 1; i-- {
		if strings.Contains(prose, "`"+strings.Join(parts[:i], ".")+".*`") {
			return true
		}
	}
	return false
}

// A sample quotes the built-in counts the way rta prints them, and drifted on its
// own once a test held the README's sentence and not it: the TUI chapter's search
// line, across the top of the dashboard, read 131 capabilities four capabilities
// later.
func TestTheSamplesQuoteTheRegistrysCounts(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("building the built-in registry: %v", err)
	}
	root := repoRoot(t)
	for _, sample := range []struct {
		rel, what string
		counts    *regexp.Regexp
	}{
		{"docs/20-using/20-tui.md", "the dashboard's search line",
			regexp.MustCompile(`⌕ (\d+) plugins · (\d+) capabilities`)},
	} {
		m := sample.counts.FindStringSubmatch(readDoc(t, root, sample.rel))
		if m == nil {
			t.Errorf("%s no longer quotes %s; if the sample moved, move this test with it", sample.rel, sample.what)
			continue
		}
		if got, _ := strconv.Atoi(m[1]); got != len(reg.Plugins()) {
			t.Errorf("%s quotes %s counting %d plugins, the registry has %d",
				sample.rel, sample.what, got, len(reg.Plugins()))
		}
		if got, _ := strconv.Atoi(m[2]); got != len(reg.Capabilities()) {
			t.Errorf("%s quotes %s counting %d capabilities, the registry has %d",
				sample.rel, sample.what, got, len(reg.Capabilities()))
		}
	}
}

// firstPartyNames is the first-party plugins by the README's own list of them,
// the one every other statement of which they are is held to.
func firstPartyNames(t *testing.T) []string {
	t.Helper()
	list := regexp.MustCompile("(?s)first-party plugins live in .*? as proof the contract works — (.*?) — each ")
	m := list.FindStringSubmatch(readDoc(t, repoRoot(t), "README.md"))
	if m == nil {
		t.Fatal("README.md no longer lists the first-party plugins after \"as proof the contract works\"; " +
			"if the sentence moved, move this test with it")
	}
	var names []string
	for _, quoted := range regexp.MustCompile("`[a-z0-9]+`").FindAllString(m[1], -1) {
		names = append(names, strings.Trim(quoted, "`"))
	}
	if len(names) < 2 {
		t.Fatalf("read %d first-party plugins out of %q", len(names), m[1])
	}
	return names
}

// The first-party plugins are counted in words, in four places, and the writing
// chapter's "Ten first-party plugins live in rta-plugins" outlived the twelve
// the other three pages named: the page a plugin author reads to see what has
// been built before them undercounted it by two, with a table beside the
// sentence listing all twelve. Their source lives in another repository, so
// the registry cannot be asked; the README's own list is the one every other
// statement is held to — each "<number> first-party plugins" in the docs, and
// the table of them on the plugins page, must agree with how many it names.
func TestTheDocsCountTheFirstPartyPluginsAlike(t *testing.T) {
	root := repoRoot(t)
	want := len(firstPartyNames(t))

	words := map[string]int{
		"two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9,
		"ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15,
		"sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19, "twenty": 20,
	}
	stated := regexp.MustCompile(`(?i)\b(\w+) first-party plugins\b`)
	found := 0
	for _, rel := range markdownPages(t, root) {
		for _, s := range stated.FindAllStringSubmatch(readDoc(t, root, rel), -1) {
			n, ok := words[strings.ToLower(s[1])]
			if !ok {
				continue
			}
			found++
			if n != want {
				t.Errorf("%s says %s first-party plugins, the README names %d", rel, s[1], want)
			}
		}
	}
	if found < 3 {
		t.Errorf("found %d statements of how many first-party plugins there are; has the wording changed?", found)
	}

	page := readDoc(t, root, "docs/40-plugins/10-plugins.md")
	_, table, ok := strings.Cut(page, "| Plugin | Service |")
	if !ok {
		t.Fatal("docs/40-plugins/10-plugins.md no longer has the Plugin | Service table; if it moved, move this test with it")
	}
	rows := 0
	for _, line := range strings.Split(table, "\n")[2:] {
		if !strings.HasPrefix(line, "| [`") {
			break
		}
		rows++
	}
	if rows != want {
		t.Errorf("the table on the plugins page has %d rows, the README names %d first-party plugins", rows, want)
	}
}

// pluginPages is the text of every page about plugins, the using page and the
// authoring pages together, for a check that a word is said somewhere among
// them.
func pluginPages(t *testing.T, root string) string {
	t.Helper()
	pages, err := filepath.Glob(filepath.Join(root, "docs", "40-plugins", "*.md"))
	if err != nil || len(pages) < 5 {
		t.Fatalf("found %d plugin pages (%v); want the using page and the authoring pages", len(pages), err)
	}
	var all strings.Builder
	for _, page := range pages {
		rel, _ := filepath.Rel(root, page)
		all.WriteString(readDoc(t, root, rel))
	}
	return all.String()
}

func readDoc(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return string(b)
}

// A plugin author learns what a declaration can say from the writing chapter,
// and the chapter is prose that a person keeps current by hand. Writing a
// plugin from it alone turned up four Capability fields the SDK offers and the
// chapter never names — Detailed, Prefill, Idempotent and MinWidth — so an
// author who wanted an overview page, an edit form that opens on today's
// values, or a tile that keeps its width could not find that they exist.
//
// The check is the cheap kind: every exported field of the declaration and view
// types is named, as a word, somewhere on the plugin pages. It cannot say
// the sentence is right, only that nobody added a switch to the SDK and left
// its authors to read the source to learn it.
func TestThePluginChaptersNameEveryFieldAPluginDeclares(t *testing.T) {
	root := repoRoot(t)
	pages := pluginPages(t, root)

	// An error is left out: its code, message and hint are what Errorf and
	// WithHint take, and the chapter shows them as those calls.
	for _, decl := range []any{
		plugin.Plugin{}, plugin.Capability{}, plugin.Field{}, plugin.Action{}, plugin.Toggle{},
		view.Text{}, view.Table{}, view.Column{}, view.KeyValue{}, view.Pair{}, view.Tree{}, view.Node{},
		view.Chart{}, view.Series{}, view.Sections{}, view.Section{}, view.Image{},
	} {
		typ := reflect.TypeOf(decl)
		for i := range typ.NumField() {
			name := typ.Field(i).Name
			if !typ.Field(i).IsExported() {
				continue
			}
			if !regexp.MustCompile(`\b` + name + `\b`).MatchString(pages) {
				t.Errorf("no plugin page names %s.%s; say what it does where an author using %s would look",
					typ.Name(), name, typ.Name())
			}
		}
	}
}

// An author declares the language of a text by its word, and the chapter lists the words
// that are drawn in colours: one left out is a language nobody knows they can name, and
// one the scanner has lost is a text drawn plain with nothing to say why.
func TestThePluginChapterListsEveryLanguageATextIsDrawnIn(t *testing.T) {
	page := readDoc(t, repoRoot(t), filepath.Join("docs", "40-plugins", "20-writing-a-plugin.md"))
	if want := "The words rta draws are `" + strings.Join(syntax.Words(), "`, `") + "`;"; !strings.Contains(page, want) {
		t.Errorf("the chapter does not say %q", want)
	}
}

// What an agent's calls are written into is the record, and `rta agent log`
// is how it is read; the boundary chapters were rewritten to say so after
// "ledger" had been the word in the source for as long as the feature
// existed. A word only the source uses is a word a reader cannot search for
// in the product, and two of them survived that rewrite — one in the grants
// chapter and one in the name of the alert the recipes tell an operator to
// create, which is the one string somebody copies out whole.
func TestTheDocsNameWhatAgentsCallsAreWrittenIntoTheRecord(t *testing.T) {
	root := repoRoot(t)
	ledger := regexp.MustCompile(`(?i)ledger|audit log`)
	for _, page := range markdownPages(t, root) {
		for i, line := range strings.Split(readDoc(t, root, page), "\n") {
			if ledger.MatchString(line) {
				t.Errorf("%s:%d says ledger or audit log; the docs call it the record, read with `rta agent log`", page, i+1)
			}
		}
	}
}

// The same word, from the other side: a message the binary prints is read by
// somebody who has only the docs and `rta agent log` to go on, and two of the
// operator roster's refusals and the container audit's advice still said "the
// audit trail" for what every page calls the record. Only a string a person
// can be shown is read, not a comment, and not a struct tag.
func TestNoMessageCallsTheRecordALedgerOrAnAuditTrail(t *testing.T) {
	root := repoRoot(t)
	literal := regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"`)
	word := regexp.MustCompile(`(?i)ledger|audit log|audit trail`)
	for _, dir := range []string{"cmd", "internal", "pkg", "builtin"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			for i, line := range strings.Split(string(body), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "//") || strings.Contains(line, "json:\"") {
					continue
				}
				for _, s := range literal.FindAllString(line, -1) {
					if word.MatchString(s) {
						t.Errorf("%s:%d prints %s; the product calls what an agent's calls are written into the record", rel, i+1, s)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("reading the source under %s: %v", dir, err)
		}
	}
}

// rta says "1 entry", and a count of one is singular everywhere the product
// counts — a rule that took a pass over every surface to apply. The sample
// output in the docs is typed by hand, so it is where the old spelling lives
// on: the trees chapter still showed a directory holding "1 entries" after
// the command had stopped printing it, which is the first thing a reader
// comparing the page with their terminal would notice.
//
// A word ending in -ss, -us or -is is left out of the rule because it is a
// singular that happens to end in s ("1 status", "1 process").
func TestTheDocsShowACountOfOneAsSingular(t *testing.T) {
	root := repoRoot(t)
	one := regexp.MustCompile(`(^|[^0-9.,A-Za-z/_-])1 [a-z]{3,}(ies|[^sui]s)\b`)
	for _, page := range markdownPages(t, root) {
		for i, line := range strings.Split(readDoc(t, root, page), "\n") {
			if m := one.FindString(line); m != "" {
				t.Errorf("%s:%d shows %q; a count of one is singular", page, i+1, strings.TrimSpace(m))
			}
		}
	}
}

// Three sentences on the pages a newcomer is sent to first held the most
// security guidance in the least readable form: what `audit clients --fix`
// prints for an agent's own configuration ran to a hundred and ninety words in
// one sentence, what the server tells every agent at the handshake to a hundred
// and fifty, and which hosts `audit web` refuses to seventy-odd inside a paragraph
// of five hundred. Dense is not wrong, and a reader skims it, which is the one
// thing guidance about how to stop an agent granting itself access cannot afford.
//
// Only these three are held, by the sentence and not by the page: a limit on every
// sentence of the docs would be an allowlist of everything else that is long. A
// sentence is a line of a list or a run up to the next full stop, and a command in
// backticks is one word, since it is a name to look up and not a thing to parse.
func TestTheDensestSecuritySentencesStayInPiecesAReaderCanHold(t *testing.T) {
	const limit = 60
	code := regexp.MustCompile("`[^`]*`")
	stop := regexp.MustCompile(`[.!?]\s+`)
	root := repoRoot(t)
	for _, p := range []struct{ rel, from, to string }{
		{"docs/30-boundary/10-the-boundary.md", "`rta audit clients --fix` prints those edits", "It prints and never writes"},
		{"docs/30-boundary/20-mcp.md", "What is true of every tool is said once instead", "Once a profile is configured"},
		{"docs/30-boundary/30-grants.md", "`audit web` refuses", "An internationalised name"},
	} {
		_, rest, ok := strings.Cut(readDoc(t, root, p.rel), p.from)
		if !ok {
			t.Fatalf("%s no longer holds %q; if the passage moved, move this test with it", p.rel, p.from)
		}
		passage, _, ok := strings.Cut(p.from+rest, p.to)
		if !ok {
			t.Fatalf("%s no longer has %q after %q; if the passage moved, move this test with it", p.rel, p.to, p.from)
		}
		for _, line := range strings.Split(passage, "\n") {
			for _, sentence := range stop.Split(strings.TrimPrefix(strings.TrimSpace(line), "- "), -1) {
				if n := len(strings.Fields(code.ReplaceAllString(sentence, "x"))); n > limit {
					t.Errorf("%s has a sentence of %d words (more than %d) in the passage that begins %q: %.80s…", p.rel, n, limit, p.from, sentence)
				}
			}
		}
	}
}

// The introduction gives each track a time, and a newcomer budgets a morning
// from it. Nothing computed the numbers: the six pages of the second track said
// about 45 minutes and take about an hour to read, the eight of the third said
// about an hour and take an hour and a half, and every page that grew since
// made them less true. The claim is held to the words of the pages the track
// lists, read at two hundred a minute, which is a slow pace on purpose: these
// are pages with commands to read and a table to decode on most lines.
//
// A fifth either way is allowed, since a claim is "about" something and the pages
// are edited every week; past that the test names the number to write.
func TestTheTracksOnTheIntroductionClaimTheTimeTheirPagesTakeToRead(t *testing.T) {
	const rel = "docs/01-readme.md"
	root := repoRoot(t)
	page := readDoc(t, root, rel)

	claim := regexp.MustCompile(`about (?:(\d+) minutes|an hour and a half|an hour)`)
	link := regexp.MustCompile(`(?m)^\d+\. \[[^\]]+\]\(\./([^)#]+\.md)`)
	checked := 0
	for _, track := range []struct{ name, row, heading string }{
		{"A", "| **A. Try it**", "### A. Try it"},
		{"B", "| **B. Give an agent access safely**", "### B. Give an agent access safely"},
		{"C", "| **C. Run it for a team**", "### C. Run it for a team"},
	} {
		var row string
		for _, line := range strings.Split(page, "\n") {
			if strings.HasPrefix(line, track.row) {
				row = line
			}
		}
		if row == "" {
			t.Fatalf("%s has no row for track %s; if the table moved, move this test with it", rel, track.name)
		}
		var minutes float64
		switch m := claim.FindStringSubmatch(row); {
		case m == nil:
			t.Errorf("%s: track %s says no time of the form \"about 15 minutes\" or \"about an hour\": %s", rel, track.name, row)
			continue
		case m[1] != "":
			n, _ := strconv.Atoi(m[1])
			minutes = float64(n)
		case strings.Contains(m[0], "and a half"):
			minutes = 90
		default:
			minutes = 60
		}

		_, section, _ := strings.Cut(page, track.heading)
		section, _, _ = strings.Cut(section, "\n### ")
		words := 0
		pages := link.FindAllStringSubmatch(section, -1)
		for _, m := range pages {
			words += len(strings.Fields(readDoc(t, root, filepath.Join("docs", m[1]))))
		}
		if len(pages) == 0 {
			t.Fatalf("%s lists no pages under %q; has the list moved?", rel, track.heading)
		}
		reading := float64(words) / 200
		if minutes < reading*0.8 || minutes > reading*1.2 {
			t.Errorf("%s says track %s takes about %.0f minutes, and its %d pages are %d words, which is %.0f minutes of reading at two hundred a minute",
				rel, track.name, minutes, len(pages), words, reading)
		}
		checked++
	}
	if checked != 3 {
		t.Fatalf("checked %d tracks, want 3", checked)
	}
}

// The README's table of contents is the one list of the docs a reader on
// GitHub sees, and the site builds its own sidebar from the tree: a page added
// to the tree and not to the list is on the site and invisible from the
// repository, which is how a chapter goes unread for a release.
func TestTheReadmeListsEveryDocsPage(t *testing.T) {
	root := repoRoot(t)
	readme := readDoc(t, root, "README.md")
	for _, page := range markdownPages(t, root) {
		if page == "README.md" || page == "docs/01-readme.md" {
			continue
		}
		if !strings.Contains(readme, "(./"+page+")") {
			t.Errorf("README.md's table of contents does not list %s", page)
		}
	}
}

// Prose that says "RBAC" or "SLSA" to somebody who has not met it is where a
// page stops being readable, and nobody writing the sentence can see it,
// because they know the word. So a capitalised abbreviation in the docs'
// prose is either one every working programmer knows — listed below, and
// short on purpose — or it is in the glossary, which is what the reader is
// sent to. A new one fails here with the name to add.
//
// Code spans and fenced blocks are skipped: what is typed or printed is
// quoted, not explained.
func TestTheGlossaryExplainsEveryAcronymTheDocsUse(t *testing.T) {
	root := repoRoot(t)
	known := map[string]bool{}
	for _, w := range strings.Fields(`AI API ASCII CI CPU CSV DNS ES256 GID GIF HEAD HMAC HTTP IAM ID IP JPEG JSON
		JSONL JWT KV MB OS PATH PEM PNG PS256 README RPC RPM RS256 S3 SDK SQL SSH TCP TOML UI UID URL UTF UUID VPN VS YAML`) {
		known[w] = true
	}
	glossary := readDoc(t, root, "docs/95-reference/10-glossary.md")
	span := regexp.MustCompile("`[^`\n]*`")
	link := regexp.MustCompile(`\]\([^)]*\)`)
	// An alert's marker, `> [!CAUTION]`, is markup GitHub and the site both
	// draw as a banner with a title of their own, never a word a reader meets.
	alert := regexp.MustCompile(`^>\s*\[![A-Z]+\]`)
	word := regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,6}\b`)

	used := map[string]string{}
	for _, page := range markdownPages(t, root) {
		if page == "docs/95-reference/10-glossary.md" {
			continue
		}
		fenced := false
		for i, line := range strings.Split(readDoc(t, root, page), "\n") {
			if strings.HasPrefix(line, "```") {
				fenced = !fenced
				continue
			}
			if fenced {
				continue
			}
			line = link.ReplaceAllString(span.ReplaceAllString(alert.ReplaceAllString(line, ""), ""), "]")
			for _, w := range word.FindAllString(line, -1) {
				if _, seen := used[w]; !seen {
					used[w] = page + ":" + strconv.Itoa(i+1)
				}
			}
		}
	}
	for w, where := range used {
		if known[w] || strings.Contains(glossary, "**"+w+"**") {
			continue
		}
		t.Errorf("%s uses %s, which neither the glossary explains nor the test counts as known to every reader", where, w)
	}
}

// The suite an author is told to pass can be told to look away, one capability
// and one rule at a time, with `sdktest.Skip` — and the rules it takes were
// named nowhere in the chapter, so the message that offers the way out (and
// the redaction warning that every plugin with a secret input meets first)
// sent an author to the source to learn what the word meant. The rules are
// read from the source, not listed here, so a new one fails this test until
// the chapter says what it checks.
func TestThePluginChapterNamesEveryRuleTheSuiteCanBeToldToSkip(t *testing.T) {
	root := repoRoot(t)
	chapter := readDoc(t, root, "docs/40-plugins/24-testing-and-publishing.md")
	rule := regexp.MustCompile(`(?m)^\t(Rule[A-Z]\w*) Rule = `)
	src := readDoc(t, root, "pkg/sdk/sdktest/sdktest.go")
	found := rule.FindAllStringSubmatch(src, -1)
	if len(found) < 6 {
		t.Fatalf("found %d rules in sdktest.go; has the declaration moved?", len(found))
	}
	for _, m := range found {
		if m[1] == "RuleDeclaration" {
			continue
		}
		if !strings.Contains(chapter, m[1]) {
			t.Errorf("the testing page does not name sdktest.%s, which Skip takes", m[1])
		}
	}
}

// `rta doctor`'s confinement row is quoted as a sample where it is explained,
// the plugins page, and it was once quoted on the installation page too — the
// two said different numbers of pinned directories, 15 and 9. The figure is
// per machine, which is why the page tells the reader to read their own row,
// but two samples of one row on one site that disagree read as one of them
// being stale. Every quote is held to the same number, so a sample added to
// another page has to take the first with it.
func TestTheDocsQuoteTheConfinementRowAlike(t *testing.T) {
	root := repoRoot(t)
	pinned := regexp.MustCompile(`(\d+)\s+directories\s+pinned`)
	pagesByCount := map[string][]string{}
	quotes := 0
	for _, page := range markdownPages(t, root) {
		for _, m := range pinned.FindAllStringSubmatch(readDoc(t, root, page), -1) {
			pagesByCount[m[1]] = append(pagesByCount[m[1]], page)
			quotes++
		}
	}
	if quotes < 1 {
		t.Fatal("found no quote of the confinement row's pinned directories, which the plugins page samples; " +
			"if the sample moved, move this test with it")
	}
	if len(pagesByCount) > 1 {
		t.Errorf("the docs quote the confinement row with different numbers of pinned directories: %v", pagesByCount)
	}
}

// A plugin's build is named by the first twelve characters of its digest
// everywhere rta prints one — `rta doctor`, `rta profile show`, the key a
// config block is filed under, the error that names it — and the profiles
// chapter quoted two of them at eight, `pg@685186a7` and `mysql@f5074594`,
// beside recipes that quoted the same kind of name at twelve. Somebody
// copying a key out of the chapter into their config got a block that matched
// no build.
func TestADigestTheDocsQuoteIsSpelledAtTheLengthRtaPrintsIt(t *testing.T) {
	root := repoRoot(t)
	pin := regexp.MustCompile(`\b[a-z][a-z0-9]*(?:/[a-z0-9-]+)?@([0-9a-f]{6,64})\b`)
	quoted := 0
	for _, page := range markdownPages(t, root) {
		for i, line := range strings.Split(readDoc(t, root, page), "\n") {
			for _, m := range pin.FindAllStringSubmatch(line, -1) {
				quoted++
				if len(m[1]) != 12 {
					t.Errorf("%s:%d quotes %q, a digest of %d characters; rta prints twelve", page, i+1, m[0], len(m[1]))
				}
			}
		}
	}
	if quoted < 5 {
		t.Fatalf("found %d quoted plugin digests, want the half dozen the docs hold; has the spelling moved?", quoted)
	}
}

// A backup of the secret store was a thing the docs could not be followed to:
// the reference table that names the store listed `kv.age` and `kv.recipients`,
// and the key a `--generate` store opens with, `kv.identity`, sat in the config
// directory and in the note of another row. Copying what the table named gave
// a store nothing could open, and the first anyone knew was the restore. The
// files a store keeps depend on how it is locked, so the Secrets page says which
// each lock keeps — and this makes a real store of each kind and holds those
// rows to the files it wrote, in both directions: a file the store keeps that a
// row does not name, and a file a row names that the store never makes.
func TestTheSecretsPageNamesExactlyTheFilesEachKindOfStoreKeeps(t *testing.T) {
	const rel = "docs/20-using/50-secrets.md"
	page := readDoc(t, repoRoot(t), rel)
	_, section, ok := strings.Cut(page, "## Backing up, and restoring")
	if !ok {
		t.Fatalf("%s no longer has a `Backing up, and restoring` section; if it moved, move this test with it", rel)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	named := regexp.MustCompile("`(kv\\.[a-z]+)`")
	rowOf := func(opening string) []string {
		for _, line := range strings.Split(section, "\n") {
			if strings.HasPrefix(line, opening) {
				var out []string
				for _, m := range named.FindAllStringSubmatch(line, -1) {
					out = append(out, m[1])
				}
				slices.Sort(out)
				return slices.Compact(out)
			}
		}
		t.Fatalf("%s has no table row opening %q; if the table moved, move this test with it", rel, opening)
		return nil
	}
	kept := func(dataDir, configDir string) []string {
		var out []string
		for _, dir := range []string{dataDir, configDir} {
			files, err := filepath.Glob(filepath.Join(dir, "kv.*"))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				out = append(out, filepath.Base(f))
			}
		}
		slices.Sort(out)
		return out
	}

	dataDir, configDir := isolate(t)
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse")
	writeStore(t)
	if got, want := rowOf("| A passphrase"), kept(dataDir, configDir); !slices.Equal(got, want) {
		t.Errorf("%s says a passphrase store keeps %v, and one writes %v", rel, got, want)
	}

	dataDir, configDir = isolate(t)
	for _, c := range kv.Plugin().Capabilities {
		if c.ID != "kv.init" {
			continue
		}
		if _, err := c.Run(context.Background(), plugin.NewRequest(map[string]any{"generate": true}, false, true)); err != nil {
			t.Fatalf("making a store locked to a generated key: %v", err)
		}
	}
	writeStore(t)
	if got, want := rowOf("| `kv init --generate`"), kept(dataDir, configDir); !slices.Equal(got, want) || len(want) != 3 {
		t.Errorf("%s says a store locked to a generated key keeps %v, and one writes %v", rel, got, want)
	}
}

// `theme:` is a config key like any other, and the only place a reader could
// learn its ten names was the theme editor on `t` and an error from `rta
// doctor` after a wrong one: no page said the block exists. The dashboard and
// theme page names each colour now, so a colour added to the palette fails
// here until the page does too.
func TestTheThemePageNamesEveryColourAThemeBlockTakes(t *testing.T) {
	const rel = "docs/20-using/25-dashboard-and-theme.md"
	chapter := readDoc(t, repoRoot(t), rel)
	for _, name := range theme.Fields() {
		if !strings.Contains(chapter, "`"+name+"`") {
			t.Errorf("%s does not name the theme colour `%s`", rel, name)
		}
	}
}

// The table of where rta keeps things is the one page a person opens to find a
// file, and a row written from a branch that had not landed named a directory
// (`plugins/run/`) and a seal key (`profile.key`) that no code on this tree
// ever creates, so a reader looked for them and found the data directory
// without. Each file or directory the section names is held to the source:
// every segment of it has to appear as a quoted string in code that is not a
// test, which is how rta spells a path it builds. Looser than resolving the
// path, as the check on cited pages is, and for the same reason: it cannot say
// where a file is, only that nothing in rta could have made one by that name.
func TestTheFilesThePagesSayRtaKeepsAreNamesRtaUses(t *testing.T) {
	root := repoRoot(t)
	const rel = "docs/95-reference/50-where-rta-keeps-things.md"
	page := readDoc(t, root, rel)
	_, section, ok := strings.Cut(page, "## The files")
	if !ok {
		t.Fatal(rel + " no longer has a `The files` section; if it moved, move this test with it")
	}
	section, _, _ = strings.Cut(section, "\n## ")

	var src strings.Builder
	for _, dir := range []string{"cmd", "internal", "pkg", "builtin"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			body, err := os.ReadFile(path)
			src.Write(body)
			return err
		})
		if err != nil {
			t.Fatalf("reading the source under %s: %v", dir, err)
		}
	}

	checked := 0
	for _, m := range regexp.MustCompile("`([^`\n]+)`").FindAllStringSubmatch(section, -1) {
		name := m[1]
		if strings.ContainsAny(name, "~$< ") || (!strings.Contains(name, ".") && !strings.HasSuffix(name, "/")) {
			continue
		}
		segments := strings.Split(strings.Trim(name, "/"), "/")
		for _, segment := range segments {
			if segment == "" || segment == "." {
				continue
			}
			checked++
			if !strings.Contains(src.String(), `"`+segment+`"`) {
				t.Errorf("%s says rta keeps `%s`, and nothing in rta's source spells %q", rel, name, segment)
			}
		}
		// A directory under another is built as Join(data, "plugins", "store"),
		// and each word alone is in the source for some other reason: "run"
		// is a verb, so `plugins/run/` passed the check above.
		if len(segments) > 1 {
			joined := `"` + strings.Join(segments, `",\s*"`) + `"`
			if !regexp.MustCompile(joined).MatchString(src.String()) && !strings.Contains(src.String(), strings.Trim(name, "/")) {
				t.Errorf("%s says rta keeps `%s`, and nothing in rta's source builds that path", rel, name)
			}
		}
	}
	if checked < 15 {
		t.Fatalf("checked %d names in the section; has its table changed shape?", checked)
	}
}

// A manifest has two keys that are about the file and not the plugin, and an
// index author finds out about them from the refusal of a third: a key rta does
// not read, which the page has to say where to put. The sentence a reader is
// told when a manifest is ahead of their rta is quoted on the page, so it is
// compared with the one rta prints, and the manifest the page shows is parsed
// by the parser it describes.
func TestTheIndexesPageSaysWhatAManifestMayState(t *testing.T) {
	root := repoRoot(t)
	page := readDoc(t, root, "docs/40-plugins/12-indexes-and-upgrades.md")
	for _, want := range []string{"`apiVersion`", "`annotations`", "`rta/v1`", "`plugin.index.apiversion`",
		"Annotations mean nothing to rta", "Quote the values"} {
		if !strings.Contains(page, want) {
			t.Errorf("the indexes page does not say %s", want)
		}
	}

	was := agentsession.Self()
	agentsession.SetSelf("0.59.0")
	t.Cleanup(func() { agentsession.SetSelf(was) })
	_, verr := plugindist.ParseManifest([]byte("apiVersion: rta/v2\n"))
	if verr == nil || verr.Code != plugindist.CodeAPIVersion {
		t.Fatalf("a newer apiVersion: %v", verr)
	}
	if !strings.Contains(page, "`"+verr.Message+"`") {
		t.Errorf("the indexes page does not quote the refusal rta prints: %q", verr.Message)
	}

	parsed := 0
	for _, block := range yamlFences(page) {
		if !strings.Contains(block.text, "annotations:") {
			continue
		}
		m, verr := plugindist.ParseManifest([]byte(block.text))
		if verr != nil {
			t.Errorf("docs/40-plugins/12-indexes-and-upgrades.md:%d: the manifest shown is refused: %v", block.line, verr)
			continue
		}
		if m.APIVersion != plugindist.APIVersionV1 || len(m.Annotations) == 0 {
			t.Errorf("docs/40-plugins/12-indexes-and-upgrades.md:%d: the manifest shown states neither key", block.line)
		}
		parsed++
	}
	if parsed != 1 {
		t.Errorf("the indexes page shows %d manifests with annotations, want one", parsed)
	}

	publishing := readDoc(t, root, "docs/40-plugins/24-testing-and-publishing.md")
	for _, want := range []string{"no `apiVersion` and no `annotations`", "goes under `annotations:`", "typed into it is gone"} {
		if !strings.Contains(publishing, want) {
			t.Errorf("the publishing page does not say %q", want)
		}
	}
}
