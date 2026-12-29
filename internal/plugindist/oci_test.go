package plugindist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/oci"
)

// A registry, small enough to be read in one go and complete enough to make
// the client take every branch of the real handshake: the 401 challenge, the
// token endpoint, the manifest, and a blob served from a different host
// behind a redirect — which is what ghcr actually does.
type fakeRegistry struct {
	*httptest.Server
	blobs *httptest.Server

	repo string
	// blob is what the artifact's bytes are; digest is what the registry
	// *claims* they are, so a test can make the two disagree.
	blob   []byte
	digest string

	// authorized records every Authorization header the blob host saw. It
	// must stay empty: a token that follows a cross-host redirect is a token
	// handed to every blob server a registry cares to name.
	authorized []string
	// tokenScope is the scope the client asked for, so a test can prove it
	// echoed the challenge rather than inventing one.
	tokenScope string
	// manifest, when set, replaces the generated one.
	manifest string
	// indexOnly makes the manifest a multi-platform index that is served only
	// to a client naming the index media types, as a real registry does.
	indexOnly bool
	// manifestStatus, when set, replaces 200 on the tokened manifest read.
	manifestStatus int
}

func newFakeRegistry(t *testing.T, blob []byte) *fakeRegistry {
	t.Helper()
	sum := sha256.Sum256(blob)
	r := &fakeRegistry{repo: "example/rta-plugin-hello", blob: blob,
		digest: "sha256:" + hex.EncodeToString(sum[:])}

	// The blob host, deliberately a second server on a second port so the
	// redirect below is genuinely cross-host.
	r.blobs = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.authorized = append(r.authorized, req.Header.Get("Authorization"))
		w.Write(r.blob)
	}))
	t.Cleanup(r.blobs.Close)

	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/token" {
			r.tokenScope = req.URL.Query().Get("scope")
			json.NewEncoder(w).Encode(map[string]string{"token": "anonymous-pull"})
			return
		}
		if req.Header.Get("Authorization") == "" {
			w.Header().Set("Www-Authenticate", fmt.Sprintf(
				`Bearer realm="%s/token",service="fake",scope="repository:%s:pull"`,
				r.URL, r.repo))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case strings.Contains(req.URL.Path, "/manifests/"):
			if r.manifestStatus != 0 {
				w.WriteHeader(r.manifestStatus)
				return
			}
			// What ghcr really does, measured 2026-09-04: a multi-arch tag
			// asked for with only the image-manifest media types answers 404,
			// not the index. A client that does not name the index types
			// therefore reports "no such artifact" about a tag that plainly
			// exists.
			if r.indexOnly && !strings.Contains(req.Header.Get("Accept"), "image.index") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.manifest != "" {
				io.WriteString(w, r.manifest)
				return
			}
			fmt.Fprintf(w, `{"schemaVersion":2,
				"mediaType":"application/vnd.oci.image.manifest.v1+json",
				"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar+gzip",
				"digest":%q,"size":%d}]}`, r.digest, len(r.blob))
		case strings.Contains(req.URL.Path, "/blobs/"):
			http.Redirect(w, req, r.blobs.URL+"/storage", http.StatusTemporaryRedirect)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(r.Close)
	return r
}

// ref is the oci:// URL naming this registry's artifact.
func (r *fakeRegistry) ref() string {
	return "oci://" + strings.TrimPrefix(r.URL, "http://") + "/" + r.repo + ":1.0.0"
}

// overHTTP points the client at the fake registry, which has no certificate.
func overHTTP(t *testing.T) {
	t.Helper()
	original := registries
	registries = func() *oci.Client {
		c := original()
		c.Scheme = "http"
		return c
	}
	t.Cleanup(func() { registries = original })
}

// https is not negotiable, and this is the line that says so — the fake
// registry below runs over http and would quietly become the shipped default
// if a cleanup ever stopped running.
func TestARegistryIsReachedOverHTTPS(t *testing.T) {
	if scheme := registries().Scheme; scheme != "" {
		t.Fatalf("the scheme is set to %q, and a plugin binary fetched in cleartext is not fetched", scheme)
	}
}

func TestNoTwoInstallsShareAClient(t *testing.T) {
	if one, other := registries(), registries(); one == other {
		t.Error("two installs read with one client, and so with one token")
	}
}

