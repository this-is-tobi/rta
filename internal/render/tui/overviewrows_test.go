package tui

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
)

// refusedCalls puts calls on the record that were refused for want of a grant, in a
// data directory of the test's own, and opens the page of the overview.
func refusedCalls(t *testing.T, calls ...agentlog.Entry) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	for _, e := range calls {
		e.Outcome, e.Auth, e.Code = agentlog.Refused, agentlog.Blocked, "core.grant.required"
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	return overviewPage(t)
}

func overviewPage(t *testing.T) Model {
	t.Helper()
	return screenOf(t, "agent.overview", map[string]any{"detail": true})
}

// inSection is the page with the cursor on a row of the section with that title.
func inSection(t *testing.T, m Model, title string, row int) Model {
	t.Helper()
	for i := range walkedRowCount(m.result.stopsIn(m.result.view)) {
		m.goTo(i)
		if at, ok := m.cursorIn(m.result.view); ok && at.title == title && at.row == row {
			return m
		}
	}
	t.Fatalf("no row %d under %q", row, title)
	return m
}

func grantsHeld(t *testing.T) []grant.Grant {
	t.Helper()
	held, verr := grant.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	return held
}

// The refusal and the grant that answers it were on two screens, and the second
// opened blank: the capability, the record and the agent were read off the page and
// typed again. `a` on the row opens the form with them, says in its title what it
// is about to allow, and issues nothing until it is sent.
func TestAOnANeededGrantOpensTheFormFilledFromTheRow(t *testing.T) {
	page := refusedCalls(t, agentlog.Entry{Cap: "kv.get", Agent: "claude", Records: []string{"prod/db-password"}})
	form := press(t, inSection(t, page, "Needs your grant", 0), "a")
	if form.mode != modeForm || form.current.ID != allowCapability {
		t.Fatalf("a left %v on %q, want the form that issues a grant", form.mode, form.current.ID)
	}
	if want := map[string]any{"target": "kv.get", "scope": "prod/db-password", "agent": "claude"}; !maps.Equal(form.form.base, want) {
		t.Errorf("the form holds %v, want %v", form.form.base, want)
	}
	if fields := formFields(form); !fields["ttl"] || !fields["max-uses"] || fields["server"] {
		t.Errorf("the form asks %v, want how long and how often, and no other machine", fields)
	}
	if got, want := form.formAbout(), "allow claude kv.get on prod/db-password"; got != want {
		t.Errorf("the form is about %q, want %q", got, want)
	}
	if held := grantsHeld(t); len(held) != 0 {
		t.Fatalf("a issued %+v; the form has to be sent first", held)
	}
	pump(t, form, pressFor("ctrl+s"))
	held := grantsHeld(t)
	if len(held) != 1 || held[0].Target != "kv.get" || held[0].Scope != "prod/db-password" || held[0].Agent != "claude" {
		t.Errorf("the form issued %+v, want the one grant its title named", held)
	}
}

