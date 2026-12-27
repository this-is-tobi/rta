package plugin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// weatherService is a Service whose `url` is no address alone, but the base its
// API answers under.
var weatherService = Service{Namespace: "weather", Product: "Weather", Reach: EndpointURL, Switch: TLSByScheme,
	Default: "https://weather.example/api/v3", URLForm: "the API's base, https://<host>/api/v3 for a server of your own"}

// What url holds is said wherever a reader has to write one: in its help, and in
// the refusal of one that cannot be used, by the setting's name as they change it.
// A Service that says none reads as it did.
func TestWhatTheURLHoldsIsSaidWhereOneIsWritten(t *testing.T) {
	if got, want := weatherService.Fields()[0].Help, "Weather URL, https:// for TLS — "+weatherService.URLForm; got != want {
		t.Errorf("url's help is %q, want %q", got, want)
	}
	if got := vaultService.Fields()[0].Help; got != "Vault URL, https:// for TLS" {
		t.Errorf("with nothing said, url's help is %q", got)
	}
	for _, raw := range []string{"weather.internal", "https://weather.internal:port", "https://", "https://a;b/api/v3",
		"https://ops:s3cret@weather.internal/api/v3", "https://weather.internal/api/v3?key=s3cret"} {
		for sf, named := range map[Surface]string{SurfaceCLI: "--url", SurfaceTUI: "the url box", SurfaceMCP: "the operator's `url` setting"} {
			_, verr := weatherService.Target(asked(map[string]any{"url": raw}).WithSurface(sf))
			if want := "; " + named + " is " + weatherService.URLForm; codeOf(verr) != "weather.url.invalid" || !strings.HasSuffix(verr.Hint, want) {
				t.Errorf("%s, %s: %+v, want weather.url.invalid ending %q", raw, sf, verr, want)
			} else if strings.Contains(verr.Message+verr.Hint, "s3cret") {
				t.Errorf("%s, %s: the refusal repeats the url: %+v", raw, sf, verr)
			}
		}
	}
	if _, verr := vaultService.Target(asked(map[string]any{"url": "https://"})); verr == nil || strings.Contains(verr.Hint, " is ;") ||
		!strings.HasSuffix(verr.Hint, ", http://127.0.0.1:8200 by default") {
		t.Errorf("with nothing said: %+v", verr)
	}
}

// What a url holds is the word of a Service that has one: said of an address, no
// refusal of it would ever be read.
func TestWhatAURLHoldsIsAURLServicesToSay(t *testing.T) {
	defer func() {
		if r := recover(); !strings.HasPrefix(fmt.Sprint(r), "plugin: Service ") {
			t.Errorf("recovered %v", r)
		}
	}()
	addressed := redisService
	addressed.URLForm = weatherService.URLForm
	addressed.Fields()
}

// serving is a server that answers with handler, closed with the test.
func serving(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

// refusedBy is svc's refusal of a GET of path from a server that answers it with
// a redirect to where to says, asked with url set to that server and base.
func refusedBy(t *testing.T, svc Service, base, path string, to func(self string) string, through ...Tunnel) *view.Error {
	t.Helper()
	srv := serving(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, to("http://"+r.Host), http.StatusTemporaryRedirect)
	})
	req := asked(map[string]any{"url": srv.URL + base})
	for _, tunnel := range through {
		req = req.WithProfile("lab", tunnel)
	}
	client, verr := svc.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	verr = svc.Refusal(req, calling(t, client, srv.URL+base+path))
	if codeOf(verr) != svc.Namespace+".redirect.refused" {
		t.Fatalf("%+v, want %s.redirect.refused", verr, svc.Namespace)
	}
	return verr
}

