package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Runs that do not come back: a handler that waits on something which takes no context
// stands there past every deadline, and what the screen starts by itself must not pile up
// behind it.
//
// Each of these runs the model as the program does, in a bubble with a clock of its own
// (synctest): minutes pass at once, and what is still blocked at the end of them is what
// would be blocked.

// shares is share.usage and share.queue, which answer with the host they are about, and
// wait for as long as that host is down whatever their context says, as a statfs on a
// share whose server has gone does.
type shares struct {
	mu   sync.Mutex
	down map[string]chan struct{}
	// runs is every run in the order they were started, by host; out is how many of each
	// have not come back.
	runs []string
	out  map[string]int
	// late is what a run that was held says once its host is back, nil for its answer, and
	// wrong what each host answers instead, at once.
	late  error
	wrong map[string]error
}

func newShares(down ...string) *shares {
	s := &shares{down: map[string]chan struct{}{}, out: map[string]int{}}
	s.goDown(down...)
	return s
}

func (s *shares) goDown(hosts ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range hosts {
		s.down[h] = make(chan struct{})
	}
}

// comeBack lets every run that waits for the hosts go, and those to come not wait.
func (s *shares) comeBack(hosts ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range hosts {
		if gate := s.down[h]; gate != nil {
			close(gate)
			delete(s.down, h)
		}
	}
}

func (s *shares) allBack() {
	s.mu.Lock()
	hosts := make([]string, 0, len(s.down))
	for h := range s.down {
		hosts = append(hosts, h)
	}
	s.mu.Unlock()
	s.comeBack(hosts...)
}

func (s *shares) run(_ context.Context, req plugin.Request) (view.View, error) {
	host := req.String("host")
	s.mu.Lock()
	gate := s.down[host]
	s.runs = append(s.runs, host)
	s.out[host]++
	s.mu.Unlock()
	if gate != nil {
		<-gate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.out[host]--
	if gate != nil && s.late != nil {
		return nil, s.late
	}
	if err := s.wrong[host]; err != nil {
		return nil, err
	}
	return view.Table{Columns: []view.Column{{Name: "Host"}, {Name: "Runs"}},
		Rows: [][]string{{host, fmt.Sprintf("%d runs", len(s.runs))}}}, nil
}

// started is how many runs about host there have been, waiting how many of them have not
// come back, and "" is every host.
func (s *shares) started(host string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if host == "" {
		return len(s.runs)
	}
	n := 0
	for _, h := range s.runs {
		if h == host {
			n++
		}
	}
	return n
}

func (s *shares) waiting() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, out := range s.out {
		n += out
	}
	return n
}

func (s *shares) plugin() plugin.Plugin {
	host := []plugin.Field{{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}}
	return plugin.Plugin{Name: "share", Summary: "shares", Capabilities: []plugin.Capability{
		{ID: "share.usage", Summary: "usage", Safety: plugin.Read, Inputs: host, Run: s.run},
		{ID: "share.queue", Summary: "queue", Safety: plugin.Read, Live: true, Inputs: host, Run: s.run},
	}}
}

// screen is the program as Bubble Tea runs it: every command on a goroutine of its own
// that nothing waits for, and what they return handed to the model one at a time.
type screen struct {
	t    *testing.T
	m    Model
	msgs chan tea.Msg
	over chan struct{}
}

// opened is the TUI on its dashboard, a minute after it was started.
func opened(t *testing.T, s *shares, cfg config.Config, dash config.Dashboard) *screen {
	t.Helper()
	sc := &screen{t: t, m: pinnedModel(t, cfg, dash, s.plugin()), msgs: make(chan tea.Msg), over: make(chan struct{})}
	sc.start(sc.m.Init())
	sc.passes(time.Minute)
	return sc
}

// ends lets go of everything still blocked and sees the last clock out, since a bubble has
// to be left empty.
func (sc *screen) ends(s *shares) {
	close(sc.over)
	s.allBack()
	time.Sleep(time.Hour)
}

func (sc *screen) start(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, sub := range msg {
				sc.start(sub)
			}
		default:
			select {
			case sc.msgs <- msg:
			case <-sc.over:
			}
		}
	}()
}

func (sc *screen) send(msg tea.Msg) {
	next, cmd := sc.m.Update(msg)
	sc.m = next.(Model)
	sc.start(cmd)
}

// passes is the program left alone for d, and what is due as d runs out is handed to it
// too: a tick falls on that very instant wherever d is a number of them, and one left for
// the next call is a tick that comes after what the test did in between.
func (sc *screen) passes(d time.Duration) {
	until := time.After(d)
	for ran := false; !ran; {
		select {
		case msg := <-sc.msgs:
			sc.send(msg)
		case <-until:
			ran = true
		}
	}
	for {
		synctest.Wait()
		select {
		case msg := <-sc.msgs:
			sc.send(msg)
		default:
			return
		}
	}
}

// step is the program up to the next message it is handed.
func (sc *screen) step() { sc.send(<-sc.msgs) }

func (sc *screen) press(keys ...string) {
	for _, k := range keys {
		sc.send(pressFor(k))
	}
}

// moves is an environment switched on in another terminal, seen at the next tick, whose
// tiles have been asked.
func (sc *screen) moves(to string) {
	sc.t.Helper()
	switchTo(sc.t, to)
	sc.passes(2 * tileRefreshInterval)
	if sc.m.active != to {
		sc.t.Fatalf("on %q, want %q", sc.m.active, to)
	}
}

// says is what is drawn of the first tile, its head and its body.
func (sc *screen) says() (head, body string) { return headAndBody(sc.m, 70) }

