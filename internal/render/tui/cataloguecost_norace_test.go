//go:build !race

// Without the race detector: it makes allocations of its own and empties the pools this
// package draws from, so a count of them says something of the detector there.

package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// crowded is the catalogue of one plugin with n capabilities, each of which takes a grant.
func crowded(t *testing.T, n int) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }
	p := plugin.Plugin{Name: "acme", Summary: "s"}
	for i := range n {
		p.Capabilities = append(p.Capabilities, plugin.Capability{
			ID: fmt.Sprintf("acme.station.number%d", i), Summary: "Show a station and what it holds",
			Safety: plugin.Read, NeedsGrant: true, Run: run,
		})
	}
	reg := registry.New()
	if err := reg.Register(p); err != nil {
		t.Fatal(err)
	}
	m, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return press(t, m.(Model), "b")
}

// A frame draws one page, and measures its columns over every row that is listed, once: the
// headings, the rows and the line above the bar each asked for their own, and a catalogue
// of many plugins was read through three times for every key held down.
func TestAFrameOfTheCatalogueMeasuresItsColumnsOnce(t *testing.T) {
	frame := func(m Model) float64 { return testing.AllocsPerRun(5, func() { m.browseView() }) }
	few, many := crowded(t, 60), crowded(t, 3000)
	once := testing.AllocsPerRun(5, func() { many.catalogueColumns() })
	if once < 1000 {
		t.Fatalf("premise: a measure of %d rows allocates, and it does %.0f times", len(many.list.Items()), once)
	}
	if more := frame(many) - frame(few); more > 1.5*once {
		t.Errorf("the rows that are not on the page cost a frame %.0f allocations, and one measure of them is %.0f", more, once)
	}
}
