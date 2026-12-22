package tui

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a tile that follows the switched-on environment says once the
// environment moved: the numbers are read beside the header's badge, so one
// left over from the previous environment is a wrong answer and not an old one.

// siteRuns is every host site.status ran against, in order, and what it answers when that
// is not the host.
type siteRuns struct {
	hosts  []string
	answer func(host string) (view.View, error)
}

// plugin is site.status, which answers with the host it ran against at a pace no
// test waits out, and site.clock, which takes nothing an environment could state.
func (r *siteRuns) plugin() plugin.Plugin {
	return plugin.Plugin{Name: "site", Summary: "a site", Capabilities: []plugin.Capability{{
		ID: "site.status", Summary: "status", Safety: plugin.Read, Refresh: 10 * time.Minute, Copy: "host",
		Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			r.hosts = append(r.hosts, req.String("host"))
			if r.answer != nil {
				return r.answer(req.String("host"))
			}
			return view.Text{Body: req.String("host")}, nil
		},
	}, {
		ID: "site.clock", Summary: "clock", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "noon"}, nil },
	}}}
}

// siteBoard is a dashboard of the two, with nothing switched on and nothing run.
func siteBoard(t *testing.T, runs *siteRuns) Model {
	t.Helper()
	return siteBoardOf(t, runs, config.Dashboard{Tiles: []config.Tile{{ID: "site.status"}, {ID: "site.clock"}}})
}

func siteBoardOf(t *testing.T, runs *siteRuns, dash config.Dashboard) Model {
	t.Helper()
	return pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod":    {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "prod.internal"})}},
		"staging": {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "staging.internal"})}},
		// It says nothing of the site.
		"elsewhere": {Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": "db.internal"})}},
	}}, dash, runs.plugin())
}

// siteModel is that dashboard with prod switched on and its answers delivered.
func siteModel(t *testing.T) Model {
	t.Helper()
	m := siteBoard(t, &siteRuns{})
	switchTo(t, "prod")
	m = tickedOver(t, m)
	if got := siteSays(t, m); got != "prod.internal" {
		t.Fatalf("with prod switched on the tile says %q", got)
	}
	return m
}

func switchTo(t *testing.T, name string) {
	t.Helper()
	if verr := profile.SaveSelection(profile.Selection{Active: name}); verr != nil {
		t.Fatal(verr)
	}
}

func siteSays(t *testing.T, m Model) string {
	t.Helper()
	text, ok := m.tiles[1].view.(view.Text)
	if !ok {
		t.Fatalf("the tile holds %T (%v), want its text", m.tiles[1].view, m.tiles[1].err)
	}
	return text.Body
}

// siteAnswer runs what a tick started and returns site.status's answer, not
// delivered.
func siteAnswer(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	for _, msg := range answers(cmd) {
		if tm, ok := msg.(tileMsg); ok && tm.key == "site.status" {
			return tm
		}
	}
	t.Fatal("the tick did not run site.status")
	return nil
}

// tickHeld is one refresh tick and what it started, not delivered.
func tickHeld(m Model) (Model, tea.Cmd) {
	next, cmd := m.Update(tickMsg{gen: m.tickGen})
	return next.(Model), cmd
}

// tickedOver is one refresh tick with everything it leads to delivered.
func tickedOver(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := tickHeld(m)
	return delivered(t, m, cmd)
}

func delivered(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for _, msg := range answers(cmd) {
		next, more := m.Update(msg)
		m = delivered(t, next.(Model), more)
	}
	return m
}

// Binding an environment can take a second, and the tiles that follow it were run
// meanwhile against the plugin's base configuration: a call to another server,
// under the header that already named prod, at every launch and every switch.
func TestATileWaitsForItsEnvironmentToBeBound(t *testing.T) {
	t.Run("at a switch", func(t *testing.T) {
		runs := &siteRuns{}
		m := siteBoard(t, runs)
		switchTo(t, "prod")
		tickedOver(t, m)
		if !slices.Equal(runs.hosts, []string{"prod.internal"}) {
			t.Errorf("switching prod on ran the tile against %v, want prod's host alone", runs.hosts)
		}
	})
	t.Run("at launch", func(t *testing.T) {
		runs := &siteRuns{}
		m := siteBoard(t, runs)
		switchTo(t, "prod")
		m = New(m.reg, m.dash, nil)
		delivered(t, m, tea.Batch(refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor),
			bindCmd(m.reg, m.active, m.boundStamp)))
		if !slices.Equal(runs.hosts, []string{"prod.internal"}) {
			t.Errorf("opening with prod switched on ran the tile against %v, want prod's host alone", runs.hosts)
		}
	})
	t.Run("one the environment says nothing to does not wait", func(t *testing.T) {
		m := siteBoard(t, &siteRuns{})
		switchTo(t, "prod")
		m, _ = tickHeld(m)
		if !m.tiles[1].lastFired.IsZero() || m.tiles[2].lastFired.IsZero() {
			t.Errorf("before the bind landed: site.status run %v, site.clock run %v, want only the clock",
				!m.tiles[1].lastFired.IsZero(), !m.tiles[2].lastFired.IsZero())
		}
	})
}

