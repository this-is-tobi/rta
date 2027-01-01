package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
)

// queuePages are the pages whose rows are the calls that wait, each read again by itself when
// they are others.
var queuePages = map[string]struct {
	capID  string
	values map[string]any
}{
	"the queue":      {queueCapability, nil},
	"the agent page": {overviewID, map[string]any{"detail": true}},
}

// waits parks a call that the test can take back, as one does whose time is up.
func waits(t *testing.T, title string) *consent.Parked {
	t.Helper()
	p, err := consent.Ask(consent.Call{
		Cap: "note.add", Safety: "write", Agent: "claude", Args: map[string]any{"title": title}, Sent: map[string]any{"title": title}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func stillWaits(p *consent.Parked) bool {
	_, found := consent.Find(p.Request.ID)
	return found
}

// underCursor is the row under the cursor, "" for none.
func underCursor(m Model) string {
	cur, on := m.cursorIn(m.result.raw)
	if !on || cur.heading || cur.row >= len(cur.table.Rows) {
		return ""
	}
	return strings.Join(cur.table.Rows[cur.row], " ")
}

// standingOn is m with the cursor gone to the row that holds what, by the arrows.
func standingOn(t *testing.T, m Model, what string) Model {
	t.Helper()
	m = press(t, m, "home")
	for range 12 {
		if strings.Contains(underCursor(m), what) {
			return m
		}
		m = press(t, m, "down")
	}
	t.Fatalf("no row holds %s", what)
	return m
}

// asListed is calls in the order the page has them, which for two that came in one instant is
// that of their ids.
func asListed(m Model, calls ...*consent.Parked) []*consent.Parked {
	var body strings.Builder
	for _, l := range walkedLists(m.result.raw) {
		for _, row := range l.table.Rows {
			body.WriteString(strings.Join(row, " ") + "\n")
		}
	}
	slices.SortFunc(calls, func(a, b *consent.Parked) int {
		return strings.Index(body.String(), a.Request.ID) - strings.Index(body.String(), b.Request.ID)
	})
	return calls
}

// pressedAll is m after each of keys, with everything that came of it landed.
func pressedAll(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		next, cmd := m.Update(pressFor(k))
		m = delivered(t, next.(Model), cmd)
	}
	return m
}

// untouched fails where key did anything but say that it came too soon.
func untouched(t *testing.T, m Model, key string) {
	t.Helper()
	if m.mode != modeResult || m.armed != nil || m.form != nil || m.flash != tooSoon(key) {
		t.Errorf("%s left mode %v, a question %v, a form %v, and says %q", key, m.mode, m.armed != nil, m.form != nil, m.flash)
	}
}

// A person reads the first call, which leaves by itself as they press the key: the key denied
// the call that had moved up, or asked about it, and enter was a yes to that one.
func TestAKeyDecidesNothingOnARowThatCameByItself(t *testing.T) {
	did := map[string]func(m Model, y *consent.Parked) bool{
		"d": func(_ Model, y *consent.Parked) bool { return !stillWaits(y) },
		"a": func(m Model, y *consent.Parked) bool { return m.armed != nil && m.armed.base["id"] == y.Request.ID },
		"A": func(m Model, _ *consent.Parked) bool { return m.mode == modeForm && m.current.ID == approveCapability },
		"L": func(m Model, _ *consent.Parked) bool { return m.mode == modeForm && m.current.ID == lockCapability },
	}
	for name, page := range queuePages {
		for key, done := range did {
			if key == "L" && page.capID != queueCapability {
				continue // no key of a row there
			}
			t.Run(name+" "+key, func(t *testing.T) {
				start := func(t *testing.T) (Model, *consent.Parked, *consent.Parked, *handClock) {
					emptyHome(t)
					x, y := waits(t, "first"), waits(t, "second")
					clock := byHand(t)
					m := standingOn(t, looked(t, screenOf(t, page.capID, page.values)), x.Request.ID)
					clock.wait(time.Minute)
					return m, x, y, clock
				}
				t.Run("it left", func(t *testing.T) {
					m, x, y, clock := start(t)
					x.Close()
					m = looked(t, m)
					if !strings.Contains(underCursor(m), y.Request.ID) {
						t.Fatalf("the cursor is on %q", underCursor(m))
					}
					clock.wait(heldFor - time.Millisecond)
					m = pressedAll(t, m, key)
					untouched(t, m, key)
					if !stillWaits(y) {
						t.Errorf("%s, pressed on the first call, answered the second", key)
					}
					// It says to let go of the key, and pressing on is not that.
					for range 6 {
						clock.wait(heldFor / 2)
						m = pressedAll(t, m, key)
						untouched(t, m, key)
					}
					clock.wait(heldFor)
					if m = pressedAll(t, m, key); !done(m, y) {
						t.Errorf("%s, pressed on a row that had been read, says %q", key, m.flash)
					}
				})
				t.Run("the key was down", func(t *testing.T) {
					m, x, y, clock := start(t)
					m = m.pressed(pressFor(key), keysClock())
					x.Close()
					m = looked(t, m)
					for range 9 {
						clock.wait(heldFor / 2)
						m = pressedAll(t, m, key)
						untouched(t, m, key)
					}
					if !stillWaits(y) {
						t.Errorf("%s held down answered the call that came under it", key)
					}
				})
				t.Run("it was gone to", func(t *testing.T) {
					m, x, y, clock := start(t)
					z := waits(t, "third")
					x.Close()
					m = looked(t, m)
					if strings.Contains(underCursor(m), z.Request.ID) {
						y, z = z, y
					}
					// Aimed from where the cursor had been, the arrow lands a row further than it was
					// meant to go.
					m = pressedAll(t, standingOn(t, m, z.Request.ID), key)
					untouched(t, m, key)
					clock.wait(heldFor)
					if m = pressedAll(t, m, key); !done(m, z) {
						t.Errorf("%s on a row that was gone to says %q", key, m.flash)
					}
					if !stillWaits(y) {
						t.Error("it answered another")
					}
				})
			})
		}
	}
}

// A call that parks on an empty queue is as new to whoever sits before it.
func TestAKeyDecidesNothingOnTheFirstCallToCome(t *testing.T) {
	for name, page := range queuePages {
		t.Run(name, func(t *testing.T) {
			emptyHome(t)
			clock := byHand(t)
			m := looked(t, screenOf(t, page.capID, page.values))
			x := waits(t, "first")
			m = looked(t, m)
			m = pressedAll(t, m, "d")
			untouched(t, m, "d")
			clock.wait(heldFor)
			if pressedAll(t, m, "d"); stillWaits(x) {
				t.Error("d did not deny a call that had been read")
			}
		})
	}
}

// With nothing else waiting the cursor goes on to the next list, whose a gives a grant.
func TestAKeyDecidesNothingOnTheNextList(t *testing.T) {
	emptyHome(t)
	recordCalls(t, agentlog.Entry{Cap: "kv.get", Records: []string{"prod/db"}})
	x := waits(t, "first")
	clock := byHand(t)
	m := standingOn(t, looked(t, screenOf(t, overviewID, map[string]any{"detail": true})), x.Request.ID)
	x.Close()
	m = looked(t, m)
	if !strings.Contains(underCursor(m), "prod/db") {
		t.Fatalf("the cursor is on %q", underCursor(m))
	}
	untouched(t, pressedAll(t, m, "a"), "a")
	clock.wait(heldFor)
	if m = pressedAll(t, m, "a"); m.mode != modeForm || m.current.ID != allowCapability {
		t.Errorf("a on a refusal that had been read left %v on %s", m.mode, m.current.ID)
	}

	// Nor after the answer to the last call, which leads there as well.
	x = waits(t, "second")
	m = standingOn(t, looked(t, screenOf(t, overviewID, map[string]any{"detail": true})), x.Request.ID)
	if m = pressedAll(t, m, "d"); stillWaits(x) || !strings.Contains(underCursor(m), "prod/db") {
		t.Fatalf("after d the cursor is on %q", underCursor(m))
	}
	untouched(t, pressedAll(t, m, "a"), "a")
}

// It is for a decision that is a person's alone. The key that opens the row opens it, and so
// does one that an agent has too, as down any list.
func TestARowThatCameByItselfIsReadAtOnce(t *testing.T) {
	emptyHome(t)
	x, y := waits(t, "first"), waits(t, "second")
	byHand(t)
	m := standingOn(t, looked(t, screenOf(t, queueCapability, nil)), x.Request.ID)
	x.Close()
	if m = pressedAll(t, looked(t, m), "enter"); m.current.ID != "agent.show" || m.lastValues["id"] != y.Request.ID {
		t.Errorf("enter left %s of %v and says %q", m.current.ID, m.lastValues["id"], m.flash)
	}

	runBuiltin(t, "note.add", map[string]any{"title": "one", "todo": true})
	runBuiltin(t, "note.add", map[string]any{"title": "two", "todo": true})
	m = pressedAll(t, screenOf(t, "note.list", nil), "r")
	gone, _, _ := strings.Cut(underCursor(m), " ")
	runBuiltin(t, "note.rm", map[string]any{"id": []string{gone}})
	if m = pressedAll(t, m, "r"); notes(t) != 1 || strings.HasPrefix(underCursor(m), gone+" ") {
		t.Fatalf("%d notes, and the cursor is on %q", notes(t), underCursor(m))
	}
	if pressedAll(t, m, "d"); notes(t) != 0 {
		t.Error("d did not check off the note that moved up")
	}
}

// A page asked something else lists what it was asked for, by the person's own key.
func TestARowThatWasAskedForIsAnsweredAtOnce(t *testing.T) {
	emptyHome(t)
	x, y := waits(t, "first"), waits(t, "second")
	byHand(t)
	m := standingOn(t, looked(t, screenOf(t, overviewID, map[string]any{"detail": true})), x.Request.ID)
	x.Close()
	m.lastValues = map[string]any{"detail": true, "agent": "claude"}
	cmd := m.runAgain(m.lastValues)
	if m = delivered(t, m, cmd); !strings.Contains(underCursor(m), y.Request.ID) {
		t.Fatalf("the cursor is on %q", underCursor(m))
	}
	if m = pressedAll(t, m, "d"); stillWaits(y) {
		t.Errorf("d says %q", m.flash)
	}
}

// The moment is the row's: a page that is read again under it does not begin another, and the
// row's place on the page is nothing to wait for.
func TestARowThatStaysIsAnsweredAtOnce(t *testing.T) {
	emptyHome(t)
	calls := []*consent.Parked{waits(t, "first"), waits(t, "second"), waits(t, "third")}
	clock := byHand(t)
	m := looked(t, screenOf(t, queueCapability, nil))
	calls = asListed(m, calls...)
	above, x, y := calls[0], calls[1], calls[2]
	m = standingOn(t, m, x.Request.ID)
	x.Close()
	m = looked(t, m)
	clock.wait(heldFor / 2)
	above.Close()
	was := m.row
	if m = looked(t, m); !strings.Contains(underCursor(m), y.Request.ID) || m.row == was {
		t.Fatalf("the cursor is on row %d, %q, and was on %d", m.row, underCursor(m), was)
	}
	m = pressedAll(t, m, "d")
	untouched(t, m, "d")
	clock.wait(heldFor)
	if pressedAll(t, m, "d"); stillWaits(y) {
		t.Error("d did not deny a call that had been read, on a page that was read again meanwhile")
	}

	// And of one the person was on all along nothing is asked, wherever it is by now.
	calls = []*consent.Parked{waits(t, "fourth"), waits(t, "fifth")}
	m = looked(t, screenOf(t, queueCapability, nil))
	calls = asListed(m, calls...)
	above, x = calls[0], calls[1]
	m = standingOn(t, m, x.Request.ID)
	above.Close()
	was = m.row
	if m = looked(t, m); m.row == was {
		t.Fatal("the row did not move")
	}
	if pressedAll(t, m, "d"); stillWaits(x) {
		t.Error("d did not deny the call the cursor was on")
	}
}

// After an answer the row that was under it moves up, which whoever answers sees before they
// press. Another one there is not the row they saw.
func TestTheNextCallIsAnsweredAtOnceWhereItIsTheOneBelow(t *testing.T) {
	start := func(t *testing.T) (Model, []*consent.Parked) {
		emptyHome(t)
		calls := []*consent.Parked{waits(t, "first"), waits(t, "second"), waits(t, "third")}
		byHand(t)
		m := looked(t, screenOf(t, queueCapability, nil))
		calls = asListed(m, calls...)
		return pressedAll(t, standingOn(t, m, calls[0].Request.ID), "a"), calls
	}
	m, calls := start(t)
	m = pressedAll(t, m, "enter")
	if m = pressedAll(t, m, "d"); stillWaits(calls[1]) || !stillWaits(calls[2]) {
		t.Errorf("d on the call that was the next one says %q", m.flash)
	}

	// The one above it, where it is the last.
	m, calls = start(t)
	m = pressedAll(t, standingOn(t, pressedAll(t, m, "esc"), calls[2].Request.ID), "a", "enter")
	if m = pressedAll(t, m, "d"); stillWaits(calls[1]) || !stillWaits(calls[0]) {
		t.Errorf("d on the call that was above the last one says %q", m.flash)
	}

	m, calls = start(t)
	next, cmd := m.Update(pressFor("enter"))
	calls[1].Close()
	m = delivered(t, next.(Model), cmd)
	if stillWaits(calls[0]) || !strings.Contains(underCursor(m), calls[2].Request.ID) {
		t.Fatalf("the cursor is on %q", underCursor(m))
	}
	m = pressedAll(t, m, "d")
	untouched(t, m, "d")
}

// The page under the list of commands and the help goes on being read, and what comes to be
// under the cursor there is on no screen until they close. So is a row the pane was turned
// past, until its key brings it back.
func TestARowIsReadFromWhenItIsOnTheScreen(t *testing.T) {
	key := func(k string) func(*testing.T, Model) Model {
		return func(t *testing.T, m Model) Model { return pressedAll(t, m, k) }
	}
	for name, over := range map[string]func(*testing.T, Model) Model{
		"the commands": key("ctrl+k"),
		"the help":     key("?"),
		"a question":   func(_ *testing.T, m Model) Model { return m.openDialog(dialog{title: "Lock the store?"}) },
	} {
		t.Run(name, func(t *testing.T) {
			emptyHome(t)
			x, y := waits(t, "first"), waits(t, "second")
			clock := byHand(t)
			m := standingOn(t, looked(t, screenOf(t, queueCapability, nil)), x.Request.ID)
			m = over(t, m)
			x.Close()
			m = looked(t, m)
			if !strings.Contains(underCursor(m), y.Request.ID) {
				t.Fatalf("the cursor is on %q", underCursor(m))
			}
			clock.wait(time.Minute)
			m = pressedAll(t, m, "esc", "d")
			untouched(t, m, "d")
			clock.wait(heldFor)
			if pressedAll(t, m, "d"); stillWaits(y) {
				t.Error("d did not deny a call that had been read")
			}
		})
	}
	t.Run("off the pane", func(t *testing.T) {
		emptyHome(t)
		for i := range 9 {
			recordCalls(t, agentlog.Entry{Cap: "kv.get", Records: []string{fmt.Sprint("prod/db", i)}})
		}
		x, y := waits(t, "first"), waits(t, "second")
		clock := byHand(t)
		m := looked(t, screenOf(t, overviewID, map[string]any{"detail": true}))
		sized, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 16})
		m = standingOn(t, sized.(Model), x.Request.ID)
		m.viewport.GotoBottom()
		m.adrift = true
		if m.rowInSight() {
			t.Fatal("the row is on the pane")
		}
		x.Close()
		m = looked(t, m)
		clock.wait(time.Minute)
		if m = pressedAll(t, m, "d"); !strings.Contains(m.flash, "back on screen now") {
			t.Fatalf("d on a row off the screen says %q", m.flash)
		}
		m = pressedAll(t, m, "d")
		untouched(t, m, "d")
		if !stillWaits(y) {
			t.Error("the second press denied a call that had just come on the screen")
		}
	})
}

