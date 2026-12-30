package plugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	vaultService = Service{Namespace: "vault", Product: "Vault", Reach: EndpointURL, Default: "http://127.0.0.1:8200",
		Port: 8200, Switch: TLSByScheme}
	redisService = Service{Namespace: "redis", Product: "Redis", Reach: EndpointAddress, Default: "127.0.0.1:6379",
		Port: 6379, Switch: TLSOnOff, ClientCert: true}
	pgService = Service{Namespace: "pg", Product: "PostgreSQL", Reach: EndpointHost, Default: "localhost",
		Port: 5432, Switch: TLSModes, ClientCert: true}
)

// asked is a request with values, on the CLI.
func asked(values map[string]any) Request {
	return NewRequest(values, false, false).WithSurface(SurfaceCLI)
}

// forwarded is asked through a profile's kube: forward.
func forwarded(values map[string]any) Request {
	return asked(values).WithProfile("lab", TunnelKube)
}

// writePEM writes der as a PEM block of typ to a file of its own, and returns
// its path.
func writePEM(t *testing.T, typ string, der []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// keyPEM writes key as a PEM file, and returns its path.
func keyPEM(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return writePEM(t, "EC PRIVATE KEY", der)
}

// useProxy stands in for the environment's proxy, raw for every request, or none.
func useProxy(t *testing.T, raw string) {
	t.Helper()
	proxy, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if raw == "" {
		proxy = nil
	}
	previous := proxyFromEnvironment
	proxyFromEnvironment = func(*http.Request) (*url.URL, error) { return proxy, nil }
	t.Cleanup(func() { proxyFromEnvironment = previous })
}

func codeOf(verr *view.Error) string {
	if verr == nil {
		return ""
	}
	return verr.Code
}

func names(fields []Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Name
	}
	return out
}

// Each kind of Service declares the settings the plugins converged on, every
// one Local and keyed by its own name, and a plugin declaring them beside its
// credential is one the SDK takes: the tls switch is the one a forward turns
// off, in the word the host fills.
func TestAServiceDeclaresTheSettingsEveryPluginSpellsAlike(t *testing.T) {
	for _, tc := range []struct {
		svc  Service
		want []string
		off  any
	}{
		{vaultService, []string{"url", "ca-file", "tls-server-name"}, nil},
		{redisService, []string{"address", "tls", "ca-file", "tls-server-name", "cert-file", "key-file"}, false},
		{pgService, []string{"host", "port", "tls", "ca-file", "tls-server-name", "cert-file", "key-file"}, TLSDisable},
	} {
		fields := tc.svc.Fields()
		if got := names(fields); !slices.Equal(got, tc.want) {
			t.Errorf("%s declares %v, want %v", tc.svc.Namespace, got, tc.want)
		}
		for _, f := range fields {
			if !f.Local || f.Config != f.Name || f.Group == "" || f.Help == "" {
				t.Errorf("%s's %s: Local %v, Config %q, Group %q, Help %q", tc.svc.Namespace, f.Name, f.Local, f.Config, f.Group, f.Help)
			}
			if f.Name == "tls" && (f.Endpoint != EndpointTLS || TLSOffValue(f) != tc.off) {
				t.Errorf("%s's tls: role %q, off %v", tc.svc.Namespace, f.Endpoint, TLSOffValue(f))
			}
		}
		p := Plugin{Name: tc.svc.Namespace, Summary: "s", Version: "1.0.0", Capabilities: []Capability{{
			ID: tc.svc.Namespace + ".status", Summary: "status", Safety: Read,
			Inputs: append(fields, Field{Name: "password", Type: Secret, Local: true, EnvFallback: true, Help: "password"}),
			Run:    func(context.Context, Request) (view.View, error) { return view.Text{Body: "up"}, nil },
		}}}
		if err := p.Validate(); err != nil {
			t.Errorf("%s: a plugin declaring its Service's fields is refused: %v", tc.svc.Namespace, err)
		}
	}
}

// A Service that cannot exist is a declaration's mistake, met the first time
// the plugin starts rather than on the first call that reads it.
func TestAServiceThatCannotExistPanicsWhereItIsDeclared(t *testing.T) {
	for name, svc := range map[string]Service{
		"no namespace":         {Product: "X", Reach: EndpointURL},
		"a URL with a switch":  {Namespace: "x", Product: "X", Reach: EndpointURL, Switch: TLSModes},
		"a scheme and no URL":  {Namespace: "x", Product: "X", Reach: EndpointAddress, Port: 1, Switch: TLSByScheme},
		"an address, no port":  {Namespace: "x", Product: "X", Reach: EndpointAddress, Switch: TLSOnOff},
		"a role it cannot be":  {Namespace: "x", Product: "X", Reach: EndpointPort, Port: 1, Switch: TLSOnOff},
		"a switch it is not":   {Namespace: "x", Product: "X", Reach: EndpointAddress, Port: 1, Switch: TLSSwitch(9)},
		"a port past the last": {Namespace: "x", Product: "X", Reach: EndpointHost, Port: 70000, Switch: TLSModes},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.HasPrefix(fmt.Sprint(r), "plugin: Service ") {
					t.Errorf("recovered %v", r)
				}
			}()
			svc.Fields()
		})
	}
}

// Target is where the call goes, each form checked before anything is
// dialled.
func TestTargetIsWhereTheCallGoes(t *testing.T) {
	for _, tc := range []struct {
		svc    Service
		values map[string]any
		want   string
	}{
		{vaultService, map[string]any{"url": "https://vault.internal:8200/"}, "https://vault.internal:8200"},
		{vaultService, map[string]any{"url": " https://sso.example/auth/ "}, "https://sso.example/auth"},
		{redisService, map[string]any{"address": "db.internal"}, "//db.internal:6379"},
		{redisService, map[string]any{"address": "db.internal:7000"}, "//db.internal:7000"},
		{redisService, map[string]any{"address": "[::1]"}, "//[::1]:6379"},
		{redisService, map[string]any{"address": "::1"}, "//[::1]:6379"},
		{pgService, map[string]any{"host": "db.internal"}, "//db.internal:5432"},
		{pgService, map[string]any{"host": "db.internal", "port": 6543}, "//db.internal:6543"},
	} {
		got, verr := tc.svc.Target(asked(tc.values))
		if verr != nil || got.String() != tc.want {
			t.Errorf("%s %v: %v, %v; want %s", tc.svc.Namespace, tc.values, got, verr, tc.want)
		}
	}
	for _, tc := range []struct {
		svc    Service
		values map[string]any
		code   string
	}{
		{vaultService, map[string]any{"url": "ftp://vault.internal"}, "vault.url.invalid"},
		{vaultService, map[string]any{"url": "vault.internal:8200"}, "vault.url.invalid"},
		{vaultService, map[string]any{"url": "https://"}, "vault.url.invalid"},
		{vaultService, map[string]any{"url": "https://vault.internal/?x=1"}, "vault.url.invalid"},
		{redisService, map[string]any{"address": "rediss://db.internal:6380"}, "redis.address.invalid"},
		{redisService, map[string]any{"address": ":6379"}, "redis.address.invalid"},
		{redisService, map[string]any{"address": "db.internal:0"}, "redis.address.invalid"},
		{redisService, map[string]any{"address": "db.internal:redis"}, "redis.address.invalid"},
		{redisService, map[string]any{"address": "a:b:c"}, "redis.address.invalid"},
		{pgService, map[string]any{"host": " "}, "pg.host.invalid"},
	} {
		if _, verr := tc.svc.Target(asked(tc.values)); codeOf(verr) != tc.code || verr.Input == "" {
			t.Errorf("%v: %+v, want %s naming its input", tc.values, verr, tc.code)
		}
	}
	if _, verr := redisService.Target(asked(map[string]any{"address": "rediss://db.internal:6380"})); verr == nil ||
		!strings.Contains(verr.Message, "names no scheme") {
		t.Errorf("an address with a scheme: %+v", verr)
	}
}

