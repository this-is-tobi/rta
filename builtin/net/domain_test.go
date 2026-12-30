package net

import (
	"fmt"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/publicnet"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// rdap is IANA's list and the registries in it, on loopback.
type rdap struct {
	*httptest.Server
	// answers are the bodies by domain, and status what one is answered with
	// where that is not 200.
	answers map[string]string
	status  map[string]int
	header  map[string]http.Header
	list    string
	asked   []string
	// left is how many connections to it are open.
	left func() int
}

func newRDAP(t *testing.T) (*rdap, *registries) {
	t.Helper()
	r := &rdap{answers: map[string]string{}, status: map[string]int{}, header: map[string]http.Header{}}
	r.Server, r.left = testenv.Counted(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.asked = append(r.asked, req.URL.Path)
		if req.URL.Path == "/iana" {
			fmt.Fprint(w, r.list)
			return
		}
		if got := req.Header.Get("Accept"); got != "application/rdap+json" {
			t.Errorf("asked %s for %q, which some registries answer with a web page", req.URL.Path, got)
		}
		name := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
		for key, values := range r.header[name] {
			w.Header()[key] = values
		}
		if code := r.status[name]; code != 0 {
			w.WriteHeader(code)
		} else if r.answers[name] == "" {
			w.WriteHeader(http.StatusNotFound)
		}
		fmt.Fprint(w, r.answers[name])
	}))
	r.list = `{"services":[[["com","org","uk","fr"],["` + r.URL + `/v1/"]],[["dev"],["` + r.URL + `/no-slash"]],` +
		`[["kg"],["gopher://127.0.0.1/"]]]}`
	return r, &registries{list: r.URL + "/iana", scheme: "http", unlisted: map[string]string{"io": r.URL + "/unlisted/"},
		guard: &publicnet.Guard{
			Refuses: func(stdnet.IP) bool { return false },
			Proxy:   func(*http.Request) (*url.URL, error) { return nil, nil },
		}}
}

func (r *rdap) domain(name, rest string) {
	r.answers[name] = `{"objectClassName":"domain","ldhName":"` + strings.ToUpper(name) + `"` + rest + `}`
}

func domainRequest(name string) plugin.Request {
	return plugin.NewRequest(map[string]any{"name": name, "timeout": "10s", "warn-within": "30d"}, false, false).
		WithSurface(plugin.SurfaceCLI)
}

func askDomain(t *testing.T, at *registries, name string) (view.KeyValue, map[string]view.Pair) {
	t.Helper()
	v, err := domainAt(t.Context(), domainRequest(name), at)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	kv := v.(view.KeyValue)
	pairs := map[string]view.Pair{}
	for _, p := range kv.Pairs {
		pairs[p.Key] = p
	}
	return kv, pairs
}

func refusedDomain(t *testing.T, at *registries, name string) *view.Error {
	t.Helper()
	v, err := domainAt(t.Context(), domainRequest(name), at)
	if err == nil {
		t.Fatalf("%s was answered: %+v", name, v)
	}
	return view.AsError(err, "uncoded")
}

func in(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }

const day = 24 * time.Hour