// The call's own page is one key away from its row, and the call can be gone from the list by
// the time of the way back. A queue that is opened is another matter: nothing was under the
// cursor yet.
func TestTheWayBackToAnotherRowIsNoStepToIt(t *testing.T) {
	emptyHome(t)
	x, y := waits(t, "first"), waits(t, "second")
	byHand(t)
	m := standingOn(t, pressedAll(t, looked(t, screenOf(t, queueCapability, nil)), "r"), x.Request.ID)
	beside := pressedAll(t, m, "enter")
	card := pressedAll(t, sent(t, m, tea.WindowSizeMsg{Width: splitFrom - 1, Height: 40}), "enter")
	for _, card := range []Model{beside, card} {
		if asked := pressedAll(t, card, "esc", "a"); asked.armed == nil || asked.armed.base["id"] != x.Request.ID {
			t.Errorf("a on the row that was come back to says %q", asked.flash)
		}
	}
	x.Close()

	// Beside the call's page the queue stands as it was read, and the other call comes under
	// the cursor by itself at the next look.
	kept := pressedAll(t, beside, "esc")
	if !strings.Contains(underCursor(kept), x.Request.ID) {
		t.Errorf("esc left the queue that was beside the page on %q", underCursor(kept))
	}
	if kept = looked(t, kept); !strings.Contains(underCursor(kept), y.Request.ID) {
		t.Fatalf("the look after it left the queue on %q", underCursor(kept))
	}
	untouched(t, pressedAll(t, kept, "d"), "d")

	back := pressedAll(t, card, "esc")
	if back.current.ID != queueCapability || !strings.Contains(underCursor(back), y.Request.ID) {
		t.Fatalf("esc went back to %s, on %q", back.current.ID, underCursor(back))
	}
	back = pressedAll(t, back, "d")
	untouched(t, back, "d")

	opened := pressedAll(t, looked(t, pressedAll(t, back, "esc")), "w")
	if opened.mode != modeResult || opened.current.ID != queueCapability || !strings.Contains(underCursor(opened), y.Request.ID) {
		t.Fatalf("w opened %s, on %q", opened.current.ID, underCursor(opened))
	}
	if opened = pressedAll(t, opened, "a"); opened.armed == nil {
		t.Errorf("a on the queue as it opens says %q", opened.flash)
	}
}

