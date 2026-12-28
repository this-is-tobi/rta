package http

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// received serves one answer and keeps the request it was asked with.
func received(t *testing.T, status int, headers map[string]string) (*httptest.Server, *stdhttp.Request) {
	t.Helper()
	var got stdhttp.Request
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		got.Host, got.Header = r.Host, r.Header.Clone()
		for name, value := range headers {
			w.Header().Set(name, value)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func withHeaders(target string, headers ...string) plugin.Request {
	return req(map[string]any{"url": target, "header": headers})
}

// The help says it is repeatable, and the last one alone was sent.
func TestARepeatedHeaderIsSentEachTime(t *testing.T) {
	srv, got := received(t, 200, nil)
	asked := withHeaders(srv.URL, "X-Tag: one", "x-tag: two", "Accept: text/csv", "Accept: text/plain")
	if _, err := doRequest(context.Background(), "GET", asked); err != nil {
		t.Fatal(err)
	}
	if tags := got.Header.Values("X-Tag"); !slices.Equal(tags, []string{"one", "two"}) {
		t.Errorf("the server was sent X-Tag %q, want both", tags)
	}
	// The first takes the place of the default, and the second stands beside the first.
	if accept := got.Header.Values("Accept"); !slices.Equal(accept, []string{"text/csv", "text/plain"}) {
		t.Errorf("the server was sent Accept %q, want the two given and no default", accept)
	}
}

// net/http reads the host off the request and not off its headers, so one given as a
// header was shown by a dry run and never sent.
func TestAPersonsHostIsTheHostOfTheRequest(t *testing.T) {
	srv, got := received(t, 302, map[string]string{"Location": "http://elsewhere.example/"})
	for _, surface := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
		*got = stdhttp.Request{}
		v, err := doRequest(context.Background(), "GET", withHeaders(srv.URL, "host: shop.example:8080").WithSurface(surface))
		if err != nil {
			t.Fatal(err)
		}
		if got.Host != "shop.example:8080" {
			t.Errorf("on %s the server was asked for %q", surface, got.Host)
		}
		// It is this request's alone: where the answer points is another call.
		if where := pairsOf(t, v)["location (not followed)"]; where != "http://elsewhere.example/" {
			t.Errorf("on %s the redirect is answered as %q", surface, where)
		}
	}
	shown := withHeaders(srv.URL, "Host: shop.example")
	shown.DryRun = true
	v, err := doRequest(context.Background(), "GET", shown)
	if err != nil || pairsOf(t, v)["header:Host"] != "shop.example" {
		t.Errorf("a dry run shows %v (%v), want the host it would ask for", v, err)
	}
	// The line a DELETE is agreed to on says which site loses something.
	v, err = doRequest(context.Background(), "DELETE", shown)
	if line, ok := v.(view.Text); err != nil || !ok || !strings.HasSuffix(line.Body, "with the header Host: shop.example") {
		t.Errorf("a DELETE is asked about as %v (%v), want its host named", v, err)
	}
}

func TestAHeaderThatWouldNotBeSentIsRefused(t *testing.T) {
	srv, got := received(t, 200, nil)
	secure := strings.Replace(srv.URL, "http:", "https:", 1)
	for _, tc := range []struct {
		target, code string
		surface      plugin.Surface
		headers      []string
	}{
		// A grant names the host of the URL, and a server that holds several sites
		// answers for the one this header names.
		{srv.URL, "http.header.host", plugin.SurfaceMCP, []string{"HOST: admin.example"}},
		{srv.URL, "http.header.host", plugin.SurfaceCLI, []string{"Host: a.example", "Host: b.example"}},
		{srv.URL, "http.header.host", plugin.SurfaceCLI, []string{"Host:"}},
		{srv.URL, "http.header.host", plugin.SurfaceCLI, []string{"Host: a.example/admin"}},
		{srv.URL, "http.header.unsent", plugin.SurfaceCLI, []string{"content-length: 3"}},
		{srv.URL, "http.header.unsent", plugin.SurfaceTUI, []string{"Transfer-Encoding: chunked"}},
		{srv.URL, "http.header.unsent", plugin.SurfaceMCP, []string{"Trailer: X-Sum"}},
		{srv.URL, "http.header.unsent", plugin.SurfaceCLI, []string{"User-Agent: a", "User-Agent: b"}},
		{secure, "http.header.unsent", plugin.SurfaceCLI, []string{"Connection: close"}},
		{secure, "http.header.unsent", plugin.SurfaceCLI, []string{"Keep-Alive: timeout=5"}},
		{secure, "http.header.unsent", plugin.SurfaceCLI, []string{"Proxy-Connection: keep-alive"}},
	} {
		for _, dryRun := range []bool{true, false} {
			asked := withHeaders(tc.target, tc.headers...).WithSurface(tc.surface)
			asked.DryRun = dryRun
			v, err := doRequest(context.Background(), "GET", asked)
			if verr := view.AsError(err, ""); v != nil || verr == nil || verr.Code != tc.code || verr.Input != "header" || verr.Hint == "" {
				t.Errorf("%q on %s, dry run %v: %v (%v), want %s", tc.headers, tc.surface, dryRun, v, err, tc.code)
			}
		}
	}
	if got.Header != nil {
		t.Errorf("a refused request was sent: %v", got.Header)
	}
	// Over plain HTTP/1.1 it is sent like any other.
	if _, err := doRequest(context.Background(), "GET", withHeaders(srv.URL, "Connection: close")); err != nil || got.Header.Get("Connection") != "close" {
		t.Errorf("the server was sent Connection %q (%v), want the one given", got.Header.Get("Connection"), err)
	}
	upgrade := withHeaders(secure, "Connection: keep-alive, Upgrade", "Upgrade: websocket")
	upgrade.DryRun = true
	if _, err := doRequest(context.Background(), "GET", upgrade); err != nil {
		t.Errorf("a websocket's request is refused: %v", err)
	}
}

// A proxy is asked for a plain http URL by its whole address, and net/http writes that
// address with the Host given: the request went to that host and not to the URL's.
func TestAHostIsNotGivenToAProxyInPlaceOfTheURLs(t *testing.T) {
	proxy, got := received(t, 200, nil)
	at, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	withProxy(t, at)
	_, err = doRequest(context.Background(), "GET", withHeaders("http://192.0.2.7/", "Host: shop.example"))
	if verr := view.AsError(err, ""); verr == nil || verr.Code != "http.header.host" {
		t.Errorf("answered %v, want it refused", err)
	}
	if !reflect.DeepEqual(*got, stdhttp.Request{}) {
		t.Errorf("the proxy was asked for %q", got.Host)
	}
}

// net/http encodes a space in the path of a URL and sends one in its query as it is,
// which ends the address in the first line of the request: a server answers 400.
func TestAQueryIsSentWithWhatNoAddressHoldsEncoded(t *testing.T) {
	var asked string
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(_ stdhttp.ResponseWriter, r *stdhttp.Request) { asked = r.RequestURI }))
	t.Cleanup(srv.Close)
	for given, want := range map[string]string{
		"/a b?q=one two&r=caf\u00e9": "/a%20b?q=one%20two&r=caf%C3%A9",
		"/?q=one+two%20three&r=%zz":  "/?q=one+two%20three&r=%zz",
		"/?":                         "/?",
	} {
		v, err := doRequest(context.Background(), "GET", withHeaders(srv.URL+given))
		if err != nil {
			t.Fatal(err)
		}
		if asked != want {
			t.Errorf("%s was sent as %s, want %s: %+v", given, asked, want, v)
		}
	}
}
