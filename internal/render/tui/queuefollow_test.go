package tui

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
)

// parkAnother parks a call beside the others, in the data directory of the test.
func parkAnother(t *testing.T, title string) string {
	t.Helper()
	p, err := consent.Ask(consent.Call{
		Cap: "note.add", Safety: "write", Agent: "claude", Args: map[string]any{"title": title}, Sent: map[string]any{"title": title}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request.ID
}

// looked is m once the queue was looked at and everything that came of it has landed.
func looked(t *testing.T, m Model) Model {
	t.Helper()
	next, cmd := m.Update(waitingMsg{calls: readWaiting(), once: true})
	return delivered(t, next.(Model), cmd)
}

// runsOf is how many runs a look at the queue starts.
func runsOf(t *testing.T, m Model) (Model, int) {
	t.Helper()
	next, cmd := m.Update(waitingMsg{calls: readWaiting(), once: true})
	runs := 0
	for _, msg := range answers(cmd) {
		if _, ok := msg.(resultMsg); ok {
			runs++
		}
	}
	return next.(Model), runs
}

// The line above the screen looks at the queue on a clock of its own, and a call that
// parked was on it for seconds over a page that said nothing was waiting. The agent page
// is not a live one, and went on saying so.
func TestThePageOfTheQueueFollowsTheLineAboveIt(t *testing.T) {
	for name, page := range map[string]struct {
		capID  string
		values map[string]any
	}{
		"the queue":      {queueCapability, nil},
		"the agent page": {overviewID, map[string]any{"detail": true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			m := looked(t, screenOf(t, page.capID, page.values))
			if !strings.Contains(plain(m.viewport.GetContent()), "nothing is waiting") {
				t.Fatalf("the page opened on\n%s", plain(m.viewport.GetContent()))
			}
			id := parkAnother(t, "second")
			m = looked(t, m)
			if text := plain(m.viewport.GetContent()); !strings.Contains(text, id) || strings.Contains(text, "nothing is waiting") {
				t.Errorf("a call waits, and the page says\n%s", text)
			}
			if _, runs := runsOf(t, m); runs != 0 {
				t.Errorf("a look that found the same calls read the page again %d times", runs)
			}
		})
	}
}

// The other way round after an answer: the page is read again at once, and the line went on
// counting the call until its next look.
func TestTheLineFollowsAnAnswerGivenOnThePage(t *testing.T) {
	for key, answer := range map[string][]string{"approved": {"a", "enter"}, "denied": {"d"}} {
		t.Run(key, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			parkAnother(t, "first")
			m := looked(t, screenOf(t, queueCapability, nil))
			if len(m.waiting) != 1 {
				t.Fatalf("%d calls on the line", len(m.waiting))
			}
			for _, k := range answer {
				next, cmd := m.Update(pressFor(k))
				m = delivered(t, next.(Model), cmd)
			}
			if !strings.Contains(plain(m.viewport.GetContent()), "nothing is waiting") || len(m.waiting) != 0 || m.banner != 0 {
				t.Errorf("the line counts %d calls over\n%s", len(m.waiting), plain(m.viewport.GetContent()))
			}
		})
	}
}

// What a person is in the middle of is as it was: the question, which still answers the call
// it named, the row under the cursor, and what is typed in a filter, in the command list and
// in a form.
func TestAQueueThatMovesDisturbsNothing(t *testing.T) {
	start := func(t *testing.T) (Model, string) {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		parkAnother(t, "first")
		id := parkAnother(t, "second")
		m := looked(t, screenOf(t, queueCapability, nil))
		for range 4 {
			if cur, on := m.cursorIn(m.result.raw); on && cur.table.Rows[cur.row][0] == id {
				return m, id
			}
			m = press(t, m, "down")
		}
		t.Fatal("no row holds the second call")
		return m, id
	}
	typed := func(t *testing.T, m Model, keys ...string) Model {
		for _, k := range keys {
			next, cmd := m.Update(pressFor(k))
			m = delivered(t, next.(Model), cmd)
		}
		return m
	}
	onRow := func(t *testing.T, m Model, id string) {
		t.Helper()
		if cur, on := m.cursorIn(m.result.raw); !on || cur.table.Rows[cur.row][0] != id {
			t.Errorf("the cursor left the row it was on")
		}
	}
	t.Run("a question", func(t *testing.T) {
		m, id := start(t)
		m = press(t, m, "a")
		line := barOf(m)
		parkAnother(t, "third")
		m = looked(t, m)
		if m.armed == nil || m.armed.base["id"] != id || barOf(m) != line {
			t.Fatalf("the question was\n%s\nand is\n%s", line, barOf(m))
		}
		onRow(t, m, id)
		if len(m.waiting) != 3 || len(walkedLists(m.result.raw)[0].table.Rows) != 3 {
			t.Errorf("the page under the question was not read again")
		}
		typed(t, m, "enter")
		if _, waits := consent.Find(id); waits {
			t.Error("enter did not answer the call the question named")
		}
	})
	t.Run("a filter", func(t *testing.T) {
		m, id := start(t)
		m = typed(t, m, "/", "n", "o")
		parkAnother(t, "third")
		m = looked(t, m)
		if !m.filter.open || !strings.Contains(plain(m.View().Content), "no") {
			t.Error("the filter that was being typed is gone")
		}
		onRow(t, m, id)
	})
	t.Run("the command list", func(t *testing.T) {
		m, _ := start(t)
		m = typed(t, m, "ctrl+k", "n", "o")
		parkAnother(t, "third")
		if m = looked(t, m); m.commands == nil {
			t.Error("the command list closed")
		}
	})
	t.Run("a form", func(t *testing.T) {
		m, _ := start(t)
		m = typed(t, m, "A", "9")
		was := m.form.state()
		parkAnother(t, "third")
		after, runs := runsOf(t, m)
		if after.mode != modeForm || runs != 0 || !maps.Equal(after.form.state(), was) {
			t.Fatalf("mode %v, %d runs, boxes %v, were %v", after.mode, runs, after.form.state(), was)
		}
		// And the page that comes back catches up, though no call came since.
		after.mode, after.form = modeResult, nil
		after.current = mustCap(t, after.reg, queueCapability)
		if _, runs := runsOf(t, after); runs != 1 {
			t.Errorf("the page behind the form was read again %d times", runs)
		}
	})
	t.Run("the form of the queue itself", func(t *testing.T) {
		m, _ := start(t)
		c := mustCap(t, m.reg, queueCapability)
		m.mode, m.form = modeForm, m.runForm(c, c.Inputs, nil, nil)
		parkAnother(t, "third")
		if after, runs := runsOf(t, m); after.mode != modeForm || runs != 0 {
			t.Errorf("mode %v, %d runs under the form", after.mode, runs)
		}
	})
}

// Two calls can say the same to the last word, and one of them in the other's place is
// another queue. And a look out of turn arms no look of its own, or each answer would leave
// one more clock running.
func TestALookOutOfTurnArmsNoOther(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	ask := consent.Call{Cap: "note.add", Safety: "write", Agent: "claude", Args: map[string]any{"title": "one"}, Why: "no active grant"}
	first, err := consent.Ask(ask, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	m := looked(t, screenOf(t, queueCapability, nil))
	if next, cmd := m.Update(waitingMsg{calls: readWaiting(), once: true}); cmd != nil || next.(Model).queueMoved {
		t.Error("the same queue read out of turn started something")
	}
	if _, cmd := m.Update(waitingMsg{calls: readWaiting()}); cmd == nil {
		t.Error("a look in its turn armed no other")
	}
	first.Close()
	again, err := consent.Ask(ask, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	if _, runs := runsOf(t, m); runs != 1 {
		t.Error("another call that says the same was taken for the one before")
	}
}

// The queue of another server is not this machine's, and reading it is a call that server
// answers.
func TestAQueueReadFromAServerDoesNotFollowThisMachines(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	m := looked(t, screenOf(t, queueCapability, nil))
	m.lastValues = map[string]any{"server": "lab"}
	parkAnother(t, "first")
	if _, runs := runsOf(t, m); runs != 0 {
		t.Errorf("the queue of lab was read %d times for a call that waits here", runs)
	}
}

// A says that it is A where it has nothing to act on, and not the key it is the capital of.
func TestARefusedKeyIsTheOneThatWasPressed(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	empty := screenOf(t, queueCapability, nil)
	for key, want := range map[string]string{"a": "a approve acts on a highlighted row", "A": "A approve for a while acts on a highlighted row"} {
		if got := press(t, empty, key).flash; !strings.HasPrefix(got, want) {
			t.Errorf("%s on an empty queue says %q, want %q", key, got, want)
		}
	}

	page := looked(t, screenOf(t, overviewID, map[string]any{"detail": true}))
	if got := press(t, page, "A").flash; !strings.HasPrefix(got, "A approve for a while acts on ") {
		t.Errorf("A on the agent page with nothing waiting says %q", got)
	}

	// On a row of the list beside it, whose own `a` issues a grant.
	if err := agentlog.Append(agentlog.Entry{Agent: "claude", Cap: "kv.get", Records: []string{"db"}, Outcome: agentlog.Refused,
		Auth: agentlog.Blocked, Code: "core.grant.required"}); err != nil {
		t.Fatal(err)
	}
	parkAnother(t, "first")
	page = looked(t, page)
	walked := walkedLists(page.result.raw)
	at := slices.IndexFunc(walked, func(l rowCursor) bool { return l.section != "waiting" && len(l.table.Rows) > 0 })
	if at < 0 {
		t.Fatal("the page has no other list with a row")
	}
	const want = "A approve for a while acts on a row of Waiting on you; the cursor is in Needs your grant"
	if got := press(t, page.standOn(walked[at].section, 0), "A").flash; got != want {
		t.Errorf("A on a row of %s says %q", walked[at].section, got)
	}
}

// The agent page opens the queue with a `w` of its own, so that esc comes back to it. The
// line over it said to leave the page for a key that works there.
func TestTheLineOverTheAgentPageNamesItsOwnKey(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	parkAnother(t, "first")
	m := looked(t, screenOf(t, overviewID, map[string]any{"detail": true}))
	if line := plain(m.bannerLine()); !strings.Contains(line, "— w to answer") {
		t.Errorf("over the agent page the line says %q", line)
	}
	if next := press(t, m, "w"); next.current.ID != queueCapability {
		t.Errorf("w on the agent page opened %s", next.current.ID)
	}
	if line := plain(press(t, m, "/").bannerLine()); !strings.Contains(line, "esc, then w") {
		t.Errorf("with the filter box open the line says %q", line)
	}
}
