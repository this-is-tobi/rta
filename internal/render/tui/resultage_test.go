package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// How old an answer is, which a page that is only read once does not show: it looks the
// same a second after it came and at the end of the afternoon.

// opensUsage is the page of share.usage, which is read once.
func (sc *screen) opensUsage() {
	sc.t.Helper()
	sc.start(sc.m.startRun(mustCap(sc.t, sc.m.reg, "share.usage"), nil, false))
	sc.passes(time.Second)
	if sc.m.mode != modeResult || sc.m.result.err != nil {
		sc.t.Fatalf("mode %v with %v, want the page", sc.m.mode, sc.m.result.err)
	}
}

func TestAPageReadOnceSaysHowOldItIsOnceItIsNotFresh(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
		defer sc.ends(s)
		sc.opensUsage()
		if got := lineOver(sc.m); strings.Contains(got, "ago") || strings.Contains(got, "just now") {
			t.Fatalf("on a fresh answer the line reads %q", got)
		}
		sc.passes(freshFor - 5*time.Second)
		if got := lineOver(sc.m); strings.Contains(got, "ago") {
			t.Errorf("seconds before it stops being fresh the line reads %q", got)
		}
		for _, tc := range []struct {
			after time.Duration
			want  string
		}{{10 * time.Second, "1m ago"}, {2 * time.Minute, "3m ago"}, {2 * time.Hour, "2h ago"}} {
			sc.passes(tc.after)
			if got, want := lineOver(sc.m), "1 of 1 row · row 1/1 · "+tc.want; got != want {
				t.Errorf("%s later the line reads %q, want %q", tc.after, got, want)
			}
		}
		sc.press("r")
		sc.passes(time.Second)
		if got := lineOver(sc.m); strings.Contains(got, "ago") {
			t.Errorf("run again, the line reads %q", got)
		}
	})
}

// A preview is an answer too, and what it would do was read when it came: enter on one
// left open over lunch is consent to what it said then.
func TestAPreviewSaysHowOldItIs(t *testing.T) {
	var runs []bool
	c := wipe(&runs)
	m := confirmModel(t, c)
	next, _ := m.Update(previewOf(t, m.startConfirm(c, map[string]any{"target": "db1"})))
	m = lookedAgain(t, next.(Model))
	if got := lineOver(m); got != "destructive" {
		t.Errorf("over a fresh preview the line reads %q", got)
	}
	m.result.at = m.result.at.Add(-40 * time.Minute)
	if got, want := lineOver(lookedAgain(t, m)), "destructive · 40m ago"; got != want {
		t.Errorf("over one of forty minutes the line reads %q, want %q", got, want)
	}
}

// The clock a program measures with stands still while a laptop sleeps, and an answer
// left open overnight was a minute old in the morning.
func TestTheAgeOfAnAnswerCountsTheTimeTheMachineSlept(t *testing.T) {
	m := onResult(t, view.Text{Body: "done"})
	if at := m.result.at; at.IsZero() || at != at.Round(0) {
		t.Errorf("the answer is stamped %v, want a time of the wall clock alone", at)
	}
}

// How old it is goes before what the reader did to the answer, and after how much of it
// there is.
func TestTheAgeOutlastsTheOrder(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Safety: plugin.Read}
	files := view.Table{Columns: []view.Column{{Name: "Path"}, {Name: "Size", Kind: view.KindBytes}}, Rows: [][]string{{"a", "1"}, {"b", "2"}}}
	m := Model{current: c, mode: modeResult, result: resultMsg{cap: c, view: files, raw: files, returned: files,
		at: time.Now().Add(-3*time.Minute - time.Second), lens: lens{order: tableOrder{column: "Size", desc: true}}}}
	for width, want := range map[int]string{
		120: "2 of 2 rows · row 1/2 · 3m ago · sorted by Size, largest first",
		80:  "2 of 2 rows · row 1/2 · 3m ago · sorted by Size, largest first",
		36:  "2 of 2 rows · row 1/2 · 3m ago",
	} {
		if got := lineAt(m, width); got != want {
			t.Errorf("at %d columns the line reads %q, want %q", width, got, want)
		}
	}
}
