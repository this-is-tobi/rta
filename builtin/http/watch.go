package http

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	stdnet "net"
	stdhttp "net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/builtin/internal/unanswered"
	"github.com/this-is-tobi/rta/builtin/internal/x509check"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxWatched bounds one call: an address is a request, and a list longer than this is one
// to split by team, not one a tile asks again every minute.
const maxWatched = 50

// watchConcurrency is how many addresses are asked at once, cert.expiry's number for its
// reason: the bound is not about sockets, it is that a list asked all at once looks like a
// scan from the other end. One host that drops packets costs its own timeout and not the
// wait of every address listed after it.
const watchConcurrency = 16

// watchRefresh is the pace floor of a tile, which an operator's file can lengthen and never
// shorten. An outage is worth seeing within the minute, and each run is a line in the access
// log of every site listed: at the pace a capability gets when it says nothing, a tile left
// open would be thousands of them a day.
const watchRefresh = time.Minute

// maxLeadsTo is how much of the address a redirect names is said in its row, in cells.
const maxLeadsTo = 80

// watchCapability asks a list of addresses whether they answer.
//
// cert.expiry says when a site's certificate ends and calls one that answers 502 ok, and
// http.head asks one address. What somebody who runs a few sites wants to know is neither:
// it is which of them is down, at a glance and from cron, so the list is configuration, as
// eol.watch's is, and the verdict is the row's.
//
// **`urls` is a flag and not an argument**, unlike cert.expiry's targets: the contract
// refuses a Config key on a Positional, and the list written once is what this is for.
//
// Gated as http.get is. The body is never read, but the caller chooses where the request
// goes and what is in its path and query, which is the outbound half of what http.get costs
// a grant for, and whether a host answers is itself an answer. The scope is the list, so a
// grant is asked for each address of a call, the ones the configuration fills in included.
//
// NoPreview, since the automatic dashboard would draw "nothing to watch" for as long as
// nobody has written a list, and whoever names this in theirs has.
func watchCapability() plugin.Capability {
	// A setting here, where http.get has it asked for on each call: a tile and a cron job
	// have nobody to ask. http.get's would follow every URL a later call names, and this one
	// is read by this capability alone. It holds for every list this one is given at the
	// terminal, by --urls and by a tile of its own, and not only for the one it is written
	// beside. It stays Local, and runWatch does not read it over MCP, whatever filled it.
	own := unanswered.LocalNetwork()
	own.Config = "watch.local-network"
	return plugin.Capability{
		ID:       "http.watch",
		Title:    "Sites",
		Summary:  "Check whether the websites on a list are up",
		Keywords: []string{"uptime", "health", "monitor", "domain"},
		Safety:   plugin.Read, Idempotent: true,
		NeedsGrant: true, Scope: "urls",
		Description: "Sends one GET to each address and says how it answered. `ok` is any answer below 500, so a " +
			"site that asks for a sign-in or redirects is up and the code says which. WARN is a 404, a 410, or a " +
			"certificate that ends within `warn-within`. `down` is a 5xx, a connection refused, a name that does " +
			"not resolve, no answer within `timeout`, or a certificate that does not verify. `refused` is an " +
			"address rta does not connect to. A redirect is not followed and no body is read. Rows keep the order " +
			"of the list, with one for an address listed twice, and an address that is down does not stop the " +
			"rest. Write the list once as `plugins: " +
			"http: watch.urls:` in your config and it is what this asks from then on. Over MCP each address " +
			"needs a grant.",
		Agent: "One GET to each address: ok for any answer below 500 (the code says which), WARN for a 404, a 410 or " +
			"a certificate ending within `warn-within`, down for a 5xx, no answer or a certificate that does not " +
			"verify, refused for an address rta does not connect to. No redirect is followed and no body is " +
			"returned. Rows keep the order of `urls`, which left out is the operator's own list.",
		NoPreview: true,
		Refresh:   watchRefresh,
		Inputs: []plugin.Field{
			{Name: "urls", Type: plugin.StringSlice, Config: "watch.urls",
				Help: "web address, https:// when it names no scheme, repeatable — usually from `plugins: http: watch.urls:` in your config"},
			{Name: "warn-within", Type: plugin.Duration, Config: "watch.warn-within",
				Default: plugin.FormatDuration(x509check.DefaultWarnWithin), Min: "1d", Max: "730d",
				Help: "flag a certificate that ends within this long, such as 30d"},
			own,
			{Name: "timeout", Type: plugin.Duration, Config: "watch.timeout", Default: "10s", Min: "1s", Max: "2m",
				Help: "how long each address has to answer"},
		},
		Run: runWatch,
	}
}

