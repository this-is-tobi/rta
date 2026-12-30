package http

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	stdnet "net"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const aDay = 24 * time.Hour

// watching runs http.watch as sf does, on inputs resolved as the host resolves them.
func watching(t *testing.T, sf plugin.Surface, in plugin.Inputs) (view.View, error) {
	t.Helper()
	c := capabilityOf(t, "http.watch")
	return c.Run(t.Context(), plugin.NewRequest(plugin.Resolve(c, in), false, false).WithSurface(sf))
}

// rowsOf is the table http.watch answered with, by column, whether or not a site was down.
func rowsOf(t *testing.T, v view.View, err error) []map[string]string {
	t.Helper()
	var held *plugin.AnsweredError
	if errors.As(err, &held) {
		v, err = held.View, nil
	}
	table, ok := v.(view.Table)
	if err != nil || !ok {
		t.Fatalf("no table: %v, %v", v, err)
	}
	if table.Total != len(table.Rows) {
		t.Errorf("total %d for %d rows", table.Total, len(table.Rows))
	}
	var out []map[string]string
	for i, cells := range table.Rows {
		row := map[string]string{"grade": string(table.Grade(i, 1))}
		for at, column := range table.Columns {
			row[column.Name] = cells[at]
		}
		out = append(out, row)
	}
	return out
}

// sites is the rows for urls, asked for at a terminal.
func sites(t *testing.T, urls ...string) []map[string]string {
	t.Helper()
	v, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{Caller: map[string]any{"urls": urls, "timeout": "5s"}})
	return rowsOf(t, v, err)
}

// answering is a server whose path is the status it answers with.
func answering(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		code, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A site that asks who is calling is up, and one that answers 502 is not, whatever its
// certificate says. A page that is gone is neither: the site answers and what the list asks
// for is not there.
func TestASiteIsGradedByWhatItAnswers(t *testing.T) {
	srv := answering(t)
	for _, c := range []struct {
		code                  int
		status, grade, detail string
	}{
		{200, "ok", "ok", ""},
		{204, "ok", "ok", ""},
		{304, "ok", "ok", "Not Modified"},
		{401, "ok", "ok", "Unauthorized"},
		{403, "ok", "ok", "Forbidden"},
		{404, "WARN", "warn", "Not Found"},
		{410, "WARN", "warn", "Gone"},
		{429, "ok", "ok", "Too Many Requests"},
		{499, "ok", "ok", ""},
		{500, "down", "fail", "Internal Server Error"},
		{502, "down", "fail", "Bad Gateway"},
		{599, "down", "fail", "the server answered with an error"},
	} {
		address := fmt.Sprintf("%s/%d", srv.URL, c.code)
		v, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{Caller: map[string]any{"urls": []string{address}}})
		row := rowsOf(t, v, err)[0]
		if row["Address"] != address || row["Code"] != strconv.Itoa(c.code) || row["Time"] == "" ||
			row["Status"] != c.status || row["grade"] != c.grade || row["Detail"] != c.detail {
			t.Errorf("%d: %v, want %s (%s) and %q", c.code, row, c.status, c.grade, c.detail)
		}
		// The exit status says whether every site is up, and nothing of a warning.
		if down := err != nil; down != (c.grade == "fail") {
			t.Errorf("%d: err = %v", c.code, err)
		}
	}
}

// What kept a site from answering is said in a few words of rta's: Go's name the address
// with its query, and quote what a server of another kind answered.
func TestASiteThatDoesNotAnswerIsDownAndSaysWhy(t *testing.T) {
	plain := answering(t)
	speaking := func(says string) string {
		ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					_, _ = conn.Read(make([]byte, 4096))
					_, _ = io.WriteString(conn, says)
					_ = conn.Close()
				}()
			}
		}()
		return ln.Addr().String()
	}
	gone, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusing := gone.Addr().String()
	_ = gone.Close()

	for why, c := range map[string]struct{ address, want string }{
		"nothing listens":           {"http://" + refusing, "connection refused"},
		"it hangs up":               {"http://" + speaking(""), "the connection was closed before an answer"},
		"another protocol":          {"http://" + speaking("SSH-2.0-tls: a server of another kind\r\n"), "what answered is not HTTP"},
		"plain http where TLS was":  {"https://" + strings.TrimPrefix(plain.URL, "http://"), "answers in plain http: write the address with http://"},
		"a handshake that is noise": {"https://" + speaking("a server of another kind\r\n"), "the TLS handshake failed"},
	} {
		row := sites(t, c.address)[0]
		if row["Status"] != "down" || row["grade"] != "fail" || row["Detail"] != c.want || row["Code"] != "" || row["Time"] != "" {
			t.Errorf("%s: %v, want down with %q", why, row, c.want)
		}
	}
}