func inBubble(t *testing.T, s func() *shares, test func(*testing.T, *shares)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) { test(t, s()) })
}

func usageOf(hosts ...string) config.Dashboard {
	var dash config.Dashboard
	for _, h := range hosts {
		dash.Tiles = append(dash.Tiles, config.Tile{ID: "share.usage", With: map[string]any{"host": h}, Section: "shares"})
	}
	return dash
}

var noShares = func() *shares { return newShares() }

// stuck is long enough for a run to be overdue and to have been started again many times
// over, had anything started one.
const stuck = 10 * time.Minute

// The dashboard gave up on a run at its deadline and started another at the next pace, on
// top of one that was still standing there: a goroutine and a thread more every half
// minute, for as long as the screen was open.
func TestATileWhoseRunNeverComesBackIsNotRunAgain(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, usageOf("nas", "local"))
		defer sc.ends(s)
		s.goDown("nas")
		sc.passes(time.Minute)
		before, others := s.started("nas"), s.started("local")
		sc.passes(stuck)
		if got := s.started("nas"); got != before {
			t.Errorf("%d more runs were started while one stood there", got-before)
		}
		if got := s.waiting(); got != 1 {
			t.Errorf("%d runs are blocked, want the one", got)
		}
		if got := s.started("local") - others; got < 10 {
			t.Errorf("the tile beside it ran %d times in %s", got, stuck)
		}

		s.comeBack("nas")
		sc.passes(time.Minute)
		if got := s.started("nas") - before; got < 2 {
			t.Errorf("the run came back and the tile has been run %d times since", got)
		}
		if head, body := sc.says(); !strings.Contains(body, "nas") || strings.Contains(head, "as of") {
			t.Errorf("the run came back and the tile is\n%s\n%s", head, body)
		}
	})
}

// What it says meanwhile: nothing while the run is merely slow, and then that there is no
// answer, over the last good one when it has it.
func TestATileSaysThatItsRunHasNotComeBack(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, usageOf("nas"))
		defer sc.ends(s)
		s.goDown("nas")
		ran := s.started("nas")
		for range 60 {
			if sc.passes(time.Second); s.started("nas") != ran {
				break
			}
		}
		_, good := sc.says()
		sc.passes(refreshTimeout)
		if _, _, failing := sc.counted(); failing != 0 {
			t.Error("a run whose time is only just up is told as a failure")
		}
		sc.passes(2 * tileRefreshInterval)
		head, body := sc.says()
		asOf := "as of " + stamp(rawOf(sc.m).goodAt) + " · no answer"
		if !strings.Contains(head, asOf+" yet ") {
			t.Errorf("the head does not say that there is no answer: %s", head)
		}
		if body != good {
			t.Errorf("the tile is\n%s\nwant the lines of its last answer\n%s", body, good)
		}
		if bad, _, _ := sc.counted(); bad != 1 {
			t.Error("the tile is not counted as one with a problem")
		}
		if says := stripSays(t, sc.m); !strings.Contains(says, "share.usage no answer yet") {
			t.Errorf("the attention line says %q", says)
		}
		for width, want := range map[int]string{48: asOf, 34: "no answer"} {
			if head, _ := headAndBody(sc.m, width); !strings.Contains(head, want) {
				t.Errorf("in %d cells the head is %s, want %q in it", width, head, want)
			}
		}
		sc.passes(stuck)
		if head, _ := sc.says(); !strings.Contains(head, asOf+" yet ") {
			t.Errorf("ten minutes later the head is %s", head)
		}
	})
}

// counted is how the one section of the dashboard is counted: the tiles with a problem,
// those that have not answered, and those whose run failed or is overdue.
func (sc *screen) counted() (bad, loading, failing int) {
	for i := range sc.m.tiles[1:] {
		t := sc.m.asReturned(i + 1)
		switch g, answered := tileGrade(t); {
		case !answered:
			loading++
		case g == gradeBad:
			bad++
		}
		if t.err != nil {
			failing++
		}
	}
	return bad, loading, failing
}

// tileWords is what a tile's body says, whatever lines it is wrapped into.
func tileWords(body string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(body, "│", " ")), " ")
}

// The line of the footer and the one under the header are cut where the screen ends, and
// the name of a capability can be a third of either: what there is to say comes first.
func TestWhatIsSaidOfARunThatIsOutFitsTheScreen(t *testing.T) {
	const id = "kube.serviceaccount.list"
	r, now := newRunsOut(), time.Now()
	long := now.Add(-stuck)
	for i := range tooManyLeft {
		r.started(question{tile: site(i)}, id, nil, long)
		r.leave(false, func(question) bool { return false })
	}
	r.started(question{tile: "its own"}, id, nil, long)
	for tile, news := range map[string]string{"its own": "no answer yet", "another": "not run"} {
		why := r.overdue(question{tile: tile}, id, now)
		if why == nil {
			t.Fatalf("nothing is said of %s", tile)
		}
		if !strings.HasPrefix(why.Message, news) {
			t.Errorf("the message starts with something else than %q: %s", news, why.Message)
		}
		m := siteBoardOf(t, &siteRuns{}, siteTiles)
		next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m = next.(Model)
		m.refuse(why.Message)
		if screen := plain(m.View().Content); !strings.Contains(screen, why.Message) {
			t.Errorf("at 80 columns the footer does not hold %q:\n%s", why.Message, screen)
		}
	}
}

