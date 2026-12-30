// Package unanswered says what to do about a request over http or https that got no
// answer, for the built-ins that reach a host an input gives: http's, and what reads
// from a server that an input names. Which of them asked changes nothing of what stopped
// the request, so none of them has a wording of its own.
package unanswered

import (
	"crypto/tls"
	"errors"
	stdnet "net"
	"net/url"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/builtin/internal/viaproxy"
	"github.com/this-is-tobi/rta/internal/publicnet"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// LocalNetwork is the input that lets a call reach a service of one's own
// (publicnet.WithOwnNetwork). Local, because it widens what a request may reach, and only
// the person at the terminal may ask.
func LocalNetwork() plugin.Field {
	return plugin.Field{Name: "local-network", Type: plugin.Bool, Local: true,
		Help: "allow a loopback or private address — a service of your own; never offered to agents"}
}

// Hint is what to do about err, which a request for target ended with, and whether the
// address is what to change: the input that gave it holds a host that does not exist. A
// certificate Apple's verifier refused by a rule of its own gets that rule and its fix
// (plugin.CertPolicyHint): a ten-year certificate, the usual one for a lab, was "not
// standards compliant", and the reader was told to check the URL was reachable, which it
// was.
func Hint(sf plugin.Surface, target string, err error) (hint string, mistyped bool) {
	// Before every reader below, each of which answers for the host the URL
	// names: a certificate, a name and a refused port are the proxy's when the
	// request stopped there, and the host is not the one to ask about them.
	if hint := viaproxy.Hint(sf, target, err); hint != "" {
		return hint, false
	}
	if hint := plugin.CertPolicyHint(err); hint != "" {
		return hint, false
	}
	var host, name string
	if parsed, perr := url.Parse(target); perr == nil {
		host, name = parsed.Host, parsed.Hostname()
	}
	// The handshake got an answer, and the certificate in it did not pass: the
	// host is reachable and a longer deadline would change nothing. These clients
	// have no way round a certificate (it is the point of it), so the way
	// forward is to see what the server presented — a tool of this binary's own.
	//
	// Over MCP cert.chain reads a file under the roots and dials no host, so
	// the call it was pointed at answered cert.file.notfound for "<server
	// cwd>/host:8443": two calls spent and a refusal that read as a missing
	// file. There the chain is the operator's to read, and the tool an agent
	// may call, with a grant, is the probe, which names the certificate and
	// its end but not who signed it.
	var unverified *tls.CertificateVerificationError
	if errors.As(err, &unverified) {
		hint := "the server answered, but its certificate did not pass this machine's checks"
		if host != "" {
			chain := plugin.Arg{Name: "target", Value: host, Positional: true}
			if sf == plugin.SurfaceMCP {
				hint += " — " + plugin.AskOperator(strings.TrimPrefix(plugin.SurfaceCLI.Call("cert.chain", chain), "rta ")) +
					", which shows what it presented; " + sf.CapabilityWith("net.probe", "tls") +
					" names the certificate and when it ends, with a grant"
			} else {
				hint += " — `" + sf.Call("cert.chain", chain) + "` shows what it presented"
			}
		}
		return hint, false
	}
	// A name the resolver could not answer for sent nothing: a longer deadline
	// cannot make a mistyped host exist, and the tool that says whether the name
	// or the lookup failed is this binary's own.
	var dnsErr *stdnet.DNSError
	if errors.As(err, &dnsErr) {
		hint := "the name did not resolve, so nothing was sent"
		if name == "" {
			return hint, false
		}
		// The address is what to change only when the resolver answered that
		// its host does not exist, which is what a mistyped name gets. A
		// resolver that did not answer names none, since the address may be right
		// and the network is what failed; and nor does a name that is not the
		// address's, which the proxy the environment names can be, looked up on
		// the way to the host.
		return hint + " — `" + sf.Call("net.dns", plugin.Arg{Name: "name", Value: name, Positional: true}) +
			"` asks the resolver for it directly", dnsErr.IsNotFound && strings.EqualFold(dnsErr.Name, name)
	}
	reachable := "check the URL is reachable"
	if host != "" {
		reachable = "check " + host + " is reachable"
	}
	// The deadline is only what a request that ran out of time can change; a
	// refused or reset connection answered at once.
	if noanswer.Is(err) {
		return reachable + "; " + sf.InputName("timeout") + " extends the deadline", false
	}
	return reachable, false
}

// Blocked is the hint for a request err says the address guard stopped, and the input
// that would let it through where one would: local-network, or address, the input the host
// was written in, where another spelling of it would. ok is false when err is some other
// failure.
//
// Worded for who asked. An agent is told a grant does not move it, so it
// does not go asking for one; a person at the terminal was told the same
// about a grant nobody had issued, when what they need to know is that
// the guard holds for them too.
func Blocked(sf plugin.Surface, address string, err error) (hint, input string, ok bool) {
	var blocked *publicnet.Blocked
	if !errors.As(err, &blocked) {
		return "", "", false
	}
	if blocked.IP == nil {
		return "write the address as its four numbers, as in 192.0.2.10: one with fewer, with a leading zero or in " +
			"hexadecimal is an address here and can be another to a proxy", address, true
	}
	hint = "rta's http client connects only to public addresses — never loopback, private, " +
		"link-local, shared (100.64.0.0/10) or reserved ones, where cloud metadata endpoints live"
	// The box that would let the call through, where there is one, so a form
	// opens again on it: the switch that allows a loopback or private address.
	// None otherwise. The address is not mistyped — what its host is, is refused —
	// and an agent is never told of local-network, which is the operator's.
	switch {
	case sf == plugin.SurfaceMCP:
		return hint + " — and a grant naming this address does not change that", "", true
	case publicnet.Reason(blocked.IP, true) == "":
		// A loopback or private address is what a service of one's own is on,
		// which a person at the terminal may ask for by name.
		return hint + " — at the terminal too, unless you ask for it: " + sf.InputName("local-network") +
			" allows a loopback or private address, a service of your own, and never an address cloud " +
			"metadata lives at", "local-network", true
	default:
		return hint + " — at the terminal too, with no way round it: nothing of your own is at an address like that", "", true
	}
}
