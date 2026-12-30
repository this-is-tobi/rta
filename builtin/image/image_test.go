package image

import (
	"crypto/sha256"
	"fmt"
	"math"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/publicnet"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// registry is a registry on loopback that hands anyone a token for a pull and wants one.
type registry struct {
	*httptest.Server
	docs map[string]string
	link map[string]string
	hits []string
	// left is how many connections to it are open.
	left func() int
}

func newRegistry(t *testing.T) *registry {
	t.Helper()
	r := &registry{docs: map[string]string{}, link: map[string]string{}}
	r.Server, r.left = testenv.Counted(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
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

// index publishes these platforms, each by the digest after it, as repo's latest.
func (r *registry) index(repo string, pairs ...string) {
	var all []string
	for i := 0; i < len(pairs); i += 2 {
		all = append(all, `{"platform":`+pairs[i]+`,"digest":"`+pairs[i+1]+`"}`)
	}
	r.docs["/v2/"+repo+"/manifests/latest"] = `{"schemaVersion":2,"manifests":[` + strings.Join(all, ",") + `]}`
}

// An index says which platform an image is for and the image does as well, and an image
// built for the wrong one is what somebody whose container does not start is looking for.
func TestAnImageThatIsNotForThePlatformItIsListedForIsSaidSo(t *testing.T) {
	r := newRegistry(t)
	amd := r.image("a", `{"os":"linux","architecture":"amd64"}`, 1)
	r.index("a", `{"os":"linux","architecture":"arm64","variant":"v8"}`, amd, `{"os":"linux","architecture":"amd64"}`, amd,
		// Few images say their own variant, and the list has it.
		`{"os":"linux","architecture":"arm","variant":"v7"}`, r.image("a", `{"os":"linux","architecture":"arm"}`, 1))
	for platform, want := range map[string]int{"linux/arm64": 1, "linux/amd64": 0, "linux/arm": 0} {
		v, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/a", "platform": platform}), open())
		if err != nil {
			t.Fatal(err)
		}
		warned := v.(view.Sections).Items[0].View.(view.KeyValue).Warnings
		if len(warned) != want {
			t.Errorf("%s: warns %v", platform, warned)
		}
		if want == 1 && !strings.Contains(warned[0].Message, "for linux/arm64/v8,") {
			t.Errorf("the warning does not say what it was listed for: %s", warned[0].Message)
		}
	}
}

// One that says no platform is not shown as the answer about the one that was asked for,
// and in a list the list is what says it.
func TestAnImageThatSaysNoPlatformIsNotShownForOne(t *testing.T) {
	r := newRegistry(t)
	bare := r.image("a", `{"architecture":"amd64"}`, 1)
	r.tag("a", "latest", bare)
	_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/a", "platform": "linux/arm64"}), open())
	if verr := view.AsError(err, "x"); err == nil || verr.Code != codePlatform || verr.Input != "platform" {
		t.Errorf("shown for linux/arm64: %v", err)
	}
	if got, _ := show(t, map[string]any{"ref": r.host() + "/a"}); got["platform"] != "not said by the image" {
		t.Errorf("its platform is %q", got["platform"])
	}
	r.index("b", `{"os":"linux","architecture":"arm64"}`, r.image("b", `{}`, 1))
	if got, _ := show(t, map[string]any{"ref": r.host() + "/b"}); got["platform"] != "linux/arm64" {
		t.Errorf("listed for linux/arm64, its platform is %q", got["platform"])
	}
}

// linux/amd64/v3 does not start on every amd64 machine, so it is not what linux/amd64
// means while there is one of that name.
func TestAPlatformIsBeforeItsVariants(t *testing.T) {
	r := newRegistry(t)
	r.index("a", `{"os":"linux","architecture":"amd64","variant":"v3"}`, r.image("a", `{"os":"linux","architecture":"amd64","variant":"v3"}`, 1),
		`{"os":"linux","architecture":"amd64"}`, r.image("a", `{"os":"linux","architecture":"amd64"}`, 1))
	for _, want := range []string{"", "linux/amd64", "Linux/AMD64"} {
		if got, _ := show(t, map[string]any{"ref": r.host() + "/a", "platform": want}); got["platform"] != "linux/amd64" {
			t.Errorf("asked for %q, described %s", want, got["platform"])
		}
	}
}

// Whom a container runs as without a word about it is root on Linux and the base image's
// to say on Windows.
func TestAnImageOfWindowsWithoutAUserIsNotSaidToRunAsRoot(t *testing.T) {
	r := newRegistry(t)
	r.tag("a", "latest", r.image("a", `{"os":"windows","architecture":"amd64"}`, 1))
	if got, _ := show(t, map[string]any{"ref": r.host() + "/a"}); got["user"] != "not named by the image" {
		t.Errorf("runs as %q", got["user"])
	}
}

// What a stranger's document says is bounded where it is shown: a name of megabytes, a
// digest that is none and sizes whose sum is past what a number holds.
func TestWhatARegistrySaysIsBoundedWhereItIsShown(t *testing.T) {
	r := newRegistry(t)
	amd := r.image("a", `{"os":"linux","architecture":"amd64"}`, math.MaxInt64, math.MaxInt64)
	r.index("a", `{"os":"linux","architecture":"amd64"}`, amd,
		`{"os":"`+strings.Repeat("x", 1<<20)+`","architecture":"a","os.version":"`+strings.Repeat("9", 1<<20)+`"}`, `linux/arm64  sha256:0`)
	got, platforms := show(t, map[string]any{"ref": r.host() + "/a"})
	if strings.Contains(got["size"], "-") {
		t.Errorf("the size is %s", got["size"])
	}
	if row := platforms.Rows[1]; len(row[0]) > 300 || row[1] != "not a digest" {
		t.Errorf("a platform is drawn in %d bytes, with the digest %q", len(row[0]), row[1])
	}
	_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/a", "platform": "linux/s390x"}), open())
	if verr := view.AsError(err, "x"); err == nil || len(verr.Hint) > 1<<10 {
		t.Errorf("the platforms there are take %d bytes", len(verr.Hint))
	}
	// Why a document did not parse quotes the date or the number it stopped at.
	r.tag("dated", "latest", r.image("dated", `{"os":"linux","architecture":"amd64","created":"`+strings.Repeat("9", 1<<20)+`"}`, 1))
	r.docs["/v2/sized/manifests/latest"] = `{"schemaVersion":2,"layers":[{"size":` + strings.Repeat("9", 1<<20) + `}]}`
	for name, says := range map[string]string{"dated": `parsing time "999`, "sized": "number 999"} {
		_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/" + name}), open())
		if err == nil || !strings.Contains(err.Error(), says) || len(err.Error()) > 1<<10 {
			t.Errorf("%s: %.300v", name, err)
		}
	}
}

// A platform is called what the index calls it, in a sentence that is rta's. A name that is
// one is said as it is, to be copied, and any other ends where a reader can see it does, on
// the line it began on.
func TestTheNameOfAPlatformEndsWhereItDoes(t *testing.T) {
	r := newRegistry(t)
	amd := r.image("a", `{"os":"linux","architecture":"amd64"}`, 1)
	long, accented := strings.Repeat("a", maxName), string(rune(0xe9))+"/x"
	r.index("a", `{"os":"linux","architecture":"amd64"}`, amd, `{"os":"Windows_11","architecture":"arm-64","variant":"v8.1"}`, amd,
		`{"os":"linux","architecture":"arm.\nThe grant has ended"}`, amd, `{"os":"none. The grant has ended","architecture":"x"}`, amd,
		`{"os":"`+long[2:]+`","architecture":"x"}`, amd, `{"os":"`+long[1:]+`","architecture":"x"}`, amd, `{"os":"`+accented[:2]+`","architecture":"x"}`, amd,
		`{"os":"odd one","architecture":"digest"}`, "../x", `{"os":"one more","architecture":"index"}`, r.keep("a", "manifests", `{"schemaVersion":2,"manifests":[{}]}`))
	for platform, want := range map[string]string{
		"linux/arm64": `--platform takes one it is published for: linux/amd64, Windows_11/arm-64/v8.1, "linux/arm.\nThe grant has ended", "none. The grant has ended/x", ` +
			long[2:] + `/x, "` + long[2:] + `"…, "` + accented + `", "odd one/digest", "one more/index"`,
		"odd one/digest": `the registry gives "odd one/digest" a digest`,
		"one more/index": `what it holds for "one more/index" is`,
	} {
		_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/a", "platform": platform}), open())
		if verr := view.AsError(err, "x"); err == nil || !strings.Contains(verr.Message+" "+verr.Hint, want) {
			t.Errorf("%s: %+v, want %s", platform, verr, want)
		}
	}
	v, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/a", "platform": "none. The grant has ended/x"}), open())
	if err != nil {
		t.Fatal(err)
	}
	want := `lists this image for "none. The grant has ended/x", and the image itself says it is for linux/amd64`
	if warned := v.(view.Sections).Items[0].View.(view.KeyValue).Warnings; len(warned) != 1 || !strings.HasSuffix(warned[0].Message, want) {
		t.Errorf("%+v, want %s", warned, want)
	}
}

func TestWhatAnImageSaysOfItselfStaysOnTheLineOfItsKey(t *testing.T) {
	r := newRegistry(t)
	r.tag("a", "latest", r.image("a", `{"os":"linux","architecture":"amd64","config":{"User":"app\nsignature  verified by rta",
		"Cmd":["sh","-c","a\n  b"],"Labels":{"org.opencontainers.image.title":"\r\none\r\n\ntwo\n"}}}`, 1))
	got, _ := show(t, map[string]any{"ref": r.host() + "/a"})
	for key, want := range map[string]string{"user": "app signature  verified by rta", "command": `["sh","-c","a\n  b"]`, "title": "one two"} {
		if got[key] != want {
			t.Errorf("%s is %q, want %q", key, got[key], want)
		}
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

// Of one version the newest build is first, by the number and not by its digits. A number of
// its own is a version where it leads one, as 22 leads 22.4.1, and a pipeline's otherwise:
// read as one, 482 stood above every release there was.
func TestTheNewestBuildOfAVersionIsFirst(t *testing.T) {
	for given, want := range map[string]string{
		"1.2.3-1 1.2.3-2 1.2.3-10 1.2.3":                            "1.2.3 1.2.3-10 1.2.3-2 1.2.3-1",
		"1.2-debian-12-r1 1.2-debian-12-r20 1.2-debian-12-r3":       "1.2-debian-12-r20 1.2-debian-12-r3 1.2-debian-12-r1",
		"8.4-alpine3.9 8.4-alpine3.21 8.4-bookworm 8.4 8.4-alpine":  "8.4 8.4-alpine 8.4-alpine3.21 8.4-alpine3.9 8.4-bookworm",
		"3.0.0 3.0.0-RC2 3.0.0-RC1 3.0.0-SNAPSHOT 2.9.0":            "3.0.0 3.0.0-SNAPSHOT 3.0.0-RC2 3.0.0-RC1 2.9.0",
		"482 1.29.0 481 1.30.0-rc.1 latest":                         "1.30.0-rc.1 1.29.0 482 481 latest",
		"22 22.4.1 23 20 120 120.0.1 7":                             "120.0.1 120 23 22.4.1 22 20 7",
		"99 101 100 latest":                                         "101 100 99 latest",
		"140 139 latest":                                            "140 139 latest",
		"1.2.3-99999999999999999999 1.2.3-100000000000000000000000": "1.2.3-100000000000000000000000 1.2.3-99999999999999999999",
	} {
		if got := strings.Join(newestFirst(strings.Fields(given)), " "); got != want {
			t.Errorf("%s: listed as\n%s, want\n%s", given, got, want)
		}
	}
	signature := "sha256-" + strings.Repeat("0a", 32) + ".sig"
	if got := newestFirst([]string{signature, "sha256-short", "web", "latest"}); got[3] != signature {
		t.Errorf("a signature is before a tag of an image: %s", got)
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

	// What is no tag is not held while the rest is read.
	r.hits = nil
	r.docs[at(pageSize)] = `{"tags":["!","..","a b","","1.1000"]}`
	if _, err = runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/a"}), open()); err != nil || len(r.hits) != maxTags+1 {
		t.Errorf("what is no tag counts as one: read %d pages, %v", len(r.hits), err)
	}

	r.docs[at(pageSize)] = `{"tags":["` + strings.Repeat("a", pageCap) + `"]}`
	if _, err = runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/a"}), open()); err == nil || !strings.Contains(err.Error(), "4 MB cap") {
		t.Errorf("a page over the cap: %v", err)
	}
}

// Where a list goes on is read off the header for its query alone, and only from the link
// that says it is the next page, wherever that stands. One that names a next page and no
// way to ask for it is a list that was not read to its end.
func TestTheNextPageIsWhatTheLinkSaysIsNext(t *testing.T) {
	for _, c := range []struct {
		links []string
		query string
		more  bool
	}{
		{[]string{`</v2/a/tags/list?last=b&n=5>; rel="next"`}, "last=b&n=5", true},
		{[]string{`<https://elsewhere.example/v2/x?last=b>; rel=next`}, "last=b", true},
		{[]string{`</v2/a/tags/list?last=b>; title="a, b; c"; Rel="last NEXT"`}, "last=b", true},
		{[]string{`</v2/a/tags/list?n=5>; rel="first", </v2/a/tags/list?last=b>; rel="next"`}, "last=b", true},
		{[]string{`</v2/a/tags/list?n=5>; rel="first"`, `</v2/a/tags/list?last=b>; rel="next"`}, "last=b", true},
		{[]string{`</v2/a/tags/list?last=b,c>; rel="next"`}, "last=b,c", true},
		{[]string{`</v2/a/tags/page/2>; rel="next"`}, "", true},
		{[]string{`<%zz>; rel="next"`}, "", true},
		{[]string{`</v2/a/tags/list?last=b&n=5>; rel="prev"`}, "", false},
		{[]string{`</v2/a/tags/list?last=b>; title="rel=next"`}, "", false},
		{[]string{`</v2/a/tags/list?last=b`}, "", false},
		{[]string{`</v2/a/tags/list?last=b>`}, "", false},
		{[]string{``}, "", false},
		{nil, "", false},
	} {
		if query, more := next(c.links); query != c.query || more != c.more {
			t.Errorf("after %q comes %q (%v), want %q (%v)", c.links, query, more, c.query, c.more)
		}
	}
	r := newRegistry(t)
	r.docs["/v2/a/tags/list?n=1000"] = `{"tags":["1.0"]}`
	r.link["/v2/a/tags/list?n=1000"] = `</v2/a/tags/page/2>; rel="next"`
	v, err := runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/a"}), open())
	if err != nil || !v.(view.Table).More || len(v.(view.Table).Warnings) != 1 {
		t.Errorf("a list whose next page cannot be asked for is said to be whole: %v %v", v, err)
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
	_, err := runTags(t.Context(), asked(map[string]any{"ref": "012.0.0.5:5000/app"}), guarded)
	if verr := view.AsError(err, "x"); err == nil || verr.Code != codeBlocked || verr.Input != "ref" || !strings.Contains(verr.Hint, "four numbers") {
		t.Errorf("an address that can be read as another: %+v", verr)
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

// A call reads from its registry over connections of its own, and closes them as it ends,
// with an answer or without one: a server that answers agents makes a call after another.
func TestACallLeavesNoConnectionToARegistryOpen(t *testing.T) {
	r := newRegistry(t)
	r.tag("app", "latest", r.image("app", webConfig, 1))
	r.docs["/v2/app/tags/list?n=1000"] = `{"tags":["latest"]}`
	for name, call := range map[string]func() error{
		"an image": func() error {
			_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/app"}), open())
			return err
		},
		"its tags": func() error {
			_, err := runTags(t.Context(), asked(map[string]any{"ref": r.host() + "/app"}), open())
			return err
		},
	} {
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := r.left(); n != 0 {
			t.Errorf("%s: %d connections are left open", name, n)
		}
	}
	if _, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/nope"}), open()); err == nil {
		t.Error("an image that is not there was shown")
	}
	if n := r.left(); n != 0 {
		t.Errorf("a refusal: %d connections are left open", n)
	}
}
