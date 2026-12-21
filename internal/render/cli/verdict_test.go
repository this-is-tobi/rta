package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

func stateTable(value string, whole bool) view.Table {
	return view.Table{
		Columns: []view.Column{{Name: "name"}, {Name: "state", Kind: view.KindStatus, Whole: whole}},
		Rows:    [][]string{{"alpha", value}},
	}
}

func drawnWith(t *testing.T, v view.View, o Options) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, v, o); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// A status column is cut at its end and never into its first word, so a
// phrase is cut inside itself, and what is left of it is still the verdict.
func TestAVerdictPhraseKeepsItsColourWhereItIsCut(t *testing.T) {
	out := drawnWith(t, stateTable("answered, and refused — 403 forbidden", false), Options{Width: 26})
	cut := "answered, and refu…"
	if !strings.Contains(ansi.Strip(out), cut) {
		t.Fatalf("the cell is not cut inside the phrase, so this proves nothing:\n%s", out)
	}
	drawnAs(t, out, cut, theme.BadText)
}

// A line break ends a verdict: on a page, in a cell that wraps, in a record,
// and where a row is one line and the break is drawn as the join glyph.
func TestALineBreakEndsAVerdict(t *testing.T) {
	const value = "failed\nhealth check timed out"
	page := view.KeyValue{Pairs: []view.Pair{{Key: "api", Value: value}}}
	for name, c := range map[string]struct {
		out  string
		rest string
	}{
		"a key/value line": {renderColoured(t, page, 100), "health check"},
		"a wrapped cell":   {drawnWith(t, stateTable(value, true), Options{Width: 60}), "health check"},
		"a record":         {drawnWith(t, blocked(view.Column{Name: "state", Kind: view.KindStatus, Whole: true}, value), Options{Width: 40}), "health check"},
		"a joined cell":    {drawnWith(t, stateTable(value, false), Options{Width: 100}), " · health check"},
		"in ASCII":         {drawnWith(t, stateTable(value, false), Options{Width: 100, ASCII: true}), " - health check"},
		"a joined record":  {drawnWith(t, blocked(view.Column{Name: "state", Kind: view.KindStatus}, value), Options{Width: 40, ASCII: true}), " - health"},
	} {
		t.Run(name, func(t *testing.T) {
			// The colour closes on the verdict's last letter.
			if want := theme.BadText.Render("failed"); !strings.Contains(c.out, want) {
				t.Errorf("the verdict is not coloured alone:\n%q", c.out)
			}
			drawnAs(t, c.out, c.rest, theme.Plain)
		})
	}
}

// Beside a muted label a muted word would read as a second label, so a page's
// line and a record's field draw it as any other value. A table's cell keeps
// its grey: a finished row is not to be louder than its neighbours.
func TestAMutedVerdictIsGreyInATableAlone(t *testing.T) {
	for _, word := range []string{"disabled", "closed", "none", "done"} {
		t.Run(word, func(t *testing.T) {
			page := view.KeyValue{Pairs: []view.Pair{{Key: "api", Value: word}}}
			drawnAs(t, renderColoured(t, page, 100), word, theme.Plain)
			record := blocked(view.Column{Name: "state", Kind: view.KindStatus}, word)
			drawnAs(t, renderColoured(t, record, 40), word, theme.Plain)
			got, err := Inspect(stateTable(word, false), 0, InspectOptions{Width: 60})
			if err != nil {
				t.Fatal(err)
			}
			drawnAs(t, got.Text, word, theme.Plain)
			drawnAs(t, renderColoured(t, stateTable(word, false), 100), word, theme.Subtle)
		})
	}
}

// A grid splits a verdict only where it will colour one.
func TestAGridLooksForNoVerdictWithoutColour(t *testing.T) {
	tbl := stateTable("ok — steady", false)
	plan := Fit(tbl, Options{Width: 100})
	if got := verdictSlots(tbl, plan, newStyles(true)); got != nil {
		t.Errorf("without colour a grid keeps %d verdicts", len(got))
	}
	plain := view.Table{Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{"alpha"}}}
	if got := verdictSlots(plain, Fit(plain, Options{Width: 100}), newStyles(false)); got != nil {
		t.Errorf("with no status column a grid keeps %d verdicts", len(got))
	}
	if got := verdictSlots(tbl, plan, newStyles(false)); len(got) != len(plan.Cols) {
		t.Errorf("a coloured status column keeps %d verdicts, want one a column", len(got))
	}
}
