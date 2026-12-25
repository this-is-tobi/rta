package tui

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// mastRows is a plugin whose one list, mast.list, has a hundred rows and shows as many as
// its limit says, and that says of every run what limit it was given.
type mastRows struct {
	byDefault, most int
	fails           bool
	asked           []int
}

func (r *mastRows) last(t *testing.T) int {
	t.Helper()
	if len(r.asked) == 0 {
		t.Fatal("the list did not run")
	}
	return r.asked[len(r.asked)-1]
}

func (r *mastRows) plugin() plugin.Plugin {
	return plugin.Plugin{Name: "mast", Summary: "masts", Capabilities: []plugin.Capability{{
		ID: "mast.list", Summary: "the masts there are", Safety: plugin.Read, Idempotent: true, Live: true,
		Refresh: time.Minute,
		Inputs: []plugin.Field{
			{Name: "yard", Type: plugin.String, Positional: true, Help: "whose"},
			{Name: "limit", Type: plugin.Int, Config: "list.limit", Default: r.byDefault, Min: 1, Max: r.most, Help: "how many"},
			{Name: "all", Type: plugin.Bool, Help: "sunk ones too"},
		},
		Toggles: []plugin.Toggle{{Key: "V", Label: "sunk", Input: "all"}},
		Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "mast.show", Source: plugin.ActionRow}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			r.asked = append(r.asked, req.Int("limit"))
			if r.fails {
				return nil, view.Errorf("mast.list.failed", "nobody answered")
			}
			rows := view.Table{Columns: []view.Column{{Name: "NUMBER"}}, Total: 100}
			for i := range min(req.Int("limit"), 100) {
				rows.Rows = append(rows.Rows, []string{strconv.Itoa(i + 1)})
			}
			return rows, nil
		},
	}, {
		ID: "mast.show", Summary: "one mast", Safety: plugin.Read, Idempotent: true,
		Inputs: []plugin.Field{{Name: "number", Type: plugin.String, Positional: true, Required: true, Help: "which"}},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.Text{Body: "a mast"}, nil
		},
	}}}
}

// masts is a shell of that size over the plugin, before anything ran.
func masts(t *testing.T, r *mastRows, w, h int) Model {
	t.Helper()
	return mastsUnder(t, r, config.Config{}, w, h)
}

func mastsUnder(t *testing.T, r *mastRows, cfg config.Config, w, h int) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	if err := reg.Register(r.plugin()); err != nil {
		t.Fatal(err)
	}
	sized, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: w, Height: h})
	return sized.(Model)
}

// mastsListed is m on the list, opened by its name, and where there is a fill from its form
// with what that types into it.
func mastsListed(t *testing.T, m Model, fill func(Model) Model) Model {
	t.Helper()
	m = fromSearch(t, m, "mast.list")
	if fill != nil {
		m = sendForm(t, fill(press(t, m, "e")))
	}
	if m.mode != modeResult {
		t.Fatalf("the list did not open: %v", m.mode)
	}
	return m
}

// A list that shows twenty rows showed twenty on a screen with room for fifty, over an
// empty half, and the rest was a key or a form away.
func TestAListAsksForTheRowsOfItsPane(t *testing.T) {
	for name, tc := range map[string]struct {
		w, h, byDefault, most, want int
	}{
		"as many as there is room for":       {120, 40, 5, 60, 33},
		"on a small terminal":                {80, 24, 5, 60, 17},
		"never fewer than the default":       {80, 24, 20, 60, 20},
		"never more than the input's own":    {120, 80, 5, 60, 60},
		"never fewer where nothing has room": {80, 6, 5, 60, 5},
	} {
		t.Run(name, func(t *testing.T) {
			r := &mastRows{byDefault: tc.byDefault, most: tc.most}
			m := mastsListed(t, masts(t, r, tc.w, tc.h), nil)
			if got := r.last(t); got != tc.want {
				t.Errorf("a pane of %d lines asked for %d rows, want %d", tc.h, got, tc.want)
			}
			// All of what was asked for is on the pane, and the pane is full of it.
			if tc.want > tc.byDefault && tc.want < tc.most {
				if !m.viewport.AtTop() || !m.viewport.AtBottom() {
					t.Errorf("the rows asked for do not fit the pane:\n%s", plain(m.View().Content))
				}
				if got := m.viewport.TotalLineCount(); got != m.viewport.Height() {
					t.Errorf("the answer is %d lines on a pane of %d", got, m.viewport.Height())
				}
			}
		})
	}
}

