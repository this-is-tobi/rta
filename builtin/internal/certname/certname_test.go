package certname

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"os/exec"
	"strings"
	"testing"
	"time"
)

var (
	oidCN    = asn1.ObjectIdentifier{2, 5, 4, 3}
	oidDC    = asn1.ObjectIdentifier{0, 9, 2342, 19200300, 100, 1, 25}
	oidUID   = asn1.ObjectIdentifier{0, 9, 2342, 19200300, 100, 1, 1}
	oidEmail = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 1}
)

func one(oid asn1.ObjectIdentifier, value any) pkix.RelativeDistinguishedNameSET {
	return pkix.RelativeDistinguishedNameSET{{Type: oid, Value: value}}
}

// ia5 is a value as a domain component and an address are encoded.
func ia5(s string) asn1.RawValue {
	return asn1.RawValue{Tag: asn1.TagIA5String, Bytes: []byte(s)}
}

// selfSigned is a certificate whose subject, and so its issuer, is these
// elements.
func selfSigned(t *testing.T, elements ...pkix.RelativeDistinguishedNameSET) *x509.Certificate {
	t.Helper()
	raw, err := asn1.Marshal(pkix.RDNSequence(elements))
	if err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), RawSubject: raw,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// openssl asks it about c, and reports false where there is none to ask.
func openssl(t *testing.T, c *x509.Certificate, ask ...string) (string, bool) {
	t.Helper()
	bin, err := exec.LookPath("openssl")
	if err != nil {
		return "", false
	}
	cmd := exec.Command(bin, append([]string{"x509", "-inform", "DER", "-noout"}, ask...)...)
	cmd.Stdin = bytes.NewReader(c.Raw)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("openssl %v: %v", ask, err)
	}
	return strings.TrimSuffix(string(out), "\n"), true
}

// opensslSubject is c's subject by RFC 2253, whose spelling RFC 4514 kept.
func opensslSubject(t *testing.T, c *x509.Certificate) (string, bool) {
	t.Helper()
	line, ok := openssl(t, c, "-subject", "-nameopt", "RFC2253,-esc_msb,utf8")
	return strings.TrimLeft(strings.TrimPrefix(line, "subject="), " "), ok
}

func TestEveryAttributeIsWrittenByItsName(t *testing.T) {
	c := selfSigned(t, one(oidDC, ia5("com")), one(oidDC, ia5("example")),
		one(asn1.ObjectIdentifier{2, 5, 4, 10}, "Org"), one(oidCN, "Jane"), one(oidUID, "jd"),
		one(oidEmail, ia5("j@example.com")), one(asn1.ObjectIdentifier{1, 2, 3, 4}, "zz"))
	want := "1.2.3.4=zz,emailAddress=j@example.com,UID=jd,CN=Jane,O=Org,DC=example,DC=com"
	if got := Subject(c); got != want {
		t.Errorf("Subject = %q, want %q", got, want)
	}
	if got := Issuer(c); got != want {
		t.Errorf("Issuer = %q, want %q", got, want)
	}
}

// openssl is the second opinion on each short name. An older one has no name
// for some of them and writes the number, and LibreSSL spells the jurisdiction
// ones out.
func TestEachShortNameIsTheOneOpenSSLGives(t *testing.T) {
	for _, a := range []struct {
		oid  asn1.ObjectIdentifier
		name string
	}{
		{oidUID, "UID"},
		{oidDC, "DC"},
		{oidEmail, "emailAddress"},
		{asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 2}, "unstructuredName"},
		{asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 8}, "unstructuredAddress"},
		{asn1.ObjectIdentifier{2, 5, 4, 4}, "SN"},
		{asn1.ObjectIdentifier{2, 5, 4, 12}, "title"},
		{asn1.ObjectIdentifier{2, 5, 4, 13}, "description"},
		{asn1.ObjectIdentifier{2, 5, 4, 15}, "businessCategory"},
		{asn1.ObjectIdentifier{2, 5, 4, 41}, "name"},
		{asn1.ObjectIdentifier{2, 5, 4, 42}, "GN"},
		{asn1.ObjectIdentifier{2, 5, 4, 43}, "initials"},
		{asn1.ObjectIdentifier{2, 5, 4, 44}, "generationQualifier"},
		{asn1.ObjectIdentifier{2, 5, 4, 46}, "dnQualifier"},
		{asn1.ObjectIdentifier{2, 5, 4, 65}, "pseudonym"},
		{asn1.ObjectIdentifier{2, 5, 4, 97}, "organizationIdentifier"},
		{asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 60, 2, 1, 1}, "jurisdictionL"},
		{asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 60, 2, 1, 2}, "jurisdictionST"},
		{asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 60, 2, 1, 3}, "jurisdictionC"},
	} {
		c := selfSigned(t, one(a.oid, "zz"))
		if got, want := Subject(c), a.name+"=zz"; got != want {
			t.Errorf("%s: Subject = %q, want %q", a.oid, got, want)
		}
		want, ok := opensslSubject(t, c)
		if !ok || strings.HasPrefix(want, a.oid.String()+"=") || strings.HasSuffix(want, "Name=zz") {
			continue
		}
		if got := Subject(c); got != want {
			t.Errorf("%s: Subject = %q, openssl writes %q", a.oid, got, want)
		}
	}
}