func runWatch(ctx context.Context, req plugin.Request) (view.View, error) {
	entries := req.StringSlice("urls")
	if len(entries) == 0 {
		return nil, view.Errorf("http.watch.empty", "nothing to watch").
			WithHint("write the list once — `plugins: http: watch.urls: [example.com, shop.example.com]` in your " +
				"config — or give them in " + req.Surface().InputName("urls")).
			WithInput("urls")
	}
	// And never over MCP, whatever arrived: the bridge refuses the input there, and leaves
	// what the operator's config says of it in place, so this is the lock that holds.
	own := req.Bool("local-network") && req.Surface() != plugin.SurfaceMCP
	ctx, sender := reaching(ctx, own)
	// The whole list is read before any of it is asked: a malformed entry is a typo in a
	// file somebody edits, and refusing it after the ones before it were sent for is
	// requests spent on a call that was never going to answer.
	//
	// Each address once, however often the list repeats it and however it spells the scheme:
	// a grant covers an address and not how many times one call asks it.
	var asks []asked
	listed := map[string]bool{}
	for _, entry := range entries {
		ask, verr := siteRequest(ctx, entry, own)
		if verr != nil {
			return nil, verr.WithInput("urls")
		}
		if at := ask.URL.String(); !listed[at] {
			listed[at], asks = true, append(asks, ask)
		}
	}
	if len(asks) > maxWatched {
		return nil, view.Errorf("http.watch.toomany", "%d addresses to watch, and one call asks at most %d",
			len(asks), maxWatched).
			WithHint("one request per address, so split the list — by team or by site").WithInput("urls")
	}

	within, timeout := req.Duration("warn-within"), req.Duration("timeout")
	// Written into a slot each, so which site answered first decides nothing about the
	// order: a tile whose rows move is one nobody can read at a glance.
	sites := make([]site, len(asks))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(watchConcurrency, len(asks)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				sites[i] = visit(ctx, sender, req.Surface(), asks[i], within, timeout)
			}
		}()
	}
feed:
	for i := range asks {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// The certificate has no Priority, which would keep it off every tile where all the sites
	// share one: a column that says the same in every row is let back into the cells a tile
	// has over, and one its table can do without is not.
	t := view.Table{Columns: []view.Column{
		{Name: "Address"},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Code", Kind: view.KindNumber, Priority: 1},
		{Name: "Time", Kind: view.KindDuration, Priority: 2},
		{Name: "Certificate", Kind: view.KindDuration},
		{Name: "Detail"},
	}}
	failed := 0
	for _, s := range sites {
		t.Add(s.cells()...)
		if s.grade == view.GradeFail {
			failed++
		}
	}
	t.Total = len(t.Rows)
	// The exit status is what a cron job reads, and the table is drawn first, whole
	// (plugin.AnsweredError): the sites that did answer are not one error with the one that
	// did not. A refused address counts, since nobody knows whether that site is up.
	if failed > 0 {
		return nil, &plugin.AnsweredError{View: t, Err: view.Errorf("http.watch.down",
			"%d of %s not up", failed, format.Count(len(sites), "address", "addresses")).
			WithHint("the rows marked down or refused above say why")}
	}
	return t, nil
}

// asked is one entry of the list: the request it is, and the address as its row says it.
type asked struct {
	*stdhttp.Request
	shown string
}

// siteRequest is the request for one entry of the list, refused when it is no web address.
//
// **An address that signs in is refused rather than sent.** The list is a plain file, the
// address is drawn on a screen that stays open, and a site that answers 401 is up. What is
// said of it goes through textclean.Address, as every address here does, which takes out
// what stands before the host.
func siteRequest(ctx context.Context, entry string, own bool) (asked, *view.Error) {
	entry = strings.TrimSpace(entry)
	const spelling = "an entry is a web address — example.com, https://shop.example.com/health"
	if entry == "" {
		return asked{}, view.Errorf("http.watch.entry", "an entry of the list is empty").WithHint(spelling)
	}
	address, given := withScheme(entry, own), textclean.Address(entry)
	r, err := stdhttp.NewRequestWithContext(ctx, stdhttp.MethodGet, address, nil)
	if err != nil {
		return asked{}, view.Errorf("http.watch.entry", "%q does not parse as a web address%s", given, textclean.Unparsed(address, err)).
			WithHint(spelling)
	}
	switch {
	case r.URL.Scheme != "http" && r.URL.Scheme != "https":
		return asked{}, view.Errorf("http.watch.entry", "%q is not an http or https address", given).WithHint(spelling)
	case r.URL.Hostname() == "":
		return asked{}, view.Errorf("http.watch.entry", "%q names no host", given).WithHint(spelling)
	case r.URL.User != nil:
		return asked{}, view.Errorf("http.watch.credentials", "%q signs in, and this list holds no credentials", given).
			WithHint("leave out what stands before the @: a site that asks for a sign-in answers 401, which is up")
	}
	r.URL.RawQuery = encodedQuery(r.URL.RawQuery)
	setDefaultHeaders(r.Header, "")
	// One request a minute at the soonest is no reason to hold fifty connections open.
	r.Close = true
	return asked{r, strings.TrimPrefix(textclean.Address(address), "https://")}, nil
}

