package redirect

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// A redirect is followed to any host and refused down to plain http or when it
// would turn a write into a read; nothing is sent to the address refused.
func TestARedirectIsFollowedAnywhereButDownToPlainHTTPOrOffAWrite(t *testing.T) {
	var plainHits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plainHits.Add(1)
		_, _ = io.WriteString(w, "plain")
	}))
	t.Cleanup(plain.Close)
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, r.Method+" "+string(body))
	}))
	t.Cleanup(other.Close)
	start := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/elsewhere":
			http.Redirect(w, r, other.URL+"/landed", http.StatusFound)
		case "/down":
			http.Redirect(w, r, plain.URL+"/landed", http.StatusFound)
		case "/kept":
			http.Redirect(w, r, other.URL+"/landed", http.StatusTemporaryRedirect)
		case "/rewritten":
			http.Redirect(w, r, other.URL+"/landed", http.StatusFound)
		}
	}))
	t.Cleanup(start.Close)
	// Both test servers' certificates, as a client of this machine would
	// trust a real host's.
	pool := start.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	pool.AddCert(other.Certificate())
	client := start.Client()
	client.CheckRedirect = Follow

	do := func(method, path, body string) (string, error) {
		req, err := http.NewRequest(method, start.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		return string(got), nil
	}
	if got, err := do(http.MethodGet, "/elsewhere", ""); err != nil || got != "GET " {
		t.Errorf("another https host = %q, %v; want it followed", got, err)
	}
	if got, err := do(http.MethodPost, "/kept", "q"); err != nil || got != "POST q" {
		t.Errorf("a 307 on a POST = %q, %v; want the POST and its body followed", got, err)
	}
	if _, err := do(http.MethodGet, "/down", ""); err == nil || !strings.Contains(err.Error(), "over plain http") {
		t.Errorf("https down to http = %v, want it refused", err)
	}
	if _, err := do(http.MethodPost, "/rewritten", "q"); err == nil || !strings.Contains(err.Error(), "again as a GET") {
		t.Errorf("a 302 on a POST = %v, want it refused", err)
	}
	if n := plainHits.Load(); n != 0 {
		t.Errorf("%d requests went to the plain address", n)
	}
}

// DNS is blind to the case of its own letters, and of no others: the Kelvin sign folds
// to a k and the long s to an s in Unicode, and each is asked for as another name.
func TestAHostIsTheSameInAnyCaseOfItsOwnLetters(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"keystone.corp", "KeyStone.CORP:8443", true},
		{"keystone.corp", "\u212aeystone.corp", false},
		{"keystone.corp", "key\u017ftone.corp", false},
		{"keystone.corp", "keystone.cor", false},
		{"keystone.corp", "keystone.corq", false},
		{"keystone.corp", "keystone.corp.example", false},
		{"a@b", "a`b", false},
		{"a[b", "a{b", false},
		{"b\u00fccher.corp", "B\u00fcCHER.corp", true},
		{"b\u00fccher.corp", "b\u00dccher.corp", false},
		{"[fe80::a]", "[FE80::A]:443", true},
	} {
		if got := SameHost(&url.URL{Host: c.a}, &url.URL{Host: c.b}); got != c.same {
			t.Errorf("SameHost(%q, %q) = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

// What a refusal names is where the redirect came from and went, never the
// path or query, where a signed download carries its token.
func TestARefusalNamesNoPathOrQuery(t *testing.T) {
	from, _ := http.NewRequest(http.MethodGet, "https://releases.example/asset?sig=SECRET", nil)
	to, _ := http.NewRequest(http.MethodGet, "http://blobs.example/x?token=SECRET", nil)
	err := Follow(to, []*http.Request{from})
	if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "http://blobs.example") {
		t.Errorf("refusal = %v", err)
	}
}

// Where a download was sent is an address that carries its own signature, so
// what went wrong there is told by its host alone: a proxy that lets the first
// host through and not the second is a rule somebody has to add for the second.
// An address that does not parse is not told at all.
func TestAnErrorThatOnlyHoldsTheWordsOfAnotherIsNotIt(t *testing.T) {
	for _, words := range []string{`malformed HTTP response "x"`, `bad Content-Length "x"`} {
		err := &url.Error{Op: "Get", URL: "http://weather.internal", Err: errors.New("the server said: " + words)}
		if NotHTTP(err) || Garbled(err) {
			t.Errorf("%v is read as net/http's own", err)
		}
	}
	if NotHTTP(nil) || Garbled(nil) {
		t.Error("no failure is one of an answer")
	}
}

func TestTheCauseOfAFailureNamesTheHostItWasSentToAndNoMore(t *testing.T) {
	const gone = "http://127.0.0.1:1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to := gone + "/SECRET/blob?sig=SECRET"
		switch r.URL.Path {
		case "/within":
			to = "/dropped?sig=SECRET"
		case "/dropped":
			panic(http.ErrAbortHandler)
		case "/unread":
			to = "http://blobs.example:SECRET/"
		case "/garbled", "/other":
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			if r.URL.Path == "/other" {
				_, _ = io.WriteString(conn, "-ERR SECRET is no command\r\n")
			} else {
				_, _ = io.WriteString(conn, "HTTP/1.1 302 Found\r\nLocation: "+to+"\x01\r\n\r\n")
			}
			_ = conn.Close()
			return
		}
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	for path, says := range map[string]string{
		"/other":   "the answer is not HTTP",
		"/gone":    "redirected to " + gone + ": dial tcp",
		"/within":  "EOF",
		"/unread":  "the answer is a redirect to an address that does not parse",
		"/garbled": "the answer holds a header that does not parse",
	} {
		resp, err := Client().Get(srv.URL + path)
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("%s was answered", path)
		}
		if !strings.Contains(err.Error(), "SECRET") {
			t.Fatalf("%s: %v holds nothing to leave out", path, err)
		}
		if told := Cause(srv.URL+path, err).Error(); strings.Contains(told, "SECRET") || !strings.HasPrefix(told, says) {
			t.Errorf("%s: told as %q", path, told)
		}
	}
}

// Nothing was asked where a refused redirect leads, so that host did not fail,
// and the policy's own words say where the redirect came from and went.
func TestARefusedRedirectIsNotAFailureWhereItLeads(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://blobs.example/x?sig=SECRET", http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	client := srv.Client()
	client.CheckRedirect = Follow
	resp, err := client.Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("followed down to plain http")
	}
	if told := Cause(srv.URL, err).Error(); !strings.HasPrefix(told, srv.URL+" answered with a redirect to http://blobs.example, ") {
		t.Errorf("told as %q", told)
	}
}