// A name holds whatever the maker of a certificate put in it. A comma in one
// must not read as the next attribute, nor a line break as the next row.
func TestAValueIsEscapedAsRFC4514Says(t *testing.T) {
	for _, c := range []struct {
		oid         asn1.ObjectIdentifier
		value, want string
	}{
		{oidCN, `a,b+c"d\e<f>g;h`, `CN=a\,b\+c\"d\\e\<f\>g\;h`},
		{oidDC, "a,DC=b", `DC=a\,DC=b`},
		{oidCN, "#first", `CN=\#first`},
		{oidCN, " both ", `CN=\ both\ `},
		{oidCN, "Z\u00fcrich", "CN=Z\u00fcrich"},
		{oidCN, "line\nbreak", `CN=line\0Abreak`},
		{oidUID, "tab\there", `UID=tab\09here`},
		{oidCN, "nul\x00here", `CN=nul\00here`},
		{oidCN, "del\x7f", `CN=del\7F`},
	} {
		cert := selfSigned(t, one(c.oid, c.value))
		if got := Subject(cert); got != c.want {
			t.Errorf("%q: Subject = %q, want %q", c.value, got, c.want)
		}
		if want, ok := opensslSubject(t, cert); ok && Subject(cert) != want {
			t.Errorf("%q: Subject = %q, openssl writes %q", c.value, Subject(cert), want)
		}
	}
	// openssl leaves a control character above ASCII as it is once it prints
	// UTF-8; RFC 4514 allows any octet to be written this way.
	if got, want := Subject(selfSigned(t, one(oidCN, "next\u0085line"))), `CN=next\C2\85line`; got != want {
		t.Errorf("Subject = %q, want %q", got, want)
	}
}

// signed is a certificate that says it is signed with the RSA identifier ending
// in last, which crypto/x509 will not write: one byte of SHA256-RSA's, both
// times it stands in the certificate.
func signed(t *testing.T, last byte) *x509.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "k"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	const sha256RSA = "\x2a\x86\x48\x86\xf7\x0d\x01\x01\x0b"
	other := append([]byte(sha256RSA[:len(sha256RSA)-1]), last)
	c, err := x509.ParseCertificate(bytes.ReplaceAll(der, []byte(sha256RSA), other))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestASignatureGoDoesNotKnowIsTheOneOpenSSLNames(t *testing.T) {
	for _, c := range []struct {
		last         byte
		name, theirs string
	}{
		{0x02, "MD2-RSA", "md2WithRSAEncryption"},
		{0x0e, "SHA224-RSA", "sha224WithRSAEncryption"},
		{0x0b, "SHA256-RSA", "sha256WithRSAEncryption"},
	} {
		cert := signed(t, c.last)
		if got := Signature(cert); got != c.name {
			t.Errorf("Signature = %q, want %q", got, c.name)
		}
		if text, ok := openssl(t, cert, "-text"); ok && !strings.Contains(text, c.theirs) {
			t.Errorf("%s: openssl does not call it %s", c.name, c.theirs)
		}
	}
}
