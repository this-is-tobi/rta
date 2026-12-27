package plugin

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/this-is-tobi/rta/internal/servicefield"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Service declares, once, the connection a plugin opens to the one service it
// fronts: the settings that say where a call goes and how its server is
// checked, and what a handler reads back from them — Target for where, TLS for
// how, HTTPClient for an HTTP API's client, and Refusal for the words of a
// connection that failed.
//
// **Every connection plugin wrote these for itself, and the copies drifted.**
// Eight read a CA file for themselves. Six decided whether the settings
// asked for TLS, and one of them forgot key-file, so a client key given alone
// left the call, password and all, in the clear. Two HTTP clients dropped the
// operator's proxy the moment a CA was named, and three plugins refused every
// redirect, under three codes. A plugin builds one Service, puts Fields in
// each capability's Inputs beside the credential and the inputs that are the
// product's own, and calls the methods from its handlers. Nothing here is a
// first-party privilege: a third-party plugin imports the same package.
type Service struct {
	// Namespace prefixes every code a refusal carries: "vault" gives
	// vault.tls.ca.unreadable.
	Namespace string
	// Product names the service in a sentence: "Vault", "Redis".
	Product string
	// Reach is the setting that says where a call goes, by the role a forward
	// fills it in: EndpointURL declares `url`, EndpointAddress `address`, and
	// EndpointHost `host` beside `port`.
	Reach EndpointRole
	// Default is where a call goes when nothing says, in Reach's form: a URL,
	// host[:port], or a host.
	Default string
	// URLForm says what `url` holds in this product, in the words that follow
	// "url is": the base its API answers under and what that looks like, "the REST
	// API's base, https://<host>/api/v3 for a GitHub Enterprise Server". It is said
	// wherever a reader has to write one: in url's Help, in the refusal of one that
	// cannot be used, and beside a refused redirect that does not say where the
	// service is now. Never beside one that does, which gives the whole url.
	URLForm string
	// Port is the service's own port: what an address naming none is given,
	// `port`'s default, and what a refusal of a port nothing listens on names.
	// A URL's scheme says its own, so a URL service may leave it 0.
	Port int
	// PortHint, when set, is the sentence said of the product's ports beside a dial
	// that was refused, in place of the one Port makes there, "Vault listens on 8200
	// by default": for a product with more than one, "Keycloak listens on 8080 for
	// HTTP and 8443 for HTTPS by default", or with one that will not answer this.
	PortHint string
	// Switch is how the settings switch transport security: TLSByScheme for
	// an HTTP API, whose URL's scheme is the switch; TLSOnOff; or TLSModes.
	// Not a field called TLS, which is the method a handler reads the plan by.
	Switch TLSSwitch
	// ClientCert offers cert-file and key-file, for a service that
	// authenticates a client by its certificate.
	ClientCert bool
	// CA is whose certificates the CA in ca-file is asked about: the server's
	// alone when zero, CAForServer.
	CA CAUse
	// Redirects is an HTTP API's redirect policy; the zero value is
	// RedirectSameOrigin.
	Redirects RedirectPolicy
	// RedirectHint, when set, is said beside a refused redirect to another
	// address: what in this product sends one, and what to point url at
	// instead.
	RedirectHint string
	// RedirectCause, when set, says what in this product sends a redirect, as a
	// clause of its own: "a standby node answers what it cannot serve by naming the
	// active node". It opens the hint of every refused redirect it can be behind:
	// one to another address, through a forward too, one down to plain HTTP and one
	// that loops. RedirectHint is said of the first alone, reached without a
	// forward, and takes the place of the url the redirect gave, which this leaves
	// where it was.
	RedirectCause string
	// ResponseTimeout is how long HTTPClient's requests wait for a response's
	// headers, 30 seconds when zero. An API that answers one request only once
	// long work is done — a snapshot made before a byte of it is sent — sets
	// it to what that work takes, or to NoTimeout; a request's context still
	// ends it sooner.
	ResponseTimeout time.Duration
}

// NoTimeout is a Service's ResponseTimeout for work whose length nobody can
// say: its requests wait for their response until their context ends. It is the
// whole service's, so it is for one that does such work: a server that takes a
// request and never answers then holds the call until its caller gives up.
const NoTimeout time.Duration = -1

// TLSSwitch is how a Service's settings switch transport security.
type TLSSwitch int

