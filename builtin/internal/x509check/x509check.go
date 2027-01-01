// Package x509check holds the certificate judgements the cert and audit
// built-ins both make, because they were each making them separately.
// cert.verify and audit.verifyChain were the same x509 routine with
// different sentinel strings, and the expiry window was 15 days in the audit
// against `cert expiry`'s default of 30 — so the same certificate, 20 days
// from expiry, came back "ok" from `rta audit web` and "WARN <30d" from
// `rta cert expiry`, on the same host, in the same minute. One
// implementation and one default, read by both.
package x509check

import (
	"bytes"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/certname"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// DefaultWarnWithin is how close to expiry a certificate has to be before
// saying so is useful. Thirty days is the window a person can act inside: an
// ACME client renews at 30 days out, so a certificate still inside the
// window has had its automation run and visibly not work, which is the
// finding worth reporting.
const DefaultWarnWithin = 30 * 24 * time.Hour

// Chain reports why the presented chain does not validate for host, or ""
// when it does. certs is leaf-first, the order a TLS peer chain arrives in.
//
// An empty host verifies the signature path alone. That is the PEM-file
// case, not laxness: a certificate sitting on disk has no name it was served
// under, and deriving one from the file's path would fail every one of them
// for a reason that has nothing to do with the certificate.
func Chain(certs []*x509.Certificate, host string) string {
	// DNSName is left empty rather than skipped for the host == "" case:
	// x509.Verify only checks the hostname when DNSName is non-empty, so the
	// two spellings are the same check.
	if err := verify(certs, x509.VerifyOptions{DNSName: host}); err != nil {
		return invalid(certs, err)
	}
	return ""
}

// errNone is a chain with nothing in it, which must not read as one that validates.
var errNone = errors.New("no certificate presented")

// maxRSABits is the longest RSA key a signature is checked with: OpenSSL's own
// ceiling, so none that a real verifier takes is lost. crypto/rsa sets none, and a
// check costs the square of the length, which is as long as the author of a file
// made it: a key of a million bits holds a processor for half a minute.
const maxRSABits = 16384

// Checkable says whether a signature may be checked with the key of c.
func Checkable(c *x509.Certificate) bool {
	key, ok := c.PublicKey.(*rsa.PublicKey)
	return !ok || key.N.BitLen() <= maxRSABits
}

// verify checks the first of certs by opts, with the others as what may stand
// between it and a root.
func verify(certs []*x509.Certificate, opts x509.VerifyOptions) error {
	// < 1 and not == 0: gosec's slice bounds check (G602) follows the tests'
	// nil and empty chains in here, and it reads a minimum length from an
	// inequality but nothing from the other branch of an equality, so == 0
	// would have it report certs[0] and certs[1:] below as out of range.
	if len(certs) < 1 {
		return errNone
	}
	opts.Intermediates = x509.NewCertPool()
	for _, c := range certs[1:] {
		if Checkable(c) {
			opts.Intermediates.AddCert(c)
		}
	}
	_, err := certs[0].Verify(opts)
	return err
}

// invalid is the reason Chain gives for a chain the system refused, with the
// fix beside it where the refusal is one of Apple's own rules the
// certificate breaks (plugin.CertPolicyHint): a ten-year self-signed
// certificate, the usual one for a lab or a cluster, was "not standards
// compliant" and nothing more. Verify's error is handed over as a handshake
// carries it, since the hint reads the certificate the server sent.
func invalid(certs []*x509.Certificate, err error) string {
	reason := "INVALID: " + certname.OneLine(err.Error())
	sent := &tls.CertificateVerificationError{UnverifiedCertificates: certs, Err: err}
	if hint := plugin.CertPolicyHint(sent); hint != "" {
		reason += " — " + hint
	}
	return reason
}

// Graded is the certificates of a presented chain, leaf first, that a client may refuse the
// host for. A self-signed certificate past the leaf is a root the host sent along: whether it
// is trusted is the client's store and its end is the store's to manage, so it does not grade
// the host (a self-signed leaf still does: it is the target).
func Graded(chain []*x509.Certificate) []*x509.Certificate {
	var graded []*x509.Certificate
	for i, c := range chain {
		if i == 0 || !bytes.Equal(c.RawIssuer, c.RawSubject) {
			graded = append(graded, c)
		}
	}
	return graded
}

// EndsFirst is the certificate of a presented chain, leaf first, that ends first of those the
// host is graded by, nil for an empty one. An intermediate two days from its end takes the
// host down as surely as its own certificate.
func EndsFirst(chain []*x509.Certificate) *x509.Certificate {
	var first *x509.Certificate
	for _, c := range Graded(chain) {
		if first == nil || c.NotAfter.Before(first.NotAfter) {
			first = c
		}
	}
	return first
}

// Expiring reports whether notAfter falls inside the last stretch within of a
// certificate's life. An already-expired certificate is the louder finding
// and both callers test for that first, so this reports true for one rather
// than pretending it is a third state nobody asked about.
func Expiring(notAfter time.Time, within time.Duration) bool {
	return time.Until(notAfter) < within
}
