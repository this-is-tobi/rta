package x509check

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// issued mints a CA and a certificate it signs that ends at notAfter.
func issued(t *testing.T, notAfter time.Time) (ca, leaf *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	mint := func(tmpl, parent *x509.Certificate) *x509.Certificate {
		tmpl.SerialNumber, tmpl.NotBefore = big.NewInt(1), time.Now().Add(-2*time.Hour)
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	root := &x509.Certificate{Subject: pkix.Name{CommonName: "listed CA"}, NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	ca = mint(root, root)
	return ca, mint(&x509.Certificate{Subject: pkix.Name{CommonName: "leaf"}, DNSNames: []string{"leaf.test"}, NotAfter: notAfter}, ca)
}

// What a list of authorities cannot vouch for is not known to be wrong: the system
// may trust more, and a file may leave an intermediate out. What the certificate
// says of itself is as wrong here as anywhere.
func TestAgainstAListOnlyWhatTheCertificateSaysIsInvalid(t *testing.T) {
	ca, leaf := issued(t, time.Now().Add(time.Hour))
	list := filepath.Join(t.TempDir(), "authorities.pem")
	if err := os.WriteFile(list, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := against(list, []*x509.Certificate{leaf}); got != "" {
		t.Errorf("signed by an authority in the list: %q, want valid", got)
	}
	_, ended := issued(t, time.Now().Add(-time.Hour))
	if got := against(list, []*x509.Certificate{ended}); !strings.HasPrefix(got, "INVALID: ") || !strings.Contains(got, "expired") {
		t.Errorf("an expired certificate: %q, want INVALID and why", got)
	}
	for name, chain := range map[string][]*x509.Certificate{
		"self-signed": {selfSigned(t, "lab.test", time.Now().Add(time.Hour))},
		"an unlisted CA": func() []*x509.Certificate {
			ca, leaf := issued(t, time.Now().Add(time.Hour))
			return []*x509.Certificate{leaf, ca}
		}(),
	} {
		got := against(list, chain)
		if !strings.HasPrefix(got, "UNKNOWN: ") || !strings.Contains(got, "rta cert inspect") {
			t.Errorf("%s: %q, want UNKNOWN and who can have the system asked", name, got)
		}
	}
	missing := filepath.Join(t.TempDir(), "none.pem")
	if got := against(missing, []*x509.Certificate{leaf}); !strings.Contains(got, "could not be read: ") || !strings.Contains(got, missing) {
		t.Errorf("no list to check against: %q, want UNKNOWN and the list that is missing", got)
	}
	if got := File(nil); got == "" {
		t.Error("a file with no certificate verified")
	}
}

// The list a file is judged against is one the system ships: without it every
// certificate would read UNKNOWN, and no test above would say so.
func TestTheAuthoritiesAFileIsJudgedAgainstAreThere(t *testing.T) {
	if !judgedByList {
		t.Skip("this system's verifier asks no address, so a file is judged by it")
	}
	data, err := os.ReadFile(publicAuthorities)
	if err != nil {
		t.Fatal(err)
	}
	if !x509.NewCertPool().AppendCertsFromPEM(data) {
		t.Errorf("%s holds no certificate", publicAuthorities)
	}
}