const (
	// TLSByScheme: no switch of its own; https:// in `url` is TLS, checked as
	// verify-full. A CA, a server name or a client certificate beside http://
	// is refused (<ns>.tls.ca.unused and its siblings), never ignored: it is
	// the setting an operator wrote for the https:// address, still there the
	// day url is pointed at a plain one.
	TLSByScheme TLSSwitch = iota
	// TLSOnOff: `tls`, a Bool, off by default. A CA, a server name or either
	// half of a client pair turns it on, at verify-full: each means something
	// only over TLS, and the alternative is a value that does nothing in
	// silence until --tls is typed beside it.
	TLSOnOff
	// TLSModes: `tls`, one of the five modes, for a database that offers TLS
	// on its plain port. A file or a name beside a mode that does not read it
	// is refused. Through a forward, where the host turns the mode off, any of
	// them turns it back on, at verify-full.
	TLSModes
)

// CAUse is whose certificates a Service checks against the CA in ca-file.
type CAUse int

const (
	// CAForServer: the server's alone. Beside an http:// url nothing reads it, and
	// it is refused (<ns>.tls.ca.unused).
	CAForServer CAUse = iota
	// CAForProxy: beside an http:// url, that of an https:// proxy on the way there
	// as well, which is the only one such a call meets. With no such proxy on the
	// way nothing reads it, and it is refused as ever.
	//
	// **For a product whose operators do put its http:// address behind such a
	// proxy, and never by default.** A CA written for the server's https:// address
	// is still there the day url names the http:// one, and being refused is how the
	// operator learns that the call would go out in the clear. The proxy sends it on
	// that way too: read for the proxy, the CA lets it.
	CAForProxy
	// CAForEveryHost: that of every host the plugin's calls meet: its server, each
	// host no setting names that the plugin asks with ElsewhereClient, and an https://
	// proxy on the way to one of those or to an http:// url. Never refused beside an
	// http:// url, whatever is on the way there: those other hosts are asked over
	// https all the same. An https:// url behind such a proxy is refused as ever
	// (<ns>.proxy.tls).
	//
	// **For a product that hands a call on to such hosts**, the storage of its logs
	// or the services of a cloud's catalog, since an organisation's one CA has as
	// often as not issued every one of their certificates and only the operator
	// knows. The cost is CAForProxy's, and is paid with no proxy at all: that a call
	// to an http:// url goes out in the clear is no longer said by a CA beside it.
	CAForEveryHost
)

// The five modes TLSModes offers, as libpq spells them and MySQL's
// --ssl-mode orders them.
const (
	TLSDisable    = "disable"
	TLSPrefer     = "prefer"
	TLSRequire    = "require"
	TLSVerifyCA   = "verify-ca"
	TLSVerifyFull = "verify-full"
)

var tlsModes = []string{TLSDisable, TLSPrefer, TLSRequire, TLSVerifyCA, TLSVerifyFull}

