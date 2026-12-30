package net

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/net/publicsuffix"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/builtin/internal/unanswered"
	"github.com/this-is-tobi/rta/internal/clock"
	"github.com/this-is-tobi/rta/internal/publicnet"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	codeDomainName = "net.domain.invalid"
	codeDomainFree = "net.domain.unregistered"
	codeNoRDAP     = "net.domain.nordap"
	codeRDAP       = "net.domain.failed"
	codeRDAPLimit  = "net.domain.limited"
	codeRDAPAnswer = "net.domain.answer"
	codeRDAPInside = "net.domain.blocked"
)

// maxRDAP bounds what is read of a registry's answer and of IANA's list, which is some
// seventy kilobytes and the larger of the two.
const maxRDAP = 1 << 20

// A registry's answer is a stranger's document. A domain has at most thirteen name
// servers and a handful of statuses, and what each is called is short.
const (
	maxListed = 20
	maxCalled = 80
)

// registriesKept is how long IANA's list is used before it is read again. A top-level
// domain changes its registry's address a few times a year in all of them together.
const registriesKept = 24 * time.Hour

// domainRefresh is how often a dashboard tile of a domain is run again. What it says moves
// once a day, and a registry counts the questions an address asks it and stops answering.
const domainRefresh = 6 * time.Hour

const notSaid = "not said by the registry"

func domainCapability() plugin.Capability {
	return plugin.Capability{
		ID:         "net.domain",
		Title:      "Domain",
		Summary:    "When a domain ends, who it is registered with, its name servers and locks",
		Keywords:   []string{"whois", "rdap", "registrar", "expiry", "renew"},
		Safety:     plugin.Read,
		Idempotent: true,
		// The name goes to a third party and what comes back is a stranger's text,
		// as with net.dns, though the caller does not choose who is asked.
		NeedsGrant: true, Scope: "name",
		Description: "Asks the registry of the domain over RDAP, which took the place of whois. The name may be " +
			"any host in the domain: www.example.co.uk is answered for example.co.uk, and only that is sent. " +
			"IANA's list says which registry to ask. The registry of some countries does not answer, .it and .eu " +
			"among them, and some do not say when a domain ends, .de among them. Who holds a domain is " +
			"not shown.\n\n" +
			"A domain that nobody has is an error of its own, whose code is net.domain.unregistered.",
		Agent: "The name may be any host in the domain; only the registered part is sent. `ends` is graded, and " +
			"days_left in `numbers` counts down to it. A domain nobody has fails with net.domain.unregistered. Who holds " +
			"it is not shown.",
		Examples: []plugin.Example{
			{Title: "when a domain has to be renewed", Inputs: map[string]any{"name": "example.com"}},
		},
		Inputs: []plugin.Field{
			{Name: "name", Type: plugin.String, Positional: true, Required: true,
				Help: "the domain, or a host in it: example.com, www.example.com"},
			{Name: "warn-within", Type: plugin.Duration, Config: "domain.warn-within", Default: "30d", Min: "1d", Max: "730d",
				Help: "flag a domain that ends within this long, such as 30d"},
			{Name: "timeout", Type: plugin.Duration, Config: "domain.timeout", Default: "15s", Min: "1s", Max: "2m",
				Help: "how long the registry has to answer"},
		},
		Refresh: domainRefresh,
		Keep:    true,
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return domainAt(ctx, req, publicRegistries)
		},
	}
}

// registries is where domains are registered, and how each is reached. The fields are the
// tests' to set, whose registries are on loopback; scheme is the only one a registry is
// asked over.
type registries struct {
	guard        *publicnet.Guard
	list, scheme string
	// unlisted are the registries that answer without being on IANA's list, by
	// top-level domain. The list goes before them.
	unlisted map[string]string

	mu    sync.Mutex
	read  time.Time
	known map[string]string
}

const identityDigital = "https://rdap.identitydigital.services/rdap/"

