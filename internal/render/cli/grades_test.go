package cli

import (
	"bytes"
	"maps"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/theme/themetest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// One of each kind of grade, in words and in numbers, with names that cannot be
// mistaken for the words they sit beside: the colour of each is read from the
// escape sequence in front of it, and the table of what it must be is the
// setting's definition (themetest.Drawn).
var (
	gradedWords = map[string]theme.StatusKind{
		"ready": theme.StatusGood, "pending": theme.StatusWarn, "NotReady": theme.StatusBad,
		"disabled": theme.StatusMuted, "zzz": theme.StatusNeutral,
	}
	gradedUsage = map[string]theme.StatusKind{
		"31%": theme.StatusGood, "84%": theme.StatusWarn, "96%": theme.StatusBad, "n/a": theme.StatusNeutral,
	}
)

func gradedTable() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "node"}, {Name: "state", Kind: view.KindStatus}, {Name: "disk", Kind: view.KindUsage},
			{Name: "class"},
		},
		Rows: [][]string{
			{"alpha", "ready", "31%", "longhorn-retain-replicated"},
			{"bravo", "pending", "84%", "longhorn-retain-replicated"},
			{"charlie", "NotReady", "96%", "longhorn-retain-replicated"},
			{"delta", "disabled", "n/a", "longhorn-retain-replicated"},
			{"echo", "zzz", "n/a", "longhorn-retain-replicated"},
		},
	}
}

func assertGraded(t *testing.T, out string, mode theme.Grades, cells map[string]theme.StatusKind) {
	t.Helper()
	for cell, kind := range cells {
		if cell == "n/a" {
			continue // twice in the table, which is not a word this reads the first of
		}
		if got, want := themetest.ColourBefore(t, out, cell), themetest.Drawn(mode, kind); got != want {
			t.Errorf("%q is drawn in %q under status: %s, want %q", cell, got, mode, want)
		}
	}
}

// The table, the record layout a narrow terminal gets instead, and a key/value
// page are three renderers of the same grade, and each is held to the setting
// through its real render function with the colour on.
func TestTheCommandLineDrawsEveryGradeAsTheSettingSays(t *testing.T) {
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		t.Run("a table", func(t *testing.T) {
			out := renderColoured(t, gradedTable(), 100)
			assertGraded(t, out, mode, gradedWords)
			assertGraded(t, out, mode, gradedUsage)
			if !isGrid(ansi.Strip(out)) {
				t.Fatalf("not drawn as a grid at 100 cells:\n%s", out)
			}
		})
		t.Run("the record layout", func(t *testing.T) {
			out := renderColoured(t, gradedTable(), 30)
			if isGrid(ansi.Strip(out)) {
				t.Fatalf("still a grid at 30 cells:\n%s", out)
			}
			// Beside its label a muted word is drawn as any other value.
			beside := maps.Clone(gradedWords)
			beside["disabled"] = theme.StatusNeutral
			assertGraded(t, out, mode, beside)
			assertGraded(t, out, mode, gradedUsage)
		})
		t.Run("a key/value page", func(t *testing.T) {
			page := view.KeyValue{Pairs: []view.Pair{
				{Key: "context", Value: "lab"},
				{Key: "cluster", Value: "did not answer — connection refused"},
				{Key: "nodes", Value: "could not be read — forbidden"},
				{Key: "api", Value: "ready"},
				{Key: "extra", Value: "disabled"},
			}}
			out := renderColoured(t, page, 100)
			for value, kind := range map[string]theme.StatusKind{
				"did not answer":    theme.StatusBad,
				"could not be read": theme.StatusWarn,
				"ready":             theme.StatusGood,
				"disabled":          theme.StatusNeutral,
				"lab":               theme.StatusNeutral,
			} {
				if got, want := themetest.ColourBefore(t, out, value), themetest.Drawn(mode, kind); got != want {
					t.Errorf("%q is drawn in %q under status: %s, want %q", value, got, mode, want)
				}
			}
		})
	})
}