// An environment that cannot be bound at all is what the tile says, as it is what
// enter on it would answer, and not a reason to ask the base configuration.
func TestATileOfAnEnvironmentThatCannotBeBoundSaysWhy(t *testing.T) {
	for _, tt := range []struct {
		name, code string
		breakIt    func(*testing.T)
	}{
		{"a profile that is gone", "core.profile.unknown", func(t *testing.T) { switchTo(t, "gone") }},
		{"a file that does not parse", "config.invalid", func(t *testing.T) {
			if err := os.WriteFile(os.Getenv("RTA_CONFIG"), []byte("profiles: [not, a, map"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runs := &siteRuns{}
			m := siteBoard(t, runs)
			switchTo(t, "prod")
			m = tickedOver(t, m)
			tt.breakIt(t)
			m = tickedOver(t, m)
			if !slices.Equal(runs.hosts, []string{"prod.internal"}) {
				t.Errorf("the tile ran against %v, want nothing after prod's own run", runs.hosts)
			}
			if err := m.tiles[1].err; err == nil || err.Code != tt.code {
				t.Errorf("the tile's error is %v, want %s", err, tt.code)
			}
			if err := m.tiles[2].err; err != nil {
				t.Errorf("the tile no environment speaks to fails too: %v", err)
			}
		})
	}
}

// Turning the environment off binds nothing, and the landing of a bind was the
// only thing that asked the tiles again: this one went on showing prod for the
// rest of its ten minutes, under a header that no longer named it.
func TestSwitchingTheEnvironmentOffAsksItsTilesAgain(t *testing.T) {
	m := siteModel(t)
	switchTo(t, "")
	m = tickedOver(t, m)
	if m.active != "" {
		t.Fatalf("the fixture still has %q switched on", m.active)
	}
	if got := siteSays(t, m); got != "localhost" {
		t.Errorf("with the environment off the tile says %q, want its base configuration's host", got)
	}
}

// The same tile has the same key in every environment, so the key alone cannot
// tell whose answer this is.
func TestAnAnswerAskedForBeforeTheSwitchIsDropped(t *testing.T) {
	for _, to := range []struct{ name, host string }{{"", "localhost"}, {"staging", "staging.internal"}} {
		t.Run("to "+to.host, func(t *testing.T) {
			m := siteModel(t)
			m.tiles[1].resume()
			m, slow := tickHeld(m)
			late := siteAnswer(t, slow)
			switchTo(t, to.name)
			m = tickedOver(t, m)
			if got := siteSays(t, m); got != to.host {
				t.Fatalf("after the switch the tile says %q, want %q", got, to.host)
			}
			next, _ := m.Update(late)
			if got := siteSays(t, next.(Model)); got != to.host {
				t.Errorf("the previous environment's answer came in late and the tile says %q", got)
			}
		})
	}
}

// Dropping an answer leaves the tile waiting for the run that replaced it, and
// that one is taken in.
func TestADroppedAnswerDoesNotEndTheWaitForTheNextOne(t *testing.T) {
	m := siteModel(t)
	m.tiles[1].resume()
	m, slow := tickHeld(m)
	late := siteAnswer(t, slow)
	switchTo(t, "")
	m, current := tickHeld(m)
	next, _ := m.Update(late)
	m = next.(Model)
	if !m.tiles[1].inFlight {
		t.Error("the late answer ended the wait for the run that is still out")
	}
	m = delivered(t, m, current)
	if got := siteSays(t, m); got != "localhost" {
		t.Errorf("the tile says %q, want the answer of the run after the switch", got)
	}
}

// siteHealth is what an overview answers: the worst of it first, a line that is red
// and names its figure, and calls that wait.
func siteHealth(host string) view.View {
	return view.KeyValue{
		Pairs: []view.Pair{
			{Key: "status", Value: "fail — the disk is full"},
			{Key: "host", Value: host},
			{Key: "disk", Value: "fail — 98%", Figure: "disk"},
			{Key: waitingKey, Value: "2 — w to answer"},
		},
		Numbers: map[string]float64{"disk": 98},
	}
}

// siteOn is the dashboard with the environment from switched on, "" for none, and
// site.status run there once for each of errs: nil is an answer, siteHealth's, and
// anything else the run's failure. Everywhere else it answers.
func siteOn(t *testing.T, from string, dash config.Dashboard, errs ...*view.Error) (Model, *siteRuns) {
	t.Helper()
	runs := &siteRuns{}
	m := siteBoardOf(t, runs, dash)
	switchTo(t, from)
	runs.answer = func(host string) (view.View, error) {
		if err := errs[min(len(runs.hosts), len(errs))-1]; err != nil {
			return nil, err
		}
		return siteHealth(host), nil
	}
	for ref, pin := range m.pins {
		if ref == from {
			continue // the bind of the environment is its own
		}
		next, _ := m.Update(bindCmd(m.reg, ref, pin.stamp)()) // which Init starts
		m = next.(Model)
	}
	for range errs {
		m.tiles[1].lastFired = time.Time{}
		m = tickedOver(t, m)
	}
	if len(runs.hosts) != len(errs) {
		t.Fatalf("the tile ran %d times under %q, want %d", len(runs.hosts), from, len(errs))
	}
	runs.answer = func(host string) (view.View, error) { return siteHealth(host), nil }
	return m, runs
}

var siteTiles = config.Dashboard{Tiles: []config.Tile{{ID: "site.status", Section: "sites"}, {ID: "site.clock"}}}

// bindLanded is the model once what a switch started has landed, its bind among it, and the
// runs that started in turn, not answered. With nothing switched on there is no bind,
// and those are the runs of the tick itself.
func bindLanded(t *testing.T, m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	if m.active == "" {
		return m, cmd
	}
	var runs []tea.Cmd
	for _, msg := range answers(cmd) {
		next, more := m.Update(msg)
		m = next.(Model)
		runs = append(runs, more)
	}
	if m.bound == nil {
		t.Fatalf("%s is not bound", m.active)
	}
	return m, tea.Batch(runs...)
}

// switched is the dashboard with the environment to switched on and everything it asked
// for answered. until is called at the two moments a person can look at before that: once
// the switch is seen, and once its tiles have been asked.
func switched(t *testing.T, m Model, to string, until func(when string, m Model)) Model {
	t.Helper()
	switchTo(t, to)
	m, cmd := tickHeld(m)
	until("once the switch is seen", m)
	m, cmd = bindLanded(t, m, cmd)
	until("once its tiles are asked", m)
	return delivered(t, m, cmd)
}

// headAndBody is the tile's top border and what is under it, in words.
func headAndBody(m Model, width int) (head, body string) {
	head, body, _ = strings.Cut(plain(drawn(m, width)), "\n")
	return head, body
}

// asksForAttention is where the tile is told by a colour, or on the lines of the
// dashboard that count what is wrong, and "" where it is on none of them.
func asksForAttention(t *testing.T, m Model) string {
	t.Helper()
	panel := drawn(m, 60)
	for name, style := range map[string]lipgloss.Style{"bad": theme.BadText, "warning": theme.WarnText, "good": theme.GoodText} {
		if strings.Contains(panel, colourOf(t, style)) {
			return "the tile is drawn with the " + name + " colour"
		}
	}
	if head, _ := headAndBody(m, 60); strings.ContainsAny(head, "●✗") {
		return "its head has a dot: " + head
	}
	if says := stripSays(t, m); strings.Contains(says, "●") {
		return "the attention line says " + says
	}
	if m.nextProblem() != 0 || m.offersNextProblem() {
		return "! goes to it"
	}
	if len(m.attentionCommands()) > 0 {
		return "the command list has it"
	}
	if header := plain(m.renderSectionHeader(m.sectionRuns()[0], false)); strings.Contains(header, "bad") {
		return "its section's header says " + header
	}
	return ""
}

// **A switch left the previous environment's figures under the new one's name**, in full
// colour, for as long as the new environment took to answer: a second for the bind and
// however long the service took. Until then they are drawn as an answer that is not
// current, saying whose it is, and what they say is wrong is not this environment's.
//
// The lines of the tile are the same ones all along. It is only the colours that go and
// the head that changes, so nothing under the tile moves.
func TestAnAnswerFromAnotherEnvironmentSaysWhoseItIs(t *testing.T) {
	for name, errs := range map[string][]*view.Error{
		"an answer":                      {nil},
		"an error":                       {timedOut()},
		"a refresh that failed":          {nil, timedOut()},
		"a paused tile":                  {refused(), refused()},
		"one paused after it did answer": {nil, refused(), refused()},
	} {
		for _, way := range []struct{ from, to, says string }{
			{"prod", "staging", "from prod"}, {"", "prod", "from base"}, {"prod", "", "from prod"},
		} {
			t.Run(name+", "+way.says+" to "+way.to, func(t *testing.T) {
				m, _ := siteOn(t, way.from, siteTiles, errs...)
				if asksForAttention(t, m) == "" {
					t.Fatal("the tile asks for nothing before the switch, and the test proves nothing")
				}
				_, before := headAndBody(m, 60)
				tall := wholeHeight(m.asReturned(1), 60)
				m = switched(t, m, way.to, func(when string, m Model) {
					head, body := headAndBody(m, 60)
					if !strings.Contains(head, " "+way.says+" ") || strings.Contains(head, "as of") {
						t.Errorf("%s the head does not say %q: %s", when, way.says, head)
					}
					if body != before {
						t.Errorf("%s the lines of the tile are not the ones it had:\n%s\nwant\n%s", when, body, before)
					}
					if lines := strings.Join(drawTile(m.asReturned(1), 60, false, everyLine).lines, "\n"); lines != dimmed(lines) {
						t.Errorf("%s the lines of the tile are not all muted: %q", when, lines)
					}
					if got := wholeHeight(m.asReturned(1), 60); got != tall {
						t.Errorf("%s the tile is %d lines tall, and was %d", when, got, tall)
					}
					if why := asksForAttention(t, m); why != "" {
						t.Errorf("%s: %s", when, why)
					}
					if says := stripSays(t, m); !strings.Contains(says, "1 of 2 tiles still loading") {
						t.Errorf("%s the attention line says %q, want the tile counted as one that has not answered", when, says)
					}
					if header := plain(m.renderSectionHeader(m.sectionRuns()[0], false)); !strings.Contains(header, "1 loading") {
						t.Errorf("%s the header of its section is %q, want it counted as one that has not answered", when, header)
					}
				})
				if head, _ := headAndBody(m, 60); strings.Contains(head, "from ") {
					t.Errorf("the tile answered and its head still says %s", head)
				}
				if asksForAttention(t, m) == "" {
					t.Error("the answer of the environment that is on asks for nothing")
				}
			})
		}
	}
}

// What a tile last knew is not the answer to fall back on when it was another
// environment that said it, and the first run of the new one is as likely to fail as any.
func TestAFailureUnderTheNewEnvironmentIsNotDrawnAsThePreviousOnesAnswer(t *testing.T) {
	m, runs := siteOn(t, "prod", siteTiles, nil)
	runs.answer = func(string) (view.View, error) { return nil, timedOut() }
	m = switched(t, m, "staging", func(string, Model) {})
	head, body := headAndBody(m, 60)
	if !strings.Contains(body, "db.conn.timeout") || strings.Contains(body, "prod.internal") {
		t.Errorf("staging did not answer and the tile is\n%s", body)
	}
	if strings.Contains(head, "as of") || strings.Contains(head, "from") {
		t.Errorf("staging did not answer and the head is %s", head)
	}
	if asksForAttention(t, m) == "" {
		t.Error("staging did not answer and nothing says so")
	}
}

// How a figure moved is one environment's story, and the first reading of another is not
// the next point of it.
func TestTheReadingsOfAFigureStartAgainInAnotherEnvironment(t *testing.T) {
	m, _ := siteOn(t, "prod", siteTiles, nil, nil, nil)
	if got := len(rawOf(m).trend["disk"]); got != 3 {
		t.Fatalf("prod's runs left %d readings, want 3", got)
	}
	m = switched(t, m, "staging", func(string, Model) {})
	if got := len(rawOf(m).trend["disk"]); got != 1 {
		t.Errorf("after staging's first run the tile holds %d readings, want its one", got)
	}
}

// Back before the other environment answered, what the tile holds is this one's again,
// and the answer that was on its way is not taken in over it.
func TestSwitchingBackBeforeTheAnswerIsAsIfNobodyHadSwitched(t *testing.T) {
	m, _ := siteOn(t, "prod", siteTiles, nil)
	before := drawn(m, 60)
	switchTo(t, "staging")
	m, cmd := tickHeld(m)
	m, cmd = bindLanded(t, m, cmd)
	late := siteAnswer(t, cmd)

	switchTo(t, "prod")
	m, cmd = tickHeld(m)
	if got := drawn(m, 60); got != before {
		t.Errorf("back in prod the tile is\n%s\nwant it as it was\n%s", got, before)
	}
	next, _ := m.Update(late)
	m = next.(Model)
	if got := drawn(m, 60); got != before {
		t.Errorf("staging's answer came in under prod and the tile is\n%s", got)
	}
	m, _ = bindLanded(t, m, cmd)
	next, _ = m.Update(late)
	if got := drawn(next.(Model), 60); got != before {
		t.Errorf("staging's answer came in once prod was bound again and the tile is\n%s", got)
	}
}

// A switch is nothing to a tile that does not follow it: one pinned to a profile, one no
// environment could state anything of, and one of a plugin that neither environment says
// anything about. They keep their colours, and their place in what needs attention.
func TestATileTheSwitchIsNotAboutIsDrawnAsItWas(t *testing.T) {
	for name, tt := range map[string]struct {
		dash     config.Dashboard
		from, to string
	}{
		"pinned to a profile":                    {config.Dashboard{Tiles: []config.Tile{{ID: "site.status", Profile: "prod", Section: "sites"}}}, "", "staging"},
		"pinned to the one that is switched off": {config.Dashboard{Tiles: []config.Tile{{ID: "site.status", Profile: "prod", Section: "sites"}}}, "prod", ""},
		"the environments do not speak of it":    {siteTiles, "", "elsewhere"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := siteOn(t, tt.from, tt.dash, nil)
			before := drawn(m, 60)
			m = switched(t, m, tt.to, func(when string, m Model) {
				if got := drawn(m, 60); got != before {
					t.Errorf("%s the tile is\n%s\nwant it as it was\n%s", when, got, before)
				}
				if asksForAttention(t, m) == "" {
					t.Errorf("%s what the tile says is wrong is no longer counted", when)
				}
			})
			if head, _ := headAndBody(m, 60); strings.Contains(head, "from ") {
				t.Errorf("after the switch the head is %s", head)
			}
		})
	}
	t.Run("the one it was opened under does not speak of it", func(t *testing.T) {
		m := siteBoardOf(t, &siteRuns{}, siteTiles)
		switchTo(t, "elsewhere")
		m = New(m.reg, m.dash, nil)
		m = delivered(t, m, tea.Batch(refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor),
			bindCmd(m.reg, m.active, m.boundStamp)))
		if got := siteSays(t, m); got != "localhost" {
			t.Fatalf("under an environment that says nothing of it the tile says %q", got)
		}
		switchTo(t, "")
		m, _ = tickHeld(m)
		if head, _ := headAndBody(m, 60); strings.Contains(head, "from ") {
			t.Errorf("with that environment off the head is %s", head)
		}
	})
	t.Run("nothing an environment could state", func(t *testing.T) {
		m, _ := siteOn(t, "prod", siteTiles, nil)
		switched(t, m, "staging", func(when string, m Model) {
			if clock := m.asReturned(2); clock.kept != nil {
				t.Errorf("%s the clock is drawn as another environment's: %+v", when, clock.kept)
			}
		})
	})
}