// Fields are the Service's settings: the endpoint, then tls, ca-file,
// tls-server-name, and cert-file and key-file, as Switch and ClientCert say.
// Append the credential and the inputs that are the product's own. A plugin
// may reword a returned Help for what its protocol adds. It leaves Name, Type,
// Config, Local and Endpoint as they are: the methods here read a setting by
// its name, and the names, the keys and the roles are what the host, a profile
// and every other plugin read the same way. The conformance suite holds it to
// that, and a connection to having come from here (sdktest.RuleService).
//
// **Every one is Local, keyed by its own name.** Where a call goes and how
// its server is checked are the operator's to say: a caller that could choose
// them would choose where the credential goes and which certificate is good
// enough, and a path read off this machine's disk is a file-read primitive
// the moment a caller can name it.
//
// It panics for a Service that cannot exist — a URL with a TLS switch of its
// own, an address with no port to give one that names none — which is a
// declaration's mistake, met the first time the plugin starts.
func (s Service) Fields() []Field {
	if problem := s.problem(); problem != "" {
		panic("plugin: Service " + strconv.Quote(s.Namespace) + " " + problem)
	}
	var fields []Field
	switch s.Reach {
	case EndpointURL:
		help := s.Product + " URL, https:// for TLS"
		if s.URLForm != "" {
			help += " — " + s.URLForm
		}
		fields = append(fields, Field{Name: "url", Type: String, Default: s.Default, Config: "url", Local: true,
			Endpoint: EndpointURL, Group: "network", Help: help})
	case EndpointAddress:
		fields = append(fields, Field{Name: "address", Type: String, Default: s.Default, Config: "address",
			Local: true, Endpoint: EndpointAddress, Group: "network",
			Help: fmt.Sprintf("%s address, host[:port] — port %d when it names none", s.Product, s.Port)})
	default:
		fields = append(fields,
			Field{Name: "host", Type: String, Default: s.Default, Config: "host", Local: true,
				Endpoint: EndpointHost, Group: "network", Help: s.Product + " host"},
			Field{Name: "port", Type: Int, Default: s.Port, Min: 1, Max: 65535, Config: "port", Local: true,
				Endpoint: EndpointPort, Group: "network", Help: s.Product + " port"})
	}
	// What turns TLS on, or which mode reads the setting, said where it is
	// set: the same file means three things under the three switches.
	var caClause, nameClause, certClause string
	switch s.Switch {
	case TLSByScheme:
		caClause, nameClause, certClause = " — an https:// URL only", " — an https:// URL only", " — an https:// URL only"
		if s.CA == CAForProxy {
			caClause += ", or an https:// proxy on the way to an http:// one"
		}
	case TLSOnOff:
		on := "connect over TLS — also on when ca-file, tls-server-name"
		if s.ClientCert {
			on += ", cert-file or key-file"
		}
		fields = append(fields, Field{Name: "tls", Type: Bool, Default: false, Config: "tls", Local: true,
			Endpoint: EndpointTLS, Group: "tls", Help: on + " is set"})
		caClause, nameClause, certClause = " — turns TLS on", " — turns TLS on", " — turns TLS on"
	case TLSModes:
		fields = append(fields, Field{Name: "tls", Type: String, Default: TLSPrefer, Options: slices.Clone(tlsModes),
			Config: "tls", Local: true, Endpoint: EndpointTLS, Group: "tls",
			Help: "TLS mode: disable, prefer (TLS when the server offers it, unverified), require (TLS, unverified), " +
				"verify-ca (the chain checked) or verify-full (the chain and the name checked)"})
		forward := "; through a kube: or ssh: forward it turns TLS on, at verify-full"
		caClause = " — read by verify-ca, which needs one, and verify-full" + forward
		nameClause = " — read by verify-full" + forward
		certClause = " — sent under any mode but disable" + forward
	}
	caHelp := "PEM bundle of the CA the server's certificate is checked against, in place of this machine's own trust store" +
		caClause
	// Whole, and not a clause after the server's: that one says an https:// url is
	// what reads the CA, and here the other hosts do, beside an http:// one.
	if s.CA == CAForEveryHost {
		caHelp = "PEM bundle of the CA that the certificates of " + s.Product + ", and of every other host its calls go " +
			"to, are checked against, in place of this machine's own trust store — read for whichever of them answer over https"
		nameClause += "; " + s.Product + "'s alone, each other host being checked for its own"
	}
	fields = append(fields,
		Field{Name: "ca-file", Type: String, Default: "", Config: "ca-file", Local: true, Group: "tls",
			File: FileCertificates, Suggest: SuggestPath("ca-file"), Help: caHelp},
		Field{Name: "tls-server-name", Type: String, Default: "", Config: "tls-server-name", Local: true, Group: "tls",
			Help: "name the server's certificate is checked for, in place of the host the call reaches" + nameClause})
	if s.ClientCert {
		fields = append(fields,
			Field{Name: "cert-file", Type: String, Default: "", Config: "cert-file", Local: true, Group: "tls",
				Suggest: SuggestPath("cert-file"),
				Help:    "client certificate, PEM, for a server that asks for one" + certClause},
			Field{Name: "key-file", Type: String, Default: "", Config: "key-file", Local: true, Group: "tls",
				Suggest: SuggestPath("key-file"), Help: "private key for cert-file, PEM, unencrypted"})
	}
	for i := range fields {
		declared := fields[i]
		fields[i].service = &declared
	}
	return fields
}

func init() {
	servicefield.Read = func(field any) (bool, string) {
		f, ok := field.(Field)
		if !ok || f.service == nil {
			return false, ""
		}
		return true, f.sinceDeclared()
	}
}

