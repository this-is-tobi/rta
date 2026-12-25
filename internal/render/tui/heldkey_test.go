package tui

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	// handsOnClock is the time of the test that sets it by hand, and nil for every other,
	// whose keys are each pressed on purpose.
	handsOnClock atomic.Pointer[handClock]
	presses      atomic.Int64
)

// pressesApart is keysClock for the tests: every press is long enough after the one before
// it to be another, as a person's is, unless the test holds the key (byHand).
func pressesApart() time.Time {
	if c := handsOnClock.Load(); c != nil {
		return c.now()
	}
	return time.Unix(0, 0).Add(time.Duration(presses.Add(1)) * heldFor)
}

// handClock is a time that passes when the test says so.
type handClock struct{ passed atomic.Int64 }

func (c *handClock) now() time.Time       { return time.Unix(0, 0).Add(time.Duration(c.passed.Load())) }
func (c *handClock) wait(d time.Duration) { c.passed.Add(int64(d)) }

func byHand(t *testing.T) *handClock {
	t.Helper()
	c := &handClock{}
	handsOnClock.Store(c)
	t.Cleanup(func() { handsOnClock.Store(nil) })
	return c
}

// hold is m after key was held down for some seconds: a first press, the wait before it
// repeats, and then one every so many milliseconds, as a terminal sends them.
func (c *handClock) hold(t *testing.T, m Model, key string) Model {
	t.Helper()
	m = pump(t, m, pressFor(key))
	c.wait(500 * time.Millisecond)
	for range 40 {
		m = pump(t, m, pressFor(key))
		c.wait(30 * time.Millisecond)
	}
	return m
}

