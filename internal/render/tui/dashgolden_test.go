package tui

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The dashboard that states no section and holds no entry that expanded draws
// exactly as it did before sections existed.
//
// Sections change what the grid is made of — a header row, a column count of
// their own, a fold — and every one of those is a place where a layout that
// meant to leave an ordinary dashboard alone could move a row, a gap or a
// footer hint by a cell. The frame tests beside this one hold geometry (every
// row is as tall as the model says, every panel as wide), and so cannot say
// that the picture is the same picture. This does: the frames below were taken
// from the dashboard as it was drawn before the sections change, at every size
// the layout tests use, over the shapes a dashboard has — the automatic set,
// a stated list with a span and an answer that overflows, a fixed column count,
// answers that grade what they say, the search box open, a flash in the footer,
// the selection on a middle tile and on the last, which scrolls.
//
// It is a golden, with the cost a golden has: a deliberate change to the header,
// the footer, a panel's border or what a tile says makes it fail, and the
// failure is the diff to read and then accept with
//
//	go test ./internal/render/tui -run TestAnUnsectionedDashboardIsDrawnAsItAlwaysWas -update-frames
//
// A failure that is not a change somebody meant is the test doing its job. The
// flag is not -update, which teatest registers for its own golden files.
var updateFrames = flag.Bool("update-frames", false, "rewrite the golden frames")

const dashboardFramesFile = "testdata/dashboard-frames.txt"

func TestAnUnsectionedDashboardIsDrawnAsItAlwaysWas(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	var out strings.Builder
	for _, size := range layoutSizes {
		for _, shape := range goldenShapes(t) {
			m := filled(t, New(shape.reg, shape.dash, nil), size.w, size.h)
			for _, state := range goldenStates() {
				fmt.Fprintf(&out, "=== %s %dx%d %s ===\n%s\n", shape.name, size.w, size.h, state.name,
					plain(state.apply(m).View().Content))
			}
		}
	}
	got := out.String()
	if *updateFrames {
		if err := os.MkdirAll(filepath.Dir(dashboardFramesFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dashboardFramesFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(dashboardFramesFile)
	if err != nil {
		t.Fatalf("no golden frames: %v — run the test with -update-frames to take them", err)
	}
	if got == string(want) {
		return
	}
	gotFrames, wantFrames := strings.Split(got, "=== "), strings.Split(string(want), "=== ")
	if len(gotFrames) != len(wantFrames) {
		t.Fatalf("%d frames drawn, %d in the golden file", len(gotFrames)-1, len(wantFrames)-1)
	}
	for i := range gotFrames {
		if gotFrames[i] != wantFrames[i] {
			name, _, _ := strings.Cut(gotFrames[i], "\n")
			t.Fatalf("the frame %q is not the one it always was:\n--- drawn\n%s\n--- golden\n%s",
				name, gotFrames[i], wantFrames[i])
		}
	}
}

type goldenShape struct {
	name string
	reg  *registry.Registry
	dash config.Dashboard
}

// goldenShapes are the dashboards the frames are taken of: none states a
// section and none holds a tile that expands, which is the whole condition.
func goldenShapes(t *testing.T) []goldenShape {
	t.Helper()
	return []goldenShape{
		{"automatic", answeringRegistry(t, "alpha", "beta", "gamma", "delta", "epsilon"), config.Dashboard{}},
		{"stated", heightRegistry(t), dashFixture()},
		{"spanned", heightRegistry(t), config.Dashboard{Width: 6, Tiles: []config.Tile{
			{ID: "short.info", Width: 12}, {ID: "mid.info"}, {ID: "short.info", Profile: "prod"},
			{ID: "tall.info"}, {ID: "mid.info", Profile: "staging"}, {ID: "short.info"}, {ID: "tall.info", Width: 12},
		}}},
		{"hidden-ordered-added", heightRegistry(t), config.Dashboard{
			Hidden: []string{"mid.info"}, Order: []string{"tall.info", "short.info"},
			Add: []config.Tile{{ID: "mid.info", Profile: "prod"}, {ID: "tall.info", Profile: "staging", Width: 12}},
		}},
		{"graded", gradedRegistry(t), config.Dashboard{Tiles: []config.Tile{
			{ID: "sys.overview"}, {ID: "agent.overview"}, {ID: "relay.deploy.list"}, {ID: "net.overview"},
			{ID: "pg.overview", Profile: "staging"}, {ID: "grant.list"}, {ID: "reconciler.overview", Profile: "production"},
		}}},
	}
}

// gradedRegistry is a dashboard's worth of answers that say how they are: a page
// that warns and one that is fine, calls that wait, a list whose failures are below
// any tile's cut and which holds more than it sent, a run that failed, and a list
// that grades nothing. One capability states no title.
func gradedRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	deploys := view.Table{Columns: []view.Column{{Name: "Service"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Started"}}, Total: 41}
	for i := range 27 {
		status := map[int]string{4: "pending", 21: "failed", 25: "failed"}[i]
		deploys.Rows = append(deploys.Rows, []string{fmt.Sprintf("service-%02d", i+1), cmp.Or(status, "ok"), fmt.Sprintf("%dm ago", 12*(i+1))})
	}
	reg := registry.New()
	for _, a := range []struct {
		id, title string
		v         view.View
		err       error
	}{
		{"sys.overview", "System", pairsOf("status", "warn — memory pressure", "disk", "ok — 61% of 1.0 TB", "mem", "warn — 29.8/32.0 GiB",
			"load", "ok — 38%/core", "cpu", "31.4% of 10 cores", "host", "laptop.example · up 12d 4h"), nil},
		{"agent.overview", "Agents", pairsOf("status", "warn — 2 waiting", waitingKey, "2 — w to answer", "needs grant", "warn — 4 refused",
			"connected now", "none", "last hour", "41"), nil},
		{"relay.deploy.list", "", deploys, nil},
		{"net.overview", "Network", pairsOf("status", "ok", "route", "via 192.0.2.1 on en0", "dns", "192.0.2.53 (+2)"), nil},
		{"pg.overview", "Postgres", nil, view.Errorf("pg.conn.timeout", "db.example:5432 did not answer in 5s")},
		{"grant.list", "Grants", view.Table{Columns: []view.Column{{Name: "Capability"}, {Name: "Expires in"}},
			Rows: [][]string{{"note.add", "38m"}, {"kv.get", "1h 52m"}}}, nil},
		{"reconciler.overview", "Reconciler", pairsOf("queue", "12", "worker", "did not answer — connection refused"), nil},
	} {
		if err := reg.Register(plugin.Plugin{Name: plugin.Namespace(a.id), Summary: a.id, Capabilities: []plugin.Capability{{
			ID: a.id, Title: a.title, Summary: a.id, Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return a.v, a.err },
		}}}); err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

type goldenState struct {
	name  string
	apply func(Model) Model
}

// goldenStates are what is done to a drawn dashboard before it is photographed.
func goldenStates() []goldenState {
	selecting := func(i int) func(Model) Model {
		return func(m Model) Model {
			m.selected = min(i, len(m.tiles)-1)
			m.clampScroll()
			return m
		}
	}
	return []goldenState{
		{"initial", func(m Model) Model { return m }},
		{"third-tile-and-a-flash", func(m Model) Model {
			m = selecting(3)(m)
			m.flash = "saved the new order"
			return m
		}},
		{"last-tile", selecting(1 << 20)},
		{"search-open", func(m Model) Model {
			m.searchEditing, m.query = true, "a"
			return m
		}},
	}
}
