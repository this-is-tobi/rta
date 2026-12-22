package app

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta plugin new --reaches` writes a plugin that connects to a service, with
// its connection taken from a plugin.Service.
//
// It exists because the first connection a plugin author writes is the one they
// copy from: every connection plugin rta has was once written by hand from the
// one before it, and each copy said less about a call that failed. What is
// scaffolded is held to the conformance suite's own rule about that
// (sdktest.RuleService), and works as it stands, like the greeting: it says
// whether the service answers, as far as that shows of any service there is, with
// nothing known of its protocol.

// reaches is what --reaches takes, in the order it is offered: the settings a
// Service can be reached by, under the names its Reach has for them.
var reaches = []struct {
	role plugin.EndpointRole
	help string
}{
	{plugin.EndpointURL, "an HTTP API, by its url"},
	{plugin.EndpointAddress, "a TCP service, by one address: host[:port]"},
	{plugin.EndpointHost, "a TCP service, by a host and a port of its own"},
}

// checkReaches is the connection --reaches asks for.
func checkReaches(value string) (plugin.EndpointRole, *view.Error) {
	names := make([]string, len(reaches))
	for i, r := range reaches {
		if value == string(r.role) {
			return r.role, nil
		}
		names[i] = string(r.role)
	}
	return plugin.EndpointNone, view.Errorf("plugin.badreaches", "%q is not a way to reach a service", value).
		WithHint("--reaches is one of " + strings.Join(names, ", ") + "; without it, the plugin connects to nothing")
}

func completeReaches(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	out := make([]cobra.Completion, len(reaches))
	for i, r := range reaches {
		out[i] = cobra.CompletionWithDesc(string(r.role), r.help)
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
}

// connectionFiles are the files of a plugin reached by role, beside the ones
// every scaffold has.
func connectionFiles(role plugin.EndpointRole) (main, test string) {
	if role == plugin.EndpointURL {
		return urlTemplate, urlTestTemplate
	}
	return dialTemplate, dialTestTemplate
}

// connection is the setting the plugin is pointed at its service with, and what
// it holds when nobody has.
func (s scaffold) connection() (setting, at string) {
	switch s.Reaches {
	case plugin.EndpointURL:
		return "url", "http://127.0.0.1:8080"
	case plugin.EndpointAddress:
		return "address", "127.0.0.1:9000"
	}
	return "host", "127.0.0.1"
}

// connectionMarks fills what the connections differ by where they share a
// template: `address` and `host` one plugin and its test, and all three the
// README's paragraph, which the greeting's leaves empty.
func (s scaffold) connectionMarks() []string {
	setting, at := s.connection()
	reach, inputs := "plugin.EndpointAddress", `"address": addr.String()`
	if s.Reaches == plugin.EndpointHost {
		reach, inputs = "plugin.EndpointHost", `"host": addr.IP.String(), "port": addr.Port`
	}
	credential, tls, use := "password", "`tls` or `ca-file` turns TLS on",
		"opens its connection with `connect()`, which\nwords one that fails"
	if s.Reaches == plugin.EndpointURL {
		credential, tls, use = "token", "An `https://` url is TLS",
			"gives what its call failed with to\n`refusal()`, which words it"
	}
	readme := ""
	if s.Reaches != plugin.EndpointNone {
		readme = strings.NewReplacer("{{.Setting}}", setting, "{{.Credential}}", credential, "{{.TLS}}", tls, "{{.Use}}", use,
			"{{.Variable}}", plugin.LocalEnvVar(s.Name+".status", credential)).Replace(connectionReadmeTemplate)
	}
	return []string{"{{.Reach}}", reach, "{{.Default}}", at, "{{.Setting}}", setting, "{{.At}}", inputs,
		"{{.Connection}}", readme}
}

const connectionReadmeTemplate = `## Point it at your service

` + "`" + `{{.Setting}}` + "`" + ` says where the service is: a flag, a line of this plugin's section in rta's
config, or a profile for each server you have. rta reads the {{.Credential}} from
` + "`" + `{{.Variable}}` + "`" + `, or from a store that a profile maps. No agent is asked for either.

{{.TLS}}, and the server's certificate is checked.
For a server this machine does not know, ` + "`" + `ca-file` + "`" + ` names the CA that issued it.

All of that comes from ` + "`" + `service` + "`" + ` in ` + "`" + `main.go` + "`" + `. A capability that calls the
service declares ` + "`" + `inputs()` + "`" + `, and {{.Use}}.
The conformance suite fails a connection written by hand.

`

