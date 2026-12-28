package plugin

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// redirecting is a server that answers /from with status to location, and
// /to with what it was sent, counting the requests that reached /to.
func redirecting(t *testing.T, status int, location func(self string) string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var reached atomic.Int32
	var self string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/from":
			http.Redirect(w, r, location(self), status)
		default:
			reached.Add(1)
			body, _ := io.ReadAll(r.Body)
			_, _ = io.WriteString(w, r.Method+" "+string(body)+" "+r.Header.Get("X-Token"))
		}
	}))
	self = srv.URL
	t.Cleanup(srv.Close)
	return srv, &reached
}

// call sends method with body and a credential header to url through a client
// that follows p, and answers what came back or the refusal.
func call(t *testing.T, p RedirectPolicy, method, url, body string) (string, *RedirectRefusal) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Token", "s3cret")
	// Bounded, so a policy that stopped refusing a loop fails here rather
	// than following it for as long as the test may run: a client with a
	// CheckRedirect of its own has no cap but the one that function keeps.
	resp, err := (&http.Client{CheckRedirect: p.CheckRedirect, Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		var refusal *RedirectRefusal
		if !errors.As(err, &refusal) {
			t.Fatalf("not a refusal: %v", err)
		}
		return "", refusal
	}
	defer func() { _ = resp.Body.Close() }()
	got, _ := io.ReadAll(resp.Body)
	return string(got), nil
}

// The same origin is followed, a GET as a base path or trailing slash behind a
// proxy sends one, and a write a 307 sends on with its method and body.
func TestARedirectWithinTheOriginIsFollowed(t *testing.T) {
	srv, _ := redirecting(t, http.StatusMovedPermanently, func(self string) string { return self + "/to" })
	if got, refused := call(t, RedirectSameOrigin, http.MethodGet, srv.URL+"/from", ""); refused != nil || got != "GET  s3cret" {
		t.Fatalf("got %q, refused %v", got, refused)
	}
	srv, _ = redirecting(t, http.StatusTemporaryRedirect, func(self string) string { return self + "/to" })
	if got, refused := call(t, RedirectSameOrigin, http.MethodPut, srv.URL+"/from", "the write"); refused != nil ||
		got != "PUT the write s3cret" {
		t.Fatalf("got %q, refused %v", got, refused)
	}
}

// A write answered 301, 302 or 303 would go out again as a GET without its
// body and report success; it is refused before it is sent.
func TestAWriteARedirectWouldTurnIntoAReadIsRefused(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther} {
		srv, reached := redirecting(t, status, func(self string) string { return self + "/to" })
		_, refused := call(t, RedirectSameOrigin, http.MethodPut, srv.URL+"/from", "the write")
		if refused == nil || refused.Reason != RedirectRewrite || refused.Status != status || refused.Method != http.MethodPut {
			t.Fatalf("%d: refused %+v", status, refused)
		}
		if reached.Load() != 0 {
			t.Errorf("%d: the rewritten request went out", status)
		}
	}
}

// A client whose writes carry a credential follows a read as any other does, and sends
// no write again, whichever status asks for it and to the address it already goes to
// as well: a 307 would hand the whole of it to a path the server chose. A redirect
// that leaves the address is refused for that first, which says more.
func TestAWriteThatCarriesACredentialIsSentOnce(t *testing.T) {
	statuses := []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect}
	for _, status := range statuses {
		srv, reached := redirecting(t, status, func(self string) string { return self + "/to" })
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			if _, refused := call(t, RedirectReads, method, srv.URL+"/from", ""); refused != nil {
				t.Errorf("%d, %s: refused %+v, want it followed", status, method, refused)
			}
		}
		if n := reached.Swap(0); n != 2 {
			t.Errorf("%d: %d reads arrived, want both", status, n)
		}
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			_, refused := call(t, RedirectReads, method, srv.URL+"/from", "client_secret")
			if refused == nil || refused.Reason != RedirectPolicyNever || refused.Method != method || refused.Status != status {
				t.Errorf("%d, %s: refused %+v, want it for the policy", status, method, refused)
			}
		}
		if n := reached.Load(); n != 0 {
			t.Errorf("%d: %d writes went out again", status, n)
		}
	}
	away, _ := redirecting(t, http.StatusTemporaryRedirect, func(string) string { return "http://127.0.0.1:1/to" })
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if _, refused := call(t, RedirectReads, method, away.URL+"/from", ""); refused == nil || refused.Reason != RedirectElsewhere {
			t.Errorf("%s, to another address: refused %+v, want it for the address", method, refused)
		}
	}
}

