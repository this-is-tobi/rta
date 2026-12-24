package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/tlstrust"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// presentedChain is one self-signed certificate for name, as a server
// presents it.
func presentedChain(t *testing.T, name string) [][]byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return [][]byte{der}
}

func capabilityOf(t *testing.T, id string) plugin.Capability {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no %s", id)
	return plugin.Capability{}
}

// run calls capability id with values, at a terminal answering with answer
// when it is given one.
func run(t *testing.T, id string, values map[string]any, dryRun bool, answer func(card string) bool) (view.View, error) {
	t.Helper()
	c := capabilityOf(t, id)
	req := plugin.ResolveRequest(c, plugin.Inputs{Caller: values}, dryRun, false).WithSurface(plugin.SurfaceCLI)
	if answer != nil {
		req = req.WithConfirmer(answer)
	}
	return c.Run(context.Background(), req)
}

// Trusting, listing and forgetting a server's certificate are a person's
// alone: none is a tool an agent is offered.
func TestTrustIsNeverATool(t *testing.T) {
	for _, id := range []string{"cert.trust", "cert.trusted", "cert.forget"} {
		if c := capabilityOf(t, id); !c.HumanOnly {
			t.Errorf("%s is offered over MCP", id)
		}
	}
}

// A certificate waiting is trusted once the person has read it and said yes,
// its SHA-256 whole on the card they read; a no trusts nothing and ends as a
// declined prompt does; and with nothing waiting, nothing is pretended.
func TestACertificateIsTrustedOnceSomebodyHasReadIt(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if _, verr := run(t, "cert.trust", nil, false, nil); codeOf(verr) != "core.trust.none" {
		t.Errorf("with nothing waiting: %+v", verr)
	}
	presented := presentedChain(t, "vault.internal")
	if _, _, verr := tlstrust.Record("vault", "vault.internal:8200", "prod", presented, false); verr != nil {
		t.Fatal(verr)
	}
	var shown string
	_, verr := run(t, "cert.trust", map[string]any{"server": "vault.internal:8200"}, false,
		func(card string) bool { shown = card; return false })
	if codeOf(verr) != "core.confirm.required" {
		t.Errorf("a no: %+v", verr)
	}
	for _, want := range []string{"vault.internal:8200 presented to vault through profile prod", "CN=vault.internal (self-signed)",
		tlstrust.Fingerprint(presented), "Trust it for vault's calls to vault.internal:8200?"} {
		if !strings.Contains(shown, want) {
			t.Errorf("the card does not say %q:\n%s", want, shown)
		}
	}
	if trusted, _ := tlstrust.Trusted("vault", "vault.internal:8200"); trusted != nil {
		t.Fatal("a no trusted it")
	}
	v, verr := run(t, "cert.trust", map[string]any{"server": "vault.internal:8200"}, false, func(string) bool { return true })
	if verr != nil {
		t.Fatal(verr)
	}
	if table, ok := v.(view.Table); !ok || len(table.Rows) != 1 || table.Rows[0][2] != "yes" {
		t.Errorf("a yes: %+v", v)
	}
	if trusted, _ := tlstrust.Trusted("vault", "vault.internal:8200"); tlstrust.Fingerprint(trusted) != tlstrust.Fingerprint(presented) {
		t.Error("a yes trusted nothing")
	}
}

// Named, a server's certificate is trusted where nobody can be asked: typing
// its name is the word. Unnamed, every one waiting is not a thing a script may
// trust, and a dry run shows each and trusts none.
func TestEveryCertificateWaitingIsTrustedOnlyAtATerminal(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	for _, server := range []string{"a.internal:443", "b.internal:443"} {
		if _, _, verr := tlstrust.Record("vault", server, "", presentedChain(t, server), false); verr != nil {
			t.Fatal(verr)
		}
	}
	if _, verr := run(t, "cert.trust", nil, false, nil); codeOf(verr) != "core.trust.unnamed" {
		t.Errorf("every one, with nobody to ask: %+v", verr)
	}
	v, verr := run(t, "cert.trust", nil, true, nil)
	if text, ok := v.(view.Text); verr != nil || !ok || strings.Count(text.Body, "would trust") != 2 {
		t.Errorf("a dry run: %+v, %+v", v, verr)
	}
	if trusted, _ := tlstrust.Trusted("vault", "a.internal:443"); trusted != nil {
		t.Error("a dry run trusted a certificate")
	}
	if _, verr := run(t, "cert.trust", map[string]any{"server": "a.internal:443"}, false, nil); verr != nil {
		t.Errorf("one named, with nobody to ask: %+v", verr)
	}
	if trusted, _ := tlstrust.Trusted("vault", "a.internal:443"); trusted == nil {
		t.Error("the one named was not trusted")
	}
}