// A setting that cannot be used is refused by its name and by what is wrong
// with it, and never repeated: what makes it wrong is as often a user, a
// password or a signed query typed into it, and a refusal is printed, sent to
// an agent and recorded. Whatever else words a failure of the call says the
// setting's name in its place.
func TestASettingThatCannotBeUsedIsNotRepeated(t *testing.T) {
	const secret = "s3cret"
	for _, tc := range []struct {
		name           string
		svc            Service
		setting, value string
		says           string
	}{
		{"a password", vaultService, "url", "https://ops:" + secret + "@vault.internal", "holds a user or a password"},
		{"a token as the user", vaultService, "url", "https://" + secret + "@vault.internal", "holds a user or a password"},
		{"a signed query", vaultService, "url", "https://vault.internal/x?sig=" + secret, "carries a query or a fragment"},
		{"a fragment", vaultService, "url", "https://vault.internal/#" + secret, "carries a query or a fragment"},
		{"a password and a bad port", vaultService, "url", "https://ops:" + secret + "@vault.internal:port", "does not parse as a URL"},
		{"a password with a slash", vaultService, "url", "https://ops:" + secret + "/x@vault.internal", "does not parse as a URL"},
		{"a password with a percent", vaultService, "url", "https://ops:" + secret + "%@vault.internal", "does not parse as a URL"},
		{"a password and no scheme", vaultService, "url", "ops:" + secret + "@vault.internal", "is not an http:// or https:// URL"},
		{"another scheme", vaultService, "url", "ftp://ops:" + secret + "@vault.internal", "is not an http:// or https:// URL"},
		{"a setting after the host", vaultService, "url", "https://vault.internal;" + secret + "/", "holds a setting beside its host"},
		{"no scheme", vaultService, "url", "10.0.0.5:8200/" + secret, "is not an http:// or https:// URL"},
		{"no host", vaultService, "url", "https:///" + secret, "names no host"},
		{"nothing", vaultService, "url", " ", "is not an http:// or https:// URL"},
		{"a URL", redisService, "address", "rediss://ops:" + secret + "@db.internal:6380", "is not an address for Redis: an address names no scheme"},
		{"a user", redisService, "address", secret + "@db.internal:6379", "is not an address for Redis: it holds a user or a password"},
		{"a user and a password", redisService, "address", "ops:" + secret + "@db.internal", "is not an address for Redis: it holds a user or a password"},
		{"a port that is none", redisService, "address", "db.internal:" + secret, "is not an address for Redis: its port is not a number"},
		{"a DSN", pgService, "host", "postgres://ops:" + secret + "@db.internal/app", "is not a host for PostgreSQL: it holds a scheme, a user or a password"},
		{"a user before the host", pgService, "host", "ops:" + secret + "@db.internal", "is not a host for PostgreSQL: it holds a scheme, a user or a password"},
		{"a path and a query", redisService, "address", "db.internal/0?password=" + secret, "is not an address for Redis: it holds more than a host and a port"},
		{"a query alone", redisService, "address", "db.internal?" + secret, "is not an address for Redis: it holds more than a host and a port"},
		{"a port, a path and a query", redisService, "address", "db.internal:6379/0?password=" + secret, "is not an address for Redis: it holds more than a host and a port"},
		{"a fragment after the host", redisService, "address", "db.internal#" + secret, "is not an address for Redis: it holds more than a host and a port"},
		{"a setting after a semicolon", redisService, "address", "db.internal;" + secret, "is not an address for Redis: it holds more than a host and a port"},
		{"settings after a comma", redisService, "address", "db.internal,password=" + secret, "is not an address for Redis: it holds more than a host and a port"},
		{"a database after the host", pgService, "host", "db.internal/" + secret, "is not a host for PostgreSQL: it holds more than a host"},
		{"a port, a database and a query", pgService, "host", "db.internal:5432/app?password=" + secret, "is not a host for PostgreSQL: it holds more than a host"},
		{"a fragment on a host", pgService, "host", "db.internal#" + secret, "is not a host for PostgreSQL: it holds more than a host"},
		{"a keyword DSN", pgService, "host", "host=db.internal password=" + secret, "is not a host for PostgreSQL: it holds more than a host"},
		{"a host and a word", pgService, "host", "db.internal\t" + secret, "is not a host for PostgreSQL: it holds more than a host"},
	} {
		req := asked(map[string]any{tc.setting: tc.value})
		_, verr := tc.svc.Target(req)
		if codeOf(verr) != tc.svc.Namespace+"."+tc.setting+".invalid" || verr.Input != tc.setting ||
			!strings.HasPrefix(verr.Message, "--"+tc.setting+" "+tc.says) {
			t.Errorf("%s: %+v, want --%s %s", tc.name, verr, tc.setting, tc.says)
			continue
		}
		late := tc.svc.Refusal(req, context.DeadlineExceeded)
		for _, said := range []string{verr.Message, verr.Hint, late.Message, late.Hint} {
			if strings.Contains(said, secret) || strings.Contains(said, ".internal") {
				t.Errorf("%s: a refusal repeats the setting: %s", tc.name, said)
			}
		}
	}
	for _, socket := range []string{"@/run/abstract", "/var/run/postgresql", "/Users/ops/Library/Application Support/Postgres/a=b"} {
		if _, verr := pgService.Target(asked(map[string]any{"host": socket})); verr != nil {
			t.Errorf("a socket at %s: %v", socket, verr)
		}
	}
	for _, address := range []string{"::1", "fe80::1%en0"} {
		if _, verr := pgService.Target(asked(map[string]any{"host": address})); verr != nil {
			t.Errorf("host %s: %v", address, verr)
		}
	}
	if _, verr := vaultService.Target(asked(map[string]any{"url": "HTTPS://vault.internal"})); verr != nil {
		t.Errorf("a scheme in capitals: %v", verr)
	}
}

