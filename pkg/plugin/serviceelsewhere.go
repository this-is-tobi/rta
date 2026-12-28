package plugin

import (
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/this-is-tobi/rta/pkg/view"
)

// ElsewhereClient is the client a plugin asks a host with that no setting names:
// the storage a server keeps its logs in, a service the catalog of a cloud lists.
// For one call, as HTTPClient's is, and with the same timeouts, proxy and redirect
// policy.
//
// **None of the server's own settings go with it.** Held to the name in
// tls-server-name, or to a certificate the operator trusted for the server on first
// use, whoever answered at the other host with either would be sent what the call
// carries; and cert-file would tell that host who the operator is to the server.
// The host is checked as what it is, against this machine's own trust store, or
// against the CA in ca-file for a Service that reads it for every host
// (CAForEveryHost). An https:// proxy on the way there is checked the same way, and
// is not refused as HTTPClient refuses one: nothing here is the server's for that
// proxy to be shown or to be taken for.
//
// What the call carries is the plugin's to choose, and so is whether that host is
// asked in the clear. The plugin's credential goes there only when the plugin adds
// it, and a redirect takes it to no other host unless the plugin replaces
// CheckRedirect.
func (s Service) ElsewhereClient(req Request) (*http.Client, *view.Error) {
	if verr := s.overHTTP(); verr != nil {
		return nil, verr
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if s.CA == CAForEveryHost {
		roots, verr := CAPool(req, s.Namespace, "ca-file")
		if verr != nil {
			return nil, verr
		}
		cfg.RootCAs = roots
	}
	return &http.Client{Transport: s.unnamed().transport(cfg), CheckRedirect: s.Redirects.CheckRedirect}, nil
}

// ElsewhereRefusal words a call to a host no setting names that failed, for req's
// reader: under the codes Refusal has, and nil for a nil err alone, since there is
// no other word a plugin could add to a host it knows by its address only. A
// *view.Error comes back as it is, a proxy's own answer among them (HTTPClient).
//
// at is the address that was asked, read where err names none, as an answer cut
// short in its body does not. from is a clause that says where that address came
// from, and what changes it when something does: "the address comes from the cloud's
// catalog, which --region chooses from". It ends the hint of every failure worded
// here, since the reader has no setting to look at.
//
// **Never Refusal for such a host.** That one names the server's setting in every
// sentence, for a failure that is not the server's, and hands the host the
// certificate the other one presented, to be trusted as the server's: through a
// kube: forward that is done without asking anybody. This names no setting that
// holds an address and hands nothing over. It names the host that failed, the one
// a redirect led to among them, by its host and port and by nothing else: such an
// address is a signed one as often as not, and whoever holds it reads what it
// opens.
func (s Service) ElsewhereRefusal(req Request, at *url.URL, from string, err error) *view.Error {
	if err == nil {
		return nil
	}
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}
	verr := s.unnamed().refusedElsewhere(req, s.Product, originOf(at), err)
	clauses := []string{verr.Hint, from}
	if req.Tunnel() != TunnelNone {
		clauses = append(clauses, "the profile's forward leads to "+s.Product+" alone")
	}
	var hint []string
	for _, clause := range clauses {
		if clause = strings.TrimPrefix(clause, "; "); clause != "" {
			hint = append(hint, clause)
		}
	}
	return verr.WithHint(strings.Join(hint, "; "))
}

// unnamed is s for the words it shares with a refusal of its own server, which
// name the product as what the call was for: here that is a host with no name but
// its address, which the sentence has just said.
func (s Service) unnamed() Service {
	s.Product = "it"
	return s
}

