package image

import (
	"crypto/sha256"
	"fmt"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/publicnet"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// registry is a registry on loopback that hands anyone a token for a pull and wants one.
type registry struct {
	*httptest.Server
	docs map[string]string
	link map[string]string
	hits []string
}

func newRegistry(t *testing.T) *registry {
	t.Helper()
	r := &registry{docs: map[string]string{}, link: map[string]string{}}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/token" {
			fmt.Fprint(w, `{"token":"pull-`+req.URL.Query().Get("scope")+`"}`)
			return
		}
		if !strings.HasPrefix(req.Header.Get("Authorization"), "Bearer pull-") {
			w.Header().Set("Www-Authenticate", `Bearer realm="`+r.URL+`/token",service="fake"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		at := req.URL.RequestURI()
		r.hits = append(r.hits, at)
		doc, ok := r.docs[at]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if on := r.link[at]; on != "" {
			w.Header().Set("Link", on)
		}
		fmt.Fprint(w, doc)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *registry) host() string { return strings.TrimPrefix(r.URL, "http://") }

// keep stores doc under its digest, as a manifest or a blob, and gives the digest.
func (r *registry) keep(repo, kind, doc string) string {
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(doc)))
	r.docs["/v2/"+repo+"/"+kind+"/"+digest] = doc
	return digest
}

// image publishes an image for one platform and gives its manifest's digest.
func (r *registry) image(repo, config string, layers ...int) string {
	var ls []string
	for _, size := range layers {
		ls = append(ls, `{"mediaType":"application/vnd.oci.image.layer.v1.tar+gzip","digest":"sha256:0","size":`+strconv.Itoa(size)+`}`)
	}
	return r.keep(repo, "manifests", `{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"`+
		r.keep(repo, "blobs", config)+`"},"layers":[`+strings.Join(ls, ",")+`]}`)
}

func (r *registry) tag(repo, tag, digest string) {
	r.docs["/v2/"+repo+"/manifests/"+tag] = r.docs["/v2/"+repo+"/manifests/"+digest]
}

// open is the way to a registry of a test: over plain http, to an address the guard
// would refuse.
func open() source {
	return source{scheme: "http", guard: &publicnet.Guard{
		Refuses: func(stdnet.IP) bool { return false },
		Proxy:   func(*http.Request) (*url.URL, error) { return nil, nil },
	}}
}

func asked(in map[string]any) plugin.Request {
	if in["timeout"] == nil {
		in["timeout"] = "10s"
	}
	if in["limit"] == nil {
		in["limit"] = 30
	}
	return plugin.NewRequest(in, false, false).WithSurface(plugin.SurfaceCLI)
}

func show(t *testing.T, in map[string]any) (map[string]string, view.Table) {
	t.Helper()
	v, err := runShow(t.Context(), asked(in), open())
	if err != nil {
		t.Fatalf("%v: %v", in, err)
	}
	page := v.(view.Sections)
	pairs := map[string]string{}
	for _, p := range page.Items[0].View.(view.KeyValue).Pairs {
		pairs[p.Key] = p.Value
	}
	return pairs, page.Items[1].View.(view.Table)
}

const webConfig = `{"created":"2026-11-02T10:00:00Z","os":"linux","architecture":"amd64","config":{` +
	`"User":"1001","Entrypoint":["/app","--serve"],"Cmd":["-g","daemon off;"],"WorkingDir":"/srv",` +
	`"ExposedPorts":{"8443/tcp":{},"8080/tcp":{}},"Volumes":{"/data":{}},"Env":["DB_PASSWORD=hunter2"],` +
	`"Labels":{"org.opencontainers.image.source":"https://example.com/web","org.opencontainers.image.version":"1.2.3"}}}`

func TestAnImageIsDescribedFromItsRegistry(t *testing.T) {
	r := newRegistry(t)
	amd := r.image("org/web", webConfig, 1000, 2000)
	arm := r.image("org/web", strings.NewReplacer("amd64", "arm64", "1001", "").Replace(webConfig), 512)
	index := `{"schemaVersion":2,"annotations":{"org.opencontainers.image.licenses":"MIT"},"manifests":[` +
		`{"digest":"` + arm + `","platform":{"os":"linux","architecture":"arm64","variant":"v8"}},` +
		`{"digest":"` + amd + `","platform":{"os":"linux","architecture":"amd64"}},` +
		`{"digest":"` + amd + `","platform":{"os":"windows","architecture":"amd64","os.version":"10.0.20348.1"}},` +
		`{"digest":"` + amd + `","platform":{"os":"unknown","architecture":"unknown"},"annotations":{"vnd.docker.reference.type":"attestation-manifest"}}]}`
	digest := r.keep("org/web", "manifests", index)
	r.tag("org/web", "1.2", digest)

	got, platforms := show(t, map[string]any{"ref": r.host() + "/org/web:1.2"})
	for key, want := range map[string]string{
		"image": r.host() + "/org/web:1.2", "digest": digest, "platform": "linux/amd64", "user": "1001",
		"size": "2.9 KiB compressed, in 2 layers", "entrypoint": `["/app","--serve"]`, "command": `["-g","daemon off;"]`,
		"ports": "8080/tcp, 8443/tcp", "volumes": "/data", "working-dir": "/srv", "source": "https://example.com/web",
		"version": "1.2.3", "licenses": "MIT", "attestations": "1 build, not checked",
	} {
		if got[key] != want {
			t.Errorf("%s is %q, want %q", key, got[key], want)
		}
	}
	if !strings.HasPrefix(got["created"], "2026-11-0") {
		t.Errorf("created %q", got["created"])
	}
	if said := fmt.Sprint(got, platforms); strings.Contains(said, "hunter2") || strings.Contains(said, "DB_PASSWORD") {
		t.Errorf("the environment is shown: %s", said)
	}
	if len(platforms.Rows) != 3 || platforms.Rows[0][0] != "linux/arm64/v8" || platforms.Rows[0][1] != arm ||
		platforms.Rows[2][0] != "windows/amd64 (10.0.20348.1)" || platforms.Values[2][0] != "windows/amd64" {
		t.Errorf("the platforms are %v", platforms.Rows)
	}

	// The variant is part of the name and not of the question.
	for _, want := range []string{"linux/arm64", "linux/arm64/v8", "Linux/ARM64"} {
		got, _ := show(t, map[string]any{"ref": r.host() + "/org/web:1.2", "platform": want})
		if got["platform"] != "linux/arm64" || got["user"] != "root (the image names none)" || got["digest"] != digest {
			t.Errorf("for %s: %v", want, got)
		}
	}
	_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/org/web:1.2", "platform": "linux/arm"}), open())
	if verr := view.AsError(err, "x"); err == nil || verr.Code != codePlatform || verr.Input != "platform" || !strings.Contains(verr.Hint, "linux/arm64/v8, linux/amd64") {
		t.Errorf("a platform it is not published for: %+v", verr)
	}
}

// An image that has no index is one for one platform, and is held to the one asked for.
func TestAnImageForOnePlatformIsNotAnotherOnes(t *testing.T) {
	r := newRegistry(t)
	digest := r.image("app", strings.Replace(webConfig, "2026-11-02T10:00:00Z", "1970-01-01T00:00:00Z", 1), 10)
	got, platforms := show(t, map[string]any{"ref": r.host() + "/app@" + digest})
	if got["digest"] != digest || got["created"] != "not said by the image" || len(platforms.Rows) != 1 || platforms.Rows[0][1] != digest {
		t.Errorf("%v %v", got, platforms.Rows)
	}
	_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/app@" + digest, "platform": "linux/arm64"}), open())
	if verr := view.AsError(err, "x"); err == nil || verr.Code != codePlatform {
		t.Errorf("shown for linux/arm64: %v", err)
	}
}

func TestAnArtifactThatIsNoImageIsSaidToBeOne(t *testing.T) {
	r := newRegistry(t)
	digest := r.keep("charts/app", "manifests", `{"schemaVersion":2,"config":{"mediaType":"application/vnd.cncf.helm.config.v1+json","digest":"sha256:0"},`+
		`"layers":[{"size":2048}],"annotations":{"org.opencontainers.image.title":"app","org.opencontainers.image.version":"4.5.6","org.opencontainers.image.description":"`+strings.Repeat("long ", 200)+`"}}`)
	r.tag("charts/app", "4.5.6", digest)
	got, platforms := show(t, map[string]any{"ref": "oci://" + r.host() + "/charts/app:4.5.6"})
	if got["type"] != "application/vnd.cncf.helm.config.v1+json" || got["size"] != "2.0 KiB" || got["title"] != "app" || got["user"] != "" ||
		len(got["description"]) > maxSaid+3 || len(platforms.Rows) != 0 {
		t.Errorf("%v %v", got, platforms.Rows)
	}
}

// What a registry answers is a stranger's: a document that is not what its digest says,
// or a digest that is a path, is refused before it is used for anything.
func TestAnAnswerThatDoesNotHoldTogetherIsRefused(t *testing.T) {
	r := newRegistry(t)
	conf := `{"mediaType":"application/vnd.oci.image.config.v1+json","digest":`
	for name, c := range map[string]struct{ doc, says string }{
		"a page":                        {`<html>`, "not JSON"},
		"the first schema":              {`{"schemaVersion":1}`, "schema version 1"},
		"an index of nothing":           {`{"schemaVersion":2,"manifests":[{"digest":"sha256:0"}]}`, "names no platform"},
		"a manifest digest that climbs": {`{"schemaVersion":2,"manifests":[{"digest":"../../x","platform":{"os":"linux","architecture":"amd64"}}]}`, "cannot read"},
		"a config digest that climbs":   {`{"schemaVersion":2,"config":` + conf + `"../x"}}`, "cannot read"},
	} {
		r.docs["/v2/bad/manifests/latest"] = c.doc
		_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/bad"}), open())
		if verr := view.AsError(err, "x"); err == nil || verr.Code != codeManifest && verr.Code != codeRegistry || !strings.Contains(verr.Message, c.says) {
			t.Errorf("%s: %v, want it to say %q", name, err, c.says)
		}
	}
	// An index in an index is no image, whoever says that it is one.
	inner := r.keep("nested", "manifests", `{"schemaVersion":2,"manifests":[{"digest":"sha256:0"}]}`)
	r.docs["/v2/nested/manifests/latest"] = `{"schemaVersion":2,"manifests":[{"digest":"` + inner + `","platform":{"os":"linux","architecture":"amd64"}}]}`
	if _, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/nested"}), open()); err == nil || !strings.Contains(err.Error(), "an index again") {
		t.Errorf("an index in an index: %v", err)
	}
	digest := r.image("swapped", webConfig, 1)
	r.docs["/v2/swapped/manifests/"+digest] = `{"schemaVersion":2}`
	if _, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/swapped@" + digest}), open()); err == nil || !strings.Contains(err.Error(), "answered with another manifest") {
		t.Errorf("a manifest that is not the one its digest names: %v", err)
	}
}