// publicRegistries is IANA's list and the registries it lacks. A country's registry has no
// duty to be on it, as a generic domain's has, and each of these was asked for a name of its
// own before it was written here.
var publicRegistries = &registries{
	guard: &publicnet.Guard{}, list: "https://data.iana.org/rdap/dns.json", scheme: "https",
	unlisted: map[string]string{
		"ac": identityDigital, "ag": identityDigital, "bz": identityDigital, "gi": identityDigital, "io": identityDigital,
		"lc": identityDigital, "me": identityDigital, "mn": identityDigital, "sh": identityDigital, "vc": identityDigital,
		"ch": "https://rdap.nic.ch/", "li": "https://rdap.nic.li/", "co": "https://rdap.registry.co/co/",
		"de": "https://rdap.denic.de/", "so": "https://rdap.nic.so/", "us": "https://rdap.nic.us/",
	},
}

// rdapDomain is what is read of a registry's answer (RFC 9083).
type rdapDomain struct {
	Class  string   `json:"objectClassName"`
	Name   string   `json:"ldhName"`
	Error  int      `json:"errorCode"`
	Status []string `json:"status"`
	Events []struct {
		Action string `json:"eventAction"`
		Date   string `json:"eventDate"`
	} `json:"events"`
	NameServers []struct {
		Name string `json:"ldhName"`
	} `json:"nameservers"`
	SecureDNS struct {
		Signed *bool             `json:"delegationSigned"`
		Keys   []json.RawMessage `json:"keyData"`
		DS     []json.RawMessage `json:"dsData"`
	} `json:"secureDNS"`
	Entities []rdapEntity `json:"entities"`
}

type rdapEntity struct {
	Roles     []string        `json:"roles"`
	Handle    string          `json:"handle"`
	Card      json.RawMessage `json:"vcardArray"`
	PublicIDs []struct {
		Type string `json:"type"`
		ID   string `json:"identifier"`
	} `json:"publicIds"`
}

func domainAt(ctx context.Context, req plugin.Request, at *registries) (view.View, error) {
	name, verr := registeredName(req.Surface(), req.String("name"))
	if verr != nil {
		return nil, verr
	}
	ctx, cancel := noanswer.WithTimeout(ctx, req.Duration("timeout"))
	defer cancel()
	tld := name[strings.LastIndexByte(name, '.')+1:]
	base, verr := at.registryOf(ctx, req.Surface(), tld)
	if verr != nil {
		return nil, verr
	}
	got, verr := at.ask(ctx, req.Surface(), base, name)
	if verr != nil {
		return nil, verr
	}
	return got.page(name, hostOf(base), time.Now(), req.Duration("warn-within")), nil
}

// registeredName is the name a registry has of the one typed: the label before the last
// that names are registered under, and that. A host's own labels are not sent, which are
// nothing to the registry and may say more than a domain does.
//
// **The list of suffixes says where that is, and asking cannot.** A registry that is asked
// for co.uk answers with a domain, so going up from the end until one is found ends at the
// suffix. The list has the suffixes that companies give names under as well: github.io is
// one, and a domain that is registered and ends like any other.
//
// What no name holds is refused as net.dns does, and white space around it for the reason
// given there: the name is this capability's record.
func registeredName(sf plugin.Surface, typed string) (string, *view.Error) {
	shown := textclean.Address(typed)
	bad := func(hint, format string, args ...any) (string, *view.Error) {
		return "", view.Errorf(codeDomainName, format, args...).WithHint(hint).WithInput("name")
	}
	if stdnet.ParseIP(typed) != nil {
		return bad("`"+sf.Call("net.dns", plugin.Arg{Name: "name", Value: typed, Positional: true})+"` gives the name of an address",
			"%s is an address, and what a registry has is names", shown)
	}
	name := strings.ToLower(asciiName(typed))
	if !isQueryName(name) {
		return bad("give a domain or a host in it, with nothing around it: example.com, www.example.com", "%q is not a domain", shown)
	}
	suffix, public := publicsuffix.PublicSuffix(name)
	for !public && strings.Contains(suffix, ".") {
		_, below, _ := strings.Cut(suffix, ".")
		suffix, public = publicsuffix.PublicSuffix(below)
	}
	if name == suffix {
		return bad("give a name below it, such as example."+suffix, "names are registered under %s, and it is not one of them", suffix)
	}
	labels := strings.Split(strings.TrimSuffix(name, "."+suffix), ".")
	return labels[len(labels)-1] + "." + suffix, nil
}