// Whoever stated a limit gets the rows they stated: in the form, in the configuration, in
// a profile, or as the values a connection allows.
func TestALimitSomebodyStatedIsTheOneAListRunsWith(t *testing.T) {
	under := func(c config.Connection) config.Config {
		return config.Config{Profiles: map[string]config.Profile{"harbour": {Plugins: map[string]config.Connection{"mast": c}}}}
	}
	for name, tc := range map[string]struct {
		cfg      config.Config
		stated   statedConfigOf
		switched bool
		call     string
		typed    string
		want     int
	}{
		"in the form":                        {typed: "7", want: 7},
		"in a call, the default itself":      {call: "mast.list limit=5", want: 5},
		"in the configuration":               {stated: statedConfigOf{"list": map[string]any{"limit": 9}}, want: 9},
		"in a profile":                       {cfg: under(config.Connection{Set: map[string]any{"list.limit": 8}}), switched: true, want: 8},
		"as the values a connection allows":  {cfg: under(config.Connection{Only: map[string]any{"list.limit": []any{5, 10}}}), switched: true, want: 5},
		"as the one value a connection does": {cfg: under(config.Connection{Only: map[string]any{"list.limit": []any{10}}}), switched: true, want: 10},
	} {
		t.Run(name, func(t *testing.T) {
			r := &mastRows{byDefault: 5, most: 60}
			m := mastsUnder(t, r, tc.cfg, 120, 40)
			if tc.stated != nil {
				m.pluginCfg = tc.stated
			}
			if tc.switched {
				switchTo(t, "harbour")
			}
			m = fromSearch(t, m, cmp.Or(tc.call, "mast.list"))
			switch {
			case tc.typed != "":
				sendForm(t, fillBox(t, press(t, m, "e"), "limit", tc.typed))
			case tc.call != "":
				sendForm(t, m)
			}
			if got := r.last(t); got != tc.want {
				t.Errorf("the list ran with a limit of %d, want the %d that was stated", got, tc.want)
			}
		})
	}
}

// The rows a pane has room for are the page's and not the question's: nothing that says
// what was asked says them, and nothing that asks it another time somewhere else.
func TestTheRowsOfAPaneAreNoPartOfWhatWasAsked(t *testing.T) {
	r := &mastRows{byDefault: 5, most: 60}
	m := mastsListed(t, masts(t, r, 120, 40), func(m Model) Model { return fillBox(t, m, "yard", "north") })
	m = play(t, m, "M")
	if got := r.last(t); got != 60 {
		t.Fatalf("M asked for %d rows of a list of 33, want the input's most, 60", got)
	}
	if got := topBorderOf(m); !strings.Contains(got, "mast.list  north ") || strings.Contains(got, "limit") {
		t.Errorf("the title says a limit nobody typed: %s", got)
	}
	if got := kept(t, m); !slices.Equal(got, []string{"mast.list yard=north"}) {
		t.Errorf("the run is kept as %v, want what was typed", got)
	}
	if _, held := m.lastValues["limit"]; held {
		t.Errorf("the page holds a limit nobody typed: %v", m.lastValues)
	}
	if got := boxText(press(t, m, "e"), "limit"); got != "5" {
		t.Errorf("the form of the page opens on a limit of %s, want the default", got)
	}
}

// M raises the limit a person typed where they typed it, as the number they would have
// changed.
func TestMRaisesALimitThatWasTyped(t *testing.T) {
	r := &mastRows{byDefault: 5, most: 60}
	m := play(t, mastsListed(t, masts(t, r, 120, 40), func(m Model) Model { return fillBox(t, m, "limit", "7") }), "M")
	if got := r.last(t); got != 14 {
		t.Errorf("M asked for %d rows, want twice the 7 there were", got)
	}
	if got := topBorderOf(m); !strings.Contains(got, "limit 14") {
		t.Errorf("the title does not say the limit the page was raised to: %s", got)
	}
}

