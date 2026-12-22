package grant

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// reqTUI is req through the TUI's masked form — the surface that may carry
// the passphrase as a value, since the CLI refuses it on argv.
func reqTUI(values map[string]any) plugin.Request {
	return plugin.NewRequest(values, false, true).WithSurface(plugin.SurfaceTUI)
}

// guardCap fetches one of the plugin's declared capabilities, so the flow
// under test is the declared one — field list included — and not a bare
// handler the declaration could drift from.
func guardCap(t *testing.T, id string) plugin.Capability {
	t.Helper()
	for _, c := range Plugin(catalog, builtIn, noneRefused).Capabilities {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no capability %q", id)
	return plugin.Capability{}
}

func guardOn(t *testing.T, pass string) {
	t.Helper()
	old := guard.ScryptWorkFactor
	guard.ScryptWorkFactor = 10
	t.Cleanup(func() { guard.ScryptWorkFactor = old })
	if _, err := guardCap(t, "grant.guard.on").Run(context.Background(),
		reqTUI(map[string]any{"passphrase": pass})); err != nil {
		t.Fatal(err)
	}
}

// The guard is only as strong as the passphrase its key is wrapped under, and
// the wrapped key sits in a file that can be copied, so a passphrase this short
// is refused at the moment it is chosen, with the reason, and the guard stays
// off: nothing was cleared and nothing was written.
func TestGuardOnRefusesAShortPassphrase(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	_, err := guardCap(t, "grant.guard.on").Run(context.Background(),
		reqTUI(map[string]any{"passphrase": "short"}))
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "core.guard.passphrase.short" {
		t.Fatalf("err = %v, want core.guard.passphrase.short", err)
	}
	if !strings.Contains(verr.Message, "5 characters") || !strings.Contains(verr.Message, "at least 8") {
		t.Errorf("message = %q, want the length and the floor", verr.Message)
	}
	if guard.Enabled() {
		t.Error("the guard was enabled under a passphrase that was refused")
	}
}

func code(t *testing.T, err error) string {
	t.Helper()
	verr, ok := err.(*view.Error)
	if !ok {
		t.Fatalf("want a view.Error, got %T: %v", err, err)
	}
	return verr.Code
}

// **The whole feature in one test.** With the guard on, `grant allow` without
// the passphrase is refused — in this harness there is no terminal to prompt
// at, which is exactly what an agent's shell looks like — and with it, the
// grant issues signed and loads.
func TestGuardOnGatesGrantAllow(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	allow := guardCap(t, "grant.allow")

	_, err := allow.Run(context.Background(),
		req(map[string]any{"target": "kv.get", "ttl": "15m"}))
	if err == nil {
		t.Fatal("the guard let an allow through with no passphrase")
	}
	if got := code(t, err); got != "core.guard.passphrase.required" {
		t.Fatalf("code = %s, want core.guard.passphrase.required", got)
	}
	if grants, _ := core.Load(); len(grants) != 0 {
		t.Fatalf("%d grants stored after a refusal", len(grants))
	}

	if _, err := allow.Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	grants, verr := core.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(grants) != 1 || grants[0].Sig == "" {
		t.Fatalf("loaded %+v, want one signed grant", grants)
	}
}

// A wrong passphrase is refused by the unlock, not by a failed signature
// three layers down — the operator is told the actual problem.
func TestAWrongPassphraseIsNamedAsSuch(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	_, err := guardCap(t, "grant.allow").Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "wrong horse"}))
	if err == nil {
		t.Fatal("a wrong passphrase issued a grant")
	}
	if got := code(t, err); got != "core.guard.passphrase" {
		t.Fatalf("code = %s, want core.guard.passphrase", got)
	}
}