// A certificate other than the one trusted is shown beside the one it would
// replace, and listed as changed, with what to do about it.
func TestAChangedCertificateIsShownBesideTheOneItReplaces(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	server := "kube:lab/vault/svc/vault:8200"
	first, second := presentedChain(t, "vault"), presentedChain(t, "vault")
	if _, _, verr := tlstrust.Record("vault", server, "lab", first, true); verr != nil {
		t.Fatal(verr)
	}
	if _, _, verr := tlstrust.Record("vault", server, "lab", second, true); verr != nil {
		t.Fatal(verr)
	}
	v, verr := run(t, "cert.trusted", nil, false, nil)
	table, ok := v.(view.Table)
	if verr != nil || !ok || len(table.Rows) != 2 || table.Rows[0][2] != "WARN changed" || len(table.Warnings) != 1 ||
		!strings.Contains(table.Warnings[0].Hint, "rta cert trust "+server) {
		t.Fatalf("the list: %+v, %+v", v, verr)
	}
	// Each certificate on a row of its own, by the whole of its digest: the one that
	// waits was on the list nowhere, and `t` on the one row trusted it.
	if table.Rows[1][1] != server || table.Rows[1][2] != "WARN waiting" ||
		table.Value(0, 5) != tlstrust.Fingerprint(first) || table.Value(1, 5) != tlstrust.Fingerprint(second) {
		t.Errorf("the two certificates are listed as %q, %q", table.Rows, table.Values)
	}
	var shown string
	if _, verr := run(t, "cert.trust", map[string]any{"server": server}, false,
		func(card string) bool { shown = card; return true }); verr != nil {
		t.Fatal(verr)
	}
	if !strings.Contains(shown, "in place of the one trusted") || !strings.Contains(shown, "as it arrived through a forward") ||
		!strings.Contains(shown, tlstrust.Fingerprint(first)) || !strings.Contains(shown, tlstrust.Fingerprint(second)) {
		t.Errorf("the card:\n%s", shown)
	}
	v, _ = run(t, "cert.trusted", nil, false, nil)
	if table := v.(view.Table); len(table.Rows) != 1 || table.Rows[0][2] != "OK trusted" || !strings.Contains(table.Rows[0][4], "on your word") {
		t.Errorf("listed after it was trusted: %+v", table.Rows)
	}
}

// A digest is the certificate somebody looked at, or was told of: what waits is trusted
// when it is that one, in any spelling a tool prints one in, and refused when it is not.
func TestADigestTrustsThatCertificateAndNoOther(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	const server = "vault.internal:8200"
	first, second := presentedChain(t, "vault"), presentedChain(t, "vault")
	if _, _, verr := tlstrust.Record("vault", server, "lab", first, true); verr != nil {
		t.Fatal(verr)
	}
	if _, _, verr := tlstrust.Record("vault", server, "lab", second, true); verr != nil {
		t.Fatal(verr)
	}
	waits := tlstrust.Fingerprint(second)
	trust := func(digest string, dryRun bool) error {
		_, err := run(t, "cert.trust", map[string]any{"server": server, "sha256": digest}, dryRun, nil)
		return err
	}
	other := tlstrust.Fingerprint(presentedChain(t, "vault"))
	for _, tc := range []struct{ name, digest, code, says string }{
		{"the one trusted before", tlstrust.Fingerprint(first), "core.trust.other", "already trusted"},
		{"one it never presented", other, "core.trust.other", waits},
		{"the start of it", waits[:16], "core.trust.digest", "64"},
		{"no digest", strings.Repeat("z", 64), "core.trust.digest", "64"},
	} {
		for _, dryRun := range []bool{true, false} {
			err := trust(tc.digest, dryRun)
			if code, input := refusedInput(t, "cert.trust", err); code != tc.code || input != "sha256" {
				t.Errorf("%s: %s on %q, want %s on sha256", tc.name, code, input, tc.code)
			}
			if said := view.AsError(err, "test"); !strings.Contains(said.Message+" "+said.Hint, tc.says) {
				t.Errorf("%s says %q, want %q in it", tc.name, said.Message+" "+said.Hint, tc.says)
			}
		}
	}
	if trusted, _ := tlstrust.Trusted("vault", server); tlstrust.Fingerprint(trusted) != tlstrust.Fingerprint(first) {
		t.Fatal("a digest that was refused trusted something")
	}
	// As each tool the help names prints one, and nothing else: a spelling no tool prints
	// is a digest somebody changed on the way.
	var pairs []string
	for i := 0; i < len(waits); i += 2 {
		pairs = append(pairs, strings.ToUpper(waits[i:i+2]))
	}
	colons := strings.Join(pairs, ":")
	for _, spelled := range []string{waits, strings.ToUpper(waits), colons, strings.ToLower(colons),
		"sha256 Fingerprint=" + colons, "SHA256 Fingerprint=" + colons + "\n",
		"SHA2-256(cert.der)= " + waits, "SHA256(cert.der)= " + waits, "SHA2-256(a)= b.der)= " + waits} {
		if err := trust(spelled, true); err != nil {
			t.Errorf("%q is refused: %v", spelled, err)
		}
	}
	for _, spelled := range []string{"SHA256:" + waits, "SHA256: " + waits, "sha256 " + waits, "SHA2-256(cert.der)=" + waits,
		"(stdin)= " + waits, colons[:5] + strings.ReplaceAll(colons[5:], ":", ""), "sha256 Fingerprint=" + waits + "00",
		"MD5(cert.der)= " + waits, waits + " " + waits} {
		if code, input := refusedInput(t, "cert.trust", trust(spelled, true)); code != "core.trust.digest" || input != "sha256" {
			t.Errorf("%q: %s on %q, want core.trust.digest on sha256", spelled, code, input)
		}
	}
	if err := trust("sha256 Fingerprint="+colons, false); err != nil {
		t.Fatalf("as openssl prints it: %v", err)
	}
	if trusted, _ := tlstrust.Trusted("vault", server); tlstrust.Fingerprint(trusted) != waits {
		t.Error("the certificate named is not the one trusted")
	}
}

