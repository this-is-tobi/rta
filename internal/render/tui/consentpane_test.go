package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"charm.land/bubbles/v2/spinner"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Answering a parked call from the screen the operator is already looking at.
// Everything below is against the real catalogue: the wiring is
// one table entry, and what makes it work is a set of properties of the
// capabilities it names — which is exactly the kind of agreement that rots
// silently when one side is edited.

// realRegistry is the built-in plugins. The tiles that watch this machine for a moment before
// they answer, half a second of it for net.overview, are asked once for the whole suite: a test
// that has them on a screen is about the screen.
func realRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	built, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	for _, p := range built.Plugins() {
		p.Capabilities = slices.Clone(p.Capabilities)
		for i, c := range p.Capabilities {
			if c.ID == "net.overview" || c.ID == "sys.overview" {
				p.Capabilities[i].Run = measuredOnce(c)
			}
		}
		if err := reg.RegisterHeld(p); err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

type measurement func() (view.View, error)

// measurements is what each question put to those tiles was answered.
var measurements sync.Map

// measuredOnce lets the first to ask have its answer whole, whatever deadline it asked under:
// one that gave up would be the answer of every test after it.
func measuredOnce(c plugin.Capability) plugin.Handler {
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		ask, _ := measurements.LoadOrStore(fmt.Sprint(c.ID, req.Surface(), req.Values()),
			measurement(sync.OnceValues(func() (view.View, error) { return c.Run(context.WithoutCancel(ctx), req) })))
		return ask.(measurement)()
	}
}

func TestTheConsentQueueCanBeAnsweredFromTheTUI(t *testing.T) {
	reg := realRegistry(t)
	acts := capActions(reg, "agent.pending")
	if len(acts) != 4 {
		t.Fatalf("agent.pending offers %d actions, want show, allow, deny and lock", len(acts))
	}
	byKey := map[string]capAction{}
	for _, a := range acts {
		byKey[a.key] = a
	}
	allow, ok := byKey["a"]
	if !ok || allow.cap.ID != "agent.approve" {
		t.Fatalf("a = %+v, want agent.approve", allow)
	}
	deny, ok := byKey["d"]
	if !ok || deny.cap.ID != "agent.deny" {
		t.Fatalf("d = %+v, want agent.deny", deny)
	}
	for _, a := range acts {
		// The lock is the one action here that is not an answer to the
		// parked call: it names a principal the row does not carry in the
		// spelling the gate verifies, so it opens its own form.
		if a.cap.ID == "lock.add" {
			continue
		}
		if a.src != srcRow {
			t.Fatalf("%s does not act on the row under the cursor", a.cap.ID)
		}
	}
	// enter reads before you answer, which is the whole of decision 10:
	// approving an outcome rather than an intention.
	show, ok := byKey["enter"]
	if !ok || show.cap.ID != "agent.show" {
		t.Fatalf("enter = %+v, want agent.show", show)
	}
	// And the detail page can answer without going back to the list.
	from := map[string]string{}
	for _, a := range capActions(reg, "agent.show") {
		from[a.key] = a.cap.ID
		if a.cap.ID == "lock.add" {
			continue
		}
		if a.src != srcSelf {
			t.Fatalf("%s on the detail page does not act on the request it is showing", a.cap.ID)
		}
	}
	if from["a"] != "agent.approve" || from["d"] != "agent.deny" {
		t.Fatalf("the detail page offers %v", from)
	}
}

func TestTheRowUnderTheCursorIsTheRequestThatGetsAnswered(t *testing.T) {
	// The identity comes from the first column, so agent.pending's first
	// column has to be the id agent.approve takes — the one agreement between
	// two files that nothing else checks.
	reg := realRegistry(t)
	pending, ok := reg.Capability("agent.pending")
	if !ok {
		t.Fatal("no agent.pending")
	}
	allow, _ := reg.Capability("agent.approve")
	keys := firstPositional(allow)
	if len(keys) != 1 || keys[0].Name != "id" {
		t.Fatalf("agent.approve's identity is %+v, want a single positional id", keys)
	}
	_ = pending

	m := Model{reg: reg, row: 1, spinner: &spinner.Model{}}
	m.current = pending
	tbl := view.Table{
		Columns: []view.Column{{Name: "id"}, {Name: "capability"}},
		Rows:    [][]string{{"aaaa1111", "kv.get"}, {"bbbb2222", "kv.rm"}},
	}
	next, _ := m.runAction(capAction{key: "d", label: "deny", cap: mustCap(t, reg, "agent.deny"), from: m.current.ID, src: srcRow, bare: true}, rowCursor{table: tbl, row: m.row})
	nm := next.(Model)
	if got := nm.lastValues["id"]; got != "bbbb2222" {
		t.Fatalf("the answer was aimed at %v, not at the row under the cursor", got)
	}
}

