package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// **A decision that is a person's alone is not sent by walking to it.** Enter goes from box
// to box and sends the form from the last one, so one that was held a moment too long on
// the first box of a grant issued it, and approved the call that was waiting. Tab leaves
// the last box the same way.
func TestAKeyHeldDownTheBoxesSendsNoDecision(t *testing.T) {
	waiting := func(t *testing.T) int { t.Helper(); return len(readWaiting()) }
	locks := func(t *testing.T) int {
		t.Helper()
		held, verr := lockdown.Load()
		if verr != nil {
			t.Fatal(verr)
		}
		return len(held)
	}
	for name, c := range map[string]struct {
		opens func(t *testing.T) Model
		// count is what the decision changes, by one.
		count func(t *testing.T) int
	}{
		"a grant for a call that was refused": {
			func(t *testing.T) Model {
				return pump(t, theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}}), pressFor("a"))
			},
			func(t *testing.T) int { return len(grantsHeld(t)) },
		},
		"an approval": {
			func(t *testing.T) Model {
				parkCall(t, "note.add", "", "")
				return pump(t, screenOf(t, "agent.pending", nil), pressFor("A"))
			}, waiting,
		},
		"a lock": {
			func(t *testing.T) Model {
				emptyHome(t)
				form := pump(t, inSearchBox(t, freshModel(t), "lock.add"), pressFor("enter"))
				form = inBox(t, form, "name", "claude")
				form.form.focusField("kind")
				return form
			}, locks,
		},
	} {
		for _, key := range []string{"enter", "tab"} {
			t.Run(name+" by "+key, func(t *testing.T) {
				form := c.opens(t)
				if form.mode != modeForm || onLastField(form.form.form) {
					t.Fatalf("there is no walk to the last box of %v:\n%s", form.mode, asPlain(form))
				}
				before, clock := c.count(t), byHand(t)
				held := clock.hold(t, form, key)
				for range 2 {
					if now := c.count(t); now != before || held.mode != modeForm {
						t.Fatalf("%s held down from an earlier box sent the form: %d and then %d", key, before, now)
					}
					held = pump(t, held, pressFor(key))
				}
				if screen := unwrapped(asPlain(held)); !strings.Contains(screen, unwrapped(tooSoon(key))) {
					t.Errorf("the screen does not say why %s does not send the form:\n%s", key, asPlain(held))
				}
				// ctrl+s sends it from any box, at once, and the same key once it was let go of.
				clock.wait(heldFor)
				if pump(t, held, pressFor(key)); c.count(t) == before {
					t.Errorf("%s pressed on the last box did not send the form", key)
				}
			})
		}
	}
	form := pump(t, theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}}), pressFor("a"))
	byHand(t)
	if pump(t, pump(t, form, pressFor("tab")), pressFor("ctrl+s")); len(grantsHeld(t)) != 1 {
		t.Error("ctrl+s right after another key did not send the form")
	}
}

// Any other form is filled in as fast as it is typed: enter goes down the boxes and sends
// it, with no moment to wait for on the last.
func TestEnterPressedDownAFormSendsIt(t *testing.T) {
	emptyHome(t)
	form := typed(t, pump(t, inSearchBox(t, freshModel(t), "note.add"), pressFor("enter")), "abc")
	clock := byHand(t)
	for range 20 {
		if form.mode != modeForm {
			break
		}
		clock.wait(120 * time.Millisecond)
		form = pump(t, form, pressFor("enter"))
	}
	if notes(t) != 1 {
		t.Errorf("enter pressed down the boxes of a note left %v:\n%s", form.mode, asPlain(form))
	}

	// With nothing it has to have, the walk goes to the last box, and that one is no stop.
	ran := 0
	size := func(name string) plugin.Field {
		return plugin.Field{Name: name, Type: plugin.Int, Help: "h", Default: 1}
	}
	resize := plugin.Plugin{Name: "aaa", Summary: "s", Capabilities: []plugin.Capability{{
		ID: "aaa.resize", Summary: "s", Safety: plugin.Write, Inputs: []plugin.Field{size("width"), size("height"), size("depth")},
		Run: func(context.Context, plugin.Request) (view.View, error) { ran++; return view.Text{Body: "done"}, nil },
	}}}
	clock.wait(heldFor)
	form = pump(t, inSearchBox(t, pinnedModel(t, config.Config{}, config.Dashboard{}, resize), "aaa.resize"), pressFor("enter"))
	clock.wait(heldFor)
	for range 3 {
		if ran != 0 || form.mode != modeForm {
			t.Fatalf("the form of three boxes is sent before the third, and %v is on show", form.mode)
		}
		form = pump(t, form, pressFor("enter"))
		clock.wait(120 * time.Millisecond)
	}
	if ran != 1 {
		t.Errorf("enter pressed down three boxes ran %d calls:\n%s", ran, asPlain(form))
	}
}