// asciiName is name in the form a zone publishes it, without the dot that may end it.
func asciiName(name string) string {
	if strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) {
		name = textclean.ASCIIHost(name)
	}
	return strings.TrimSuffix(name, ".")
}

// registryOf is the address of the registry of tld, a slash at its end.
func (r *registries) registryOf(ctx context.Context, sf plugin.Surface, tld string) (string, *view.Error) {
	known, verr := r.listed(ctx, sf)
	if verr != nil {
		return "", verr
	}
	base, listed := known[tld]
	if base == "" {
		base = r.unlisted[tld]
	}
	if base != "" {
		return base, nil
	}
	if suffix, public := publicsuffix.PublicSuffix(tld); !listed && !public {
		return "", view.Errorf(codeDomainName, ".%s is no top-level domain, so no registry has names below it", suffix).
			WithHint("a name that a network gives out itself is one for " + sf.CapabilityName("net.dns")).WithInput("name")
	}
	verr = view.Errorf(codeNoRDAP, "the registry of .%s answers no RDAP query that rta knows of", tld)
	if listed {
		verr = view.Errorf(codeNoRDAP, "the registry of .%s answers over plain http alone, which is not read: "+
			"anyone on the way could answer in its place", tld)
	}
	return "", verr.WithInput("name").
		WithHint("https://www.iana.org/domains/root/db/" + tld + ".html names the registry, whose own site says whose a domain is")
}

// listed is IANA's list: the address of a registry by top-level domain, and "" for one that
// has none over r.scheme.
func (r *registries) listed(ctx context.Context, sf plugin.Surface) (map[string]string, *view.Error) {
	r.mu.Lock()
	known, read := r.known, r.read
	r.mu.Unlock()
	if known != nil && clock.Since(read, time.Now()) < registriesKept {
		return known, nil
	}
	const what = "IANA's list of registries"
	status, body, verr := r.get(ctx, sf, r.list, "application/json", "reading "+what)
	if verr != nil {
		return nil, verr
	}
	if status != http.StatusOK {
		return nil, view.Errorf(codeRDAP, "reading %s: %s answered %d", what, hostOf(r.list), status).WithHint("try again in a while")
	}
	// Each service is two lists: the domains, and the addresses of who answers for them.
	var list struct {
		Services [][][]string `json:"services"`
	}
	err := json.Unmarshal(body, &list)
	known = map[string]string{}
	for _, service := range list.Services {
		if len(service) < 2 {
			continue
		}
		base := r.usable(service[1])
		for _, tld := range service[0] {
			known[strings.ToLower(tld)] = base
		}
	}
	if err != nil || len(known) == 0 {
		return nil, view.Errorf(codeRDAPAnswer, "%s from %s is not one rta can read", what, hostOf(r.list)).
			WithHint("a proxy or a sign-in page may have answered in its place")
	}
	r.mu.Lock()
	r.known, r.read = known, time.Now()
	r.mu.Unlock()
	return known, nil
}

// usable is the first of a registry's addresses that is over r.scheme, or "".
func (r *registries) usable(addresses []string) string {
	for _, address := range addresses {
		if u, err := url.Parse(address); err == nil && u.Scheme == r.scheme && u.Host != "" {
			return strings.TrimSuffix(address, "/") + "/"
		}
	}
	return ""
}