// The whole handshake, end to end, against a registry that behaves like the
// real one: challenge, token, manifest, cross-host blob redirect.
func TestAnArtifactIsPulledAnonymouslyThroughTheChallenge(t *testing.T) {
	overHTTP(t)
	body := []byte("the plugin artifact's bytes")
	reg := newFakeRegistry(t, body)

	dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	sum, verr := Fetch(context.Background(), reg.ref(), dst)
	if verr != nil {
		t.Fatalf("fetch: %v (hint: %s)", verr, verr.Hint)
	}
	if want := strings.TrimPrefix(reg.digest, "sha256:"); sum != want {
		t.Fatalf("sum = %s, want %s", sum, want)
	}
	landed, err := os.ReadFile(dst.Name())
	if err != nil || string(landed) != string(body) {
		t.Fatalf("landed = %q (%v)", landed, err)
	}
	if reg.tokenScope != "repository:"+reg.repo+":pull" {
		t.Fatalf("token scope = %q, want the one the challenge named", reg.tokenScope)
	}
}

// The security property of following the redirect at all. ghcr sends a blob
// GET to pkg-containers.githubusercontent.com with a presigned URL; a client
// that carried the Authorization header across would hand a registry token to
// every blob host a registry cares to name.
func TestTheRegistryTokenDoesNotFollowTheBlobRedirect(t *testing.T) {
	overHTTP(t)
	reg := newFakeRegistry(t, []byte("bytes"))
	dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if _, verr := Fetch(context.Background(), reg.ref(), dst); verr != nil {
		t.Fatalf("fetch: %v", verr)
	}
	if len(reg.authorized) == 0 {
		t.Fatal("the blob host was never reached, so this proves nothing")
	}
	for _, got := range reg.authorized {
		if got != "" {
			t.Fatalf("the blob host received Authorization %q", got)
		}
	}
}

// Three parties describe the same artifact — the index in its sha256 field,
// the registry in its manifest, and rta from the bytes that arrive. rta
// believes none of them; what this catches is the registry serving something
// its own manifest does not describe, which is a different failure from an
// index that lied and has a different person able to fix it.
func TestARegistryServingOtherBytesThanItDescribesIsRefused(t *testing.T) {
	overHTTP(t)
	reg := newFakeRegistry(t, []byte("bytes"))
	reg.digest = "sha256:" + strings.Repeat("0", 64)

	dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	_, verr := Fetch(context.Background(), reg.ref(), dst)
	if verr == nil || verr.Code != "plugin.install.oci" {
		t.Fatalf("verr = %v, want a refusal naming the disagreement", verr)
	}
	if !strings.Contains(verr.Message, "the registry states") {
		t.Fatalf("message = %q", verr.Message)
	}
}

// Registries answer an unauthorized read with 401 or 404 as they please,
// depending on whether they will admit the repository exists. Both have to
// say a credential might be the problem, or somebody goes off to debug an
// index that is correct.
func TestAPrivateArtifactSaysSoRatherThanSayingItIsMissing(t *testing.T) {
	overHTTP(t)
	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{"401 on the tokened read", http.StatusUnauthorized, "anonymously"},
		{"403", http.StatusForbidden, "anonymously"},
		{"404, which is how many registries hide a private repository", http.StatusNotFound, "as readily as"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := newFakeRegistry(t, []byte("bytes"))
			reg.manifestStatus = tc.status
			dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
			if err != nil {
				t.Fatal(err)
			}
			defer dst.Close()
			_, verr := Fetch(context.Background(), reg.ref(), dst)
			if verr == nil {
				t.Fatal("a refused read was reported as a success")
			}
			if !strings.Contains(verr.Message+" "+verr.Hint, tc.want) {
				t.Fatalf("message = %q, hint = %q, want it to mention %q",
					verr.Message, verr.Hint, tc.want)
			}
		})
	}
}

// A manifest's platforms: entry already states an os and an arch. An index
// inside it is a second answer to the same question, and picking one silently
// is how a linux/amd64 plugin lands on an arm64 machine.
func TestAMultiPlatformIndexIsRefusedRatherThanDescendedInto(t *testing.T) {
	overHTTP(t)
	reg := newFakeRegistry(t, []byte("bytes"))
	reg.indexOnly = true
	reg.manifest = `{"schemaVersion":2,
		"mediaType":"application/vnd.oci.image.index.v1+json",
		"manifests":[{"digest":"sha256:` + strings.Repeat("a", 64) + `"}]}`
	dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	_, verr := Fetch(context.Background(), reg.ref(), dst)
	if verr == nil || !strings.Contains(verr.Message, "multi-platform index") {
		t.Fatalf("verr = %v, want the index refused by name", verr)
	}
}