// Each switch reads the settings into the mode they ask for, and a setting
// the mode would not read is refused rather than taken in silence; a key
// given alone asks for TLS and is refused as half a pair, where one plugin
// sent the call, password and all, in the clear.
func TestTLSReadsTheModeTheSettingsAskFor(t *testing.T) {
	ca, _ := issue(t, nil, nil, time.Hour, true)
	caFile := writePEM(t, "CERTIFICATE", ca.Raw)
	for _, tc := range []struct {
		name   string
		svc    Service
		req    Request
		mode   string
		code   string
		inHint string
	}{
		{"on/off, nothing", redisService, asked(nil), TLSDisable, "", ""},
		{"on/off, tls", redisService, asked(map[string]any{"tls": true}), TLSVerifyFull, "", ""},
		{"on/off, a CA", redisService, asked(map[string]any{"ca-file": caFile}), TLSVerifyFull, "", ""},
		{"on/off, a name", redisService, asked(map[string]any{"tls-server-name": "db.internal"}), TLSVerifyFull, "", ""},
		{"on/off, a key alone", redisService, asked(map[string]any{"key-file": "/k.pem"}), "", "redis.tls.cert.missing", "a pair"},
		{"on/off, a certificate alone", redisService, asked(map[string]any{"cert-file": "/c.pem"}), "", "redis.tls.key.missing", "a pair"},
		{"scheme, https", vaultService, asked(map[string]any{"url": "https://v"}), TLSVerifyFull, "", ""},
		{"scheme, http", vaultService, asked(map[string]any{"url": "http://v"}), TLSDisable, "", ""},
		{"scheme, a CA beside http", vaultService, asked(map[string]any{"url": "http://v", "ca-file": caFile}),
			"", "vault.tls.ca.unused", "to call a plain server, clear --ca-file"},
		{"scheme, a name beside http", vaultService, asked(map[string]any{"url": "http://v", "tls-server-name": "v"}),
			"", "vault.tls.name.unused", "an https:// URL"},
		{"scheme, a CA through a plain forward", vaultService,
			forwarded(map[string]any{"url": "http://127.0.0.1:5000", "ca-file": caFile}),
			"", "vault.tls.ca.unused", "`tunnel-tls: true` on that connection"},
		{"modes, nothing", pgService, asked(map[string]any{"host": "db"}), TLSPrefer, "", ""},
		{"modes, a CA beside prefer", pgService, asked(map[string]any{"host": "db", "tls": "prefer", "ca-file": caFile}),
			"", "pg.tls.ca.unused", "--tls verify-full"},
		{"modes, a name beside require", pgService, asked(map[string]any{"host": "db", "tls": "require", "tls-server-name": "db"}),
			"", "pg.tls.name.unused", "to keep require, clear --tls-server-name"},
		{"modes, a name beside verify-ca", pgService, asked(map[string]any{"host": "db", "tls": "verify-ca", "tls-server-name": "db"}),
			"", "pg.tls.name.unused", "checks the name too"},
		{"modes, a client pair beside disable", pgService, asked(map[string]any{"host": "db", "tls": "disable", "cert-file": "/c"}),
			"", "pg.tls.cert.unused", "any other mode"},
		{"modes, a CA beside disable", pgService, asked(map[string]any{"host": "db", "tls": "disable", "ca-file": caFile}),
			"", "pg.tls.ca.unused", "--tls verify-full checks the server's certificate; to keep disable, clear --ca-file"},
		{"modes, a CA through a forward", pgService, forwarded(map[string]any{"host": "127.0.0.1", "tls": "disable", "ca-file": caFile}),
			TLSVerifyFull, "", ""},
		{"modes, through a forward alone", pgService, forwarded(map[string]any{"host": "127.0.0.1", "tls": "disable"}),
			TLSDisable, "", ""},
		{"modes, verify-ca and a CA", pgService, asked(map[string]any{"host": "db", "tls": "verify-ca", "ca-file": caFile}),
			TLSVerifyCA, "", ""},
		{"modes, verify-ca and no CA", pgService, asked(map[string]any{"host": "db", "tls": "verify-ca"}),
			"", "pg.tls.ca.missing", "--tls verify-full checks against this machine's own CAs"},
		{"modes, verify-ca and a certificate trusted on first use", pgService,
			asked(map[string]any{"host": "db", "tls": "verify-ca"}).WithTrusted([][]byte{ca.Raw}), "", "pg.tls.ca.missing", "--ca-file names it"},
	} {
		plan, verr := tc.svc.TLS(tc.req)
		switch {
		case tc.code != "":
			if codeOf(verr) != tc.code || !strings.Contains(verr.Hint, tc.inHint) || verr.Input == "" {
				t.Errorf("%s: %+v, want %s with %q in its hint", tc.name, verr, tc.code, tc.inHint)
			}
		case verr != nil:
			t.Errorf("%s: refused: %v", tc.name, verr)
		case plan.Mode != tc.mode || (plan.Config == nil) != (tc.mode == TLSDisable):
			t.Errorf("%s: mode %q, config %v, want %q", tc.name, plan.Mode, plan.Config != nil, tc.mode)
		case plan.Config != nil && plan.Config.MinVersion != tls.VersionTLS12:
			t.Errorf("%s: MinVersion %x", tc.name, plan.Config.MinVersion)
		}
	}
}

// A plan connects the way its mode says, over a real handshake: verify-full
// checks the chain and the name, verify-ca the chain alone, against the CA
// named, and require nothing at all.
func TestATLSPlanChecksWhatItsModeSays(t *testing.T) {
	cert, key := issue(t, nil, nil, time.Hour, false)
	caFile := writePEM(t, "CERTIFICATE", cert.Raw)
	plan := func(svc Service, values map[string]any) *tls.Config {
		t.Helper()
		p, verr := svc.TLS(asked(values))
		if verr != nil {
			t.Fatal(verr)
		}
		return p.Config.Clone()
	}
	full := plan(redisService, map[string]any{"ca-file": caFile})
	if err := handshake(t, cert, key, full); err != nil {
		t.Errorf("verify-full against the CA it names: %v", err)
	}
	full.ServerName = "other.internal"
	if err := handshake(t, cert, key, full); codeOf(redisService.Refusal(asked(nil), err)) != "redis.tls.name" {
		t.Errorf("verify-full for another name: %v", err)
	}
	chain := plan(pgService, map[string]any{"host": "db", "tls": "verify-ca", "ca-file": caFile})
	chain.ServerName = "other.internal"
	if err := handshake(t, cert, key, chain); err != nil {
		t.Errorf("verify-ca checked the name: %v", err)
	}
	other, _ := issue(t, nil, nil, time.Hour, true)
	another := plan(pgService, map[string]any{"host": "db", "tls": "verify-ca", "ca-file": writePEM(t, "CERTIFICATE", other.Raw)})
	if err := handshake(t, cert, key, another); codeOf(pgService.Refusal(asked(nil), err)) != "pg.tls.untrusted" {
		t.Errorf("verify-ca against a CA that did not issue it: %v", err)
	}
	if err := handshake(t, cert, key, plan(pgService, map[string]any{"host": "db", "tls": "require"})); err != nil {
		t.Errorf("require checked the certificate: %v", err)
	}
}

// A client pair is read whole, both halves through the capped reader, and a
// pair that does not match is refused without a byte of either file.
func TestAClientPairIsReadAsAPair(t *testing.T) {
	cert, key := issue(t, nil, nil, time.Hour, false)
	_, other := issue(t, nil, nil, time.Hour, false)
	certFile, keyFile, otherKey := writePEM(t, "CERTIFICATE", cert.Raw), keyPEM(t, key), keyPEM(t, other)
	p, verr := redisService.TLS(asked(map[string]any{"cert-file": certFile, "key-file": keyFile}))
	if verr != nil || p.Mode != TLSVerifyFull || len(p.Config.Certificates) != 1 || p.CertFile != certFile {
		t.Fatalf("a pair: %+v, %v", p, verr)
	}
	_, verr = redisService.TLS(asked(map[string]any{"cert-file": certFile, "key-file": otherKey}))
	if codeOf(verr) != "redis.tls.pair.invalid" || strings.Contains(verr.Message, "PRIVATE KEY") {
		t.Errorf("a mismatched pair: %+v", verr)
	}
	_, verr = redisService.TLS(asked(map[string]any{"cert-file": filepath.Join(t.TempDir(), "absent"), "key-file": keyFile}))
	if codeOf(verr) != "redis.tls.cert.unreadable" || verr.Input != "cert-file" {
		t.Errorf("an unreadable certificate: %+v", verr)
	}
	_, verr = redisService.TLS(asked(map[string]any{"cert-file": certFile, "key-file": t.TempDir()}))
	if codeOf(verr) != "redis.tls.key.unreadable" || verr.Input != "key-file" {
		t.Errorf("a directory for a key: %+v", verr)
	}
}

// An HTTP API's client reaches the server its CA names, follows the policy's
// redirects, keeps the proxy, holds no jar and no overall timeout, and is
// refused for a service that is no HTTP API.
func TestTheHTTPClientIsTheOneEveryHTTPPluginWrote(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(other.Close)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, other.URL, http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	req := asked(map[string]any{"url": srv.URL, "ca-file": writePEM(t, "CERTIFICATE", srv.Certificate().Raw)})
	client, verr := vaultService.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	transport := client.Transport.(*http.Transport)
	if client.Jar != nil || client.Timeout != 0 || transport.Proxy == nil || transport.ResponseHeaderTimeout != 30*time.Second ||
		!transport.ForceAttemptHTTP2 || transport.TLSClientConfig.RootCAs == nil || transport.IdleConnTimeout != 10*time.Second {
		t.Errorf("client %+v, transport %+v", client, transport)
	}
	resp, err := client.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("a GET to the server the CA names: %v", err)
	}
	_ = resp.Body.Close()
	resp, err = client.Get(srv.URL + "/away")
	if err == nil {
		_ = resp.Body.Close()
	}
	if codeOf(vaultService.Refusal(req, err)) != "vault.redirect.refused" {
		t.Errorf("a redirect to another address: %v", err)
	}
	if _, verr := redisService.HTTPClient(asked(nil)); codeOf(verr) != "redis.conn.invalid" {
		t.Errorf("a client for a service that is no HTTP API: %v", verr)
	}
}

