// Package viaproxy words a request that stopped at the proxy the environment
// names, for the built-ins that reach a host an input gives: http's and
// audit.web's. Their own hints answer for that host, and here it was never
// asked. plugin.Service words the same for a plugin, under its own codes.
package viaproxy

import (
	"crypto/tls"
	"errors"
	"net/url"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Hint is the hint for err on a request for target, and "" where err is not about
// the proxy: which variable names it, what stopped the request there when the host's
// own failure would read the same, and the ways on. For one that is not written as a
// proxy, and that nothing asked, it is how one is written.
//
// The variable is the one of the request that failed, which net/http names, and
// not of target: audit.web follows a host from http:// to https://, and named
// by target, the proxy that failed was the other one, which had answered.
func Hint(sf plugin.Surface, target string, err error) string {
	if !plugin.AtProxy(err) {
		return proxyenv.Hint(err, "")
	}
	var failed *url.Error
	if errors.As(err, &failed) {
		target = failed.URL
	}
	at, host := &url.URL{Scheme: "https"}, "the host"
	if parsed, perr := url.Parse(target); perr == nil && parsed.Hostname() != "" {
		at, host = parsed, parsed.Hostname()
	}
	variable := proxyenv.Variable(at)
	hint := "the request got no further than the proxy " + variable + " names in the environment rta runs in"
	var unverified *tls.CertificateVerificationError
	switch {
	case errors.As(err, &unverified):
		hint += ": the certificate that did not pass is the proxy's"
		if policy := plugin.CertPolicyHint(err); policy != "" {
			hint += ", and " + policy
		} else if plugin.CertUntrusted(err) {
			hint += ", and the CA that issued it belongs in this machine's own trust store"
		}
		// Not for a plain request, which would cross to that proxy in the clear.
		if at.Scheme == "https" {
			hint += "; an http:// proxy carries the request with its TLS still end to end"
		}
	case noanswer.Is(err):
		hint += "; " + sf.InputName("timeout") + " extends the deadline"
	}
	return hint + "; NO_PROXY naming " + host + " there as well sends it directly"
}