// fromTheList is the command list open over m, on the entry query finds first.
func fromTheList(t *testing.T, m Model, query string) Model {
	t.Helper()
	m = pump(t, m, pressFor("ctrl+k"))
	for _, r := range query {
		m = pump(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if m.commands == nil || len(m.commands.shown) == 0 {
		t.Fatalf("%q finds nothing in the command list", query)
	}
	return m
}

func inSearchBox(t *testing.T, m Model, query string) Model {
	t.Helper()
	m.mode, m.searchEditing, m.query = modeDashboard, true, query
	return m
}

// emptyHome is a machine nothing was ever done on.
func emptyHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
}

func freshModel(t *testing.T) Model {
	t.Helper()
	return sent(t, New(realRegistry(t), config.Dashboard{}, nil), tea.WindowSizeMsg{Width: 80, Height: 24})
}

func allowed(t *testing.T) {
	t.Helper()
	if verr := grant.Save([]grant.Grant{{Target: "note.add", Agent: "claude", Issued: time.Now(), Expires: time.Now().Add(time.Hour)}}); verr != nil {
		t.Fatal(verr)
	}
}

// **A key that is held down answers nothing that came up under it.** Each of these was
// answered with nobody having read it: the key that put the question up went on coming, and
// was taken for a yes.
//
// up is the question on the screen, done whether it was answered, and yes the key that
// answers it when it is pressed on purpose.
func TestAHeldKeyAnswersNoQuestionItPutUp(t *testing.T) {
	asks := func(id dialogID) func(Model) bool {
		return func(m Model) bool { return m.dialog != nil && m.dialog.id == id }
	}
	form := func(m Model) bool { return m.mode == modeForm && m.form != nil }
	confirms := func(m Model) bool { return m.mode == modeConfirm }
	line := func(m Model) bool { return m.armed != nil }
	profiles := func() int {
		cfg, err := config.LoadFile()
		if err != nil {
			t.Fatal(err)
		}
		return len(cfg.Profiles)
	}
	var ran []string
	for name, c := range map[string]struct {
		start func(t *testing.T) Model
		key   string
		up    func(m Model) bool
		done  func(t *testing.T, m Model) bool
		yes   string
	}{
		"a waiting call, from the command list": {
			func(t *testing.T) Model {
				parkCall(t, "note.add", "", "")
				return fromTheList(t, screenOf(t, "agent.pending", nil), "approve")
			}, "enter", line,
			func(*testing.T, Model) bool { return len(readWaiting()) == 0 }, "enter",
		},
		"a waiting call, by the key that asks about it": {
			func(t *testing.T) Model { parkCall(t, "note.add", "", ""); return screenOf(t, "agent.pending", nil) },
			"a", line, func(*testing.T, Model) bool { return len(readWaiting()) == 0 }, "enter",
		},
		"a waiting call for a while, from the command list": {
			func(t *testing.T) Model {
				parkCall(t, "note.add", "", "")
				return fromTheList(t, screenOf(t, "agent.pending", nil), "for a while")
			}, "enter", form,
			func(*testing.T, Model) bool { return len(readWaiting()) == 0 }, "enter",
		},
		"every grant, from the command list": {
			func(t *testing.T) Model {
				emptyHome(t)
				allowed(t)
				return fromTheList(t, screenOf(t, "grant.list", nil), "revoke all")
			}, "enter", confirms,
			func(t *testing.T, _ Model) bool { return len(grantsHeld(t)) == 0 }, "enter",
		},
		"a lock, from the command list": {
			func(t *testing.T) Model {
				emptyHome(t)
				l, verr := lockdown.Build("agent", "claude", "", "", "terminal")
				if verr == nil {
					verr = lockdown.Add(l)
				}
				if verr != nil {
					t.Fatal(verr)
				}
				return fromTheList(t, screenOf(t, "lock.list", nil), "lift")
			}, "enter", line,
			func(t *testing.T, _ Model) bool {
				locks, verr := lockdown.Load()
				if verr != nil {
					t.Fatal(verr)
				}
				return len(locks) == 0
			}, "enter",
		},
		"a restart, by the key that asks about it": {
			func(t *testing.T) Model { ran = nil; return unitBoard(t, &ran, nil) },
			"R", line, func(*testing.T, Model) bool { return len(ran) != 0 }, "enter",
		},
		"a removal, from the search box": {
			func(t *testing.T) Model { emptyHome(t); aNote(t); return inSearchBox(t, freshModel(t), "note.rm id=1") },
			"enter", confirms, func(t *testing.T, _ Model) bool { return notes(t) == 0 }, "enter",
		},
		"a removal, by the key of its row": {
			func(t *testing.T) Model { emptyHome(t); aNote(t); return screenOf(t, "note.list", nil) },
			"x", confirms, func(t *testing.T, _ Model) bool { return notes(t) == 0 }, "enter",
		},
		// The list is what the key was pressed on, and what it goes on over is the question
		// that was under it: an entry that scrolls leaves the screen as it was.
		"a removal, from the command list over it": {
			func(t *testing.T) Model {
				emptyHome(t)
				aNote(t)
				return fromTheList(t, pump(t, screenOf(t, "note.list", nil), pressFor("x")), "scroll")
			}, "enter", confirms, func(t *testing.T, _ Model) bool { return notes(t) == 0 }, "enter",
		},
		"a note, from the search box": {
			func(t *testing.T) Model { emptyHome(t); return inSearchBox(t, freshModel(t), "note.add title=second") },
			"enter", form, func(t *testing.T, _ Model) bool { return notes(t) != 0 }, "enter",
		},
		"what locks a new store": {
			func(t *testing.T) Model { emptyHome(t); return inSearchBox(t, freshModel(t), "kv.set key=mykey") },
			"enter", asks(dialogNewStore), func(_ *testing.T, m Model) bool { return m.form != nil && m.form.final }, "enter",
		},
		"what was typed in a form": {
			func(t *testing.T) Model {
				emptyHome(t)
				return typed(t, pump(t, inSearchBox(t, freshModel(t), "note.add"), pressFor("enter")), "abc")
			}, "esc", asks(dialogDiscardForm), func(_ *testing.T, m Model) bool { return m.mode != modeForm }, "y",
		},
		"a profile, from the command list": {
			func(t *testing.T) Model {
				m := profileModel(t, twoProfileConfig())
				m.mode = modeProfiles
				return fromTheList(t, m, "delete")
			}, "enter", func(m Model) bool { return m.armedDelete != "" },
			func(*testing.T, Model) bool { return profiles() != 2 }, "y",
		},
		"a profile, by the key that asks about it": {
			func(t *testing.T) Model { m := profileModel(t, twoProfileConfig()); m.mode = modeProfiles; return m },
			"d", func(m Model) bool { return m.armedDelete != "" },
			func(*testing.T, Model) bool { return profiles() != 2 }, "y",
		},
		"a connection of a profile": {
			func(t *testing.T) Model {
				m := profileModel(t, twoProfileConfig())
				m.mode = modeProfiles
				return m
			}, "enter", form, func(_ *testing.T, m Model) bool { return m.mode != modeForm }, "ctrl+s",
		},
		"a palette": {
			func(t *testing.T) Model {
				resetTheme(t)
				return fromTheList(t, profileModel(t, themedProfiles()), "colours")
			}, "enter", func(m Model) bool { return m.themePick != nil },
			func(_ *testing.T, m Model) bool { return m.themePick == nil }, "enter",
		},
		"the connection of a tile": {
			func(t *testing.T) Model {
				return inSearchBox(t, pinnedModel(t, twoProfileConfig(), config.Dashboard{}), "db.status")
			}, "+", func(m Model) bool { return m.mode == modePick },
			func(_ *testing.T, m Model) bool { return m.mode != modePick }, "enter",
		},
		"the order of a table, from the command list": {
			func(t *testing.T) Model {
				emptyHome(t)
				aNote(t)
				aNote(t)
				return fromTheList(t, screenOf(t, "note.list", nil), "sort")
			}, "enter", func(m Model) bool { return m.mode == modePick },
			func(_ *testing.T, m Model) bool { return m.mode != modePick }, "enter",
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := c.start(t)
			clock := byHand(t)
			held := clock.hold(t, before, c.key)
			// And once more, since a key that puts its question up and away again leaves it
			// up after every other press.
			for range 2 {
				if c.done(t, held) || !c.up(held) {
					t.Fatalf("%s held down answered it, or put away what it had put up:\n%s", c.key, asPlain(held))
				}
				held = pump(t, held, pressFor(c.key))
			}
			// Pressed on purpose, it is an answer: another key at once, and the same one as
			// soon as it was let go of.
			if c.yes == c.key {
				if screen := unwrapped(asPlain(held)); !strings.Contains(screen, unwrapped(tooSoon(c.key))) {
					t.Errorf("the screen does not say why %s does nothing:\n%s", c.key, asPlain(held))
				}
				clock.wait(heldFor)
			}
			if after := pump(t, held, pressFor(c.yes)); !c.done(t, after) {
				t.Errorf("%s pressed on purpose did not answer it:\n%s", c.yes, asPlain(after))
			}
		})
	}
}

