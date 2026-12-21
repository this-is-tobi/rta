package cli

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/theme/themetest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// openingOf is the escape sequences a style opens a run of text with, which tells
// its bold apart where themetest.ColourBefore reads the colour alone.
func openingOf(style lipgloss.Style) string {
	before, _, _ := strings.Cut(style.Render("x"), "x")
	return before
}

// drawnAs fails unless text is drawn under exactly the sequences of style,
// which for the zero style is none, or the reset that closed what came before.
func drawnAs(t *testing.T, out, text string, style lipgloss.Style) {
	t.Helper()
	m := regexp.MustCompile(`((?:\x1b\[[0-9;]*m)*) *` + regexp.QuoteMeta(text)).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("%q is not drawn whole in:\n%q", text, out)
	}
	got := strings.ReplaceAll(m[1], "\x1b[m", "")
	if want := openingOf(style); got != want {
		t.Errorf("%q is drawn under %q, want %q:\n%q", text, got, want, out)
	}
}

// blocked is a table too wide to be a grid at 40 cells, so that it is drawn
// as records.
func blocked(name view.Column, value string) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "name"}, name}, Rows: [][]string{{"alpha", value}}}
	for _, extra := range []string{"one", "two", "three", "four", "five"} {
		t.Columns = append(t.Columns, view.Column{Name: extra})
		t.Rows[0] = append(t.Rows[0], "longhorn-retain")
	}
	return t
}

func TestALabelIsMutedAndAValueIsInNoColourOfOurs(t *testing.T) {
	page := view.KeyValue{Pairs: []view.Pair{{Key: "context", Value: "lab"}}}
	out := renderColoured(t, page, 100)
	drawnAs(t, out, "context", theme.Subtle)
	drawnAs(t, out, "lab", theme.Plain)

	out = renderColoured(t, blocked(view.Column{Name: "owner"}, "somebody"), 40)
	if isGrid(ansi.Strip(out)) {
		t.Fatalf("still a grid at 40 cells:\n%s", out)
	}
	drawnAs(t, out, "owner", theme.Subtle)
	// A record's name heads its block, as a section's title heads its own.
	drawnAs(t, out, "alpha", theme.PanelTitle)
}

func TestTheFieldsOfARowReadOnItsOwnAreMuted(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "name"}, {Name: "owner"}, {Name: "state", Kind: view.KindStatus}},
		Rows:    [][]string{{"alpha", "somebody", "warn — two late"}},
	}
	got, err := Inspect(tbl, 0, InspectOptions{Width: 60, Fates: []Fate{FateWhole, FateHidden}})
	if err != nil {
		t.Fatal(err)
	}
	drawnAs(t, got.Text, "owner", theme.Subtle)
	drawnAs(t, got.Text, "+", theme.Subtle)
	drawnAs(t, got.Text, "warn", theme.WarnText)
	drawnAs(t, got.Text, " — two late", theme.Plain)
}

func TestOnlyTheVerdictTakesTheGradesColour(t *testing.T) {
	cases := []struct {
		value, verdict string
		style          func() lipgloss.Style
	}{
		{"ok — 61% of 1.0 TB", "ok", func() lipgloss.Style { return theme.GoodText }},
		{"warn — 29.8/32.0 GiB", "warn", func() lipgloss.Style { return theme.WarnText }},
		{"error: connection refused", "error", func() lipgloss.Style { return theme.BadText }},
		{"ready", "ready", func() lipgloss.Style { return theme.GoodText }},
		{"WARN soon · Dec 24", "WARN soon", func() lipgloss.Style { return theme.WarnText }},
		{"could not be read", "could not be read", func() lipgloss.Style { return theme.WarnText }},
	}
	for _, c := range cases {
		page := view.KeyValue{Pairs: []view.Pair{{Key: "api", Value: c.value}}}
		row := view.Table{
			Columns: []view.Column{{Name: "name"}, {Name: "state", Kind: view.KindStatus}},
			Rows:    [][]string{{"alpha", c.value}},
		}
		for name, out := range map[string]string{
			"a key/value page": renderColoured(t, page, 100),
			"a table":          renderColoured(t, row, 100),
			"a record":         renderColoured(t, blocked(row.Columns[1], c.value), 40),
		} {
			t.Run(name+" "+c.value, func(t *testing.T) {
				drawnAs(t, out, c.verdict, c.style())
				if rest := strings.TrimPrefix(c.value, c.verdict); rest != "" {
					drawnAs(t, out, rest, theme.Plain)
				}
			})
		}
	}
}

