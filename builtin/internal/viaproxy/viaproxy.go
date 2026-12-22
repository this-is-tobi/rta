// Package viaproxy words a request that stopped at the proxy the environment
// names, for the built-ins that reach a host an input gives: http's and
// audit.web's. Their own hints answer for that host, and here it was never
// asked. plugin.Service words the same for a plugin, under its own codes.
package viaproxy

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/url"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Hint is the hint for err, which plugin.AtProxy says is the proxy's, on a
// request for target: which variable names the proxy, what stopped the request
// there when the host's own failure would read the same, and the ways on.
//
// The variable is the one of the request that failed, which net/http names, and
// not of target: audit.web follows a host from http:// to https://, and named
// by target, the proxy that failed was the other one, which had answered.
func Hint(sf plugin.Surface, target string, err error) string {
	var failed *url.Error
	if errors.As(err, &failed) {
		target = failed.URL
	}
	variable, host := "HTTPS_PROXY", "the host"
	if parsed, perr := url.Parse(target); perr == nil && parsed.Hostname() != "" {
		host = parsed.Hostname()
		if parsed.Scheme == "http" {
			variable = "HTTP_PROXY"
		}
	}
	hint := "the request got no further than the proxy " + variable + " names in the environment rta runs in"
	var unverified *tls.CertificateVerificationError
	var netErr net.Error
	switch {
	case errors.As(err, &unverified):
		hint += ": the certificate that did not pass is the proxy's"
		if policy := plugin.CertPolicyHint(err); policy != "" {
			hint += ", and " + policy
		} else if plugin.CertUntrusted(err) {
			hint += ", and the CA that issued it belongs in this machine's own trust store"
		}
		// Not for a plain request, which would cross to that proxy in the clear.
		if variable == "HTTPS_PROXY" {
			hint += "; an http:// proxy carries the request with its TLS still end to end"
		}
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		hint += "; " + sf.InputName("timeout") + " extends the deadline"
	}
	return hint + "; NO_PROXY naming " + host + " there as well sends it directly"
}
