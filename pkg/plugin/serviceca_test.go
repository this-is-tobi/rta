package plugin

import (
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// proxying is weatherService for a product whose operators reach it over an
// https:// proxy, and name that proxy's CA in ca-file.
func proxying() Service {
	svc := weatherService
	svc.CA = CAForProxy
	return svc
}

// carrying is an https:// proxy, presenting cert, that the environment names for
// every call but those to the hosts in direct, and that answers each request it is
// sent with what read says of it.
func carrying(t *testing.T, cert *x509.Certificate, key *ecdsa.PrivateKey, read func(*http.Request), direct ...string) (host string) {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		read(r)
		_, _ = io.WriteString(w, "carried")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert.Raw}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	host = srv.Listener.Addr().String()
	useProxies(t, map[string]string{"http": "https://" + host, "https": "https://" + host}, direct...)
	return host
}

// neverRead is a proxy's read for a call that is to be refused before the proxy
// is told anything of it.
func neverRead(t *testing.T) func(*http.Request) {
	return func(r *http.Request) { t.Errorf("the proxy was sent %s %s", r.Method, r.URL) }
}

// Beside an http:// url the one certificate a call meets is an https:// proxy's,
// and a Service that says so checks that one against the CA in ca-file, the machine's
// own trust store holding none of it. The credential crosses to the proxy inside its
// TLS and to nobody before that CA has vouched for it.
func TestTheProxyOnTheWayToAPlainServerIsCheckedAgainstTheCANamed(t *testing.T) {
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	var carried []string
	carrying(t, cert, key, func(r *http.Request) { carried = append(carried, r.URL.String()+" "+r.Header.Get("X-Token")) })
	req := asked(map[string]any{"url": "http://weather.internal/api/v3", "ca-file": writePEM(t, "CERTIFICATE", ca.Raw)})
	client, verr := proxying().HTTPClient(req)
	if verr != nil {
		t.Fatalf("%+v, want the call made", verr)
	}
	get, err := http.NewRequest(http.MethodGet, "http://weather.internal/api/v3/now", nil)
	if err != nil {
		t.Fatal(err)
	}
	get.Header.Set("X-Token", "s3cret")
	resp, err := client.Do(get)
	if err != nil {
		t.Fatalf("%v — %+v", err, proxying().Refusal(req, err))
	}
	_ = resp.Body.Close()
	if len(carried) != 1 || carried[0] != "http://weather.internal/api/v3/now s3cret" {
		t.Errorf("the proxy was sent %q", carried)
	}
}

// A proxy that CA does not vouch for is refused before it is sent anything, and the
// setting that holds the CA is what is named, in place of a trust store that is not
// asked. An expired certificate and one for another name are the proxy's to have
// reissued, whatever CA is named. Nothing it presented is handed to the host.
func TestAProxyTheNamedCADoesNotVouchForIsRefusedOnThatSetting(t *testing.T) {
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	stranger, strangerKey := issue(t, nil, nil, time.Hour, false)
	expired, expiredKey := issue(t, ca, caKey, -time.Minute, false)
	file := writePEM(t, "CERTIFICATE", ca.Raw)
	for _, tc := range []struct {
		name  string
		cert  *x509.Certificate
		key   *ecdsa.PrivateKey
		file  string
		says  string
		input string
	}{
		{"another CA's", stranger, strangerKey, file,
			"the CA that issued it belongs in --ca-file, which is what the proxy is checked against in place of this machine's own trust store", "ca-file"},
		{"expired", expired, expiredKey, file, "has to be renewed, or reissued for the name the environment gives it", ""},
		{"no CA named", stranger, strangerKey, "", "belongs in this machine's own trust store, which is what an https:// proxy is checked against", ""},
	} {
		proxy := carrying(t, tc.cert, tc.key, neverRead(t))
		req := asked(map[string]any{"url": "http://weather.internal/api/v3", "ca-file": tc.file})
		client, verr := proxying().HTTPClient(req)
		if verr != nil {
			t.Errorf("%s: %+v, want a client", tc.name, verr)
			continue
		}
		verr = proxying().Refusal(req, calling(t, client, "http://weather.internal/api/v3/now"))
		if codeOf(verr) != "weather.proxy.tls" || !strings.HasPrefix(verr.Message, "the proxy HTTP_PROXY names, "+proxy+", presented a certificate that does not verify: ") ||
			!strings.Contains(verr.Hint, tc.says) || !strings.Contains(verr.Hint, "NO_PROXY naming weather.internal") || verr.Input != tc.input || len(verr.Presented) != 0 {
			t.Errorf("%s: %+v, want weather.proxy.tls on %q saying %q and handing nothing over", tc.name, verr, tc.input, tc.says)
		}
		if tc.input == "" && strings.Contains(verr.Hint, "--ca-file") {
			t.Errorf("%s: hint %q names a CA that changes nothing", tc.name, verr.Hint)
		}
	}
}