// With no answer before it there is nothing to draw but the reason.
func TestATileThatNeverAnsweredSaysWhyInItsPlace(t *testing.T) {
	inBubble(t, func() *shares { return newShares("nas") }, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, usageOf("nas"))
		defer sc.ends(s)
		_, body := sc.says()
		for _, want := range []string{"no answer yet from share.usage: its run has not come back", "not run again until that run does", "enter opens it"} {
			if !strings.Contains(tileWords(body), want) {
				t.Errorf("the tile does not say %q:\n%s", want, body)
			}
		}
		if says := stripSays(t, sc.m); !strings.Contains(says, "share.usage no answer yet") || strings.Count(says, "share.usage") != 1 {
			t.Errorf("the attention line says %q", says)
		}
		if s.started("") != 1 {
			t.Errorf("%d runs were started", s.started(""))
		}
	})
}

// A run that comes back late to say it failed has come back all the same.
func TestARunThatComesBackWithAnErrorReleasesItsTile(t *testing.T) {
	inBubble(t, func() *shares { return newShares("nas") }, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, usageOf("nas"))
		defer sc.ends(s)
		s.mu.Lock()
		s.late = context.DeadlineExceeded
		s.mu.Unlock()
		s.comeBack("nas")
		synctest.Wait()
		sc.passes(time.Second)
		if _, body := sc.says(); !strings.Contains(body, "tui.refresh.timeout") {
			t.Errorf("the run came back late with an error and the tile is\n%s", body)
		}
		sc.passes(time.Minute)
		if _, body := sc.says(); !strings.Contains(body, "nas") {
			t.Errorf("the tile was not run again:\n%s", body)
		}
	})
}

// r asks again, and there is nothing to ask that is not being asked: it says so.
func TestROnATileWhoseRunIsOutSaysSo(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, usageOf("nas", "local"))
		defer sc.ends(s)
		s.goDown("nas")
		sc.passes(2 * time.Minute)
		before := s.started("nas")
		sc.m.selected = 1
		if footer := footerOf(sc.m.dashFooter(), 2); strings.Contains(footer, "r ask") || strings.Contains(footer, "r run") {
			t.Errorf("the footer offers r: %s", footer)
		}
		sc.press("r", "r")
		if sc.m.flash == "" || !strings.Contains(sc.m.flash, "has not come back") || sc.m.flash != sc.m.flashBad {
			t.Errorf("r says %q", sc.m.flash)
		}
		sc.passes(time.Minute)
		if got := s.started("nas"); got != before {
			t.Errorf("r started %d runs over the one that is out", got-before)
		}
		sc.m.flash = ""
		sc.m.selected = 2
		if sc.press("r"); sc.m.flash != "" {
			t.Errorf("r on a tile that runs says %q", sc.m.flash)
		}
	})
}

// sites is ten environments, each with the shares on hosts of its own.
func sites(each int) config.Config {
	cfg := config.Config{Profiles: map[string]config.Profile{}}
	for n := range 10 {
		p := config.Profile{Plugins: map[string]config.Connection{}}
		for i := range each {
			key := "share"
			if i > 0 {
				key = fmt.Sprintf("share/s%d", i)
			}
			p.Plugins[key] = conn(map[string]any{"host": siteHost(n, i)})
		}
		cfg.Profiles[site(n)] = p
	}
	return cfg
}

func site(n int) string        { return fmt.Sprintf("site%d", n) }
func siteHost(n, i int) string { return fmt.Sprintf("host%d.%s", i, site(n)) }

var followsTheSwitch = config.Dashboard{Tiles: []config.Tile{{ID: "share.usage", Section: "shares"}}}

// Another environment asks something else, and is asked at once: the run that hangs says
// nothing of it. Its own run is not started a second time by leaving and coming back.
func TestASwitchAsksTheNewEnvironmentAndNotTheOldOneTwice(t *testing.T) {
	inBubble(t, func() *shares { return newShares(siteHost(0, 0)) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), followsTheSwitch)
		defer sc.ends(s)
		for range 3 {
			sc.moves(site(0))
			sc.passes(time.Minute)
			if head, body := sc.says(); !strings.Contains(body, "has not come back") {
				t.Errorf("on the site that is down the tile is\n%s\n%s", head, body)
			}
			ran := s.started(siteHost(1, 0))
			sc.moves(site(1))
			if got := s.started(siteHost(1, 0)); got == ran {
				t.Error("the site that answers was not asked")
			}
			if head, body := sc.says(); !strings.Contains(body, siteHost(1, 0)) || strings.Contains(head, "from") {
				t.Errorf("on the site that answers the tile is\n%s\n%s", head, body)
			}
		}
		if got := s.started(siteHost(0, 0)); got != 1 {
			t.Errorf("the site that is down was asked %d times over one run", got)
		}

		sc.moves(site(0))
		s.comeBack(siteHost(0, 0))
		sc.passes(time.Minute)
		if head, body := sc.says(); !strings.Contains(body, siteHost(0, 0)) || strings.Contains(head, "no answer") {
			t.Errorf("the site came back and the tile is\n%s\n%s", head, body)
		}
	})
}

