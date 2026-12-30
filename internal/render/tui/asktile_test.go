package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A tile with `ask: true` offers its capability and never runs it by itself. It is how
// a capability that has to be told something is on the dashboard at all.

// webRuns counts the runs of the web plugin's capabilities.
type webRuns map[string]int

// webPlugin is web.get, which has to be told a url, beside a slow read with nothing to
// ask, an ordinary read, one that reads a secret somebody may have given already, and
// a write.
func (a webRuns) webPlugin() plugin.Plugin {
	run := func(id string) func(context.Context, plugin.Request) (view.View, error) {
		return func(_ context.Context, req plugin.Request) (view.View, error) {
			a[id]++
			return view.Text{Body: id + " answered " + req.String("url")}, nil
		}
	}
	url := plugin.Field{Name: "url", Type: plugin.String, Positional: true, Required: true, Help: "request URL"}
	header := plugin.Field{Name: "header", Type: plugin.StringSlice, Help: "a header to send"}
	return plugin.Plugin{Name: "web", Summary: "web", Capabilities: []plugin.Capability{
		{ID: "web.get", Summary: "GET a URL and show status, timing and body", Safety: plugin.Read, NoPreview: true,
			Inputs: []plugin.Field{url, header, {Name: "bearer", Type: plugin.Secret, Help: "a token"},
				{Name: "api-key", Type: plugin.String, Help: "a key whose type its plugin got wrong"}}, Run: run("web.get"),
			Actions: []plugin.Action{
				{Key: "o", Label: "open", Target: "web.get", Source: plugin.ActionRow},
				{Key: "n", Label: "now", Target: "web.now"},
			}},
		{ID: "web.slow", Summary: "a read that takes its time", Safety: plugin.Read, Refresh: 2 * time.Hour, Run: run("web.slow")},
		{ID: "web.now", Summary: "what the web says now", Safety: plugin.Read, Run: run("web.now")},
		{ID: "web.down", Summary: "a read that fails", Safety: plugin.Read, NoPreview: true,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				a["web.down"]++
				return nil, view.Errorf("web.down", "the web is down")
			}},
		{ID: "web.vault", Summary: "what is locked away", Safety: plugin.Read, NoPreview: true,
			Inputs: []plugin.Field{{Name: "key", Type: plugin.Secret, Help: "what opens it"}}, Run: run("web.vault")},
		{ID: "web.post", Summary: "POST to a URL", Safety: plugin.Write, Inputs: []plugin.Field{url, header}, Run: run("web.post")},
	}}
}

// askModel is a dashboard of those entries, on a terminal of that size, before anything
// was run for it.
func askModel(t *testing.T, w, h int, dash config.Dashboard) (Model, webRuns) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := config.Write(config.Config{Dashboard: dash}); err != nil {
		t.Fatal(err)
	}
	runs := webRuns{}
	reg := registry.New()
	if err := reg.Register(runs.webPlugin()); err != nil {
		t.Fatal(err)
	}
	return sizedModel(t, New(reg, dash, nil), w, h), runs
}

// asking is an entry that asks for the url, with a header of its own.
func asking() config.Tile {
	return config.Tile{ID: "web.get", With: map[string]any{"header": []any{"X-Team: core"}}, Ask: true}
}

func TestATileThatAsksIsNeverRunByItself(t *testing.T) {
	refresh := func(m Model) (Model, tea.Cmd) {
		m.tickGen++
		return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor)
	}
	send := func(msg tea.Msg) func(Model) (Model, tea.Cmd) {
		return func(m Model) (Model, tea.Cmd) {
			next, cmd := m.Update(msg)
			return next.(Model), cmd
		}
	}
	for _, way := range []struct {
		name string
		does func(Model) (Model, tea.Cmd)
		// others says that this runs the ordinary tile beside them.
		others bool
	}{
		{"the start", func(m Model) (Model, tea.Cmd) { return m, m.Init() }, true},
		{"the timer", func(m Model) (Model, tea.Cmd) { return send(tickMsg{gen: m.tickGen})(m) }, true},
		{"r on the first", func(m Model) (Model, tea.Cmd) { m.selected = 1; return send(pressFor("r"))(m) }, false},
		{"r on the slow one", func(m Model) (Model, tea.Cmd) { m.selected = 2; return send(pressFor("r"))(m) }, false},
		{"a connection that changed", func(m Model) (Model, tea.Cmd) { resetDue(m.tiles, ""); return refresh(m) }, true},
		{"a change its plugin made", func(m Model) (Model, tea.Cmd) {
			post, _ := m.reg.Capability("web.post")
			staleAfter(m.tiles, post)
			return refresh(m)
		}, true},
		{"the tiles read again", func(m Model) (Model, tea.Cmd) { m.rebuildTiles(); resetDue(m.tiles, ""); return refresh(m) }, true},
	} {
		t.Run(way.name, func(t *testing.T) {
			m, runs := askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{asking(), {ID: "web.slow", Ask: true}, {ID: "web.now"}}})
			m, cmd := way.does(m)
			m = land(t, m, cmd)
			if runs["web.get"]+runs["web.slow"] != 0 {
				t.Errorf("the tiles that ask were run: %v", runs)
			}
			if (runs["web.now"] > 0) != way.others {
				t.Errorf("the ordinary tile ran %d times, so this is not the way that was meant", runs["web.now"])
			}
			for _, i := range []int{1, 2} {
				if text := plain(drawn2(m, i, 60)); strings.Contains(text, "loading…") || strings.Contains(text, "not run yet") {
					t.Errorf("a tile that waits to be asked says it is on its way:\n%s", text)
				}
			}
		})
	}
}

