// Package certname writes what a certificate is named by and signed with, for the
// built-ins that show one, which have to say the same of the same certificate.
package certname

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// attributeSET is one element of a distinguished name. The name of the type is
// what tells encoding/asn1 to read a SET.
type attributeSET []asn1.RawValue

// attributeNames are the attributes pkix.Name has no field for, by the short
// names that RFC 4514 and openssl give them. pkix writes each of them as its
// number.
var attributeNames = map[string]string{
	"0.9.2342.19200300.100.1.1":  "UID",
	"0.9.2342.19200300.100.1.25": "DC",
	"1.2.840.113549.1.9.1":       "emailAddress",
	"1.2.840.113549.1.9.2":       "unstructuredName",
	"1.2.840.113549.1.9.8":       "unstructuredAddress",
	"2.5.4.4":                    "SN",
	"2.5.4.12":                   "title",
	"2.5.4.13":                   "description",
	"2.5.4.15":                   "businessCategory",
	"2.5.4.41":                   "name",
	"2.5.4.42":                   "GN",
	"2.5.4.43":                   "initials",
	"2.5.4.44":                   "generationQualifier",
	"2.5.4.46":                   "dnQualifier",
	"2.5.4.65":                   "pseudonym",
	"2.5.4.97":                   "organizationIdentifier",
	"1.3.6.1.4.1.311.60.2.1.1":   "jurisdictionL",
	"1.3.6.1.4.1.311.60.2.1.2":   "jurisdictionST",
	"1.3.6.1.4.1.311.60.2.1.3":   "jurisdictionC",
}

// dn is a subject or an issuer as the certificate has it: every attribute, in
// the order of its encoding, which RFC 4514 writes last to first. pkix.Name
// prints itself from one field for each kind of attribute, so of two common
// names, which is what Active Directory gives a user, it keeps the last, and two
// organisational units come out as one element that has both.
//
// raw gives the elements and name their values: the parser reads the older string
// types of a private CA, which encoding/asn1 returns as bytes that are no text.
func dn(raw []byte, name pkix.Name) string {
	var sets []attributeSET
	if _, err := asn1.Unmarshal(raw, &sets); err != nil {
		return name.String()
	}
	var elements []string
	left := name.Names
	for _, set := range sets {
		if len(set) > len(left) {
			return name.String()
		}
		if len(set) == 0 {
			continue
		}
		attributes := make([]string, len(set))
		for i, a := range left[:len(set)] {
			attributes[i] = attribute(a)
		}
		elements = append(elements, strings.Join(attributes, "+"))
		left = left[len(set):]
	}
	slices.Reverse(elements)
	return strings.Join(elements, ",")
}

// attribute is one type=value of a distinguished name. The escaping is pkix's,
// asked of it by writing the value as a common name's.
func attribute(a pkix.AttributeTypeAndValue) string {
	kind, known := attributeNames[a.Type.String()]
	if !known {
		kind = strings.TrimSuffix(asPkix(a.Type, ""), "=")
	}
	value := strings.TrimPrefix(asPkix(asn1.ObjectIdentifier{2, 5, 4, 3}, fmt.Sprint(a.Value)), "CN=")
	return kind + "=" + OneLine(value)
}

// asPkix is one attribute as pkix writes it.
func asPkix(oid asn1.ObjectIdentifier, value string) string {
	return pkix.RDNSequence{{{Type: oid, Value: value}}}.String()
}

// OneLine writes each control character as its octets, \0A for a line break,
// which RFC 4514 requires of a NUL and allows of the rest. A name holds whatever
// the maker of a certificate put in it, and a line break in one would add rows
// of its own to what a person reads before trusting it. An error that quotes
// a name, as the check of macOS does, needs it as much.
//
// A name on its own, one of the SAN's or a common name in a tree, is what every
// list of a stranger's names writes: plugin.ListedName.
func OneLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsControl(r) {
			b.WriteRune(r)
			continue
		}
		for _, octet := range []byte(string(r)) {
			fmt.Fprintf(&b, `\%02X`, octet)
		}
	}
	return b.String()
}

// Subject is c's subject, written whole.
func Subject(c *x509.Certificate) string { return dn(c.RawSubject, c.Subject) }

// Issuer is c's issuer, written whole.
func Issuer(c *x509.Certificate) string { return dn(c.RawIssuer, c.Issuer) }

// OrEmpty says an empty distinguished name is empty. A certificate may carry
// no subject at all (its names are all in the SAN), and a row with nothing
// after its key reads as one that failed to print.
func OrEmpty(dn string) string {
	if dn == "" {
		return "(empty)"
	}
	return dn
}

// RSAPSS is the identifier of an RSA-PSS key and of its signatures.
var RSAPSS = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 10}

// kindNames are the kinds of key and of signature that crypto/x509 reads a
// certificate with and has no name for. It prints each of them as 0.
var kindNames = map[string]string{
	RSAPSS.String():         "RSA-PSS",
	"1.2.840.113549.1.1.2":  "MD2-RSA",
	"1.2.840.113549.1.1.14": "SHA224-RSA",
	"1.2.840.10045.4.3.1":   "ECDSA-SHA224",
	"1.3.101.110":           "X25519",
	"1.3.101.111":           "X448",
	"1.3.101.113":           "Ed448",
}

// Kind names an algorithm, or gives the identifier of one that has no name
// here, which is what a reader can look up.
func Kind(oid asn1.ObjectIdentifier) string {
	if name, ok := kindNames[oid.String()]; ok {
		return name
	}
	return oid.String()
}

// Signature is the algorithm the issuer signed a certificate with.
func Signature(c *x509.Certificate) string {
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
	return Kind(signed.Algorithm.Algorithm)
}