// A server that takes a request and never answers is bounded by the
// response timeout, which the host's calls have no other bound for.
func TestAServerThatNeverAnswersIsATimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(srv.Close)
	svc := vaultService
	svc.ResponseTimeout = 50 * time.Millisecond
	req := asked(map[string]any{"url": srv.URL})
	client, verr := svc.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	// A bound of the test's own, so a client the response timeout no longer
	// bounds fails rather than hangs. By the time taken, since net/http's
	// timeout matches context.DeadlineExceeded as the context's own does.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	resp, err := client.Do(get)
	if err == nil {
		_ = resp.Body.Close()
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the response timeout did not bound the wait: %v", took)
	}
	if verr := svc.Refusal(req, err); codeOf(verr) != "vault.timeout" {
		t.Errorf("a server that never answers: %v, %+v", err, verr)
	}
}

// An https:// proxy beside a CA, a server name or a certificate trusted for
// the server is refused before anything is dialled: Go would check the proxy's
// certificate with them, so what vouches for one would vouch for the other. An
// http:// proxy carries the call, and one beside none of them is checked
// against the system's roots.
func TestAnHTTPSProxyIsRefusedBesideWhatWouldCheckIt(t *testing.T) {
	ca, _ := issue(t, nil, nil, time.Hour, true)
	caFile := writePEM(t, "CERTIFICATE", ca.Raw)
	useProxy(t, "https://proxy.corp:3128")
	for _, tc := range []struct {
		name    string
		values  map[string]any
		trusted [][]byte
		says    string
	}{
		{"a CA", map[string]any{"url": "https://vault.internal", "ca-file": caFile}, nil,
			"--ca-file would check its certificate as well as Vault's"},
		{"a server name", map[string]any{"url": "https://vault.internal", "tls-server-name": "vault.lan"}, nil,
			"--tls-server-name would check its certificate as well as Vault's"},
		{"a trusted certificate", map[string]any{"url": "https://vault.internal"}, raw(ca),
			"its certificate would be checked against the one trusted for Vault"},
		{"nothing", map[string]any{"url": "https://vault.internal"}, nil, ""},
		{"a plain server", map[string]any{"url": "http://vault.internal"}, nil, ""},
		{"a plain server, trusted when it was not", map[string]any{"url": "http://vault.internal"}, raw(ca), ""},
	} {
		_, verr := vaultService.HTTPClient(asked(tc.values).WithTrusted(tc.trusted))
		if tc.says == "" {
			if verr != nil {
				t.Errorf("beside %s: %+v, want it carried", tc.name, verr)
			}
			continue
		}
		if codeOf(verr) != "vault.proxy.tls" || !strings.Contains(verr.Message, tc.says) ||
			!strings.Contains(verr.Hint, "an http:// proxy carries the call") ||
			!strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
			t.Errorf("beside %s: %+v, want vault.proxy.tls saying %q", tc.name, verr, tc.says)
		}
	}
	useProxy(t, "http://proxy.corp:3128")
	for _, req := range []Request{asked(map[string]any{"url": "https://vault.internal", "ca-file": caFile}),
		asked(map[string]any{"url": "https://vault.internal"}).WithTrusted(raw(ca))} {
		if _, verr := vaultService.HTTPClient(req); verr != nil {
			t.Errorf("an http:// proxy: %v", verr)
		}
	}
}

// A server refused for its certificate behind an https:// proxy is offered no
// way that ends at the next refusal: a CA, a name or a trusted certificate is
// refused beside that proxy, and the hint that offers them says so.
func TestWhatIsOfferedBehindAnHTTPSProxySaysTheProxyHasToMove(t *testing.T) {
	cert, _ := issue(t, nil, nil, time.Hour, false)
	decade, _ := issue(t, nil, nil, 10*365*24*time.Hour, false)
	t.Cleanup(UseVerifierSystem("darwin"))
	req := asked(map[string]any{"url": "https://vault.internal"})
	for name, verdict := range map[string]error{
		"untrusted":          x509.UnknownAuthorityError{},
		"for another name":   x509.HostnameError{Certificate: cert, Host: "vault.internal"},
		"expired":            x509.CertificateInvalidError{Cert: cert, Reason: x509.Expired},
		"past Apple's limit": errors.New("x509: " + string(rune(0x201c)) + "vault.internal" + string(rune(0x201d)) + " certificate is not standards compliant"),
	} {
		for scheme, want := range map[string]bool{"https": true, "http": false} {
			useProxy(t, scheme+"://proxy.corp:3128")
			verr := vaultService.Refusal(req, &tls.CertificateVerificationError{
				UnverifiedCertificates: []*x509.Certificate{decade}, Err: verdict})
			if verr == nil || len(verr.Presented) == 0 || strings.Contains(verr.Hint, "an http:// one, or NO_PROXY naming vault.internal") != want {
				t.Errorf("%s behind an %s:// proxy: %+v, want the proxy that has to move said: %v", name, scheme, verr, want)
			}
		}
	}
}

// Go answers a redirect to an address it cannot parse in words that quote it
// whole, with the password or the signature it holds and no type to know it by.
// It is a refused redirect like any other, and what the server gave is not
// repeated. The same words anywhere else are not Go's.
func TestARedirectThatDoesNotParseIsNotRepeated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://ops:s3cret@logs.internal:9x/log?sig=s3cret")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	req := asked(map[string]any{"url": srv.URL})
	client, verr := vaultService.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	verr = vaultService.Refusal(req, calling(t, client, srv.URL+"/v1/sys/health"))
	if codeOf(verr) != "vault.redirect.refused" ||
		verr.Message != srv.URL+" answered with a redirect to an address that does not parse" ||
		strings.Contains(verr.Message+verr.Hint, "s3cret") {
		t.Errorf("%+v, want vault.redirect.refused repeating nothing of the address", verr)
	}
	relayed := errors.New("vault says: failed to parse Location header of its storage")
	for _, err := range []error{relayed, &url.Error{Op: "Get", URL: srv.URL, Err: relayed}} {
		if verr := vaultService.Refusal(req, err); verr != nil {
			t.Errorf("%v: %+v, want it left to the plugin", err, verr)
		}
	}
}

// An answer whose header does not parse is quoted by Go whole as well, a
// Location with a control character in it among them, before any redirect is
// looked at. The server was reached and what it answered is broken, which is
// what is said; the same words from anywhere else are not Go's.
func TestAHeaderThatDoesNotParseIsNotRepeated(t *testing.T) {
	var header string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 302 Found\r\n"+header+"\r\nContent-Length: 0\r\n\r\n")
		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)
	req := asked(map[string]any{"url": srv.URL})
	client, verr := vaultService.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	for _, header = range []string{"Location: https://logs.internal/\x01?sig=s3cret", "Set-Cookie: session=s3cret\x00", "s3cret", " s3cret: folded"} {
		verr := vaultService.Refusal(req, calling(t, client, srv.URL+"/v1/sys/health"))
		if codeOf(verr) != "vault.response.malformed" || verr.Message != srv.URL+" answered with a header that does not parse" ||
			strings.Contains(verr.Hint, "s3cret") {
			t.Errorf("%q: %+v, want vault.response.malformed repeating nothing of the header", header, verr)
		}
	}
	for _, err := range []error{errors.New("vault says: malformed MIME header line: its storage's"),
		textproto.ProtocolError("short response: a driver's that speaks no HTTP")} {
		if verr := vaultService.Refusal(req, err); verr != nil {
			t.Errorf("%v: %+v, want it left to the plugin", err, verr)
		}
	}
}

