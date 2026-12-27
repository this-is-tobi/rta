package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"go/format"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// scaffoldRoles is every plugin the scaffold writes: the greeting, and one for
// each way a service is reached.
func scaffoldRoles() []plugin.EndpointRole {
	roles := []plugin.EndpointRole{plugin.EndpointNone}
	for _, r := range reaches {
		roles = append(roles, r.role)
	}
	return roles
}

func connectionScaffold(role plugin.EndpointRole, name string) scaffold {
	return scaffold{Name: name, Binary: pluginhost.Prefix + name, Module: pluginhost.Prefix + name,
		RtaMod: rtaModule, Reaches: role}
}

// --reaches offers each way a Service can be reached and no other, so a Reach the
// SDK gains is one the scaffold has to learn.
func TestTheScaffoldOffersEveryWayAServiceIsReached(t *testing.T) {
	declares := func(s plugin.Service) (ok bool) {
		defer func() { ok = recover() == nil }()
		s.Fields()
		return true
	}
	for _, role := range plugin.EndpointRoles() {
		reachable := false
		for _, tls := range []plugin.TLSSwitch{plugin.TLSByScheme, plugin.TLSOnOff, plugin.TLSModes} {
			reachable = reachable || declares(plugin.Service{Namespace: "x", Product: "X", Reach: role, Port: 1, Switch: tls})
		}
		got, verr := checkReaches(string(role))
		if offered := verr == nil && got == role; offered != reachable {
			t.Errorf("--reaches %q is offered: %v; a Service can be reached so: %v", role, offered, reachable)
		}
	}
}

// Each plugin --reaches writes is a working one, held to what the greeting is:
// it builds, passes its own tests and the conformance suite, and rta loads it.
// Then it is asked about a service, which is what the greeting cannot be.
func TestEachConnectionTheScaffoldWritesWorksAsItStands(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles a binary")
	}
	root := repoRoot(t)
	for _, r := range reaches {
		t.Run(string(r.role), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "rta-plugin-probe")
			s := connectionScaffold(r.role, "probe")
			s.RtaPath = root
			if _, err := s.write(dir, false); err != nil {
				t.Fatal(err)
			}
			if out, err := goFromCache(dir, "mod", "tidy").CombinedOutput(); err != nil {
				t.Fatalf("go mod tidy on a fresh scaffold failed:\n%s", out)
			}
			binary := filepath.Join(dir, s.Binary)
			if out, err := goFromCache(dir, "build", "-o", binary, ".").CombinedOutput(); err != nil {
				t.Fatalf("the scaffold does not compile:\n%s", out)
			}
			if out, err := goFromCache(dir, "vet", "./...").CombinedOutput(); err != nil {
				t.Errorf("go vet has something to say about the scaffold:\n%s", out)
			}
			out, err := goFromCache(dir, "test", "-v", "./...").CombinedOutput()
			if err != nil {
				t.Fatalf("the scaffold fails its own tests:\n%s", out)
			}
			// The one line the suite prints is the waiver the scaffold wrote: no
			// capability left out, and no advice about code its author has not
			// touched yet.
			for _, line := range strings.Split(string(out), "\n") {
				if strings.Contains(line, "sdktest:") && !strings.Contains(line, "redaction: probe.status skipped") {
					t.Errorf("the conformance suite has something to say about the scaffold: %s", line)
				}
			}

			h := pluginhost.New()
			t.Cleanup(h.CloseAll)
			c, err := h.Open(context.Background(), binary)
			if err != nil {
				t.Fatalf("the scaffolded plugin did not load: %v", err)
			}
			if c.Declared.Name != "probe" || len(c.Declared.Capabilities) != 1 || c.Declared.Capabilities[0].ID != "probe.status" {
				t.Fatalf("declared %+v", c.Declared)
			}
			asksAService(t, r.role, c.Declared.Capabilities[0])
			if r.role == plugin.EndpointURL {
				asksThroughAProxy(t, binary)
			}
		})
	}
}