// Each switch is a new question, and ten of them were ten runs left standing.
func TestSwitchesLeaveNoMoreThanAFewRunsBehind(t *testing.T) {
	var all []string
	for n := range 10 {
		all = append(all, siteHost(n, 0))
	}
	inBubble(t, func() *shares { return newShares(all...) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), followsTheSwitch)
		defer sc.ends(s)
		for range 2 {
			for n := range 10 {
				sc.moves(site(n))
				sc.passes(time.Minute)
			}
		}
		if got := s.waiting(); got != tooManyLeft {
			t.Errorf("%d runs stand there after twenty switches, want %d", got, tooManyLeft)
		}
		head, body := sc.says()
		for _, want := range []string{"not run: 3 earlier runs of share.usage have not come back", "it is run once one of them does"} {
			if !strings.Contains(tileWords(body), want) {
				t.Errorf("the tile that is not run does not say %q:\n%s\n%s", want, head, body)
			}
		}
		if says := stripSays(t, sc.m); !strings.Contains(says, "share.usage not run") || strings.Count(says, "share.usage") != 1 {
			t.Errorf("the attention line says %q", says)
		}
		if s.started(siteHost(9, 0)) != 0 {
			t.Error("the last site was asked")
		}
		sc.m.selected = 1
		if sc.press("r"); !strings.Contains(sc.m.flash, "not run: 3 earlier runs") {
			t.Errorf("r on the tile that is not run says %q", sc.m.flash)
		}

		// One of those in the way comes back, and the tile is run without being asked to.
		s.comeBack(siteHost(9, 0), siteHost(1, 0))
		sc.passes(time.Minute)
		if head, body := sc.says(); !strings.Contains(body, siteHost(9, 0)) || strings.Contains(head, "not run") {
			t.Errorf("a run came back and the tile is\n%s\n%s", head, body)
		}
	})
}

// A run that is only slow is no reason to keep the next environment waiting: with three left
// behind in as many seconds, the one that answers would be asked half a minute later, and
// not a word of why. Once they are overdue they are in the way of what was never answered,
// and still not of a tile that was.
func TestRunsThatAreOnlySlowAreInTheWayOfNothing(t *testing.T) {
	inBubble(t, func() *shares { return newShares(siteHost(0, 0), siteHost(1, 0), siteHost(2, 0)) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), followsTheSwitch)
		defer sc.ends(s)
		for n := range 4 {
			sc.moves(site(n))
		}
		if s.started(siteHost(3, 0)) == 0 {
			head, body := sc.says()
			t.Fatalf("the site that answers was not asked, after three that are slow:\n%s\n%s", head, body)
		}
		if head, body := sc.says(); !strings.Contains(body, siteHost(3, 0)) || strings.Contains(head, "from") {
			t.Errorf("on the site that answers the tile is\n%s\n%s", head, body)
		}
		asked := s.started(siteHost(3, 0))
		sc.passes(stuck)
		if got := s.started(siteHost(3, 0)) - asked; got < 15 {
			t.Errorf("once the three were overdue the tile that answers ran %d times in %s", got, stuck)
		}

		sc.moves(site(4))
		if head, body := sc.says(); s.started(siteHost(4, 0)) != 0 || !strings.Contains(body, "not run: 3 earlier runs") {
			t.Errorf("a site that was never asked is, with three overdue,\n%s\n%s", head, body)
		}
		asked = s.started(siteHost(3, 0))
		sc.moves(site(3))
		if got := s.started(siteHost(3, 0)); got == asked {
			t.Error("back on the site that answers it was not asked")
		}
	})
}

// Left behind quicker than they are overdue there can be more of them than that, and one
// that comes back is then not enough.
func TestTheTileThatIsNotRunSaysHowManyAreInItsWay(t *testing.T) {
	var down []string
	for n := range 5 {
		down = append(down, siteHost(n, 0))
	}
	inBubble(t, func() *shares { return newShares(down...) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), followsTheSwitch)
		defer sc.ends(s)
		for n := range 5 {
			switchTo(t, site(n))
			sc.passes(tileRefreshInterval)
		}
		sc.moves("")
		sc.passes(time.Minute)
		sc.moves(site(5))
		for _, back := range []int{0, 1} {
			sc.passes(time.Minute)
			if _, body := sc.says(); !strings.Contains(tileWords(body), fmt.Sprintf("not run: %d earlier runs of share.usage", 5-back)) ||
				!strings.Contains(tileWords(body), "it is run once enough of them do") {
				t.Errorf("with %d of the five back the tile is\n%s", back, body)
			}
			s.comeBack(siteHost(back, 0))
		}
		s.comeBack(siteHost(2, 0))
		sc.passes(time.Minute)
		if _, body := sc.says(); !strings.Contains(body, siteHost(5, 0)) {
			t.Errorf("three of them are back and the tile is\n%s", body)
		}
	})
}

// An environment is as many panels as it has connections, and all of them standing there
// is one thing that went wrong: the next environment has its own answered.
func TestTheManyPanelsOfOneEnvironmentDoNotHoldTheNextOne(t *testing.T) {
	var down []string
	for i := range 6 {
		down = append(down, siteHost(0, i))
	}
	inBubble(t, func() *shares { return newShares(down...) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(6), followsTheSwitch)
		defer sc.ends(s)
		sc.moves(site(0))
		sc.passes(time.Minute)
		if got := s.waiting(); got != 6 {
			t.Fatalf("%d runs are out, want one for each panel", got)
		}
		sc.moves(site(1))
		for i := range 6 {
			if s.started(siteHost(1, i)) == 0 {
				t.Errorf("panel %d of the next environment was not run", i)
			}
		}
	})
}