// site is what became of one address.
type site struct {
	address string
	status  string
	grade   view.Grade
	// code is what the site answered, 0 when it did not.
	code int
	took time.Duration
	// ends is when the certificate that ends first does, zero for a site that showed none.
	ends time.Time
	why  []string
}

func (s site) cells() []view.Cell {
	code, took, left := view.Plain(""), view.Plain(""), view.Plain("")
	if s.code != 0 {
		code = view.Number(strconv.Itoa(s.code), float64(s.code))
		took = view.Duration(s.took.Round(time.Millisecond).String(), s.took)
	}
	if now := time.Now(); !s.ends.IsZero() {
		said := format.LeftUntil(s.ends, now)
		if s.ends.Before(now) {
			said = "expired " + format.RelativeAt(s.ends, now)
		}
		// Counted in seconds and not as a Duration, which an end in 9999 is too far off for.
		left = view.Number(said, float64(s.ends.Unix()-now.Unix()))
	}
	return []view.Cell{view.Plain(s.address), view.Status(s.status, s.grade), code, took, left,
		view.Plain(strings.Join(s.why, ", "))}
}

// fails is s that is not up, in the word of its status and with the reason.
func (s site) fails(status, why string) site {
	s.status, s.grade, s.why = status, view.GradeFail, append(s.why, why)
	return s
}

// warns is s with something to see to, which takes nothing from a site that is down.
func (s site) warns(why string) site {
	if s.grade != view.GradeFail {
		s.status, s.grade = "WARN", view.GradeWarn
	}
	s.why = append(s.why, why)
	return s
}

// visit asks one site and grades what it does. It never fails: whatever happens is the
// site's row, and the others are asked all the same.
func visit(ctx context.Context, sender *stdhttp.Client, sf plugin.Surface, ask asked, within, timeout time.Duration) site {
	ctx, cancel := noanswer.WithTimeout(ctx, timeout)
	defer cancel()
	r := ask.WithContext(ctx)
	s := site{address: ask.shown, status: "ok", grade: view.GradeOK}
	// Checked before anything picks a route, as doRequest does and for its reasons: through
	// a proxy this is the only check the site's own address gets.
	if err := guard.Check(ctx, r.URL); err != nil {
		return s.unanswered(ctx, sf, r, err)
	}
	start := time.Now()
	resp, err := sender.Do(guard.ThroughProxy(r))
	if err != nil {
		return s.unanswered(ctx, sf, r, err)
	}
	defer resp.Body.Close()
	// Not the site's answer, though it reads as one below 500, so the row has no code of it.
	if resp.StatusCode == stdhttp.StatusProxyAuthRequired && relayed(r) {
		return s.fails("down", "the proxy on the way asks for a sign-in, and the site was not asked")
	}
	s.took, s.code = time.Since(start), resp.StatusCode
	s = s.answered(resp)
	if resp.TLS != nil {
		s = s.certified(resp.TLS.PeerCertificates, within)
	}
	return s
}

// answered grades the code a site gave. A 401, a 403 and a redirect are a site that is up
// and says so in its code; a 404 and a 410 are one that no longer has what the list asks
// for, which nobody notices of an address that still answers.
func (s site) answered(resp *stdhttp.Response) site {
	said := statusText(resp.StatusCode)
	switch {
	case resp.StatusCode >= 500:
		if said == "" {
			said = "the server answered with an error"
		}
		return s.fails("down", said)
	case resp.StatusCode == stdhttp.StatusNotFound, resp.StatusCode == stdhttp.StatusGone:
		return s.warns(said)
	case resp.StatusCode/100 == 2, said == "":
		return s
	}
	// Where it leads is the server's to write, so it is quoted, cut, and without what would
	// sign in there.
	if to, err := resp.Location(); err == nil && resp.StatusCode/100 == 3 {
		said = "redirects to " + textclean.Quoted(textclean.Address(to.String()), maxLeadsTo)
	}
	s.why = append(s.why, said)
	return s
}