// A CA is written for the server's https:// address and is still there the day url
// is pointed at an http:// one. Sent on by a proxy the call crosses the rest of the
// way in the clear, so an https:// proxy that happens to be there makes that CA no
// better read: a Service that says nothing refuses it with that proxy as without,
// before the proxy is dialled. And one that reads it for a proxy still refuses it
// where no https:// one is on the way.
func TestACABesideAPlainServerIsReadOnlyForAProxyAndOnlyWhenTheServiceSaysSo(t *testing.T) {
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	values := map[string]any{"url": "http://weather.internal/api/v3", "ca-file": writePEM(t, "CERTIFICATE", ca.Raw)}
	unused := func(name string, svc Service) {
		t.Helper()
		if _, verr := svc.HTTPClient(asked(values)); codeOf(verr) != "weather.tls.ca.unused" || verr.Input != "ca-file" {
			t.Errorf("%s: %+v, want weather.tls.ca.unused", name, verr)
		}
	}
	carrying(t, cert, key, neverRead(t))
	unused("a Service that says nothing, behind an https:// proxy", weatherService)
	useProxy(t, "")
	unused("no proxy", proxying())
	useProxy(t, "http://proxy.corp:3128")
	unused("an http:// proxy, which presents no certificate", proxying())
	carrying(t, cert, key, neverRead(t), "weather.internal")
	unused("an https:// proxy that NO_PROXY keeps the server from", proxying())
}

// The CA is the one setting read for such a proxy. A name is the server's own, and
// a client certificate would tell the proxy who the operator is to the server: each
// is refused as it was, and so is a CA that cannot be read. An https:// server's
// settings are for the server whatever is said of a plain one's, and a certificate
// trusted for the server on first use vouches for no proxy.
func TestNothingButTheCAIsReadForAProxy(t *testing.T) {
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	carrying(t, cert, key, neverRead(t))
	svc := proxying()
	svc.ClientCert = true
	file := writePEM(t, "CERTIFICATE", ca.Raw)
	for _, tc := range []struct {
		name   string
		values map[string]any
		code   string
	}{
		{"a name", map[string]any{"tls-server-name": "proxy.corp"}, "weather.tls.name.unused"},
		{"a client certificate", map[string]any{"cert-file": file, "key-file": keyPEM(t, key)}, "weather.tls.cert.unused"},
		{"a CA that is not there", map[string]any{"ca-file": file + ".gone"}, "weather.tls.ca.unreadable"},
		{"an https:// server", map[string]any{"url": "https://weather.internal/api/v3"}, "weather.proxy.tls"},
	} {
		values := map[string]any{"url": "http://weather.internal/api/v3", "ca-file": file}
		maps.Copy(values, tc.values)
		if _, verr := svc.HTTPClient(asked(values)); codeOf(verr) != tc.code {
			t.Errorf("%s: %+v, want %s", tc.name, verr, tc.code)
		}
	}
	req := asked(map[string]any{"url": "http://weather.internal/api/v3"}).WithTrusted(raw(cert))
	client, verr := svc.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := svc.Refusal(req, calling(t, client, "http://weather.internal/api/v3/now")); codeOf(verr) != "weather.proxy.tls" {
		t.Errorf("a certificate trusted on first use: %+v, want weather.proxy.tls", verr)
	}
}

// The plan of a call in the clear is still one for a driver that dials the server
// itself: no config, and the CA by its path.
func TestTheCAReadForAProxyIsNoConfigForTheServer(t *testing.T) {
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	carrying(t, cert, key, neverRead(t))
	file := writePEM(t, "CERTIFICATE", ca.Raw)
	plan, verr := proxying().TLS(asked(map[string]any{"url": "http://weather.internal/api/v3", "ca-file": file}))
	if verr != nil || plan.Mode != TLSDisable || plan.Config != nil || plan.CAFile != file {
		t.Errorf("%+v, %+v; want a plain plan naming %s", plan, verr, file)
	}
}

// What ca-file is read for is said in its help, and a Service that cannot have the
// proxy in question is a declaration's mistake.
func TestWhatTheCAIsForIsDeclared(t *testing.T) {
	if help := proxying().Fields()[1].Help; !strings.HasSuffix(help, " — an https:// URL only, or an https:// proxy on the way to an http:// one") {
		t.Errorf("ca-file's help is %q", help)
	}
	if help := weatherService.Fields()[1].Help; !strings.HasSuffix(help, " — an https:// URL only") {
		t.Errorf("with nothing said, ca-file's help is %q", help)
	}
	beyond, addressed := weatherService, redisService
	beyond.CA, addressed.CA = CAUse(9), CAForProxy
	for name, svc := range map[string]Service{"a use it is not": beyond, "no URL": addressed} {
		func() {
			defer func() {
				if r := recover(); !strings.HasPrefix(fmt.Sprint(r), "plugin: Service ") {
					t.Errorf("%s: recovered %v", name, r)
				}
			}()
			svc.Fields()
		}()
	}
}
