package plugin

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// wantingAClient is an https:// server on this machine, presenting cert, that
// answers no caller without a client certificate issued by clients.
func wantingAClient(t *testing.T, cert *x509.Certificate, key *ecdsa.PrivateKey, clients *x509.Certificate) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a caller with no client certificate was answered")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	pool := x509.NewCertPool()
	pool.AddCert(clients)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert.Raw}, PrivateKey: key}},
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// clientPairOf is a certificate for a client that signs itself as no other CA of
// these tests does, and its key, each in a file.
func clientPairOf(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ann"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return writePEM(t, "CERTIFICATE", der), keyPEM(t, key)
}

// A server that wants a client certificate was reached and trusted, and says so
// once the handshake is over: read as any other failure it was "could not reach",
// about a server that had answered. What to change is the setting that names one,
// where the Service has it. One that was named and is not of an issuer the server
// asked for never left this machine, which nobody would guess from an answer that
// says none came.
func TestAServerThatWantsAClientCertificateSaysSo(t *testing.T) {
	useProxy(t, "")
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	srv := wantingAClient(t, cert, key, ca)
	certFile, keyFile := clientPairOf(t)
	settings := map[string]any{"url": srv.URL, "ca-file": writePEM(t, "CERTIFICATE", ca.Raw)}
	with := maps.Clone(settings)
	with["cert-file"], with["key-file"] = certFile, keyFile
	offered := weatherService
	offered.ClientCert = true
	for _, tc := range []struct {
		name    string
		svc     Service
		values  map[string]any
		message string
		hint    string
		input   string
	}{
		{"none given", offered, settings, " wants a client certificate, and was given none",
			"--cert-file and --key-file name one and its key, issued by a CA that Weather takes client certificates from", "cert-file"},
		{"one of another issuer", offered, with, " wants a client certificate, and the one in --cert-file is not of a kind it asked for",
			"the server says which CAs it takes one from, and a certificate none of them issued is not sent", "cert-file"},
		{"no setting for one", weatherService, settings, " wants a client certificate, and was given none",
			"no setting here names one", ""},
	} {
		req := asked(tc.values)
		client, verr := tc.svc.HTTPClient(req)
		if verr != nil {
			t.Errorf("%s: %+v, want a client", tc.name, verr)
			continue
		}
		verr = tc.svc.Refusal(req, calling(t, client, srv.URL))
		if codeOf(verr) != "weather.tls.client.required" || verr.Message != srv.URL+tc.message || !strings.Contains(verr.Hint, tc.hint) ||
			verr.Input != tc.input || len(verr.Presented) != 0 {
			t.Errorf("%s: %+v, want weather.tls.client.required on %q saying %q and %q", tc.name, verr, tc.input, tc.message, tc.hint)
			continue
		}
		if tc.input == "" && strings.Contains(verr.Hint, "cert-file") {
			t.Errorf("%s: hint %q names a setting the plugin does not have", tc.name, verr.Hint)
		}
	}
}

// A certificate that was sent and not accepted is another failure than none sent,
// and what is wrong with it is in the server's alert alone: read as any other failure
// it was "could not reach", about a server that had read the certificate.
func TestAServerThatRefusesTheClientCertificateSaysWhy(t *testing.T) {
	useProxy(t, "")
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	srv := wantingAClient(t, cert, key, ca)
	namesake, namesakeKey := issue(t, nil, nil, time.Hour, true)
	stranger, strangerKey := issue(t, namesake, namesakeKey, time.Hour, false)
	expired, expiredKey := issue(t, ca, caKey, -time.Minute, false)
	svc := weatherService
	svc.ClientCert = true
	for _, tc := range []struct {
		name, reason string
		cert         *x509.Certificate
		key          *ecdsa.PrivateKey
	}{
		{"issued by another CA of the same name", "unknown certificate authority", stranger, strangerKey},
		{"past its date", "expired certificate", expired, expiredKey},
		{"issued for a server", "bad certificate", cert, key},
	} {
		req := asked(map[string]any{"url": srv.URL, "ca-file": writePEM(t, "CERTIFICATE", ca.Raw),
			"cert-file": writePEM(t, "CERTIFICATE", tc.cert.Raw), "key-file": keyPEM(t, tc.key)})
		client, verr := svc.HTTPClient(req)
		if verr != nil {
			t.Errorf("%s: %+v, want a client", tc.name, verr)
			continue
		}
		verr = svc.Refusal(req, calling(t, client, srv.URL))
		if codeOf(verr) != "weather.tls.client.auth.failed" || verr.Input != "cert-file" || len(verr.Presented) != 0 ||
			verr.Message != srv.URL+" refused the client certificate in --cert-file: "+tc.reason ||
			verr.Hint != "name one that is still valid, meant for a client, and issued by a CA that Weather takes client certificates from" {
			t.Errorf("%s: %+v, want weather.tls.client.auth.failed saying %q", tc.name, verr, tc.reason)
		}
	}
}