func TestAReferenceIsReadAsDockerPullReadsIt(t *testing.T) {
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for raw, want := range map[string][2]string{
		"nginx":                        {"registry-1.docker.io library/nginx latest", "docker.io/library/nginx:latest"},
		"nginx:1.29":                   {"registry-1.docker.io library/nginx 1.29", "docker.io/library/nginx:1.29"},
		"grafana/grafana":              {"registry-1.docker.io grafana/grafana latest", "docker.io/grafana/grafana:latest"},
		"docker.io/nginx":              {"registry-1.docker.io library/nginx latest", "docker.io/library/nginx:latest"},
		"ghcr.io/org/app:v1":           {"ghcr.io org/app v1", "ghcr.io/org/app:v1"},
		"GHCR.io/org/app":              {"ghcr.io org/app latest", "ghcr.io/org/app:latest"},
		"localhost/app":                {"localhost app latest", "localhost/app:latest"},
		"registry:5000/app":            {"registry:5000 app latest", "registry:5000/app:latest"},
		"[::1]:5000/app":               {"[::1]:5000 app latest", "[::1]:5000/app:latest"},
		"nginx:1.29@" + digest:         {"registry-1.docker.io library/nginx " + digest, "docker.io/library/nginx@" + digest},
		" docker://quay.io/org/a--b ":  {"quay.io org/a--b latest", "quay.io/org/a--b:latest"},
		"oci://ghcr.io/org/chart:1.2.": {"ghcr.io org/chart 1.2.", "ghcr.io/org/chart:1.2."},
	} {
		ref, full, verr := parse(raw)
		if got := ref.Host + " " + ref.Repo + " " + ref.Name; verr != nil || got != want[0] || full != want[1] {
			t.Errorf("%q is %q, %q (%v), want %q", raw, got, full, verr, want)
		}
	}
	for _, raw := range []string{"", ":", "Nginx", "nginx:", "nginx:a b", "nginx@sha256:12", "https://ghcr.io/org/app", "ghcr.io/", "ghcr.io/org/../admin",
		"ghcr.io/org/app?x=1", "a@b.example/app", "ghcr.io:x/app", "ghcr.io#/app", "ghcr.io/org/app/", "-x.example/app", "exam ple.com/app"} {
		if ref, _, verr := parse(raw); verr == nil || verr.Code != codeRef || verr.Input != "ref" {
			t.Errorf("%q is read as %+v (%v), want it refused", raw, ref, verr)
		}
	}
}

