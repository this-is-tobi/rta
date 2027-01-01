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

// crowded is the catalogue of plugins with n capabilities between them, each of which
// takes a grant.
func crowded(t *testing.T, n int) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }
	reg := registry.New()
	for from := 0; from < n; from += plugin.MaxCapabilities {
		p := plugin.Plugin{Name: fmt.Sprintf("acme%d", from/plugin.MaxCapabilities), Summary: "s"}
		for i := from; i < min(n, from+plugin.MaxCapabilities); i++ {
			p.Capabilities = append(p.Capabilities, plugin.Capability{
				ID: fmt.Sprintf("%s.station.number%d", p.Name, i), Summary: "Show a station and what it holds",
				Safety: plugin.Read, NeedsGrant: true, Run: run,
			})
		}
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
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
	for _, filter := range []string{"", "station"} {
		if filter != "" {
			few.list.SetFilterText(filter)
			many.list.SetFilterText(filter)
		}
		if more := frame(many) - frame(few); more > 1.5*once {
			t.Errorf("filter %q: the rows that are not on the page cost a frame %.0f allocations, and one measure of them is %.0f",
				filter, more, once)
		}
	}
}

// The filter answers after every key, for every row there is, and what it answers is which
// of them the query finds. What of each row it matched is asked for the rows that are drawn
// (rowMarks): for all of them it cost many times what finding them does, and a page of it
// was used.
func TestAFilterKeyCostsWhatFindingTheRowsCosts(t *testing.T) {
	var targets []string
	for _, it := range crowded(t, 3000).list.Items() {
		targets = append(targets, it.FilterValue())
	}
	finding := testing.AllocsPerRun(5, func() {
		items := make([]searchItem, len(targets))
		for i, target := range targets {
			items[i] = itemOfTarget(target)
		}
		rankItems("s", items)
	})
	if got := len(catalogueFilter("s", targets)); got != 3000 {
		t.Fatalf("premise: the query finds every row, and it finds %d", got)
	}
	if all := testing.AllocsPerRun(5, func() { catalogueFilter("s", targets) }); all > 1.2*finding {
		t.Errorf("the filter allocates %.0f times for a query, and finding the rows %.0f", all, finding)
	}
}