// Every alert there is about a certificate is about the client's, since the server's own
// is what the client judges. With none sent, it is how a server that speaks no TLS 1.3
// says that it wants one.
func TestEveryAlertAboutACertificateIsAboutTheClients(t *testing.T) {
	given := asked(map[string]any{"address": "127.0.0.1:6379", "tls": true, "cert-file": "/c.pem", "key-file": "/k.pem"})
	none := asked(map[string]any{"address": "127.0.0.1:6379", "tls": true})
	for _, alert := range []string{"bad certificate", "unsupported certificate", "revoked certificate",
		"expired certificate", "unknown certificate", "unknown certificate authority"} {
		err := errorString("handshake with 127.0.0.1:6379: remote error: tls: " + alert)
		if verr := redisService.Refusal(given, err); codeOf(verr) != "redis.tls.client.auth.failed" || !strings.HasSuffix(verr.Message, ": "+alert) {
			t.Errorf("%s, of one that was given: %+v, want redis.tls.client.auth.failed", alert, verr)
		}
		if verr := redisService.Refusal(none, err); codeOf(verr) != "redis.tls.client.required" || !strings.HasSuffix(verr.Message, "was given none") {
			t.Errorf("%s, with none given: %+v, want redis.tls.client.required", alert, verr)
		}
	}
}

// A driver that keeps the alert's words and nothing under them says the same
// thing. A server's own words in the middle of another failure do not.
func TestAWantedClientCertificateIsReadByHowTheFailureEnds(t *testing.T) {
	req := asked(map[string]any{"address": "127.0.0.1:6379", "tls": true})
	verr := redisService.Refusal(req, errorString("handshake with 127.0.0.1:6379: remote error: tls: certificate required"))
	if codeOf(verr) != "redis.tls.client.required" || verr.Input != "cert-file" {
		t.Errorf("flattened: %+v, want redis.tls.client.required", verr)
	}
	for _, said := range []string{`malformed HTTP response "remote error: tls: certificate required"`,
		"remote error: tls: certificate required to join, says the server", "remote error: tls: handshake failure"} {
		if verr := redisService.Refusal(req, errorString(said)); codeOf(verr) == "redis.tls.client.required" {
			t.Errorf("%q: %+v, want it left to the plugin", said, verr)
		}
	}
	var verdict error = &tls.CertificateVerificationError{Err: x509.HostnameError{Host: "db.internal",
		Certificate: &x509.Certificate{DNSNames: []string{"remote error: tls: certificate required"}}}}
	if verr := redisService.Refusal(req, verdict); codeOf(verr) != "redis.tls.name" {
		t.Errorf("a certificate with such a name: %+v, want redis.tls.name", verr)
	}
}

// Go says of an https:// proxy that wants a client certificate exactly what it says
// of the server, and nothing that tells the two apart. For a call in the clear it can only be the
// proxy; for any other it may be either, and the certificate that says who the
// operator is to the server is never offered as the cure, since the proxy would be
// shown it.
func TestAProxyThatWantsAClientCertificateIsNotOfferedTheServers(t *testing.T) {
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	proxy := wantingAClient(t, cert, key, ca)
	useProxy(t, proxy.URL)
	host := strings.TrimPrefix(proxy.URL, "https://")
	svc := weatherService
	svc.ClientCert = true
	for _, tc := range []struct{ target, code, message, hint string }{
		{"http://weather.internal", "weather.proxy.tls", "the proxy HTTP_PROXY names, " + host + ", wants a client certificate, and was given none",
			"no setting gives a proxy one: NO_PROXY naming weather.internal reaches Weather without the proxy"},
		{"https://weather.internal", "weather.tls.client.required", "https://weather.internal, or the proxy HTTPS_PROXY names, " + host +
			", on the way to it, wants a client certificate, and was given none",
			"NO_PROXY naming weather.internal reaches Weather without the proxy, and says which of the two it is; no setting gives a proxy one"},
	} {
		pool := x509.NewCertPool()
		pool.AddCert(ca)
		client := &http.Client{Transport: svc.transport(&tls.Config{RootCAs: pool})}
		verr := svc.Refusal(asked(map[string]any{"url": tc.target}), calling(t, client, tc.target))
		if codeOf(verr) != tc.code || verr.Message != tc.message || verr.Hint != tc.hint || verr.Input != "" {
			t.Errorf("%s: %+v, want %s saying %q and %q", tc.target, verr, tc.code, tc.message, tc.hint)
		}
	}
}