// A tile with no answer has none that could be another environment's.
func TestATileThatHasNotAnsweredSaysSoAfterASwitch(t *testing.T) {
	for name, tt := range map[string]struct {
		notBefore time.Time
		says      string
	}{
		"loading":                    {time.Time{}, "loading…"},
		"waiting for its first pace": {time.Now().Add(time.Hour), "not run yet"},
	} {
		t.Run(name, func(t *testing.T) {
			m := siteBoardOf(t, &siteRuns{}, siteTiles)
			m.tiles[1].notBefore = tt.notBefore
			switched(t, m, "prod", func(when string, m Model) {
				head, body := headAndBody(m, 60)
				if !strings.Contains(body, tt.says) || strings.Contains(head, "from") {
					t.Errorf("%s the tile that never ran is\n%s\n%s", when, head, body)
				}
			})
		})
	}
}

// The value on the clipboard says nothing of where it came from, so it is the
// environment's that is on or there is none to copy.
func TestAValueOfAnotherEnvironmentIsNotCopied(t *testing.T) {
	m, _ := siteOn(t, "prod", siteTiles, nil)
	m.selected = 1
	offered := func(m Model) bool { return strings.Contains(footerOf(m.dashFooter(), 2), "copy value") }
	if !offered(m) {
		t.Fatal("the tile's value is not offered before the switch, and the test proves nothing")
	}
	m = switched(t, m, "staging", func(when string, m Model) {
		if v := m.tileReturned(1); v != nil || offered(m) {
			t.Errorf("%s c would copy prod's value: %v", when, v)
		}
	})
	if !offered(m) {
		t.Error("staging answered and its value is not offered")
	}
}

