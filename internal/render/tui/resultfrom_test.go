package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/theme/themetest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Where an answer came from is what its call was made with, whatever is switched on by
// the time it is read.

// siteFrom is the answer of site.status on its page, its form having handed back values,
// with on switched on and before the queue was looked at again.
func siteFrom(t *testing.T, on string, values map[string]any) Model {
	t.Helper()
	m := siteBoard(t, &siteRuns{})
	if on != "" {
		switchTo(t, on)
	}
	c := mustCap(t, m.reg, "site.status")
	m.lastValues = values
	m = delivered(t, m, m.startRun(c, values, false))
	if m.mode != modeResult || m.result.err != nil {
		t.Fatalf("mode %v with %v, want the answer", m.mode, m.result.err)
	}
	return m
}

// lookedAgain is m after the next look at the queue, the one clock there is on a page
// that does not refresh itself.
func lookedAgain(t *testing.T, m Model) Model {
	t.Helper()
	next, _ := m.Update(waitingMsg{})
	return next.(Model)
}

func picks(name string) map[string]any { return map[string]any{profileInput: name} }

// The answer of staging stood under a prompt, a badge and a next call that were all
// about prod, and nothing on its page said whose it was.
func TestAnAnswerSaysWhichEnvironmentItCameFrom(t *testing.T) {
	stays := func(*testing.T) {}
	to := func(name string) func(*testing.T) { return func(t *testing.T) { switchTo(t, name) } }
	moves := func(name string) func(*testing.T) {
		return func(t *testing.T) { editProfile(t, name, moveHost("elsewhere.internal")) }
	}
	for name, tc := range map[string]struct {
		on    string
		pick  map[string]any
		then  func(*testing.T)
		want  string
		warns bool
	}{
		"the environment on":                             {"staging", nil, stays, "from staging", false},
		"another switched on since":                      {"staging", nil, to("prod"), "from staging, now prod", true},
		"switched off since":                             {"staging", nil, to(""), "from staging, now base", true},
		"one that says nothing of the plugin, since":     {"staging", nil, to("elsewhere"), "from staging, now base", true},
		"its connection edited since":                    {"staging", nil, moves("staging"), "from staging, edited since", true},
		"another's connection edited since":              {"staging", nil, moves("prod"), "from staging", false},
		"nothing on":                                     {"", nil, stays, "", false},
		"one switched on since nothing was":              {"", nil, to("prod"), "from base, now prod", true},
		"one that says nothing of the plugin":            {"elsewhere", nil, stays, "", false},
		"what the form opened on":                        {"staging", picks("staging"), stays, "from staging", false},
		"what the form opened on, another on since":      {"staging", picks("staging"), to("prod"), "from staging, now prod", true},
		"one picked past the one on":                     {"staging", picks("prod"), stays, "from prod", false},
		"one picked past the one on, which moved":        {"staging", picks("prod"), to(""), "from prod", false},
		"one picked past the one on, edited since":       {"staging", picks("prod"), moves("prod"), "from prod, edited since", true},
		"one picked with nothing on":                     {"", picks("prod"), stays, "from prod", false},
		"one picked with nothing on, another on since":   {"", picks("prod"), to("staging"), "from prod, now staging", true},
		"one picked with nothing on, itself on since":    {"", picks("prod"), to("prod"), "from prod", false},
		"the base configuration, picked past the one on": {"staging", picks(profileNoneLabel), stays, "from base", false},
		"the base configuration, picked with nothing on": {"", picks(profileNoneLabel), stays, "", false},
		"that, and an environment on since":              {"", picks(profileNoneLabel), to("prod"), "from base, now prod", true},
	} {
		t.Run(name, func(t *testing.T) {
			m := siteFrom(t, tc.on, tc.pick)
			tc.then(t)
			m = lookedAgain(t, m)
			if got := lineOver(m); got != tc.want {
				t.Fatalf("the line reads %q, want %q", got, tc.want)
			}
			if tc.want == "" {
				return
			}
			colour, want := themetest.ColourBefore(t, m.viewport.GetContent(), tc.want), themetest.ColourOf(theme.Subtle)
			if tc.warns {
				want = themetest.ColourOf(theme.WarnText)
			}
			if colour != want {
				t.Errorf("%q is drawn in %s, want %s", tc.want, colour, want)
			}
		})
	}
}

