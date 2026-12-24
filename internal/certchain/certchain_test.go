package certchain

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"
)

func key(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// issue is a certificate for name around pub, signed by parent with by, or by itself when
// parent is nil.
func issue(t *testing.T, name string, pub *ecdsa.PublicKey, ca bool, parent *x509.Certificate, by *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: ca, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature}
	if ca {
		tmpl.KeyUsage |= x509.KeyUsageCertSign
	}
	if parent == nil {
		parent = tmpl
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, by)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAChainIsReadUpToWhatIsNoCertificate(t *testing.T) {
	k := key(t)
	c := issue(t, "ca", &k.PublicKey, true, nil, k)
	for want, chain := range [][][]byte{{{1}, c.Raw}, {c.Raw, {1}, c.Raw}, {c.Raw, c.Raw}} {
		if got := Parse(chain); len(got) != want {
			t.Errorf("%d certificates read of %d, want %d", len(got), len(chain), want)
		}
	}
}

func TestACertificateVouchesForItsIssuersKeyAndNothingElse(t *testing.T) {
	rootKey, middleKey, leafKey, theirKey := key(t), key(t), key(t), key(t)
	root := issue(t, "root", &rootKey.PublicKey, true, nil, rootKey)
	middle := issue(t, "middle", &middleKey.PublicKey, true, root, rootKey)
	leaf := issue(t, "vault.internal", &leafKey.PublicKey, false, middle, middleKey)
	alone := issue(t, "alone.internal", &leafKey.PublicKey, true, nil, leafKey)
	theirs := issue(t, "their CA", &theirKey.PublicKey, true, nil, theirKey)
	namedLikeIt := issue(t, "middle", &theirKey.PublicKey, true, nil, theirKey)
	// The issuer's own name and key, in a certificate a stranger made.
	forged := issue(t, "middle", &middleKey.PublicKey, true, theirs, theirKey)
	reissued := issue(t, "middle", &middleKey.PublicKey, true, root, rootKey)

	for _, tc := range []struct {
		name string
		sent []*x509.Certificate
		want []*x509.Certificate
	}{
		{"nothing", nil, nil},
		{"a self-signed certificate", []*x509.Certificate{alone}, []*x509.Certificate{alone}},
		{"sent twice", []*x509.Certificate{alone, alone}, []*x509.Certificate{alone}},
		{"its issuer, and not the root above", []*x509.Certificate{leaf, middle, root}, []*x509.Certificate{leaf, middle}},
		{"its issuer sent last", []*x509.Certificate{leaf, root, middle}, []*x509.Certificate{leaf, middle}},
		{"its issuer's two certificates", []*x509.Certificate{leaf, middle, reissued}, []*x509.Certificate{leaf, middle, reissued}},
		{"a CA that signed nothing", []*x509.Certificate{leaf, theirs}, []*x509.Certificate{leaf}},
		{"a CA of the issuer's name", []*x509.Certificate{leaf, namedLikeIt}, []*x509.Certificate{leaf}},
		{"a CA behind the issuer's own key", []*x509.Certificate{leaf, forged, theirs}, []*x509.Certificate{leaf, forged}},
	} {
		got := Vouched(tc.sent)
		same := len(got) == len(tc.want)
		for i := 0; same && i < len(got); i++ {
			same = got[i].Equal(tc.want[i])
		}
		if !same {
			t.Errorf("%s: %d certificates kept, want %d", tc.name, len(got), len(tc.want))
		}
	}
	sent := []*x509.Certificate{leaf, theirs, middle}
	if Vouched(sent); !sent[1].Equal(theirs) {
		t.Error("what was sent was written over")
	}
}
