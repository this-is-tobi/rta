package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

func renderOnScreen(t *testing.T, v view.View, opts Options) string {
	t.Helper()
	opts.Screen = true
	var buf bytes.Buffer
	if err := Render(&buf, v, opts); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// A bar is ten cells at half a cell each, so 84% is 16.8 halves, drawn as 17:
// eight whole cells and one half. The number stays beside it,
// since the bar is how full and the number is how much.
func TestAUsageCellOnAScreenCarriesABarBesideItsNumber(t *testing.T) {
	out := renderOnScreen(t, usageTable(view.KindUsage), Options{NoColor: true, Width: 100})
	for _, want := range []string{
		"━━━─────── 31%",
		"━━━━━━━━╾─ 84%",
		"━━━━━━━━━╾ 96%",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// What a pipe receives is what a script parses, and a bar is not a number.
func TestAPipeGetsTheNumberWithoutABar(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, usageTable(view.KindUsage), Options{NoColor: true, Width: 100}); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(buf.String(), "━╾") {
		t.Errorf("a bar reached a pipe:\n%s", buf.String())
	}
}

// Only the usage kind draws one: a CPU share or a share of a total is a
// percentage with no full end, and a bar would say it has one.
func TestAPlainPercentageGetsNoBar(t *testing.T) {
	out := renderOnScreen(t, usageTable(view.KindPercent), Options{NoColor: true, Width: 100})
	if strings.ContainsAny(out, "━╾") {
		t.Errorf("a KindPercent column drew a bar:\n%s", out)
	}
}

// The bars of one column start at one place whatever the width of the
// number after them, and a cell that is not a number keeps its text.
func TestBarsLineUpAndACellThatIsNotANumberIsLeftAsItIs(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "mount"}, {Name: "used", Kind: view.KindUsage}},
		Rows:    [][]string{{"/", "7%"}, {"/data", "100%"}, {"/proc", "-"}},
	}
	out := renderOnScreen(t, tbl, Options{NoColor: true, Width: 100})
	var starts []int
	for _, line := range strings.Split(out, "\n") {
		if i := strings.IndexAny(line, "━╾"); i >= 0 {
			starts = append(starts, len([]rune(line[:i])))
		}
	}
	if len(starts) != 2 || starts[0] != starts[1] {
		t.Errorf("bars start at %v, want two at one column:\n%s", starts, out)
	}
	if !strings.Contains(out, "╾─────────   7%") || !strings.Contains(out, "━━━━━━━━━━ 100%") {
		t.Errorf("the numbers are not padded to the widest:\n%s", out)
	}
	if !strings.Contains(out, "\n/proc") || !strings.Contains(out, " -\n") {
		t.Errorf("the dash lost its cell:\n%s", out)
	}
}

// Past full is full and under empty is empty: the number says by how much.
func TestABarIsClampedToItsScale(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "pool"}, {Name: "used", Kind: view.KindUsage}},
		Rows:    [][]string{{"over", "130%"}, {"under", "-4%"}},
	}
	out := renderOnScreen(t, tbl, Options{NoColor: true, Width: 100})
	if !strings.Contains(out, "━━━━━━━━━━ 130%") || !strings.Contains(out, "──────────  -4%") {
		t.Errorf("not clamped:\n%s", out)
	}
}

// All of it and none of it are what a bar is read for without its number, so a
// volume with one percent left is not drawn as full, nor one with a file on it as
// empty.
func TestABarIsFullOnlyWhereNothingIsLeft(t *testing.T) {
	for pct, want := range map[float64][2]string{
		0: {"──────────", ".........."}, 0.4: {"╾─────────", "#........."},
		99.6: {"━━━━━━━━━╾", "#########."}, 100: {"━━━━━━━━━━", "##########"},
	} {
		if got := usageBar(pct, unicodeGlyphs); got != want[0] {
			t.Errorf("%v%% is drawn as %s, want %s", pct, got, want[0])
		}
		if got := usageBar(pct, asciiGlyphs); got != want[1] {
			t.Errorf("%v%% is drawn in ASCII as %s, want %s", pct, got, want[1])
		}
	}
}

// The bar is the first thing a narrow terminal gives up, before a column and
// before the grid itself: the number it stands beside says the same.
func TestABarIsGivenUpBeforeAColumn(t *testing.T) {
	tbl := usageTable(view.KindUsage)
	tbl.Columns[1].Priority = 1
	out := renderOnScreen(t, tbl, Options{NoColor: true, Width: 20})
	if strings.ContainsAny(out, "━╾") {
		t.Errorf("a bar was drawn where it does not fit:\n%s", out)
	}
	if !strings.Contains(out, "96%") || !isGrid(out) {
		t.Errorf("the column or the grid went instead of the bar:\n%s", out)
	}
}

func TestAnASCIIBarIsWholeCells(t *testing.T) {
	out := renderOnScreen(t, usageTable(view.KindUsage), Options{NoColor: true, Width: 100, ASCII: true})
	if !strings.Contains(out, "###....... 31%") || !strings.Contains(out, "#########. 96%") {
		t.Errorf("no whole-cell ASCII bar:\n%s", out)
	}
}

// The grade colours the cell it always coloured, bar and number together.
func TestABarCarriesItsCellsGrade(t *testing.T) {
	out := renderOnScreen(t, usageTable(view.KindUsage), Options{Width: 100})
	if !strings.Contains(out, theme.BadText.Render("━━━━━━━━━╾ 96%")) {
		t.Errorf("the full volume's bar is not in its band:\n%q", out)
	}
	if !strings.Contains(out, theme.GoodText.Render("━━━─────── 31%")) {
		t.Errorf("the comfortable volume's bar is not in its band:\n%q", out)
	}
}