// The guard asks for its passphrase here as it does for every other grant.
func TestAGrantFromTheOverviewIsStillTheGuards(t *testing.T) {
	page := refusedCalls(t, agentlog.Entry{Cap: "note.rm", Agent: "claude", Records: []string{"2"}})
	if _, verr := guard.Enable("a passphrase for the test"); verr != nil {
		t.Fatal(verr)
	}
	form := press(t, inSection(t, page, "Needs your grant", 0), "a")
	if !formFields(form)[guard.PassphraseField.Name] {
		t.Fatalf("the guard is on and the form does not ask for its passphrase: %v", formFields(form))
	}
	pump(t, form, pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 0 {
		t.Errorf("a grant was issued with no passphrase: %+v", held)
	}
}

// The title says how wide the grant is, since the record is the agent's word and
// two of its spellings are not one record: one ending in a slash covers all that is
// under it, and one left out covers them all, which is what the box for it being
// empty means.
func TestTheGrantFormsTitleSaysHowWideItIs(t *testing.T) {
	hidden := "wifi" + string(rune(0x200b))
	for name, c := range map[string]struct {
		call agentlog.Entry
		want string
		asks string
	}{
		"a folder": {agentlog.Entry{Cap: "kv.get", Agent: "claude", Records: []string{"prod/"}},
			"allow claude kv.get on every record under prod/", ""},
		"a connection": {agentlog.Entry{Cap: "kv.get", Agent: "claude", Records: []string{"wifi"}, Profile: "prod"},
			"allow claude kv.get via profile prod on wifi", ""},
		"a record with a hidden character": {agentlog.Entry{Cap: "kv.get", Agent: "claude", Records: []string{hidden}},
			`allow claude kv.get on "wifi\u200b"`, ""},
		"a record spelled as the mark for none": {agentlog.Entry{Cap: "kv.get", Agent: "claude", Records: []string{"—"}},
			`allow claude kv.get on "—"`, ""},
		"no record, where the capability takes one": {agentlog.Entry{Cap: "kv.get", Agent: "claude"},
			"allow claude kv.get on any record", "scope"},
		"no record, where it takes none": {agentlog.Entry{Cap: "kv.init", Agent: "claude"},
			"allow claude kv.init", "scope"},
		"a whole plugin": {agentlog.Entry{Cap: "kv", Agent: "claude", Records: []string{"wifi"}},
			"allow claude everything in kv on wifi", ""},
		"a server with no name": {agentlog.Entry{Cap: "kv.get", Client: "claude-ai 0.1.0", Records: []string{"wifi"}},
			"allow kv.get on wifi", "agent"},
	} {
		t.Run(name, func(t *testing.T) {
			form := press(t, inSection(t, refusedCalls(t, c.call), "Needs your grant", 0), "a")
			if form.mode != modeForm {
				t.Fatalf("a left %v and said %q, want the form", form.mode, form.flashBad)
			}
			if got := form.formAbout(); got != c.want {
				t.Errorf("the form is about %q, want %q", got, c.want)
			}
			if c.asks != "" && !formFields(form)[c.asks] {
				t.Errorf("the form does not ask for the %s: %v", c.asks, formFields(form))
			}
			if c.asks == "" && formFields(form)["scope"] {
				t.Error("the form asks for the record the row gave it")
			}
		})
	}
}

// Read from the boxes as they stand: a title that went on saying "any record" over
// a record that was typed since would be a line that lies.
func TestTheGrantFormsTitleFollowsItsBoxes(t *testing.T) {
	form := press(t, inSection(t, refusedCalls(t, agentlog.Entry{Cap: "kv.get", Agent: "claude"}), "Needs your grant", 0), "a")
	*form.form.bindings["scope"] = "wifi"
	if got, want := form.formAbout(), "allow claude kv.get on wifi"; got != want {
		t.Errorf("the form is about %q, want %q", got, want)
	}
	// Typed whole, the target is a box on screen and the title is the capability's.
	typed, _ := overviewPage(t).startForm(mustCap(t, form.reg, allowCapability), nil)
	if got := typed.(Model).formAbout(); got != "" {
		t.Errorf("a form opened on nothing is about %q", got)
	}
}

// The queue is on the page, so a row of it answers what the queue's own screen does.
func TestAWaitingRowOfTheOverviewAnswersAsTheQueueDoes(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2: third note")
	page := inSection(t, overviewPage(t), "Waiting on you", 0)

	armed := press(t, page, "a")
	if armed.armed == nil || armed.armed.base["id"] != id || armed.mode != modeResult {
		t.Fatalf("a armed %+v in %v, want the call under the cursor waiting for enter", armed.armed, armed.mode)
	}
	if _, waiting := consent.Find(id); !waiting {
		t.Fatal("a answered the call; it has to wait for enter")
	}
	if form := press(t, page, "A"); form.mode != modeForm || form.current.ID != approveCapability || form.form.base["id"] != id {
		t.Errorf("A left %v on %q, want the approve form for the same call", form.mode, form.current.ID)
	}
	if bar := plainFooter(page); !strings.Contains(bar, "a approve") || !strings.Contains(bar, "A approve for a while") || !strings.Contains(bar, "d deny") {
		t.Errorf("the bar does not teach the answers: %s", bar)
	}
	if shown := press(t, page, "enter"); shown.mode != modeRunning || shown.current.ID != "agent.show" {
		t.Errorf("enter left %v on %q, want the call's own page", shown.mode, shown.current.ID)
	}
	denied := pump(t, page, pressFor("d"))
	if _, waiting := consent.Find(id); waiting {
		t.Errorf("d left the call waiting, on %q with %q", denied.current.ID, denied.flashBad)
	}
	if denied.current.ID != "agent.overview" || !strings.Contains(denied.flash, "denied claude's note.rm 2") {
		t.Errorf("d left the page for %q and said %q, want the page again and which call it was", denied.current.ID, denied.flash)
	}
}

// The two lists bind `a` to two verbs, and the footer teaches the one that acts here.
func TestTheOverviewsTwoListsEachHaveTheirOwnA(t *testing.T) {
	parkCall(t, "note.rm", "2", "would remove note 2")
	if err := agentlog.Append(agentlog.Entry{Cap: "kv.get", Agent: "claude", Records: []string{"wifi"},
		Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.grant.required"}); err != nil {
		t.Fatal(err)
	}
	page := overviewPage(t)
	// First, before the page's own: the bar has room for two, and these are why the
	// cursor is on the row.
	if bar := hintsOn(barAt(inSection(t, page, "Waiting on you", 0), modeResult, 120)); !slices.Equal(bar[:2], []string{"a approve", "d deny"}) {
		t.Errorf("on a waiting call the bar is %q", bar)
	}
	needed := inSection(t, page, "Needs your grant", 0)
	if bar := hintsOn(barAt(needed, modeResult, 120)); !slices.Equal(bar[:2], []string{"a allow", "w waiting"}) {
		t.Errorf("on a needed grant the bar is %q", bar)
	}
	if all := plainFooter(needed); strings.Contains(all, "approve") || strings.Contains(all, "deny") {
		t.Errorf("a needed grant offers an answer to a call that is not waiting: %s", all)
	}
	if got := press(t, needed, "d"); got.mode != modeResult || !strings.Contains(got.flashBad, "d deny acts on a row of Waiting on you") {
		t.Errorf("d on a needed grant left %v and said %q", got.mode, got.flashBad)
	}
}

// A tile has no row, so a key that acts on one opens the page that holds it. The
// tile of the overview draws no list, and neither does the page of that shape: the
// lists its keys act on are the detail page's, so that is the one opened, on a row.
func TestARowKeyOnTheOverviewsTileOpensThePageThatHasTheRows(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2")
	m := New(realRegistry(t), config.Dashboard{Tiles: []config.Tile{{ID: "agent.overview"}}}, nil)
	m = filled(t, m, 120, 40)
	m.selected = 1
	for _, key := range []string{"a", "d"} {
		opened := press(t, m, key)
		if opened.current.ID != "agent.overview" || opened.lastValues["detail"] != true {
			t.Fatalf("%s opened %q with %v, want the page that holds the queue", key, opened.current.ID, opened.lastValues)
		}
		if !strings.Contains(opened.flash, "pick a row, then "+key+" ") {
			t.Errorf("%s says %q, want what to do on the page", key, opened.flash)
		}
		if _, waiting := consent.Find(id); !waiting {
			t.Fatalf("%s on the tile answered the call", key)
		}
	}
	if said := press(t, m, "a").flash; !strings.Contains(said, "a approve/allow") {
		t.Errorf("a says %q, and it acts on two lists", said)
	}
}

// The row's calls are asked about again when the page is read again, and the grant
// that was just issued takes its row with it.
func TestTheRowGoesOnceItsGrantStands(t *testing.T) {
	page := refusedCalls(t, agentlog.Entry{Cap: "note.rm", Agent: "claude", Records: []string{"2"}})
	after := pump(t, press(t, inSection(t, page, "Needs your grant", 0), "a"), pressFor("ctrl+s"))
	if after.mode != modeResult || after.current.ID != "agent.overview" {
		t.Fatalf("sending the form left %v on %q, want the page it was opened from", after.mode, after.current.ID)
	}
	for _, tbl := range walkedTables(after.result.view) {
		if tbl.title == "Needs your grant" && len(tbl.table.Rows) != 0 {
			t.Errorf("the grant stands and its row is still there: %q", tbl.table.Rows)
		}
	}
	if held := grantsHeld(t); len(held) != 1 || time.Until(held[0].Expires) > 15*time.Minute {
		t.Errorf("standing %+v, want the one grant at the form's default of 15 minutes", held)
	}
}