const urlTemplate = `// Command {{.Binary}} is an rta plugin for a service with an HTTP API.
//
// Build it and put it on your $PATH as {{.Binary}}; rta finds it there.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"time"

	"{{.RtaMod}}/pkg/plugin"
	"{{.RtaMod}}/pkg/sdk"
	"{{.RtaMod}}/pkg/view"
)

` + serveTemplate + `// service is the connection: its settings, the client a call goes through, and
// the words for a call that got no answer. Change Product and Default to your
// service's. The conformance suite fails a connection written by hand, which
// says less than this one on the day it does not work.
var service = plugin.Service{
	Namespace: "{{.Name}}",
	Product:   "{{.Name}}",
	Reach:     plugin.EndpointURL,
	Default:   "http://127.0.0.1:8080",
	Switch:    plugin.TLSByScheme,
}

` + connectionPluginTemplate + `				Description: "Asks the service for the page at its url and shows what it answered, how " +
					"long that took, and the certificate it presented. It changes nothing.",
				Inputs: inputs(),
				Run:    status,
			},
		},
	}
}

// inputs are the connection's settings and its credential. Every capability that
// calls the service declares them, with its own inputs appended.
//
// All of them are Local, so they are the operator's to give and no agent is
// asked for one: an agent that chose the url would choose where the token goes.
// EnvFallback is what lets the token come from the environment.
func inputs() []plugin.Field {
	return append(service.Fields(), plugin.Field{
		Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
		Help: "bearer token to call the service with; without one, the call is anonymous",
	})
}

func status(ctx context.Context, req plugin.Request) (view.View, error) {
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr
	}
	// One client for one call. Kept in a variable, it would carry one profile's
	// connections into the next profile's calls.
	client, verr := service.HTTPClient(req)
	if verr != nil {
		return nil, verr
	}
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	token := req.String("token")
	if token != "" {
		// The client follows a redirect within this address and refuses any
		// other, so the token goes to the server the operator named alone.
		get.Header.Set("Authorization", "Bearer "+token)
	}
	asked := time.Now()
	resp, err := client.Do(get)
	if err != nil {
		return nil, refusal(req, err)
	}
	took := time.Since(asked)
	defer func() { _ = resp.Body.Close() }()
	if verr := refused(req, resp, token != ""); verr != nil {
		return nil, verr
	}
	sent := "none"
	if token != "" {
		sent = "sent"
	}
	// For a service called in the clear, resp.TLS is the connection to an https://
	// proxy, whose certificate would be shown as the service's.
	state := resp.TLS
	if resp.Request.URL.Scheme != "https" {
		state = nil
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "answer", Value: resp.Status},
		{Key: "took", Value: took.Round(time.Microsecond).String()},
		{Key: "tls", Value: secured(state)},
		{Key: "token", Value: sent},
	}}, nil
}

// refused words an answer that is a refusal, or is nil. The codes are ones rta
// reads: it stops asking on a timer after .auth.failed and .denied, so that a
// wrong token does not get an account locked, and goes on after any other.
func refused(req plugin.Request, resp *http.Response, sent bool) *view.Error {
	from := "the token is read from " + plugin.CredentialSources(req, "{{.Name}}.status", "token")
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		switch {
		case !sent:
			return view.Errorf("{{.Name}}.token.missing", "%s wants a token, and none was given", service.Product).WithHint(from)
		case resp.StatusCode == http.StatusUnauthorized:
			return view.Errorf("{{.Name}}.auth.failed", "%s did not accept the token", service.Product).WithHint(from)
		}
		return view.Errorf("{{.Name}}.denied", "%s refused this page to the token", service.Product).WithHint(from)
	case http.StatusProxyAuthRequired:
		// A proxy's answer to a call in the clear, which the service never got.
		// Service.Refusal words the same of a call over TLS.
		return view.Errorf("{{.Name}}.proxy.auth.failed", "a proxy on the way to %s wants a user and a password it accepts",
			service.Product).WithHint("the proxy HTTP_PROXY names is given them before its host: http://user:password@host:port")
	case http.StatusBadRequest:
		// How a server that speaks only TLS answers plain HTTP.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if said := errors.New(string(body)); plugin.TLSExpected(said) {
			return service.Refusal(req, said)
		}
	}
	return nil
}

// refusal words a call that got no answer. Service.Refusal knows the ways a
// connection fails, and what it leaves is said by its reason alone: before the
// reason, Go puts the address it last asked, which a server can have chosen.
func refusal(req plugin.Request, err error) *view.Error {
	if verr := service.Refusal(req, err); verr != nil {
		return verr
	}
	if reason := errors.Unwrap(err); reason != nil {
		err = reason
	}
	return view.Errorf("{{.Name}}.conn.failed", "the call to %s failed: %v", service.Product, err)
}

` + securedTemplate

