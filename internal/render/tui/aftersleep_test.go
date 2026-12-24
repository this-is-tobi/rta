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
