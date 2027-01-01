package cert

import (
	"bytes"
	"crypto/x509"
	"errors"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/x509check"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// link is one certificate of a chain and those that issued it: one of them as a
// rule, and two where a CA is there under a root of its own and cross-signed by
// another.
type link struct {
	cert    *x509.Certificate
	issuers []*link
	// again marks a second copy of a certificate that is already in the order.
	again bool
}

// order is what a list of certificates turns out to be. Each root of it is a
// certificate that issued none before it, over what issued it; the first is the
// leaf's.
type order struct {
	roots []*link
	// told is false where the certificates do not say which is the leaf. The
	// first of the list then stands in for it, and nothing may be claimed about
	// the others.
	told bool
}

// maxSignatures is how many signatures one order checks. A chain needs one for
// each of its certificates, and a file of thousands that all carry one name asks
// for the square of them, each as slow as the key its author chose. x509.Verify
// stops a chain at the same number.
const maxSignatures = 100

// orderOf reads the order of a chain from its certificates and not from their
// places. first says that the first is the leaf whatever it holds, which is so
// of what a host presents: the one it sends first is its own (RFC 8446, 4.4.2),
// and a server on a self-signed certificate marked as a CA is an ordinary one.
//
// **A file promises no order.** Bundles are written root first as often as leaf
// first, and one that was had its root printed as the leaf, `--include issuers`
// writing the leaf into the trust bundle, and each certificate drawn as the
// issuer of the one before it whether it had issued it or not.
func orderOf(certs []*x509.Certificate, first bool) order {
	var distinct []*x509.Certificate
	var o order
	seen := map[string]bool{}
	for _, c := range certs {
		if !seen[string(c.Raw)] {
			seen[string(c.Raw)] = true
			distinct = append(distinct, c)
		}
	}
	leaf := distinct[0]
	o.told = true
	if !first && len(distinct) > 1 {
		leaf, o.told = leafAmong(distinct)
	}

	bySubject := map[string][]*x509.Certificate{}
	for _, c := range distinct {
		bySubject[string(c.RawSubject)] = append(bySubject[string(c.RawSubject)], c)
	}
	placed := map[*x509.Certificate]bool{}
	signatures := maxSignatures
	climb := func(c *x509.Certificate) *link {
		root := &link{cert: c}
		placed[c] = true
		for queue := []*link{root}; len(queue) > 0; queue = queue[1:] {
			of := queue[0]
			for _, by := range bySubject[string(of.cert.RawIssuer)] {
				if placed[by] {
					continue
				}
				if signatures == 0 {
					return root
				}
				signatures--
				if signedBy(of.cert, by) {
					placed[by] = true
					issuer := &link{cert: by}
					of.issuers = append(of.issuers, issuer)
					queue = append(queue, issuer)
				}
			}
		}
		return root
	}
	o.roots = append(o.roots, climb(leaf))
	// What is left out of the leaf's chain because nothing more was checked is
	// not known to be out of it.
	o.told = o.told && signatures > 0
	drawn := map[string]bool{}
	for _, c := range certs {
		switch {
		case drawn[string(c.Raw)]:
			o.roots = append(o.roots, &link{cert: c, again: true})
		case !placed[c]:
			o.roots = append(o.roots, climb(c))
		}
		drawn[string(c.Raw)] = true
	}
	return o
}

// leafAmong finds the leaf of a file: the one certificate that is not a CA's and
// that no other names as its issuer. A certificate from before basic constraints
// says nothing of being a CA, and is one by what it issued. When none is left, or
// several are, the file does not tell, and the first is returned with false.
func leafAmong(certs []*x509.Certificate) (*x509.Certificate, bool) {
	issues := map[string]bool{}
	for _, c := range certs {
		if !bytes.Equal(c.RawIssuer, c.RawSubject) {
			issues[string(c.RawIssuer)] = true
		}
	}
	var leaf *x509.Certificate
	for _, c := range certs {
		if c.BasicConstraintsValid && c.IsCA || issues[string(c.RawSubject)] {
			continue
		}
		if leaf != nil {
			return certs[0], false
		}
		leaf = c
	}
	if leaf == nil {
		return certs[0], false
	}
	return leaf, true
}

// signedBy reports whether by, which has the name c gives its issuer, is the
// certificate whose key signed c. The name alone is not enough: a lab's CA made
// again under the same name is the usual reason a chain that looks whole does not
// verify. A signature Go does not check, for its age or its kind, leaves the
// name as all there is to go by, and so does a key too long to check one with.
func signedBy(c, by *x509.Certificate) bool {
	if !x509check.Checkable(by) {
		return true
	}
	err := by.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature)
	var old x509.InsecureAlgorithmError
	return err == nil || errors.Is(err, x509.ErrUnsupportedAlgorithm) || errors.As(err, &old)
}

// leaf is the certificate the others are there for.
func (o order) leaf() *x509.Certificate { return o.roots[0].cert }

// issuers is every certificate above the leaf, nearest first.
func (o order) issuers() []*x509.Certificate {
	var out []*x509.Certificate
	for queue := o.roots[0].issuers; len(queue) > 0; queue = queue[1:] {
		out = append(out, queue[0].cert)
		queue = append(queue, queue[0].issuers...)
	}
	return out
}

// unrelated is every certificate that is not in the leaf's chain, in the order
// they came.
func (o order) unrelated() []*x509.Certificate {
	var out []*x509.Certificate
	for _, r := range o.roots[1:] {
		if !r.again {
			out = append(out, r.cert)
		}
		for queue := r.issuers; len(queue) > 0; queue = queue[1:] {
			out = append(out, queue[0].cert)
			queue = append(queue, queue[0].issuers...)
		}
	}
	return out
}

// fromLeaf is every certificate once with the leaf in front, for what reads a
// list the way a host presents one.
func (o order) fromLeaf() []*x509.Certificate {
	return append(append([]*x509.Certificate{o.leaf()}, o.issuers()...), o.unrelated()...)
}

// untold is the warning beside an answer that goes by the order the certificates
// came in because they do not say which is the leaf, and nil where they do.
// Beside a whole answer: nothing is left out of it.
func (o order) untold() []view.Error {
	if o.told {
		return nil
	}
	return []view.Error{{Code: "cert.order.untold", Advisory: true,
		Message: "which of these certificates is the leaf cannot be told from them, so they are taken in the order they came",
		Hint: "a leaf is the one certificate that is not a CA's and that issued none of the others; " +
			"a bundle of CAs has none, and a file of several hosts' certificates has more than one"}}
}

// someNames is up to three certificates by name, and how many more there are.
func someNames(certs []*x509.Certificate) string {
	const most = 3
	names := make([]string, 0, most)
	for _, c := range certs[:min(most, len(certs))] {
		names = append(names, format.Clip(nameOf(c), 80))
	}
	out := strings.Join(names, ", ")
	if more := len(certs) - most; more > 0 {
		out += " and " + strconv.Itoa(more) + " more"
	}
	return out
}