// The inputs of an entry edited back and forth, and a view that has the tile and one that
// has not, are ways to stop asking and ask again, and the run that is out answers both.
func TestAnEditThereAndBackStartsNoSecondRun(t *testing.T) {
	for name, away := range map[string]config.Dashboard{
		"other inputs":        usageOf("local"),
		"no such tile":        {Tiles: []config.Tile{{ID: "share.queue"}}},
		"the same tile lower": usageOf("local", "nas"),
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func() *shares { return newShares("nas") }, func(t *testing.T, s *shares) {
				sc := opened(t, s, config.Config{}, usageOf("nas"))
				defer sc.ends(s)
				for range 5 {
					sc.m.dash = away
					sc.m.rebuildTiles()
					sc.passes(time.Minute)
					sc.m.dash = usageOf("nas")
					sc.m.rebuildTiles()
					sc.passes(time.Minute)
				}
				if got := s.started("nas"); got != 1 {
					t.Errorf("%d runs were started over the one that is out", got-1)
				}
				if _, body := sc.says(); !strings.Contains(body, "has not come back") {
					t.Errorf("the tile is\n%s", body)
				}
				s.comeBack("nas")
				sc.passes(time.Minute)
				if _, body := sc.says(); !strings.Contains(body, "nas") || strings.Contains(body, "come back") {
					t.Errorf("the run came back and the tile is\n%s", body)
				}
			})
		})
	}
}

// Back before it answered, the run that is out is the one the tile waits for, and what it
// says is taken: asked again, a service that takes a while would have been waited for
// twice.
func TestTheRunThatIsOutAnswersATileThatCameBackToIt(t *testing.T) {
	inBubble(t, func() *shares { return newShares(siteHost(0, 0)) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), followsTheSwitch)
		defer sc.ends(s)
		sc.moves(site(0))
		sc.moves(site(1))
		sc.moves(site(0))
		s.comeBack(siteHost(0, 0))
		sc.passes(time.Second)
		if head, body := sc.says(); !strings.Contains(body, siteHost(0, 0)) || strings.Contains(head, "from") {
			t.Errorf("the run came back and the tile is\n%s\n%s", head, body)
		}
		if got := s.started(siteHost(0, 0)); got != 1 {
			t.Errorf("%d runs were started for the one answer", got)
		}
	})
}

// The credential of the connection changed while a run with the old one was out: its
// answer is about the old one, and the tile is run with the new as soon as it is back.
func TestARunWithTheOldCredentialIsNotTheAnswerOfTheNew(t *testing.T) {
	inBubble(t, func() *shares { return newShares(siteHost(0, 0)) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), followsTheSwitch)
		defer sc.ends(s)
		sc.moves(site(0))
		sc.send(boundMsg{name: site(0), stamp: sc.m.boundStamp, bound: map[string]envBind{
			"share.usage": {values: map[string]any{"host": "rotated"}, conn: conn(map[string]any{"host": siteHost(0, 0)})},
		}})
		sc.passes(time.Minute)
		if s.started("rotated") != 0 {
			t.Error("the tile was run again over the run that is out")
		}
		if _, body := sc.says(); !strings.Contains(body, "has not come back") {
			t.Errorf("the tile that waits for it is\n%s", body)
		}
		s.comeBack(siteHost(0, 0))
		for range 20 {
			sc.step()
			if _, body := sc.says(); strings.Contains(body, siteHost(0, 0)) {
				t.Fatalf("the tile took the answer to the credential it had before:\n%s", body)
			}
		}
		sc.passes(2 * tileRefreshInterval)
		if _, body := sc.says(); !strings.Contains(body, "rotated") {
			t.Errorf("the tile was not run with the new credential:\n%s", body)
		}
	})
}

// A connection that can no longer be resolved is what the tile has to say, and not in turn
// with the run from before that, at every pace.
func TestAConnectionThatCannotBeResolvedIsSaidOverTheRunThatIsOut(t *testing.T) {
	inBubble(t, func() *shares { return newShares(siteHost(0, 0)) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), followsTheSwitch)
		defer sc.ends(s)
		sc.moves(site(0))
		sc.passes(time.Minute)
		sc.send(boundMsg{name: site(0), stamp: sc.m.boundStamp, bound: map[string]envBind{"share.usage": {err: refused()}}})
		sc.passes(time.Second)
		for range 100 {
			if _, body := sc.says(); !strings.Contains(body, "db.auth.failed") {
				t.Fatalf("the tile whose connection cannot be resolved is\n%s", body)
			}
			sc.step()
		}
		// Resolved again, it is the run that is out which answers: being told why there
		// was no connection has not ended it.
		sc.send(boundMsg{name: site(0), stamp: sc.m.boundStamp, bound: map[string]envBind{
			"share.usage": {values: map[string]any{"host": siteHost(0, 0)}, conn: conn(map[string]any{"host": siteHost(0, 0)})},
		}})
		sc.passes(time.Minute)
		if got := s.started(siteHost(0, 0)); got != 1 {
			t.Errorf("%d runs were started over the one that is out", got-1)
		}
	})
}

// A tile whose own runs come back is not to be stopped by what others of its capability
// left behind, however many: there is nothing the matter with what it asks.
func TestATileThatWorksGoesOnWorkingBesideThoseLeftBehind(t *testing.T) {
	inBubble(t, func() *shares { return newShares(siteHost(0, 0), siteHost(1, 0), siteHost(2, 0)) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), config.Dashboard{Tiles: []config.Tile{{ID: "share.usage"}, {ID: "share.usage", Profile: site(9)}}})
		defer sc.ends(s)
		for n := range 4 {
			sc.moves(site(n))
			sc.passes(time.Minute)
		}
		if s.started(siteHost(3, 0)) != 0 {
			t.Fatal("the fixture's three are not in the way of what was never asked")
		}
		ran := s.started(siteHost(9, 0))
		sc.passes(stuck)
		if got := s.started(siteHost(9, 0)) - ran; got < 15 {
			t.Errorf("with three sites left behind the tile that answers ran %d times in %s", got, stuck)
		}
		if head, body := headAndBody(Model{tiles: sc.m.tiles[1:], tileRaw: sc.m.tileRaw}, 70); !strings.Contains(body, siteHost(9, 0)) || strings.Contains(head, "·") {
			t.Errorf("the tile that answers is\n%s\n%s", head, body)
		}
	})
}

