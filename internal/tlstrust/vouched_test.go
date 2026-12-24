package tlstrust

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

// issued is a certificate, DER, and its key: a CA's when ca is set, signed by parent
// with by, or by itself when there is no parent.
func issued(t *testing.T, name string, ca bool, parent []byte, by *ecdsa.PrivateKey) ([]byte, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return issuedAround(t, name, key, ca, parent, by), key
}

// issuedAround is issued with a key there is already.
func issuedAround(t *testing.T, name string, key *ecdsa.PrivateKey, ca bool, parent []byte, by *ecdsa.PrivateKey) []byte {
	t.Helper()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature}
	if ca {
		tmpl.KeyUsage |= x509.KeyUsageCertSign
	}
	signer, issuer := key, tmpl
	if parent != nil {
		c, err := x509.ParseCertificate(parent)
		if err != nil {
			t.Fatal(err)
		}
		signer, issuer = by, c
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, issuer, &key.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// What a server sent beside its certificate is kept only where it signed it: a CA sent with
// it that did not would vouch, once the certificate is trusted, for every server it signs.
// A server seen again with other certificates beside its own is the server already met.
func TestOnlyWhatSignedACertificateIsKeptWithIt(t *testing.T) {
	isolated(t)
	root, rootKey := issued(t, "root", true, nil, nil)
	middle, middleKey := issued(t, "middle", true, root, rootKey)
	leaf, _ := issued(t, "vault.internal", false, middle, middleKey)
	stranger, _ := issued(t, "stranger", true, nil, nil)
	for _, tc := range []struct {
		name      string
		presented [][]byte
		kept      [][]byte
	}{
		{"its issuer", [][]byte{leaf, middle, root}, [][]byte{leaf, middle}},
		{"a stranger first", [][]byte{leaf, stranger, middle}, [][]byte{leaf, middle}},
		{"a stranger alone", [][]byte{leaf, stranger}, [][]byte{leaf}},
	} {
		server := tc.name + ":8200"
		if _, rec, verr := Record("vault", server, "", tc.presented, false); verr != nil || !sameChain(rec.Pending.Chain, tc.kept) {
			t.Errorf("%s: kept %d certificates, want %d (%v)", tc.name, len(rec.Pending.Chain), len(tc.kept), verr)
		}
	}
	// Nor do certificates sent in front of its issuer push it out of what is kept: the next
	// renewal would be one nobody trusts. What is kept has a bound of its own.
	var crowd [][]byte
	for range maxChain {
		padding, _ := issued(t, "padding", true, nil, nil)
		crowd = append(crowd, padding)
	}
	if _, rec, verr := Record("vault", "crowded:8200", "", append(append([][]byte{leaf}, crowd...), middle), false); verr != nil ||
		!sameChain(rec.Pending.Chain, [][]byte{leaf, middle}) {
		t.Errorf("the issuer behind %d other certificates: %d kept (%v)", len(crowd), len(rec.Pending.Chain), verr)
	}
	copies := [][]byte{leaf}
	for range maxChain + 1 {
		copies = append(copies, issuedAround(t, "middle", middleKey, true, root, rootKey))
	}
	if _, rec, verr := Record("vault", "copied:8200", "", copies, false); verr != nil || len(rec.Pending.Chain) != maxChain {
		t.Errorf("%d certificates of one issuer: %d kept, want %d (%v)", len(copies)-1, len(rec.Pending.Chain), maxChain, verr)
	}
	// A store written before this holds the stranger, trusted at one server and waiting at
	// another. Nothing hands it out, lists it, or trusts it on the digest.
	old := [][]byte{leaf, stranger, middle}
	want := [][]byte{leaf, middle}
	if verr := mutate(func(servers []Server) ([]Server, bool) {
		return append(servers, Server{Plugin: "vault", Server: "old:8200", Trusted: &Seen{Chain: old}},
			Server{Plugin: "vault", Server: "waits:8200", Pending: &Seen{Chain: old}}), true
	}); verr != nil {
		t.Fatal(verr)
	}
	if trusted, verr := Trusted("vault", "old:8200"); verr != nil || !sameChain(trusted, want) {
		t.Errorf("a stranger an older rta kept was handed out: %d certificates (%v)", len(trusted), verr)
	}
	servers, verr := List()
	if verr != nil {
		t.Fatal(verr)
	}
	if s := servers[len(servers)-2:]; !sameChain(s[0].Trusted.Chain, want) || !sameChain(s[1].Pending.Chain, want) {
		t.Errorf("a stranger an older rta kept is listed: %d trusted, %d waiting", len(s[0].Trusted.Chain), len(s[1].Pending.Chain))
	}
	// The same server presenting its own chain is the one trusted, not a change.
	if outcome, _, verr := Record("vault", "old:8200", "", want, false); verr != nil || outcome != Known {
		t.Errorf("a server trusted by an older rta, presenting its own chain: %v (%v)", outcome, verr)
	}
	if outcome, _, verr := Record("vault", "waits:8200", "", [][]byte{leaf, middle, root}, false); verr != nil || outcome != Waiting {
		t.Errorf("a server an older rta kept waiting: %v (%v)", outcome, verr)
	}
	if rec, verr := Trust("vault", "waits:8200", Fingerprint(old)); verr != nil || !sameChain(rec.Trusted.Chain, want) {
		t.Errorf("a stranger an older rta kept was trusted with the certificate: %+v (%v)", rec.Trusted, verr)
	}
}
