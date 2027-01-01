package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/x509check"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// drawn is a chain as cert.chain draws it, `leaf(inter(root))`, and the detail
// of each root by its name.
func drawn(t *testing.T, target string) (string, map[string]string, []view.Error) {
	t.Helper()
	v, err := runChain(context.Background(), req(map[string]any{"target": target}))
	if err != nil {
		t.Fatal(err)
	}
	var draw func(nodes []view.Node) string
	draw = func(nodes []view.Node) string {
		var out []string
		for _, n := range nodes {
			one := n.Label
			if len(n.Children) > 0 {
				one += "(" + draw(n.Children) + ")"
			}
			out = append(out, one)
		}
		return strings.Join(out, " ")
	}
	tree := v.(view.Tree)
	details := map[string]string{}
	for _, n := range tree.Roots {
		details[n.Label] = n.Detail
	}
	return draw(tree.Roots), details, tree.Warnings
}

// printed is the names cert.pem prints for include, in order.
func printed(t *testing.T, target, which string) (string, []view.Error, error) {
	t.Helper()
	v, err := runPEM(context.Background(), req(map[string]any{"target": target, "include": which}))
	if err != nil {
		return "", nil, err
	}
	var names []string
	for _, c := range parsePEM(t, v.(view.Text).Body) {
		names = append(names, nameOf(c))
	}
	return strings.Join(names, " "), v.(view.Text).Warnings, nil
}

func inspected(t *testing.T, target string) (string, []view.Error) {
	t.Helper()
	v, err := runInspect(context.Background(), req(map[string]any{"target": target}))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	return pairValue(kv, "subject"), kv.Warnings
}

// A bundle is written root first as often as leaf first. `--include leaf` printed
// the root of such a file, and `--include issuers` put the leaf in the trust
// bundle.
func TestTheLeafIsFoundWhicheverOrderTheFileIsIn(t *testing.T) {
	chain, _ := chainOf(t, 80*day, 90*day, 100*day)
	l, i, r := chain[0], chain[1], chain[2]
	for _, order := range [][]*x509.Certificate{
		{l, i, r}, {l, r, i}, {i, l, r}, {i, r, l}, {r, l, i}, {r, i, l},
	} {
		file := bundleFile(t, order)
		in := nameOf(order[0]) + " " + nameOf(order[1]) + " " + nameOf(order[2])
		tree, _, warnings := drawn(t, file)
		if tree != "leaf(inter(root))" || len(warnings) > 0 {
			t.Errorf("%s: drawn as %s, warnings %v", in, tree, warnings)
		}
		if got, warnings, err := printed(t, file, "leaf"); got != "leaf" || len(warnings) > 0 || err != nil {
			t.Errorf("%s: the leaf is %q, warnings %v, %v", in, got, warnings, err)
		}
		if got, warnings, err := printed(t, file, "issuers"); got != "inter root" || len(warnings) > 0 || err != nil {
			t.Errorf("%s: the issuers are %q, warnings %v, %v", in, got, warnings, err)
		}
		// What arrived is printed as it arrived.
		if got, _, _ := printed(t, file, "chain"); got != in {
			t.Errorf("%s: the chain is printed as %q", in, got)
		}
		if got, _ := inspected(t, file); got != "CN=leaf" {
			t.Errorf("%s: inspect shows %s", in, got)
		}
		row := expiryRows(t, req(map[string]any{"targets": []string{file}}).WithSurface(plugin.SurfaceCLI))[0]
		if row[3] != "ok" {
			t.Errorf("%s: expiry grades it %q, want the leaf, which ends first", in, row[3])
		}
	}
}