// sinceDeclared is what a plugin changed, of an input a Service declared, that
// the Service or the host reads it by, "" for nothing.
//
// The Service's methods ask a request for each setting by its name and its type
// (tlsSettings): renamed, a CA the operator names is read by nobody, and under
// TLSOnOff no longer turns TLS on. The host reads the key, the role and that it
// is Local. Everything else is the plugin's to change, and plugins do.
func (f Field) sinceDeclared() string {
	was := f.service
	var changed []string
	if f.Name != was.Name {
		changed = append(changed, "Name, which was "+strconv.Quote(was.Name))
	}
	if f.Type != was.Type {
		changed = append(changed, "Type, which was "+string(was.Type))
	}
	if f.Config != was.Config {
		changed = append(changed, "Config, which was "+strconv.Quote(was.Config))
	}
	if f.Local != was.Local {
		changed = append(changed, "Local, which was "+strconv.FormatBool(was.Local))
	}
	if f.Endpoint != was.Endpoint {
		changed = append(changed, "Endpoint, which was "+strconv.Quote(string(was.Endpoint)))
	}
	return strings.Join(changed, ", and ")
}

// problem is what makes s a Service that cannot exist, or "".
func (s Service) problem() string {
	switch {
	case s.Namespace == "" || s.Product == "":
		return "names no Namespace or no Product, and every refusal is worded with both"
	case s.Reach != EndpointURL && s.Reach != EndpointAddress && s.Reach != EndpointHost:
		return fmt.Sprintf("has Reach %q: a Service is reached by a URL, an address, or a host and its port", s.Reach)
	case s.Switch < TLSByScheme || s.Switch > TLSModes:
		return fmt.Sprintf("has Switch %d, which is no TLSSwitch", s.Switch)
	case s.CA < CAForServer || s.CA > CAForEveryHost:
		return fmt.Sprintf("has CA %d, which is no CAUse", s.CA)
	case s.Reach != EndpointURL && s.CA != CAForServer:
		return "reads ca-file for more than its server and is reached by no URL: its driver dials what it is told to, and " +
			"nothing here knows what else"
	case s.Reach == EndpointURL && s.Switch != TLSByScheme:
		return "is reached by URL, whose scheme is its TLS switch: a second switch beside it would one day say the opposite"
	case s.Reach != EndpointURL && s.Switch == TLSByScheme:
		return "switches TLS by a URL's scheme and is reached by no URL"
	case s.Reach != EndpointURL && s.URLForm != "":
		return "says what a URL holds and is reached by no URL"
	case s.Reach != EndpointURL && (s.Port < 1 || s.Port > 65535):
		return fmt.Sprintf("has Port %d: an address or a host is given the service's own port, 1 to 65535", s.Port)
	}
	return ""
}

// Target is where the call goes, read from its settings and checked before
// anything is dialled. For EndpointURL an http:// or https:// URL with a host
// and neither a user nor a password, its path's trailing slash cut so a path
// joins it whole; otherwise a URL holding only Host, host:port, with Port
// given to an address that names none. A setting that is none of those is
// refused as <ns>.<setting>.invalid, by its name, the way the reader changes
// it, and by what is wrong with it, and never by its value: what makes it wrong
// is as often a password or a signed query typed into it, and a refusal is
// printed, sent to an agent and recorded.
func (s Service) Target(req Request) (*url.URL, *view.Error) {
	switch s.Reach {
	case EndpointURL:
		return s.targetURL(req)
	case EndpointAddress:
		return s.targetAddress(req)
	}
	host := strings.TrimSpace(req.String("host"))
	if host == "" {
		return nil, view.Errorf(s.Namespace+".host.invalid", "no %s host named", s.Product).
			WithHint(req.Surface().SettingName("host") + " names the server").WithInput("host")
	}
	var why string
	switch {
	// A leading @ is a socket's name and no user: libpq spells an abstract one so.
	case strings.Contains(host, "://") || strings.LastIndex(host, "@") > 0:
		why = "it holds a scheme, a user or a password"
	// A socket is a path, and holds what a path may.
	case !strings.HasPrefix(host, "/") && !strings.HasPrefix(host, "@") && runsOn(host):
		why = "it holds more than a host"
	default:
		return &url.URL{Host: net.JoinHostPort(host, strconv.Itoa(s.port(req)))}, nil
	}
	setting := req.Surface().SettingName("host")
	return nil, view.Errorf(s.Namespace+".host.invalid", "%s is not a host for %s: %s", setting, s.Product, why).
		WithHint(setting + " names the server alone: its port and the credential are settings of their own").
		WithInput("host")
}

// runsOn reports whether what should name a host holds what no name or address
// of one does: a path, a query, a fragment, or a setting beside it. A connection
// string pasted without its scheme is that, its password after the host, and
// taken for a name it was repeated by the refusal of a name nothing resolves.
func runsOn(host string) bool {
	return strings.ContainsAny(host, "/?#=;") || strings.ContainsFunc(host, unicode.IsSpace)
}

