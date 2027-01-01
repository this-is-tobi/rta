package x509check

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"strings"
	"testing"
	"time"
)

// selfSigned mints a certificate valid for host, expiring at notAfter.
func selfSigned(t *testing.T, host string, notAfter time.Time) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// "" is the sentinel for a chain that validates, so an empty chain must never
// produce one: a caller that asked about a host presenting no certificate at
// all would be told the certificate is fine.
func TestChainRejectsAnEmptyChainWithAReason(t *testing.T) {
	if got := Chain(nil, "example.com"); got == "" {
		t.Error("an empty chain verified")
	}
	if got := Chain([]*x509.Certificate{}, ""); got == "" {
		t.Error("an empty chain verified with no host either")
	}
}

// The reason is shown to a person and has to say what went wrong, not just
// that something did — "INVALID" on its own sends the reader back to openssl.
func TestChainReasonCarriesTheVerificationError(t *testing.T) {
	c := selfSigned(t, "rta-test.invalid", time.Now().Add(365*24*time.Hour))
	got := Chain([]*x509.Certificate{c}, "rta-test.invalid")
	if !strings.HasPrefix(got, "INVALID: ") {
		t.Fatalf("self-signed chain reported as %q", got)
	}
	if strings.TrimPrefix(got, "INVALID: ") == "" {
		t.Error("verdict carries no reason")
	}
}

// The two callers merged into this one had different windows — 30 days in
// `cert expiry`, a private 15 inside the audit — so the boundary is worth
// pinning rather than left to whichever caller is read first.
func TestExpiringCoversTheLastWarnDaysOfValidity(t *testing.T) {
	tests := []struct {
		name     string
		notAfter time.Time
		within   time.Duration
		want     bool
	}{
		{"well inside validity", time.Now().Add(90 * 24 * time.Hour), 30 * 24 * time.Hour, false},
		{"just outside the window", time.Now().Add(31 * 24 * time.Hour), 30 * 24 * time.Hour, false},
		{"just inside the window", time.Now().Add(29 * 24 * time.Hour), 30 * 24 * time.Hour, true},
		{"already expired", time.Now().Add(-24 * time.Hour), 30 * 24 * time.Hour, true},
		{"twenty days out, the case the two callers disagreed on", time.Now().Add(20 * 24 * time.Hour), DefaultWarnWithin, true},
		{"warnings switched off", time.Now().Add(time.Hour), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Expiring(tt.notAfter, tt.within); got != tt.want {
				t.Errorf("Expiring(%s away, %v) = %v, want %v",
					time.Until(tt.notAfter).Round(time.Hour), tt.within, got, tt.want)
			}
		})
	}
}

// A host is down once the first certificate of its chain that a client checks has ended, and
// the root it sent along is the client's to manage.
func TestAChainEndsWithTheFirstOfItsCertificatesToEnd(t *testing.T) {
	ends := func(subject, issuer string, days int) *x509.Certificate {
		return &x509.Certificate{RawSubject: []byte(subject), RawIssuer: []byte(issuer), NotAfter: time.Now().AddDate(0, 0, days)}
	}
	leaf, own := ends("leaf", "middle", 80), ends("leaf", "leaf", 80)
	soon, late, root := ends("middle", "root", 2), ends("middle", "root", 300), ends("root", "root", 1)
	for name, c := range map[string]struct {
		chain []*x509.Certificate
		want  *x509.Certificate
	}{
		"nothing shown":                {nil, nil},
		"an intermediate ends first":   {[]*x509.Certificate{leaf, late, soon}, soon},
		"the leaf ends first":          {[]*x509.Certificate{leaf, late}, leaf},
		"a root sent along ends first": {[]*x509.Certificate{leaf, late, root}, leaf},
		"a leaf that signed itself":    {[]*x509.Certificate{own, late}, own},
	} {
		if got := EndsFirst(c.chain); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// withRSA is a CA called name on an RSA key of so many bits, which holds no key
// anybody could sign with: only its length is looked at.
func withRSA(t *testing.T, name string, bits uint) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	modulus := new(big.Int).Lsh(big.NewInt(1), bits-1)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &rsa.PublicKey{N: modulus.SetBit(modulus, 0, 1), E: 65537}, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A signature is not checked with a key whose length is its author's way of holding
// a processor, and a certificate that has one is no step of a chain.
func TestACertificateWithAnEndlessKeyIsNotCheckedWith(t *testing.T) {
	if c := withRSA(t, "listed CA", maxRSABits); !Checkable(c) {
		t.Errorf("an RSA key of %d bits is refused, which other verifiers take", maxRSABits)
	}
	endless := withRSA(t, "listed CA", maxRSABits+8)
	if Checkable(endless) {
		t.Errorf("an RSA key of %d bits is checked with", maxRSABits+8)
	}
	// It is called what the leaf's issuer is, and Go says which certificates of that
	// name it tried.
	_, leaf := issued(t, time.Now().Add(time.Hour))
	err := verify([]*x509.Certificate{leaf, endless}, x509.VerifyOptions{Roots: x509.NewCertPool()})
	if err == nil || strings.Contains(err.Error(), "candidate") {
		t.Errorf("verifying with it as the issuer: %v, want it left out", err)
	}
}
