package cert

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
)

// attributeSET is one element of a distinguished name. The name of the type is
// what tells encoding/asn1 to read a SET.
type attributeSET []asn1.RawValue

// dnOf is a subject or an issuer as the certificate has it: every attribute, in
// the order of its encoding, which RFC 4514 writes last to first. pkix.Name
// prints itself from one field for each kind of attribute, so of two common
// names, which is what Active Directory gives a user, it keeps the last, and two
// organisational units come out as one element that has both.
//
// raw gives the elements and name their values: the parser reads the older string
// types of a private CA, which encoding/asn1 returns as bytes that are no text.
func dnOf(raw []byte, name pkix.Name) string {
	var sets []attributeSET
	if _, err := asn1.Unmarshal(raw, &sets); err != nil {
		return name.String()
	}
	var dn pkix.RDNSequence
	left := name.Names
	for _, set := range sets {
		if len(set) > len(left) {
			return name.String()
		}
		if len(set) > 0 {
			dn = append(dn, left[:len(set)])
			left = left[len(set):]
		}
	}
	return dn.String()
}

func subjectOf(c *x509.Certificate) string { return dnOf(c.RawSubject, c.Subject) }

func issuerOf(c *x509.Certificate) string { return dnOf(c.RawIssuer, c.Issuer) }

var oidRSAPSS = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 10}

// kindNames are the kinds of key and of signature that crypto/x509 reads a
// certificate with and has no name for. It prints each of them as 0.
var kindNames = map[string]string{
	oidRSAPSS.String():      "RSA-PSS",
	"1.2.840.113549.1.1.2":  "MD2-RSA",
	"1.2.840.113549.1.1.14": "SHA224-RSA",
	"1.2.840.10045.4.3.1":   "ECDSA-SHA224",
	"1.3.101.110":           "X25519",
	"1.3.101.111":           "X448",
	"1.3.101.113":           "Ed448",
}

// kindOf names an algorithm, or gives the identifier of one that has no name
// here, which is what a reader can look up.
func kindOf(oid asn1.ObjectIdentifier) string {
	if name, ok := kindNames[oid.String()]; ok {
		return name
	}
	return oid.String()
}

// signatureOf is the algorithm the issuer signed a certificate with.
func signatureOf(c *x509.Certificate) string {
	if c.SignatureAlgorithm != x509.UnknownSignatureAlgorithm {
		return c.SignatureAlgorithm.String()
	}
	var signed struct {
		TBS       asn1.RawValue
		Algorithm pkix.AlgorithmIdentifier
		Signature asn1.BitString
	}
	if _, err := asn1.Unmarshal(c.Raw, &signed); err != nil {
		return "unknown"
	}
	return kindOf(signed.Algorithm.Algorithm)
}

// unparsedKeyOf is publicKeyOf for a key that crypto/x509 does not parse. An
// RSA-PSS key is an RSA key that its certificate keeps to one use, so it has a
// size to tell as well.
func unparsedKeyOf(c *x509.Certificate) string {
	var key struct {
		Algorithm pkix.AlgorithmIdentifier
		Bits      asn1.BitString
	}
	if _, err := asn1.Unmarshal(c.RawSubjectPublicKeyInfo, &key); err != nil {
		return "unknown"
	}
	kind := kindOf(key.Algorithm.Algorithm)
	if key.Algorithm.Algorithm.Equal(oidRSAPSS) {
		if k, err := x509.ParsePKCS1PublicKey(key.Bits.Bytes); err == nil {
			return fmt.Sprintf("%s %d", kind, k.N.BitLen())
		}
	}
	return kind
}
