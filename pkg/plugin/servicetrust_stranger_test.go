package plugin

import (
	"crypto/x509"
	"testing"
	"time"
)

// A CA trusted beside a certificate it did not sign vouches for nothing: what the plugin
// is handed is the host's word, and a host that kept everything a server sent handed one.
func TestACABesideATrustedCertificateItDidNotSignVouchesForNothing(t *testing.T) {
	ca, caKey := issue(t, nil, nil, 10*365*24*time.Hour, true)
	first, _ := issue(t, ca, caKey, 90*24*time.Hour, false)
	renewed, renewedKey := issue(t, ca, caKey, 90*24*time.Hour, false)
	theirs, theirsKey := issue(t, nil, nil, 10*365*24*time.Hour, true)
	stranger, strangerKey := issue(t, theirs, theirsKey, 90*24*time.Hour, false)

	req := redisAt(first, theirs, ca)
	err := presentingChain(t, []*x509.Certificate{stranger, theirs}, strangerKey, planned(t, redisService, req))
	if verr := redisService.Refusal(req, err); codeOf(verr) != "redis.tls.changed" {
		t.Errorf("a certificate signed by a CA that came beside the trusted one: %+v (%v)", verr, err)
	}
	// Nor is the CA itself a server's certificate: whoever made it holds its key.
	err = presentingChain(t, []*x509.Certificate{theirs}, theirsKey, planned(t, redisService, req))
	if verr := redisService.Refusal(req, err); codeOf(verr) != "redis.tls.changed" {
		t.Errorf("the CA that came beside the trusted certificate, presented as the server's: %+v (%v)", verr, err)
	}
	if err := presentingChain(t, []*x509.Certificate{renewed, ca}, renewedKey, planned(t, redisService, req)); err != nil {
		t.Errorf("a renewal by the CA that signed the trusted certificate: %v", err)
	}
	// The certificate trusted passes past its dates, sent with its CA or not.
	ended, endedKey := issue(t, ca, caKey, -time.Minute, false)
	for _, sent := range [][]*x509.Certificate{{ended}, {ended, ca}} {
		if err := presentingChain(t, sent, endedKey, planned(t, redisService, redisAt(sent...))); err != nil {
			t.Errorf("the certificate trusted, ended, sent with %d others: %v", len(sent)-1, err)
		}
	}
}
