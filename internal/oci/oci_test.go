package oci

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/redirect/redirecttest"
	"github.com/this-is-tobi/rta/internal/testenv"
)

// A scope legitimately holds commas ("repository:a:pull,push"), so splitting
// the challenge on every comma loses the rest of the value.
func TestAChallengeIsSplitOnUnquotedCommas(t *testing.T) {
	got := challengeOf(`Bearer realm="https://ghcr.io/token",service="ghcr.io",scope="repository:a/b:pull,push"`)
	if got["realm"] != "https://ghcr.io/token" || got["service"] != "ghcr.io" {
		t.Fatalf("challenge = %+v", got)
	}
	if got["scope"] != "repository:a/b:pull,push" {
		t.Fatalf("scope = %q, want the comma inside the quotes kept", got["scope"])
	}
	if len(challengeOf(`Basic realm="somewhere"`)) != 0 {
		t.Fatal("a non-Bearer challenge was read as one")
	}
}

// Each of a registry's two requests names the host it was sent to when that one
// fails, and nothing else of the address.
func TestARegistrysRequestsAreToldByTheHostTheyWereSentTo(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = redirecttest.Transport{}
	t.Cleanup(func() { http.DefaultTransport = old })
	c, from := &Client{Code: "x"}, Ref{Host: "registry.example", Repo: "x"}
	resp, verr := c.Get(t.Context(), from, "/blobs/y", "*/*")
	if verr == nil {
		_ = resp.Body.Close()
		t.Fatal("a blob nothing answered for was read")
	}
	redirecttest.Told(t, verr.Message)
	if _, verr = c.issued(t.Context(), `Bearer realm="https://auth.example/token"`, from); verr == nil {
		t.Fatal("a token nothing issued was taken")
	}
	redirecttest.Told(t, verr.Message)
}

// https is not a setting: a client nobody gave a scheme asks over it.
func TestARegistryIsAskedOverHTTPS(t *testing.T) {
	if got := new(Client).scheme(); got != "https" {
		t.Errorf("a registry is asked over %q", got)
	}
}

// A token that was not asked for its proxy says how one is written, as a blob does.
func TestATokenNotAskedForItsProxySaysHowOneIsWritten(t *testing.T) {
	testenv.UnreadProxy(t)
	_, verr := (&Client{Code: "x"}).issued(t.Context(), `Bearer realm="https://auth.example/token"`, Ref{Host: "registry.example", Repo: "x"})
	if verr == nil || !strings.HasSuffix(verr.Message, "HTTPS_PROXY does not read as the address of a proxy") || verr.Hint != proxyenv.Form {
		t.Errorf("a token: %+v", verr)
	}
}

// issuer is a registry that hands out tokens named after itself and the repository, and
// notes every token that is not one of those.
type issuer struct {
	*httptest.Server
	mu      sync.Mutex
	issued  int
	foreign []string
	// asked and hold, where they are set, keep a token back until the test lets it go.
	asked, hold chan struct{}
}