// The failures no server of a test's own can give, from the errors net/http gives for them.
func TestAFailureOnTheWayToASiteIsNamedForWhatItIs(t *testing.T) {
	r := httptest.NewRequest(stdhttp.MethodGet, "https://nope.example/x", nil)
	failed := func(err error) error { return &url.Error{Op: "Get", URL: "https://nope.example/x", Err: err} }
	notFound := &stdnet.DNSError{Err: "no such host", Name: "nope.example", IsNotFound: true}
	unverified := func(err error) error { return failed(&tls.CertificateVerificationError{Err: err}) }
	early := &x509.Certificate{NotBefore: time.Now().Add(aDay)}
	for want, err := range map[string]error{
		"the name does not resolve":                            failed(&stdnet.OpError{Op: "dial", Err: notFound}),
		"the resolver could not look the name up":              &stdnet.DNSError{Err: "server misbehaving", Name: "nope.example"},
		"the request got no further than the proxy on the way": failed(&stdnet.OpError{Op: "proxyconnect", Err: notFound}),
		"the certificate is not trusted":                       unverified(x509.UnknownAuthorityError{}),
		"the certificate is not valid yet":                     unverified(x509.CertificateInvalidError{Cert: early, Reason: x509.Expired}),
		"the certificate did not pass this machine's checks":   unverified(errors.New("x509: another rule")),
		"the request failed: `rta http get` says how":          failed(errors.New("https://nope.example/x?key=value")),
	} {
		s := site{}.unanswered(t.Context(), plugin.SurfaceCLI, r, err)
		if got := strings.Join(s.why, ", "); got != want || s.status != "down" || s.grade != view.GradeFail {
			t.Errorf("%v: %s with %q, want down with %q", err, s.status, got, want)
		}
	}
}

func TestASiteThatTakesTooLongIsDownAndSaysHowLongItHad(t *testing.T) {
	v, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{
		Caller: map[string]any{"urls": []string{noanswertest.Server(t, "")}, "timeout": "300ms"}})
	row := rowsOf(t, v, err)[0]
	if row["Status"] != "down" {
		t.Errorf("status %q, want down", row["Status"])
	}
	noanswertest.Told(t, row["Detail"], "no answer within 300ms")
}

// The first of the list answers only once the second was asked, so the two are asked at
// once, and what is slow keeps its place all the same: a tile whose rows move cannot be
// read at a glance.
func TestTheRowsKeepTheOrderOfTheListAndOneThatIsDownHidesNone(t *testing.T) {
	asked := make(chan struct{})
	slow := httptest.NewServer(stdhttp.HandlerFunc(func(_ stdhttp.ResponseWriter, r *stdhttp.Request) {
		select {
		case <-asked:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	var once atomic.Bool
	quick := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if once.CompareAndSwap(false, true) {
			close(asked)
		}
		if r.URL.Path == "/broken" {
			w.WriteHeader(stdhttp.StatusBadGateway)
		}
	}))
	defer quick.Close()

	urls := []string{slow.URL, quick.URL + "/broken", quick.URL + "/last"}
	v, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{Caller: map[string]any{"urls": urls, "timeout": "5s"}})
	var said []string
	for _, row := range rowsOf(t, v, err) {
		said = append(said, row["Address"]+" "+row["Status"])
	}
	if want := []string{urls[0] + " ok", urls[1] + " down", urls[2] + " ok"}; !slices.Equal(said, want) {
		t.Errorf("rows %q, want %q", said, want)
	}
	// What a cron job sees of it.
	if verr := view.AsError(err, "x"); err == nil || verr.Code != "http.watch.down" || verr.Message != "1 of 3 addresses not up" {
		t.Errorf("err = %v, want 1 of 3 not up", err)
	}
}