// The verdict beside the leaf's dates is on the leaf's chain, and not on the
// certificate the file begins with. An expired leaf is where the two differ, on a
// system that says so of a chain it does not trust.
func TestTheChainIsVerifiedFromTheLeaf(t *testing.T) {
	chain, _ := chainOf(t, -time.Minute, 90*day, 100*day)
	v, err := runInspect(context.Background(), req(map[string]any{
		"target": bundleFile(t, []*x509.Certificate{chain[2], chain[1], chain[0]})}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pairValue(v.(view.KeyValue), "chain"), chainVerdict(x509check.Chain(chain, "")); got != want {
		t.Errorf("chain = %q, want what the leaf's own is, %q", got, want)
	}
}

// A certificate from before basic constraints does not say that it is a CA. It is
// one by having issued another.
func TestARootThatDoesNotSayItIsACAIsNotTheLeaf(t *testing.T) {
	key := newKey(t)
	root := made(t, &x509.Certificate{Subject: pkix.Name{CommonName: "old root"}}, nil, key, nil)
	leaf := made(t, &x509.Certificate{Subject: pkix.Name{CommonName: "host"}}, root, newKey(t), key)
	if tree, _, warnings := drawn(t, bundleFile(t, []*x509.Certificate{root, leaf})); tree != "host(old root)" || len(warnings) > 0 {
		t.Errorf("drawn as %s, warnings %v", tree, warnings)
	}
}

// What issued none of the others was drawn as the issuer of whatever stood before
// it, and went into the trust bundle, where it vouches for all its key signs.
func TestAnUnrelatedCertificateIsSaidToBe(t *testing.T) {
	chain, _ := chainOf(t, 80*day, 90*day, 100*day)
	stray, _ := issued(t, "stray", 100*day, nil, nil)
	for _, order := range [][]*x509.Certificate{
		{chain[0], chain[1], chain[2], stray}, {stray, chain[0], chain[1], chain[2]}, {chain[0], stray, chain[1], chain[2]},
	} {
		file := bundleFile(t, order)
		tree, details, _ := drawn(t, file)
		if tree != "leaf(inter(root)) stray" {
			t.Errorf("drawn as %s", tree)
		}
		if !strings.Contains(details["stray"], "unrelated") || strings.Contains(details["leaf"], "unrelated") {
			t.Errorf("details: %v", details)
		}
		got, warnings, err := printed(t, file, "issuers")
		if got != "inter root" || err != nil {
			t.Errorf("the issuers are %q, %v", got, err)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "unrelated") || !strings.HasSuffix(warnings[0].Message, ": stray") {
			t.Errorf("what was left out is not said: %v", warnings)
		}
	}
	// A certificate that signed itself issued none of the others by that.
	own := made(t, &x509.Certificate{Subject: pkix.Name{CommonName: "own"}}, nil, newKey(t), nil)
	if tree, _, warnings := drawn(t, bundleFile(t, []*x509.Certificate{stray, own})); tree != "own stray" || len(warnings) > 0 {
		t.Errorf("a self-signed leaf is drawn as %s, warnings %v", tree, warnings)
	}
	// Beside the leaf alone, it is no issuer to print.
	_, _, err := printed(t, bundleFile(t, []*x509.Certificate{chain[0], stray}), "issuers")
	if code := codeOf(err); code != "cert.chain.unrelated" {
		t.Errorf("issuers of a leaf beside a stray certificate: %v, want cert.chain.unrelated", err)
	}
}

// A lab's CA made again has the name of the first and another key, and a chain
// through it looks whole and does not verify.
func TestACAOfTheSameNameAndAnotherKeyIsNotTheIssuer(t *testing.T) {
	first, key := issued(t, "lab", 100*day, nil, nil)
	again, _ := issued(t, "lab", 100*day, nil, nil)
	leaf, _ := issued(t, "leaf", 80*day, first, key)
	tree, details, _ := drawn(t, bundleFile(t, []*x509.Certificate{leaf, again}))
	if tree != "leaf lab" || !strings.Contains(details["lab"], "unrelated") {
		t.Errorf("drawn as %s, %v", tree, details)
	}
	if got, _, err := printed(t, bundleFile(t, []*x509.Certificate{leaf, again, first}), "issuers"); err != nil || got != "lab" {
		t.Errorf("the issuers are %q, %v, want the one that signed it", got, err)
	}
}

// A signature of a kind that cannot be checked here says nothing against the
// issuer that is named.
func TestASignatureThatCannotBeCheckedLeavesTheName(t *testing.T) {
	ca, key := issued(t, "lab", 100*day, nil, nil)
	leaf, _ := issued(t, "leaf", 80*day, ca, key)
	const ecdsaSHA256, ecdsaSHA224 = "\x2a\x86\x48\xce\x3d\x04\x03\x02", "\x2a\x86\x48\xce\x3d\x04\x03\x01"
	other := reparsed(t, leaf.Raw, [2]string{ecdsaSHA256, ecdsaSHA224})
	if tree, _, warnings := drawn(t, bundleFile(t, []*x509.Certificate{ca, other})); tree != "leaf(lab)" || len(warnings) > 0 {
		t.Errorf("drawn as %s, warnings %v", tree, warnings)
	}
}

// Nor does one that a key of endless length would have to check, whose time is its
// author's to choose.
func TestASignatureIsNotCheckedWithAnEndlessKey(t *testing.T) {
	ca, key := issued(t, "lab", 100*day, nil, nil)
	leaf, _ := issued(t, "leaf", 80*day, ca, key)
	modulus := new(big.Int).Lsh(big.NewInt(1), 1<<15)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "lab"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(100 * day), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &rsa.PublicKey{N: modulus.SetBit(modulus, 0, 1), E: 65537}, key)
	if err != nil {
		t.Fatal(err)
	}
	endless, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	if tree, _, warnings := drawn(t, bundleFile(t, []*x509.Certificate{endless, leaf})); tree != "leaf(lab)" || len(warnings) > 0 {
		t.Errorf("drawn as %s, warnings %v, want the name alone gone by", tree, warnings)
	}
}

// Nothing is claimed where the certificates do not tell: they are taken as they
// came, and the answer says that this is what was done.
func TestAFileThatDoesNotTellItsLeafKeepsItsOrder(t *testing.T) {
	root, rootKey := issued(t, "root", 100*day, nil, nil)
	inter, _ := issued(t, "inter", 90*day, root, rootKey)
	a := made(t, &x509.Certificate{Subject: pkix.Name{CommonName: "host-a"}}, root, newKey(t), rootKey)
	b := made(t, &x509.Certificate{Subject: pkix.Name{CommonName: "host-b"}}, root, newKey(t), rootKey)
	for _, c := range []struct {
		certs               []*x509.Certificate
		tree, first, others string
	}{
		{[]*x509.Certificate{inter, root}, "inter(root)", "inter", "root"},
		{[]*x509.Certificate{root, inter}, "root inter", "root", "inter"},
		{[]*x509.Certificate{b, a, root}, "host-b(root) host-a", "host-b", "host-a root"},
	} {
		file := bundleFile(t, c.certs)
		untold := func(what string, warnings []view.Error) {
			t.Helper()
			if len(warnings) != 1 || warnings[0].Code != "cert.order.untold" {
				t.Errorf("%s: %s has the warnings %v, want one that the leaf cannot be told", c.tree, what, warnings)
			}
		}
		tree, details, warnings := drawn(t, file)
		if tree != c.tree {
			t.Errorf("drawn as %s, want %s", tree, c.tree)
		}
		untold("chain", warnings)
		for name, detail := range details {
			if strings.Contains(detail, "unrelated") {
				t.Errorf("%s: %s is called unrelated in a file that does not tell: %s", c.tree, name, detail)
			}
		}
		got, warnings := inspected(t, file)
		if got != "CN="+c.first {
			t.Errorf("%s: inspect shows %s", c.tree, got)
		}
		untold("inspect", warnings)
		for which, want := range map[string]string{"leaf": c.first, "issuers": c.others} {
			got, warnings, err := printed(t, file, which)
			if got != want || err != nil {
				t.Errorf("%s: %s is %q, %v, want %q", c.tree, which, got, err, want)
			}
			untold(which, warnings)
		}
	}
	// One certificate is the leaf, whatever it says it may do.
	if _, warnings := inspected(t, bundleFile(t, []*x509.Certificate{root})); len(warnings) > 0 {
		t.Errorf("a file of one certificate has the warnings %v", warnings)
	}
}

// What a host sends first is its own certificate. One made in a hurry is
// self-signed and marked as a CA, and what is beside it does not make it less the
// host's.
func TestTheFirstCertificateAHostSendsIsItsOwn(t *testing.T) {
	own, key := issued(t, "server", 100*day, nil, nil)
	other := made(t, &x509.Certificate{Subject: pkix.Name{CommonName: "another host"}}, nil, newKey(t), nil)
	addr := serveChain(t, []*x509.Certificate{own, other}, key)
	tree, details, warnings := drawn(t, addr)
	if tree != "server another host" || len(warnings) > 0 || !strings.Contains(details["another host"], "unrelated") {
		t.Errorf("drawn as %s, %v, warnings %v", tree, details, warnings)
	}
	if got, warnings, err := printed(t, addr, "leaf"); got != "server" || len(warnings) > 0 || err != nil {
		t.Errorf("the leaf is %q, warnings %v, %v", got, warnings, err)
	}
	if got, _ := inspected(t, addr); got != "CN=server" {
		t.Errorf("inspect shows %s", got)
	}
}

// A leaf pasted into its own bundle twice was drawn as its own issuer, and is
// worth seeing: some servers refuse the chain for it.
func TestASecondCopyIsNeitherAnIssuerNorUnrelated(t *testing.T) {
	chain, _ := chainOf(t, 80*day, 90*day, 100*day)
	file := bundleFile(t, []*x509.Certificate{chain[0], chain[0], chain[1]})
	tree, details, warnings := drawn(t, file)
	if tree != "leaf(inter) leaf" || !strings.HasSuffix(details["leaf"], "a second copy of one above") || len(warnings) > 0 {
		t.Errorf("drawn as %s, %v, warnings %v", tree, details, warnings)
	}
	if got, warnings, err := printed(t, file, "issuers"); got != "inter" || len(warnings) > 0 || err != nil {
		t.Errorf("the issuers are %q, warnings %v, %v", got, warnings, err)
	}
	_, _, err := printed(t, bundleFile(t, []*x509.Certificate{chain[0], chain[0]}), "issuers")
	if code := codeOf(err); code != "cert.chain.leafonly" {
		t.Errorf("issuers of a leaf held twice: %v, want cert.chain.leafonly", err)
	}
}

// A CA moving to a new root is there twice, under a root of its own and
// cross-signed by the old one, and a client may take either way up.
func TestACrossSignedCAIsAnIssuerBothWays(t *testing.T) {
	old, oldKey := issued(t, "old root", 100*day, nil, nil)
	caKey := newKey(t)
	ca := func() *x509.Certificate {
		return &x509.Certificate{Subject: pkix.Name{CommonName: "new root"}, IsCA: true, BasicConstraintsValid: true,
			KeyUsage: x509.KeyUsageCertSign}
	}
	own, cross := made(t, ca(), nil, caKey, nil), made(t, ca(), old, caKey, oldKey)
	leaf := made(t, &x509.Certificate{Subject: pkix.Name{CommonName: "host"}}, own, newKey(t), caKey)
	file := bundleFile(t, []*x509.Certificate{leaf, own, cross, old})
	if tree, _, warnings := drawn(t, file); tree != "host(new root new root(old root))" || len(warnings) > 0 {
		t.Errorf("drawn as %s, warnings %v", tree, warnings)
	}
	if got, _, err := printed(t, file, "issuers"); got != "new root new root old root" || err != nil {
		t.Errorf("the issuers are %q, %v", got, err)
	}
}

// Each certificate that carries the issuer's name costs a signature to tell from
// it, at whatever key size the file's author chose, so an order checks so many
// and then says that it cannot tell.
func TestTheSignaturesAnOrderChecksAreBounded(t *testing.T) {
	inter, key := issued(t, "inter", 90*day, nil, nil)
	leaf, _ := issued(t, "leaf", 80*day, inter, key)
	certs := []*x509.Certificate{leaf}
	for range maxSignatures {
		c, _ := issued(t, "inter", 90*day, nil, nil)
		certs = append(certs, c)
	}
	file := bundleFile(t, append(certs, inter))
	tree, details, warnings := drawn(t, file)
	if !strings.HasPrefix(tree, "leaf inter") || len(warnings) != 1 || warnings[0].Code != "cert.order.untold" {
		t.Errorf("drawn as %.40s, warnings %v", tree, warnings)
	}
	if strings.Contains(details["inter"], "unrelated") {
		t.Errorf("a certificate nobody checked is called unrelated: %s", details["inter"])
	}
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// made is tmpl as a certificate of key, signed by parent's, or by key itself with
// no parent.
func made(t *testing.T, tmpl, parent *x509.Certificate, key, parentKey *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<30))
	if err != nil {
		t.Fatal(err)
	}
	tmpl.SerialNumber, tmpl.NotBefore, tmpl.NotAfter = serial, time.Now().Add(-time.Hour), time.Now().Add(80*day)
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