func aNote(t *testing.T) {
	t.Helper()
	runBuiltin(t, "note.add", map[string]any{"title": "one"})
}

func notes(t *testing.T) int {
	t.Helper()
	list, ok := runBuiltin(t, "note.list", nil).(view.Table)
	if !ok {
		return 0
	}
	return len(list.Rows)
}

func runBuiltin(t *testing.T, id string, values map[string]any) view.View {
	t.Helper()
	v, err := mustCap(t, realRegistry(t), id).Run(context.Background(), plugin.NewRequest(values, false, true).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The store is locked from the command list as well, where enter opens the question with
// the lock itself under the cursor.
func TestAHeldKeyDoesNotLockTheStore(t *testing.T) {
	m := questionOpen(t)
	asked := *m.dialog
	m.dialog = nil
	clock := byHand(t)
	m = m.pressed(pressFor("enter"), clock.now()).openDialog(asked)
	clock.wait(500 * time.Millisecond)
	held := clock.hold(t, m, "enter")
	if held.dialog == nil || held.flashBad != tooSoon("enter") {
		t.Fatalf("enter held down answered the question: %q", held.flash)
	}
	clock.wait(heldFor)
	if after := pump(t, held, pressFor("enter")); !saidYes(after) {
		t.Errorf("enter pressed on purpose said %q", after.flash)
	}
}

// Two keys one after the other are two decisions, however fast, and so is a key pressed on
// what a click has put up.
func TestAnotherKeyIsAnAnswerAtOnce(t *testing.T) {
	parkCall(t, "note.add", "", "")
	byHand(t)
	if done := press(t, press(t, screenOf(t, "agent.pending", nil), "a"), "enter"); done.current.ID != approveCapability {
		t.Errorf("a and then enter left %q", done.current.ID)
	}

	emptyHome(t)
	board := freshModel(t)
	board.selected = slices.IndexFunc(board.tiles, func(t tile) bool { return !t.search })
	clicked := pump(t, board, tea.MouseClickMsg{X: 4, Y: 6, Button: tea.MouseLeft})
	asked := clicked.openDialog(lockStoreDialog(time.Minute))
	if done := pump(t, asked, pressFor("enter")); done.dialog != nil {
		t.Errorf("enter on what a click put up is refused: %q", done.flash)
	}
}

// A question that comes up while a key is down is not that key's, whatever put it there: a
// click, or the preview of a call that took its time.
func TestAHeldKeyAnswersNothingAClickPutUp(t *testing.T) {
	emptyHome(t)
	m, clock := freshModel(t), byHand(t)
	m = pump(t, m, pressFor("enter"))
	clock.wait(500 * time.Millisecond)
	m = m.openDialog(lockStoreDialog(time.Minute))
	if held := clock.hold(t, m, "enter"); held.dialog == nil {
		t.Fatal("the key that was down answered what came up meanwhile")
	}
	clock.wait(heldFor)
	if done := pump(t, m, pressFor("enter")); done.dialog != nil {
		t.Errorf("let go of and pressed again, enter is refused: %q", done.flash)
	}
}

// A press that came too soon starts the wait again: a key that goes on coming is down for
// as long as it does.
func TestAKeyIsDownUntilItStopsComing(t *testing.T) {
	at, one, other := time.Now(), onShow{mode: modeBrowse}, onShow{mode: modeConfirm}
	down := (*heldKey)(nil).press("enter", at, one)
	if down.late {
		t.Fatal("the first press of a key is taken for one that was down already")
	}
	for range 5 {
		at = at.Add(heldFor * 3 / 4)
		if down = down.press("enter", at, other); !down.late {
			t.Fatal("a key that went on coming was taken for another press of it")
		}
	}
	if down.press("enter", at.Add(heldFor), other).late {
		t.Error("a key pressed after a while is down still")
	}
	if between := down.press("down", at, other); between.late || between.press("enter", at, other).late {
		t.Error("a key pressed after another one is down still")
	}
	if back := down.press("enter", at, one); back.late {
		t.Error("a key does nothing on the screen it went down on")
	}
}

// What a key that is held down sends while the program is busy is read when it is done: a
// form that took three seconds to open was sent by the presses that had waited for it.
func TestTheTimeTheProgramWasBusyLetsGoOfNoKey(t *testing.T) {
	at, one, other := time.Now(), onShow{mode: modeBrowse}, onShow{mode: modeForm}
	down := (*heldKey)(nil).press("enter", at, one).after(3 * time.Second)
	if done := down.press("enter", at, other).after(0); done.late {
		t.Error("what comes after a press is taken for the press")
	}
	if !down.press("enter", at.Add(3*time.Second+30*time.Millisecond), other).late {
		t.Error("a key is let go of by the time a form took to open")
	}
	if down.press("enter", at.Add(3*time.Second+heldFor), other).late {
		t.Error("a key let go of after a slow form is down still")
	}

	emptyHome(t)
	clock := byHand(t)
	slow := plugin.Plugin{Name: "slow", Summary: "s", Capabilities: []plugin.Capability{{
		ID: "slow.set", Summary: "s", Safety: plugin.Write,
		Inputs: []plugin.Field{{Name: "size", Type: plugin.Int, Help: "h", Default: 1}},
		Prefill: func(context.Context, plugin.Request) (map[string]any, error) {
			clock.wait(3 * time.Second)
			return map[string]any{"size": 2}, nil
		},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			t.Error("the form was sent by the key that opened it")
			return view.Text{Body: "set"}, nil
		},
	}}}
	reg := registry.New()
	if err := reg.Register(slow); err != nil {
		t.Fatal(err)
	}
	m := sent(t, New(reg, config.Dashboard{}, nil), tea.WindowSizeMsg{Width: 80, Height: 24})
	if held := clock.hold(t, inSearchBox(t, m, "slow.set"), "enter"); held.mode != modeForm {
		t.Errorf("the form is gone, and %v is on show", held.mode)
	}
}

// What a key can be an answer to is told apart by more than the screen it is on: a page
// leads to another, a question gives way to the next, and a picker to the form it chose. A
// list that was read again, and another row of it, are the same thing to act on.
func TestWhatAKeyWasPressedOnIsToldApart(t *testing.T) {
	page := Model{mode: modeResult, current: plugin.Capability{ID: "note.list"}}
	for name, other := range map[string]Model{
		"another page":           {mode: modeResult, current: plugin.Capability{ID: "note.show"}},
		"the same one opened":    {mode: modeResult, current: page.current, trail: make([]runRef, 1)},
		"the command list on it": {mode: modeResult, current: page.current, commands: &commandList{}},
		"a line that asks on it": {mode: modeResult, current: page.current, armed: &armedAnswer{}},
		"a box over it":          {mode: modeResult, current: page.current, dialog: &dialog{}},
	} {
		if page.onShow() == other.onShow() {
			t.Errorf("%s is what the key went down on", name)
		}
	}
	confirm := Model{mode: modeConfirm}
	next := confirm
	next.result.seq++
	pick, picked := Model{mode: modePick, pick: &pickForm{}}, Model{mode: modePick, pick: &pickForm{}}
	palettes, palette := Model{mode: modeTheme, themePick: &themePicker{}}, Model{mode: modeTheme, themeForm: &themeForm{}}
	for name, two := range map[string][2]Model{
		"one confirmation and the next": {confirm, next},
		"one picker and the next":       {pick, picked},
		"whose palette, and nothing":    {palettes, {mode: modeTheme}},
		"the palette, and nothing":      {palette, {mode: modeTheme}},
	} {
		if two[0].onShow() == two[1].onShow() {
			t.Errorf("%s are the same to a key", name)
		}
	}
	again := page
	again.result.seq, again.selected, again.flash = 7, 3, "read again"
	if page.onShow() != again.onShow() {
		t.Error("a page that was read again is another one to a key")
	}
}

// A clock that somebody sets moves no key.
func TestAClockThatJumpsLetsGoOfNoKey(t *testing.T) {
	at, one, other := time.Now(), onShow{mode: modeBrowse}, onShow{mode: modeConfirm}
	down := (*heldKey)(nil).press("enter", at, one)
	if !down.press("enter", at.Round(0).Add(-time.Hour), other).late {
		t.Error("a clock set back let go of the key")
	}
	if !strings.Contains(down.last.String(), " m=") {
		t.Error("when a key came is kept as the wall clock has it, which anybody can set")
	}
}

// ctrl+c leaves, whatever is up and however fast it comes: a program that is told to stop
// and asks for two seconds of quiet first is one that cannot be stopped.
func TestTheKeyThatLeavesIsNeverTooSoon(t *testing.T) {
	emptyHome(t)
	form := typed(t, pump(t, inSearchBox(t, freshModel(t), "note.add"), pressFor("enter")), "abc")
	byHand(t)
	asked, _ := press2(form, pressFor("ctrl+c"))
	if asked.dialog == nil {
		t.Fatal("ctrl+c on what was typed did not ask")
	}
	if _, cmd := press2(asked, pressFor("ctrl+c")); cmd == nil {
		t.Error("ctrl+c on the question did not leave")
	}
	// Nor on a question that a click or a call puts up between the two.
	asked.dialog, asked.armed = nil, &armedAnswer{}
	if _, cmd := press2(asked, pressFor("ctrl+c")); cmd == nil {
		t.Error("ctrl+c on a line that asks did not leave")
	}
}

// The whole of it, however narrow the terminal is: what it ends with is what to do.
func TestWhyAKeyDidNothingIsNeverCut(t *testing.T) {
	parkCall(t, "note.add", "", "")
	m := sent(t, screenOf(t, "agent.pending", nil), tea.WindowSizeMsg{Width: 44, Height: 24})
	held := byHand(t).hold(t, fromTheList(t, m, "approve"), "enter")
	if screen := unwrapped(asPlain(held)); held.armed == nil || !strings.Contains(screen, unwrapped(tooSoon("enter"))) {
		t.Errorf("at 44 columns the footer says:\n%s", asPlain(held))
	}
}

// The key of a row does what it does at once, so held down on the tile of a list it opened
// the list and went on through its rows, and every grant of the roster was revoked.
func TestAHeldKeyActsOnNoRowOfAPageItOpened(t *testing.T) {
	emptyHome(t)
	allowed(t)
	m := freshModel(t)
	at := slices.IndexFunc(m.tiles, func(t tile) bool { return t.cap.ID == rosterCapability })
	if at < 0 {
		m.tiles = append(m.tiles, tile{cap: mustCap(t, m.reg, rosterCapability), actions: capActions(m.reg, rosterCapability)})
		at = len(m.tiles) - 1
	}
	m.selected = at
	clock := byHand(t)
	held := clock.hold(t, m, "x")
	if left := grantsHeld(t); len(left) != 1 || held.current.ID != rosterCapability {
		t.Fatalf("x held down left %d grants and %q on show", len(left), held.current.ID)
	}
	if held.flashBad != tooSoon("x") {
		t.Errorf("the footer says %q", held.flash)
	}
	clock.wait(heldFor)
	if pump(t, held, pressFor("x")); len(grantsHeld(t)) != 0 {
		t.Error("x pressed on the row did not revoke its grant")
	}
}

// The key that switches an environment off switches it on the next time, so one held a
// moment too long left every agent the reach that it was pressed to take away.
func TestAHeldKeyTurnsAnEnvironmentOnce(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	switchTo(t, "prod")
	m.mode, m.profiles = modeProfiles, m.profileRows()
	m.profileSel = slices.IndexFunc(m.profiles, func(r profileRow) bool { return r.name == "prod" })
	clock := byHand(t)
	held := clock.hold(t, m, "u")
	// Twice more, so that neither an even nor an odd number of presses is what leaves it off.
	for range 2 {
		held = pump(t, held, pressFor("u"))
		if on := profile.LoadSelection().Name(time.Now()); on != "" {
			t.Fatalf("u held down on what is on left %q on", on)
		}
	}
	clock.wait(heldFor)
	if pump(t, held, pressFor("u")); profile.LoadSelection().Name(time.Now()) != "prod" {
		t.Error("u pressed again switches nothing on")
	}
}

// A capability that changes something and asks for nothing runs when it is opened by its
// name, and enter on a plugin of the inventory puts the first of its names under the next
// enter. `+` puts a tile on the dashboard from the catalogue it opened.
func TestAHeldKeyRunsNothingOnTheScreenItLedTo(t *testing.T) {
	ran := 0
	flush := plugin.Plugin{Name: "aaa", Summary: "caches", Capabilities: []plugin.Capability{{
		ID: "aaa.flush", Summary: "flush the cache", Safety: plugin.Write,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			ran++
			return view.Text{Body: "flushed"}, nil
		},
	}, {
		ID: "aaa.size", Summary: "how much is in it", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "none"}, nil },
	}}}
	board := pinnedModel(t, config.Config{}, config.Dashboard{}, flush)
	clock := byHand(t)

	inventory := pump(t, board, pressFor("p"))
	inventory.pluginSel = slices.IndexFunc(inventory.plugins, func(r pluginRow) bool { return r.plugin.Name == "aaa" })
	held := clock.hold(t, inventory, "enter")
	if ran != 0 || !held.searchEditing || held.flashBad != tooSoon("enter") {
		t.Fatalf("enter held on a plugin ran %d calls, and the search box is up %v with %q", ran, held.searchEditing, held.flash)
	}
	clock.wait(heldFor)
	if pump(t, held, pressFor("enter")); ran != 1 {
		t.Errorf("enter pressed on what was found ran %d calls", ran)
	}

	catalogue := pump(t, fromTheList(t, board, "browse"), pressFor("enter"))
	onRow := func(m *Model, id string) {
		at := slices.IndexFunc(m.list.Items(), func(it list.Item) bool {
			row, ok := it.(capItem)
			return ok && row.c.ID == id
		})
		if at < 0 {
			t.Fatalf("%s is not in the catalogue", id)
		}
		m.list.Select(at)
	}
	onRow(&catalogue, "aaa.flush")
	if held := clock.hold(t, catalogue, "enter"); ran != 1 || held.mode != modeBrowse {
		t.Errorf("enter held on the catalogue it opened ran %d calls and left %v", ran-1, held.mode)
	}

	clock.wait(heldFor)
	opened := pump(t, board, pressFor("+"))
	onRow(&opened, "aaa.size")
	held = clock.hold(t, opened, "+")
	if held.mode != modeBrowse || held.flashBad != tooSoon("+") {
		t.Errorf("+ held down left %v and %q", held.mode, held.flash)
	}
	clock.wait(heldFor)
	if added := pump(t, held, pressFor("+")); added.mode != modeDashboard {
		t.Errorf("+ pressed on the row left %v and %q", added.mode, added.flash)
	}
}