// A grant and the address guard cover the address of the list, so where a site leads to is
// said and never asked. What it says there is the server's to write.
func TestARedirectIsSaidAndNotFollowed(t *testing.T) {
	var reached atomic.Bool
	elsewhere := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) { reached.Store(true) }))
	defer elsewhere.Close()
	password := strings.Repeat("s3cret", 2)
	var leads string
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.Header().Set("Location", leads)
		w.WriteHeader(stdhttp.StatusFound)
	}))
	defer srv.Close()

	for _, c := range []struct{ leads, status, code, detail string }{
		{elsewhere.URL + "/in", "ok", "302", `redirects to "` + elsewhere.URL + `/in"`},
		{"/in", "ok", "302", `redirects to "` + srv.URL + `/in"`},
		{"https://ana:" + password + "@shop.example/in", "ok", "302", `redirects to "https://***@shop.example/in"`},
		{"https://shop.example/" + strings.Repeat("x", 500), "ok", "302", ""},
		{"https://shop.example:port/", "WARN", "", "redirects to an address that cannot be read"},
	} {
		leads = c.leads
		row := sites(t, srv.URL)[0]
		if row["Status"] != c.status || row["Code"] != c.code || c.detail != "" && row["Detail"] != c.detail {
			t.Errorf("to %.60s: %v, want %s, %s, %q", c.leads, row, c.status, c.code, c.detail)
		}
		if strings.Contains(row["Detail"], password) || len(row["Detail"]) > 2*maxLeadsTo {
			t.Errorf("to %.60s: the detail is %q", c.leads, row["Detail"])
		}
	}
	if reached.Load() {
		t.Error("the address the redirect names was asked")
	}
}

// unread is a body that says whether it was read and closed.
type unread struct{ read, closed atomic.Bool }

func (b *unread) Read([]byte) (int, error) { b.read.Store(true); return 0, io.EOF }
func (b *unread) Close() error             { b.closed.Store(true); return nil }

type transport func(*stdhttp.Request) (*stdhttp.Response, error)

func (f transport) RoundTrip(r *stdhttp.Request) (*stdhttp.Response, error) { return f(r) }

// through sends the requests of one test by rt, under the client's own rule on redirects.
func through(t *testing.T, rt stdhttp.RoundTripper) {
	t.Helper()
	saved, savedOwn := client, ownClient
	client = &stdhttp.Client{CheckRedirect: saved.CheckRedirect, Transport: rt}
	ownClient = client
	t.Cleanup(func() { client, ownClient = saved, savedOwn })
}

// A site that is slow to shake hands leaves its connection behind when its time is up, and
// http.get would find it there without the permission it was made with.
func TestASiteAskedWithThePermissionIsAskedByAClientOfItsOwn(t *testing.T) {
	var by []string
	saying := func(name string) *stdhttp.Client {
		return &stdhttp.Client{Transport: transport(func(r *stdhttp.Request) (*stdhttp.Response, error) {
			by = append(by, name)
			return &stdhttp.Response{StatusCode: 200, Request: r, Header: stdhttp.Header{}, Body: stdhttp.NoBody}, nil
		})}
	}
	through(t, nil)
	client, ownClient = saying("shared"), saying("own")
	for _, own := range []bool{true, false} {
		v, err := watching(t, plugin.SurfaceTUI, plugin.Inputs{Caller: map[string]any{"urls": []string{"http://127.0.0.1:9/"}, "local-network": own}})
		rowsOf(t, v, err)
	}
	if want := []string{"own", "shared"}; !slices.Equal(by, want) {
		t.Errorf("with the permission and without, the site was asked by %q, want %q", by, want)
	}
}

// A grant covers an address and one use of it is one call, so a list that repeats the address
// was as many requests as it had entries.
func TestAnAddressListedTwiceIsAskedOnceAndHasOneRow(t *testing.T) {
	var requests atomic.Int32
	through(t, transport(func(r *stdhttp.Request) (*stdhttp.Response, error) {
		requests.Add(1)
		return &stdhttp.Response{StatusCode: 200, Request: r, Header: stdhttp.Header{}, Body: stdhttp.NoBody}, nil
	}))
	rows := sites(t, slices.Repeat([]string{"https://127.0.0.1:9/", " 127.0.0.1:9/"}, maxWatched)...)
	if n := requests.Load(); len(rows) != 1 || rows[0]["Address"] != "127.0.0.1:9/" || n != 1 {
		t.Errorf("one address listed %d times: %d requests and the rows %v", 2*maxWatched, n, rows)
	}
	requests.Store(0)
	if rows := sites(t, "http://127.0.0.1:9/", "http://127.0.0.1:9/a", "http://127.0.0.1:9/?a"); len(rows) != 3 || requests.Load() != 3 {
		t.Errorf("three addresses of one site: %d requests and the rows %v", requests.Load(), rows)
	}
}