// drawn2 is tile i as the screen draws it, eight lines tall.
func drawn2(m Model, i, width int) string { return renderTile(m.asReturned(i), width, 8, false, false) }

// An answer that an ordinary tile of the capability kept in an earlier start is not the
// tile's that asks: it would stand there for good, since nothing runs to replace it.
func TestATileThatAsksIsNotGivenAKeptAnswer(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{nil}}
	starts := newStarts(t, script)
	starts.open(t)
	if script.runs != 1 {
		t.Fatalf("the first start ran the tile %d times", script.runs)
	}
	if text := plain(drawn(starts.open(t), 60)); !strings.Contains(text, "as of ") {
		t.Fatalf("an ordinary tile does not open on what was kept:\n%s", text)
	}
	m := starts.open(t, config.Tile{ID: "db.status", Ask: true})
	if text := plain(drawn(m, 60)); strings.Contains(text, "as of ") || !strings.Contains(text, "enter runs it") || script.runs != 1 {
		t.Errorf("%d runs, and the tile that asks draws:\n%s", script.runs, text)
	}
}

// The entry changed to one that asks while the TUI is open: what the tile said when it
// ran is not what it says now, and neither comes back the other way round.
func TestATileThatIsToldToAskLetsGoOfItsAnswer(t *testing.T) {
	m, runs := askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{{ID: "web.down"}}})
	m = land(t, m, m.Init())
	if text := plain(drawn(m, 60)); runs["web.down"] != 1 || !strings.Contains(text, "the web is down") || len(m.stripItems()) != 1 {
		t.Fatalf("%v, and the tile draws:\n%s", runs, text)
	}
	m.dash.Tiles = []config.Tile{{ID: "web.down", Ask: true}}
	m.rebuildTiles()
	if text := plain(drawn(m, 60)); strings.Contains(text, "is down") || strings.Contains(text, "●") || !strings.Contains(text, "enter runs it") {
		t.Errorf("told to ask, the tile draws:\n%s", text)
	}
	if items := m.stripItems(); len(items) != 0 {
		t.Errorf("told to ask, the strip still says %v", items)
	}
	m.dash.Tiles = []config.Tile{{ID: "web.down"}}
	m.rebuildTiles()
	if text := plain(drawn(m, 60)); !strings.Contains(text, "loading…") {
		t.Errorf("told to run again, the tile draws:\n%s", text)
	}
	m = land(t, m, refreshTiles(m.tiles, m.tickGen, nil, m.connFor))
	if text := plain(drawn(m, 60)); runs["web.down"] != 2 || !strings.Contains(text, "the web is down") {
		t.Errorf("told to run again, %v, and the tile draws:\n%s", runs, text)
	}
}

// Nothing of it runs, so there is no reason to open the store for its connection.
func TestAPinnedTileThatAsksBindsNothing(t *testing.T) {
	entry := config.Tile{ID: "db.slow", Profile: "staging", Ask: true}
	m := addModel(t, twoInstanceConfig(), config.Dashboard{Tiles: []config.Tile{entry}})
	if len(m.pins) != 0 {
		t.Errorf("the pins are %v", m.pins)
	}
	entry.Ask = false
	if m = addModel(t, twoInstanceConfig(), config.Dashboard{Tiles: []config.Tile{entry}}); len(m.pins) != 1 {
		t.Errorf("an ordinary tile of it has the pins %v", m.pins)
	}
}