// A run left behind and asked for again is waited for and in the way of nothing: what was
// never asked is, beside it.
func TestARunAskedForAgainIsInTheWayOfNothing(t *testing.T) {
	inBubble(t, func() *shares { return newShares(siteHost(0, 0), siteHost(1, 0), siteHost(2, 0)) }, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), config.Dashboard{Tiles: []config.Tile{{ID: "share.usage"}}})
		defer sc.ends(s)
		for n := range 4 {
			sc.moves(site(n))
			sc.passes(time.Minute)
		}
		cfg := savedConfig(t) // a tile added in another terminal
		cfg.Dashboard.Tiles = append(cfg.Dashboard.Tiles, config.Tile{ID: "share.usage", Profile: site(9)})
		if err := config.Write(cfg); err != nil {
			t.Fatal(err)
		}
		sc.passes(time.Minute)
		if got := s.started(siteHost(9, 0)); got != 0 {
			t.Fatalf("with three sites left behind a tile that was never run was, %d times", got)
		}
		sc.moves(site(2))
		sc.passes(time.Minute)
		if s.started(siteHost(9, 0)) == 0 {
			t.Error("back on the third, the other tile was not run")
		}
		if _, body := sc.says(); !strings.Contains(body, "has not come back") {
			t.Errorf("the tile about the third is\n%s", body)
		}
	})
}

// The tiles and the live pages each stop asking on their own, and are in each other's way
// all the same: it is one capability that does not come back. Not before they are overdue,
// and never in the way of a question whose own last run came back.
func TestTilesAndPagesMarkTheirOwnRunsAndCountTogether(t *testing.T) {
	r, now := newRunsOut(), time.Now()
	started := now.Add(-refreshTimeout - tileRefreshInterval)
	none := func(question) bool { return false }
	asks, works := question{tile: "one never asked"}, question{tile: "one that answers", page: true}
	r.started(works, "share.queue", nil, started)
	r.back(works, started)
	for i, page := range []bool{false, true, false} {
		if got := r.inTheWay(asks, "share.queue", now); len(got) != 0 {
			t.Fatalf("after %d of them %d runs are in the way", i, len(got))
		}
		r.started(question{tile: site(i), page: page}, "share.queue", nil, started)
		r.leave(page, none)
		r.leave(!page, none)
	}
	if got := r.inTheWay(asks, "share.queue", now); len(got) != 3 {
		t.Errorf("%d runs are in the way, want the three left behind", len(got))
	}
	if got := r.inTheWay(asks, "share.queue", now.Add(-time.Second)); len(got) != 0 {
		t.Errorf("%d runs are in the way a second before they are overdue", len(got))
	}
	if got := r.inTheWay(asks, "share.usage", now); len(got) != 0 {
		t.Errorf("%d runs are in the way of another capability", len(got))
	}
	if got := r.inTheWay(works, "share.queue", now); len(got) != 0 {
		t.Errorf("%d runs are in the way of a question whose last run came back", len(got))
	}
	r.leave(true, func(question) bool { return true })
	if got := r.inTheWay(asks, "share.queue", now); len(got) != 0 {
		t.Errorf("with the page asked for again %d runs are in the way", len(got))
	}
}

// The same entry twice is two tiles, and each of them waits for one run.
func TestEachOfTwoTilesOfOneQuestionHasItsOwnRun(t *testing.T) {
	inBubble(t, func() *shares { return newShares("nas") }, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, usageOf("nas", "nas"))
		defer sc.ends(s)
		sc.passes(stuck)
		if got := s.started("nas"); got != 2 {
			t.Errorf("%d runs were started for two tiles", got)
		}
		s.comeBack("nas")
		sc.passes(time.Minute)
		for i := 1; i <= 2; i++ {
			if sc.m.tiles[i].err != nil {
				t.Errorf("tile %d still says %v", i, sc.m.tiles[i].err)
			}
		}
	})
}

// opens is the live page of share.queue about host, opened as the form opens it.
func (sc *screen) opens(host string) {
	sc.t.Helper()
	sc.opensWith(map[string]any{"host": host})
}

func (sc *screen) opensWith(values map[string]any) {
	sc.t.Helper()
	c := mustCap(sc.t, sc.m.reg, "share.queue")
	sc.m.lastValues = values
	sc.start(sc.m.startRun(c, sc.m.lastValues, false))
	sc.passes(time.Second)
	if sc.m.mode != modeResult || sc.m.current.ID != c.ID {
		sc.t.Fatalf("mode %v on %s, want the live page", sc.m.mode, sc.m.current.ID)
	}
}