// The screen an environment links can have the same tile with other inputs, and then what
// the tile is drawn from is only the copy carried over with it (rebuildTiles).
func TestAnAnswerCarriedToATileWithOtherInputsSaysWhoseItIs(t *testing.T) {
	m, _ := siteOn(t, "prod", siteTiles, nil)
	switchTo(t, "staging")
	m, _ = tickHeld(m)
	m.tiles[1].values = map[string]any{"host": "replica.internal"}
	if head, _ := headAndBody(m, 60); !strings.Contains(head, " from prod ") {
		t.Errorf("the head does not say whose answer it is: %s", head)
	}
	if why := asksForAttention(t, m); why != "" {
		t.Error(why)
	}
}

// Two tiles of one capability share its key, and whose answer each holds goes with the
// answer and not with the key: the second here has not answered under staging, and the
// first has.
func TestEachOfTwoTilesOfOneCapabilitySaysWhoseItsOwnAnswerIs(t *testing.T) {
	m := siteBoardOf(t, &siteRuns{}, config.Dashboard{Tiles: []config.Tile{
		{ID: "site.status"}, {ID: "site.status", With: map[string]any{"host": "replica.internal"}},
	}})
	switchTo(t, "prod")
	m = tickedOver(t, m)
	switchTo(t, "staging")
	m, cmd := tickHeld(m)
	m, cmd = bindLanded(t, m, cmd)
	next, _ := m.Update(siteAnswer(t, cmd))
	m = next.(Model)
	m.rebuildTiles()
	for i, want := range map[int]string{1: "", 2: "prod"} {
		from := ""
		if kept := m.asReturned(i).kept; kept != nil {
			from = kept.from
		}
		if from != want {
			t.Errorf("tile %d is drawn as an answer from %q, want %q", i, from, want)
		}
	}
}