func TestDenyIsOneKeyAndAllowStopsToConfirm(t *testing.T) {
	// The asymmetry is the security property. It used to fall out of the
	// declarations alone — deny had nothing left to ask — until the remote
	// consent flow gave deny `--server` and a passphrase; now agent.pending
	// and agent.show declare it per action, and this test keeps the declaration
	// honest: deny and show run bare, allow never does, so granting access
	// still stops for a form (--ttl above all) while the safe answer and the
	// reading both stay one key.
	reg := realRegistry(t)
	bare := map[string]bool{}
	for _, capID := range []string{"agent.pending", "agent.show"} {
		for _, a := range capActions(reg, capID) {
			bare[capID+" "+a.key] = a.bare
		}
	}
	for _, want := range []string{"agent.pending enter", "agent.pending d", "agent.show d"} {
		if !bare[want] {
			t.Errorf("%s is not bare — the one-key answer now opens a form", want)
		}
	}
	for _, notWant := range []string{"agent.pending a", "agent.show a"} {
		if bare[notWant] {
			t.Errorf("%s is bare — granting access has to stop for a confirmation", notWant)
		}
	}
	// bare waives only the optional-field form, so it is sound exactly while
	// nothing beyond the row's id is required. A future required input on
	// these would make the one-key answer a validation error instead of a
	// form — loud, but wrong: it belongs in this table as a decision.
	for _, capID := range []string{"agent.deny", "agent.show"} {
		c := mustCap(t, reg, capID)
		for _, f := range c.Inputs {
			if f.Required && f.Name != "id" {
				t.Errorf("%s requires %q, which a bare action never asks for", capID, f.Name)
			}
		}
	}
	deny := mustCap(t, reg, "agent.deny")
	if deny.Safety == plugin.Destructive {
		t.Fatal("deny is destructive, so it would stop for a confirmation it does not need")
	}
	allow := mustCap(t, reg, "agent.approve")
	if rest := fieldsAfter(allow, map[string]any{"id": "x"}); len(rest) == 0 {
		t.Fatal("allow runs on a keypress — granting access has to stop for a confirmation")
	}
}

// Validate refuses bare onto a target with a required input nothing seeds.
// What it cannot know is the house rule pinned here: two Write capabilities
// may run on a keypress, and they are named. deny is the fail-safe direction,
// taking nothing and granting nothing, and so is unexpose, which shuts to
// programs an entry that was open to them and loses nothing; anything else
// mutating in one key is a decision for the declaration that names it, not a
// side effect of setting a flag. A destructive target is not one of those: the
// key opens the page that asks (bareremoval_test.go), with the boxes nobody
// was shown at their defaults, so none of them may be a switch that is on.
func TestBareIsDeclaredOnlyWhereItIsSafe(t *testing.T) {
	reg := realRegistry(t)
	failSafe := []string{"agent.deny", "kv.unexpose"}
	for _, c := range reg.Capabilities() {
		for _, a := range c.Actions {
			if !a.Bare {
				continue
			}
			target, ok := reg.Capability(a.Target)
			if !ok {
				t.Errorf("%s %s: bare on unknown capability %q", c.ID, a.Key, a.Target)
				continue
			}
			if target.Safety == plugin.Destructive {
				for _, f := range target.Inputs {
					if f.Default == true {
						t.Errorf("%s %s: bare on %s, whose %s is on with nobody asked", c.ID, a.Key, a.Target, f.Name)
					}
				}
				continue
			}
			if target.Safety != plugin.Read && !slices.Contains(failSafe, a.Target) {
				t.Errorf("%s %s: bare on %s (%s) — a one-key mutation is for the fail-safe direction only",
					c.ID, a.Key, a.Target, target.Safety)
			}
		}
	}
}

// The keys that need no row lead somewhere from the tile. The ones that need one name
// the list of the page it is in, which is what opens for them on a tile that has none.
func TestTheOverviewTileLeadsToTheQueueAndTheRecord(t *testing.T) {
	reg := realRegistry(t)
	var got []string
	for _, a := range capActions(reg, "agent.overview") {
		if a.src != srcNone {
			if a.section == "" {
				t.Fatalf("%s asks for a row on a tile that has none", a.cap.ID)
			}
			continue
		}
		got = append(got, a.key+"="+a.cap.ID)
	}
	want := "w=agent.pending g=agent.log s=agent.session.list L=lock.add"
	if strings.Join(got, " ") != want {
		t.Fatalf("overview actions = %q, want %q", strings.Join(got, " "), want)
	}
}

func mustCap(t *testing.T, reg *registry.Registry, id string) plugin.Capability {
	t.Helper()
	c, ok := reg.Capability(id)
	if !ok {
		t.Fatalf("no capability %q", id)
	}
	return c
}