func TestTheBodyOfASiteIsNotReadAndItsConnectionIsNotKept(t *testing.T) {
	body := &unread{}
	var sent *stdhttp.Request
	through(t, transport(func(r *stdhttp.Request) (*stdhttp.Response, error) {
		sent = r
		return &stdhttp.Response{StatusCode: 200, Request: r, Header: stdhttp.Header{}, Body: body}, nil
	}))
	if row := sites(t, "http://127.0.0.1:9/health?q=one two")[0]; row["Status"] != "ok" {
		t.Fatalf("row %v", row)
	}
	if body.read.Load() || !body.closed.Load() {
		t.Errorf("read %v and closed %v, want it closed unread", body.read.Load(), body.closed.Load())
	}
	if !sent.Close {
		t.Error("the connection is kept open")
	}
	if sent.Method != stdhttp.MethodGet || sent.Header.Get("User-Agent") != userAgent() || sent.URL.RawQuery != "q=one%20two" {
		t.Errorf("sent %s %s as %q", sent.Method, sent.URL, sent.Header.Get("User-Agent"))
	}
}

// The guard holds as it does for http.get: the list reaches a service of one's own only
// where a person says so, on the call or in the configuration, and an agent's call never
// does, even with the operator's setting in place.
func TestAnAddressOfOnesOwnIsReachedOnlyWhenAPersonSaysSo(t *testing.T) {
	useRealBlocklist(t)
	var hits atomic.Int32
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) { hits.Add(1) }))
	defer srv.Close()
	urls := []string{srv.URL}
	setting := map[string]any{"watch": map[string]any{"local-network": true, "urls": urls}}

	for _, c := range []struct {
		name   string
		sf     plugin.Surface
		in     plugin.Inputs
		status string
		says   string
	}{
		{"not asked for", plugin.SurfaceCLI, plugin.Inputs{Caller: map[string]any{"urls": urls}}, "refused", "--local-network allows"},
		{"not asked for, on a tile", plugin.SurfaceTUI, plugin.Inputs{Caller: map[string]any{"urls": urls}}, "refused", "`watch.local-network: true`"},
		{"asked for", plugin.SurfaceCLI, plugin.Inputs{Caller: map[string]any{"urls": urls, "local-network": true}}, "ok", ""},
		{"in the configuration", plugin.SurfaceTUI, plugin.Inputs{Config: setting}, "ok", ""},
		{"in the configuration, of another list", plugin.SurfaceCLI,
			plugin.Inputs{Caller: map[string]any{"urls": urls}, Config: map[string]any{"watch": map[string]any{"local-network": true, "urls": []string{"https://grafana.lan"}}}}, "ok", ""},
		{"by an agent", plugin.SurfaceMCP, plugin.Inputs{Caller: map[string]any{"urls": urls, "local-network": true}}, "refused", "a grant does not change that"},
		{"by an agent, with the setting", plugin.SurfaceMCP, plugin.Inputs{Config: setting}, "refused", "a grant does not change that"},
	} {
		hits.Store(0)
		v, err := watching(t, c.sf, c.in)
		row := rowsOf(t, v, err)[0]
		if row["Status"] != c.status || !strings.Contains(row["Detail"], c.says) {
			t.Errorf("%s: %v, want %s", c.name, row, c.status)
		}
		if reached := hits.Load() > 0; reached != (c.status == "ok") {
			t.Errorf("%s: reached %v", c.name, reached)
		}
		if c.status == "refused" {
			if row["grade"] != "fail" || view.AsError(err, "x").Code != "http.watch.down" {
				t.Errorf("%s: graded %s, %v: a site nobody asked is not known to be up", c.name, row["grade"], err)
			}
		}
		if c.sf == plugin.SurfaceMCP && strings.Contains(row["Detail"], "local-network") {
			t.Errorf("%s: an agent is told of the operator's setting: %q", c.name, row["Detail"])
		}
	}

	// Never the addresses cloud metadata lives at, and no setting is named for them.
	v, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{
		Caller: map[string]any{"urls": []string{"http://169.254.169.254/", "http://127.1/"}, "local-network": true}})
	rows := rowsOf(t, v, err)
	if rows[0]["Status"] != "refused" || rows[0]["Detail"] != "an address rta never connects to" {
		t.Errorf("the metadata address: %v", rows[0])
	}
	if rows[1]["Status"] != "refused" || !strings.Contains(rows[1]["Detail"], "four numbers") {
		t.Errorf("a number that is no address: %v", rows[1])
	}
}