// Everything here is spliced into a URL rta builds out of a string an index
// supplied, so the grammar is the check.
func TestAReferenceIsReadOrRefusedByItsGrammar(t *testing.T) {
	good := map[string]oci.Ref{
		"oci://ghcr.io/example/rta-plugin-pg:1.2.0-linux-amd64": {
			Host: "ghcr.io", Repo: "example/rta-plugin-pg", Name: "1.2.0-linux-amd64"},
		"oci://ghcr.io/example/rta-plugin-pg@sha256:" + strings.Repeat("b", 64): {
			Host: "ghcr.io", Repo: "example/rta-plugin-pg", Name: "sha256:" + strings.Repeat("b", 64)},
		"oci://registry.example.com:5000/deep/path/name:v1": {
			Host: "registry.example.com:5000", Repo: "deep/path/name", Name: "v1"},
	}
	for raw, want := range good {
		got, verr := parseOCIRef(raw)
		if verr != nil {
			t.Fatalf("%s: %v", raw, verr)
		}
		if got != want {
			t.Fatalf("%s = %+v, want %+v", raw, got, want)
		}
	}
	for _, raw := range []string{
		"oci://ghcr.io/example/name",                                // no tag or digest
		"oci://ghcr.io/example/name@sha256:zzzz",                    // not hex
		"oci://ghcr.io/example/name@md5:" + strings.Repeat("b", 64), // not sha256
		"oci://ghcr.io/Example/Name:v1",                             // uppercase repository
		"oci://ghcr.io/example/name:../../etc/passwd",               // traversal in the tag
		"oci://ghcr.io/example/../name:v1",                          // traversal in the repository
		"oci:///name:v1",                                            // no registry
		"https://ghcr.io/example/name:v1",                           // not oci
	} {
		if got, verr := parseOCIRef(raw); verr == nil {
			t.Fatalf("%s parsed as %+v, want a refusal", raw, got)
		}
	}
}

// `rta plugin manifest --platform <os>/<arch>=oci://…` needs no --checksums:
// the registry that will serve the bytes states their digest, and its media
// type says whether they are an archive. That is a better source than a file
// sitting beside the build, and it is the one the publishing pipeline uses.
func TestAnOCIPlatformTakesItsDigestFromTheRegistry(t *testing.T) {
	overHTTP(t)
	testData(t)
	reg := newFakeRegistry(t, []byte("a plugin archive"))
	host := strings.TrimPrefix(reg.URL, "http://")

	_, m := generate(t, GenerateRequest{
		Binary: hello(t),
		Platforms: []PlatformSource{
			{OS: "linux", Arch: "amd64", URL: "oci://" + host + "/" + reg.repo + ":1.0.0"},
			{OS: "darwin", Arch: "arm64", URL: "oci://" + host + "/" + reg.repo + ":1.0.0"},
		},
	})
	for _, p := range m.Platforms {
		if want := strings.TrimPrefix(reg.digest, "sha256:"); p.SHA256 != want {
			t.Fatalf("%s/%s sha256 = %q, want the registry's %q", p.OS, p.Arch, p.SHA256, want)
		}
		if p.Bin != "rta-plugin-hello" {
			t.Fatalf("%s/%s bin = %q, want %q — the layer is a tar+gzip",
				p.OS, p.Arch, p.Bin, "rta-plugin-hello")
		}
	}
}

// An answer that is no download is the host's that gave it. A blob and an asset
// are served from another one than was asked, and what a registry means by 401,
// 403 and 404 is not what a storage, or a proxy in front of it, does: a storage
// that answered 403 was a registry that would not serve the artifact to anybody.
func TestAnAnswerIsToldAsTheHostsThatGaveIt(t *testing.T) {
	overHTTP(t)
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway} {
		reg := newFakeRegistry(t, []byte("bytes"))
		reg.blobs.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = dst.Close() })
		_, verr := Fetch(t.Context(), reg.ref(), dst)
		if verr == nil {
			t.Fatalf("%d was taken for a blob", status)
		}
		want := fmt.Sprintf("fetching %s/v2/%s/blobs/%s: redirected to %s: %d %s", reg.URL, reg.repo, reg.digest,
			reg.blobs.URL, status, http.StatusText(status))
		if verr.Message != want || verr.Hint != "" {
			t.Errorf("message = %q, hint %q, want %q", verr.Message, verr.Hint, want)
		}
	}

	storage := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(storage.Close)
	release := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, storage.URL+"/asset?sig=SECRET", http.StatusFound)
	}))
	t.Cleanup(release.Close)
	old := http.DefaultTransport
	http.DefaultTransport = release.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = old })
	for path, says := range map[string]string{"/asset": "redirected to " + storage.URL + ": 404 Not Found", "/gone": "404 Not Found"} {
		dst, err := os.Create(filepath.Join(t.TempDir(), "asset"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = dst.Close() })
		_, verr := Fetch(t.Context(), release.URL+path, dst)
		if verr == nil || verr.Message != "fetching "+release.URL+path+": "+says {
			t.Errorf("%s: %v, want it told as %q", path, verr, says)
		}
	}
}