// stalled is a network error that timed out.
type stalled struct{}

func (stalled) Error() string   { return "i/o timeout" }
func (stalled) Timeout() bool   { return true }
func (stalled) Temporary() bool { return true }

// Every failure the plugins shared is worded under its code, in the order
// they settled on; anything else is the plugin's to word.
func TestARefusalWordsEachFailureUnderItsCode(t *testing.T) {
	dial := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}
	}
	cert, _ := issue(t, nil, nil, time.Hour, false)
	https := map[string]any{"url": "https://vault.internal:8200"}
	plain := map[string]any{"url": "http://vault.internal:8200"}
	for _, tc := range []struct {
		name string
		req  Request
		err  error
		code string
		says string
	}{
		{"a redirect", asked(https), &RedirectRefusal{Status: 302, Method: "GET", Reason: RedirectDowngrade,
			From: mustURL(t, "https://vault.internal:8200"), To: mustURL(t, "http://vault.internal")}, "vault.redirect.refused", "plain HTTP"},
		{"a deadline", asked(https), fmt.Errorf("get: %w", context.DeadlineExceeded), "vault.timeout", "in time"},
		{"a name", asked(https), &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "vault.internal"}},
			"vault.host.unknown", `"vault.internal"`},
		{"an issuer nothing trusts", asked(https), &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}},
			"vault.tls.untrusted", "nothing here trusts"},
		{"another name", asked(https), &tls.CertificateVerificationError{Err: x509.HostnameError{Certificate: cert, Host: "vault.internal"}},
			"vault.tls.name", "is for db.internal, 127.0.0.1, not for vault.internal"},
		{"another name through a forward", forwarded(map[string]any{"url": "https://127.0.0.1:5000"}),
			&tls.CertificateVerificationError{Err: x509.HostnameError{Certificate: cert, Host: "127.0.0.1"}}, "vault.tls.forward", "where the forward ends"},
		{"a named name through a forward", forwarded(map[string]any{"url": "https://127.0.0.1:5000", "tls-server-name": "vault.lan"}),
			&tls.CertificateVerificationError{Err: x509.HostnameError{Certificate: cert, Host: "vault.lan"}}, "vault.tls.name", "not for vault.lan"},
		{"an expired certificate", asked(https), &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired}},
			"vault.tls.rejected", "does not verify"},
		{"no route", asked(https), dial(syscall.ENETUNREACH), "vault.conn.unreachable", "network is unreachable"},
		{"nothing listening", asked(https), dial(syscall.ECONNREFUSED), "vault.conn.refused", "nothing is listening on https://vault.internal:8200"},
		{"a timeout", asked(https), &url.Error{Op: "Get", URL: "https://vault.internal:8200", Err: stalled{}}, "vault.timeout", "in time"},
		{"plain HTTP to a TLS port", asked(plain), errors.New("400: Client sent an HTTP request to an HTTPS server"),
			"vault.tls.expected", "speaks only TLS"},
		{"plain HTTP to a TLS port behind nginx", asked(plain), errors.New("<center>The plain HTTP request was sent to HTTPS port</center>"),
			"vault.tls.expected", "speaks only TLS"},
		{"the same words over TLS", asked(https), errors.New("400: Client sent an HTTP request to an HTTPS server"), "", ""},
		{"anything else", asked(https), errors.New("unexpected EOF"), "", ""},
		{"a refusal already worded", asked(https), view.Errorf("vault.denied", "no"), "vault.denied", "no"},
	} {
		verr := vaultService.Refusal(tc.req, tc.err)
		if codeOf(verr) != tc.code || (verr != nil && !strings.Contains(verr.Message, tc.says)) {
			t.Errorf("%s: %+v, want %q saying %q", tc.name, verr, tc.code, tc.says)
		}
	}
}

// A certificate that names no host has no name to give in tls-server-name, which is
// where the refusal of one for another name sends its reader. Told apart from it on
// both ways a verifier words it, and still handed over to be trusted as it is.
func TestACertificateThatNamesNoHostIsNotAnsweredWithANameToGive(t *testing.T) {
	bare := &x509.Certificate{Raw: []byte("bare")}
	byName := &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{bare},
		Err: x509.HostnameError{Certificate: bare, Host: "db.lan"}}
	byIssuer := &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{bare}, Err: x509.UnknownAuthorityError{}}
	full := map[string]any{"host": "db.lan", "port": 5432, "tls": "verify-full"}
	atEnd := map[string]any{"host": "127.0.0.1", "port": 5000, "tls": "disable", "ca-file": "/ca.pem"}
	named := map[string]any{"host": "127.0.0.1", "port": 5000, "tls": "disable", "tls-server-name": "db.lan"}
	for _, tc := range []struct {
		name    string
		service Service
		req     Request
		err     error
		hint    string
	}{
		{"a mode", pgService, asked(full), byName, "reissued with db.lan among them, or --tls verify-ca checks it against the CA in --ca-file"},
		{"macOS's verdict", pgService, asked(full), byIssuer, "reissued with db.lan among them, or --tls verify-ca"},
		{"no such mode", vaultService, asked(map[string]any{"url": "https://vault.lan:8200"}), byName, "reissued with vault.lan among them"},
		{"a forward", pgService, forwarded(atEnd), byName, "the server's name among them, which --tls-server-name then gives"},
		{"a forward and a name", pgService, forwarded(named), byIssuer, "reissued with db.lan among them"},
	} {
		verr := tc.service.Refusal(tc.req, tc.err)
		if codeOf(verr) != tc.service.Namespace+".tls.name" || !strings.Contains(verr.Message, "names no host") {
			t.Errorf("%s: %+v, want .tls.name for a certificate that names no host", tc.name, verr)
			continue
		}
		if !strings.Contains(verr.Hint, tc.hint) || strings.Contains(verr.Hint, "one the certificate is for") {
			t.Errorf("%s: hint = %q, want %q", tc.name, verr.Hint, tc.hint)
		}
		if offers := tc.service.Switch == TLSModes && tc.req.Tunnel() == TunnelNone; strings.Contains(verr.Hint, "verify-ca") != offers {
			t.Errorf("%s: hint = %q, want verify-ca offered only where it can be asked for: %v", tc.name, verr.Hint, offers)
		}
		if tc.req.String("ca-file") == "" && !samePresented(verr.Presented, bare) {
			t.Errorf("%s: presents %d certificates, want the one to trust", tc.name, len(verr.Presented))
		}
	}
	// One for an address alone names a host, and a failure that carries no
	// certificate says nothing of its names.
	for what, cert := range map[string]*x509.Certificate{"an address": {IPAddresses: []net.IP{net.IPv4(10, 0, 0, 5)}}, "no certificate": nil} {
		err := &tls.CertificateVerificationError{Err: x509.HostnameError{Certificate: cert, Host: "db.lan"}}
		if verr := pgService.Refusal(asked(full), err); verr == nil || !strings.Contains(verr.Message, "not for db.lan") {
			t.Errorf("%s: %+v, want it refused as a certificate for another name", what, verr)
		}
	}
	// A CA that was named and did not issue it is said to be that, which is what
	// there is to put right first.
	ca, _ := issue(t, nil, nil, time.Hour, true)
	other := asked(map[string]any{"host": "db.lan", "tls": "verify-full", "ca-file": writePEM(t, "CERTIFICATE", ca.Raw)})
	if verr := pgService.Refusal(other, byIssuer); codeOf(verr) != "pg.tls.untrusted" {
		t.Errorf("beside a CA that did not issue it: %+v, want pg.tls.untrusted", verr)
	}
}