func TestEnterOnATileThatAsksOpensItsFormWithWhatTheEntryStates(t *testing.T) {
	m, runs := askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{{ID: "web.slow", Ask: true}, asking()}})
	m.selected = 2
	m = pressedAll(t, m, "enter")
	if m.mode != modeForm || m.form == nil || m.form.cap.ID != "web.get" {
		t.Fatalf("enter opened mode %v", m.mode)
	}
	if got := m.form.values(); !reflect.DeepEqual(got["header"], []string{"X-Team: core"}) || got["url"] != nil && got["url"] != "" {
		t.Errorf("the form holds %v", got)
	}
	if len(runs) != 0 {
		t.Errorf("opening the form ran %v", runs)
	}

	// esc comes back to the tile it was opened from.
	back := pressedAll(t, m, "esc")
	if back.mode != modeDashboard || back.tiles[back.selected].cap.ID != "web.get" {
		t.Errorf("esc went to mode %v, tile %d", back.mode, back.selected)
	}

	// Sent, it answers on a page like any other, which goes back to its form and from
	// there to the tile.
	m = pressedAll(t, typed(t, m, "example.test"), "ctrl+s")
	if m.mode != modeResult || runs["web.get"] != 1 {
		t.Fatalf("sent, the form left mode %v and the runs %v", m.mode, runs)
	}
	if text := plain(m.View().Content); !strings.Contains(text, "web.get answered example.test") {
		t.Errorf("the page reads:\n%s", text)
	}
	m = pressedAll(t, m, "esc", "esc")
	if m.mode != modeDashboard || m.tiles[m.selected].cap.ID != "web.get" {
		t.Errorf("esc from the page went to mode %v, tile %d", m.mode, m.selected)
	}
	if text := plain(drawn2(m, 2, 60)); strings.Contains(text, "answered") || !strings.Contains(text, "enter asks for url") {
		t.Errorf("after a run of the capability the tile draws:\n%s", text)
	}
}

// The form is about the connection the tile names, whatever is switched on.
func TestEnterOnAPinnedTileThatAsksOpensItsFormOnThatProfile(t *testing.T) {
	m := addModel(t, twoInstanceConfig(), config.Dashboard{Tiles: []config.Tile{
		{ID: "db.slow", Profile: "staging", With: map[string]any{"port": 6432}, Ask: true}}})
	m.selected = 1
	m = pressedAll(t, m, "enter")
	if m.mode != modeForm || m.form == nil || m.form.builtOn != "staging" {
		t.Fatalf("enter opened mode %v with the form %+v", m.mode, m.form)
	}
	if text := plain(m.View().Content); !strings.Contains(text, "staging.internal") || !strings.Contains(text, "6432") {
		t.Errorf("the form reads:\n%s", text)
	}
}

// A read with nothing to ask runs on that one key, as it does from the catalogue, and
// on the profile the entry names.
func TestEnterOnATileWithNothingToAskRunsIt(t *testing.T) {
	m, runs := askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{{ID: "web.slow", Ask: true}}})
	m.selected = 1
	m = pressedAll(t, m, "enter")
	if m.mode != modeResult || runs["web.slow"] != 1 {
		t.Errorf("enter opened mode %v and ran %v", m.mode, runs)
	}

	pinned := addModel(t, twoInstanceConfig(), config.Dashboard{Tiles: []config.Tile{{ID: "db.slow", Profile: "staging", Ask: true}}})
	pinned.selected = 1
	if text := plain(drawn(pinned, 60)); !strings.Contains(text, "enter runs it") {
		t.Errorf("the pinned tile draws:\n%s", text)
	}
	if pinned = pressedAll(t, pinned, "enter"); pinned.mode != modeResult || pinned.lastValues[profileInput] != "staging" {
		t.Errorf("enter opened mode %v with %v", pinned.mode, pinned.lastValues)
	}
}