// Nor is M held to a limit the configuration states, which is where the rows it adds to
// came from, and it is to the values a connection allows, which are the only ones.
func TestMGoesPastAConfiguredLimitAndNotPastAConnections(t *testing.T) {
	t.Run("the configuration's", func(t *testing.T) {
		r := &mastRows{byDefault: 5, most: 60}
		m := masts(t, r, 120, 40)
		m.pluginCfg = statedConfigOf{"list": map[string]any{"limit": 9}}
		play(t, mastsListed(t, m, nil), "M")
		if got := r.last(t); got != 18 {
			t.Errorf("M asked for %d rows of a list the configuration holds at 9, want 18", got)
		}
	})
	t.Run("a connection's", func(t *testing.T) {
		r := &mastRows{byDefault: 5, most: 60}
		m := mastsUnder(t, r, config.Config{Profiles: map[string]config.Profile{"harbour": {
			Plugins: map[string]config.Connection{"mast": {Only: map[string]any{"list.limit": []any{5, 20}}}},
		}}}, 120, 40)
		switchTo(t, "harbour")
		m = play(t, mastsListed(t, m, nil), "M")
		if len(r.asked) != 1 {
			t.Errorf("M ran the list with %v, past what the connection allows", r.asked)
		}
		if m.result.err == nil {
			t.Error("M past what the connection allows is not refused")
		}
	})
}