const dialTemplate = `// Command {{.Binary}} is an rta plugin for a service that listens on a TCP port.
//
// Build it and put it on your $PATH as {{.Binary}}; rta finds it there.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"time"

	"{{.RtaMod}}/pkg/plugin"
	"{{.RtaMod}}/pkg/sdk"
	"{{.RtaMod}}/pkg/view"
)

` + serveTemplate + `// service is the connection: its settings, how it is protected, and the words
// for one that fails. Change Product, Default and Port to your service's. The
// conformance suite fails a connection written by hand, which says less than
// this one on the day it does not work.
var service = plugin.Service{
	Namespace: "{{.Name}}",
	Product:   "{{.Name}}",
	Reach:     {{.Reach}},
	Default:   "{{.Default}}",
	Port:      9000,
	Switch:    plugin.TLSOnOff,
}

// dialTimeout bounds the dial and the TLS handshake together.
const dialTimeout = 10 * time.Second

// hangUpWait is how long the status gives the other end to hang up. A variable,
// so that a test can wait longer.
var hangUpWait = 500 * time.Millisecond

` + connectionPluginTemplate + `				Description: "Opens a connection to the service, over TLS when its settings ask for it, and " +
					"shows how long that took and the certificate it presented. It sends the service nothing, " +
					"and fails when the connection is closed at once.",
				Inputs: inputs(),
				Run:    status,
			},
		},
	}
}

// inputs are the connection's settings and its credential. Every capability that
// calls the service declares them, with its own inputs appended.
//
// All of them are Local, so they are the operator's to give and no agent is
// asked for one: an agent that chose the {{.Setting}} would choose where the password
// goes. EnvFallback is what lets the password come from the environment.
func inputs() []plugin.Field {
	return append(service.Fields(), plugin.Field{
		Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true,
		Help: "password to sign in with; the status only says whether there is one",
	})
}

func status(ctx context.Context, req plugin.Request) (view.View, error) {
	asked := time.Now()
	conn, verr := connect(ctx, req)
	if verr != nil {
		return nil, verr
	}
	defer func() { _ = conn.Close() }()
	took := time.Since(asked)
	if verr := hungUp(conn); verr != nil {
		return nil, verr
	}
	answer := "took the connection"
	// nil for a connection in the clear.
	var state *tls.ConnectionState
	if secure, ok := conn.(*tls.Conn); ok {
		s := secure.ConnectionState()
		state = &s
	} else if req.Tunnel() != plugin.TunnelNone {
		// Over TLS the service has shown its certificate. In the clear, all that
		// answered so far is the end of the forward on this machine.
		answer = "the forward took the connection, which does not say that the service did"
	}
	// Signing in takes the service's own protocol, so the password stays here.
	// A capability that speaks it sends req.String("password") on conn.
	password := "none"
	if req.String("password") != "" {
		password = "given, not sent"
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "answer", Value: answer},
		{Key: "took", Value: took.Round(time.Microsecond).String()},
		{Key: "tls", Value: secured(state)},
		{Key: "password", Value: password},
	}}, nil
}

// hungUp is the refusal of a connection that was closed at once, or nil. A forward
// and a load balancer take a connection before they know whether the service is
// there, and close it when it is not. Silence is no refusal: most services wait for
// their client to speak first.
func hungUp(conn net.Conn) *view.Error {
	_ = conn.SetReadDeadline(time.Now().Add(hangUpWait))
	_, err := conn.Read(make([]byte, 1))
	if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		return nil
	}
	hint := "is the service up? A forward or a load balancer in front of one that is down does this"
	if _, secure := conn.(*tls.Conn); secure {
		// It has shown its certificate, so it is up, and says only now that it wants
		// one too. ClientCert on the service declares the settings for that.
		hint = "a server that wants a client certificate does this when it is given none"
	}
	return view.Errorf("{{.Name}}.conn.failed", "the connection to %s was closed as soon as it was open: %v", service.Product, err).
		WithHint(hint)
}

// connect opens one connection for one call. Close it with the call: kept in a
// variable, it would carry one profile's session into the next profile's calls.
func connect(ctx context.Context, req plugin.Request) (net.Conn, *view.Error) {
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr
	}
	plan, verr := service.TLS(req)
	if verr != nil {
		return nil, verr
	}
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	dial := (&net.Dialer{}).DialContext
	if plan.Config != nil {
		dial = (&tls.Dialer{Config: plan.Config}).DialContext
	}
	conn, err := dial(ctx, "tcp", target.Host)
	if err == nil {
		return conn, nil
	}
	// Service.Refusal knows the ways a connection fails. What it leaves is a
	// server that answered TLS with something else.
	if verr := service.Refusal(req, err); verr != nil {
		return nil, verr
	}
	return nil, view.Errorf("{{.Name}}.conn.failed", "%s did not take the connection: %v", service.Product, err)
}

` + securedTemplate