// A note that is ticked off leaves the list, and the next one is ticked off by the next
// press: a list read again is what the key was pressed on.
func TestAKeyPressedDownAListActsOnEachRow(t *testing.T) {
	emptyHome(t)
	aNote(t)
	aNote(t)
	m, clock := screenOf(t, "note.list", nil), byHand(t)
	for range 2 {
		m = pump(t, m, pressFor("d"))
		clock.wait(150 * time.Millisecond)
	}
	if left := notes(t); left != 0 {
		t.Errorf("d pressed twice down the list left %d open notes:\n%s", left, asPlain(m))
	}
}

// Whatever a capability is, and wherever it is opened from, enter that is held down runs
// nothing that changes anything, by any form or page rta has for it.
func TestEnterHeldDownRunsNothingThatChangesAnything(t *testing.T) {
	emptyHome(t)
	var ran []string
	reg := registry.New()
	var all []plugin.Capability
	for _, p := range realRegistry(t).Plugins() {
		p.Capabilities = slices.Clone(p.Capabilities)
		for i := range p.Capabilities {
			c := &p.Capabilities[i]
			c.Inputs = slices.Clone(c.Inputs)
			for j := range c.Inputs {
				// Nothing of this machine is read for a box.
				if c.Inputs[j].Suggest != nil {
					c.Inputs[j].Suggest = func(context.Context, plugin.Request) []string { return nil }
				}
			}
			if c.Prefill != nil {
				c.Prefill = func(context.Context, plugin.Request) (map[string]any, error) { return map[string]any{}, nil }
			}
			id, safety := c.ID, c.Safety
			c.Run = func(_ context.Context, req plugin.Request) (view.View, error) {
				if safety != plugin.Read && !req.DryRun {
					ran = append(ran, id)
				}
				return view.Text{Body: id}, nil
			}
		}
		all = append(all, p.Capabilities...)
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	board := sent(t, New(reg, config.Dashboard{}, nil), tea.WindowSizeMsg{Width: 100, Height: 30})
	call := func(c plugin.Capability) string {
		words := []string{c.ID}
		for _, f := range c.Inputs {
			if f.Required && !f.Type.Sensitive() {
				words = append(words, f.Name+"="+aValue(f))
			}
		}
		return strings.Join(words, " ")
	}
	ways := map[string]func(c plugin.Capability) Model{
		"the search box":   func(c plugin.Capability) Model { return inSearchBox(t, board, call(c)) },
		"the command list": func(c plugin.Capability) Model { return fromTheList(t, board, call(c)) },
	}
	for _, way := range slices.Sorted(maps.Keys(ways)) {
		on := 0
		for _, c := range all {
			if c.Safety == plugin.Read {
				continue
			}
			ran = nil
			clock := byHand(t)
			held := clock.hold(t, ways[way](c), "enter")
			if len(ran) != 0 {
				t.Errorf("from %s, enter held on %q ran %q", way, call(c), ran)
				continue
			}
			// The same presses one at a time do run it, or there would be nothing to hold.
			handsOnClock.Store(nil)
			for range 40 {
				if len(ran) > 0 {
					break
				}
				held = pump(t, held, pressFor("enter"))
			}
			on += min(len(ran), 1)
		}
		if on < 20 {
			t.Errorf("from %s, enter runs %d capabilities that change something when it is pressed on purpose", way, on)
		}
	}
}

// aValue is something the box of f takes.
func aValue(f plugin.Field) string {
	switch {
	case len(f.Options) > 0:
		return f.Options[0]
	case f.Type == plugin.Int:
		return "1"
	case f.Type == plugin.Bool:
		return "true"
	}
	return fmt.Sprintf("a%s", strings.ReplaceAll(f.Name, "-", ""))
}
