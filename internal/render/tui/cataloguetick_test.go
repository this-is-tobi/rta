package tui

import (
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
)

// The catalogue is on the screen and a profile for db is written from another terminal.
// All the program is sent while a person reads the page is its ticks, so they are what
// brings the words up to date, with whatever is open over the page.
func TestThePermissionWordsFollowAProfileWrittenWhileTheCatalogueIsOpen(t *testing.T) {
	for name, keys := range map[string][]string{
		"the page alone":           {"b"},
		"the command list over it": {"b", ":"},
		"the keys' page over it":   {"b", "?"},
		"a filter being typed":     {"b", "/", "s"},
	} {
		m, _ := connectedModel(t, config.Config{})
		for _, k := range keys {
			m = press(t, m, k)
		}
		if got := permissionShown(t, m, "db.status"); got != "read" {
			t.Fatalf("%s: premise: with no profile db.status is %q", name, got)
		}
		if err := config.Write(environmentsOver("db")); err != nil {
			t.Fatal(err)
		}
		m = ticked(t, m)
		if got := permissionShown(t, m, "db.status"); got != "read by grant" {
			t.Errorf("%s: db.status is %q one tick after a profile was written for it", name, got)
		}
	}
}

// However a person comes to the catalogue, it is the file as it is now: a tick is seconds
// away, and what the page says first is what is read.
func TestTheCatalogueOpensOnTheProfilesAsTheyAre(t *testing.T) {
	for name, way := range map[string]struct{ out, back []string }{
		"the key":                {nil, []string{"b"}},
		"the key that adds":      {nil, []string{"+"}},
		"the command list":       {nil, []string{":", "b", "r", "o", "w", "s", "e", "enter"}},
		"another page left":      {[]string{"b"}, []string{"esc", "b"}},
		"a capability's own way": {[]string{"b", "down", "enter"}, []string{"esc"}},
	} {
		m, _ := connectedModel(t, config.Config{})
		for _, k := range way.out {
			m = press(t, m, k)
		}
		if err := config.Write(environmentsOver("db", "db2")); err != nil {
			t.Fatal(err)
		}
		for i, k := range way.back {
			if m.mode == modeBrowse && i == 0 && len(way.back) == 1 {
				t.Fatalf("%s: premise: %v does not leave the catalogue", name, way.out)
			}
			m = press(t, m, k)
		}
		if m.mode != modeBrowse {
			t.Fatalf("%s: premise: %v is the way back, and the mode is %v", name, way.back, m.mode)
		}
		if got := permissionShown(t, m, "db.status"); got != "read by grant" {
			t.Errorf("%s: the catalogue opens with db.status as %q, with a profile for it in the file", name, got)
		}
	}
}

// One tick is alive wherever a person is and however they got there. Each page that needs
// one arms its own, so a trip out and back inside one interval has the last one still
// pending, and one that armed itself again would be another reader of the file, and on the
// dashboard another run of every tile, for as long as the program is open.
//
// Played on a clock that jumps, with the commands of the program run as it runs them, and
// the ticks counted as they arrive: what a chain is named is how one is dropped, and not
// what says how many there are.
func TestOneTickIsAliveBetweenTheDashboardAndTheCatalogue(t *testing.T) {
	m, _ := connectedModel(t, environmentsOver("db"))
	synctest.Test(t, func(t *testing.T) {
		const intervals = 10
		p := &played{m: m, msgs: make(chan tea.Msg, 4096)}
		p.run(m.Init())
		p.settle(t, "the dashboard as it opens", modeDashboard, intervals)
		for range 4 {
			for _, k := range []string{"b", "esc", "+", "esc", "b"} {
				p.send(pressFor(k))
				p.pass(200 * time.Millisecond)
			}
			p.settle(t, "the catalogue", modeBrowse, intervals)
			if p.tiles != 0 {
				t.Errorf("%d tiles ran while the catalogue was on the screen", p.tiles)
			}
			p.send(pressFor(":"))
			p.settle(t, "the command list over it", modeBrowse, intervals)
			p.send(pressFor("esc"))
			// A page that keeps none alive, for longer than one takes to come.
			p.send(pressFor("down"))
			p.send(pressFor("enter"))
			p.pass(3 * tileRefreshInterval)
			if p.m.mode == modeBrowse {
				t.Fatal("premise: enter on a row leaves the catalogue")
			}
			p.send(pressFor("esc"))
			p.settle(t, "the catalogue after a page over it", modeBrowse, intervals)
			p.send(pressFor("esc"))
			p.settle(t, "the dashboard again", modeDashboard, intervals)
			if p.tiles == 0 {
				t.Error("premise: the dashboard runs its tiles, and none has")
			}
		}
		// What is still armed comes to nobody.
		time.Sleep(time.Hour)
	})
}

// played is the program's own loop over a model: each command on a goroutine of its own,
// and its message sent to the model in the order they come.
type played struct {
	m            Model
	msgs         chan tea.Msg
	ticks, tiles int
}

func (p *played) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				p.run(c)
			}
		default:
			p.msgs <- msg
		}
	}()
}

func (p *played) send(msg tea.Msg) {
	switch msg.(type) {
	case tickMsg:
		p.ticks++
	case tileMsg:
		p.tiles++
	}
	next, cmd := p.m.Update(msg)
	p.m = next.(Model)
	p.run(cmd)
}

func (p *played) pass(d time.Duration) {
	for end := time.After(d); ; {
		select {
		case msg := <-p.msgs:
			p.send(msg)
		case <-end:
			return
		}
	}
}

// settle lets what was armed on the way here run out, and then counts the ticks of a
// number of intervals.
func (p *played) settle(t *testing.T, where string, want mode, intervals int) {
	t.Helper()
	p.pass(2*tileRefreshInterval + tileRefreshInterval/3)
	p.ticks, p.tiles = 0, 0
	p.pass(time.Duration(intervals) * tileRefreshInterval)
	if p.m.mode != want {
		t.Fatalf("premise: %s is mode %v, and the mode is %v", where, want, p.m.mode)
	}
	if p.ticks != intervals {
		t.Errorf("%s: %d ticks came in %d intervals", where, p.ticks, intervals)
	}
}