// ask is what the registry at base says of name.
func (r *registries) ask(ctx context.Context, sf plugin.Surface, base, name string) (rdapDomain, *view.Error) {
	registry := hostOf(base)
	var got rdapDomain
	status, body, verr := r.get(ctx, sf, base+"domain/"+name, "application/rdap+json", "asking "+registry+" about "+name)
	if verr != nil {
		return got, verr
	}
	free := view.Errorf(codeDomainFree, "%s is not registered, says %s", name, registry).WithInput("name").
		WithHint("check the spelling — if it is free it may still be a name the registry keeps back, which a registrar can tell")
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return got, free
	case http.StatusTooManyRequests:
		return got, view.Errorf(codeRDAPLimit, "%s answers no more about %s for now: it was asked too often from here", registry, name).
			WithHint("wait a few minutes: a registry counts the questions of an address, whoever asked them")
	default:
		return got, view.Errorf(codeRDAP, "%s answered %d about %s", registry, status, name).WithHint("try again in a while")
	}
	err := json.Unmarshal(body, &got)
	said := strings.TrimSuffix(strings.ToLower(got.Name), ".")
	switch {
	case err == nil && got.Error == http.StatusNotFound:
		return got, free
	case err != nil || got.Class != "domain" || len(body) > maxRDAP:
		return got, view.Errorf(codeRDAPAnswer, "what %s answered about %s is no description of a domain", registry, name).
			WithHint("a proxy or a sign-in page may have answered in its place")
	case said != "" && said != name:
		return got, view.Errorf(codeRDAPAnswer, "%s was asked about %s and answered about %s", registry, name, called(said)).
			WithHint("nothing of it is shown, since it is about another domain")
	}
	return got, nil
}

// client goes where the guard lets it, the hops of a redirect as well, and from https to
// nothing else.
func (r *registries) client() *http.Client {
	return &http.Client{Transport: r.guard.RoundTripper(), CheckRedirect: redirect.Follow}
}

// get is one request to a registry or for the list of them. doing says what for, where it
// fails. The body is read to one byte past the limit, which tells one that is longer.
func (r *registries) get(ctx context.Context, sf plugin.Surface, address, accept, doing string) (int, []byte, *view.Error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, nil, view.Errorf(codeRDAP, "%s: %v", doing, err).WithHint("the registry's address is not one rta can ask")
	}
	req.Header.Set("Accept", accept)
	client := r.client()
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		err = noanswer.Cause(ctx, "", err)
		said := redirect.Cause(address, err)
		// No way round it is offered, as http.get has one: nobody's own service
		// is a registry on the internet.
		var blocked *publicnet.Blocked
		if errors.As(err, &blocked) {
			return 0, nil, view.Errorf(codeRDAPInside, "%s: %v", doing, said).
				WithHint("a registry is asked at a public address alone — this network's resolver, or whoever answered, leads elsewhere")
		}
		hint, _ := unanswered.Hint(sf, address, err)
		return 0, nil, view.Errorf(codeRDAP, "%s: %v", doing, said).WithHint(hint)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(redirect.Body(address, resp), maxRDAP+1))
	if err != nil {
		return 0, nil, view.Errorf(codeRDAP, "%s: %v", doing, noanswer.Unfinished(ctx, err)).WithHint("try again in a while")
	}
	return resp.StatusCode, body, nil
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.Host
}

// page is d as it is shown. Every line is graded on purpose or drawn plain, since what
// follows a key is the registry's text.
func (d rdapDomain) page(name, registry string, now time.Time, within time.Duration) view.KeyValue {
	kv := view.KeyValue{}
	line := func(key, value string, grade view.Grade) {
		if value == "" {
			value = notSaid
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: key, Value: value, Status: grade})
	}
	line("domain", name, view.GradePlain)
	ends, when := d.event("expiration")
	line("ends", ends, view.GradePlain)
	if !when.IsZero() {
		last := &kv.Pairs[len(kv.Pairs)-1]
		last.Figure, last.Status = "days_left", view.GradeOK
		kv.Numbers = map[string]float64{"days_left": float64(format.DaysBetween(now, when))}
		switch {
		case !when.After(now):
			last.Status = view.GradeFail
		case when.Before(now.Add(within)):
			last.Status = view.GradeWarn
		}
	}
	registered, _ := d.event("registration")
	line("registered", registered, view.GradePlain)
	if changed, _ := d.event("last changed"); changed != "" {
		line("changed", changed, view.GradePlain)
	}
	if moved, _ := d.event("transfer"); moved != "" {
		line("transferred", moved, view.GradePlain)
	}
	line("registrar", d.registrar(), view.GradePlain)
	servers := make([]string, 0, len(d.NameServers))
	for _, s := range d.NameServers {
		servers = append(servers, strings.TrimSuffix(strings.ToLower(s.Name), "."))
	}
	line("name-servers", someOf(servers), view.GradePlain)
	line("dnssec", d.signed(), view.GradePlain)
	line("status", someOf(d.Status), d.standing())
	line("registry", registry, view.GradePlain)
	return kv
}