// The safety class of a capability and the trust state of a plugin are drawn in a
// status colour and are not grades: they say what a call may do and whether code is
// trusted, so `rta plugin list`, `rta explain` and the grant tables keep the colour of
// a `destructive` or an `untrusted` under every setting, in a grid, in the record
// layout and in a key/value page.
func TestASafetyOrTrustCueKeepsItsColourUnderEverySetting(t *testing.T) {
	cues := map[string]theme.StatusKind{
		"read": theme.StatusGood, "write": theme.StatusWarn, "destructive": theme.StatusBad,
		"untrusted": theme.StatusWarn, "failed to start": theme.StatusBad,
	}
	names := map[string]string{
		"read": "alpha", "write": "bravo", "destructive": "charlie", "untrusted": "delta", "failed to start": "echo",
	}
	table := view.Table{Columns: []view.Column{
		{Name: "plugin"}, {Name: "can", Kind: view.KindStatus}, {Name: "summary"},
	}}
	page := view.KeyValue{}
	for word, name := range names {
		table.Rows = append(table.Rows, []string{name, word, "longhorn-retain-replicated"})
		page.Pairs = append(page.Pairs, view.Pair{Key: name, Value: word})
	}
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		for name, out := range map[string]string{
			"a table":           renderColoured(t, table, 100),
			"the record layout": renderColoured(t, table, 30),
			"a key/value page":  renderColoured(t, page, 100),
		} {
			for word, kind := range cues {
				if got, want := themetest.ColourBefore(t, out, word), themetest.Drawn(theme.GradesAll, kind); got != want {
					t.Errorf("%s: %q is drawn in %q under status: %s, want %q", name, word, got, mode, want)
				}
			}
		}
	})
}

// Nothing is hidden: the word, the number and the layout are the same under every
// setting, and the setting only takes colour from what grades. A renderer that
// dropped a quieted cell, or re-laid the grid for it, would fail here and not in
// the colour table above.
func TestQuietingTheGradesChangesNoTextAndNoLayout(t *testing.T) {
	theme.Apply(nil)
	t.Cleanup(func() { theme.Apply(nil) })
	widths := []int{100, 30}
	want := make([]string, len(widths))
	for i, width := range widths {
		want[i] = ansi.Strip(renderColoured(t, gradedTable(), width))
	}
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		for i, width := range widths {
			if got := ansi.Strip(renderColoured(t, gradedTable(), width)); got != want[i] {
				t.Errorf("width %d: status: %s changed the text or the layout:\n%s\nwant\n%s", width, mode, got, want[i])
			}
		}
	})
}

// NO_COLOR and --no-color are asked first: whatever the setting, a render with the
// colour off carries no escape sequence at all.
func TestNoColourWinsOverEverySetting(t *testing.T) {
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		for _, v := range []view.View{gradedTable(), view.KeyValue{Pairs: []view.Pair{{Key: "api", Value: "NotReady"}}}} {
			var buf bytes.Buffer
			if err := Render(&buf, v, Options{NoColor: true, Width: 100}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(buf.String(), "\x1b[") {
				t.Errorf("status: %s with NoColor still emitted an escape sequence:\n%q", mode, buf.String())
			}
			if !strings.Contains(buf.String(), "NotReady") {
				t.Errorf("the word is missing from the uncoloured render:\n%s", buf.String())
			}
		}
	})
}

// declaredStatuses is a status whose text and whose declared word disagree, each way
// they can: a word where the text has none, a word against the text's, a word that is
// no colour against a text that has one, and one that is no word of a status. Each
// text is another, so that what is drawn of it is found by it.
var declaredStatuses = []struct {
	text, word string
	// painted is the part of the text the colour is on, and rest what follows it plain.
	painted, rest string
	kind          theme.StatusKind
}{
	{"success", "ok", "success", "", theme.StatusGood},
	{"timed out", "fail", "timed out", "", theme.StatusBad},
	{"rule of 2 · sends", "warn", "rule of 2", " · sends", theme.StatusWarn},
	{"failed (allowed)", "warn", "failed", " (allowed)", theme.StatusWarn},
	{"down for the night", "info", "down for the night", "", theme.StatusMuted},
	{"untrusted · secret", "touched", "untrusted", " · secret", theme.StatusNeutral},
	{"error 0", "idle", "error 0", "", theme.StatusNeutral},
	{"expired", "Expired!", "expired", "", theme.StatusBad},
	{"degraded", "", "degraded", "", theme.StatusWarn},
}

func declaredTable() view.Table {
	t := view.Table{Columns: []view.Column{{Name: "name"}, {Name: "state", Kind: view.KindStatus}, {Name: "class"}}}
	for i, s := range declaredStatuses {
		t.Add(view.Plain("row-"+string(rune('a'+i))), view.Cell{Text: s.text, Value: s.word}, view.Plain("longhorn-retain-replicated"))
	}
	return t
}