// A window dragged larger is not a question. The rows come with the next run somebody asks
// for, or that the page makes of itself.
func TestAResizedPageDoesNotRunAgainForItsRows(t *testing.T) {
	r := &mastRows{byDefault: 5, most: 60}
	m := mastsListed(t, masts(t, r, 80, 24), nil)
	m = pump(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if len(r.asked) != 1 || r.last(t) != 17 {
		t.Fatalf("a resized page ran again: limits %v, want 17 and nothing after it", r.asked)
	}
	if m = play(t, m, "r"); r.last(t) != 33 {
		t.Errorf("run again on the larger pane, the list was asked for %d rows, want 33", r.last(t))
	}
	m = pump(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	play(t, m, "r")
	if got := r.last(t); got != 33 {
		t.Errorf("run again on a smaller pane, the list was asked for %d rows, want the 33 that were read", got)
	}
}

// The rows somebody asked for with M are the page's until they leave it: a run of the same
// page, whoever makes it, does not take them away.
func TestTheRowsMAskedForStayThePages(t *testing.T) {
	raised := func(t *testing.T) (*mastRows, Model) {
		r := &mastRows{byDefault: 5, most: 60}
		m := play(t, mastsListed(t, masts(t, r, 80, 24), nil), "M")
		if got := r.last(t); got != 34 {
			t.Fatalf("M asked for %d rows of a list of 17, want 34", got)
		}
		return r, m
	}
	for name, again := range map[string]func(*testing.T, *mastRows, Model){
		"run again": func(t *testing.T, _ *mastRows, m Model) { play(t, m, "r") },
		"a toggle":  func(t *testing.T, _ *mastRows, m Model) { play(t, m, "V") },
		"a tick": func(t *testing.T, _ *mastRows, m Model) {
			delivered(t, m, m.refreshInPlace(m.current, m.lastValues, false))
		},
		"the way back": func(t *testing.T, r *mastRows, m Model) {
			ran := len(r.asked)
			m = play(t, m, "enter")
			if m.current.ID != "mast.show" {
				t.Fatalf("enter did not open the row: %s", m.current.ID)
			}
			if play(t, m, "esc"); len(r.asked) != ran+1 {
				t.Fatal("esc did not read the list again")
			}
		},
		"after a run that failed": func(t *testing.T, r *mastRows, m Model) {
			r.fails = true
			m = play(t, m, "r")
			r.fails = false
			play(t, m, "r")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := raised(t)
			ran := len(r.asked)
			again(t, r, m)
			if got := r.last(t); len(r.asked) == ran || got != 34 {
				t.Errorf("the page was asked for %d rows (limits %v), want the 34 it had", got, r.asked)
			}
		})
	}
	t.Run("and not a page opened anew", func(t *testing.T) {
		r, m := raised(t)
		sendForm(t, press(t, m, "e"))
		if got := r.last(t); got != 17 {
			t.Errorf("a call sent from the form was asked for %d rows, want the pane's 17", got)
		}
	})
}

// More rows of the same list are other rows: one that is not among them went nowhere, and
// is not said to have gone.
func TestMoreRowsOfAListDoNotSayThatARowLeft(t *testing.T) {
	r := &mastRows{byDefault: 5, most: 60}
	m := press(t, mastsListed(t, masts(t, r, 80, 24), nil), "down")
	c := m.current
	inner := c.Run
	c.Run = func(ctx context.Context, req plugin.Request) (view.View, error) {
		v, err := inner(ctx, req)
		rows := v.(view.Table)
		rows.Rows = slices.Delete(rows.Rows, 1, 2)
		return rows, err
	}
	m.current = c
	if refreshed := play(t, m, "r"); refreshed.left.text == "" {
		t.Fatal("a row that left an unchanged list is not said, so this test would show nothing")
	}
	if m = play(t, m, "M"); m.left.text != "" {
		t.Errorf("asked for more rows, the page says %q", m.left.text)
	}
}

// What a limit counts is for the capability to say, and nothing in the declaration says it
// in a word. Told here for each of the built-ins that has one, so that a new one is looked
// at: the rows of the table that is the whole answer, and never how deep a tree goes, what
// is ranked beside a total, or how much of a file is read.
func TestOnlyTheRowsOfAWholeTableFillAPane(t *testing.T) {
	want := map[string]bool{
		"agent.log": true, "agent.session.list": true, "eol.products": true, "git.log": true,
		"gitignore.list": true, "sys.ps": true,
		"agent.session.show": false, "fs.tree": false, "fs.usage": false, "git.blame": false,
	}
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range reg.Capabilities() {
		if !slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == limitInput }) {
			continue
		}
		fills, known := want[c.ID]
		if !known {
			t.Errorf("%s has a limit this test does not know: say whether it is the rows of a table that is the whole answer", c.ID)
			continue
		}
		if _, got := rowLimit(c); got != fills {
			t.Errorf("rowLimit(%s) = %v, want %v", c.ID, got, fills)
		}
		delete(want, c.ID)
	}
	for id := range want {
		t.Errorf("%s has no limit any more", id)
	}
}

// The declarations a plugin may make that are no list to fill a pane with.
func TestWhatIsNoRowLimit(t *testing.T) {
	base := func() plugin.Capability {
		return (&mastRows{byDefault: 5, most: 60}).plugin().Capabilities[0]
	}
	if _, ok := rowLimit(base()); !ok {
		t.Fatal("the list the other cases are made from has no row limit")
	}
	for name, change := range map[string]func(*plugin.Capability){
		"of a write":              func(c *plugin.Capability) { c.Safety = plugin.Write },
		"with no default":         func(c *plugin.Capability) { c.Inputs[1].Default = nil },
		"with no maximum":         func(c *plugin.Capability) { c.Inputs[1].Max = nil },
		"that is none by default": func(c *plugin.Capability) { c.Inputs[1].Default = 0 },
		"of pages": func(c *plugin.Capability) {
			c.Inputs = append(c.Inputs, plugin.Field{Name: pageInput, Type: plugin.Int})
		},
		"of the lists of a page":   func(c *plugin.Capability) { c.Actions[0].Section = "masts" },
		"of the nodes of a tree":   func(c *plugin.Capability) { c.Actions[0].Source = plugin.ActionNode },
		"of a page with a summary": func(c *plugin.Capability) { c.Detailed, c.Actions = true, nil },
	} {
		c := base()
		change(&c)
		if _, ok := rowLimit(c); ok {
			t.Errorf("a limit %s fills the pane", name)
		}
	}
}