// A caller asks the cause what it was, a deadline or an answer, as it would
// ask the failure itself.
func TestTheCauseIsStillTheErrorItWas(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:1/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := Client().Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("a canceled request was answered")
	}
	for _, asked := range []string{"http://127.0.0.1:1/", "http://blobs.example/"} {
		if cause := Cause(asked, err); !errors.Is(cause, context.Canceled) {
			t.Errorf("cause = %v, want it to be the cancelation", cause)
		}
	}
	if plain := errors.New("not a request's"); Cause("http://127.0.0.1:1/", plain) != plain {
		t.Errorf("an error that is no request's was changed")
	}
}

// A redirect is said where the request went to another address, and a port that is its
// scheme's own is not another one: a clone of https://host:443, which go-git calls as
// https://host, failed as "redirected to https://host".
func TestAnAddressIsAnotherByItsSchemeItsHostOrItsPort(t *testing.T) {
	for _, tc := range []struct{ asked, last, want string }{
		{"https://git.example:443/x", "https://git.example/x", ""},
		{"https://git.example/x", "https://git.example:443/x/info", ""},
		{"http://git.example:80/x", "http://git.example/x", ""},
		{"HTTPS://Git.example/x", "https://git.example/y", ""},
		{"https://[::1]:443/x", "https://[::1]/x", ""},
		{"https://git.example/x", "https://git.example:8443/x", "https://git.example:8443"},
		{"https://git.example:80/x", "https://git.example/x", "https://git.example"},
		{"http://git.example:443/x", "http://git.example/x", "http://git.example"},
		{"http://git.example/x", "https://git.example/x", "https://git.example"},
		{"https://git.example:443/x", "http://git.example:443/x", "http://git.example:443"},
		{"https://git.example/x", "https://blobs.example/x", "https://blobs.example"},
	} {
		if got := Elsewhere(tc.asked, tc.last); got != tc.want {
			t.Errorf("%s, then %s: %q, want %q", tc.asked, tc.last, got, tc.want)
		}
	}
}

// What stands beside the number of a status is the server's to write. The words that belong to
// the number are said as they are, and any other ends where a reader can see it does.
func TestTheWordsOfAStatusAreTheServersOwn(t *testing.T) {
	for sent, want := range map[string]string{
		"404 Not Found":         "404 Not Found",
		"404 NOT FOUND":         "404 Not Found",
		"404":                   "404 Not Found",
		"404 ":                  "404 Not Found",
		"520 ":                  "520",
		"520 Web Server Down":   `520 "Web Server Down"`,
		"404 The grant is over": `404 "The grant is over"`,
	} {
		code, err := strconv.Atoi(sent[:3])
		if err != nil {
			t.Fatal(err)
		}
		if got := StatusLine(&http.Response{StatusCode: code, Status: sent}); got != want {
			t.Errorf("%q is said as %s, want %s", sent, got, want)
		}
	}
	at, err := url.Parse("https://blobs.example/x")
	if err != nil {
		t.Fatal(err)
	}
	long := &http.Response{StatusCode: 500, Status: "500 " + strings.Repeat("A", 1<<20), Request: &http.Request{URL: at}}
	got := Status("https://registry.example/x", long)
	if len(got) > 300 || !strings.HasPrefix(got, `redirected to https://blobs.example: 500 "AAA`) || !strings.HasSuffix(got, `"…`) {
		t.Errorf("%d bytes: %.200s", len(got), got)
	}
}