// event is when action was, or will be, as it is shown and as a moment. A date that cannot
// be read is shown as it was given: that a domain ends on a day rta cannot read is not that
// its registry does not say when.
func (d rdapDomain) event(action string) (string, time.Time) {
	for _, e := range d.Events {
		if !strings.EqualFold(e.Action, action) {
			continue
		}
		when, ok := rdapDate(e.Date)
		switch {
		case !ok:
			return `"` + called(e.Date) + `", which is no date`, time.Time{}
		case when.IsZero():
			return "", when
		}
		return format.When(when), when
	}
	return "", time.Time{}
}

// rdapDate reads a date as registries write one: RFC 3339, which is the rule, and without
// its zone or its time of day, which are not.
func rdapDate(said string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", time.DateOnly} {
		if t, err := time.Parse(layout, said); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// standing is how the statuses of a domain grade it. One that is held is in no zone, and
// one in redemption or about to be deleted is lost unless its holder acts; one on its way to
// another registrar may be theirs or a theft. The locks are the usual ones.
func (d rdapDomain) standing() view.Grade {
	grade := view.GradePlain
	for _, status := range d.Status {
		switch strings.ToLower(status) {
		case "client hold", "server hold", "redemption period", "pending delete":
			return view.GradeFail
		case "pending transfer":
			grade = view.GradeWarn
		}
	}
	return grade
}

// signed is whether the zone above has a key for this one. The registry of .de gives the
// key and not the answer.
func (d rdapDomain) signed() string {
	switch s := d.SecureDNS; {
	case len(s.Keys) > 0 || len(s.DS) > 0 || s.Signed != nil && *s.Signed:
		return "signed"
	case s.Signed != nil:
		return "not signed"
	}
	return ""
}

// registrar is who the domain was registered through, by the name on its card, its number
// on IANA's list or what the registry calls it. The other entities are people, and are not
// read.
func (d rdapDomain) registrar() string {
	at := slices.IndexFunc(d.Entities, func(e rdapEntity) bool { return slices.Contains(e.Roles, "registrar") })
	if at < 0 {
		return ""
	}
	e := d.Entities[at]
	for _, property := range []string{"fn", "org"} {
		if name := e.card(property); name != "" {
			return called(name)
		}
	}
	for _, id := range e.PublicIDs {
		if id.Type == "IANA Registrar ID" && id.ID != "" {
			return "number " + called(id.ID) + " on IANA's list"
		}
	}
	return called(e.Handle)
}

// card is the text of a property of the entity's card, a list of lists each of which is a
// property's name, its parameters, its type and its value (RFC 7095). An organisation's
// value may be a list as well, its own name first.
func (e rdapEntity) card(property string) string {
	var card []json.RawMessage
	var properties [][]any
	if json.Unmarshal(e.Card, &card) != nil || len(card) < 2 || json.Unmarshal(card[1], &properties) != nil {
		return ""
	}
	for _, p := range properties {
		if len(p) < 4 || p[0] != property {
			continue
		}
		value := p[3]
		if several, ok := value.([]any); ok && len(several) > 0 {
			value = several[0]
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

// called is a name of the registry's as it is shown: short, and on one line. None is
// nothing, where a list has it as an empty name in quotes.
func called(name string) string {
	if name == "" {
		return ""
	}
	return plugin.ListedName(format.Clip(name, maxCalled))
}

// someOf is names on one line, and how many there are past the ones shown.
func someOf(names []string) string {
	shown := make([]string, 0, min(len(names), maxListed))
	for _, name := range names[:min(len(names), maxListed)] {
		shown = append(shown, called(name))
	}
	line := strings.Join(shown, ", ")
	if rest := len(names) - len(shown); rest > 0 {
		line += fmt.Sprintf(" and %d more", rest)
	}
	return line
}
