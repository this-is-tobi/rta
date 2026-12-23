package tui

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// detailedTile is a capability with a compact answer that leads with its
// verdict and a detailed page that does not: the shape of sys.overview, whose
// page opens on the host's name. compact counts the compact runs.
func detailedTile(id string, opensWithVerdict, noPreview bool, compact *atomic.Int32) plugin.Capability {
	return plugin.Capability{
		ID: id, Summary: "a detailed overview", Safety: plugin.Read, Detailed: true, NoPreview: noPreview,
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			if !req.Bool("detail") {
				compact.Add(1)
				return view.KeyValue{Pairs: []view.Pair{
					{Key: "status", Value: "warn — memory pressure"},
					{Key: "mem", Value: "warn — 28.1 of 36.0 GiB"},
				}}, nil
			}
			first := view.Section{ID: "host", Title: "host", View: view.KeyValue{Pairs: []view.Pair{
				{Key: "hostname", Value: "pear.example"},
			}}}
			if opensWithVerdict {
				first = view.Section{ID: "summary", Title: "summary", View: view.KeyValue{Pairs: []view.Pair{
					{Key: "status", Value: "warn — memory pressure, 28.1 of 36.0 GiB"},
				}}}
			}
			return view.Sections{Items: []view.Section{first,
				{ID: "cpu", Title: "cpu", View: view.KeyValue{Pairs: []view.Pair{{Key: "core0", Value: "12%"}}}},
			}}, nil
		},
	}
}

// openedTile opens the dashboard's tile of c and returns the result it lands.
func openedTile(t *testing.T, c plugin.Capability, values map[string]any) (Model, resultMsg) {
	t.Helper()
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: plugin.Namespace(c.ID), Summary: "demo", Capabilities: []plugin.Capability{c}}); err != nil {
		t.Fatal(err)
	}
	m := filled(t, New(reg, config.Dashboard{Tiles: []config.Tile{{ID: c.ID, With: values}}}, nil), 80, 24)
	at := -1
	for i, tl := range m.tiles {
		if tl.cap.ID == c.ID {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("the dashboard has no %s tile", c.ID)
	}
	opened, cmd := m.openTile(at)
	for _, msg := range messagesOf(cmd) {
		if r, ok := msg.(resultMsg); ok {
			next, _ := opened.Update(r)
			return next.(Model), r
		}
	}
	t.Fatal("the tile's page did not run")
	return Model{}, resultMsg{}
}

// A tile that says "warn — memory pressure" and opens on a page whose first
// line is the host's name answers "what is this machine" to somebody who asked
// "why is it amber". The page opens with what the tile said.
func TestATilesPageOpensWithTheVerdictTheTileShowed(t *testing.T) {
	var compact atomic.Int32
	m, landed := openedTile(t, detailedTile("demo.overview", false, false, &compact), nil)
	if landed.err != nil {
		t.Fatalf("the page failed: %v", landed.err)
	}
	page, ok := landed.view.(view.Sections)
	if !ok {
		t.Fatalf("the page is a %s", view.TypeOf(landed.view))
	}
	if len(page.Items) != 3 {
		t.Fatalf("the page has %d sections, want the glance above the two it returned", len(page.Items))
	}
	glance, ok := page.Items[0].View.(view.KeyValue)
	if !ok || tilePair(glance, "status") != "warn — memory pressure" {
		t.Fatalf("the page does not open with the tile's verdict: %+v", page.Items[0])
	}
	if page.Items[1].ID != "host" || page.Items[2].ID != "cpu" {
		t.Errorf("the detailed sections moved: %q, %q", page.Items[1].ID, page.Items[2].ID)
	}

	screen := plain(m.View().Content)
	verdict, host := strings.Index(screen, "memory pressure"), strings.Index(screen, "pear.example")
	if verdict < 0 || host < 0 || verdict > host {
		t.Errorf("the verdict is not above the breakdown:\n%s", screen)
	}

	// And again on r: the verdict is the run's own, not the one the tile held
	// when the page was opened.
	before := compact.Load()
	_, cmd, _ := m.keyPress(tea.KeyPressMsg{Code: 'r', Text: "r"})
	for _, msg := range messagesOf(cmd) {
		if r, ok := msg.(resultMsg); ok {
			if p, _ := r.view.(view.Sections); len(p.Items) != 3 {
				t.Errorf("the re-run lost the verdict: %d sections", len(p.Items))
			}
		}
	}
	if compact.Load() != before+1 {
		t.Errorf("the re-run asked for the compact answer %d times, want once", compact.Load()-before)
	}
}

// A page that already opens with its verdict says it once: nothing is pinned
// above it, and the compact answer is not asked for at all.
func TestAPageThatOpensWithItsVerdictIsNotGivenItTwice(t *testing.T) {
	var compact atomic.Int32
	_, landed := openedTile(t, detailedTile("demo.overview", true, false, &compact), nil)
	page := landed.view.(view.Sections)
	if len(page.Items) != 2 || page.Items[0].ID != "summary" {
		t.Errorf("a page with its own verdict was given another: %+v", page.Items)
	}
	// Once, for the tile itself on the dashboard, and not for its page.
	if got := compact.Load(); got != 1 {
		t.Errorf("the compact answer ran %d times, want only the tile's own run", got)
	}
}

// Whether a page opens with a verdict is asked of the word its first line is graded by:
// a count declared a failure is one, and the title of somebody's issue is not, so the
// page of it is still given what its tile said.
func TestAPageOpensWithAVerdictWhereItsFirstLineIsGraded(t *testing.T) {
	for name, tc := range map[string]struct {
		first view.Pair
		want  bool
	}{
		"a word":           {view.Pair{Key: "status", Value: "ok"}, true},
		"a declared word":  {view.Pair{Key: "replicas", Value: "0 of 3 ready", Status: "fail"}, true},
		"a title":          {view.Pair{Key: "title", Value: "Fail fast", Status: view.StatusPlain}, false},
		"a name":           {view.Pair{Key: "hostname", Value: "pear.example"}, false},
		"what is masked":   {view.Pair{Key: "token", Value: "expired", Status: "fail"}, false},
		"nothing declared": {view.Pair{Key: "title", Value: "Fail fast"}, true},
	} {
		page := view.Sections{Items: []view.Section{{ID: "a", View: view.KeyValue{Pairs: []view.Pair{tc.first}, Redacted: []string{"token"}}}}}
		if got := opensWithVerdict(page); got != tc.want {
			t.Errorf("%s: opens with a verdict %v, want %v", name, got, tc.want)
		}
	}
}

// The compact answer is a second run, which is only free for a capability the
// dashboard may run on its own. One that declines to run unasked is opened as
// it returned, and so is a page somebody asked for in a particular shape.
func TestOnlyAPageTheDashboardCouldRefreshIsGivenTheGlance(t *testing.T) {
	var compact atomic.Int32
	_, landed := openedTile(t, detailedTile("demo.overview", false, true, &compact), nil)
	if p := landed.view.(view.Sections); len(p.Items) != 2 {
		t.Errorf("a capability that declines to run unasked was run again for its glance: %d sections", len(p.Items))
	}

	c := detailedTile("demo.overview", false, false, &compact)
	cmd := runCmd(context.Background(), 1, c, map[string]any{"detail": true}, false, statedConfig{}, "", nil, config.Connection{}, false)
	r := cmd().(resultMsg)
	if p := r.view.(view.Sections); len(p.Items) != 2 {
		t.Errorf("a page asked for with detail stated was given a glance: %d sections", len(p.Items))
	}
}