// A redirect that does not say where the service is now leaves its reader to
// write the url, so what a url holds is said beside it. Not beside one that gives
// the whole url, which would then read as one of two, nor through a forward,
// where url is the host's to fill. And a hint of the product's own keeps the
// place it had, in front of the url the redirect gave.
func TestARedirectThatSaysNoURLIsToldWhatOneHolds(t *testing.T) {
	secured := func(self string) string { return strings.Replace(self, "http:", "https:", 1) }
	const page, form = "/login?state=s3cret", "; --url is the API's base, https://<host>/api/v3 for a server of your own"
	never, hinted := weatherService, weatherService
	never.Redirects, hinted.RedirectHint = RedirectNever, "a mirror answers so: point url at the first one"
	for _, tc := range []struct {
		name    string
		svc     Service
		to      func(self string) string
		through []Tunnel
		says    string
		formed  bool
	}{
		{"another host's page", weatherService, func(string) string { return "https://sso.internal" + page }, nil, "the path changed too", true},
		{"a page over https", weatherService, func(self string) string { return secured(self) + page }, nil, "the path changed too", true},
		{"any, to a client that follows none", never, func(self string) string { return self + "/api/v3/items/" }, nil, "point --url at", true},
		{"another host, the path kept", weatherService, func(string) string { return "https://moved.internal/api/v3/items" }, nil,
			"--url https://moved.internal/api/v3;", false},
		{"over https, the path kept", weatherService, func(self string) string { return secured(self) + "/api/v3/items" }, nil,
			"/api/v3 reaches it directly", false},
		{"another host, through a forward", weatherService, func(string) string { return "https://sso.internal" + page },
			[]Tunnel{TunnelKube}, "outside the forward", false},
		{"over https, through a forward", weatherService, func(self string) string { return secured(self) + page },
			[]Tunnel{TunnelKube}, "`tunnel-tls: true`", false},
		{"another host, with a hint of the product's", hinted, func(string) string { return "https://sso.internal" + page }, nil,
			"a mirror answers so: point url at the first one — rta follows", false},
		{"nothing said", vaultService, func(string) string { return "https://sso.internal" + page }, nil, "the path changed too", false},
	} {
		verr := refusedBy(t, tc.svc, "/api/v3", "/items", tc.to, tc.through...)
		if !strings.Contains(verr.Hint, tc.says) || strings.Contains(verr.Hint, form) != tc.formed {
			t.Errorf("%s: hint %q, want %q, and what url holds said: %v", tc.name, verr.Hint, tc.says, tc.formed)
		}
		if strings.Contains(verr.Message+verr.Hint, "s3cret") {
			t.Errorf("%s: the refusal repeats the address: %+v", tc.name, verr)
		}
	}
}

// A client that follows none is redirected within the address it asked as often as
// away from it, and told of that one as of any other, its reader was sent to point
// url at the address it already held. What such a redirect can say is the base path,
// and it is offered where it does; and through a forward, whose end the host filled
// in, no setting is the reader's to change.
func TestARedirectWithinTheAddressIsNotSaidToLeadElsewhere(t *testing.T) {
	never := weatherService
	never.Redirects = RedirectNever
	within := func(path string) func(string) string {
		return func(self string) string { return self + path + "?state=s3cret" }
	}
	away := func(string) string { return "https://sso.internal/login?state=s3cret" }
	const point, connection = "point --url at the address the service answers on, base path included; --url is the API's base",
		"the profile's connection has to lead to where the service answers with no redirect"
	for _, tc := range []struct {
		name    string
		to      func(self string) string
		through []Tunnel
		within  bool
		says    string
	}{
		{"the base path moved", within("/v2/api/v3/items"), nil, true, "/v2/api/v3 reaches it directly"},
		{"a page that signs somebody in", within("/login"), nil, true, point},
		{"back to what was asked", within("/api/v3/items"), nil, true, point},
		{"within, through a forward", within("/v2/api/v3/items"), []Tunnel{TunnelSSH}, true, connection},
		{"away, through a forward", away, []Tunnel{TunnelSSH}, false, connection},
		{"away", away, nil, false, "point --url at the address the service answers on; --url is the API's base"},
	} {
		verr := refusedBy(t, never, "/api/v3", "/items", tc.to, tc.through...)
		if strings.Contains(verr.Message, "answered this GET with a redirect within its own address") != tc.within ||
			strings.Contains(verr.Message, "a redirect to https://sso.internal,") == tc.within {
			t.Errorf("%s: %q, want it said to be within the address: %v", tc.name, verr.Message, tc.within)
		}
		if !strings.Contains(verr.Hint, tc.says) || len(tc.through) > 0 && strings.Contains(verr.Hint, "--url") {
			t.Errorf("%s: hint %q, want %q", tc.name, verr.Hint, tc.says)
		}
		if told := verr.Message + verr.Hint; strings.Contains(told, "s3cret") || strings.Contains(told, "login") {
			t.Errorf("%s: the refusal repeats where it points: %+v", tc.name, verr)
		}
	}
}