// refusedElsewhere is what failed, short of where the address came from, for a call
// to a host at target that is not product. The questions are Refusal's, in its order
// and for its reasons.
func (s Service) refusedElsewhere(req Request, product string, target *url.URL, err error) *view.Error {
	var moved *RedirectRefusal
	if errors.As(err, &moved) {
		return view.Errorf(s.Namespace+".redirect.refused", "%s", moved.said(moved.From.Host)).WithHint(moved.because())
	}
	reason := err
	var failed *url.Error
	if errors.As(err, &failed) && failed.Err != nil {
		reason = failed.Err
		if last, perr := url.Parse(failed.URL); perr == nil && last.Host != "" {
			target = originOf(last)
		}
	}
	host, proxy := target.Host, proxyTo(target)
	if verr := s.misread(host, err); verr != nil {
		return verr
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		name := cmp.Or(dnsErr.Name, target.Hostname())
		return view.Errorf(s.Namespace+".host.unknown", "no address for %q", name).
			WithHint(req.Surface().DNSHint(name) + through(proxy, target))
	}
	ca := ""
	if s.CA == CAForEveryHost {
		ca = s.tlsSettings(req).ca
	}
	if verr := s.proxyVerdict(req, err, proxy, target, ca != ""); verr != nil {
		return verr
	}
	if verr := s.certificateElsewhere(req, product, target, ca, proxy, err); verr != nil {
		return verr
	}
	if clientAlert(err) != "" {
		if verr := s.proxyWants(host, proxy, target); verr != nil {
			return verr
		}
		return view.Errorf(s.Namespace+".tls.client.required", "%s %s", host, wants+none).
			WithHint("a client certificate says who you are to " + product + ", and is given to no other host")
	}
	var netErr net.Error
	late := errors.As(err, &netErr) && netErr.Timeout()
	switch {
	case AtProxy(err) && !late:
		return s.notTaken(err, proxy, target)
	case DialUnroutable(err):
		return view.Errorf(s.Namespace+".conn.unreachable", "%s cannot be reached from this machine: %v", host, dialReason(err)).
			WithHint("no route leads there from here: a VPN or tunnel it sits behind that is down looks exactly like this")
	case DialRefused(err):
		return view.Errorf(s.Namespace+".conn.refused", "nothing is listening on %s", host)
	case late:
		return s.timedOut(host, proxy, target)
	}
	return view.Errorf(s.Namespace+".conn.failed", "the call to %s failed: %v", host, reason).WithHint(through(proxy, target))
}

// certificateElsewhere is the refusal of the certificate a host that is not product
// presented, or nil when what failed is no verdict on one. ca is the CA it was
// checked against, "" for this machine's own trust store.
func (s Service) certificateElsewhere(req Request, product string, target *url.URL, ca string, proxy *url.URL, err error) *view.Error {
	sf, host := req.Surface(), target.Host
	var verifyErr *tls.CertificateVerificationError
	errors.As(err, &verifyErr)
	if verr := s.staleCA(req, ca, host, verifyErr); verr != nil {
		return verr
	}
	var hostErr x509.HostnameError
	unnamed := errors.As(err, &hostErr) && namesNoHost(hostErr.Certificate) ||
		ca == "" && verifyErr != nil && len(verifyErr.UnverifiedCertificates) > 0 && namesNoHost(verifyErr.UnverifiedCertificates[0])
	switch {
	case unnamed:
		return view.Errorf(s.Namespace+".tls.name", "%s presented a certificate that names no host", host).
			WithHint("a certificate with no subject alternative names verifies as no host at all: it is to be reissued with " +
				target.Hostname() + " among them")
	case CertUntrusted(err) && ca != "":
		setting := sf.SettingName("ca-file")
		// What is added there vouches for the server too, and for whoever else its
		// issuer signs for: the reader has to know the host, which a server names.
		hint := setting + " is what every host these calls go to is checked against, " + product + " among them: if this is a " +
			"host you know, export the CA its certificate is issued by now beside the others"
		if req.Temporary("ca-file") {
			hint = "every host these calls go to is checked against that CA, " + product + " among them, and " + setting +
				readPerCall + ": if this is a host you know, the CA its certificate is issued by belongs there beside the others"
		}
		return view.Errorf(s.Namespace+".tls.untrusted", "%s presented a certificate the CA in %s does not vouch for", host, setting).
			WithHint(hint).WithInput("ca-file")
	case CertUntrusted(err):
		hint := "if this is a host you know, the CA that issued its certificate belongs in this machine's own trust store, " +
			"which is what a host other than " + product + " is checked against"
		if s.CA == CAForEveryHost {
			hint = "a host behind an internal CA wants that CA rather than verification turned off: " + sf.CAHint("ca-file")
		}
		return view.Errorf(s.Namespace+".tls.untrusted", "%s presented a certificate nothing here trusts", host).
			WithHint(hint + inspected(proxy))
	case hostErr.Certificate != nil:
		return view.Errorf(s.Namespace+".tls.name", "the certificate behind %s is for %s, not for %s", host,
			CertNames(hostErr.Certificate), hostErr.Host).
			WithHint("it is to be reissued for that host too: " + sf.SettingName("tls-server-name") + " is the name of " +
				product + "'s certificate alone")
	case verifyErr != nil:
		return view.Errorf(s.Namespace+".tls.rejected", "%s presented a certificate that does not verify: %v", host, verifyErr.Err).
			WithHint(cmp.Or(CertPolicyHint(err), "a certificate is checked for its dates and the use it was issued for, as well "+
				"as for who issued it"))
	}
	return nil
}