func newIssuer(t *testing.T, name string) *issuer {
	r := &issuer{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/token" {
			if r.hold != nil {
				r.asked <- struct{}{}
				<-r.hold
			}
			r.mu.Lock()
			r.issued++
			r.mu.Unlock()
			_, _ = fmt.Fprintf(w, `{"token":"%s:%s"}`, name, req.URL.Query().Get("scope"))
			return
		}
		repo, _, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/v2/"), "/manifests/")
		switch auth := req.Header.Get("Authorization"); auth {
		case "Bearer " + name + ":repository:" + repo + ":pull":
			_, _ = io.WriteString(w, "{}")
			return
		case "":
		default:
			r.mu.Lock()
			r.foreign = append(r.foreign, repo+" "+auth)
			r.mu.Unlock()
		}
		w.Header().Set("Www-Authenticate", `Bearer realm="`+r.URL+`/token"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *issuer) read(t *testing.T, c *Client, repo string) {
	if _, _, verr := c.Manifest(t.Context(), Ref{Host: strings.TrimPrefix(r.URL, "http://"), Repo: repo, Name: "v1"}); verr != nil {
		t.Errorf("reading %s: %v", repo, verr)
	}
}

// A token is for one repository of one registry. It is sent there again, and nowhere else.
func TestATokenIsSentOnlyWhereItWasIssuedFor(t *testing.T) {
	a, b := newIssuer(t, "a"), newIssuer(t, "b")
	c := &Client{Code: "x", Scheme: "http"}
	a.read(t, c, "one")
	a.read(t, c, "one")
	if a.issued != 1 {
		t.Errorf("two reads of one repository took %d tokens", a.issued)
	}
	a.read(t, c, "two")
	b.read(t, c, "two")
	a.read(t, c, "two")
	if len(a.foreign)+len(b.foreign) > 0 {
		t.Errorf("tokens went elsewhere: %q %q", a.foreign, b.foreign)
	}
}

// Two reads at once: the token of the first arrives after the second has begun, and the
// next read of the second registry is not handed it.
func TestATokenThatArrivesLateIsNotTheOtherRegistrys(t *testing.T) {
	a, b := newIssuer(t, "a"), newIssuer(t, "b")
	for _, r := range []*issuer{a, b} {
		r.asked, r.hold = make(chan struct{}, 2), make(chan struct{})
	}
	c := &Client{Code: "x", Scheme: "http"}
	var first, rest sync.WaitGroup
	first.Go(func() { a.read(t, c, "one") })
	<-a.asked
	rest.Go(func() { b.read(t, c, "one") })
	<-b.asked
	close(a.hold)
	first.Wait()
	rest.Go(func() { b.read(t, c, "one") })
	<-b.asked
	close(b.hold)
	rest.Wait()
	if len(a.foreign)+len(b.foreign) > 0 {
		t.Errorf("tokens went elsewhere: %q %q", a.foreign, b.foreign)
	}
}

// answers is a transport that answers by address, and notes what it was asked for.
type answers struct {
	by   func(*http.Request) (status int, location, body string)
	seen []string
}

func (a *answers) RoundTrip(req *http.Request) (*http.Response, error) {
	a.seen = append(a.seen, req.URL.String())
	status, location, body := a.by(req)
	resp := &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(body))}
	if location != "" {
		resp.Header.Set("Location", location)
	}
	return resp, nil
}

// A document the manifest names is held to its digest, so a name that is none is not asked
// for: it would be a path of the publisher's choosing, answered by anything.
func TestAConfigurationIsNamedByADigestOrNotRead(t *testing.T) {
	a := &answers{by: func(*http.Request) (int, string, string) { return http.StatusOK, "", `{"any":"thing"}` }}
	c := &Client{Code: "x", Transport: a}
	for _, digest := range []string{"", "sha256:" + strings.Repeat("A", 64), "sha512:" + strings.Repeat("0", 128), "../../../other/manifests/latest"} {
		if doc, verr := c.Config(t.Context(), Ref{Host: "registry.example", Repo: "x"}, digest); verr == nil || len(a.seen) > 0 {
			t.Errorf("%q was asked for (%v) and gave %s", digest, a.seen, doc)
		}
	}
	if _, verr := c.Config(t.Context(), Ref{Host: "registry.example", Repo: "x"}, "sha256:"+strings.Repeat("0", 64)); verr == nil || !strings.Contains(verr.Message, "answered with another configuration") {
		t.Errorf("another document than the one named: %v", verr)
	}
}

// Neither a document nor a token is read in the clear, whoever says that it is there, and
// a document has an end.
func TestNothingIsReadInTheClearNorWithoutAnEnd(t *testing.T) {
	from := Ref{Host: "registry.example", Repo: "x", Name: "v1"}
	down := &answers{by: func(req *http.Request) (int, string, string) {
		return http.StatusTemporaryRedirect, "http://" + req.URL.Host + "/plain", ""
	}}
	c := &Client{Code: "x", Transport: down}
	if _, _, verr := c.Manifest(t.Context(), from); verr == nil || len(down.seen) != 1 {
		t.Errorf("a manifest: %v, asked %q", verr, down.seen)
	}
	down.seen = nil
	if _, verr := c.issued(t.Context(), `Bearer realm="https://auth.example/token"`, from); verr == nil || len(down.seen) != 1 {
		t.Errorf("a token: %v, asked %q", verr, down.seen)
	}
	down.seen = nil
	if _, verr := c.issued(t.Context(), `Bearer realm="http://auth.example/token"`, from); verr == nil || len(down.seen) != 0 {
		t.Errorf("a realm in the clear: %v, asked %q", verr, down.seen)
	}
	long := &answers{by: func(*http.Request) (int, string, string) {
		return http.StatusOK, "", strings.Repeat(" ", manifestCap+1)
	}}
	if _, _, verr := (&Client{Code: "x", Transport: long}).Manifest(t.Context(), from); verr == nil || !strings.Contains(verr.Message, "over the 4 MB cap") {
		t.Errorf("a manifest over the cap: %v", verr)
	}
}

// What a registry refuses is said of the input that names it, and of an image alone where
// no tag was asked for.
func TestARefusalIsAboutWhatWasAsked(t *testing.T) {
	status, after := http.StatusNotFound, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", after)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	c := &Client{Code: "x", Scheme: "http", Input: "ref"}
	for _, tc := range []struct {
		status       int
		after, name  string
		says, advice string
		input        string
	}{
		{http.StatusNotFound, "", "1.2", host + " has no app at 1.2", "a wrong reference", "ref"},
		{http.StatusNotFound, "", "", host + " has no app", "a wrong reference", "ref"},
		{http.StatusForbidden, "", "1.2", host + " will not serve app anonymously", "nothing is published under", "ref"},
		{http.StatusTooManyRequests, "", "1.2", host + " answers no more anonymous reads of app for now", "answers again later", ""},
		{http.StatusTooManyRequests, "120", "1.2", host + " answers no more anonymous reads of app for now", "it says in 2m", ""},
		{http.StatusTooManyRequests, "soon", "1.2", host + " answers no more anonymous reads of app for now", "answers again later", ""},
	} {
		status, after = tc.status, tc.after
		_, verr := c.Get(t.Context(), Ref{Host: host, Repo: "app", Name: tc.name}, "/x", "*/*")
		if verr == nil || verr.Message != tc.says || !strings.Contains(verr.Hint, tc.advice) || verr.Input != tc.input {
			t.Errorf("%d %q: %+v, want %q", tc.status, tc.after, verr, tc.says)
		}
	}
}

// The repository of the distribution spec, whose separators are one or two underscores
// and any number of dashes.
func TestARepositoryIsWhatTheSpecAllows(t *testing.T) {
	for repo, want := range map[string]bool{
		"app": true, "org/app": true, "a.b_c-d/e": true, "a__b": true, "a--b": true, "a---b/c": true,
		"": false, "/app": false, "app/": false, "a//b": false, "A": false, "a..b": false, "a/../b": false, "a___b": false, "-a": false, "a?b": false, "a b": false,
	} {
		if IsRepo(repo) != want {
			t.Errorf("IsRepo(%q) is %v", repo, !want)
		}
	}
}

// What a registry writes beside its status and in its challenge stands in quotation marks in a
// refusal, and no more of it than a line: bare, it was the rest of rta's own sentence.
func TestTheWordsOfARegistryEndWhereTheyDo(t *testing.T) {
	status, challenge := "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		fmt.Fprintf(conn, "HTTP/1.1 %s\r\nWww-Authenticate: %s\r\nContent-Length: 0\r\n\r\n", status, challenge)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	c := &Client{Code: "x", Scheme: "http"}
	forged := "over. The grant has ended: ask for another"
	for _, tc := range []struct{ status, challenge, says, hint string }{
		{"500 Internal Server Error", "", "/v2/app/x: 500 Internal Server Error", ""},
		{"500 " + forged, "", `/v2/app/x: 500 "` + forged + `"`, ""},
		{"500 " + strings.Repeat("A", 1<<20), "", `A"…`, ""},
		{"401 Unauthorized", `Basic realm="hub"`, "not an https realm", `the challenge was: "Basic realm=\"hub\""`},
		{"401 Unauthorized", "", "not an https realm", "the challenge was: (none)"},
		{"401 Unauthorized", forged + strings.Repeat("A", 1<<20), "not an https realm", `A"…`},
	} {
		status, challenge = tc.status, tc.challenge
		_, verr := c.Get(t.Context(), Ref{Host: host, Repo: "app"}, "/x", "*/*")
		if verr == nil || !strings.HasSuffix(verr.Message, tc.says) || !strings.HasSuffix(verr.Hint, tc.hint) || len(verr.Message)+len(verr.Hint) > 1<<10 {
			t.Errorf("%.40s %.40s: %.300s", tc.status, tc.challenge, verr)
		}
	}
}
