package tui

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// twoGrants issues two grants to one agent in a fresh data directory and
// returns the roster as a screen, its cursor on the first row.
func twoGrants(t *testing.T) Model {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := realRegistry(t)
	allow := mustCap(t, reg, "grant.allow")
	for _, target := range []string{"note.add", "net.hosts.add"} {
		req := plugin.NewRequest(map[string]any{"target": target, "ttl": "1h", "agent": "claude"}, false, false).
			WithSurface(plugin.SurfaceTUI)
		if _, err := allow.Run(context.Background(), req); err != nil {
			t.Fatalf("issuing %s: %v", target, err)
		}
	}
	roster := screenOf(t, "grant.list", nil)
	if tbl, _, ok := rowTable(roster.result.raw); !ok || len(tbl.Rows) != 2 {
		t.Fatalf("the roster has %v rows, want the two grants", len(tbl.Rows))
	}
	return roster
}

func standing(t *testing.T) []string {
	t.Helper()
	v, err := mustCap(t, realRegistry(t), "grant.list").Run(context.Background(),
		plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	tbl, _, _ := rowTable(v)
	var out []string
	for _, row := range tbl.Rows {
		out = append(out, row[0])
	}
	return out
}

// `x` on a grant row took nine boxes to say what the row already said.
func TestXOnAGrantRowRevokesThatGrantAndNoOther(t *testing.T) {
	roster := twoGrants(t)
	tbl, _, _ := rowTable(roster.result.raw)
	picked := tbl.Rows[roster.row][0]
	ran := press(t, roster, "x")
	if ran.mode != modeRunning || ran.current.ID != "grant.revoke" || ran.form != nil {
		t.Fatalf("x left %v on %q (form %v), want the revoke running on the row", ran.mode, ran.current.ID, ran.form)
	}
	if ran.lastValues["exact"] != true || ran.lastValues["target"] != picked || ran.lastValues["all"] != nil {
		t.Errorf("revoking with %v, want exactly %s", ran.lastValues, picked)
	}
	// The footer names the grant once it has gone, as the command line's
	// receipt does: "grant.revoke done" said nothing about which, and the row
	// had left the list.
	if want := "revoked claude's " + picked; ran.said != want {
		t.Errorf("the receipt waiting for the footer is %q, want %q", ran.said, want)
	}
	_, err := ran.current.Run(context.Background(), plugin.NewRequest(ran.lastValues, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatalf("the revoke x ran: %v", err)
	}
	if left := standing(t); len(left) != 1 || left[0] == picked {
		t.Errorf("after x on %s the roster holds %v, want only the other grant", picked, left)
	}
}

// **A row's key on a page it cannot read a row of says so.** The grant page
// draws the grants in a section of their own beside the tables of what needs
// no grant, and x there did nothing a person could see: no revoke, no message.
// On a row of one of those tables, x says the list it acts on and the one the
// cursor is in, and revokes nothing.
func TestARowKeyOnAPageOfSeveralListsSaysWhyItDoesNotAct(t *testing.T) {
	twoGrants(t)
	page := screenOf(t, "grant.list", map[string]any{"detail": true})
	if !page.walked() {
		t.Fatal("the grant page's lists are not walked")
	}
	page = pressAll(t, page, keyDown, keyDown)
	if at, ok := page.cursorIn(page.result.raw); !ok || at.section == "granted" {
		t.Fatalf("two steps down stand on %q, want a row of a table of what an agent reaches", at.section)
	}
	got := press(t, page, "x")
	if got.mode == modeRunning || !strings.Contains(got.flashBad, "x revoke acts on a row of granted; the cursor is in ") {
		t.Errorf("x on a row of what needs no grant left mode %v and the footer %q, want it told which list x acts on", got.mode, got.flashBad)
	}
	if left := standing(t); len(left) != 2 {
		t.Errorf("x on a row that is no grant revoked something: %v", left)
	}
}

// The detailed roster is the roster beside what an agent reaches with no
// grant, and its grants are revoked and renewed from there as from the roster
// on its own: the same keys, read off the same row into the same call.
func TestXAndNOnAGrantOfTheDetailedRosterActAsOnTheRoster(t *testing.T) {
	roster := twoGrants(t)
	page := screenOf(t, "grant.list", map[string]any{"detail": true})
	standsOn(t, page, "granted", 0, roster.result.raw.(view.Table).Rows[0][0])
	bare, detailed := press(t, roster, "x"), press(t, page, "x")
	if detailed.mode != modeRunning || detailed.current.ID != "grant.revoke" || detailed.form != nil {
		t.Fatalf("x on a granted row left %v on %q (form %v), want the revoke running on the row",
			detailed.mode, detailed.current.ID, detailed.form != nil)
	}
	if !reflect.DeepEqual(detailed.lastValues, bare.lastValues) || detailed.said != bare.said {
		t.Errorf("x on the detailed roster revokes %v saying %q, want %v saying %q as on the roster",
			detailed.lastValues, detailed.said, bare.lastValues, bare.said)
	}
	bare, detailed = press(t, roster, "n"), press(t, page, "n")
	if detailed.form == nil || detailed.current.ID != "grant.renew" {
		t.Fatalf("n on a granted row left %v on %q, want the renew's form", detailed.mode, detailed.current.ID)
	}
	if bare.form == nil || !reflect.DeepEqual(detailed.form.values(), bare.form.values()) {
		t.Errorf("n on the detailed roster opens %v, want %v as on the roster", detailed.form.values(), bare.form.values())
	}
}

// What a person opens the roster for is taking an access back, so x is the first
// of its keys, n after it, and a, which is about no row of it, last. In the same
// order on the page that draws the grants in a section of their own, where x and
// n are declared a second time.
func TestTheRosterOffersRevokeThenRenewThenAllow(t *testing.T) {
	want := []string{"x revoke", "n renew", "a allow"}
	for name, m := range map[string]Model{
		"the roster":    twoGrants(t),
		"its long page": screenOf(t, "grant.list", map[string]any{"detail": true}),
	} {
		var got []string
		for _, it := range m.offeredActions() {
			got = append(got, it.display+" "+it.label)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s offers %v, want %v", name, got, want)
		}
	}
}

// The roster on its own answers its keys as it always did, by the bindings
// that name no section.
func TestTheRosterAnswersItsKeysByItsOwnBindings(t *testing.T) {
	roster := twoGrants(t)
	for _, key := range []string{"n", "x"} {
		var got []capAction
		for _, a := range roster.actionsHere() {
			if a.key == key {
				got = append(got, a)
			}
		}
		if len(got) != 1 || got[0].section != "" {
			t.Errorf("%s on the roster is answered by %+v, want its one binding naming no section", key, got)
		}
	}
}

// A row whose cells could not be read back names no single grant, and a
// revoke on it would take back every grant of that target: it asks first.
func TestXOnARowThatNamesNoSingleGrantOpensTheFormInstead(t *testing.T) {
	roster := twoGrants(t)
	var revoke capAction
	for _, a := range capActions(roster.reg, rosterCapability) {
		if a.key == "x" && a.section == "" {
			revoke = a
		}
	}
	tbl, _, _ := rowTable(roster.result.raw)
	base, _, ok := roster.actionSeed(revoke, rowCursor{table: tbl, row: roster.row})
	if !ok || base["exact"] != true {
		t.Fatalf("the roster row seeds %v, %v", base, ok)
	}
	delete(base, "exact")
	if _, _, took := roster.answer(revoke, base); took {
		t.Error("the shortcut took a row that does not name exactly one grant")
	}
}

func TestACapitalXRevokesEveryGrantBehindItsOwnDryRun(t *testing.T) {
	roster := twoGrants(t)
	got := press(t, roster, "X")
	if got.mode != modeRunning || !got.previewing || got.current.ID != "grant.revoke" {
		t.Fatalf("X left %v previewing %v on %q, want the dry run that is the confirmation", got.mode, got.previewing, got.current.ID)
	}
	if got.lastValues["all"] != true {
		t.Errorf("X asked for %v", got.lastValues)
	}
	if left := standing(t); len(left) != 2 {
		t.Errorf("X revoked before the confirmation: %v", left)
	}
	remote := roster
	remote.lastValues = map[string]any{"server": "lab"}
	if refused := press(t, remote, "X"); refused.mode != modeResult || !strings.Contains(refused.flash, "another server's") {
		t.Errorf("X on a remote roster left %v with %q", refused.mode, refused.flash)
	}
}

func TestTheRosterAdvertisesTheKeysItAnswers(t *testing.T) {
	keys := plainFooter(twoGrants(t))
	for _, want := range []string{"x revoke", "X revoke all"} {
		if !strings.Contains(keys, want) {
			t.Errorf("the roster does not offer %q:\n%s", want, keys)
		}
	}
	_ = parkCall(t, "note.rm", "2", "would remove note 2")
	if keys := plainFooter(screenOf(t, "agent.pending", nil)); !strings.Contains(keys, "A approve for a while") {
		t.Errorf("the queue does not offer the capital A:\n%s", keys)
	}
}

// A row action has no row on a tile; the page whose rows they are does.
func TestARowKeyOnATileOpensThePageAndSaysWhatToDo(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	tile := -1
	for i, tl := range m.tiles {
		if !tl.search && tl.cap.ID == rosterCapability {
			tile = i
		}
	}
	if tile < 0 {
		t.Fatal("no grant roster tile in this catalogue")
	}
	m.selected = tile
	got := press(t, m, "x")
	if got.mode == modeForm || got.current.ID != rosterCapability {
		t.Fatalf("x on the roster tile left %v on %q, want the roster itself", got.mode, got.current.ID)
	}
	if !strings.Contains(got.flash, "pick a row, then x revoke") {
		t.Errorf("flash %q does not say what to do next", got.flash)
	}
}
