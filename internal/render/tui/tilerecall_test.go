package tui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/lastanswer"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// keptRegistry is db.status paced at two hours, its answers kept on the disk or not.
func keptRegistry(t *testing.T, script *scriptedRuns, keep bool) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "db", Summary: "db", Capabilities: []plugin.Capability{{
		ID: "db.status", Title: "Database", Summary: "status", Safety: plugin.Read, Refresh: 2 * time.Hour, Keep: keep,
		Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Config: "name"}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return script.next() },
	}}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// startsOver is a home the TUI is opened in several times over: open is one start of it,
// sized and with what was due at the launch run and landed.
type startsOver struct {
	script *scriptedRuns
	keep   bool
}

func newStarts(t *testing.T, script *scriptedRuns) startsOver {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	return startsOver{script: script, keep: true}
}

func (s startsOver) open(t *testing.T, entries ...config.Tile) Model {
	t.Helper()
	if len(entries) == 0 {
		entries = []config.Tile{{ID: "db.status"}}
	}
	m := New(keptRegistry(t, s.script, s.keep), config.Dashboard{Tiles: entries}, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	return land(t, m, refreshTiles(m.tiles, m.tickGen, nil, nil))
}

// question is what the first tile's answer is kept under.
func (s startsOver) question(t *testing.T) string {
	t.Helper()
	m := New(keptRegistry(t, s.script, s.keep), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}}, nil)
	return m.tiles[1].keptAs
}

// **A slow tile said "not run yet" at every start of the TUI**, for as long as its pace, so
// a dashboard opened for a minute never showed when anything reaches its end of life. What
// it said last is on the screen as it opens, and is not asked for again until it is due.
func TestASlowTileOpensOnWhatItSaidLast(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{nil}}
	starts := newStarts(t, script)

	if text := plain(drawn(starts.open(t), 60)); !strings.Contains(text, "up") || script.runs != 1 {
		t.Fatalf("the first start ran the tile %d times:\n%s", script.runs, text)
	}
	m := starts.open(t)
	panel := drawn(m, 60)
	text := plain(panel)
	if script.runs != 1 {
		t.Errorf("the second start ran a tile inside its pace: %d runs", script.runs)
	}
	if !strings.Contains(text, "up") || strings.Contains(text, "not run yet") {
		t.Errorf("the second start draws:\n%s", text)
	}
	if want := "as of " + stamp(m.tiles[1].lastFired); !strings.Contains(text, want) {
		t.Errorf("the panel does not say %q:\n%s", want, text)
	}
	if m.asReturned(1).kept != nil {
		t.Error("an answer inside its pace is drawn as an old one")
	}
	assertExact(t, panel, 60, 8)
}

// Its pace is measured from the run, whichever start of the TUI that was in.
func TestASlowTileIsDueAPaceAfterItsRunAndNotAfterTheLaunch(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{nil}}
	starts := newStarts(t, script)
	lastanswer.Write(starts.question(t), view.Text{Body: "yesterday's"}, time.Now().Add(-119*time.Minute))
	m := starts.open(t)
	if script.runs != 0 {
		t.Fatal("the tile ran inside its pace")
	}
	if !m.tiles[1].due(time.Now().Add(2 * time.Minute)) {
		t.Error("two hours after its run the tile is not due")
	}

	lastanswer.Write(starts.question(t), view.Text{Body: "yesterday's"}, time.Now().Add(-26*time.Hour))
	m = New(keptRegistry(t, script, true), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}}, nil)
	if text := plain(drawn(m, 60)); !strings.Contains(text, "yesterday's") || !strings.Contains(text, "as of ") {
		t.Errorf("before the run is back the tile draws:\n%s", text)
	}
	if head := strings.Split(plain(drawn(m, 78)), "\n")[0]; strings.Count(head, "as of ") != 1 {
		t.Errorf("the head says when more than once:\n%s", head)
	}
	if got, want := fgBefore(t, drawn(m, 60), "yesterday"), colourOf(t, theme.Subtle); got != want {
		t.Errorf("yesterday's answer is drawn in %s, want it dimmed to %s", got, want)
	}
	if m = starts.open(t); script.runs != 1 {
		t.Errorf("a tile overdue since yesterday ran %d times at the launch", script.runs)
	}
	if text := plain(drawn(m, 60)); !strings.Contains(text, "up") || strings.Contains(text, "as of ") {
		t.Errorf("once it has answered the tile draws:\n%s", text)
	}
}

// What a tile is about is what its answer is kept under.
func TestATileIsNotGivenTheAnswerToAnotherQuestion(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{nil}}
	starts := newStarts(t, script)
	starts.open(t)
	starts.open(t, config.Tile{ID: "db.status", With: map[string]any{"name": "orders"}})
	if script.runs != 2 {
		t.Errorf("a tile with another input made %d runs in two starts, want one of its own", script.runs)
	}
}

// An upgrade is where a wrong answer is put right: what the build before said is not shown
// for as long as the pace, a day for some, in place of what this one says.
func TestAnotherBuildIsAskedAgain(t *testing.T) {
	t.Run("of rta, for a built-in", func(t *testing.T) {
		script := &scriptedRuns{errs: []*view.Error{nil}}
		starts := newStarts(t, script)
		for i, version := range []string{"v1.0.0", "v1.0.0", "v1.0.1"} {
			m := New(keptRegistry(t, script, true), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}}, nil, WithVersion(version))
			land(t, m, refreshTiles(m.tiles, m.tickGen, nil, nil))
			if want := []int{1, 1, 2}[i]; script.runs != want {
				t.Errorf("start %d, by %s: %d runs so far, want %d", i+1, version, script.runs, want)
			}
		}
		if _, _, ok := lastanswer.Read(starts.question(t), time.Now()); ok {
			t.Error("an rta that says no version is given an answer of one that does")
		}
	})
	t.Run("of the plugin", func(t *testing.T) {
		signedInModel(t, "exit 1")
		for i, digest := range []string{"a", "a", "b"} {
			if got, want := keptMine(t, digest), i == 1; got != want {
				t.Errorf("start %d, on build %s: opened on an answer: %v, want %v", i+1, digest, got, want)
			}
		}
	})
}