func TestADomainIsDescribedByItsRegistry(t *testing.T) {
	r, at := newRDAP(t)
	r.domain("example.com", `,"status":["client transfer prohibited","active"],
		"events":[{"eventAction":"registration","eventDate":"1995-08-14T04:00:00Z"},{"eventAction":"expiration","eventDate":"`+in(200*day)+`"},
			{"eventAction":"last changed","eventDate":"2024-12-19T13:33:43+01:00"},{"eventAction":"transfer","eventDate":"2012-03-09T16:33:50.754Z"},
			{"eventAction":"last update of RDAP database","eventDate":"`+in(0)+`"}],
		"nameservers":[{"ldhName":"NS1.EXAMPLE.NET"},{"ldhName":"ns2.example.net."}],
		"secureDNS":{"delegationSigned":true},
		"entities":[{"roles":["registrant"],"vcardArray":["vcard",[["fn",{},"text","Jane Doe"]]]},
			{"roles":["sponsor","registrar"],"handle":"292","vcardArray":["vcard",[["version",{},"text","4.0"],["fn",{},"text","MarkMonitor Inc."]]],
			 "entities":[{"roles":["abuse"],"vcardArray":["vcard",[["fn",{},"text","Abuse Desk"]]]}]}]`)

	kv, got := askDomain(t, at, "example.com")
	for key, want := range map[string]string{
		"domain": "example.com", "registrar": "MarkMonitor Inc.", "name-servers": "ns1.example.net, ns2.example.net",
		"dnssec": "signed", "status": "client transfer prohibited, active", "registry": strings.TrimPrefix(r.URL, "http://"),
	} {
		if got[key].Value != want {
			t.Errorf("%s is %q, want %q", key, got[key].Value, want)
		}
	}
	for key, day := range map[string]string{"registered": "1995-08-14", "changed": "2024-12-19", "transferred": "2012-03-09"} {
		if !strings.HasPrefix(got[key].Value, day) {
			t.Errorf("%s is %q, want it on %s", key, got[key].Value, day)
		}
	}
	if got["ends"].Status != view.GradeOK || kv.Numbers["days_left"] != 199 && kv.Numbers["days_left"] != 200 {
		t.Errorf("ends %+v with %v days left, want some 200 and ok", got["ends"], kv.Numbers["days_left"])
	}
	for _, p := range kv.Pairs {
		if strings.Contains(p.Value, "Jane") || strings.Contains(p.Value, "Abuse") {
			t.Errorf("%s names a person: %q", p.Key, p.Value)
		}
	}
}

func TestADomainIsAskedForByWhatIsRegistered(t *testing.T) {
	r, at := newRDAP(t)
	for typed, want := range map[string]string{
		"www.example.com":            "/v1/domain/example.com",
		"Example.COM.":               "/v1/domain/example.com",
		"_dmarc.mail.example.com":    "/v1/domain/example.com",
		"shop.example.co.uk":         "/v1/domain/example.co.uk",
		"example.uk":                 "/v1/domain/example.uk",
		"café.fr":                    "/v1/domain/xn--caf-dma.fr",
		"web.dev":                    "/no-slash/domain/web.dev",
		"team.github.io":             "/unlisted/domain/github.io",
		"github.io":                  "/unlisted/domain/github.io",
		"b.s3.eu-west-1.example.com": "/v1/domain/example.com",
		"bucket.s3.amazonaws.com":    "/v1/domain/amazonaws.com",
		// A suffix of a company's own, whose registry is the one of the name before it.
		"shop.example.uk.com": "/v1/domain/uk.com",
	} {
		name := want[strings.LastIndex(want, "/")+1:]
		r.domain(name, "")
		r.asked = nil
		_, got := askDomain(t, at, typed)
		if len(r.asked) == 0 || r.asked[len(r.asked)-1] != want || got["domain"].Value != name {
			t.Errorf("%s asked %v and answered about %q, want %s", typed, r.asked, got["domain"].Value, want)
		}
	}
}

func TestWhatNobodyRegistersIsRefusedBeforeItIsAsked(t *testing.T) {
	r, at := newRDAP(t)
	for typed, want := range map[string]string{
		"com":                      "net.domain.invalid",
		"co.uk":                    "net.domain.invalid",
		"localhost":                "net.domain.invalid",
		"db.prod.internal":         "net.domain.invalid",
		"192.0.2.1":                "net.domain.invalid",
		"2001:db8::1":              "net.domain.invalid",
		"https://example.com/":     "net.domain.invalid",
		"user:pw@example.com":      "net.domain.invalid",
		"example..com":             "net.domain.invalid",
		" example.com":             "net.domain.invalid",
		"example.com/../../secret": "net.domain.invalid",
		"":                         "net.domain.invalid",
		".":                        "net.domain.invalid",
		"example.it":               "net.domain.nordap",
		"example.kg":               "net.domain.nordap",
	} {
		verr := refusedDomain(t, at, typed)
		if verr.Code != want || verr.Input != "name" || verr.Hint == "" {
			t.Errorf("%q: %+v, want %s on the name", typed, verr, want)
		}
	}
	for _, path := range r.asked {
		if path != "/iana" {
			t.Errorf("%s was asked for", path)
		}
	}
	if verr := refusedDomain(t, at, "example.it"); !strings.Contains(verr.Hint, "https://www.iana.org/domains/root/db/it.html") {
		t.Errorf("a domain whose registry does not answer is left at %q", verr.Hint)
	}
}