// serveTemplate is what every scaffold's main.go opens with.
const serveTemplate = `func main() { sdk.Serve(Plugin()) }

// version is what this build claims to be, and an index entry carries it
// verbatim. Stamp it from your release rather than editing this line:
//
//	go build -ldflags "-X main.version=$(git describe --tags)" .
//
// which is also GoReleaser's own default, so a release stamps it for free.
// A build nobody stamped says "dev" instead of claiming a version that was
// never cut.
var version = "dev"

`

const connectionPluginTemplate = `// Plugin returns the declaration. This is the whole contract with rta: you
// return data, and rta renders it as a CLI command, a TUI form, an MCP tool
// and JSON. Nothing below mentions which one is asking.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name: "{{.Name}}",
		// What the plugin list shows for it, and what an agent is told it is
		// for. Change it with what the plugin does.
		Summary: "Says whether the service answers",
		Version: version,
		Capabilities: []plugin.Capability{
			{
				ID:      "{{.Name}}.status",
				Summary: "Show whether the service answers",
				// Read means this changes nothing. It is what decides
				// whether an AI agent may call it without a person's grant,
				// so it is a claim about blast radius rather than a label.
				// Write and Destructive are the others.
				Safety:     plugin.Read,
				Idempotent: true,
				// What the capability does, for somebody deciding whether to
				// call it. It is published to AI agents word for word as the
				// tool description.
`

const securedTemplate = `// secured says how a connection is protected, and by which certificate.
func secured(state *tls.ConnectionState) string {
	if state == nil {
		return "off"
	}
	leaf := state.PeerCertificates[0]
	return tls.VersionName(state.Version) + ", certificate for " + plugin.CertNames(leaf) +
		" until " + leaf.NotAfter.UTC().Format(time.DateOnly)
}
`

const urlTestTemplate = `package main

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"{{.RtaMod}}/pkg/sdk/sdktest"
	"{{.RtaMod}}/pkg/view"
)

// The conformance suite rta holds its own built-ins to. It runs each Read once,
// so give each a server of the test's own here; without one, it would call
// whatever listens at the Default on your machine. A capability that writes is run
// as a dry run alone: point its url at "http://" + sdktest.Nowhere(dir), and one
// that connects all the same fails.
//
// WithSource(".") has it read this package's source too, for the hints a handler
// words at run time.
func TestPlugin(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	sdktest.Check(t, Plugin(), sdktest.WithSource("."),
		sdktest.WithInputs(func(dir string) map[string]map[string]any {
			return map[string]map[string]any{"{{.Name}}.status": {"url": server.URL}}
		}),
		sdktest.Skip(sdktest.RuleRedaction, "{{.Name}}.status", "it says whether a token was sent, never the token"))
}

func TestTheTokenIsSentToTheServiceAndNotShown(t *testing.T) {
	token := t.Name()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(server.Close)

	answer, err := ask(map[string]any{"url": server.URL, "token": token})
	if err != nil {
		t.Fatal(err)
	}
	if answer["answer"] != "200 OK" || answer["token"] != "sent" {
		t.Errorf("answered %v", answer)
	}
	if _, err := ask(map[string]any{"url": server.URL}); code(err) != "{{.Name}}.token.missing" {
		t.Errorf("without a token: %v", err)
	}
	wrong := "not-" + token
	if _, err := ask(map[string]any{"url": server.URL, "token": wrong}); code(err) != "{{.Name}}.auth.failed" ||
		strings.Contains(err.Error(), wrong) {
		t.Errorf("with a wrong token: %v", err)
	}
}

func TestTheTokenIsNotSentWhereARedirectPoints(t *testing.T) {
	reached := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(elsewhere.Close)
	server := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusFound))
	t.Cleanup(server.Close)

	_, err := ask(map[string]any{"url": server.URL, "token": t.Name()})
	if code(err) != "{{.Name}}.redirect.refused" || reached {
		t.Errorf("%v; the other server was reached: %v", err, reached)
	}
}

func TestACertificateIsChecked(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	if _, err := ask(map[string]any{"url": server.URL}); code(err) != "{{.Name}}.tls.untrusted" {
		t.Errorf("a certificate nothing vouches for: %v", err)
	}
	answer, err := ask(map[string]any{"url": server.URL, "ca-file": caFile(t, server)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(answer["tls"], "TLS 1.") {
		t.Errorf("answered %v", answer)
	}
}

` + askTemplate