// A cell is drawn in the colour of the word its producer declared for it, on the
// words of its text, in each way a row is drawn: a grid, one with its lines wrapped,
// its columns chosen and in another order, records, and the row read whole.
func TestAStatusIsDrawnInTheColourOfTheWordDeclaredForIt(t *testing.T) {
	tbl := declaredTable()
	whole := func(row int) string { return inspect(t, tbl, row, InspectOptions{Width: 60}).Text }
	grid, records := renderColoured(t, tbl, 100), renderColoured(t, tbl, 30)
	if !isGrid(ansi.Strip(grid)) || isGrid(ansi.Strip(records)) {
		t.Fatalf("not a grid and records:\n%s\n%s", grid, records)
	}
	for name, d := range map[string]struct {
		out func(row int) string
		// beside says the value is beside its label, where a muted word is drawn plain.
		beside bool
	}{
		"a grid":  {out: func(int) string { return grid }},
		"wrapped": {out: func(int) string { return drawnWith(t, tbl, Options{Width: 100, Wrap: true}) }},
		"columns chosen": {out: func(int) string {
			return drawnWith(t, tbl, Options{Width: 100, Columns: &ColumnChoice{Only: map[string][]string{AllTables: {"state", "name"}}}})
		}},
		"records":       {out: func(int) string { return records }, beside: true},
		"the row whole": {out: whole, beside: true},
	} {
		t.Run(name, func(t *testing.T) {
			for row, s := range declaredStatuses {
				kind := s.kind
				if d.beside && kind == theme.StatusMuted {
					kind = theme.StatusNeutral
				}
				out := d.out(row)
				drawnAs(t, out, s.painted, theme.Grade(kind))
				if s.rest != "" {
					drawnAs(t, out, s.rest, theme.Plain)
				}
			}
		})
	}
}

// A masked status is drawn as its mask and in no colour: red or green would say what
// is under it.
func TestAMaskedStatusIsDrawnInNoColour(t *testing.T) {
	tbl := declaredTable()
	tbl.Redacted = []string{"state"}
	for name, out := range map[string]string{
		"a grid":        renderColoured(t, tbl, 100),
		"records":       renderColoured(t, tbl, 30),
		"the row whole": inspect(t, tbl, 1, InspectOptions{Width: 60}).Text,
	} {
		t.Run(name, func(t *testing.T) { drawnAs(t, out, view.Mask, theme.Plain) })
	}
}

// A line of a page is drawn as a cell beside its label is: in the colour of the word
// its producer declared for it, on the words of its text, and in no colour where that
// word has none, whatever its text begins with.
func TestALineIsDrawnInTheColourOfTheWordDeclaredForIt(t *testing.T) {
	page := view.KeyValue{}
	for i, s := range declaredStatuses {
		page.Pairs = append(page.Pairs, view.Pair{Key: "line-" + string(rune('a'+i)), Value: s.text, Status: s.word})
	}
	out := renderColoured(t, page, 100)
	for _, s := range declaredStatuses {
		kind := s.kind
		if kind == theme.StatusMuted {
			kind = theme.StatusNeutral
		}
		drawnAs(t, out, s.painted, theme.Grade(kind))
		if s.rest != "" {
			drawnAs(t, out, s.rest, theme.Plain)
		}
	}

	page.Redacted = []string{"line-b"}
	masked := renderColoured(t, page, 100)
	drawnAs(t, masked, view.Mask, theme.Plain)
}

// What a call may do is the word its producer declares for it, whatever the cell calls
// it, so a `write` said as "hands it over" keeps the colour of a write under every
// setting. A cell that reads as a cue and is declared something else is no cue: it is
// graded, and quieted, by the word it was given.
func TestADeclaredWordSaysWhetherACellIsACue(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "name"}, {Name: "can", Kind: view.KindStatus}, {Name: "summary"}}}
	for _, c := range [][2]string{{"hands it over", "write"}, {"failed to start", "fail"}, {"untrusted", "touched"}} {
		tbl.Add(view.Plain("alpha"), view.Status(c[0], c[1]), view.Plain("longhorn-retain-replicated"))
	}
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		for name, out := range map[string]string{"a table": renderColoured(t, tbl, 100), "the record layout": renderColoured(t, tbl, 30)} {
			for text, want := range map[string]string{
				"hands it over":   themetest.Drawn(theme.GradesAll, theme.StatusWarn),
				"failed to start": themetest.Drawn(mode, theme.StatusBad),
				"untrusted":       "",
			} {
				if got := themetest.ColourBefore(t, out, text); got != want {
					t.Errorf("%s: %q is drawn in %q under status: %s, want %q", name, text, got, mode, want)
				}
			}
		}
	})
}