// certified grades the certificates a site showed by the one that ends first, as cert.expiry
// does, so that the two say the same of one host.
func (s site) certified(chain []*x509.Certificate, within time.Duration) site {
	first := x509check.EndsFirst(chain)
	if first == nil {
		return s
	}
	s.ends = first.NotAfter
	which := "the certificate"
	if first != chain[0] {
		which = "an intermediate certificate"
	}
	switch {
	case time.Now().After(first.NotAfter):
		return s.warns(which + " has expired")
	case x509check.Expiring(first.NotAfter, within):
		return s.warns(which + " ends within " + plugin.FormatDuration(within))
	}
	return s
}

// unanswered is s for a site that err kept from answering r.
//
// In rta's words throughout: Go's quote the address with what is in its query, and the first
// line of an answer that is not HTTP, which is the server's to write.
func (s site) unanswered(ctx context.Context, sf plugin.Surface, r *stdhttp.Request, err error) site {
	if why, refused := refusedWhy(sf, err); refused {
		return s.fails("refused", why)
	}
	var lookup *stdnet.DNSError
	var unverified *tls.CertificateVerificationError
	switch {
	// It answered, with a redirect whose address does not parse, which net/http makes an
	// error of and gives no code for.
	case redirect.Unread(err):
		return s.warns("redirects to an address that cannot be read")
	case noanswer.Is(err):
		return s.fails("down", redirect.Cause(r.URL.String(), noanswer.Cause(ctx, r.URL.Hostname(), err)).Error())
	// Before the ones below, each of which would say of the site what is true of the proxy.
	case plugin.AtProxy(err):
		return s.fails("down", "the request got no further than the proxy on the way")
	case errors.As(err, &lookup) && lookup.IsNotFound:
		return s.fails("down", "the name does not resolve")
	case errors.As(err, &lookup):
		return s.fails("down", "the resolver could not look the name up")
	case errors.As(err, &unverified):
		if first := x509check.EndsFirst(unverified.UnverifiedCertificates); first != nil {
			s.ends = first.NotAfter
		}
		return s.fails("down", unverifiedWhy(err))
	case plugin.DialRefused(err):
		return s.fails("down", "connection refused")
	case plugin.DialUnroutable(err):
		return s.fails("down", "no route to the host")
	case errors.Is(err, stdhttp.ErrSchemeMismatch):
		return s.fails("down", "answers in plain http: write the address with http://")
	case redirect.Garbled(err), redirect.NotHTTP(err):
		return s.fails("down", "what answered is not HTTP")
	case strings.Contains(err.Error(), "tls: "):
		return s.fails("down", "the TLS handshake failed")
	case errors.Is(err, io.EOF), errors.Is(err, syscall.ECONNRESET):
		return s.fails("down", "the connection was closed before an answer")
	}
	return s.fails("down", "the request failed: "+sf.CapabilityName("http.get")+" says how")
}

// refusedWhy is why the address guard stopped a request, and what to do about it for whoever
// can: the setting is named to the person at the terminal, and an agent is told that no
// grant moves it, as every http call tells them (unanswered.Blocked).
func refusedWhy(sf plugin.Surface, err error) (why string, refused bool) {
	_, input, blocked := unanswered.Blocked(sf, "urls", err)
	switch {
	case !blocked:
		return "", false
	case input == "urls":
		return "write the address as its four numbers, as in 192.0.2.10", true
	case input == "local-network":
		return "not a public address: " + sf.InputName(input) + " allows a service of your own, as " +
			"`watch.local-network: true` does under `plugins: http:`", true
	case sf == plugin.SurfaceMCP:
		return "not a public address, and a grant does not change that", true
	}
	return "an address rta never connects to", true
}

// unverifiedWhy is what is wrong with a certificate that did not verify.
func unverifiedWhy(err error) string {
	var invalid x509.CertificateInvalidError
	var name x509.HostnameError
	switch {
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		// Go has one reason for a certificate past its dates and one before them.
		if invalid.Cert != nil && time.Now().Before(invalid.Cert.NotBefore) {
			return "the certificate is not valid yet"
		}
		return "the certificate has expired"
	case errors.As(err, &name):
		return "the certificate is for another name"
	case plugin.CertRevoked(err):
		return "the certificate is revoked"
	case plugin.CertUntrusted(err):
		return "the certificate is not trusted"
	}
	return "the certificate did not pass this machine's checks"
}