// A port that nothing listens on is a port to look at, which a service reached by a
// host has a setting of its own for.
func TestAPortNothingListensOnNamesEverySettingThatChoseIt(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	for want, verr := range map[string]*view.Error{
		"are --host and --port right? PostgreSQL listens on 5432 by default": pgService.Refusal(asked(map[string]any{"host": "db"}), refused),
		"is --address right? Redis listens on 6379 by default":               redisService.Refusal(asked(map[string]any{"address": "r:1"}), refused),
	} {
		if verr == nil || !strings.HasSuffix(verr.Hint, want) {
			t.Errorf("%+v, want a hint that ends %q", verr, want)
		}
	}
}

// Through a forward the address is the forward's own end, which the host filled in:
// the forward and what it leads to are the reader's to look at, and no setting that
// they never typed.
func TestAPortNothingListensOnThroughAForwardIsTheForwards(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	for ns, tc := range map[string]struct {
		svc    Service
		filled map[string]any
	}{
		"vault": {vaultService, map[string]any{"url": "http://127.0.0.1:5000"}},
		"redis": {redisService, map[string]any{"address": "127.0.0.1:5000"}},
		"pg":    {pgService, map[string]any{"host": "127.0.0.1", "port": 5000}},
	} {
		verr := tc.svc.Refusal(forwarded(tc.filled), refused)
		if codeOf(verr) != ns+".conn.refused" || !strings.HasPrefix(verr.Hint, "the forward the profile opened ended") ||
			!strings.HasSuffix(verr.Hint, tc.svc.Product+" listens on "+strconv.Itoa(tc.svc.Port)+" by default") {
			t.Errorf("%s: %+v, want the forward asked about, and the port it has to lead to", ns, verr)
		}
		if strings.Contains(verr.Hint, "--") {
			t.Errorf("%s: the hint %q asks about a setting the host filled in", ns, verr.Hint)
		}
	}
}

// What a product says of its ports takes the place of the one port the Service
// knows, through a forward too: a URL service has none to name, and a product with a
// second port has one that does not answer this. Of a proxy that is down it is no
// word, since the ports are the server's.
func TestWhatAProductSaysOfItsPortsIsSaidBesideARefusedDial(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	const ports = "Vault listens on 8200, and on 8201 for its own nodes, which will not answer this"
	known, unknown := vaultService, vaultService
	known.PortHint, unknown.PortHint, unknown.Port = ports, ports, 0
	direct, through := asked(map[string]any{"url": "http://vault.internal:8200"}), forwarded(map[string]any{"url": "http://127.0.0.1:5000"})
	for name, verr := range map[string]*view.Error{
		"in place of the port":  known.Refusal(direct, refused),
		"with no port to name":  unknown.Refusal(direct, refused),
		"through a forward too": known.Refusal(through, refused),
	} {
		if codeOf(verr) != "vault.conn.refused" || !strings.HasSuffix(verr.Hint, "? "+ports) || strings.Contains(verr.Hint, "by default") {
			t.Errorf("%s: %+v, want a hint that ends %q", name, verr, ports)
		}
	}
	useProxy(t, "http://proxy.corp:3128")
	verr := known.Refusal(direct, &url.Error{Op: "Get", URL: "http://vault.internal:8200/v1", Err: &net.OpError{Op: "proxyconnect", Net: "tcp", Err: refused}})
	if codeOf(verr) != "vault.conn.refused" || strings.Contains(verr.Hint, "8201") {
		t.Errorf("a proxy that is down: %+v, want nothing said of the server's ports", verr)
	}
}

// What a refused certificate is said to have been checked for is what it was: no
// name under verify-ca, and through a forward none but the one given, since the host
// there is the forward's end and no setting of the reader's.
func TestARefusedCertificateIsSaidToHaveBeenCheckedForWhatItWas(t *testing.T) {
	expired := &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired}}
	for _, tc := range []struct {
		name    string
		req     Request
		checked string
	}{
		{"verify-full", asked(map[string]any{"host": "db", "tls": "verify-full"}), "the host in --host, its dates"},
		{"a name", asked(map[string]any{"host": "db", "tls": "verify-full", "tls-server-name": "db.lan"}),
			"the name in --tls-server-name, its dates"},
		{"verify-ca", asked(map[string]any{"host": "db", "tls": "verify-ca", "ca-file": "/ca.pem"}), "its dates"},
		{"a forward", forwarded(map[string]any{"host": "127.0.0.1", "tls": "disable", "ca-file": "/ca.pem"}), "its dates"},
		{"a forward and a name", forwarded(map[string]any{"host": "127.0.0.1", "tls": "disable", "tls-server-name": "db.lan"}),
			"the name in --tls-server-name, its dates"},
	} {
		verr := pgService.Refusal(tc.req, expired)
		if codeOf(verr) != "pg.tls.rejected" || !strings.HasPrefix(verr.Hint, "a certificate is checked for "+tc.checked) {
			t.Errorf("%s: %+v, want it checked for %s", tc.name, verr, tc.checked)
		}
	}
}

// Through a proxy, a dial that failed is the proxy's, and every refusal that
// may be the proxy's answer names it and NO_PROXY.
func TestARefusalNamesTheProxyTheCallWentThrough(t *testing.T) {
	useProxy(t, "http://proxy.corp:3128")
	req := asked(map[string]any{"url": "https://vault.internal:8200"})
	atProxy := &url.Error{Op: "Get", URL: "https://vault.internal:8200", Err: &net.OpError{Op: "proxyconnect", Net: "tcp",
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}}}
	verr := vaultService.Refusal(req, atProxy)
	if codeOf(verr) != "vault.conn.refused" ||
		verr.Message != "the proxy HTTPS_PROXY names, proxy.corp:3128, did not take the call: connect: connection refused" ||
		!strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
		t.Errorf("a proxy that refused: %+v", verr)
	}
	inTheClear := asked(map[string]any{"url": "http://vault.internal:8200"})
	if verr := vaultService.Refusal(inTheClear, errors.New("Client sent an HTTP request to an HTTPS server")); codeOf(verr) != "vault.tls.expected" ||
		!strings.Contains(verr.Hint, "the proxy at proxy.corp:3128 that HTTP_PROXY names") {
		t.Errorf("TLS wanted, by the server or by the proxy: %+v", verr)
	}
	for name, err := range map[string]error{
		"untrusted": &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}},
		"timeout":   stalled{},
	} {
		if verr := vaultService.Refusal(req, err); verr == nil || !strings.Contains(verr.Hint, "proxy.corp:3128") {
			t.Errorf("%s through a proxy: %+v", name, verr)
		}
	}
}

// Whether a name takes "a" or "an" is how it is said, which its letters do not
// tell: an etcd, an S3, a UniFi. No sentence of a Service's puts either before
// Product.
func TestNoRefusalPutsAnArticleBeforeTheProduct(t *testing.T) {
	service := func(reach EndpointRole, tls TLSSwitch) Service {
		return Service{Namespace: "etcd", Product: "etcd", Reach: reach, Port: 2379, Switch: tls}
	}
	byURL, byAddress, byHost := service(EndpointURL, TLSByScheme), service(EndpointAddress, TLSOnOff), service(EndpointHost, TLSModes)
	target := func(s Service, values map[string]any) *view.Error {
		_, verr := s.Target(asked(values))
		return verr
	}
	untrusted := &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}
	for what, verr := range map[string]*view.Error{
		"a url":          target(byURL, map[string]any{"url": "etcd.internal"}),
		"an address":     target(byAddress, map[string]any{"address": "http://etcd.internal"}),
		"a host":         target(byHost, map[string]any{"host": "http://etcd.internal"}),
		"no host":        target(byHost, map[string]any{"host": ""}),
		"a certificate":  byURL.Refusal(asked(map[string]any{"url": "https://etcd.internal"}), untrusted),
		"a port refused": byAddress.Refusal(asked(map[string]any{"address": "etcd.internal"}), syscall.ECONNREFUSED),
	} {
		if verr == nil {
			t.Errorf("%s: no refusal to read", what)
			continue
		}
		if said := verr.Message + " " + verr.Hint; strings.Contains(said, "a etcd") || strings.Contains(said, "an etcd") {
			t.Errorf("%s: an article before the product: %s", what, said)
		}
	}
}

