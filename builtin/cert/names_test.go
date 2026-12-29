package cert

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/tlstrust"
)

var (
	oidCN = asn1.ObjectIdentifier{2, 5, 4, 3}
	oidOU = asn1.ObjectIdentifier{2, 5, 4, 11}
	oidO  = asn1.ObjectIdentifier{2, 5, 4, 10}
)

// encoded is a distinguished name of these elements, for the templates whose
// name pkix.Name cannot hold.
func encoded(t *testing.T, elements ...pkix.RelativeDistinguishedNameSET) []byte {
	t.Helper()
	raw, err := asn1.Marshal(pkix.RDNSequence(elements))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func one(oid asn1.ObjectIdentifier, value any) pkix.RelativeDistinguishedNameSET {
	return pkix.RelativeDistinguishedNameSET{{Type: oid, Value: value}}
}

// Active Directory names a user by the container and then the person, both of
// them a CN. The rows had the last CN alone, the units run into one element, and
// the attributes in an order of their own.
func TestANameIsShownWholeAndInItsOrder(t *testing.T) {
	caKey := newKey(t)
	latin1 := asn1.RawValue{Tag: asn1.TagT61String, Bytes: []byte("Z\xfcrich")}
	ca := made(t, &x509.Certificate{
		RawSubject: encoded(t, one(oidCN, "Services"), one(oidO, "Example"), one(oidCN, "Issuing CA")),
		IsCA:       true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}, nil, caKey, nil)
	for _, c := range []struct {
		raw  []byte
		want string
	}{
		{encoded(t, one(oidCN, "Users"), one(oidCN, "Jane Doe")), "CN=Jane Doe,CN=Users"},
		{encoded(t, one(oidCN, "host"), one(oidO, "Example")), "O=Example,CN=host"},
		{encoded(t, one(oidOU, "one"), one(oidOU, "two")), "OU=two,OU=one"},
		// One element of two attributes is not two elements. DER sorts them.
		{encoded(t, one(oidO, "Example"), append(one(oidCN, "host"), one(oidOU, "one")...)), "OU=one+CN=host,O=Example"},
		{encoded(t, one(oidCN, latin1)), "CN=Z\u00fcrich"},
	} {
		leaf := made(t, &x509.Certificate{RawSubject: c.raw}, ca, newKey(t), caKey)
		rows := inspectedRows(t, leaf)
		if rows["subject"] != c.want {
			t.Errorf("subject = %q, want %q", rows["subject"], c.want)
		}
		if want := "CN=Issuing CA,O=Example,CN=Services"; rows["issuer"] != want {
			t.Errorf("issuer = %q, want %q", rows["issuer"], want)
		}
	}
	units := made(t, &x509.Certificate{RawSubject: encoded(t, one(oidOU, "one"), one(oidOU, "two"))}, nil, caKey, nil)
	if got := nameOf(units); got != "OU=two,OU=one" {
		t.Errorf("a certificate with no common name is called %q in a tree", got)
	}
}

// The card a person decides on, and the list after it, name a certificate whole
// too: one that ends in its issuer's common name was marked as self-signed.
func TestTrustNamesACertificateWhole(t *testing.T) {
	caKey := newKey(t)
	ca := made(t, &x509.Certificate{RawSubject: encoded(t, one(oidCN, "vault"))}, nil, caKey, nil)
	leaf := made(t, &x509.Certificate{RawSubject: encoded(t, one(oidCN, "prod"), one(oidCN, "vault"))}, ca, newKey(t), caKey)
	seen := tlstrust.Seen{Chain: [][]byte{leaf.Raw}}
	card := strings.Join(described(seen), "\n")
	if !strings.Contains(card, "subject  CN=vault,CN=prod\n") || !strings.Contains(card, "issuer   CN=vault\n") {
		t.Errorf("the card reads\n%s", card)
	}
	if row := fmt.Sprint(rowOf("vault", "vault:8200", "trusted", seen, time.Now())); !strings.Contains(row, "CN=vault,CN=prod") {
		t.Errorf("the list has %s", row)
	}
}

// Every name in a certificate is its maker's to choose, and a line break in one began a line
// of the card that a person decides by: a fingerprint of the maker's own, over the true one.
// It is written out instead, on the card, in the tree and on the page.
func TestNoNameOfACertificateBeginsALine(t *testing.T) {
	forged := "vault\n  sha256   " + strings.Repeat("ab", 32)
	caKey := newKey(t)
	ca := made(t, &x509.Certificate{RawSubject: encoded(t, one(oidCN, forged))}, nil, caKey, nil)
	leaf := made(t, &x509.Certificate{RawSubject: encoded(t, one(oidCN, forged)), DNSNames: []string{forged},
		EmailAddresses: []string{forged}}, ca, newKey(t), caKey)
	if len(leaf.DNSNames) != 1 {
		t.Fatalf("the certificate has the names %q", leaf.DNSNames)
	}
	seen := tlstrust.Seen{Chain: [][]byte{leaf.Raw}}
	card := strings.Join(described(seen), "\n")
	if n := strings.Count(card, "\n  sha256 "); n != 1 || !strings.Contains(card, `  names    "vault\n  sha256`) {
		t.Errorf("the card has %d fingerprints:\n%s", n, card)
	}
	if got := nameOf(leaf); strings.Contains(got, "\n") {
		t.Errorf("it is called %q in a tree", got)
	}
	for _, tmpl := range []*x509.Certificate{{DNSNames: []string{forged}}, {EmailAddresses: []string{forged}}} {
		if got := nameOf(made(t, tmpl, ca, newKey(t), caKey)); strings.Contains(got, "\n") || !strings.Contains(got, "vault") {
			t.Errorf("without a subject it is called %q in a tree", got)
		}
	}
	for key, value := range inspectedRows(t, leaf) {
		if strings.Contains(value, "\n") {
			t.Errorf("%s has a line of its maker's: %q", key, value)
		}
	}
}

// respelled is a self-signed certificate of key with every old in it made new. An
// identifier replaced by one of the same length leaves a certificate that reads,
// which is how the kinds that crypto/x509 does not write are made.
func respelled(t *testing.T, key crypto.Signer, changes ...[2]string) *x509.Certificate {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "k"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return reparsed(t, der, changes...)
}

func reparsed(t *testing.T, der []byte, changes ...[2]string) *x509.Certificate {
	t.Helper()
	for _, c := range changes {
		if !bytes.Contains(der, []byte(c[0])) || len(c[0]) != len(c[1]) {
			t.Fatalf("cannot make %x of %x", c[1], c[0])
		}
		der = bytes.ReplaceAll(der, []byte(c[0]), []byte(c[1]))
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The identifiers as they are encoded, each with its tag and its length.
const (
	derEd25519   = "\x06\x03\x2b\x65\x70"
	derEd448     = "\x06\x03\x2b\x65\x71"
	derPKCS1     = "\x06\x09\x2a\x86\x48\x86\xf7\x0d\x01\x01"
	derRSA       = derPKCS1 + "\x01"
	derRSAPSS    = derPKCS1 + "\x0a"
	derSHA256RSA = derPKCS1 + "\x0b"
)

// crypto/x509 prints 0 for a kind it does not know, on the two rows a policy on
// keys and signatures is read from.
func TestAKindOfKeyOrSignatureGoDoesNotParseIsNamed(t *testing.T) {
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	long, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cert     *x509.Certificate
		key, sig string
	}{
		{respelled(t, ed), "Ed25519", "Ed25519"},
		{respelled(t, ed, [2]string{derEd25519, derEd448}), "Ed448", "Ed448"},
		{respelled(t, long), "RSA 2048", "SHA256-RSA"},
		{respelled(t, long, [2]string{derRSA, derRSAPSS}, [2]string{derSHA256RSA, derRSAPSS}), "RSA-PSS 2048", "RSA-PSS"},
		// Of a kind with no name here, the identifier is what can be looked up.
		{respelled(t, ed, [2]string{derEd25519, "\x06\x03\x2b\x65\x01"}), "1.3.101.1", "1.3.101.1"},
	} {
		rows := inspectedRows(t, c.cert)
		if rows["public-key"] != c.key || rows["sig-alg"] != c.sig {
			t.Errorf("public-key %q and sig-alg %q, want %q and %q", rows["public-key"], rows["sig-alg"], c.key, c.sig)
		}
	}
}