// What the tile says enter does is what enter does.
func TestATileThatAsksSaysWhatEnterDoes(t *testing.T) {
	many := plugin.Capability{ID: "web.many", Safety: plugin.Read, Inputs: []plugin.Field{
		{Name: "note", Type: plugin.String}, {Name: "one", Type: plugin.String, Required: true}, {Name: "two", Type: plugin.String, Required: true},
		{Name: "three", Type: plugin.String, Required: true}, {Name: "four", Type: plugin.String, Required: true}, {Name: "five", Type: plugin.String, Required: true}}}
	web, db := webRuns{}.webPlugin().Capabilities, dbPlugin().Capabilities[0]
	db.Inputs = append(slices.Clone(db.Inputs), plugin.Field{Name: "schema", Type: plugin.String, Config: "schema", Required: true})
	for want, at := range map[string]tile{
		"enter asks for url":                      {cap: web[0]},
		"enter opens its form":                    {cap: web[0], values: map[string]any{"url": "example.test"}},
		"enter runs it":                           {cap: web[1]},
		"enter may ask for key":                   {cap: web[4]},
		"enter asks for one, two, three + 2 more": {cap: many},
		"enter asks for schema":                   {cap: db},
	} {
		if got := at.enterSays(); got != want {
			t.Errorf("%s with %v: %q, want %q", at.cap.ID, at.values, got, want)
		}
	}
	// What the profile fills is in its box when the form opens, and is not asked for.
	if got := (tile{cap: db, profile: "prod"}).enterSays(); got != "enter opens its form" {
		t.Errorf("pinned: %q", got)
	}
}

func TestATileThatAsksAsItIsDrawn(t *testing.T) {
	m, _ := askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{asking()}})
	for _, width := range []int{39, 60, 94} {
		panel := drawn(m, width)
		assertExact(t, panel, width, 8)
		text := plain(panel)
		lines := strings.Split(text, "\n")
		if !strings.Contains(lines[0], "web.get") || strings.Contains(text, "●") {
			t.Errorf("at %d the head reads %q", width, lines[0])
		}
		// The summary, then what enter does, then what the entry states.
		from := 0
		for _, want := range []string{"GET a URL", "timing", "body", "enter asks for url", "header  X-Team: core"} {
			at := strings.Index(text[from:], want)
			if at < 0 {
				t.Errorf("at %d the tile does not say %q in its place:\n%s", width, want, text)
				break
			}
			from += at
		}
	}
	// It is as tall as that takes, and no taller.
	if p, ok := m.placeOf(stop{tile: 1}); !ok || p.h != 5 {
		t.Errorf("the box is %d lines tall, want 5", p.h)
	}
	m.selected = 1
	bar := plain(m.dashFooter())
	if !strings.Contains(bar, "enter open") || strings.Contains(bar, "enter details") || strings.Contains(bar, "r run") {
		t.Errorf("on the tile the bar reads %q", bar)
	}
	// A key about a row opens a page of rows, and this tile has none to run.
	if strings.Contains(bar, "o open") || !strings.Contains(bar, "n now") {
		t.Errorf("on the tile the bar offers %q", bar)
	}
}

// The tile is on the screen for whoever looks past, and `rta dashboard add` refuses a
// credential in the file and cannot keep one from being written there by hand.
func TestATileThatAsksShowsNoCredentialOfItsEntry(t *testing.T) {
	secret := strings.Join([]string{"tok", "en-", "4f9a"}, "")
	for name, with := range map[string]map[string]any{
		"in its own input": {"bearer": secret},
		"by its name":      {"api-key": secret},
		"in a header":      {"header": []any{"X-Team: core", "Authorization: Bearer " + secret}},
		"in a url":         {"url": "https://bob:" + secret + "@example.test/"},
	} {
		m, _ := askModel(t, 200, 40, config.Dashboard{Tiles: []config.Tile{{ID: "web.get", Ask: true, With: with}}})
		if panel := plain(drawn(m, 180)); strings.Contains(panel, secret) || !strings.Contains(panel, "GET a URL") {
			t.Errorf("%s: the tile draws:\n%s", name, panel)
		}
		m.selected = 1
		m = pressedAll(t, m, "enter")
		if got := m.form.values(); got["bearer"] != nil && got["bearer"] != "" {
			t.Errorf("%s: the form opened with the credential in its box: %v", name, got)
		}
	}
	// Nor does a value of it write on the screen.
	m, _ := askModel(t, 200, 40, config.Dashboard{Tiles: []config.Tile{{ID: "web.get", Ask: true, With: map[string]any{"header": []any{"X-Team: \x1b[31mcore"}}}}})
	if panel := drawn(m, 180); strings.Contains(panel, "\x1b[31mcore") || !strings.Contains(panel, "core") {
		t.Errorf("the tile draws:\n%q", panel)
	}
}

// An entry that gives the capability what it does not take has no form to open with it:
// the tile says so, as every tile does.
func TestATileThatAsksWithAnInputItsCapabilityDoesNotTakeDrawsTheRefusal(t *testing.T) {
	m, runs := askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{{ID: "web.get", With: map[string]any{"ulr": "example.test"}, Ask: true}}})
	m = land(t, m, m.Init())
	if text := plain(drawn(m, 90)); !strings.Contains(text, "ulr") || strings.Contains(text, "enter asks") || len(runs) != 0 {
		t.Errorf("%v, and the tile draws:\n%s", runs, text)
	}
}