func (s Service) targetURL(req Request) (*url.URL, *view.Error) {
	raw := strings.TrimSpace(req.String("url"))
	setting := req.Surface().SettingName("url")
	invalid := func(what, hint string) *view.Error {
		return view.Errorf(s.Namespace+".url.invalid", "%s %s", setting, what).
			WithHint(setting + hint + holding(setting, s.URLForm)).WithInput("url")
	}
	shape := " is http:// or https://, a host, and its port when it is not the scheme's" + s.byDefault()
	scheme, _, _ := strings.Cut(raw, "://")
	u, err := url.Parse(raw)
	switch {
	case !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https"):
		return nil, invalid("is not an http:// or https:// URL", shape)
	// Not in Go's words, which quote the part that did not parse: a password
	// holding a slash ends the host early, and is quoted as its port.
	case err != nil:
		return nil, invalid("does not parse as a URL", shape)
	case u.Host == "":
		return nil, invalid("names no host", shape)
	case runsOn(u.Hostname()):
		return nil, invalid("holds a setting beside its host", shape)
	// A user or a password in the URL is a credential in the one setting every
	// refusal, receipt and record names: the credential has its own input,
	// which nothing prints.
	case u.User != nil:
		return nil, invalid("holds a user or a password", " names where the call goes, and every refusal and record "+
			"repeats it: the credential is a setting of its own")
	case u.RawQuery != "" || u.Fragment != "":
		return nil, invalid("carries a query or a fragment", " is the base every request's path is joined to, which ends "+
			"before ? and #")
	}
	u.Path, u.RawPath = strings.TrimRight(u.Path, "/"), strings.TrimRight(u.RawPath, "/")
	return u, nil
}

func (s Service) targetAddress(req Request) (*url.URL, *view.Error) {
	raw := strings.TrimSpace(req.String("address"))
	setting := req.Surface().SettingName("address")
	invalid := func(why string) *view.Error {
		return view.Errorf(s.Namespace+".address.invalid", "%s is not an address for %s: %s", setting, s.Product, why).
			WithHint(setting + " is host[:port]" + s.byDefault()).WithInput("address")
	}
	switch {
	case strings.Contains(raw, "://"):
		return nil, invalid("an address names no scheme, and TLS is the tls setting's to switch")
	case strings.Contains(raw, "@"):
		return nil, invalid("it holds a user or a password, and the credential is a setting of its own")
	case runsOn(raw):
		return nil, invalid("it holds more than a host and a port")
	}
	host, p, err := net.SplitHostPort(raw)
	if err != nil {
		// No port, or an IPv6 address without one, bracketed or bare.
		host, p = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]"), strconv.Itoa(s.Port)
		if strings.Contains(host, ":") && net.ParseIP(host) == nil {
			return nil, invalid("it is neither a host nor a host and a port")
		}
	}
	n, err := strconv.Atoi(p)
	switch {
	case host == "":
		return nil, invalid("it names no host")
	case err != nil || n < 1 || n > 65535:
		return nil, invalid("its port is not a number from 1 to 65535")
	}
	return &url.URL{Host: net.JoinHostPort(host, p)}, nil
}

// byDefault is the clause naming where a call goes when nothing says, or "".
func (s Service) byDefault() string {
	if s.Default == "" {
		return ""
	}
	return ", " + s.Default + " by default"
}

// holding is the clause saying what setting holds, form being a Service's URLForm,
// or "" for one that says none.
func holding(setting, form string) string {
	if form == "" {
		return ""
	}
	return "; " + setting + " is " + form
}

// port is the port a host and port service's call goes to.
func (s Service) port(req Request) int {
	if n := req.Int("port"); n != 0 {
		return n
	}
	return s.Port
}

// setting is the input that says where a call goes.
func (s Service) setting() string {
	switch s.Reach {
	case EndpointURL:
		return "url"
	case EndpointAddress:
		return "address"
	}
	return "host"
}

// endpoint is where a call goes as its settings say it, for a sentence: the
// setting's name alone when Target would refuse what it holds, which is then
// not to be repeated.
func (s Service) endpoint(req Request) string {
	if _, verr := s.Target(req); verr != nil {
		return "the address in " + req.Surface().SettingName(s.setting())
	}
	if s.Reach == EndpointHost {
		return net.JoinHostPort(strings.TrimSpace(req.String("host")), strconv.Itoa(s.port(req)))
	}
	return strings.TrimSpace(req.String(s.setting()))
}