// Another address is refused, so the credential never reaches it; the path
// and query of where it pointed are not kept, since a sign-in redirect's can
// carry a token.
func TestARedirectToAnotherAddressIsRefusedAndKeepsNoPath(t *testing.T) {
	other, reached := redirecting(t, http.StatusFound, nil)
	srv, _ := redirecting(t, http.StatusFound, func(string) string { return other.URL + "/to?code=abc" })
	_, refused := call(t, RedirectSameOrigin, http.MethodGet, srv.URL+"/from", "")
	if refused == nil || refused.Reason != RedirectElsewhere {
		t.Fatalf("refused %+v", refused)
	}
	if reached.Load() != 0 {
		t.Error("the other address was reached, with the credential")
	}
	if refused.To.String() != other.URL || strings.Contains(refused.Error(), "code=abc") {
		t.Errorf("the refusal kept more than the origin: %v", refused)
	}
}

// A host written with a letter that folds to one of its own in Unicode is another host:
// net/http asks a proxy for it by its xn-- name, and every header but Authorization and
// the cookies went along.
func TestARedirectToAHostThatOnlyLooksTheSameIsRefused(t *testing.T) {
	const base = "http://keystone.internal"
	for location, want := range map[string]RedirectReason{
		"http://%E2%84%AAeystone.internal/v3":  RedirectElsewhere,
		"http://key%C5%BFtone.internal/v3":     RedirectElsewhere,
		"https://%E2%84%AAeystone.internal/v3": RedirectElsewhere,
		"https://KEYSTONE.internal/v3":         RedirectUpgrade,
	} {
		var requests []string
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests = append(requests, r.RequestURI)
			if len(requests) == 1 {
				w.Header().Set("Location", location)
				w.WriteHeader(http.StatusTemporaryRedirect)
			}
		}))
		t.Cleanup(proxy.Close)
		useProxy(t, proxy.URL)
		req := asked(map[string]any{"url": base})
		client, verr := vaultService.HTTPClient(req)
		if verr != nil {
			t.Fatal(verr)
		}
		sent, err := http.NewRequest(http.MethodPost, base+"/v3", strings.NewReader("a password"))
		if err != nil {
			t.Fatal(err)
		}
		sent.Header.Set("X-Auth-Token", "s3cret")
		resp, err := client.Do(sent)
		if err == nil {
			_ = resp.Body.Close()
		}
		var refused *RedirectRefusal
		if !errors.As(err, &refused) || refused.Reason != want {
			t.Errorf("%s: %v, want a refusal for reason %d", location, err, want)
			continue
		}
		if len(requests) != 1 {
			t.Errorf("%s: the proxy was asked for %q", location, requests)
		}
		if hint := vaultService.Refusal(req, err); !strings.Contains(hint.Message, strings.TrimSuffix(location, "/v3")) {
			t.Errorf("%s: refused as %q, want the address as it was written", location, hint.Message)
		}
	}
}