// The setting is marked for its reader to correct only when the resolver answered
// that the host it names does not exist. Through a proxy the name asked about is the
// proxy's, and a resolver that failed says nothing of any name.
func TestAHostThatDoesNotExistIsTheSettingsToCorrect(t *testing.T) {
	missing := func(name string) error {
		return &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}}
	}
	url := map[string]any{"url": "https://vault.internal:8200"}
	for _, tc := range []struct {
		name    string
		service Service
		values  map[string]any
		err     error
		proxy   string
		input   string
	}{
		{"a url's", vaultService, url, missing("vault.internal"), "", "url"},
		{"in another case", vaultService, url, missing("Vault.internal"), "", "url"},
		{"an address's", redisService, map[string]any{"address": "redis.lan"}, missing("redis.lan"), "", "address"},
		{"a host's", pgService, map[string]any{"host": "db.lan", "port": 5432}, missing("db.lan"), "", "host"},
		{"another host's", vaultService, url, missing("storage.internal"), "", ""},
		{"a proxy's", vaultService, url, missing("vault.internal"), "http://vault.internal:3128", ""},
		{"a resolver that failed", vaultService, url,
			&net.OpError{Op: "dial", Err: &net.DNSError{Err: "server misbehaving", Name: "vault.internal", IsTemporary: true}}, "", ""},
	} {
		useProxy(t, tc.proxy)
		verr := tc.service.Refusal(asked(tc.values), tc.err)
		if codeOf(verr) != tc.service.Namespace+".host.unknown" || verr.Input != tc.input {
			t.Errorf("%s: %+v, want it to mark %q", tc.name, verr, tc.input)
		}
	}
}

// A server that answers TLS in the clear is said to be one, and what to change is the
// port first: the way without TLS sends the credential as it is.
func TestATLSCallAnsweredInTheClearSaysSo(t *testing.T) {
	http1 := &url.Error{Op: "Get", URL: "https://vault.internal:8200", Err: http.ErrSchemeMismatch}
	record := &net.OpError{Op: "remote error", Err: tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake",
		RecordHeader: [5]byte{'-', 'E', 'R', 'R', ' '}}}
	for _, tc := range []struct {
		name    string
		service Service
		req     Request
		err     error
		hint    string
	}{
		{"a url", vaultService, asked(map[string]any{"url": "https://vault.internal:8200"}), http1,
			"--url names the port: the one Vault serves HTTPS on, or, where it serves none, an http:// URL, which sends the credential in the clear"},
		{"a url through a forward", vaultService, forwarded(map[string]any{"url": "https://127.0.0.1:5000"}), http1,
			"the profile's connection says that its far end speaks TLS: forward the port Vault serves HTTPS on, or, where it serves none, take " +
				"`tunnel-tls: true` off that connection"},
		{"a switch", redisService, asked(map[string]any{"address": "redis.lan", "tls": true}), record,
			"--address names the port: the one Redis serves TLS on, or, where it serves none, a call without --tls, which sends the credential in the clear"},
		{"a file that turned it on", redisService, asked(map[string]any{"address": "redis.lan", "tls-server-name": "r", "cert-file": "/c"}), record,
			"a call without --tls-server-name and --cert-file, which"},
		{"a mode", pgService, asked(map[string]any{"host": "db.lan", "port": 5432, "tls": "require"}), record,
			"--host and --port name the port: the one PostgreSQL serves TLS on, or, where it serves none, --tls disable, which"},
		{"a file through a forward", redisService, forwarded(map[string]any{"address": "127.0.0.1:5000", "tls-server-name": "r"}), record,
			"forward the port Redis serves TLS on, or, where it serves none, take --tls-server-name off that connection"},
	} {
		verr := tc.service.Refusal(tc.req, tc.err)
		if codeOf(verr) != tc.service.Namespace+".tls.unexpected" || !strings.Contains(verr.Message, "over TLS, and it answers in the clear") ||
			!strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %+v, want %q", tc.name, verr, tc.hint)
		}
	}
	for name, tc := range map[string]struct {
		values map[string]any
		err    error
	}{
		"a call that was in the clear": {map[string]any{"url": "http://vault.internal:8200"}, http1},
		"a record of TLS": {map[string]any{"url": "https://vault.internal:8200"},
			tls.RecordHeaderError{Msg: "received record with version 303 when expecting version 304", RecordHeader: [5]byte{22, 3, 3, 0, 1}}},
		"the first kind of record": {map[string]any{"url": "https://vault.internal:8200"}, tls.RecordHeaderError{RecordHeader: [5]byte{20, 3, 3, 0, 1}}},
		"the last kind of record":  {map[string]any{"url": "https://vault.internal:8200"}, tls.RecordHeaderError{RecordHeader: [5]byte{23, 3, 3, 0, 1}}},
	} {
		if verr := vaultService.Refusal(asked(tc.values), tc.err); verr != nil {
			t.Errorf("%s: %+v", name, verr)
		}
	}
	useProxy(t, "http://proxy.corp:3128")
	verr := vaultService.Refusal(asked(map[string]any{"url": "https://vault.internal:8200"}), http1)
	if codeOf(verr) != "vault.tls.unexpected" || !strings.Contains(verr.Hint, "the proxy at proxy.corp:3128") {
		t.Errorf("through a proxy, which may be what answered: %+v", verr)
	}
}

// The real thing: Go's own client against a server that has no TLS.
func TestAPlainServerSpokenToOverTLSIsWorded(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	req := asked(map[string]any{"url": strings.Replace(server.URL, "http://", "https://", 1)})
	client, verr := vaultService.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	resp, err := client.Get(req.String("url"))
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("a plain server answered over TLS")
	}
	if verr := vaultService.Refusal(req, err); codeOf(verr) != "vault.tls.unexpected" {
		t.Errorf("%+v", verr)
	}
}

// Two answers are none of the service's: a TLS port's to a call in the clear, and a
// proxy's to a call it did not carry. Any other is the plugin's to read.
func TestAnAnswerThatIsNotTheServicesIsWorded(t *testing.T) {
	const page = "<center>The plain HTTP request was sent to HTTPS port</center>"
	plain, secure := map[string]any{"url": "http://vault.internal:8200"}, map[string]any{"url": "https://vault.internal:8200"}
	for _, tc := range []struct {
		name   string
		values map[string]any
		status int
		body   string
		proxy  string
		code   string
	}{
		{"a TLS port", plain, 400, page, "", "vault.tls.expected"},
		{"a TLS port that adds words of a failure", plain, 400, page + " connection refused, no such host, remote error: tls: certificate required", "", "vault.tls.expected"},
		{"the same from inside TLS", secure, 400, page + " remote error: tls: certificate required", "", ""},
		{"the same words in another answer", plain, 404, page, "", ""},
		{"a 400 of the service's", plain, 400, `{"errors":["bad"]}`, "", ""},
		{"a proxy that wants a sign-in", plain, 407, "", "http://proxy.corp:3128", "vault.proxy.auth.missing"},
		{"one that did not take it", plain, 407, "", "http://me:wrong@proxy.corp:3128", "vault.proxy.auth.failed"},
		{"a 407 with no proxy", plain, 407, "", "", ""},
		{"a 407 from inside TLS", secure, 407, "", "http://proxy.corp:3128", ""},
		{"a 403 a proxy may have sent", plain, 403, "", "http://proxy.corp:3128", ""},
	} {
		useProxy(t, tc.proxy)
		verr := vaultService.AnswerRefusal(asked(tc.values), tc.status, []byte(tc.body))
		if codeOf(verr) != tc.code || verr != nil && strings.Contains(verr.Message+verr.Hint, "wrong") {
			t.Errorf("%s: %+v, want %q", tc.name, verr, tc.code)
		}
	}
}