func TestATileThatAsksIsInNoCountOfAnswers(t *testing.T) {
	get, slow, now := asking(), config.Tile{ID: "web.slow", Ask: true, Section: "s"}, config.Tile{ID: "web.now", Section: "s"}
	get.Section = "s"
	m, _ := askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{get, slow}})
	for _, i := range []int{1, 2} {
		if g, _ := tileGrade(m.asReturned(i)); g != gradeNone {
			t.Errorf("tile %d has the grade %v", i, g)
		}
	}
	if items := m.stripItems(); len(items) != 0 {
		t.Errorf("the strip says %v", items)
	}
	if got := m.quietWords(); got != "" {
		t.Errorf("with nothing that was looked at the strip says %q", got)
	}
	run := m.sectionRuns()[0]
	if got := plain(strings.Join(m.sectionSummary(run).forms(), "|")); strings.Contains(got, "loading") || strings.Contains(got, "ok") || !strings.Contains(got, "2 tiles") {
		t.Errorf("the header says %q", got)
	}

	// Beside a tile that runs, only that one is waited for and counted.
	m, _ = askModel(t, 120, 40, config.Dashboard{Tiles: []config.Tile{get, slow, now}})
	if got := m.quietWords(); got != "1 of 1 tile still loading" {
		t.Errorf("before the one that runs has answered the strip says %q", got)
	}
	m = land(t, m, m.Init())
	if got := m.quietWords(); got != nothingWrong+" · 1 tile" {
		t.Errorf("the strip says %q", got)
	}
}

// Moved, made wider, taken down and put back, the entry keeps every key it has.
func TestEditingATileThatAsksKeepsItsEntry(t *testing.T) {
	entry := asking()
	entry.Section = "calls"
	m, _ := askModel(t, 120, 40, config.Dashboard{Add: []config.Tile{entry, {ID: "web.slow", Ask: true}}})
	at := func() int {
		return slices.IndexFunc(m.tiles, func(t tile) bool { return t.cap.ID == "web.get" })
	}
	held := func(does string) config.Tile {
		t.Helper()
		add := savedConfig(t).Dashboard.Add
		i := slices.IndexFunc(add, func(t config.Tile) bool { return t.ID == "web.get" })
		if i < 0 {
			t.Fatalf("after %s the file has %+v", does, add)
		}
		if got := add[i]; !got.Ask || got.Section != "calls" || fmt.Sprint(got.With) != fmt.Sprint(entry.With) {
			t.Errorf("after %s the file has %+v", does, got)
		}
		return add[i]
	}
	m.selected = at()
	m = pressedAll(t, m, "}")
	if got := held("}"); got.Width == 0 {
		t.Errorf("} wrote no width: %+v", got)
	}
	m.selected = at()
	m = pressedAll(t, m, "]")
	held("]")
	m.selected = at()
	m = pressedAll(t, m, "H")
	if add := savedConfig(t).Dashboard.Add; len(add) != 1 || !strings.Contains(m.flash, "removed web.get") {
		t.Fatalf("H left %+v and says %q", add, m.flash)
	}
	m = pressedAll(t, m, "ctrl+z")
	held("ctrl+z")
	if at() < 0 || !strings.Contains(plain(drawn2(m, at(), 60)), "enter asks for url") {
		t.Errorf("put back, the tiles are %v", tileKeys(m.tiles))
	}
}

// The capability this is for, as it is declared: + on http.get, enter, and the form with
// its url to fill in.
func TestPlusOnHTTPGetIsARequestFromTheLandingScreen(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	m := inCatalogue(t, sizedModel(t, New(realRegistry(t), config.Dashboard{}, nil), 120, 60), "http.get")
	m, _ = plus(m)
	if want := "added http.get — enter asks for url, H takes it down"; m.mode != modeDashboard || m.flash != want {
		t.Fatalf("mode %v, and the status line reads %q, want %q", m.mode, m.flash, want)
	}
	if add := savedConfig(t).Dashboard.Add; len(add) != 1 || !reflect.DeepEqual(add[0], config.Tile{ID: "http.get", Ask: true}) {
		t.Errorf("saved add = %+v", add)
	}
	next, _ := m.Update(pressFor("enter"))
	if m = next.(Model); m.mode != modeForm || m.form == nil || m.form.cap.ID != "http.get" || !strings.Contains(plain(m.View().Content), "request URL") {
		t.Errorf("enter opened mode %v:\n%s", m.mode, plain(m.View().Content))
	}
}