// http to https on the same host is an upgrade, refused since the call already
// crossed in the clear; https to http is refused always; a loop after five; and
// a client that follows none, any redirect.
func TestEveryOtherRedirectIsRefusedForItsReason(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/to", http.StatusFound)
	}))
	t.Cleanup(tlsSrv.Close)
	upgrade, _ := redirecting(t, http.StatusMovedPermanently, func(string) string { return tlsSrv.URL + "/to" })
	loop, _ := redirecting(t, http.StatusFound, func(self string) string { return self + "/from" })
	plain, _ := redirecting(t, http.StatusFound, func(self string) string { return self + "/to" })

	if _, refused := call(t, RedirectSameOrigin, http.MethodGet, upgrade.URL+"/from", ""); refused == nil || refused.Reason != RedirectUpgrade {
		t.Errorf("upgrade: %+v", refused)
	}
	client := tlsSrv.Client()
	client.CheckRedirect = RedirectSameOrigin.CheckRedirect
	if _, err := client.Get(tlsSrv.URL + "/from"); !isReason(err, RedirectDowngrade) {
		t.Errorf("downgrade: %v", err)
	}
	if _, refused := call(t, RedirectSameOrigin, http.MethodGet, loop.URL+"/from", ""); refused == nil || refused.Reason != RedirectLoop {
		t.Errorf("loop: %+v", refused)
	}
	if _, refused := call(t, RedirectNever, http.MethodGet, plain.URL+"/from", ""); refused == nil || refused.Reason != RedirectPolicyNever {
		t.Errorf("never: %+v", refused)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func isReason(err error, reason RedirectReason) bool {
	var refusal *RedirectRefusal
	return errors.As(err, &refusal) && refusal.Reason == reason
}

// A refusal names the setting the way its reader changes it, opens on why the
// product redirects where it is told, and says the forward is why when the call
// went through one.
func TestARefusalSaysWhatToChangeWhereTheReaderChangesIt(t *testing.T) {
	refusal := &RedirectRefusal{Status: 307, Method: "GET", Reason: RedirectElsewhere,
		From: mustURL(t, "https://vault-0.internal:8200"), To: mustURL(t, "https://vault-1.internal:8200")}
	cli := asked(map[string]any{"url": "https://vault-0.internal:8200"})
	verr := refusal.Refusal(cli, "vault", "url", "")
	if verr.Code != "vault.redirect.refused" ||
		verr.Message != "https://vault-0.internal:8200 answered with a redirect to https://vault-1.internal:8200, another address, which rta does not follow" ||
		!strings.HasPrefix(verr.Hint, "if the service answers there, what reaches it is --url https://vault-1.internal:8200;") {
		t.Errorf("direct: %+v", verr)
	}
	const cause = "a standby names the active node this way"
	if got := refusal.Refusal(cli, "vault", "url", cause); got.Hint != cause+"; "+verr.Hint {
		t.Errorf("with the product's cause: %q, want it in front of %q", got.Hint, verr.Hint)
	}
	forward := cli.WithProfile("prod", TunnelKube)
	if verr := refusal.Refusal(forward, "vault", "url", cause); !strings.HasPrefix(verr.Hint, cause+"; ") ||
		!strings.Contains(verr.Hint, "outside the forward the profile opened") ||
		!strings.Contains(verr.Message, "profile prod") {
		t.Errorf("through a forward: %+v", verr)
	}
	if verr := refusal.Refusal(cli.WithSurface(SurfaceMCP), "vault", "url", ""); !strings.HasPrefix(verr.Hint, "if the service answers there, what reaches it is the operator's `url` set to https://vault-1.internal:8200;") {
		t.Errorf("elsewhere, to an agent: %q", verr.Hint)
	}
	upgrade := &RedirectRefusal{Status: 301, Method: "GET", Reason: RedirectUpgrade,
		From: mustURL(t, "http://sso.internal"), To: mustURL(t, "https://sso.internal")}
	sso := asked(map[string]any{"url": "http://sso.internal"}).WithSurface(SurfaceMCP)
	if verr := upgrade.Refusal(sso, "keycloak", "url", ""); !strings.HasPrefix(verr.Hint, "the operator's `url` set to https://sso.internal reaches it directly") {
		t.Errorf("to an agent: %q", verr.Hint)
	}
}

// moving is a server that answers a path in moves with a redirect to where it
// says, and the refusal of a GET of path from it, asked with url set to the
// server and base.
func moving(t *testing.T, base, path string, moves func(self string) map[string]string) (self string, verr *view.Error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to, ok := moves("http://" + r.Host)[r.URL.EscapedPath()]
		if !ok {
			t.Errorf("asked for %s", r.URL)
		}
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusPermanentRedirect)
	}))
	t.Cleanup(srv.Close)
	_, refused := call(t, RedirectSameOrigin, http.MethodGet, srv.URL+path, "")
	if refused == nil {
		t.Fatalf("%s was not refused", path)
	}
	return srv.URL, refused.Refusal(asked(map[string]any{"url": srv.URL + base}), "weather", "url", "")
}