// at is what points a scaffolded plugin of each kind at server.
func at(role plugin.EndpointRole, server *httptest.Server) map[string]any {
	inputs := towards(role, server.Listener.Addr().(*net.TCPAddr))
	if role == plugin.EndpointURL {
		inputs["url"] = server.URL
	} else {
		inputs["tls"] = server.TLS != nil
	}
	return inputs
}

// towards is the inputs that reach addr in the clear.
func towards(role plugin.EndpointRole, addr *net.TCPAddr) map[string]any {
	switch role {
	case plugin.EndpointURL:
		return map[string]any{"url": "http://" + addr.String()}
	case plugin.EndpointAddress:
		return map[string]any{"address": addr.String(), "tls": false}
	}
	return map[string]any{"host": addr.IP.String(), "port": addr.Port, "tls": false}
}

// asksAService runs a scaffolded status through the host, against servers that
// take the call and ones that do not.
func asksAService(t *testing.T, role plugin.EndpointRole, status plugin.Capability) {
	t.Helper()
	// Long enough that a match is not a coincidence, and nobody's.
	credential := strings.Repeat(string(role), 9)
	secret := "password"
	if role == plugin.EndpointURL {
		secret = "token"
	}
	ask := func(req func(plugin.Request) plugin.Request, inputs ...map[string]any) (string, *view.Error) {
		t.Helper()
		values := map[string]any{secret: credential}
		for _, in := range inputs {
			for k, v := range in {
				values[k] = v
			}
		}
		v, err := status.Run(context.Background(), req(plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceCLI)))
		answer, merr := json.Marshal(v)
		if merr != nil {
			t.Fatal(merr)
		}
		var verr *view.Error
		if err != nil && !errors.As(err, &verr) {
			t.Fatalf("a refusal with no code: %v", err)
		}
		if verr != nil {
			answer = []byte(verr.Code + " " + verr.Message + " " + verr.Hint)
		}
		if strings.Contains(string(answer), credential) {
			t.Errorf("the %s is in the answer: %s", secret, answer)
		}
		return string(answer), verr
	}
	direct := func(r plugin.Request) plugin.Request { return r }
	through := func(tunnel plugin.Tunnel) func(plugin.Request) plugin.Request {
		return func(r plugin.Request) plugin.Request { return r.WithProfile("lab", tunnel) }
	}
	refused := func(what, code string, req func(plugin.Request) plugin.Request, inputs ...map[string]any) string {
		t.Helper()
		answer, verr := ask(req, inputs...)
		if verr == nil || verr.Code != "probe."+code {
			t.Errorf("%s: answered %s, want probe.%s", what, answer, code)
		}
		return answer
	}

	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	if answer, verr := ask(direct, at(role, plain)); verr != nil || !strings.Contains(answer, `"off"`) {
		t.Errorf("a service in the clear: %s", answer)
	}

	secure := httptest.NewTLSServer(http.NotFoundHandler())
	defer secure.Close()
	refused("a certificate nothing vouches for", "tls.untrusted", direct, at(role, secure))
	refused("a certificate for another name", "tls.name", direct, at(role, secure), map[string]any{
		"ca-file": caOf(t, secure), "tls-server-name": "elsewhere.invalid"})
	if answer, verr := ask(direct, at(role, secure), map[string]any{"ca-file": caOf(t, secure)}); verr != nil ||
		!strings.Contains(answer, "example.com") {
		t.Errorf("a service whose CA is named: %s", answer)
	}

	refused("a port nothing listens on", "conn.refused", direct, towards(role, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}))

	// Through a forward: the end of it is no address the reader can use, so the
	// profile is what names the server.
	hint := refused("a certificate nothing vouches for, through a jump host", "tls.untrusted", through(plugin.TunnelSSH),
		at(role, secure))
	if !strings.Contains(hint, "profile lab") {
		t.Errorf("a refusal through a forward does not name the profile: %s", hint)
	}
	// Through a kube: forward the host trusts the first certificate as it
	// arrives, which it can only do when the plugin's refusal carries what the
	// server presented.
	if answer, verr := ask(through(plugin.TunnelKube), at(role, secure)); verr != nil || !strings.Contains(answer, "example.com") {
		t.Errorf("the first certificate through a kube: forward: %s", answer)
	}
	if role == plugin.EndpointURL {
		refused("plain HTTP to a server that speaks TLS", "tls.expected", direct,
			map[string]any{"url": "http://" + secure.Listener.Addr().String()})
		refused("TLS to a server that speaks none", "tls.unexpected", direct,
			map[string]any{"url": "https://" + plain.Listener.Addr().String()})
		return
	}
	refused("TLS to a server that speaks none", "tls.unexpected", direct, at(role, plain), map[string]any{"tls": true})
	// It says so once the handshake is done, which reads as a service that hung up.
	exacting := httptest.NewUnstartedServer(http.NotFoundHandler())
	exacting.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13}
	exacting.StartTLS()
	defer exacting.Close()
	hint = refused("a server that wants a client certificate", "conn.failed", direct, at(role, exacting),
		map[string]any{"ca-file": caOf(t, exacting)})
	if !strings.Contains(hint, "wants a client certificate") || strings.Contains(hint, "is the service up") {
		t.Errorf("a server that has shown its certificate is up, and wants one: %s", hint)
	}
	// A forward takes a connection whether or not there is a service behind it, and
	// this server says nothing until it is asked.
	if answer, verr := ask(through(plugin.TunnelKube), at(role, plain)); verr != nil || !strings.Contains(answer, "the forward took") {
		t.Errorf("a silent service through a forward: %s", answer)
	}
	if answer, verr := ask(through(plugin.TunnelKube), at(role, secure)); verr != nil || strings.Contains(answer, "the forward took") {
		t.Errorf("a service that shook hands through a forward: %s", answer)
	}
}