func TestTagsAreListedNewestVersionFirst(t *testing.T) {
	r := newRegistry(t)
	r.docs["/v2/org/web/tags/list?n=1000"] = `{"tags":["1.10.0","1.10.0-alpine","1.10.0-rc.1-slim","1.10.0-rc.1","1.10.0-rc.1-alpine","1.10","1.9.3","20250108","9f3e2c1","21172b3","latest","../x","v2.0.0-beta.2"]}`
	r.link["/v2/org/web/tags/list?n=1000"] = `</v2/org/other/tags/list?last=x&n=5>; rel="next"`
	r.docs["/v2/org/web/tags/list?last=x&n=5"] = `{"tags":["v2.0.0-beta.10","main","1.10.0"]}`

	list := func(in map[string]any) view.Table {
		t.Helper()
		in["ref"] = r.host() + "/org/web:ignored"
		v, err := runTags(t.Context(), asked(in), open())
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Table)
	}
	column := func(tb view.Table) string {
		var out []string
		for _, row := range tb.Rows {
			out = append(out, row[0])
		}
		return strings.Join(out, " ")
	}
	all := list(map[string]any{})
	if got, want := column(all), "v2.0.0-beta.10 v2.0.0-beta.2 1.10.0 1.10.0-alpine 1.10.0-rc.1 1.10.0-rc.1-alpine 1.10.0-rc.1-slim 1.10 1.9.3 20250108 21172b3 9f3e2c1 latest main"; got != want || all.Total != 14 || all.More {
		t.Errorf("the tags are %s (%d), want %s", got, all.Total, want)
	}
	if got := list(map[string]any{"match": "ALPINE"}); column(got) != "1.10.0-alpine 1.10.0-rc.1-alpine" || got.Total != 2 {
		t.Errorf("a match gives %v", got.Rows)
	}
	if got := list(map[string]any{"limit": 2}); len(got.Rows) != 2 || got.Total != 14 {
		t.Errorf("a limit gives %d of %d", len(got.Rows), got.Total)
	}
	if got := list(map[string]any{"match": "nope"}); len(got.Rows) != 0 || !strings.Contains(got.Empty, "nope") {
		t.Errorf("a match for nothing: %+v", got)
	}
	for _, at := range r.hits {
		if !strings.HasPrefix(at, "/v2/org/web/tags/list?") {
			t.Errorf("a page of the list was read at %s", at)
		}
	}
}