// A service that moved is named by the whole url to give instead, with the base
// path it has at the new address: typed as it was offered, a url without it, or
// with the path it had before, reached a server with nothing to read. The path
// is read from the one the call first asked for, since a redirect within the
// address was followed and may have changed it already.
func TestAServiceThatMovedIsOfferedByItsWholeURL(t *testing.T) {
	const item = "/items/a%2Fb"
	for _, tc := range []struct{ name, base, sent, now string }{
		{"the same path", "/api/v4", "/api/v4" + item, "/api/v4"},
		{"no base path", "", item, ""},
		{"a slash after the setting", "/api/v4/", "/api/v4" + item, "/api/v4"},
		{"a slash after the path", "/api/v4", "/api/v4" + item + "/", "/api/v4"},
		{"a base path gained", "/api/v4", "/dev/api/v4" + item, "/dev/api/v4"},
		{"a base path lost", "/dev/api/v4", "/api/v4" + item, "/api/v4"},
		{"no base path any more", "/api/v4", item, ""},
		{"another base path, escaped", "/v3", "/my%20identity/v3" + item, "/my%20identity/v3"},
	} {
		asked := strings.TrimRight(tc.base, "/") + item
		for _, hops := range []struct {
			name  string
			moves func(self string) map[string]string
			at    func(self string) string
		}{
			{"to https", func(self string) map[string]string {
				return map[string]string{asked: strings.Replace(self, "http:", "https:", 1) + tc.sent + "?sig=s3cret"}
			}, func(self string) string { return strings.Replace(self, "http:", "https:", 1) }},
			{"to another host", func(string) map[string]string {
				return map[string]string{asked: "https://moved.internal" + tc.sent + "?sig=s3cret"}
			}, func(string) string { return "https://moved.internal" }},
			{"to https, after a redirect that was followed", func(self string) map[string]string {
				if tc.sent == asked {
					return map[string]string{asked: strings.Replace(self, "http:", "https:", 1) + tc.sent}
				}
				return map[string]string{asked: tc.sent, tc.sent: strings.Replace(self, "http:", "https:", 1) + tc.sent}
			}, func(self string) string { return strings.Replace(self, "http:", "https:", 1) }},
		} {
			self, verr := moving(t, tc.base, asked, hops.moves)
			want := "--url " + hops.at(self) + tc.now
			if at := strings.Index(verr.Hint, want); at < 0 || !strings.ContainsAny(verr.Hint[at+len(want):at+len(want)+1], " ;") {
				t.Errorf("%s, %s: hint %q, want it to offer %s", tc.name, hops.name, verr.Hint, want)
			}
			if strings.Contains(verr.Message+verr.Hint, "s3cret") {
				t.Errorf("%s, %s: the refusal repeats the query: %s — %s", tc.name, hops.name, verr.Message, verr.Hint)
			}
		}
	}
}

// A server that sends a call on under a name of its own, as for a repository
// that was renamed, has not moved while the path stays under the base: sent on
// to https on the same host after that, the base is the one it had. Another
// host's path that only begins the same says nothing.
func TestAPathStillUnderTheBaseKeepsIt(t *testing.T) {
	const renamed, now = "/api/v3/repos/old/name", "/api/v3/repositories/7"
	self, verr := moving(t, "/api/v3", renamed, func(self string) map[string]string {
		return map[string]string{renamed: now, now: strings.Replace(self, "http:", "https:", 1) + now}
	})
	if want := "--url " + strings.Replace(self, "http:", "https:", 1) + "/api/v3 reaches it directly"; !strings.HasPrefix(verr.Hint, want) {
		t.Errorf("renamed, then to https: hint %q, want %q", verr.Hint, want)
	}
	if _, verr := moving(t, "/api/v3", renamed, func(string) map[string]string {
		return map[string]string{renamed: "https://sso.internal/api/v3/login"}
	}); !strings.Contains(verr.Hint, "the path changed too") || strings.Contains(verr.Hint, "sso.internal") {
		t.Errorf("another host: hint %q, want no url offered", verr.Hint)
	}
}

