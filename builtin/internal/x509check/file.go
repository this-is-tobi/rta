package x509check

import (
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/this-is-tobi/rta/builtin/internal/certname"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// publicAuthorities is the list of public certificate authorities macOS ships as a
// file, beside the keychain its own verifier reads.
const publicAuthorities = "/etc/ssl/cert.pem"

// judgedByList says that File goes by publicAuthorities here. Linux needs none of
// it: the roots are files there and Go's own verifier reads them, asking nobody.
const judgedByList = runtime.GOOS == "darwin"

// File reports what Chain does, of certificates that were read from a file nobody
// at this machine chose, and with nothing asked of the network.
//
// **macOS's verifier completes a chain by itself.** It fetches the issuer from the
// address the certificate names, which is whatever the author of the file wrote: a
// read would be a request to a host and a port of somebody else's choosing, and its
// time would tell an open one from a closed one. Given roots of its own, Go verifies
// without that verifier. What it cannot know is who else this machine trusts, a
// company's authority in the keychain, nor what an intermediate the file leaves out
// is, so a chain that ends nowhere is UNKNOWN here and never INVALID.
func File(certs []*x509.Certificate) string {
	if !judgedByList {
		return Chain(certs, "")
	}
	return against(publicAuthorities, certs)
}

// against is File on a list of authorities, in PEM.
func against(list string, certs []*x509.Certificate) string {
	data, err := os.ReadFile(list)
	if err != nil {
		return "UNKNOWN: the list of public authorities a file is checked against could not be read: " +
			certname.OneLine(err.Error())
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(data)
	err = verify(certs, x509.VerifyOptions{Roots: roots})
	var unknown x509.UnknownAuthorityError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &unknown):
		return fmt.Sprintf("UNKNOWN: no public authority of %s signed it, by the certificates of this file (%s). "+
			"One that only this machine trusts, or an intermediate the file leaves out, reads the same: "+
			plugin.AskOperator("cert inspect")+" on it, which has the system judge", list, certname.OneLine(err.Error()))
	}
	return invalid(certs, err)
}