// **Held down, a key takes one decision and not one for each row.** The row under it is one
// that moved up when the first went, so a moment too long on `d` denied every call that was
// waiting and on `x` revoked every grant, and neither is undone by a key.
func TestAHeldKeyTakesOneDecisionOfAList(t *testing.T) {
	for name, c := range map[string]struct {
		start func(t *testing.T) Model
		left  func(t *testing.T) int
		key   string
	}{
		"calls denied": {func(t *testing.T) Model {
			emptyHome(t)
			for i := range 4 {
				parked, err := consent.Ask(consent.Call{
					Cap: "note.add", Safety: "write", Scopes: []string{fmt.Sprintf("rec%d", i)}, Agent: "claude", Why: "no grant",
				}, time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(parked.Close)
			}
			return screenOf(t, "agent.pending", nil)
		}, func(*testing.T) int { return len(readWaiting()) }, "d"},
		"grants revoked": {func(t *testing.T) Model {
			emptyHome(t)
			var grants []grant.Grant
			for _, id := range []string{"note.add", "note.edit", "note.rm", "note.done"} {
				grants = append(grants, grant.Grant{Target: id, Agent: "claude", Issued: time.Now(), Expires: time.Now().Add(time.Hour)})
			}
			if verr := grant.Save(grants); verr != nil {
				t.Fatal(verr)
			}
			return screenOf(t, "grant.list", nil)
		}, func(t *testing.T) int { return len(grantsHeld(t)) }, "x"},
	} {
		t.Run(name, func(t *testing.T) {
			m, clock := c.start(t), byHand(t)
			held := clock.hold(t, m, c.key)
			if left := c.left(t); left != 3 {
				t.Fatalf("%s held down left %d of 4", c.key, left)
			}
			if screen := unwrapped(asPlain(held)); !strings.Contains(screen, unwrapped(oneEach(c.key))) {
				t.Errorf("the screen does not say why %s took one and stopped:\n%s", c.key, asPlain(held))
			}
			if held.said != "" {
				t.Errorf("the receipt of a decision that was not taken is kept for the next one: %q", held.said)
			}
			clock.wait(heldFor)
			held = pump(t, held, pressFor(c.key))
			if left := c.left(t); left != 2 {
				t.Errorf("%s let go of and pressed on the next row left %d of 4", c.key, left)
			}
			// Whoever goes to a row has seen it.
			if pump(t, pump(t, held, pressFor("down")), pressFor(c.key)); c.left(t) != 1 {
				t.Errorf("%s pressed on a row that was gone to left %d of 4", c.key, c.left(t))
			}
		})
	}
}

// The footer says what to do about a key that did nothing, and here that would undo what the
// key had just done: whoever read "let go of it, then press it" switched prod on again.
func TestTheKeyOfAnEnvironmentIsNotSaidToBePressedAgain(t *testing.T) {
	for _, on := range []bool{true, false} {
		m := profileModel(t, twoProfileConfig())
		if on {
			switchTo(t, "prod")
		}
		m.mode, m.profiles = modeProfiles, m.profileRows()
		m.profileSel = slices.IndexFunc(m.profiles, func(r profileRow) bool { return r.name == "prod" })
		held := byHand(t).hold(t, m, "u")
		if is := profile.LoadSelection().Name(time.Now()) == "prod"; is == on {
			t.Fatalf("u held down on prod, which was on %v, left it on %v", on, is)
		}
		want := "u came too soon to switch prod " + map[bool]string{true: "on", false: "off"}[on] + " again"
		if screen := unwrapped(asPlain(held)); !strings.Contains(screen, unwrapped(want)) || strings.Contains(screen, unwrapped("then press it")) {
			t.Errorf("the screen does not say %q:\n%s", want, asPlain(held))
		}
	}
}

// The enter that ends a filter is pressed on what was typed. What the filter found is under
// the next one.
func TestTheKeyThatEndsAFilterOpensNothingThatRuns(t *testing.T) {
	ran := 0
	m := pinnedModel(t, config.Config{}, config.Dashboard{}, plugin.Plugin{Name: "aaa", Summary: "caches", Capabilities: []plugin.Capability{{
		ID: "aaa.flush", Summary: "flush the cache", Safety: plugin.Write,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			ran++
			return view.Text{Body: "flushed"}, nil
		},
	}}})
	m = pump(t, pump(t, m, pressFor("b")), pressFor("/"))
	for _, r := range "flush" {
		m = pump(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	clock := byHand(t)
	held := clock.hold(t, m, "enter")
	if ran != 0 || held.list.FilterState() != list.FilterApplied || held.flashBad != tooSoon("enter") {
		t.Fatalf("enter held down on a filter ran %d calls and left it %v, with %q", ran, held.list.FilterState(), held.flash)
	}
	clock.wait(heldFor)
	if pump(t, held, pressFor("enter")); ran != 1 {
		t.Errorf("enter on what the filter found ran %d calls", ran)
	}
}

// A line that asks says that any other key cancels, and the key that asked is the one most
// likely to be down. It does not cancel, on the second press or on the third, and says why.
func TestTheKeyThatAskedNeitherAnswersNorCancels(t *testing.T) {
	for name, c := range map[string]struct {
		start func(t *testing.T) Model
		key   string
		up    func(m Model) bool
	}{
		"an approval": {func(t *testing.T) Model {
			parkCall(t, "note.add", "", "")
			return screenOf(t, "agent.pending", nil)
		}, "a", func(m Model) bool { return m.armed != nil }},
		"a profile": {func(t *testing.T) Model {
			m := profileModel(t, twoProfileConfig())
			m.mode = modeProfiles
			return m
		}, "d", func(m Model) bool { return m.armedDelete != "" }},
	} {
		t.Run(name, func(t *testing.T) {
			m := c.start(t)
			clock := byHand(t)
			m = pump(t, m, pressFor(c.key))
			for n := range 4 {
				clock.wait(300 * time.Millisecond)
				m = pump(t, m, pressFor(c.key))
				if screen := unwrapped(asPlain(m)); !c.up(m) || !strings.Contains(screen, unwrapped(tooSoon(c.key))) {
					t.Fatalf("press %d of %s put the question away, or says nothing:\n%s", n+2, c.key, asPlain(m))
				}
			}
			clock.wait(heldFor)
			if m = pump(t, m, pressFor(c.key)); c.up(m) {
				t.Errorf("%s pressed again after a while did not cancel", c.key)
			}
		})
	}
}

// The yes to a question is no key of the page under it, where it copies what the page
// shows over whatever the clipboard held. What the yes did stays in the footer.
func TestTheYesToAQuestionCopiesNothing(t *testing.T) {
	emptyHome(t)
	aNote(t)
	page := screenOf(t, "note.list", nil)
	byHand(t)
	asked := page.openDialog(lockStoreDialog(time.Minute))
	said, _ := press2(asked, pressFor("y"))
	if said.dialog != nil || said.mode != modeResult || said.flash == "" {
		t.Fatalf("y left %v with %q", said.mode, said.flash)
	}
	again, cmd := press2(said, pressFor("y"))
	if cmd != nil || again.flash != said.flash {
		t.Errorf("y held down on the question went on to copy the page, and the footer says %q", again.flash)
	}
	// On a page it was pressed on it copies, and so does another press of it at once.
	if _, cmd := press2(page.pressed(pressFor("x"), keysClock()), pressFor("y")); cmd == nil {
		t.Error("y on a page copies nothing")
	}
}

// Every key that closes a dialog waits to be let go of, a no as much as a yes: n was on its
// way to something else as well. The keys that go from one button to the other close
// nothing, and are taken however fast they come.
func TestADialogTakesNoAnswerFromAKeyThatWasDown(t *testing.T) {
	emptyHome(t)
	m := freshModel(t)
	clock := byHand(t)
	for _, key := range []string{"enter", " ", "y", "Y", "n", "N", "esc"} {
		clock.wait(heldFor)
		up := m.pressed(pressFor(key), clock.now()).openDialog(lockStoreDialog(time.Minute))
		if up = pump(t, up, pressFor(key)); up.dialog == nil || up.flashBad != tooSoon(pressFor(key).String()) {
			t.Errorf("%q answered a dialog that came up while it was down: %q", key, up.flash)
		}
		clock.wait(heldFor)
		if up = pump(t, up, pressFor(key)); up.dialog != nil {
			t.Errorf("%q pressed on purpose does not close the dialog", key)
		}
	}
	for _, key := range []string{"tab", "left", "right"} {
		clock.wait(heldFor)
		up := m.pressed(pressFor(key), clock.now()).openDialog(lockStoreDialog(time.Minute))
		was := up.dialog.focus
		if up = pump(t, up, pressFor(key)); up.dialog == nil || up.dialog.focus == was || up.flash != "" {
			t.Errorf("%q does not go to the other button at once: %q", key, up.flash)
		}
	}
}

// The colours are written by the key that leaves the last of their boxes, and the key that
// chose whose palette it is goes down all of them.
func TestAHeldKeyWritesNoPalette(t *testing.T) {
	resetTheme(t)
	m := profileModel(t, themedProfiles())
	clock := byHand(t)
	editor, _ := m.pressed(pressFor("enter"), clock.now()).openThemeEditor("prod")
	clock.wait(30 * time.Millisecond)
	held := clock.hold(t, editor.(Model), "enter")
	if held.themeForm == nil || !onLastField(held.themeForm.form) || held.flashBad != tooSoon("enter") {
		t.Fatalf("enter held down left the editor %v with %q", held.themeForm != nil, held.flash)
	}
	clock.wait(heldFor)
	if done := pump(t, held, pressFor("enter")); done.themeForm != nil {
		t.Error("enter on the last box does not write the palette")
	}
}

// Tab completes a box before it leaves it, and that much it does on the last box of any
// form at once: there it has sent nothing.
func TestTabCompletesTheLastBoxOfADecisionAtOnce(t *testing.T) {
	ran := 0
	last := plugin.Field{Name: "who", Type: plugin.String, Help: "h",
		Suggest: func(context.Context, plugin.Request) []string { return []string{"claude", "codex"} }}
	freeze := plugin.Plugin{Name: "aaa", Summary: "s", Capabilities: []plugin.Capability{{
		ID: "aaa.freeze", Summary: "s", Safety: plugin.Write, HumanOnly: true,
		Inputs: []plugin.Field{{Name: "note", Type: plugin.String, Help: "h"}, last},
		Run:    func(context.Context, plugin.Request) (view.View, error) { ran++; return view.Text{Body: "frozen"}, nil },
	}}}
	form := pump(t, inSearchBox(t, pinnedModel(t, config.Config{}, config.Dashboard{}, freeze), "aaa.freeze"), pressFor("enter"))
	clock := byHand(t)
	form = pump(t, form, pressFor("tab"))
	if !onLastField(form.form.form) {
		t.Fatalf("tab did not reach the last box:\n%s", asPlain(form))
	}
	clock.wait(200 * time.Millisecond)
	if form = pump(t, form, pressFor("tab")); !strings.Contains(form.flash, "claude, codex") {
		t.Errorf("tab on the empty last box says %q, want what it can be completed to", form.flash)
	}
	clock.wait(200 * time.Millisecond)
	if form = pump(t, form, pressFor("tab")); ran != 0 || form.flashBad != tooSoon("tab") {
		t.Errorf("tab from the box before the last ran %d calls, and says %q", ran, form.flash)
	}
	clock.wait(heldFor)
	if pump(t, form, pressFor("tab")); ran != 1 {
		t.Errorf("tab pressed on the last box ran %d calls", ran)
	}
}

// What does no harm is not refused to a key that is down: it opens what it found, reads,
// and scrolls the pages that say what a key does.
func TestAHeldKeyStillOpensAndReads(t *testing.T) {
	emptyHome(t)
	aNote(t)
	byHand(t)
	// down is a press right after one that left another screen.
	down := func(m Model, key string) Model {
		t.Helper()
		m = m.pressed(pressFor(key), keysClock())
		m.keyDown.from = onShow{mode: modeConfirm}
		return pump(t, m, pressFor(key))
	}
	if m := down(inSearchBox(t, freshModel(t), "note.list"), "enter"); m.mode != modeResult || m.current.ID != "note.list" {
		t.Errorf("enter on what the search found left %v and %q", m.mode, m.flash)
	}
	if m := down(inSearchBox(t, freshModel(t), "note.add"), "enter"); m.mode != modeForm {
		t.Errorf("enter on what asks before it runs left %v and %q", m.mode, m.flash)
	}
	browse := pump(t, freshModel(t), pressFor("b"))
	at := slices.IndexFunc(browse.list.Items(), func(it list.Item) bool {
		row, ok := it.(capItem)
		return ok && row.c.ID == "note.list"
	})
	browse.list.Select(at)
	if m := down(browse, "enter"); m.mode != modeResult {
		t.Errorf("enter on a row of the catalogue left %v and %q", m.mode, m.flash)
	}
	page := screenOf(t, "note.list", nil)
	if m := down(page, "r"); m.flashBad != "" {
		t.Errorf("r on a page says %q", m.flash)
	}
	// Over a question as well, which is under them and hears none of their keys.
	asked := pump(t, page, pressFor("x"))
	if asked.mode != modeConfirm {
		t.Fatalf("x on a note left %v", asked.mode)
	}
	if m := down(pump(t, page, pressFor("ctrl+k")), "y"); m.commands == nil || m.commands.query != "y" {
		t.Errorf("y typed in the command list left it %+v, and says %q", m.commands, m.flash)
	}
	if m := down(pump(t, asked, pressFor("?")), "enter"); m.flashBad != "" {
		t.Errorf("enter on the help says %q", m.flash)
	}
}

// What only reads is run by any press, and so is a note's own key on every row. A decision
// is one for the key that took it, until it is let go of.
func TestWhatAKeyThatIsDownMayRun(t *testing.T) {
	read, note := plugin.Capability{Safety: plugin.Read}, plugin.Capability{Safety: plugin.Write}
	revoke := plugin.Capability{Safety: plugin.Write, HumanOnly: true}
	fresh := Model{keyDown: &heldKey{key: "x"}}
	late := Model{keyDown: &heldKey{key: "x", late: true}}
	for name, c := range map[string]struct {
		m    Model
		runs plugin.Capability
		why  string
	}{
		"a page, by a key that came with it":       {late, read, ""},
		"a note, by a key that came with it":       {late, note, tooSoon("x")},
		"a note, after a note":                     {fresh.decided(note), note, ""},
		"a revocation, after what only reads":      {fresh.decided(read), revoke, ""},
		"a revocation, after a revocation":         {fresh.decided(revoke), revoke, oneEach("x")},
		"a page, after a revocation":               {fresh.decided(revoke), read, ""},
		"a revocation, with no key pressed at all": {Model{}.decided(revoke), revoke, ""},
	} {
		if why := c.m.unread(c.runs); why != c.why {
			t.Errorf("%s: %q, want %q", name, why, c.why)
		}
	}
}

// A person can set a Mac to wait for 1.8 seconds before a key repeats, and an X server for
// longer than anybody does.
func TestAKeyIsNotLetGoOfWhileItWaitsToRepeat(t *testing.T) {
	const longest = 1800 * time.Millisecond
	if heldFor <= longest {
		t.Errorf("a key is taken for another press after %s, and a key that is down can wait %s to repeat", heldFor, longest)
	}
}