// A redirect to a path that is not the service's, as to a page that signs
// somebody in, does not say where the service is. The refusal says that the
// path changed too and offers no url, since the one it could make up is wrong;
// and it does not repeat the path, which holds what that page was handed.
func TestARedirectToAnotherPathOffersNoURL(t *testing.T) {
	for _, tc := range []struct{ name, base, asked, sent string }{
		{"a sign-in page", "/api/v4", "/api/v4/items", "/sign_in/s3cret"},
		{"a page of the same name's end", "/api/v4", "/api/v4/items", "/s3cret-items"},
		{"asked for the base itself", "/api/v4", "/api/v4", "/s3cret"},
		{"asked beside the base", "/api/v4", "/api/graphql", "/s3cret/graphql"},
		{"asked at a path the base only begins", "/api", "/apis/items", "/s3cret/items"},
		{"a sign-in page, for a setting with no base path", "", "/v1/items", "/s3cret"},
	} {
		for name, to := range map[string]func(self string) string{
			"to https":        func(self string) string { return strings.Replace(self, "http:", "https:", 1) },
			"to another host": func(string) string { return "https://sso.internal" },
		} {
			self, verr := moving(t, tc.base, tc.asked, func(self string) map[string]string {
				return map[string]string{tc.asked: to(self) + tc.sent}
			})
			if !strings.Contains(verr.Message, "a redirect to "+to(self)) || !strings.Contains(verr.Hint, "the path changed too") ||
				!strings.Contains(verr.Hint, "--url") || strings.Contains(verr.Hint, to(self)) || strings.Contains(verr.Hint, "directly") {
				t.Errorf("%s, %s: %s — %s, want the path said to have changed and no url offered", tc.name, name, verr.Message, verr.Hint)
			}
			if strings.Contains(verr.Message+verr.Hint, "s3cret") {
				t.Errorf("%s, %s: the refusal repeats the path: %s — %s", tc.name, name, verr.Message, verr.Hint)
			}
		}
	}
}

// A path beside the base that did not change says that the base did not
// either; and a setting that holds no url says nothing of the base, so none is
// offered and nothing is claimed of the path.
func TestTheBaseIsReadFromTheSetting(t *testing.T) {
	beside := func(self string) map[string]string {
		return map[string]string{"/api/graphql": "https://moved.internal/api/graphql"}
	}
	if _, verr := moving(t, "/api/v4", "/api/graphql", beside); !strings.Contains(verr.Hint, "--url https://moved.internal/api/v4;") {
		t.Errorf("a path beside the base: hint %q", verr.Hint)
	}
	refused := &RedirectRefusal{Status: 307, Method: "GET", Reason: RedirectElsewhere, asked: "/v1/items", sent: "/v1/items",
		From: mustURL(t, "https://a.internal"), To: mustURL(t, "https://b.internal")}
	for _, value := range []string{"", "a.internal:9000", "10.0.0.5:9000"} {
		verr := refused.Refusal(asked(map[string]any{"address": value}), "weather", "address", "")
		if strings.Contains(verr.Hint, "b.internal") || strings.Contains(verr.Hint, "path") || !strings.Contains(verr.Hint, "--address") {
			t.Errorf("a setting holding %q: hint %q", value, verr.Hint)
		}
	}
}