// A list that has no end is read as far as it is worth, and is said to be cut.
func TestAListOfTagsWithoutAnEndIsSaidToBeCut(t *testing.T) {
	r := newRegistry(t)
	at := func(n int) string { return "/v2/a/tags/list?n=" + strconv.Itoa(n) }
	for n := pageSize; n < pageSize+maxPages+5; n++ {
		r.docs[at(n)] = `{"tags":["1.` + strconv.Itoa(n) + `"]}`
		r.link[at(n)] = `<` + at(n+1) + `>; rel="next"`
	}
	v, err := runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/a"}), open())
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Table); !got.More || len(got.Warnings) != 1 || got.Total != maxPages || len(r.hits) != maxPages {
		t.Errorf("read %d pages, more %v, %v", len(r.hits), got.More, got.Warnings)
	}

	defer func(n int) { maxTags = n }(maxTags)
	maxTags = 3
	r.hits = nil
	if v, err = runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/a"}), open()); err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Table); !got.More || len(r.hits) != maxTags+1 {
		t.Errorf("past %d tags, read %d pages, more %v", maxTags, len(r.hits), got.More)
	}

	r.docs[at(pageSize)] = `{"tags":["` + strings.Repeat("a", pageCap) + `"]}`
	if _, err = runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/a"}), open()); err == nil || !strings.Contains(err.Error(), "4 MB cap") {
		t.Errorf("a page over the cap: %v", err)
	}
}