// Where a read is followed and a write is not, the refusal of the write says why, or
// its reader has a redirect that works for every other call. The url comes first when
// the redirect gives it. One that leaves the address is told as any client's is, in
// the product's words too; and a client that follows none has a reason of its own,
// which the SDK does not make one up for.
func TestAWriteThatIsSentOnceSaysWhy(t *testing.T) {
	reads := weatherService
	reads.Redirects, reads.RedirectCause = RedirectReads, "a mirror names the first one"
	never := weatherService
	never.Redirects = RedirectNever
	const why = "what a POST carries can be a credential, so it is sent to the path asked for and to no other"
	direct := map[string]any{"url": "https://weather.internal/api/v3"}
	post := func(svc Service, to string) error {
		sent := &http.Request{Method: http.MethodPost, URL: mustURL(t, "https://weather.internal/api/v3/token")}
		next := &http.Request{Method: http.MethodPost, URL: mustURL(t, to), Response: &http.Response{StatusCode: http.StatusTemporaryRedirect}}
		return svc.Redirects.CheckRedirect(next, []*http.Request{sent})
	}
	for _, tc := range []struct {
		name string
		svc  Service
		req  Request
		to   string
		hint string
	}{
		{"the base path moved", reads, asked(direct), "https://weather.internal/v2/api/v3/token?state=s3cret",
			"--url https://weather.internal/v2/api/v3 reaches it directly — " + why},
		{"another page", reads, asked(direct), "https://weather.internal/login?state=s3cret",
			"point --url at the address the service answers on, base path included; --url is " + reads.URLForm + " — " + why},
		{"through a forward", reads, forwarded(direct), "https://weather.internal/login?state=s3cret",
			"the profile's connection has to lead to where the service answers with no redirect — " + why},
		{"to another address", reads, asked(direct), "https://first.internal/api/v3/token?state=s3cret",
			"a mirror names the first one; if the service answers there, what reaches it is --url https://first.internal/api/v3; " +
				"rta follows a redirect only within the address it was given, since a credential goes with every request"},
		{"to a client that follows none", never, asked(direct), "https://weather.internal/v2/api/v3/token?state=s3cret",
			"--url https://weather.internal/v2/api/v3 reaches it directly"},
	} {
		verr := tc.svc.Refusal(tc.req, post(tc.svc, tc.to))
		if codeOf(verr) != "weather.redirect.refused" || verr.Hint != tc.hint {
			t.Errorf("%s: %+v, hint %q, want %q", tc.name, verr, verr.Hint, tc.hint)
		}
	}
	at := mustURL(t, "https://archive.internal/token")
	elsewhere := &RedirectRefusal{Status: 307, Method: http.MethodPost, Reason: RedirectPolicyNever, policy: RedirectReads, From: at, To: at}
	if verr := reads.ElsewhereRefusal(asked(direct), at, "the catalog names it", elsewhere); verr.Hint != why+"; the catalog names it" {
		t.Errorf("a host no setting names: hint %q, want why and where it came from", verr.Hint)
	}
}

// Why this product sends a redirect opens every refusal it can be behind, in front
// of what that refusal offers and not in its place: behind a forward or a load
// balancer a standby answers as it does anywhere, and the reader was told only that
// the service redirects. A front that adds TLS, or answers a write as a read, is no
// doing of the product, and a client that follows none is told of every redirect.
func TestWhyAProductRedirectsIsSaidOfEveryRedirectItCanBeBehind(t *testing.T) {
	const cause = "a mirror answers what it cannot serve by naming the first one"
	mirrored := weatherService
	mirrored.RedirectCause = cause
	hinted := mirrored
	hinted.RedirectHint = "point url at the first one"
	direct := asked(map[string]any{"url": "https://weather.internal/api/v3"})
	through := forwarded(map[string]any{"url": "https://127.0.0.1:5000"})
	for _, tc := range []struct {
		name   string
		svc    Service
		req    Request
		reason RedirectReason
		to     string
		opens  bool
		says   string
	}{
		{"another address", mirrored, direct, RedirectElsewhere, "https://first.internal", true, "--url https://first.internal/api/v3;"},
		{"another address, and a hint", hinted, direct, RedirectElsewhere, "https://first.internal", true, "; point url at the first one — rta follows"},
		{"another address, through a forward", hinted, through, RedirectElsewhere, "https://first.internal", true, "outside the forward"},
		{"down to plain HTTP", mirrored, direct, RedirectDowngrade, "http://weather.internal", true, "theirs to fix"},
		{"a loop", mirrored, direct, RedirectLoop, "https://weather.internal", true, "redirects in a loop"},
		{"up to HTTPS", mirrored, direct, RedirectUpgrade, "https://weather.internal", false, "in the clear"},
		{"a write sent again as a read", mirrored, direct, RedirectRewrite, "https://weather.internal", false, "307 or 308"},
		{"a client that follows none", mirrored, direct, RedirectPolicyNever, "https://weather.internal", false, "point --url at"},
		{"nothing said", weatherService, direct, RedirectLoop, "https://weather.internal", false, "redirects in a loop"},
	} {
		at := "https://weather.internal"
		if tc.req.Tunnel() != TunnelNone {
			at = "https://127.0.0.1:5000"
		}
		verr := tc.svc.Refusal(tc.req, &RedirectRefusal{Status: http.StatusTemporaryRedirect, Method: http.MethodGet, Reason: tc.reason,
			From: mustURL(t, at), To: mustURL(t, tc.to), asked: "/api/v3/items", sent: "/api/v3/items"})
		if strings.HasPrefix(verr.Hint, cause+"; ") != tc.opens || strings.Contains(verr.Hint, cause) != tc.opens || !strings.Contains(verr.Hint, tc.says) {
			t.Errorf("%s: hint %q, want it to say %q, and why first: %v", tc.name, verr.Hint, tc.says, tc.opens)
		}
	}
}