// Through a proxy, the check before the request is the only one the site's address gets, and
// the proxy's own address is the operator's choice.
func TestAProxyIsNotHandedAnAddressTheGuardRefuses(t *testing.T) {
	useRealBlocklist(t)
	var asked []string
	proxy := httptest.NewServer(stdhttp.HandlerFunc(func(_ stdhttp.ResponseWriter, r *stdhttp.Request) {
		asked = append(asked, r.RequestURI)
	}))
	defer proxy.Close()
	at, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	withProxy(t, at)
	if row := sites(t, "http://10.0.0.5/")[0]; row["Status"] != "refused" || len(asked) != 0 {
		t.Errorf("%v, and the proxy was asked for %q", row, asked)
	}
	if row := sites(t, "http://93.184.216.34/")[0]; row["Status"] != "ok" || len(asked) != 1 {
		t.Errorf("%v, and the proxy was asked for %q", row, asked)
	}
}

// The list is read whole before any of it is asked.
func TestAnEntryThatIsNoWebAddressIsRefusedBeforeAnyIsAsked(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) { hits.Add(1) }))
	defer srv.Close()
	password := strings.Repeat("hunter", 2)
	var many []string
	for i := range maxWatched + 1 {
		many = append(many, srv.URL+"/"+strconv.Itoa(i))
	}

	for _, c := range []struct {
		name, code, says string
		urls             []string
	}{
		{"none", "http.watch.empty", "nothing to watch", nil},
		{"too many", "http.watch.toomany", "51 addresses", many},
		{"a blank one", "http.watch.entry", "is empty", []string{srv.URL, "  "}},
		{"another scheme", "http.watch.entry", "ftp://files.example", []string{srv.URL, "ftp://files.example"}},
		{"no host", "http.watch.entry", "names no host", []string{srv.URL, "https://:8443/x"}},
		{"no address", "http.watch.entry", "shop example", []string{srv.URL, "shop example"}},
		{"a password", "http.watch.credentials", "shop.example", []string{srv.URL, "https://ana:" + password + "@shop.example/"}},
		{"a password and no scheme", "http.watch.credentials", "shop.example", []string{srv.URL, "ana:" + password + "@shop.example"}},
		{"a token for a name", "http.watch.credentials", "shop.example", []string{srv.URL, "https://" + password + "@shop.example"}},
		{"a password no parser takes", "http.watch.entry", "shop.example", []string{srv.URL, "https://ana:" + password + "%@shop.example"}},
	} {
		v, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{Caller: map[string]any{"urls": c.urls}})
		if v != nil {
			t.Errorf("%s: answered %v", c.name, v)
		}
		checkInput(t, "http.watch", err, c.code, "urls")
		verr := view.AsError(err, "x")
		if said := verr.Message + " " + verr.Hint; !strings.Contains(said, c.says) || strings.Contains(said, password) {
			t.Errorf("%s: %q, want it to say %q and no password", c.name, said, c.says)
		}
		if verr.Hint == "" {
			t.Errorf("%s: no hint", c.name)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("%d requests were sent for lists that were refused", n)
	}
	if _, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{}); !strings.Contains(view.AsError(err, "x").Hint, "plugins: http: watch.urls:") {
		t.Errorf("an empty list: %v, want the lines to write", err)
	}
}

