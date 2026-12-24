package tui

import (
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The lid was closed overnight on a tile that runs every two hours. It is due when the
// machine wakes and not in two hours of its being awake, and until it has run its answer
// is last night's and says so.
func TestTheTimeAsleepCountsForATile(t *testing.T) {
	const pace = 2 * time.Hour
	m := launched(t, &scriptedRuns{errs: []*view.Error{nil}}, pace)
	opened := time.Now()
	if m.tiles[1].due(testenv.Slept(t, opened, pace-time.Minute)) {
		t.Error("a tile left unrun at launch is due before its pace is up")
	}
	if !m.tiles[1].due(testenv.Slept(t, opened, pace+time.Minute)) {
		t.Error("a tile left unrun at launch waits for two hours of the machine being awake")
	}

	fired := time.Now()
	m.tiles[1].lastFired, m.tiles[1].notBefore = fired, time.Time{}
	if m.tiles[1].due(testenv.Slept(t, fired, pace-time.Minute)) {
		t.Error("a tile is due before its pace is up")
	}
	if !m.tiles[1].due(testenv.Slept(t, fired, pace)) {
		t.Error("a tile is not run again after a night asleep")
	}

	m = askedAgain(t, launched(t, &scriptedRuns{errs: []*view.Error{nil}}, pace))
	r := rawOf(m)
	if kept := keepAnswer(m.tiles[1], r, testenv.Slept(t, r.at, 2*pace-time.Minute)); kept != nil {
		t.Error("an answer is drawn as an old one before its time")
	}
	if kept := keepAnswer(m.tiles[1], r, testenv.Slept(t, r.at, 2*pace+time.Minute)); kept == nil || kept.failed {
		t.Errorf("the answer from before the night is drawn as today's (%+v)", kept)
	}
}

// The first thing a laptop does awake is run what is due, with its network still down. A
// tile that failed is asked again before its pace, twice as long after each time, and is
// back at its pace once it has answered.
func TestATileThatFailedIsAskedAgainSoonerThanItsPace(t *testing.T) {
	const pace = 3 * time.Minute
	script := &scriptedRuns{errs: []*view.Error{timedOut(), timedOut(), timedOut(), timedOut(), nil, timedOut()}}
	m := launched(t, script, pace)
	for i, want := range []time.Duration{firstRetry, 2 * firstRetry, 4 * firstRetry, pace, pace, firstRetry} {
		m = askedAgain(t, m)
		tl := m.tiles[1]
		tl.lastFired = time.Now()
		if tl.wait() != want {
			t.Errorf("after run %d the next is in %v, want %v", i+1, tl.wait(), want)
		}
		if tl.due(tl.lastFired.Add(want-time.Second)) || !tl.due(tl.lastFired.Add(want)) {
			t.Errorf("after run %d the tile is not due in %v", i+1, want)
		}
	}
	m.tiles[1].failed = 400
	if got := m.tiles[1].wait(); got != pace {
		t.Errorf("a tile that failed all day waits %v, want its pace", got)
	}
	// The screen made again, as after an edit of the dashboard, asks the same question.
	again := m.tiles[1]
	again.failed = 0
	if again.takeOver(m.tiles[1]); again.failed != 400 {
		t.Errorf("made again, the tile has failed %d times", again.failed)
	}
	if m.tiles[1].resume(); m.tiles[1].failed != 0 {
		t.Error("a tile somebody asked for again goes on as one that failed")
	}
}

// Asked sooner, a credential that was refused is refused sooner, which is how an account
// gets locked; and a tile with nothing here to ask about has answered.
func TestWhatAskingSoonerCannotMendIsNotAskedSooner(t *testing.T) {
	const pace = 10 * time.Minute
	for name, err := range map[string]*view.Error{
		"a refused credential": refused(),
		"nothing to ask about": view.Errorf("db.none", "no database here").WithAbsent("no database here"),
	} {
		m := askedAgain(t, launched(t, &scriptedRuns{errs: []*view.Error{err}}, pace))
		if got := m.tiles[1].wait(); got != pace {
			t.Errorf("%s: the tile is asked again in %v, want its pace", name, got)
		}
	}
}