func TestTheEndOfADomainIsGraded(t *testing.T) {
	r, at := newRDAP(t)
	for name, c := range map[string]struct {
		ends  string
		grade view.Grade
		days  float64
	}{
		"later.com": {in(31*day + time.Hour), view.GradeOK, 31},
		"soon.com":  {in(29*day + time.Hour), view.GradeWarn, 29},
		"past.com":  {in(-2*day - time.Hour), view.GradeFail, -2},
	} {
		r.domain(name, `,"events":[{"eventAction":"expiration","eventDate":"`+c.ends+`"}]`)
		kv, got := askDomain(t, at, name)
		if got["ends"].Status != c.grade || kv.Numbers["days_left"] != c.days || got["ends"].Figure != "days_left" {
			t.Errorf("%s: %+v with %v, want %s and %v days", name, got["ends"], kv.Numbers, c.grade, c.days)
		}
	}
}

func TestWhatARegistryDoesNotSayIsSaidSo(t *testing.T) {
	r, at := newRDAP(t)
	r.domain("bare.com", "")
	r.domain("zero.com", `,"events":[{"eventAction":"expiration","eventDate":"0001-01-01T00:00:00Z"}]`)
	for _, name := range []string{"bare.com", "zero.com"} {
		kv, got := askDomain(t, at, name)
		for _, key := range []string{"ends", "registered", "registrar", "dnssec", "status", "name-servers"} {
			if got[key].Value != "not said by the registry" || got[key].Status != view.GradePlain {
				t.Errorf("%s: %s is %+v", name, key, got[key])
			}
		}
		if _, has := kv.Numbers["days_left"]; has {
			t.Errorf("%s has %v days left of nothing", name, kv.Numbers["days_left"])
		}
		if _, has := got["transferred"]; has {
			t.Errorf("%s: a transfer nobody told of has a line", name)
		}
	}
	r.domain("odd.com", `,"events":[{"eventAction":"expiration","eventDate":"next year"}]`)
	if _, got := askDomain(t, at, "odd.com"); !strings.Contains(got["ends"].Value, `"next year"`) {
		t.Errorf("a date nobody can read is %q", got["ends"].Value)
	}
}

func TestADateIsReadInEachFormARegistryWritesOne(t *testing.T) {
	want := time.Date(2027, 3, 8, 0, 0, 0, 0, time.UTC)
	for _, said := range []string{"2027-03-08T00:00:00Z", "2027-03-08T00:00:00.000Z", "2027-03-08T01:00:00+01:00", "2027-03-08T00:00:00", "2027-03-08"} {
		if got, ok := rdapDate(said); !ok || !got.Equal(want) {
			t.Errorf("%s is read as %v (%v)", said, got, ok)
		}
	}
}

func TestADomainOnItsWayOutIsGradedByItsStatus(t *testing.T) {
	r, at := newRDAP(t)
	for said, want := range map[string]view.Grade{
		`"active"`:                                      view.GradePlain,
		`"client delete prohibited"`:                    view.GradePlain,
		`"Redemption Period"`:                           view.GradeFail,
		`"active","pending delete"`:                     view.GradeFail,
		`"client hold"`:                                 view.GradeFail,
		`"server hold","pending transfer"`:              view.GradeFail,
		`"pending transfer","client delete prohibited"`: view.GradeWarn,
	} {
		r.domain("example.com", `,"status":[`+said+`]`)
		if _, got := askDomain(t, at, "example.com"); got["status"].Status != want {
			t.Errorf("%s is graded %q, want %q", said, got["status"].Status, want)
		}
	}
}

func TestDNSSECIsReadHoweverItIsSaid(t *testing.T) {
	r, at := newRDAP(t)
	for said, want := range map[string]string{
		`{"delegationSigned":true}`:              "signed",
		`{"delegationSigned":false}`:             "not signed",
		`{"zoneSigned":true}`:                    "not said by the registry",
		`{"keyData":[{"algorithm":8}]}`:          "signed",
		`{"dsData":[{"keyTag":1}]}`:              "signed",
		`{"delegationSigned":false,"dsData":[]}`: "not signed",
	} {
		r.domain("example.com", `,"secureDNS":`+said)
		if _, got := askDomain(t, at, "example.com"); got["dnssec"].Value != want {
			t.Errorf("%s is %q, want %q", said, got["dnssec"].Value, want)
		}
	}
}

