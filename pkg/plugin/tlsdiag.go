package plugin

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/view"
)

// CertNames lists the names cert is for, as a hostname check reads them —
// its DNS names and its IP addresses, never the subject's common name, which
// Go's verifier no longer reads — the first three and how many more. For a
// refusal of a certificate for its name (x509.HostnameError, whose
// Certificate this takes), which says what the certificate is for beside
// what it was checked for: the way on is one of those names, or a
// certificate that holds the other. "no name a check reads" for one with
// none, and "another name" for no certificate at all.
func CertNames(cert *x509.Certificate) string {
	if cert == nil {
		return "another name"
	}
	names := make([]string, 0, len(cert.DNSNames)+len(cert.IPAddresses))
	for _, name := range cert.DNSNames {
		names = append(names, ListedName(name))
	}
	for _, ip := range cert.IPAddresses {
		names = append(names, ip.String())
	}
	switch {
	case len(names) == 0:
		return "no name a check reads"
	case len(names) > 3:
		return strings.Join(names[:3], ", ") + fmt.Sprintf(" and %d more", len(names)-3)
	}
	return strings.Join(names, ", ")
}

// ForwardNameRefusal is the refusal for a certificate that was checked for
// the end of a forward the host opened — 127.0.0.1 — and is for the name the
// server answers as instead: the host's own address is not a name any
// certificate carries, so a call through a profile's forward to a server that
// verifies its name fails there, and the way on is the name the certificate
// is for.
//
// **Seven plugins worded this the same, each by hand.** Only the code, the
// input that names the server and what answers it differed (a server, a
// member, an instance), and a hint kept alike by hand in seven places is one
// that drifts: the way through is tls-server-name, which the profile holds
// beside its forward and which is checked as strictly as the host it
// replaces — never a mode that skips the name, which would accept any
// certificate its CA ever signed, and never the plaintext setting the forward
// has already switched off, which the host refuses beside it. A plugin passes
// its own code (pg.tls.forward), the address its call reached as the input
// holds it (Request.Reached words the rest), and what answers.
func ForwardNameRefusal(req Request, code, address, answerer string, hostErr x509.HostnameError) *view.Error {
	return view.Errorf(code, "the certificate behind %s is for %s, not for %s, where the forward ends",
		req.Reached(address), CertNames(hostErr.Certificate), hostErr.Host).
		WithHint("a forward always ends at 127.0.0.1, so the certificate is checked for the name the " + answerer +
			" answers as instead: " + req.Surface().SettingName("tls-server-name") + ", which the profile can " +
			"hold beside its forward, names it — one the certificate is for — and it is checked as strictly " +
			"as the host it replaces")
}

// TLSExpected reports whether err says a plain-HTTP request reached a
// server that speaks only TLS on that port: the request went out in the
// clear, and what came back was the server refusing it, which no change to
// the server cures — the call's own scheme does (an https:// address, a TLS
// setting, a profile's tunnel-tls through a forward).
//
// Read by the shapes it arrives in, whichever a driver passes on. A TLS server
// that does not speak HTTP answers with a TLS alert record, which Go's HTTP
// client reads as a "malformed HTTP response" quoting its first bytes, 0x15
// 0x03. One that does speak it answers 400 in words that are its front's and
// not the service's: those of Go's own TLS listener, which Vault and MinIO are
// built on, and of nginx and Apache, one or the other of which stands in front
// of most of the rest. Words, because none of it is typed by the time a driver
// hands it over: a plugin that reads the response itself hands the body of a 400
// in as the error's text, and of a 400 alone, since any page may quote them.
func TLSExpected(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return slices.ContainsFunc(tlsExpectedWords, func(said string) bool { return strings.Contains(text, said) })
}

// TLSUnexpected reports whether err says the opposite of TLSExpected: a TLS
// handshake was answered in the clear, by a server that has no TLS on that port.
//
// Typed on both ways it arrives. Go's HTTP client names a server that answered in
// HTTP (http.ErrSchemeMismatch), and its TLS the first bytes of any other
// (tls.RecordHeaderError). Those bytes are asked, since the same error is what a
// TLS server gets that sends a record of a version, or of a length, Go does not
// take, and that one does speak TLS: a TLS record opens on its type, 20 to 23.
func TLSUnexpected(err error) bool {
	if errors.Is(err, http.ErrSchemeMismatch) {
		return true
	}
	var record tls.RecordHeaderError
	return errors.As(err, &record) && (record.RecordHeader[0] < 20 || record.RecordHeader[0] > 23)
}

// tlsExpectedWords are what a call in the clear to a TLS port is answered with.
var tlsExpectedWords = []string{
	// How Go's HTTP client quotes a response that opens on a TLS alert record:
	// content type 21 and a major version of 3.
	"malformed HTTP response " + strings.TrimSuffix(strconv.Quote(string([]byte{0x15, 0x03})), `"`),
	// net/http's own answer.
	"Client sent an HTTP request to an HTTPS server",
	// nginx's page for its error 497, which it sends as a 400.
	"The plain HTTP request was sent to HTTPS port",
	// Apache's, from mod_ssl.
	"speaking plain HTTP to an SSL-enabled server port",
}