// A page is asked before the switch and answered after it, which the slow ones are: the
// answer is of the environment it was asked in.
func TestAnAnswerIsFromWhereItWasAskedAndNotWhereItLanded(t *testing.T) {
	m := siteBoard(t, &siteRuns{})
	switchTo(t, "staging")
	c := mustCap(t, m.reg, "site.status")
	landed := answers(m.startRun(c, nil, false))
	switchTo(t, "prod")
	for _, msg := range landed {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	if got, want := lineOver(m), "from staging, now prod"; got != want {
		t.Errorf("the line reads %q, want %q", got, want)
	}
}

// What takes no connection comes from nowhere that could be another place.
func TestAnAnswerThatTakesNoConnectionNamesNoEnvironment(t *testing.T) {
	m := siteBoard(t, &siteRuns{})
	switchTo(t, "staging")
	m = delivered(t, m, m.startRun(mustCap(t, m.reg, "site.clock"), nil, false))
	switchTo(t, "prod")
	if got := lineOver(lookedAgain(t, m)); got != "" {
		t.Errorf("the line reads %q, want nothing", got)
	}
}

// A page that refreshes itself follows the environment, so its rows are the one's before
// for as long as the refresh takes, which against a server that is down is for good.
func TestALivePageSaysWhoseRowsItHoldsUntilTheNextAnswer(t *testing.T) {
	inBubble(t, noShares, func(t *testing.T, s *shares) {
		sc := opened(t, s, sites(1), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
		defer sc.ends(s)
		sc.moves(site(0))
		sc.opensWith(nil)
		if got := lineOver(sc.m); !strings.Contains(got, "from site0") {
			t.Fatalf("the line reads %q, want the environment it came from", got)
		}
		s.goDown(siteHost(1, 0))
		switchTo(t, site(1))
		sc.passes(tileRefreshInterval)
		if got := lineOver(sc.m); !strings.Contains(got, "from site0, now site1") {
			t.Errorf("while the first refresh of site1 is out the line reads %q", got)
		}
		s.comeBack(siteHost(1, 0))
		sc.passes(tileRefreshInterval)
		if got := lineOver(sc.m); !strings.Contains(got, "from site1") || strings.Contains(got, "site0") {
			t.Errorf("with the answer of site1 on the page the line reads %q", got)
		}
	})
}

// enter on a preview is the consent to run, and where it ran the preview is where it
// says it would do it.
func TestAPreviewSaysWhichEnvironmentItIsOf(t *testing.T) {
	c := plugin.Capability{
		ID: "site.reset", Summary: "reset", Safety: plugin.Destructive,
		Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Text{Body: "would reset " + req.String("host")}, nil
		},
	}
	m := siteBoard(t, &siteRuns{})
	switchTo(t, "staging")
	next, _ := m.Update(previewOf(t, m.startConfirm(c, nil)))
	m = next.(Model)
	if m.mode != modeConfirm {
		t.Fatalf("mode %v, want the confirmation", m.mode)
	}
	if got, want := lineOver(m), "destructive · from staging"; got != want {
		t.Errorf("the line over the preview reads %q, want %q", got, want)
	}
	switchTo(t, "prod")
	if got, want := lineOver(lookedAgain(t, m)), "destructive · from staging, now prod"; got != want {
		t.Errorf("with prod on the line over the preview reads %q, want %q", got, want)
	}
}

// That the environment is another one is kept however narrow the pane is, as what is
// missing from the answer is, and what the line had to say of the rows goes first.
func TestAnotherEnvironmentIsSaidWhateverTheWidth(t *testing.T) {
	const long, longer = "acme-europe-staging", "acme-europe-production"
	rows := view.Table{Columns: []view.Column{{Name: "PID"}}, Rows: [][]string{{"1"}, {"2"}}, Total: 463}
	partial := rows
	partial.Warnings = []view.Error{{Code: "site.denied", Message: "a process could not be read"}}
	c := plugin.Capability{ID: "site.status", Safety: plugin.Write}
	for name, tc := range map[string]struct {
		view     view.View
		from, on string
		want     map[int]string
	}{
		"short names": {rows, "staging", "prod", map[int]string{
			120: "write · from staging, now prod · 2 of 463 rows · row 1/2",
			80:  "write · from staging, now prod · 2 of 463 rows · row 1/2",
			36:  "write · from staging, now prod",
		}},
		"long names": {rows, long, longer, map[int]string{
			120: "write · from " + long + ", now " + longer + " · 2 of 463 rows · row 1/2",
			80:  "write · from " + long + ", now " + longer + " · 2 of 463 rows",
			36:  "from acme…ing, now acme…ion",
		}},
		"beside what is missing": {partial, "staging", "prod", map[int]string{
			120: "write · from staging, now prod · 2 of 463 rows · row 1/2 · ⚠ partial (1 warning)",
			80:  "write · from staging, now prod · 2 of 463 rows · ⚠ partial (1 warning)",
			36:  "from staging, now prod · ⚠ partial",
		}},
		"beside what is missing, long names": {partial, long, longer, map[int]string{
			36: "now acme…ion · ⚠ partial",
		}},
	} {
		m := Model{current: c, mode: modeResult, result: resultMsg{cap: c, view: tc.view,
			from: &callPlace{on: tc.from, of: subject{env: tc.from}}, now: callPlace{on: tc.on, of: subject{env: tc.on}}}}
		for width, want := range tc.want {
			got := lineAt(m, width)
			if got != want {
				t.Errorf("%s at %d columns: the line reads %q, want %q", name, width, got, want)
			}
			if w := lipgloss.Width(got) + 1; w > width {
				t.Errorf("%s at %d columns: the line is %d wide", name, width, w)
			}
		}
	}
}

// The clock the line is brought up to date on is the queue's, which was there: a page
// where nothing would change starts none, and is not drawn again.
func TestTheLineAddsNoClockAndDrawsAgainOnlyWhatChanged(t *testing.T) {
	m := siteFrom(t, "staging", nil)
	m.viewport.SetContentLines([]string{"not drawn again"})
	next, cmd := m.Update(waitingMsg{})
	m = next.(Model)
	if got := m.viewport.GetContent(); got != "not drawn again" {
		t.Errorf("with nothing changed the pane was drawn again: %q", got)
	}
	if n := timersIn(cmd); n != 1 {
		t.Errorf("a look at the queue armed %d clocks, want its own next one", n)
	}
	switchTo(t, "prod")
	if got := lineOver(lookedAgain(t, m)); got != "from staging, now prod" {
		t.Errorf("the line reads %q after a switch", got)
	}
}

// timersIn is how many commands cmd is, none of them run: each is a clock here.
func timersIn(cmd tea.Cmd) int {
	if cmd == nil {
		return 0
	}
	msg, ok := resolveCmd(cmd)
	if batch, is := msg.(tea.BatchMsg); ok && is {
		n := 0
		for _, sub := range batch {
			n += timersIn(sub)
		}
		return n
	}
	return 1
}

// The connection somebody stated for the session was named by what was held by the time
// the page was drawn: one stated in its place put its own coordinate over the answer the
// first had given, and dropping it left the answer without the mark.
func TestAnAnswerOfAConnectionThatWasReplacedKeepsItsOwnName(t *testing.T) {
	first, second := config.Connection{Kube: "staging/databases/svc/postgres:5432"}, config.Connection{Kube: "prod/databases/svc/postgres:5432"}
	page := func(t *testing.T) Model {
		m := holding(adHocModel(t, adHocPlugin(nil)), "pgx", first)
		c := capNamed(t, m, "pgx.status")
		m.lastValues = picks(adHocLabel(first))
		m.width, m.height = 120, 30
		next, _ := m.Update(resultMsg{cap: c, view: view.Text{Body: "ok"}, via: plugin.TunnelKube,
			elapsed: time.Millisecond, from: m.madeAt(c, m.lastValues, "")})
		return next.(Model)
	}
	head := func(m Model) string { return strings.SplitN(plain(m.resultView()), "\n", 2)[0] }
	t.Run("as it is", func(t *testing.T) {
		m := lookedAgain(t, page(t))
		if got := head(m); !strings.Contains(got, "through staging/databases") {
			t.Errorf("the border reads %q", got)
		}
		if got := lineOver(m); got != "" {
			t.Errorf("the line says what the border does: %q", got)
		}
	})
	t.Run("another in its place", func(t *testing.T) {
		m := page(t)
		m.holdAdHoc("pgx", &second, adHocLabel(first), adHocLabel(second))
		m = lookedAgain(t, m)
		if got := head(m); !strings.Contains(got, "through staging/databases") || strings.Contains(got, "prod") {
			t.Errorf("the border reads %q over the answer of the first", got)
		}
		if got, want := lineOver(m), "from ad hoc, edited since"; got != want {
			t.Errorf("the line reads %q, want %q", got, want)
		}
	})
	t.Run("dropped", func(t *testing.T) {
		m := page(t)
		m.holdAdHoc("pgx", nil, adHocLabel(first), "")
		if got := head(lookedAgain(t, m)); !strings.Contains(got, "through staging/databases") {
			t.Errorf("the border reads %q", got)
		}
	})
}