func TestTheRegistrarIsNamedByWhatIsThere(t *testing.T) {
	r, at := newRDAP(t)
	for card, want := range map[string]string{
		`"vcardArray":["vcard",[["fn",{},"text",""],["org",{},"text","Gandi SAS"]]]`: "Gandi SAS",
		`"vcardArray":["vcard",[["org",{},"text",["Gandi SAS","Sales"]]]]`:           "Gandi SAS",
		`"handle":"SIDN"`: "SIDN",
		`"handle":"9","publicIds":[{"type":"IANA Registrar ID","identifier":"292"}]`: "number 292 on IANA's list",
		`"vcardArray":["vcard",[["fn",{},"text","Evil\nends: 2099"]]]`:               `"Evil\nends: 2099"`,
		`"vcardArray":{"unlike":"a card"}`:                                           "not said by the registry",
	} {
		r.domain("example.com", `,"entities":[{"roles":["registrar"],`+card+`}]`)
		if _, got := askDomain(t, at, "example.com"); got["registrar"].Value != want {
			t.Errorf("%s is %q, want %q", card, got["registrar"].Value, want)
		}
	}
}

func TestAStrangersAnswerIsBounded(t *testing.T) {
	r, at := newRDAP(t)
	many := strings.TrimSuffix(strings.Repeat(`{"ldhName":"`+strings.Repeat("n", 500)+`.net"},`, 500), ",")
	r.domain("example.com", `,"nameservers":[`+many+`],"status":[`+strings.TrimSuffix(strings.Repeat(`"`+strings.Repeat("s", 500)+`",`, 500), ",")+`],
		"entities":[{"roles":["registrar"],"handle":"`+strings.Repeat("h", 5000)+`"}]`)
	kv, got := askDomain(t, at, "example.com")
	size := 0
	for _, p := range kv.Pairs {
		size += len(p.Value)
	}
	if size > 8000 || !strings.HasSuffix(got["name-servers"].Value, "and 480 more") {
		t.Errorf("%d bytes shown, the name servers ending in %q", size, got["name-servers"].Value[max(0, len(got["name-servers"].Value)-40):])
	}
	r.answers["example.com"] = `{"objectClassName":"domain","pad":"` + strings.Repeat("x", maxRDAP) + `"}`
	if verr := refusedDomain(t, at, "example.com"); verr.Code != "net.domain.answer" {
		t.Errorf("an answer past the limit: %+v", verr)
	}
}

func TestADomainNobodyHasIsToldFromARegistryThatFailed(t *testing.T) {
	r, at := newRDAP(t)
	r.answers["limited.com"], r.status["limited.com"] = "slow down", http.StatusTooManyRequests
	r.answers["down.com"], r.status["down.com"] = "", http.StatusBadGateway
	r.answers["page.com"] = "<html>hello</html>"
	r.answers["said404.com"] = `{"errorCode":404,"title":"Not found"}`
	r.answers["host.com"] = `{"objectClassName":"nameserver","ldhName":"host.com"}`
	r.answers["other.com"] = `{"objectClassName":"domain","ldhName":"another.com"}`
	for name, want := range map[string]string{
		"free.com": "net.domain.unregistered", "said404.com": "net.domain.unregistered",
		"limited.com": "net.domain.limited", "down.com": "net.domain.failed",
		"page.com": "net.domain.answer", "host.com": "net.domain.answer", "other.com": "net.domain.answer",
	} {
		verr := refusedDomain(t, at, name)
		if verr.Code != want || verr.Hint == "" || !strings.Contains(verr.Message, name) {
			t.Errorf("%s: %+v, want %s and what to do", name, verr, want)
		}
	}
}