// A live page armed its next refresh when the last one had landed, so one that never
// came back ended it without a word: the rows stood there as if they were current. And
// leaving it for its form and coming back started another over the one that was out.
func TestALivePageWhoseRefreshNeverComesBackSaysSoAndStartsNoOther(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
		defer sc.ends(s)
		sc.opens("nas")
		sc.passes(time.Minute)
		if got := s.started("nas"); got < 10 {
			t.Fatalf("the live page was refreshed %d times in a minute", got-1)
		}
		s.goDown("nas")
		sc.passes(tileRefreshInterval + time.Second)
		before, rows := s.started("nas"), sc.m.result.view
		sc.passes(stuck)
		if sc.m.flash != sc.m.flashBad || !strings.Contains(sc.m.flash, "no answer yet from share.queue: its run has not come back") {
			t.Errorf("the page says %q", sc.m.flash)
		}
		if tbl, ok := sc.m.result.view.(view.Table); !ok || !slices.Equal(tbl.Rows[0], rows.(view.Table).Rows[0]) || sc.m.mode != modeResult {
			t.Errorf("the rows are gone: %v in mode %v", sc.m.result.view, sc.m.mode)
		}
		for range 5 {
			sc.press("e")
			if sc.m.mode != modeForm {
				t.Fatalf("e opened %v", sc.m.mode)
			}
			sc.passes(time.Minute)
			sc.press("esc")
			sc.passes(time.Minute)
		}
		if got := s.started("nas"); got != before {
			t.Errorf("%d refreshes were started over the one that is out", got-before)
		}

		s.comeBack("nas")
		sc.passes(time.Second)
		if sc.m.flash != "" {
			t.Errorf("the refresh came back and the page still says %q", sc.m.flash)
		}
		sc.passes(time.Minute)
		if got := s.started("nas") - before; got < 10 {
			t.Errorf("the refresh came back and the page was refreshed %d times in a minute", got)
		}
	})
}

// The reader left before the refresh came back, and it is let go of all the same: the
// page opened again is as live as it ever was.
func TestARefreshThatComesBackToNobodyFreesThePage(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
		defer sc.ends(s)
		sc.opens("nas")
		s.goDown("nas")
		sc.passes(time.Minute)
		sc.press("esc")
		if sc.m.mode == modeResult {
			t.Fatal("esc did not leave the page")
		}
		sc.passes(time.Second)
		s.comeBack("nas")
		sc.passes(time.Second)
		if sc.m.mode == modeResult {
			t.Fatal("the refresh brought the page back over what the reader went to")
		}
		sc.opens("nas")
		before := s.started("nas")
		sc.passes(time.Minute)
		if got := s.started("nas") - before; got < 10 {
			t.Errorf("the page opened again was refreshed %d times in a minute", got)
		}
	})
}

// Each page about another thing refreshes something else, and those left behind are
// bounded as the tiles' are.
func TestLivePagesLeaveNoMoreThanAFewRefreshesBehind(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
		defer sc.ends(s)
		for n := range 10 {
			host := siteHost(n, 0)
			sc.opens(host)
			s.goDown(host)
			sc.passes(time.Minute)
			if n == 9 && !strings.Contains(sc.m.flash, "not run: 3 earlier runs of share.queue have not come back") {
				t.Errorf("the page that is not refreshed says %q", sc.m.flash)
			}
			sc.press("esc")
		}
		if got := s.waiting(); got != tooManyLeft {
			t.Errorf("%d refreshes stand there, want %d", got, tooManyLeft)
		}
	})
}

// Where the plugin goes, corrected in its own section, is another question: the run that
// hangs on the address before is not one to wait for.
func TestACorrectedSectionIsAskedOverTheRunThatHangs(t *testing.T) {
	inBubble(t, func() *shares { return newShares("localhost") }, func(t *testing.T, s *shares) {
		sc := opened(t, s, config.Config{}, followsTheSwitch)
		defer sc.ends(s)
		sc.m = savesSection(t, sc.m, s.plugin(), "host", "local")
		sc.press("esc")
		sc.passes(time.Minute)
		if got := s.started("local"); got < 2 {
			t.Errorf("the corrected address was asked %d times in a minute", got)
		}
		if head, body := sc.says(); !strings.Contains(body, "local ") || strings.Contains(head, "no answer") {
			t.Errorf("the tile of the corrected address is\n%s\n%s", head, body)
		}
		if got := s.started("localhost"); got != 1 {
			t.Errorf("the address before was asked %d times", got)
		}
	})
}

// A page is about a connection as a tile is, by the environment that is on or by the one
// picked in its form, and one that was corrected is asked over the refresh that hangs on
// what it was. Nothing else that is edited starts a second one over it.
func TestALivePageAsksAConnectionAsItIsStated(t *testing.T) {
	toLocal := func(name string) func(*testing.T, *screen, *shares) {
		return func(t *testing.T, _ *screen, _ *shares) {
			editProfile(t, name, func(p *config.Profile) { p.Plugins["share"] = conn(map[string]any{"host": "local"}) })
		}
	}
	section := func(t *testing.T, sc *screen, s *shares) {
		sc.m = savesSection(t, sc.m, s.plugin(), "host", "local")
	}
	window := func(t *testing.T, _ *screen, _ *shares) {
		editProfile(t, site(0), func(p *config.Profile) { p.TTL = "2h" })
	}
	broken := func(t *testing.T, _ *screen, _ *shares) { breakConfig(t) }
	for name, tt := range map[string]struct {
		pick map[string]any
		host string
		edit func(*testing.T, *screen, *shares)
		anew bool
	}{
		"the environment that is on, corrected":          {nil, siteHost(0, 0), toLocal(site(0)), true},
		"another environment, in another terminal":       {nil, siteHost(0, 0), func(t *testing.T, _ *screen, _ *shares) { switchTo(t, site(1)) }, true},
		"the environment, how long it lasts":             {nil, siteHost(0, 0), window, false},
		"the environment, a broken file":                 {nil, siteHost(0, 0), broken, false},
		"one that was picked, corrected":                 {map[string]any{profileInput: site(1)}, siteHost(1, 0), toLocal(site(1)), true},
		"one that was picked, another edited":            {map[string]any{profileInput: site(1)}, siteHost(1, 0), toLocal(site(0)), false},
		"the base configuration, corrected":              {map[string]any{profileInput: profileNoneLabel}, "localhost", section, true},
		"the base configuration, the environment edited": {map[string]any{profileInput: profileNoneLabel}, "localhost", toLocal(site(0)), false},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, noShares, func(t *testing.T, s *shares) {
				sc := opened(t, s, sites(1), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
				defer sc.ends(s)
				sc.moves(site(0))
				sc.opensWith(tt.pick)
				sc.passes(20 * time.Second)
				s.goDown(tt.host)
				sc.passes(time.Minute)
				before := s.started("")
				if got := s.waiting(); got != 1 {
					t.Fatalf("%d refreshes are out, want one about %s", got, tt.host)
				}
				tt.edit(t, sc, s)
				if sc.m.mode == modeResult {
					sc.passes(time.Minute)
				} else {
					sc.press("esc")
					sc.opensWith(tt.pick)
					before++
					sc.passes(time.Minute)
				}
				if got := s.started("") - before; (got >= 10) != tt.anew || !tt.anew && got != 0 {
					t.Errorf("in the minute after the edit the page was refreshed %d times, want it asked anew %v; it says %q", got, tt.anew, sc.m.flash)
				}
				if !tt.anew && s.waiting() != 1 {
					t.Errorf("%d refreshes are out", s.waiting())
				}
			})
		})
	}
}