const dialTestTemplate = `package main

import (
	"context"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"{{.RtaMod}}/pkg/sdk/sdktest"
	"{{.RtaMod}}/pkg/view"
)

// The conformance suite rta holds its own built-ins to. It runs each Read once,
// so give each a server of the test's own here; without one, it would call
// whatever listens at the Default on your machine. A capability that writes is run
// as a dry run alone: point it at sdktest.Nowhere(dir), and one that connects all
// the same fails.
//
// WithSource(".") has it read this package's source too, for the hints a handler
// words at run time.
func TestPlugin(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	sdktest.Check(t, Plugin(), sdktest.WithSource("."),
		sdktest.WithInputs(func(dir string) map[string]map[string]any {
			return map[string]map[string]any{"{{.Name}}.status": at(t, server)}
		}),
		sdktest.Skip(sdktest.RuleRedaction, "{{.Name}}.status", "it says whether there is a password, never what it is"))
}

func TestStatusSaysWhetherTheServiceTakesAConnection(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	inputs := at(t, server)
	inputs["password"] = t.Name()

	answer, err := ask(inputs)
	if err != nil {
		t.Fatal(err)
	}
	if answer["tls"] != "off" || answer["password"] != "given, not sent" {
		t.Errorf("answered %v", answer)
	}
	server.Close()
	if _, err := ask(inputs); code(err) != "{{.Name}}.conn.refused" {
		t.Errorf("with nothing listening: %v", err)
	}
}

// What a forward and a load balancer do when the service behind them is down.
func TestAConnectionThatIsHungUpOnIsNoAnswer(t *testing.T) {
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ConnState = func(conn net.Conn, state http.ConnState) {
		if state == http.StateNew {
			_ = conn.Close()
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	// Long enough for the slowest machine: the wait ends with the hang-up.
	usual := hangUpWait
	hangUpWait = time.Minute
	t.Cleanup(func() { hangUpWait = usual })

	if answer, err := ask(at(t, server)); code(err) != "{{.Name}}.conn.failed" {
		t.Errorf("a service that hangs up: %v, %v", answer, err)
	}
}

func TestACertificateIsChecked(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	inputs := at(t, server)
	inputs["tls"] = true

	if _, err := ask(inputs); code(err) != "{{.Name}}.tls.untrusted" {
		t.Errorf("a certificate nothing vouches for: %v", err)
	}
	inputs["ca-file"] = caFile(t, server)
	answer, err := ask(inputs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(answer["tls"], "TLS 1.") {
		t.Errorf("answered %v", answer)
	}
}

// at is the inputs that reach server. An HTTP server is one more thing that
// listens on a port: replace it with a fake of your service.
func at(t *testing.T, server *httptest.Server) map[string]any {
	t.Helper()
	addr := server.Listener.Addr().(*net.TCPAddr)
	return map[string]any{{{.At}}}
}

` + askTemplate

// askTemplate is what both connection tests end with.
const askTemplate = `// ask runs the status as rta does, and answers its lines by their key.
func ask(inputs map[string]any) (map[string]string, error) {
	v, err := sdktest.Run(context.Background(), Plugin(), "{{.Name}}.status", inputs, false)
	if err != nil {
		return nil, err
	}
	lines := map[string]string{}
	for _, pair := range v.(view.KeyValue).Pairs {
		lines[pair.Key] = pair.Value
	}
	return lines, nil
}

// code is the code err was refused with.
func code(err error) string {
	var verr *view.Error
	if errors.As(err, &verr) {
		return verr.Code
	}
	return ""
}

// caFile is the path of a file holding the certificate server presents.
func caFile(t *testing.T, server *httptest.Server) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	block := &pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
`
