package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/theme/themetest"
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

// refuses is the host answering with that and with nothing else, nil for its answer.
func (s *shares) refuses(host string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrong = map[string]error{host: err}
}

// watched is the live page of share.queue on site0 with a few refreshes behind it.
func watched(t *testing.T, s *shares, values map[string]any) *screen {
	t.Helper()
	sc := opened(t, s, sites(1), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
	sc.moves(site(0))
	sc.opensWith(values)
	sc.passes(20 * time.Second)
	return sc
}

const liveLine = "from site0 · 1 of 1 row · row 1/1 · live"

// A page that refreshes itself looked like one that does not: whether to press r was
// something to know of the capability.
func TestAPageThatRefreshesItselfSaysSo(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := watched(t, s, nil)
		defer sc.ends(s)
		if got := lineOver(sc.m); got != liveLine {
			t.Errorf("the line reads %q, want %q", got, liveLine)
		}
		sc.passes(10 * time.Minute)
		if got := lineOver(sc.m); got != liveLine {
			t.Errorf("ten minutes on the line reads %q, want %q", got, liveLine)
		}
		sc.press("esc")
		sc.opensUsage()
		if got := lineOver(sc.m); strings.Contains(got, "live") {
			t.Errorf("over a page that is read once the line reads %q", got)
		}
	})
}

// A refresh that failed took the rows down for an error page, for as long as the next
// ones failed: what the page last knew was gone the moment it was all there was to go by.
func TestALivePageWhoseRefreshFailsKeepsItsRowsAndSaysHowOldTheyAre(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := watched(t, s, nil)
		defer sc.ends(s)
		s.refuses(siteHost(0, 0), view.Errorf("share.refused", "the share refused the connection"))
		sc.passes(2 * tileRefreshInterval)
		if sc.m.mode != modeResult || sc.m.result.err != nil {
			t.Fatalf("mode %v with %v, want the rows kept", sc.m.mode, sc.m.result.err)
		}
		if got, want := lineOver(sc.m), "from site0 · 1 of 1 row · row 1/1 · refresh failed"; got != want {
			t.Errorf("seconds after it failed the line reads %q, want %q", got, want)
		}
		if sc.m.flashBad != "the share refused the connection" || sc.m.flash != sc.m.flashBad {
			t.Errorf("the footer says %q, want why", sc.m.flash)
		}
		before := s.started("")
		sc.passes(3 * time.Minute)
		if got := s.started("") - before; got < 30 {
			t.Errorf("in three minutes the page was refreshed %d times, want it to go on trying", got)
		}
		const old = "refresh failed, last answer 3m ago"
		if got := lineOver(sc.m); !strings.HasSuffix(got, old) {
			t.Errorf("three minutes on the line reads %q, want it to end in %q", got, old)
		}
		if got, want := themetest.ColourBefore(t, sc.m.viewport.GetContent(), old), themetest.ColourOf(theme.WarnText); got != want {
			t.Errorf("it is drawn in %s, want the warning colour %s", got, want)
		}
		s.refuses("", nil)
		sc.passes(2 * tileRefreshInterval)
		if got := lineOver(sc.m); got != liveLine {
			t.Errorf("refreshed again the line reads %q, want %q", got, liveLine)
		}
		if sc.m.flash != "" {
			t.Errorf("and the footer still says %q", sc.m.flash)
		}
	})
}

// r is the person asking, and is answered with the whole of the refusal: its hint and its
// code are on no line. What refreshes itself behind it goes on, and brings the rows back.
func TestTheRefreshKeyShowsTheWholeOfARefusalOnALivePage(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := watched(t, s, nil)
		defer sc.ends(s)
		s.refuses(siteHost(0, 0), view.Errorf("share.refused", "the share refused the connection"))
		sc.passes(2 * tileRefreshInterval)
		sc.press("r")
		sc.passes(4 * tileRefreshInterval)
		if sc.m.result.err == nil || !strings.Contains(plain(sc.m.viewport.GetContent()), "the share refused the connection") {
			t.Fatalf("the pane holds %q, want the refusal", plain(sc.m.viewport.GetContent()))
		}
		s.refuses("", nil)
		sc.passes(2 * tileRefreshInterval)
		if got := lineOver(sc.m); got != liveLine {
			t.Errorf("the line reads %q, want %q", got, liveLine)
		}
	})
}

// The rows of one environment are no answer of another that refuses: kept, they stood
// for as long as it did, on a page that would say nothing of it but a word.
func TestARefusalOfAnotherEnvironmentTakesTheRowsDown(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := watched(t, s, nil)
		defer sc.ends(s)
		s.refuses(siteHost(1, 0), view.Errorf("share.refused", "the share refused the connection"))
		switchTo(t, site(1))
		sc.passes(2 * tileRefreshInterval)
		if sc.m.result.err == nil {
			t.Fatalf("the page still holds %v under %q", sc.m.result.view, lineOver(sc.m))
		}
		switchTo(t, site(0))
		sc.passes(2 * tileRefreshInterval)
		if got := lineOver(sc.m); got != liveLine {
			t.Errorf("back on the first the line reads %q, want %q", got, liveLine)
		}
	})
}

// A refresh that is out says nothing, and one that never comes back is no failure: the
// rows are as old as they are, and there is no answer yet.
func TestALivePageWhoseRefreshHangsSaysThereIsNoAnswer(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := watched(t, s, nil)
		defer sc.ends(s)
		s.goDown(siteHost(0, 0))
		sc.passes(overdueAfter() + 2*time.Minute)
		if got, want := lineOver(sc.m), "no answer yet, last answer 3m ago"; !strings.HasSuffix(got, want) {
			t.Errorf("the line reads %q, want it to end in %q", got, want)
		}
		s.comeBack(siteHost(0, 0))
		sc.passes(2 * tileRefreshInterval)
		if got := lineOver(sc.m); got != liveLine {
			t.Errorf("once it came back the line reads %q, want %q", got, liveLine)
		}
	})
}