// A verdict that wraps keeps its colour on every line it takes, and what comes
// after it keeps none.
func TestAWrappedVerdictIsColouredWhereItGoes(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "name"}, {Name: "state", Kind: view.KindStatus, Whole: true}},
		Rows:    [][]string{{"alpha", "could not be read — forbidden"}},
	}
	var buf bytes.Buffer
	if err := Render(&buf, tbl, Options{Width: 20, Wrap: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !isGrid(ansi.Strip(out)) || strings.Contains(ansi.Strip(out), "could not be read") {
		t.Fatalf("the verdict did not wrap inside a grid:\n%s", out)
	}
	for _, word := range []string{"could", "read"} {
		if got, want := themetest.ColourBefore(t, out, word), themetest.ColourOf(theme.WarnText); got != want {
			t.Errorf("%q is drawn in %q, want %q:\n%q", word, got, want, out)
		}
	}
	if got := themetest.ColourBefore(t, out, "forbidden"); got != "" {
		t.Errorf("what follows the verdict is drawn in %q:\n%q", got, out)
	}
}

func TestAHeadingIsMutedAndTheSortedOnePrimary(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, twoSizes(), Options{Width: 100, Sorted: SortMark{Column: "Size"}}); err != nil {
		t.Fatal(err)
	}
	drawnAs(t, buf.String(), "NAME", theme.Header)
	drawnAs(t, buf.String(), "SIZE ↑", theme.Key)
}

func TestASectionHeadingIsInTheNameOfAPanesColour(t *testing.T) {
	page := view.Sections{Items: []view.Section{{ID: "a", Title: "disks", View: view.Text{Body: "none"}}}}
	drawnAs(t, renderColoured(t, page, 40), "DISKS", theme.PanelTitle)
}

// status: alerts and off quiet the verdict as they quieted the sentence.
func TestASettingThatQuietsAGradeQuietsTheVerdict(t *testing.T) {
	page := view.KeyValue{Pairs: []view.Pair{
		{Key: "api", Value: "ok — steady"},
		{Key: "disk", Value: "warn — filling"},
	}}
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		out := renderColoured(t, page, 100)
		for word, kind := range map[string]theme.StatusKind{"ok": theme.StatusGood, "warn": theme.StatusWarn} {
			if got, want := themetest.ColourBefore(t, out, word), themetest.Drawn(mode, kind); got != want {
				t.Errorf("%q is drawn in %q under status: %s, want %q", word, got, mode, want)
			}
		}
	})
}

// Colour is all that colour adds: with the sequences taken out, a page is the
// page NO_COLOR draws, at a width that is a grid and at one that is not.
func TestColourChangesNoText(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "cluster", Value: "did not answer — connection refused by the server at the end of a long line"},
		{Key: "api", Value: "ok"},
		{Key: "log", Value: "error\nsecond line of the same value"},
		{Key: "a label that is much longer than the gutter", Value: "warn (soon)"},
	}}
	tbl := gradedTable()
	tbl.Rows = append(tbl.Rows, []string{"foxtrot", "could not be read — forbidden", "31%", "x"})
	sections := view.Sections{Items: []view.Section{
		{ID: "facts", Title: "facts", View: kv},
		{ID: "nodes", Title: "nodes", View: tbl},
	}}
	for name, v := range map[string]view.View{"a key/value page": kv, "a table": tbl, "sections": sections} {
		for _, width := range []int{0, 100, 40, 20} {
			for _, wrapped := range []bool{false, true} {
				var colour, plain bytes.Buffer
				opts := Options{Width: width, Wrap: wrapped, Sorted: SortMark{Section: "nodes", Column: "state"}}
				if err := Render(&colour, v, opts); err != nil {
					t.Fatal(err)
				}
				opts.NoColor = true
				if err := Render(&plain, v, opts); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(colour.String(), "\x1b[") {
					t.Fatalf("%s at %d: nothing was drawn in colour", name, width)
				}
				if got := ansi.Strip(colour.String()); got != plain.String() {
					t.Errorf("%s at %d, wrap %v: colour changed the text:\n%q\nwant\n%q", name, width, wrapped, got, plain.String())
				}
			}
		}
	}
}