// What a plugin read with a login is not what it reads without: the dashboard opened after
// `rta logout` is not one that shows it, nor is the one opened after `rta login` one that
// shows what was read signed out.
func TestAnAnswerReadWithALoginGoesWithIt(t *testing.T) {
	signedInModel(t, "exit 1")
	for i, config := range []string{agreedLogin, agreedLogin, "output: json\n", agreedLogin + "# and again\n"} {
		stateConfig(t, config)
		if got, want := keptMine(t, "a"), i == 1 || i == 3; got != want {
			t.Errorf("start %d: opened on an answer: %v, want %v", i+1, got, want)
		}
	}
}

// keptMine opens the TUI over a build of a github plugin with one kept tile, says whether it
// opened on an answer, and leaves one for the next.
func keptMine(t *testing.T, digest string) bool {
	t.Helper()
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "github", Summary: "github", Capabilities: []plugin.Capability{{
		ID: "github.mine", Title: "Mine", Summary: "mine", Safety: plugin.Read, Refresh: 2 * time.Hour, Keep: true,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.Text{Body: "a private repository"}, nil
		},
	}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-github", Digest: strings.Repeat(digest, 64)}); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{Tiles: []config.Tile{{ID: "github.mine"}}}, nil)
	opened := m.tiles[1].view != nil
	land(t, m, refreshTiles(m.tiles, m.tickGen, nil, nil))
	return opened
}

// A capability that does not declare it writes nothing, and waits for its pace as before.
func TestAnAnswerNobodyDeclaredKeptStaysOffTheDisk(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{nil}}
	starts := newStarts(t, script)
	starts.keep = false
	m := starts.open(t)
	m.selected = 1
	next, cmd, _ := m.dashboardKeys(pressFor("r"))
	m = land(t, next.(Model), cmd)
	if script.runs != 1 {
		t.Fatalf("r made %d runs", script.runs)
	}
	if _, _, ok := lastanswer.Read(m.tiles[1].keptAs, time.Now()); ok {
		t.Error("the answer is on the disk")
	}
	// Nor is one read that a build of the plugin which declared it left there.
	lastanswer.Write(m.tiles[1].keptAs, view.Text{Body: "up"}, time.Now())
	if text := plain(drawn(starts.open(t), 60)); !strings.Contains(text, "not run yet") {
		t.Errorf("the second start draws:\n%s", text)
	}
}

// A failure is nothing to show at the next start, and leaves the last answer where it is.
func TestAFailedRunLeavesTheAnswerOnTheDisk(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{timedOut()}}
	starts := newStarts(t, script)
	lastanswer.Write(starts.question(t), view.Text{Body: "yesterday's"}, time.Now().Add(-3*time.Hour))
	starts.open(t)
	if script.runs != 1 {
		t.Fatalf("the overdue tile ran %d times", script.runs)
	}
	if v, _, ok := lastanswer.Read(starts.question(t), time.Now()); !ok || !reflect.DeepEqual(v, view.Text{Body: "yesterday's"}) {
		t.Errorf("after a failed run the disk holds %#v, %v", v, ok)
	}
}

// With nowhere to write, every launch would be the first: the tile waits as one whose
// answers are not kept.
func TestASlowTileWaitsWhereNothingCanBeKept(t *testing.T) {
	script := &scriptedRuns{errs: []*view.Error{nil}}
	starts := newStarts(t, script)
	file := filepath.Join(t.TempDir(), "in-the-way")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", file)
	if text := plain(drawn(starts.open(t), 60)); script.runs != 0 || !strings.Contains(text, "not run yet") {
		t.Errorf("%d runs, and the tile draws:\n%s", script.runs, text)
	}
}

// A grade keeps its word, which is what carries it without colour, before the time: the
// answer's own sentence where it has a status line, and the verdict of its worst row where
// it has none.
func TestARecalledAnswerSaysItsGradeBeforeItsTime(t *testing.T) {
	ended := view.Table{Columns: []view.Column{{Name: "product"}, {Name: "status", Kind: view.KindStatus}}}
	ended.Add(view.Plain("nodejs"), view.Status("EOL", view.GradeFail))
	for name, tc := range map[string]struct {
		answer     view.View
		wide, word string
	}{
		"a status line": {view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "fail — node 23 has ended", Status: view.GradeFail}}},
			"node 23 has ended", "fail"},
		"a graded row": {ended, "EOL", "EOL"},
	} {
		t.Run(name, func(t *testing.T) {
			starts := newStarts(t, &scriptedRuns{errs: []*view.Error{nil}, answer: tc.answer})
			starts.open(t)
			m := starts.open(t)
			when := "as of " + stamp(m.tiles[1].lastFired)
			if wide := strings.Split(plain(drawn(m, 78)), "\n")[0]; !strings.Contains(wide, tc.wide+" · "+when) {
				t.Errorf("with the room for both the head is\n%s", wide)
			}
			if narrow := strings.Split(plain(drawn(m, 46)), "\n")[0]; !strings.Contains(narrow, " "+tc.word+" ") || strings.Contains(narrow, "as of") {
				t.Errorf("without it the head is\n%s", narrow)
			}
		})
	}
}