// A redirect says where the service in the setting is only when that service
// sent it. A call a plugin made to another address, a log's storage or another
// service of the same cloud, says nothing of it: the url made of that redirect
// was the setting's path on a server that is not its own, and typed, the
// credential went there.
func TestAnotherServersRedirectOffersNoURL(t *testing.T) {
	const path = "/v2.1/servers"
	for name, to := range map[string]string{"to https": "https://127.0.0.1", "to another host": "https://blob.internal"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			at := to
			if name == "to https" {
				at = "https://" + r.Host
			}
			w.Header().Set("Location", at+path+"?sig=s3cret")
			w.WriteHeader(http.StatusPermanentRedirect)
		}))
		t.Cleanup(srv.Close)
		_, refused := call(t, RedirectSameOrigin, http.MethodGet, srv.URL+path, "")
		if refused == nil {
			t.Fatalf("%s: not refused", name)
		}
		for _, setting := range []string{"http://keystone.internal/v3", strings.Replace(srv.URL, "http:", "https:", 1) + "/v3"} {
			verr := refused.Refusal(asked(map[string]any{"url": setting}), "weather", "url", "")
			if !strings.HasPrefix(verr.Hint, "the call did not go to the address --url holds, so the redirect does not say what --url has to be instead") ||
				strings.Contains(verr.Hint, "https://") || strings.Contains(verr.Hint, "/v3") {
				t.Errorf("%s, --url %s: hint %q, want no url offered", name, setting, verr.Hint)
			}
		}
	}
	// The same address is the same however it is spelled.
	refused := &RedirectRefusal{Status: 308, Method: "GET", Reason: RedirectUpgrade, asked: path, sent: path,
		From: mustURL(t, "http://front.internal"), To: mustURL(t, "https://front.internal")}
	if verr := refused.Refusal(asked(map[string]any{"url": "http://FRONT.internal:80/v2.1"}), "weather", "url", ""); !strings.HasPrefix(verr.Hint, "--url https://front.internal/v2.1 reaches it directly") {
		t.Errorf("the address in another spelling: hint %q", verr.Hint)
	}
}

// What is offered is a url the setting takes: a redirect to an address with no
// host, or of another scheme, leads to no service, and is offered as none.
func TestNoURLIsOfferedThatTheSettingWouldRefuse(t *testing.T) {
	for _, to := range []string{"https:///api/items", "ftp://moved.internal/api/items", "https://:8443/api/items", "mailto:ann@moved.internal"} {
		_, verr := moving(t, "/api", "/api/items", func(string) map[string]string { return map[string]string{"/api/items": to} })
		if !strings.HasPrefix(verr.Hint, "that is no http:// or https:// address with a host, so the redirect does not say what --url has to be instead") {
			t.Errorf("to %s: hint %q, want no url offered", to, verr.Hint)
		}
	}
}

// A plugin that knows what its setting has to hold better than the paths say,
// since it asks somewhere its setting does not spell, puts that in To, and the
// refusal offers it as it was put, wherever the call went.
func TestAURLThePluginWorkedOutIsOfferedAsItIs(t *testing.T) {
	refused := &RedirectRefusal{Status: 308, Method: "GET", Reason: RedirectUpgrade, asked: "/identity/v3/auth/tokens", sent: "/identity/v3/auth/tokens",
		From: mustURL(t, "http://front.internal"), To: mustURL(t, "https://front.internal/my%2Fidentity/v3")}
	const want = "--url https://front.internal/my%2Fidentity/v3 "
	for _, setting := range []string{"http://front.internal/identity", "http://other.internal"} {
		if verr := refused.Refusal(asked(map[string]any{"url": setting}), "weather", "url", ""); !strings.HasPrefix(verr.Hint, want) {
			t.Errorf("--url %s: hint %q, want it to offer %s", setting, verr.Hint, want)
		}
	}
	refused.To = mustURL(t, "ftp://front.internal/identity/v3")
	if verr := refused.Refusal(asked(map[string]any{"url": "http://front.internal"}), "weather", "url", ""); strings.Contains(verr.Hint, "ftp:") {
		t.Errorf("an address the setting would refuse is offered: %q", verr.Hint)
	}
}