// A row names the address as the list does: https:// is what an entry is without saying it,
// and the value of a token in its query is no more drawn here than anywhere else.
func TestARowNamesItsAddressAsTheListDoes(t *testing.T) {
	through(t, transport(func(r *stdhttp.Request) (*stdhttp.Response, error) {
		if r.URL.Scheme != "https" && r.URL.Port() != "8080" {
			t.Errorf("%s was not asked over TLS", r.URL)
		}
		return &stdhttp.Response{StatusCode: 200, Request: r, Header: stdhttp.Header{}, Body: stdhttp.NoBody}, nil
	}))
	token := strings.Repeat("t0k", 4)
	rows := sites(t, "127.0.0.1", " https://127.0.0.1/health ", "http://127.0.0.1:8080", "127.0.0.1/x?access_token="+token)
	for i, want := range []string{"127.0.0.1", "127.0.0.1/health", "http://127.0.0.1:8080", "127.0.0.1/x?access_token=***"} {
		if got := rows[i]["Address"]; got != want {
			t.Errorf("row %d is %q, want %q", i, got, want)
		}
	}
}

// A proxy that wants a sign-in answers a plain http request itself, below 500, and nobody
// knows then whether the site is up. A site that answers the same with no proxy on the way
// has answered.
func TestAProxyThatAsksForASignInIsNotTheSiteAnswering(t *testing.T) {
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.WriteHeader(stdhttp.StatusProxyAuthRequired)
	}))
	defer srv.Close()
	if row := sites(t, srv.URL)[0]; row["Status"] != "ok" || row["Code"] != "407" {
		t.Errorf("with no proxy: %v", row)
	}
	at, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	withProxy(t, at)
	for _, address := range []string{"http://93.184.216.34/", "https://93.184.216.34/"} {
		if row := sites(t, address)[0]; row["Status"] != "down" || row["grade"] != "fail" || row["Code"] != "" {
			t.Errorf("%s: %v, want it down and no code of a site nobody asked", address, row)
		}
	}
	if row := sites(t, "http://93.184.216.34/")[0]; row["Detail"] != "the proxy on the way asks for a sign-in, and the site was not asked" || row["Time"] != "" {
		t.Errorf("%v", row)
	}
	if relayed(httptest.NewRequest(stdhttp.MethodGet, "https://93.184.216.34/", nil)) {
		t.Error("what a site answers through a tunnel is taken for the proxy's answer")
	}
}