// A log that is read again goes to its newest call, and a there gives a grant.
func TestAKeyAllowsNothingOnACallThatWasJustRecorded(t *testing.T) {
	m := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"prod/db"}})
	clock := byHand(t)
	m = pressedAll(t, m, "r")
	recordCalls(t, agentlog.Entry{Cap: "kv.get", Records: []string{"prod/other"}})
	m = pressedAll(t, m, "r")
	if !strings.Contains(underCursor(m), "prod/other") {
		t.Fatalf("the cursor is on %q", underCursor(m))
	}
	m = pressedAll(t, m, "a")
	untouched(t, m, "a")
	clock.wait(heldFor)
	if m = pressedAll(t, m, "a"); m.mode != modeForm {
		t.Errorf("a on a call that had been read left %v and says %q", m.mode, m.flash)
	}
}

// The rows of the grants and of the locks are called by a name that several can have, and the
// one of the same name is not the one that was read. The one that was is followed.
func TestTheCursorFollowsTheRecordAndNotItsName(t *testing.T) {
	grants := func(t *testing.T, records ...string) {
		t.Helper()
		var out []grant.Grant
		for _, r := range records {
			out = append(out, grant.Grant{Target: "kv.get", Scope: r, Agent: "claude", Issued: time.Now(), Expires: time.Now().Add(time.Hour)})
		}
		if verr := grant.Save(out); verr != nil {
			t.Fatal(verr)
		}
	}
	locks := func(t *testing.T, kinds ...string) {
		t.Helper()
		held, verr := lockdown.Load()
		if verr != nil {
			t.Fatal(verr)
		}
		for _, l := range held {
			if _, _, verr := lockdown.Remove(l.Kind, l.Name); verr != nil {
				t.Fatal(verr)
			}
		}
		for _, k := range kinds {
			l, verr := lockdown.Build(k, "ci", "", "", "")
			if verr == nil {
				verr = lockdown.Add(l)
			}
			if verr != nil {
				t.Fatal(verr)
			}
		}
	}
	for name, c := range map[string]struct {
		hold               func(t *testing.T, rows ...string)
		capID              string
		first, mine, other string
		done               func(t *testing.T, m Model) bool
	}{
		"grants": {grants, "grant.list", "prod/a", "prod/b", "prod/c", func(t *testing.T, m Model) bool { return len(grantsHeld(t)) == 0 }},
		"locks": {locks, "lock.list", "agent", "credential", "operator",
			func(t *testing.T, m Model) bool { return m.armed != nil && m.armed.base["kind"] == "operator" }},
	} {
		t.Run(name, func(t *testing.T) {
			emptyHome(t)
			c.hold(t, c.mine, c.other)
			clock := byHand(t)
			m := standingOn(t, screenOf(t, c.capID, nil), c.mine)
			// The key that says when a page without a clock is read again.
			c.hold(t, c.first, c.mine, c.other)
			if m = pressedAll(t, m, "r"); !strings.Contains(underCursor(m), c.mine) {
				t.Fatalf("read again, the cursor is on %q", underCursor(m))
			}
			c.hold(t, c.other)
			if m = pressedAll(t, m, "r"); !strings.Contains(underCursor(m), c.other) {
				t.Fatalf("the cursor is on %q", underCursor(m))
			}
			m = pressedAll(t, m, "x")
			untouched(t, m, "x")
			clock.wait(heldFor)
			if m = pressedAll(t, m, "x"); !c.done(t, m) {
				t.Errorf("x on a row that had been read says %q", m.flash)
			}
		})
	}
}