// A digest given empty names no certificate, and was taken for none given: `--sha256 ""`
// trusted whatever waited, with no terminal to show it on.
func TestAnEmptyDigestIsRefused(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	const server = "vault.internal:8200"
	if _, _, verr := tlstrust.Record("vault", server, "", presentedChain(t, "vault"), false); verr != nil {
		t.Fatal(verr)
	}
	for _, digest := range []any{"", "   ", "\t\n"} {
		for _, dryRun := range []bool{true, false} {
			_, err := run(t, "cert.trust", map[string]any{"server": server, "sha256": digest}, dryRun, nil)
			if code, input := refusedInput(t, "cert.trust", err); code != "core.trust.digest" || input != "sha256" {
				t.Errorf("%q: %s on %q, want core.trust.digest on sha256", digest, code, input)
			}
			if said := view.AsError(err, "test"); !strings.Contains(said.Message, "--sha256") {
				t.Errorf("%q is refused as %q, which does not name the input", digest, said.Message)
			}
		}
	}
	if trusted, _ := tlstrust.Trusted("vault", server); trusted != nil {
		t.Error("an empty digest trusted what waited")
	}
	// And whatever waits: what is wrong is the input.
	if _, err := run(t, "cert.trust", map[string]any{"server": "elsewhere:443", "sha256": ""}, false, nil); codeOf(err) != "core.trust.digest" {
		t.Errorf("an empty digest for a server nothing waits for is refused as %s", codeOf(err))
	}
}

// Forgetting takes back what was remembered, and forgetting what is not is
// said to be nothing.
func TestForgettingAServerIsSaidAsDone(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if _, _, verr := tlstrust.Record("vault", "vault.internal:8200", "", presentedChain(t, "vault"), true); verr != nil {
		t.Fatal(verr)
	}
	if v, verr := run(t, "cert.forget", map[string]any{"server": "vault.internal:8200"}, true, nil); verr != nil ||
		!strings.Contains(v.(view.Text).Body, "would forget") {
		t.Errorf("a dry run: %+v, %+v", v, verr)
	}
	if _, verr := run(t, "cert.forget", map[string]any{"server": "vault.internal:8200"}, false, nil); verr != nil {
		t.Fatal(verr)
	}
	if trusted, _ := tlstrust.Trusted("vault", "vault.internal:8200"); trusted != nil {
		t.Error("forgotten and still trusted")
	}
	if _, verr := run(t, "cert.forget", map[string]any{"server": "vault.internal:8200"}, false, nil); codeOf(verr) != "core.trust.none" {
		t.Errorf("forgetting it again: %v", verr)
	}
}