// Whose answer it is has to be there on the narrowest tile, a third of a wide screen or
// half of an 80-column one, whatever the environment is called.
func TestTheEnvironmentOfAnAnswerFitsANarrowTile(t *testing.T) {
	long := "customer-platform-production-eu-west"
	for _, tt := range []struct {
		id, from string
		width    int
		says     string
	}{
		{"site.status", "staging", 60, " from staging "},
		{"site.status", "staging", 39, " from staging "},
		{"site.status", long, 80, " from " + long + " "},
		{"site.status", long, 39, " from custome…u-west "},
		{"kube.deployment.list", "staging", 39, " staging "},
		{"kube.deployment.list", long, 39, " cust…est "},
		// Measured as it is drawn, so the id beside it is still whole.
		{"kube.deployment.list", "st\u202eg", 39, " st\\u…2eg "},
	} {
		tl := tile{cap: plugin.Capability{ID: tt.id}, kept: &keptAnswer{view: view.Text{Body: "up"}, from: tt.from}}
		panel := renderTile(tl, tt.width, 4, false, false)
		head, _, _ := strings.Cut(plain(panel), "\n")
		if !strings.Contains(head, tt.id) || !strings.Contains(head, tt.says) {
			t.Errorf("in %d cells the head is %s, want %q in it", tt.width, head, tt.says)
		}
		assertExact(t, panel, tt.width, 4)
	}
}