// So is a body that stops on the way: the first host had answered, with where to
// go. A body cut by the host that was asked names no other.
func TestABodyThatStopsIsToldAsTheHostsThatWasSendingIt(t *testing.T) {
	overHTTP(t)
	cut := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = io.WriteString(w, `{"part":`)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	fetch := func(address string) string {
		t.Helper()
		dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
		if err != nil {
			t.Fatal(err)
		}
		defer dst.Close()
		_, verr := Fetch(t.Context(), address, dst)
		if verr == nil {
			t.Fatalf("%s: a body cut short was taken whole", address)
		}
		return verr.Message
	}

	reg := newFakeRegistry(t, []byte("bytes"))
	reg.blobs.Config.Handler = cut
	if got, want := fetch(reg.ref()), "reading "+reg.ref()+": redirected to "+reg.blobs.URL+": unexpected EOF"; got != want {
		t.Errorf("a blob: message = %q, want %q", got, want)
	}
	tokens := httptest.NewServer(cut)
	t.Cleanup(tokens.Close)
	reg = newFakeRegistry(t, []byte("bytes"))
	serve := reg.Config.Handler
	reg.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			http.Redirect(w, r, tokens.URL+"/token?sig=SECRET", http.StatusFound)
			return
		}
		serve.ServeHTTP(w, r)
	})
	if got, want := fetch(reg.ref()), reg.URL+"/token: redirected to "+tokens.URL+": unexpected EOF"; got != want {
		t.Errorf("a token: message = %q, want %q", got, want)
	}
	tokens.Config.Handler = http.NotFoundHandler()
	if got, want := fetch(reg.ref()), "for "+reg.repo+": redirected to "+tokens.URL+": 404 Not Found"; !strings.HasSuffix(got, want) {
		t.Errorf("a token refused: message = %q, want it to end %q", got, want)
	}

	storage := httptest.NewTLSServer(cut)
	t.Cleanup(storage.Close)
	release := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/own" {
			cut(w, r)
		}
		http.Redirect(w, r, storage.URL+r.URL.Path+"?sig=SECRET", http.StatusFound)
	}))
	t.Cleanup(release.Close)
	old := http.DefaultTransport
	http.DefaultTransport = release.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = old })
	for path, says := range map[string]string{"/asset": "redirected to " + storage.URL + ": unexpected EOF", "/own": "unexpected EOF"} {
		if got, want := fetch(release.URL+path), "reading "+release.URL+path+": "+says; got != want {
			t.Errorf("%s: message = %q, want %q", path, got, want)
		}
	}
}

// An asset is served from another host than the release, at an address that
// carries the signature it is read with. A download that fails there is told by
// the address the index gave and by that host, and not by the rest: behind a
// proxy that lets the release's host through and not the asset's, that host is
// the one to allow, and the release's answered.
func TestADownloadThatFailsWhereItWasSentNamesThatHost(t *testing.T) {
	release := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://assets.example/SECRET/asset?sig=SECRET", http.StatusFound)
	}))
	t.Cleanup(release.Close)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com:443" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		server, err := net.Dial("tcp", release.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		w.WriteHeader(http.StatusOK)
		client, sent, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		// Read through the buffer: a client quick to answer the 200 has its first
		// byte there already, and a TLS hello without it is not one.
		go func() { _, _ = io.Copy(server, sent.Reader); _ = server.Close() }()
		go func() { _, _ = io.Copy(client, server); _ = client.Close() }()
	}))
	t.Cleanup(proxy.Close)
	at, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	through := release.Client().Transport.(*http.Transport).Clone()
	through.Proxy, through.DialContext = http.ProxyURL(at), nil
	t.Cleanup(through.CloseIdleConnections)
	old := http.DefaultTransport
	http.DefaultTransport = through
	t.Cleanup(func() { http.DefaultTransport = old })

	dst, err := os.Create(filepath.Join(t.TempDir(), "asset"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dst.Close() })
	_, verr := Fetch(t.Context(), "https://example.com/v1/asset", dst)
	if verr == nil {
		t.Fatal("an asset the proxy refused was fetched")
	}
	if want := "fetching https://example.com/v1/asset: redirected to https://assets.example: Forbidden"; verr.Message != want {
		t.Errorf("message = %q, want %q", verr.Message, want)
	}
}