// asksThroughAProxy asks the url's status about a service in the clear, by way of
// a proxy that refuses the call and of one that is spoken to over TLS. The plugin
// is started again for each, since Go reads the proxy once per process.
func asksThroughAProxy(t *testing.T, binary string) {
	t.Helper()
	ask := func(t *testing.T, proxy string) (view.View, error) {
		t.Helper()
		for name, value := range map[string]string{"HTTP_PROXY": proxy, "NO_PROXY": "", "no_proxy": ""} {
			t.Setenv(name, value)
		}
		h := pluginhost.New()
		t.Cleanup(h.CloseAll)
		c, err := h.Open(context.Background(), binary)
		if err != nil {
			t.Fatal(err)
		}
		return c.Declared.Capabilities[0].Run(context.Background(),
			plugin.NewRequest(map[string]any{"url": "http://acme.invalid"}, false, false).WithSurface(plugin.SurfaceCLI))
	}
	t.Run("one that wants a sign-in", func(t *testing.T) {
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusProxyAuthRequired)
		}))
		defer proxy.Close()
		password := strings.Repeat("proxy", 4)
		v, err := ask(t, "http://operator:"+password+"@"+proxy.Listener.Addr().String())
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "probe.proxy.auth.failed" {
			t.Fatalf("answered %+v, %v, want probe.proxy.auth.failed", v, err)
		}
		if said := verr.Message + verr.Hint; !strings.Contains(said, "HTTP_PROXY") || strings.Contains(said, password) {
			t.Errorf("the refusal has to name the variable and not what it holds: %s", said)
		}
		// Nothing was refused that could lock an account, and the status may ask again.
		v, err = ask(t, "http://"+proxy.Listener.Addr().String())
		if !errors.As(err, &verr) || verr.Code != "probe.proxy.auth.missing" {
			t.Errorf("a proxy that was given nothing: %+v, %v, want probe.proxy.auth.missing", v, err)
		}
	})
	t.Run("one spoken to over TLS", func(t *testing.T) {
		proxy := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		defer proxy.Close()
		t.Setenv("SSL_CERT_FILE", caOf(t, proxy))
		v, err := ask(t, proxy.URL)
		if err != nil {
			t.Fatal(err)
		}
		for _, pair := range v.(view.KeyValue).Pairs {
			if pair.Key == "tls" && pair.Value != "off" {
				t.Errorf("a service called in the clear is shown with the proxy's certificate: %s", pair.Value)
			}
		}
	})
}