// The connection stated for the session is in no file, and what the picker calls it does
// not tell two of them apart.
func TestALivePageAsksTheConnectionStatedForTheSession(t *testing.T) {
	m := pinnedModel(t, config.Config{}, config.Dashboard{}, newShares().plugin())
	c := mustCap(t, m.reg, "db.status")
	asks := func(entry string) question {
		held := config.Connection{Kube: "homelab/apps/svc/db:5432", Secrets: map[string]string{"password": "kube:db/" + entry}}
		m.adHoc = map[string]config.Connection{"db": held}
		return m.pageAsks(c, map[string]any{profileInput: adHocLabel(held)})
	}
	first := asks("reader")
	if asks("reader") != first {
		t.Error("the same connection is two questions")
	}
	if asks("owner") == first {
		t.Error("two connections are one question")
	}
}

// What was typed in a form is not to be read in the question it makes, which is kept for
// as long as the TUI is open.
func TestAPagesQuestionHoldsNothingThatWasTyped(t *testing.T) {
	m := pinnedModel(t, config.Config{}, config.Dashboard{}, newShares().plugin())
	const typed = "typed-in-a-masked-box"
	asks := m.pageAsks(mustCap(t, m.reg, "db.status"), map[string]any{"host": "nas", "password": typed})
	if said := fmt.Sprintf("%+v", asks); strings.Contains(said, typed) {
		t.Errorf("the question reads %s", said)
	}
}

// A page opened from its tile has the inputs as the config states them, and as its form
// gives them back once that was submitted: one question, with one refresh out for it.
func TestAPageAsksTheSameWhereverItsInputsCameFrom(t *testing.T) {
	m := pinnedModel(t, config.Config{}, config.Dashboard{}, newShares().plugin())
	c := mustCap(t, m.reg, "db.status")
	stated := m.pageAsks(c, map[string]any{"port": 5432, "kinds": []any{"table", "view"}})
	if given := m.pageAsks(c, map[string]any{"port": "5432", "kinds": []string{"table", "view"}}); given != stated {
		t.Error("the same inputs from the form are another question")
	}
	if other := m.pageAsks(c, map[string]any{"port": 5433, "kinds": []any{"table", "view"}}); other == stated {
		t.Error("another port is the same question")
	}
}

// An edit that moves no connection leaves a tile that waits as it waits, and so does a
// file that does not read: its last answer was from the address its run still hangs on.
func TestATileThatWaitsKeepsItsAnswerOverAnEditOfSomethingElse(t *testing.T) {
	for name, pinned := range map[string]string{"following the environment": "", "pinned to it": site(0), "pinned to another": site(1)} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, noShares, func(t *testing.T, s *shares) {
				sc := opened(t, s, sites(1), config.Dashboard{Tiles: []config.Tile{{ID: "share.usage", Profile: pinned, Section: "shares"}}})
				defer sc.ends(s)
				sc.moves(site(0))
				sc.passes(time.Minute)
				s.goDown(siteHost(0, 0), siteHost(1, 0))
				sc.passes(2 * time.Minute)
				head, body := sc.says()
				if !strings.Contains(head, "as of") || !strings.Contains(head, "no answer yet") {
					t.Fatalf("the fixture's tile is not drawn from a kept answer: %s", head)
				}
				ran, good := s.started(""), savedConfig(t)
				for _, now := range []struct {
					state string
					edit  func()
					why   string
				}{
					{"has another window", func() {
						for n := range 2 {
							editProfile(t, site(n), func(p *config.Profile) { p.TTL = "2h" })
						}
					}, "no answer yet"},
					{"does not read", func() { breakConfig(t) }, ""}, // that is what it says, or that it waits
					{"reads again", func() {
						if err := config.Write(good); err != nil {
							t.Fatal(err)
						}
					}, "no answer yet"},
				} {
					now.edit()
					for range 30 {
						sc.passes(2 * time.Second)
						if h, b := sc.says(); !strings.Contains(h, "as of") || b != body {
							t.Fatalf("the file %s and the tile is\n%s\n%s\nwant its last answer kept\n%s", now.state, h, b, body)
						}
					}
					if h, _ := sc.says(); !strings.Contains(h, now.why) {
						t.Errorf("the file %s and the head of the tile is %s, want %q in it", now.state, h, now.why)
					}
				}
				if got := s.started(""); got != ran {
					t.Errorf("%d runs were started over the one that is out", got-ran)
				}
			})
		})
	}
}