// A dry run mints nothing, so it must not demand the secret — it is how the
// TUI previews the grant before anyone commits — and it says the guard will
// ask, so the prompt that follows is never a surprise.
func TestADryRunNeedsNoPassphraseAndSaysTheGuardWill(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	c := guardCap(t, "grant.allow")
	v, err := c.Run(context.Background(), plugin.NewRequest(
		map[string]any{"target": "kv.get", "ttl": "15m"}, true, true).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	if !strings.Contains(body, "passphrase") {
		t.Fatalf("the preview does not warn about the prompt: %q", body)
	}
}

// Renewing extends authority, so it costs the passphrase exactly as issuing
// does — and the extended grant re-verifies, or loadAll would refuse the
// whole file as forged on the read after the renewal.
func TestRenewUnderTheGuardCostsThePassphraseAndResigns(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	allow, renew := guardCap(t, "grant.allow"), guardCap(t, "grant.renew")
	if _, err := allow.Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	before, _ := core.Load()

	if _, err := renew.Run(context.Background(), req(map[string]any{"ttl": "1h"})); err == nil {
		t.Fatal("a renewal extended authority with no passphrase")
	}
	if _, err := renew.Run(context.Background(),
		reqTUI(map[string]any{"ttl": "1h", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	after, verr := core.Load()
	if verr != nil {
		t.Fatalf("the renewed file does not verify: %v", verr)
	}
	if len(after) != 1 || !after[0].Expires.After(before[0].Expires) {
		t.Fatalf("renewal did not extend: before %v, after %+v", before[0].Expires, after)
	}
}

// Revoking stays passphrase-free: taking authority away is the fail-safe
// direction, and an incident is the wrong moment to demand a secret.
func TestRevokeNeedsNoPassphrase(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	if _, err := guardCap(t, "grant.allow").Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	if _, err := guardCap(t, "grant.revoke").Run(context.Background(),
		req(map[string]any{"all": true})); err != nil {
		t.Fatal(err)
	}
	if grants, _ := core.Load(); len(grants) != 0 {
		t.Fatalf("%d grants survived a revoke", len(grants))
	}
}

// The way off costs what turning it on promised; a wrong passphrase costs
// nothing, especially not the grants.
func TestGuardOffProvesThePassphraseAndClears(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	if _, err := guardCap(t, "grant.allow").Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	off := guardCap(t, "grant.guard.off")

	if _, err := off.Run(context.Background(),
		reqTUI(map[string]any{"passphrase": "wrong horse"})); err == nil {
		t.Fatal("the guard came off without its passphrase")
	}
	if grants, _ := core.Load(); len(grants) != 1 {
		t.Fatal("a refused disable touched the grants")
	}

	if _, err := off.Run(context.Background(),
		reqTUI(map[string]any{"passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	if guard.Enabled() {
		t.Fatal("still enabled after a proven disable")
	}
	if grants, verr := core.Load(); verr != nil || len(grants) != 0 {
		t.Fatalf("after disable: %d grants, err %v", len(grants), verr)
	}
}

// A grant signed while the guard comes off is refused once it is off, not
// stored beside a guard that is gone. Clearing the grants and removing the
// guard were two writes under two locks, and a passphrase-signed issuance
// between them landed a row every later read refused as orphaned.
func TestAGrantSignedWhileTheGuardComesOffIsRefusedNotOrphaned(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	allow, off := guardCap(t, "grant.allow"), guardCap(t, "grant.guard.off")
	signed := reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})
	if _, err := allow.Run(context.Background(), signed); err != nil {
		t.Fatal(err)
	}

	let := holdTransition(t)
	disabled := make(chan error, 1)
	go func() {
		_, err := off.Run(context.Background(), reqTUI(map[string]any{"passphrase": "correct horse"}))
		disabled <- err
	}()
	waitCleared(t, disabled)

	issued := make(chan error, 1)
	go func() {
		_, err := allow.Run(context.Background(), signed)
		issued <- err
	}()
	answer := pending(issued)
	let()
	if err := <-disabled; err != nil {
		t.Fatalf("the guard did not come off: %v", err)
	}

	if err := answer(); err == nil {
		t.Error("a guard-signed grant was stored as the guard came off")
	} else if got := code(t, err); got != "core.grant.guard.off" {
		t.Errorf("the issuance was refused with %s, want core.grant.guard.off", got)
	}
	if _, verr := core.Load(); verr != nil {
		t.Fatalf("the grants do not read back after the guard came off: %v", verr)
	}
}

// Enabling clears what was issued without a passphrase — blessing it
// wholesale would launder exactly what the guard exists to pin.
func TestEnablingClearsPreGuardGrants(t *testing.T) {
	setup(t)
	if _, err := guardCap(t, "grant.allow").Run(context.Background(),
		req(map[string]any{"target": "kv.get", "ttl": "15m"})); err != nil {
		t.Fatal(err)
	}
	guardOn(t, "correct horse")
	if grants, verr := core.Load(); verr != nil || len(grants) != 0 {
		t.Fatalf("after enable: %d grants, err %v", len(grants), verr)
	}
}

// The flag is the one channel that leaks — argv is readable by every process
// and lands in shell history — so the CLI refuses it outright rather than
// warning about it. The TUI's masked field, exercised by every other test
// here, is the surface that may carry the value.
func TestThePassphraseFlagIsRefusedOnTheCLI(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	_, err := guardCap(t, "grant.allow").Run(context.Background(),
		req(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"}))
	if err == nil {
		t.Fatal("a passphrase on argv was accepted")
	}
	if got := code(t, err); got != "core.guard.passphrase.argv" {
		t.Fatalf("code = %s, want core.guard.passphrase.argv", got)
	}
	if grants, _ := core.Load(); len(grants) != 0 {
		t.Fatal("the refused flag still issued a grant")
	}
}

// `guard status` used to say "off" and offer to enable it when the guard's
// own file was gone and signed grants remained — the one state every
// issuing and listing path already refuses as orphaned.
func TestGuardStatusSaysOrphanedWhenTheGuardFileIsGone(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	if _, err := guardCap(t, "grant.allow").Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(guard.Path()); err != nil {
		t.Fatal(err)
	}
	v, err := guardCap(t, "grant.guard.status").Run(context.Background(), req(nil))
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprint(v)
	if !strings.Contains(body, "ORPHANED") || strings.Contains(body, "off —") {
		t.Fatalf("guard status hides the orphaned state: %s", body)
	}
}

// A target the team forbids is refused before the passphrase is asked for,
// not after it was typed.
func TestTheCeilingIsCheckedBeforeThePassphrase(t *testing.T) {
	setup(t)
	withPolicy(t, "never: [kv.get]\n")
	guardOn(t, "correct horse")
	// No passphrase supplied: with the ceiling checked first, the refusal
	// is the policy's; it used to be the missing passphrase.
	_, err := guardCap(t, "grant.allow").Run(context.Background(),
		req(map[string]any{"target": "kv.get", "ttl": "15m"}))
	if err == nil {
		t.Fatal("a forbidden target was allowed")
	}
	if c := code(t, err); c == "core.guard.passphrase.required" {
		t.Fatalf("the passphrase was asked for before the policy said no: %s", c)
	}
}

// The detail page leads with the guard's state, and the roster under it said
// it again: `rta grant list --detail` drew the guard line twice on a
// terminal, once as the page's first section and once in the empty roster's
// sentence — twice as well when the guard was orphaned, where the roster was
// the line itself. The compact list has no guard section, and keeps the line
// in its sentence.
func TestTheGuardIsStatedOnceOnTheList(t *testing.T) {
	setup(t)
	drawn := func(values map[string]any) string {
		t.Helper()
		var b bytes.Buffer
		if err := cli.Render(&b, run(t, listH, values), cli.Options{Format: cli.Markdown}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for name, values := range map[string]map[string]any{"detail": {"detail": true}, "compact": nil} {
		if out := drawn(values); strings.Count(out, "guard  off") != 1 || !strings.Contains(out, "No grant is standing") {
			t.Errorf("%s list states the guard %d times:\n%s", name, strings.Count(out, "guard  off"), out)
		}
	}

	guardOn(t, "correct horse")
	if _, err := guardCap(t, "grant.allow").Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(guard.Path()); err != nil {
		t.Fatal(err)
	}
	// The detail page's guard section says it in its own words; the compact
	// list has no such section, and says it as its table's warning.
	if out := drawn(map[string]any{"detail": true}); strings.Count(out, "ORPHANED") != 1 ||
		strings.Contains(out, "core.grant.guard.orphaned") {
		t.Errorf("detail list states the orphaned guard %d times, and as a warning too:\n%s",
			strings.Count(out, "ORPHANED"), out)
	}
	if out := drawn(nil); strings.Count(out, "core.grant.guard.orphaned") != 1 ||
		strings.Contains(out, "ORPHANED") {
		t.Errorf("compact list states the orphaned guard %d times, and as a guard line too:\n%s",
			strings.Count(out, "core.grant.guard.orphaned"), out)
	}
}

// The compact list with the guard orphaned is the grants table like every
// other state of it, and carries the tamper sign as a coded warning.
//
// It answered a text view holding the guard line, so `-o json | jq '.rows[]'`
// met a view with no rows in the one state somebody most needs to script a
// check for, and -o csv wrote the line as a cell under a "text" header, with
// nothing on the notes channel a reader of rows alone would see.
func TestAnOrphanedGuardListsAsATableWithItsWarning(t *testing.T) {
	setup(t)
	guardOn(t, "correct horse")
	if _, err := guardCap(t, "grant.allow").Run(context.Background(),
		reqTUI(map[string]any{"target": "kv.get", "ttl": "15m", "passphrase": "correct horse"})); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(guard.Path()); err != nil {
		t.Fatal(err)
	}

	v := run(t, listH, nil)
	tbl, ok := v.(view.Table)
	if !ok || len(tbl.Rows) != 0 || len(tbl.Columns) == 0 || tbl.Columns[0].Name != "Capability" {
		t.Fatalf("orphaned roster = %#v, want the grants table with no rows", v)
	}
	if tbl.Empty != "No grant is honoured while the guard is orphaned." {
		t.Errorf("empty = %q", tbl.Empty)
	}
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "core.grant.guard.orphaned" ||
		!strings.Contains(tbl.Warnings[0].Message, core.Path()) || tbl.Warnings[0].Hint == "" {
		t.Fatalf("warnings = %#v, want the orphaned guard's own error", tbl.Warnings)
	}

	raw, err := view.Marshal(view.Envelope{View: view.Redact(v)})
	if err != nil || !strings.Contains(string(raw), `"rows":[]`) ||
		!strings.Contains(string(raw), `"code":"core.grant.guard.orphaned"`) {
		t.Errorf("json = %s (%v), want no rows and the coded warning", raw, err)
	}

	var rows, notes bytes.Buffer
	if err := cli.Render(&rows, v, cli.Options{Format: cli.CSV, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rows.String(), "ORPHANED") || !strings.HasPrefix(rows.String(), "Capability,") {
		t.Errorf("csv rows = %q, want the header alone", rows.String())
	}
	if !strings.Contains(notes.String(), "# core.grant.guard.orphaned ") {
		t.Errorf("csv notes = %q, want the tamper sign", notes.String())
	}
}