// caOf is a file holding the certificate server presents.
func caOf(t *testing.T, server *httptest.Server) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// An author reads this code before their own, so it is as gofmt leaves it, for
// every plugin and whatever the name's length does to the lines around it.
func TestEveryScaffoldIsFormattedAsGofmtLeavesIt(t *testing.T) {
	for _, role := range scaffoldRoles() {
		for _, name := range []string{"x", "a-name-of-thirty-one-characters"} {
			dir := t.TempDir()
			if _, err := connectionScaffold(role, name).write(dir, false); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"main.go", "main_test.go"} {
				src, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil {
					t.Fatal(err)
				}
				formatted, err := format.Source(src)
				if err != nil {
					t.Errorf("%q %s: %s does not parse: %v", role, name, file, err)
				} else if !bytes.Equal(src, formatted) {
					t.Errorf("%q %s: %s is not formatted", role, name, file)
				}
			}
		}
	}
}

// A dry run lists what a real one writes, for each kind of plugin.
func TestADryRunOfEachScaffoldListsWhatItWrites(t *testing.T) {
	run := session(t, registry.New())
	t.Setenv("PATH", t.TempDir()) // no go, so no tidy
	for _, role := range scaffoldRoles() {
		args := []string{"plugin", "new", "probe", "-o", "json"}
		if role != plugin.EndpointNone {
			args = append(args, "--reaches", string(role))
		}
		dir := filepath.Join(t.TempDir(), "p")
		out, errOut, err := run(append(args, "--dir", dir, "--dry-run")...)
		if err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Fatalf("%q: a dry run wrote %s", role, dir)
		}
		promised := strings.Split(answerPairs(t, out)["files"], ", ")
		out, errOut, err = run(append(args, "--dir", dir)...)
		if err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var written []string
		for _, e := range entries {
			written = append(written, e.Name())
		}
		if !slices.Equal(promised, written) {
			t.Errorf("%q: the dry run lists %v, and %v was written", role, promised, written)
		}
		// And the command it says to try is one the plugin has.
		want, next := "probe greet world", answerPairs(t, out)["next"]
		if role != plugin.EndpointNone {
			want = "probe status --"
		}
		if !strings.Contains(next, "`rta plugin dev -- "+want) {
			t.Errorf("%q: next = %q, want it to run %s", role, next, want)
		}
		if readme, _ := os.ReadFile(filepath.Join(dir, "README.md")); role != plugin.EndpointNone &&
			(strings.Contains(string(readme), "greet") || !strings.Contains(string(readme), "RTA_PROBE_")) {
			t.Errorf("%q: the README is not about the connection:\n%s", role, readme)
		}
	}
}

// A wrong --reaches is refused with the ones there are, and nothing is written.
func TestPluginNewRefusesAWayToReachAServiceThatIsNone(t *testing.T) {
	run := session(t, registry.New())
	dir := filepath.Join(t.TempDir(), "p")
	for _, bad := range []string{"", "http", "URL", "port", "tls", "socket"} {
		_, _, err := run("plugin", "new", "probe", "--dir", dir, "--reaches="+bad)
		var ve *view.Error
		if !errors.As(err, &ve) || ve.Code != "plugin.badreaches" {
			t.Errorf("--reaches=%s: %v, want plugin.badreaches", bad, err)
			continue
		}
		for _, r := range reaches {
			if !strings.Contains(ve.Hint, string(r.role)) {
				t.Errorf("--reaches=%s: the refusal does not offer %s: %s", bad, r.role, ve.Hint)
			}
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("a refused scaffold still wrote %s", dir)
	}
}

func TestCompletingReachesOffersEachWayWithAFewWords(t *testing.T) {
	out, _, err := session(t, registry.New())("__complete", "plugin", "new", "probe", "--reaches", "")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i, r := range reaches {
		if i >= len(lines) || lines[i] != string(r.role)+"\t"+r.help {
			t.Errorf("completion %d is not %s with its words:\n%s", i, r.role, out)
		}
	}
	// 4 is NoFileComp and 32 KeepOrder.
	if last := lines[len(lines)-1]; last != ":36" {
		t.Errorf("the shell is told %s, want no file names and the order kept", last)
	}
}