// **A digest names one manifest.** A registry that answers with another is not taken at its
// word: what `rta plugin manifest` reads here is the checksum every later install trusts.
// The digest goes into the URL of the next request and into the index `rta plugin manifest`
// writes, and the size is refused before a byte of the layer is asked for.
func TestWhatARegistrySaysOfALayerIsCheckedBeforeTheLayerIsAskedFor(t *testing.T) {
	overHTTP(t)
	hash := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		digest string
		size   int64
		says   string
	}{
		"as it should be":       {"sha256:" + hash, artifactCap, ""},
		"one byte over the cap": {"sha256:" + hash, artifactCap + 1, "artifact cap"},
		"a path for a digest":   {"sha256:" + hash + "/../../other/blobs/sha256:" + hash, 6, "cannot read"},
		"a query after it":      {"sha256:" + hash + "?to=elsewhere", 6, "cannot read"},
		"a line after it":       {"sha256:" + hash + "\n", 6, "cannot read"},
		"a digit short":         {"sha256:" + hash[1:], 6, "cannot read"},
		"a digit more":          {"sha256:" + hash + "a", 6, "cannot read"},
		"in capitals":           {"sha256:" + strings.ToUpper(hash), 6, "cannot read"},
		"no hexadecimal":        {"sha256:" + hash[1:] + "g", 6, "cannot read"},
		"of another algorithm":  {"sha512:" + hash + hash, 6, "cannot read"},
		"without its algorithm": {hash, 6, "cannot read"},
		"none at all":           {"", 6, "cannot read"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFakeRegistry(t, []byte("plugin"))
			layer, err := json.Marshal(map[string]any{"digest": c.digest, "size": c.size})
			if err != nil {
				t.Fatal(err)
			}
			r.manifest = `{"schemaVersion":2,"layers":[` + string(layer) + `]}`

			got, verr := ociResolve(context.Background(), r.ref())
			if c.says == "" {
				if verr != nil || got.Digest != c.digest || got.Size != c.size {
					t.Errorf("%+v, %v", got, verr)
				}
				return
			}
			if verr == nil || !strings.Contains(verr.Message, c.says) {
				t.Errorf("resolved to %+v, %v, want it to say %q", got, verr, c.says)
			}
			into, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
			if err != nil {
				t.Fatal(err)
			}
			defer into.Close()
			if _, verr := Fetch(context.Background(), r.ref(), into); verr == nil {
				t.Error("and it was fetched")
			}
			if len(r.authorized) != 0 {
				t.Error("the layer was asked for")
			}
		})
	}
}

func TestAReferenceByDigestIsTheManifestThatHashesToIt(t *testing.T) {
	r := newFakeRegistry(t, []byte("plugin"))
	overHTTP(t)
	r.manifest = fmt.Sprintf(`{"schemaVersion":2,"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar+gzip","digest":%q,"size":6}]}`, r.digest)
	named := func(digest string) string { return strings.TrimSuffix(r.ref(), ":1.0.0") + "@" + digest }

	layer, verr := ociResolve(context.Background(), named(fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(r.manifest)))))
	if verr != nil || layer.Digest != r.digest {
		t.Fatalf("the manifest asked for: %+v, %v", layer, verr)
	}
	other := named("sha256:" + strings.Repeat("0", 64))
	if layer, verr := ociResolve(context.Background(), other); verr == nil || !strings.Contains(verr.Message, "another manifest") {
		t.Errorf("another manifest was taken: %+v, %v", layer, verr)
	}
	into, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
	if err != nil {
		t.Fatal(err)
	}
	defer into.Close()
	if _, verr := Fetch(context.Background(), other, into); verr == nil {
		t.Error("and its bytes were fetched")
	}
}
