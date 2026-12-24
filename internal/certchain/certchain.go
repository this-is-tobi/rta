// Package certchain says which of the certificates a server sent its own certificate
// vouches for, for the two that ask: the store that keeps what a server presented until
// somebody trusts it (internal/tlstrust), and the check a connection makes against what was
// trusted (pkg/plugin).
package certchain

import "crypto/x509"

// Vouched is certs' first, a server's own certificate, and each of the others whose key
// signed it: what the first one's digest stands for, and all it stands for.
//
// **The digest a person compares is the server's certificate's alone, and that certificate
// is public.** Anybody on the path can send it beside certificates of their own, without
// its key: the handshake fails, and what was sent is what is kept for the operator. A CA of
// theirs kept with it would be trusted with the digest, the right one, and from then on
// vouch for every certificate it signs as the server's renewal, so the credential would go
// to whoever made it.
//
// Not the issuer's issuer, either. A signature proves which key made it and nothing of the
// certificate that key came in: one made in the issuer's name, around the issuer's own
// public key, signed the server's certificate as surely as the real one, and whoever made
// it signed it with a CA of theirs. Only the issuer's key is proven, so only what that key
// signs is the server's renewal, and a server moved to another issuer under the same root is
// one to look at again. For the same reason, all a certificate kept beside the first says but
// its key, its dates and constraints included, is the word of whoever sent it.
func Vouched(certs []*x509.Certificate) []*x509.Certificate {
	if len(certs) == 0 {
		return nil
	}
	own, vouched := certs[0], certs[:1:1]
	for _, c := range certs[1:] {
		if !c.Equal(own) && own.CheckSignatureFrom(c) == nil {
			vouched = append(vouched, c)
		}
	}
	return vouched
}

// Parse is chain, DER, up to the first that is no certificate: what comes after one that
// cannot be read has nothing to be compared with.
func Parse(chain [][]byte) []*x509.Certificate {
	certs := make([]*x509.Certificate, 0, len(chain))
	for _, der := range chain {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			break
		}
		certs = append(certs, c)
	}
	return certs
}
