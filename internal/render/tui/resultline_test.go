package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The line over a result is what a person decides by, in the order they need it, and
// what says nothing to act on is not on it.

// lineOver is the line over the answer as the pane holds it, and not as it would be
// made now: what is on the screen.
func lineOver(m Model) string {
	line, _, _ := strings.Cut(m.viewport.GetContent(), "\n")
	return strings.TrimSpace(plain(line))
}

// lineAt is the line of m in a pane of that many cells.
func lineAt(m Model, width int) string {
	m.viewport.SetWidth(width)
	return strings.TrimSpace(plain(m.resultMeta()))
}

// "read · idempotent" opened every line there was, on the calls that change nothing,
// and pushed off the end of it what the reader was looking for.
func TestTheLineNamesTheSafetyClassOnlyAboveRead(t *testing.T) {
	page := view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "pear"}, {Key: "up", Value: "3d"}}}
	for name, tc := range map[string]struct {
		cap  plugin.Capability
		want string
	}{
		"a read":             {plugin.Capability{ID: "x.y", Safety: plugin.Read, Idempotent: true}, "2 fields"},
		"a write":            {plugin.Capability{ID: "x.y", Safety: plugin.Write, Idempotent: true}, "write · 2 fields"},
		"a destructive call": {plugin.Capability{ID: "x.y", Safety: plugin.Destructive}, "destructive · 2 fields"},
		"one that reveals":   {plugin.Capability{ID: "x.y", Safety: plugin.Write, Reveals: true}, "reveal · 2 fields"},
	} {
		m := Model{current: tc.cap, result: resultMsg{cap: tc.cap, view: page}}
		for _, width := range []int{36, 80, 120} {
			if got := lineAt(m, width); got != tc.want {
				t.Errorf("%s at %d columns: the line reads %q, want %q", name, width, got, tc.want)
			}
		}
	}
}

// What a person did to the answer, its order and the columns they turned off, is said
// ahead of the titles of its sections, which can fill a screen and are on the page: a
// narrow line gives up its last part first.
func TestTheOrderOutlastsTheTitlesOfAPagesSections(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Safety: plugin.Read}
	files := view.Table{Columns: []view.Column{{Name: "Path"}, {Name: "Size", Kind: view.KindBytes}}, Rows: [][]string{{"a", "1"}, {"b", "2"}}}
	page := view.Sections{Items: []view.Section{
		{ID: "files", Title: "Files", View: files},
		{ID: "about", Title: "About the disk they are on", View: view.Text{Body: "ext4"}},
	}}
	m := Model{current: c, result: resultMsg{cap: c, view: page, raw: page, returned: page,
		lens: lens{order: tableOrder{section: "files", column: "Size", desc: true}}}}
	const order, titles = "sorted by Size, largest first", "Files › About the disk they are on"
	wide := lineAt(m, 120)
	if at, after := strings.Index(wide, order), strings.Index(wide, titles); at < 0 || after < at {
		t.Errorf("the line reads %q, want the order ahead of the titles", wide)
	}
	if got := lineAt(m, 60); !strings.Contains(got, order) || strings.Contains(got, titles) {
		t.Errorf("at 60 columns the line reads %q, want the order and not the titles", got)
	}
}

// A text says how long it is, in the lines its writer gave it. Not one line, which is
// there to be seen, nor a page of Markdown, whose lines are not the ones drawn.
func TestATextSaysHowManyLinesItHas(t *testing.T) {
	for name, tc := range map[string]struct {
		text view.Text
		want string
	}{
		"a log":                        {view.Text{Body: "one\ntwo\nthree\n"}, "3 lines"},
		"one in a language":            {view.Text{Body: "a: 1\nb: 2", Syntax: "yaml"}, "2 lines · yaml"},
		"a line":                       {view.Text{Body: "done\n"}, ""},
		"nothing":                      {view.Text{}, ""},
		"a page of Markdown":           {view.Text{Body: "# a\n\nb\n", Markdown: true}, "markdown"},
		"one that ends in blank lines": {view.Text{Body: "one\ntwo\n\n\n"}, "2 lines"},
	} {
		c := plugin.Capability{ID: "x.y", Safety: plugin.Read}
		if got := lineAt(Model{current: c, result: resultMsg{cap: c, view: tc.text}}, 80); got != tc.want {
			t.Errorf("%s: the line reads %q, want %q", name, got, tc.want)
		}
	}
}

// With nothing to say it is a blank line and not a missing one: what comes to be said
// as time passes would move the answer down under its reader.
func TestALineWithNothingToSayKeepsItsPlace(t *testing.T) {
	m := onResult(t, view.Text{Body: "done"})
	lines := strings.Split(plain(m.viewport.GetContent()), "\n")
	if len(lines) != metaLines+1 || strings.TrimSpace(lines[metaLines]) != "done" {
		t.Errorf("the pane holds %q, want the answer under %d lines", lines, metaLines)
	}
	if got := lineOver(m); got != "" {
		t.Errorf("the line reads %q, want nothing", got)
	}
	for _, line := range strings.Split(m.viewport.GetContent(), "\n") {
		if w := lipgloss.Width(line); w > m.viewport.Width() {
			t.Errorf("a line is %d cells wide in a pane of %d: %q", w, m.viewport.Width(), line)
		}
	}
}