// A refresh that has nowhere to go is one that failed.
func TestALivePageWhoseConnectionIsGoneSaysTheRefreshFailed(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := watched(t, s, picks(site(1)))
		defer sc.ends(s)
		var held config.Connection
		editProfile(t, site(1), func(p *config.Profile) { held = p.Plugins["share"]; delete(p.Plugins, "share") })
		sc.passes(2 * tileRefreshInterval)
		if got := lineOver(sc.m); !strings.HasSuffix(got, "refresh failed") || sc.m.result.err != nil {
			t.Errorf("the line reads %q over %v", got, sc.m.result.err)
		}
		if sc.m.flashBad == "" {
			t.Error("the footer does not say why")
		}
		editProfile(t, site(1), func(p *config.Profile) { p.Plugins = map[string]config.Connection{"share": held} })
		sc.passes(2 * tileRefreshInterval)
		if got := lineOver(sc.m); !strings.HasSuffix(got, "live") || sc.m.flash != "" {
			t.Errorf("with the connection back the line reads %q and the footer %q", got, sc.m.flash)
		}
	})
}

// That the rows are not refreshed is kept at any width, in fewer words where there is
// less room, and that they are goes before the order they are in.
func TestAFailedRefreshIsSaidWhateverTheWidth(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Safety: plugin.Read, Live: true}
	files := view.Table{Columns: []view.Column{{Name: "Path"}, {Name: "Size", Kind: view.KindBytes}}, Rows: [][]string{{"a", "1"}, {"b", "2"}}}
	page := resultMsg{cap: c, view: files, raw: files, returned: files,
		lens: lens{order: tableOrder{column: "Size", desc: true}}}
	failed := page
	failed.at, failed.missed = time.Now().Add(-3*time.Minute-time.Second), view.Errorf("share.refused", "refused")
	for name, tc := range map[string]struct {
		result resultMsg
		want   map[int]string
	}{
		"live": {page, map[int]string{
			120: "2 of 2 rows · row 1/2 · live · sorted by Size, largest first",
			80:  "2 of 2 rows · row 1/2 · live · sorted by Size, largest first",
			36:  "2 of 2 rows · row 1/2 · live",
		}},
		"failed": {failed, map[int]string{
			120: "2 of 2 rows · row 1/2 · refresh failed, last answer 3m ago · sorted by Size, largest first",
			80:  "2 of 2 rows · row 1/2 · refresh failed, last answer 3m ago",
			36:  "refresh failed, last answer 3m ago",
			30:  "refresh failed",
			16:  "refresh failed",
			12:  "failed",
		}},
	} {
		m := Model{current: c, mode: modeResult, result: tc.result}
		for width, want := range tc.want {
			if got := lineAt(m, width); got != want {
				t.Errorf("%s at %d columns: the line reads %q, want %q", name, width, got, want)
			}
		}
	}
}

// The border said of every answer how many milliseconds it had taken, which is nothing
// to a person who did not wait for it.
func TestTheLineSaysHowLongACallTookOnlyWhenItWasSlow(t *testing.T) {
	const titles = "Files › About the disk they are on"
	c := plugin.Capability{ID: "x.y", Safety: plugin.Read}
	page := view.Sections{Items: []view.Section{
		{ID: "files", Title: "Files", View: view.Text{Body: "none"}},
		{ID: "about", Title: "About the disk they are on", View: view.Text{Body: "ext4"}},
	}}
	for took, want := range map[time.Duration]map[int]string{
		12 * time.Millisecond:           {120: titles, 80: titles, 36: titles},
		slowFrom - time.Millisecond:     {120: titles, 80: titles, 36: titles},
		slowFrom:                        {120: titles + " · took 2s", 80: titles + " · took 2s", 36: titles},
		72*time.Second + time.Second/10: {120: titles + " · took 1m12s", 80: titles + " · took 1m12s", 36: titles},
	} {
		m := Model{current: c, mode: modeResult, width: 100, height: 30, result: resultMsg{cap: c, view: page, elapsed: took}}
		for width, line := range want {
			if got := lineAt(m, width); got != line {
				t.Errorf("after %s at %d columns the line reads %q, want %q", took, width, got, line)
			}
		}
		if head, _, _ := strings.Cut(plain(m.resultView()), "\n"); strings.Contains(head, "took") || strings.Contains(head, "ms") {
			t.Errorf("after %s the border says it too: %q", took, head)
		}
	}
}

// A refusal has no line over it, and how long it took is half of what it says: a call
// that ran into its deadline and one that was turned away at the door read the same.
func TestTheBorderOfARefusalSaysHowLongItTookWhenItWasSlow(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Safety: plugin.Destructive}
	for took, want := range map[time.Duration]string{31 * time.Second: "took 31s", 12 * time.Millisecond: ""} {
		m := Model{current: c, mode: modeResult, width: 100, height: 30,
			result: resultMsg{cap: c, err: view.Errorf("x.y.failed", "no answer"), elapsed: took}}
		for name, page := range map[string]string{"the page": m.resultView(), "the preview": m.confirmView()} {
			head, _, _ := strings.Cut(plain(page), "\n")
			if want != "" && !strings.Contains(head, " "+want+" ") || want == "" && (strings.Contains(head, "took") || strings.Contains(head, "ms")) {
				t.Errorf("after %s the border of %s reads %q, want %q in it", took, name, head, want)
			}
		}
	}
}