// The list of commands is opened on a row as well, and names the grant by its capability.
func TestACommandDecidesNothingOnAnotherRowOfTheSameName(t *testing.T) {
	emptyHome(t)
	hold := func(record string) {
		if verr := grant.Save([]grant.Grant{{Target: "kv.get", Scope: record, Agent: "claude", Issued: time.Now(), Expires: time.Now().Add(time.Hour)}}); verr != nil {
			t.Fatal(verr)
		}
	}
	hold("prod/a")
	m := pressedAll(t, screenOf(t, "grant.list", nil), "ctrl+k", "r", "e", "v", "o", "k", "e")
	hold("prod/b")
	again := screenOf(t, "grant.list", nil).result
	again.live = true
	next, _ := m.Update(again)
	if m = next.(Model); m.commands == nil || !strings.Contains(underCursor(m), "prod/b") {
		t.Fatalf("under the list is %q", underCursor(m))
	}
	if m = pressedAll(t, m, "enter"); len(grantsHeld(t)) != 1 || !strings.Contains(m.flash, "the screen changed") {
		t.Errorf("%d grants are left, and it says %q", len(grantsHeld(t)), m.flash)
	}
}

// What was opened on a call is about that call for as long as it is open, whatever the queue
// has become: it answers no other, and says that this one is gone.
func TestWhatWasOpenedOnACallAnswersNoOther(t *testing.T) {
	for name, keys := range map[string][2][]string{
		"the question":          {{"a"}, {"enter"}},
		"the form":              {{"A"}, {"ctrl+s"}},
		"the question's A":      {{"a"}, {"A", "ctrl+s"}},
		"the page, and a":       {{"enter"}, {"a"}},
		"the page, and d":       {{"enter"}, {"d"}},
		"the page's own form":   {{"enter", "A"}, {"ctrl+s"}},
		"the page's own prompt": {{"enter", "a"}, {"enter"}},
	} {
		t.Run(name, func(t *testing.T) {
			emptyHome(t)
			x, y := waits(t, "first"), waits(t, "second")
			byHand(t)
			m := standingOn(t, looked(t, screenOf(t, queueCapability, nil)), x.Request.ID)
			m = pressedAll(t, m, keys[0]...)
			x.Close()
			m = pressedAll(t, looked(t, m), keys[1]...)
			if !stillWaits(y) {
				t.Fatal("it answered the call that came under the cursor")
			}
			if screen := unwrapped(asPlain(m)); !strings.Contains(screen, unwrapped("that call is not waiting any more")) &&
				!strings.Contains(screen, unwrapped(fmt.Sprintf("no request %q is waiting", x.Request.ID))) {
				t.Errorf("it does not say that the call is gone:\n%s", asPlain(m))
			}
			if held := grantsHeld(t); len(held) != 0 {
				t.Errorf("it issued %v", held)
			}
		})
	}
}