// A server of another kind says back what it could not make sense of, and Go quotes the
// line, or the header it reads for itself. None of it is repeated, over a page of the
// service's own or of another host.
func TestAnAnswerThatIsNotHTTPIsNotRepeated(t *testing.T) {
	useProxy(t, "")
	var answer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(conn, answer+"\r\n")
		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)
	req := asked(map[string]any{"url": srv.URL})
	client, verr := vaultService.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	const other, header = " answered with something that is not HTTP", " answered with a header that does not parse"
	for _, tc := range []struct{ answer, says string }{
		{"-ERR:/day?sig=s3cret", other},
		{"-ERR /day?sig=s3cret is no command", other},
		{"HTTP/1.1 s3cret OK", other},
		{"HTTP/s3cret 200 OK", other},
		{"HTTP/1.1 200 OK\r\nContent-Length: s3cret\r\n", header},
		{"HTTP/1.1 200 OK\r\nContent-Length: 1\r\nContent-Length: s3cret\r\n", header},
		{"HTTP/1.1 200 OK\r\nTransfer-Encoding: s3cret\r\n", header},
		{"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nTransfer-Encoding: s3cret\r\n", header},
	} {
		answer = tc.answer
		err := calling(t, client, srv.URL+"/v1/sys/health")
		if !strings.Contains(err.Error(), "s3cret") {
			t.Fatalf("%q: %v holds nothing to leave out", tc.answer, err)
		}
		host := strings.TrimPrefix(srv.URL, "http://")
		for at, verr := range map[string]*view.Error{srv.URL: vaultService.Refusal(req, err), host: vaultService.ElsewhereRefusal(req, nil, "", err)} {
			if codeOf(verr) != "vault.response.malformed" || verr.Message != at+tc.says || strings.Contains(verr.Hint, "s3cret") {
				t.Errorf("%q: %+v, want vault.response.malformed saying %q", tc.answer, verr, at+tc.says)
			}
		}
	}
}

// The alert a server that speaks only TLS answers a call in the clear with is no HTTP
// either, and what to do about it is known: it is reached over TLS.
func TestATLSAlertIsNotAnotherKindOfServer(t *testing.T) {
	useProxy(t, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = conn.Write([]byte{0x15, 0x03, 0x01, 0x00, 0x02, 0x02, 0x46})
		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)
	req := asked(map[string]any{"url": srv.URL})
	client, verr := vaultService.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	err := calling(t, client, srv.URL+"/v1/sys/health")
	if verr := vaultService.Refusal(req, err); codeOf(verr) != "vault.tls.expected" || !strings.Contains(verr.Message, "speaks only TLS") {
		t.Errorf("%v: %+v, want vault.tls.expected", err, verr)
	}
}

// What the next call takes to reach the same server, checked the same way: no less, or
// it reaches another, and nothing that is gone once this call is over.
func TestReachArgsReachTheSameServerAgain(t *testing.T) {
	pg := map[string]any{"host": "db.lan", "port": 5433, "tls": "verify-full", "ca-file": "/ca", "tls-server-name": " ",
		"cert-file": "/c", "key-file": "/k", "user": "me", "database": ""}
	for _, tc := range []struct {
		name    string
		service Service
		req     Request
		want    string
	}{
		{"a url", vaultService, asked(map[string]any{"url": " https://vault.lan ", "ca-file": "/ca", "tls-server-name": "v"}),
			"url=https://vault.lan ca-file=/ca tls-server-name=v"},
		{"an address and a switch", redisService, asked(map[string]any{"address": "r:1", "tls": true, "cert-file": "/c", "key-file": "/k"}),
			"address=r:1 tls=true cert-file=/c key-file=/k"},
		{"a switch that is off", redisService, asked(map[string]any{"address": "r:1"}), "address=r:1"},
		{"a host, a port and a mode", pgService, asked(pg), "host=db.lan port=5433 tls=verify-full ca-file=/ca cert-file=/c key-file=/k user=me"},
		{"no mode", pgService, asked(map[string]any{"host": "db.lan"}), "host=db.lan port=5432"},
		{"the mode nobody chose", pgService, asked(map[string]any{"host": "db.lan", "tls": "prefer"}), "host=db.lan port=5432"},
		{"a profile", pgService, asked(pg).WithProfile("prod", TunnelNone),
			"profile=prod host=db.lan port=5433 tls=verify-full ca-file=/ca cert-file=/c key-file=/k user=me"},
		{"a forward, whose end and mode are gone with it", pgService, forwarded(map[string]any{"host": "127.0.0.1", "port": 5000,
			"tls": "disable", "tls-server-name": "db", "user": "me"}), "profile=lab tls-server-name=db user=me"},
		{"a CA written for this call", vaultService, asked(map[string]any{"url": "https://vault.lan", "ca-file": "/tmp/x"}).
			WithProfile("prod", TunnelNone).WithTemporary("ca-file"), "profile=prod url=https://vault.lan"},
		{"half a pair written for this call", redisService, asked(map[string]any{"address": "r:1", "cert-file": "/tmp/x", "key-file": "/k"}).
			WithProfile("prod", TunnelNone).WithTemporary("cert-file"), "profile=prod address=r:1"},
		{"a password in the address", vaultService, asked(map[string]any{"url": "https://me:hunter2@vault.lan"}), ""},
		{"an agent, which can give the profile alone", pgService, asked(pg).WithSurface(SurfaceMCP).WithProfile("prod", TunnelNone),
			"profile=prod"},
	} {
		var got []string
		for _, a := range tc.service.ReachArgs(tc.req, "user", "database") {
			got = append(got, fmt.Sprintf("%s=%v", a.Name, a.Value))
		}
		if joined := strings.Join(got, " "); joined != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, joined, tc.want)
		}
	}
}

// The call is pasted wherever its reader is, where a path as it was typed is another
// file, and a ~ that a shell is handed in quotes is a directory of that name to
// anything but rta.
func TestReachArgsNameAFileByItsWholePath(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", home)
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	req := asked(map[string]any{"address": "r:1", "tls": true, "ca-file": "ca.pem", "cert-file": "~/c.pem", "key-file": "/k.pem",
		"tls-server-name": "r.lan", "user": "me"})
	got := map[string]any{}
	for _, a := range redisService.ReachArgs(req, "user") {
		got[a.Name] = a.Value
	}
	for name, want := range map[string]string{"ca-file": filepath.Join(here, "ca.pem"), "cert-file": filepath.Join(home, "c.pem"),
		"key-file": "/k.pem", "tls-server-name": "r.lan", "user": "me"} {
		if got[name] != want {
			t.Errorf("%s = %v, want %s", name, got[name], want)
		}
	}
}

// Thirty seconds unless the service says another, and none at all for work nobody can
// bound, whose end is the request's own.
func TestHowLongAnAnswerIsWaitedForIsTheServices(t *testing.T) {
	for declared, want := range map[time.Duration]time.Duration{0: 30 * time.Second, time.Hour: time.Hour, NoTimeout: 0} {
		s := vaultService
		s.ResponseTimeout = declared
		client, verr := s.HTTPClient(asked(map[string]any{"url": "https://vault.lan"}))
		if verr != nil {
			t.Fatal(verr)
		}
		if got := client.Transport.(*http.Transport).ResponseHeaderTimeout; got != want {
			t.Errorf("%v: waits %v, want %v", declared, got, want)
		}
	}
}