// Where a list goes on is read off the header for its query alone, and only from the link
// that says it is the next page.
func TestTheNextPageIsWhatTheLinkSaysIsNext(t *testing.T) {
	for link, want := range map[string]string{
		`</v2/a/tags/list?last=b&n=5>; rel="next"`:          "last=b&n=5",
		`<https://elsewhere.example/v2/x?last=b>; rel=next`: "last=b",
		`</v2/a/tags/list?last=b&n=5>; rel="prev"`:          "",
		`</v2/a/tags/list>; rel="next"`:                     "",
		`</v2/a/tags/list?last=b`:                           "",
		``:                                                  "",
	} {
		if got := next(link); got != want {
			t.Errorf("after %q comes %q, want %q", link, got, want)
		}
	}
}

// The registry in a reference is where a call goes, and it says where a token and a blob
// are. None of them is an address inside the network rta runs in.
func TestNoRegistryIsReachedInsideTheNetwork(t *testing.T) {
	r := newRegistry(t)
	r.tag("app", "latest", r.image("app", webConfig, 1))
	guarded := open()
	guarded.guard.Refuses = nil
	for _, c := range []struct {
		sf    plugin.Surface
		own   bool
		input string
		opens bool
	}{
		{plugin.SurfaceCLI, false, "local-network", false},
		{plugin.SurfaceMCP, false, "", false},
		// The box is not in an agent's schema, and does nothing for one that sends it.
		{plugin.SurfaceMCP, true, "", false},
		{plugin.SurfaceCLI, true, "", true},
	} {
		_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/app", "local-network": c.own}).WithSurface(c.sf), guarded)
		if c.opens {
			if err != nil {
				t.Errorf("a person's own registry: %v", err)
			}
			continue
		}
		if verr := view.AsError(err, "x"); err == nil || verr.Code != codeBlocked || verr.Input != c.input {
			t.Errorf("%v, asking for it %v: %+v, want %s on input %q", c.sf, c.own, verr, codeBlocked, c.input)
		}
	}
	if public.guard.Refuses != nil || public.guard.Proxy != nil || public.scheme != "" {
		t.Error("what the capabilities run with is opened")
	}

	// A redirect is asked about as well as the address that was typed.
	inside := newRegistry(t)
	outside := httptest.NewServer(http.RedirectHandler(inside.URL+"/v2/app/manifests/latest", http.StatusTemporaryRedirect))
	defer outside.Close()
	// The first address is asked about twice, before the request and as it is dialed.
	hop, seen := open(), 0
	hop.guard.Refuses = func(stdnet.IP) bool { seen++; return seen > 2 }
	if _, err := runShow(t.Context(), asked(map[string]any{"ref": strings.TrimPrefix(outside.URL, "http://") + "/app"}), hop); err == nil || view.AsError(err, "x").Code != codeBlocked || len(inside.hits) != 0 {
		t.Errorf("a redirect inside: %v, %d requests got there", err, len(inside.hits))
	}
}

func TestARefusalOfARegistrySaysWhatToDo(t *testing.T) {
	r := newRegistry(t)
	_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/nope:1"}), open())
	if verr := view.AsError(err, "x"); err == nil || verr.Code != codeRegistry || verr.Input != "ref" || !strings.HasSuffix(verr.Message, "has no nope at 1") {
		t.Errorf("a tag that is not there: %+v", verr)
	}
	_, err = runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/nope:1"}), open())
	if verr := view.AsError(err, "x"); err == nil || !strings.HasSuffix(verr.Message, "has no nope") {
		t.Errorf("an image that is not there: %+v", verr)
	}

	// Plain http is not a registry that is down.
	plain := open()
	plain.scheme = ""
	_, err = runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/app"}), plain)
	if verr := view.AsError(err, "x"); err == nil || verr.Code != codeRegistry || !strings.Contains(verr.Hint, "plain http") {
		t.Errorf("a registry in plain http: %+v", verr)
	}
}