func TestARegistryThatIsNotReachedIsSaidSo(t *testing.T) {
	r, at := newRDAP(t)
	_ = refusedDomain(t, at, "free.com") // the list is read, and kept
	r.Close()
	verr := refusedDomain(t, at, "example.com")
	if verr.Code != "net.domain.failed" || !strings.Contains(verr.Message, "example.com") {
		t.Errorf("a registry that is gone: %+v", verr)
	}
	_, fresh := newRDAP(t)
	fresh.list = r.URL + "/iana"
	verr = refusedDomain(t, fresh, "example.com")
	if verr.Code != "net.domain.failed" || !strings.Contains(verr.Message, "IANA") {
		t.Errorf("a list that is gone: %+v", verr)
	}
}

func TestAListThatIsNoneIsSaidSo(t *testing.T) {
	r, at := newRDAP(t)
	for _, list := range []string{"<html>", `{"services":[]}`, `{"services":[[["com"]]]}`, `{"services":[["com"]]}`, `{}`} {
		r.list = list
		if verr := refusedDomain(t, at, "example.com"); verr.Code != "net.domain.answer" || !strings.Contains(verr.Message, "IANA") {
			t.Errorf("%s: %+v", list, verr)
		}
	}
}

func TestTheListOfRegistriesIsKeptForADay(t *testing.T) {
	r, at := newRDAP(t)
	r.domain("example.com", "")
	read := func() (n int) {
		for _, path := range r.asked {
			if path == "/iana" {
				n++
			}
		}
		return n
	}
	askDomain(t, at, "example.com")
	askDomain(t, at, "example.com")
	if read() != 1 {
		t.Errorf("the list was read %d times for two domains", read())
	}
	at.read = at.read.Add(-25 * time.Hour)
	askDomain(t, at, "example.com")
	if read() != 2 {
		t.Errorf("the list was read %d times once a day had passed", read())
	}
}

func TestNoRegistryLeadsIntoTheNetwork(t *testing.T) {
	r, at := newRDAP(t)
	r.domain("example.com", "")
	at.guard.Refuses = nil
	verr := refusedDomain(t, at, "example.com")
	if verr.Code != "net.domain.blocked" || strings.Contains(verr.Hint, "local-network") || len(r.asked) != 0 {
		t.Errorf("a list on loopback: %+v, asked %v", verr, r.asked)
	}

	// The list is where it should be, and a registry in it is not.
	at.guard.Refuses = func(ip stdnet.IP) bool { return ip.String() != "127.0.0.1" }
	r.list = `{"services":[[["com"],["http://[::1]:1/"]]]}`
	if verr := refusedDomain(t, at, "example.com"); verr.Code != "net.domain.blocked" {
		t.Errorf("a registry on loopback: %+v", verr)
	}
	// Nor one that a registry sends to.
	r.list = `{"services":[[["com"],["` + r.URL + `/"]]]}`
	at.read = time.Time{}
	r.status["example.com"], r.header["example.com"] = http.StatusFound, http.Header{"Location": {"http://[::1]:1/domain/example.com"}}
	if verr := refusedDomain(t, at, "example.com"); verr.Code != "net.domain.blocked" {
		t.Errorf("a redirect to loopback: %+v", verr)
	}
}

func TestARegistryIsAskedOverHTTPSAlone(t *testing.T) {
	for tld, base := range publicRegistries.unlisted {
		if !strings.HasPrefix(base, "https://") || !strings.HasSuffix(base, "/") {
			t.Errorf(".%s is asked at %s", tld, base)
		}
	}
	if publicRegistries.scheme != "https" || !strings.HasPrefix(publicRegistries.list, "https://") || publicRegistries.guard.Refuses != nil {
		t.Errorf("registries are asked as %+v", publicRegistries)
	}
	hop := func(address string) *http.Request { return httptest.NewRequest(http.MethodGet, address, nil) }
	from := []*http.Request{hop("https://rdap.example/domain/example.com")}
	if publicRegistries.client().CheckRedirect(hop("http://rdap.example/domain/example.com"), from) == nil {
		t.Error("a redirect to plain http is followed")
	}
}

// Each request to a registry has connections of its own, and closes them as it ends.
func TestAskingAboutADomainLeavesNoConnectionOpen(t *testing.T) {
	r, at := newRDAP(t)
	r.domain("example.com", "")
	askDomain(t, at, "example.com")
	if n := r.left(); len(r.asked) != 2 || n != 0 {
		t.Errorf("asked %q, and %d connections are left open", r.asked, n)
	}
}
