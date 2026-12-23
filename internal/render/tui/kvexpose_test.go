package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// E on an entry lets programs read it with no passphrase and L takes that back.
// What they do to the store is builtin/kv's (expose_test.go); these hold the
// screen's half: the first asks although the store is unlocked, the second asks
// nothing although it is locked, and both say what they did and leave the list
// showing it.

func capability(t *testing.T, m Model, id string) plugin.Capability {
	t.Helper()
	c, ok := m.reg.Capability(id)
	if !ok {
		t.Fatalf("%s is not registered", id)
	}
	return c
}

// theList is the secret list on screen, over a store the TUI has unlocked, with
// the cursor on db-password.
func theList(t *testing.T) Model {
	t.Helper()
	m, _ := kvModel(t)
	lockedStore(t, m)
	if verr := kv.StartSession(unlockPassphrase, time.Hour); verr != nil {
		t.Fatal(verr)
	}
	return fromCatalogue(t, m, "kv.list")
}

func exposedColumn(t *testing.T, m Model) string {
	t.Helper()
	tbl, ok := m.result.view.(view.Table)
	if !ok {
		t.Fatalf("the list is a %T (%v)", m.result.view, m.result.err)
	}
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "Exposed" })
	if at < 0 {
		return ""
	}
	return tbl.Rows[0][at]
}

func TestExposingAsksForThePassphraseOnAWarmSession(t *testing.T) {
	m := theList(t)
	asking := play(t, m, "E")
	if asking.form == nil {
		t.Fatal("E exposed the entry on one keystroke")
	}
	if _, asked := asking.form.bindings["passphrase"]; !asked {
		t.Error("the form does not ask for the passphrase, which is the confirmation")
	}
	if _, asked := asking.form.bindings["key"]; asked {
		t.Error("the form asks for the key the row already names")
	}
	if got := asking.form.values()["env"]; got != "DB_PASSWORD" {
		t.Errorf("the variable's box holds %q, want the one the entry gets", got)
	}
}

func TestExposingAndLockingAgainAreSaidAndShownOnTheList(t *testing.T) {
	m := theList(t)
	if got := exposedColumn(t, m); got != "" {
		t.Fatalf("exposed = %q before anything was", got)
	}
	m = sendForm(t, fillBox(t, play(t, m, "E"), "passphrase", unlockPassphrase))
	if m.mode != modeResult || m.current.ID != "kv.list" {
		t.Fatalf("exposing left %v on %s, want the list (%v)", m.mode, m.current.ID, m.result.err)
	}
	if !strings.Contains(m.flash, "exposed db-password") {
		t.Errorf("flash = %q", m.flash)
	}
	if got := exposedColumn(t, m); got != "yes" {
		t.Errorf("exposed = %q on the list after E", got)
	}
	if got, verr := kv.Reveal("db-password"); verr != nil || got != "hunter2" {
		t.Errorf("a program reads %q, %v", got, verr)
	}

	m = play(t, m, "L")
	if m.form != nil || !strings.Contains(m.flash, "db-password is locked again") {
		t.Errorf("L opened a form (%v) or said %q", m.form != nil, m.flash)
	}
	if got := exposedColumn(t, m); got != "" {
		t.Errorf("exposed = %q on the list after L", got)
	}
}

// The page of what is exposed is the one a person opens to take something back,
// so it opens while the store is shut, and so does the key on it.
func TestThePageOfExposedEntriesWorksWhileTheStoreIsShut(t *testing.T) {
	m, _ := kvModel(t)
	lockedStore(t, m)
	r := plugin.NewRequest(map[string]any{"key": "db-password", "passphrase": unlockPassphrase}, false, false)
	if _, err := capability(t, m, "kv.expose").Run(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	kv.ForgetSession()

	m = fromCatalogue(t, m, "kv.exposed")
	tbl, ok := m.result.view.(view.Table)
	if m.form != nil || !ok || len(tbl.Rows) != 1 {
		t.Fatalf("the page opened as %T with a form %v (%v)", m.result.view, m.form != nil, m.result.err)
	}
	m = play(t, m, "L")
	tbl, _ = m.result.view.(view.Table)
	if m.form != nil || m.current.ID != "kv.exposed" || len(tbl.Rows) != 0 {
		t.Errorf("after L: form %v, on %s with %d rows", m.form != nil, m.current.ID, len(tbl.Rows))
	}
	if !strings.Contains(m.flash, "locked again") {
		t.Errorf("flash = %q", m.flash)
	}
}
