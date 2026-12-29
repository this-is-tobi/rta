package cert

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"

	"github.com/this-is-tobi/rta/builtin/internal/certname"
)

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
	kind := certname.Kind(key.Algorithm.Algorithm)
	if key.Algorithm.Algorithm.Equal(certname.RSAPSS) {
		if k, err := x509.ParsePKCS1PublicKey(key.Bits.Bytes); err == nil {
			return fmt.Sprintf("%s %d", kind, k.N.BitLen())
		}
	}
	return kind
}