// signed is a certificate for 127.0.0.1 that ends after lasts, under parent, or under itself
// when there is none.
func signed(t *testing.T, name string, lasts time.Duration, parent *tls.Certificate) *tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-30 * aDay), NotAfter: time.Now().Add(lasts),
		IsCA: name != "leaf", BasicConstraintsValid: true, IPAddresses: []stdnet.IP{stdnet.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	by, byKey := c, any(key)
	if parent != nil {
		by, byKey = parent.Leaf, parent.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, c, by, &key.PublicKey, byKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// showing is a TLS site that shows leaf and then the others.
func showing(t *testing.T, leaf *tls.Certificate, others ...*tls.Certificate) string {
	t.Helper()
	chain := tls.Certificate{Certificate: slices.Clone(leaf.Certificate), PrivateKey: leaf.PrivateKey}
	for _, c := range others {
		chain.Certificate = append(chain.Certificate, c.Certificate...)
	}
	srv := httptest.NewUnstartedServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if r.URL.Path == "/broken" {
			w.WriteHeader(stdhttp.StatusBadGateway)
		}
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{chain}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL
}

// A certificate about to end is a warning on a site that is up, as cert.expiry grades it: by
// the one of the chain that ends first, less a root sent along. One that does not verify is
// a site no browser opens, and its row still says when it ended.
func TestACertificateIsGradedWithTheSiteThatShowsIt(t *testing.T) {
	root := signed(t, "root", 5*aDay, nil)
	long := signed(t, "inter", 300*aDay, root)
	short := signed(t, "inter", 9*aDay+time.Hour, root)
	past := signed(t, "inter", -2*aDay, root)
	pool := x509.NewCertPool()
	pool.AddCert(root.Leaf)
	trusted := guard.Transport()
	trusted.TLSClientConfig = &tls.Config{RootCAs: pool}
	through(t, trusted)

	fine := signed(t, "leaf", 200*aDay+time.Hour, long)
	ending := signed(t, "leaf", 12*aDay+time.Hour, long)
	for name, c := range map[string]struct {
		address, status, left, detail string
	}{
		"far off, under a root that ends soon": {showing(t, fine, long, root), "ok", "200d", ""},
		"its own ends soon":                    {showing(t, ending, long), "WARN", "12d", "the certificate ends within 30d"},
		"an intermediate ends first": {showing(t, signed(t, "leaf", 200*aDay, short), short), "WARN", "9d",
			"an intermediate certificate ends within 30d"},
		"one it need not send is past": {showing(t, fine, long, past), "WARN", "expired 2d ago",
			"an intermediate certificate has expired"},
		"its own is past": {showing(t, signed(t, "leaf", -3*aDay, long), long), "down", "expired 3d ago",
			"the certificate has expired"},
		"nobody vouches for it": {showing(t, signed(t, "leaf", 200*aDay+time.Hour, nil)), "down", "200d",
			"the certificate is not trusted"},
		"for another name": {strings.Replace(showing(t, fine, long), "127.0.0.1", "localhost", 1), "down", "200d",
			"the certificate is for another name"},
		"a site that is down is not a warning": {showing(t, ending, long) + "/broken", "down", "12d",
			"Bad Gateway, the certificate ends within 30d"},
	} {
		row := sites(t, c.address)[0]
		if row["Status"] != c.status || !strings.HasPrefix(row["Certificate"], c.left) || row["Detail"] != c.detail {
			t.Errorf("%s: %v, want %s, %s and %q", name, row, c.status, c.left, c.detail)
		}
	}

	v, err := watching(t, plugin.SurfaceCLI, plugin.Inputs{Caller: map[string]any{
		"urls": []string{showing(t, ending, long)}, "warn-within": "7d"}})
	if row := rowsOf(t, v, err)[0]; row["Status"] != "ok" {
		t.Errorf("12 days left and a warning asked for at 7: %v", row)
	}
}

// Sites behind one certificate have the same days left in every row, which is what a tile
// with room for it is still read for.
func TestATileSaysHowLongTheCertificateOfItsSitesHas(t *testing.T) {
	leaf := signed(t, "leaf", 200*aDay+time.Hour, nil)
	pool := x509.NewCertPool()
	pool.AddCert(leaf.Leaf)
	trusted := guard.Transport()
	trusted.TLSClientConfig = &tls.Config{RootCAs: pool}
	through(t, trusted)
	at := showing(t, leaf)
	v, err := watching(t, plugin.SurfaceTUI, plugin.Inputs{Caller: map[string]any{"urls": []string{at + "/a", at + "/b"}}})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := cli.Render(&out, v, cli.Options{Format: cli.Pretty, NoColor: true, Width: 100, Tile: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "200d") != 2 {
		t.Errorf("the tile leaves out how long the certificate has:\n%s", out.String())
	}
}

// Every address an agent has asked is one a grant names, the ones the operator's list fills
// in included.
func TestAGrantIsAskedForEachAddressOfTheList(t *testing.T) {
	c := capabilityOf(t, "http.watch")
	if c.Safety != plugin.Read || !c.NeedsGrant || c.Scope != "urls" {
		t.Fatalf("safety %v, needs a grant %v, scope %q", c.Safety, c.NeedsGrant, c.Scope)
	}
	want := []string{"shop.example", "https://blog.example/health"}
	for name, in := range map[string]plugin.Inputs{
		"given":      {Caller: map[string]any{"urls": want}},
		"configured": {Config: map[string]any{"watch": map[string]any{"urls": want}}},
	} {
		if got := grant.Scopes(c, plugin.Resolve(c, in)); !slices.Equal(got, want) {
			t.Errorf("%s: a grant is asked for %q, want %q", name, got, want)
		}
	}
	for _, f := range c.Inputs {
		if f.Name == "local-network" && !f.Local {
			t.Error("an agent is offered local-network")
		}
	}
}

func TestATileOfSitesRunsNoMoreOftenThanEveryMinute(t *testing.T) {
	c := capabilityOf(t, "http.watch")
	if got, cut := plugin.ClampPace(c, 5*time.Second); got != time.Minute || !cut {
		t.Errorf("a configured 5s pace is %s (cut: %v), want the floor of a minute", got, cut)
	}
	if !c.NoPreview {
		t.Error("the automatic dashboard would draw a tile of an empty list")
	}
}

// A call its caller ended has no table: the sites it had not asked would read as down.
func TestAWatchThatIsStoppedAnswersNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c := capabilityOf(t, "http.watch")
	in := plugin.Inputs{Caller: map[string]any{"urls": []string{answering(t).URL + "/200"}}}
	v, err := c.Run(ctx, plugin.NewRequest(plugin.Resolve(c, in), false, false))
	if v != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("answered %v, %v", v, err)
	}
}
