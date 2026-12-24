package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

func memAt(pct float64) view.KeyValue {
	return view.KeyValue{
		Pairs:   []view.Pair{{Key: "mem", Value: "used", Figure: "mem_percent"}, {Key: "host", Value: "box"}},
		Numbers: map[string]float64{"mem_percent": pct},
	}
}

// Each answer adds its reading of every figure its lines name, oldest first,
// and an answer that failed adds nothing and takes nothing away: the tile is
// drawn from its last good answer, with the readings that led to it.
func TestATileKeepsTheReadingsOfItsFiguresAcrossItsAnswers(t *testing.T) {
	now := time.Now()
	r := answeredWith(returned{}, memAt(10), nil, now)
	r = answeredWith(r, memAt(20), nil, now)
	failed := answeredWith(r, nil, timedOut(), now)
	r = answeredWith(failed, memAt(30), nil, now)
	if got := r.trend["mem_percent"]; !slices.Equal(got, []float64{10, 20, 30}) {
		t.Errorf("readings = %v, want [10 20 30]", got)
	}
	if got := failed.trend["mem_percent"]; !slices.Equal(got, []float64{10, 20}) {
		t.Errorf("a failed answer's readings = %v, want the two before it", got)
	}
}

// What a tile held before an answer is a value a copy of the model may still
// read, so an answer never writes into the readings it was given.
func TestAnAnswerDoesNotWriteIntoTheReadingsBeforeIt(t *testing.T) {
	now := time.Now()
	r := returned{}
	for _, pct := range []float64{1, 2, 3} {
		r = answeredWith(r, memAt(pct), nil, now)
	}
	a := answeredWith(r, memAt(40), nil, now)
	b := answeredWith(r, memAt(50), nil, now)
	if a.trend["mem_percent"][3] != 40 || b.trend["mem_percent"][3] != 50 || len(r.trend["mem_percent"]) != 3 {
		t.Errorf("answers shared their readings: before %v, a %v, b %v",
			r.trend["mem_percent"], a.trend["mem_percent"], b.trend["mem_percent"])
	}
}

// A tile on the screen all day keeps a window, not the day.
func TestATileKeepsAWindowOfReadings(t *testing.T) {
	now := time.Now()
	r := returned{}
	for i := range trendKeep + 10 {
		r = answeredWith(r, memAt(float64(i)), nil, now)
	}
	got := r.trend["mem_percent"]
	if len(got) != trendKeep || got[len(got)-1] != trendKeep+9 || got[0] != 10 {
		t.Errorf("kept %d readings from %v to %v, want the latest %d", len(got), got[0], got[len(got)-1], trendKeep)
	}
}

// A figure an answer no longer names has nothing to continue, and a masked line
// has no figure to read: its number is the value in another form.
func TestAFigureTheAnswerDropsOrMasksIsNotKept(t *testing.T) {
	now := time.Now()
	r := answeredWith(returned{}, memAt(10), nil, now)
	r = answeredWith(r, view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "box"}}}, nil, now)
	if len(r.trend) != 0 {
		t.Errorf("a dropped figure kept its readings: %v", r.trend)
	}
	masked := memAt(10)
	masked.Redacted = []string{"mem"}
	if r := answeredWith(returned{}, masked, nil, now); len(r.trend) != 0 {
		t.Errorf("a masked line's figure was read: %v", r.trend)
	}
	if r := answeredWith(returned{}, view.Text{Body: "up"}, nil, now); len(r.trend) != 0 {
		t.Errorf("a text answer has readings: %v", r.trend)
	}
}

// The readings reach the panel: a tile answered four times draws them beside
// the bar, and a tile answered once draws how full it is and no trend.
func TestATileDrawsTheTrendOfItsFigure(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{nil}, answer: memAt(10)}
	m := answered(t, script, time.Minute)
	if body := plain(drawn(m, 60)); !strings.Contains(body, "━─────────") || strings.ContainsAny(body, "▁▂▃▄▅▆▇") {
		t.Errorf("one reading of 10 is not a bar alone:\n%s", body)
	}
	for _, pct := range []float64{40, 70, 100} {
		script.answer = memAt(pct)
		m = askedAgain(t, m)
	}
	if body := plain(drawn(m, 60)); !strings.Contains(body, "━━━━━━━━━━  ▁▃▅▇") {
		t.Errorf("the panel draws no trend of 10, 40, 70, 100:\n%s", body)
	}
}
