package measure

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// both runs check under each of the two counts.
func both(t *testing.T, check func(t *testing.T, m ansi.Method)) {
	t.Helper()
	for name, m := range map[string]ansi.Method{"apart": ansi.WcWidth, "as one": ansi.GraphemeWidth} {
		t.Run(name, func(t *testing.T) {
			By(m)
			t.Cleanup(func() { By(ansi.GraphemeWidth) })
			check(t, m)
		})
	}
}

var texts = []string{
	"",
	"plain words and a-hyphen",
	"Référence de l'été, e\u0301t\u00e9",
	"\u6771\u4eac \u90fd\u5e81",
	"\u0e01\u0e33\u0e01\u0e33 \u0e01\u0e33",
	"\u0e01" + strings.Repeat("\u0e33", 83) + "  kv.get · 9",
	"\u0915\u093f\u0924\u093e\u092c",
	"a \U0001f468\u200d\U0001f469\u200d\U0001f467 family",
	"\U0001f44d\U0001f3fd\U0001f44d\U0001f3fd",
	"\u26a0\ufe0f mind \u26a0\ufe0f",
	keycaps,
	"\U0001f1eb\U0001f1f7 \U0001f1eb\u200b\U0001f1f7",
	"\u1112\u1161\u11ab\u1100\u116e\u11a8",
	"\x1b[1;31m\u0e01\u0e33\x1b[m\u0e33 \x1b[38;2;1;2;3mred\x1b[m",
}

// Text is counted as the terminal in use counts it.
func TestWidthIsTheOneOfTheTerminalInUse(t *testing.T) {
	both(t, func(t *testing.T, m ansi.Method) {
		for _, s := range texts {
			if got, want := Width(s), m.StringWidth(s); got != want {
				t.Errorf("%q takes %d cells, and is said to take %d", s, want, got)
			}
			if got, want := Width("ab\n"+s+"\n"), max(m.StringWidth(s), 2); got != want {
				t.Errorf("the widest line of ab and %q takes %d cells, and is said to take %d", s, want, got)
			}
		}
	})
}

// What is cut or broken fits, and none of it is lost. A character of two cells is all that
// can be left out for want of room, or kept whole where the cut from the left goes through
// it, and a letter under eighty marks is not one of eighty.
func TestWhatIsCutOrBrokenFitsAndIsAllThere(t *testing.T) {
	both(t, func(t *testing.T, _ ansi.Method) {
		for _, s := range texts {
			whole := Width(s)
			for n := 2; n <= whole+2; n++ {
				says := fmt.Sprintf("%q at %d", s, n)
				head := Truncate(s, n, "")
				if w := Width(head); w > n || w < min(whole, n)-1 {
					t.Errorf("%s: cut to %d cells: %q", says, w, head)
				}
				if got := Truncate(s, n, "…"); whole > n && (Width(got) > n || !strings.Contains(got, "…")) || whole <= n && got != s {
					t.Errorf("%s: cut to %q", says, got)
				}
				if tail := TruncateLeft(s, n, ""); Width(tail) > max(whole-n+1, 0) || Width(tail) < whole-n {
					t.Errorf("%s: %d cells left behind it: %q", says, Width(tail), tail)
				}
				for name, broken := range map[string]string{"Hardwrap": Hardwrap(s, n, true), "Wrap": Wrap(s, n, "")} {
					if Width(broken) > n {
						t.Errorf("%s: %s leaves a line of %d cells: %q", says, name, Width(broken), broken)
					}
					if got, want := letters(broken), letters(s); got != want {
						t.Errorf("%s: %s makes %q of it", says, name, got)
					}
				}
				if got, want := letters(Wordwrap(s, n, "")), letters(s); got != want {
					t.Errorf("%s: Wordwrap makes %q of it", says, got)
				}
			}
		}
	})
}

// keycaps are digits in a box, which x/ansi cuts as one cell each and measures as two.
var keycaps = strings.Repeat("1\ufe0f\u20e3", 9) + " #\ufe0f\u20e3"

func letters(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), "") }

// Text that is as wide by either count comes out as it does of x/ansi, and so does all text
// on a terminal that draws a character and its marks as one, but for what x/ansi miscounts.
func TestTheRestIsCutAsXAnsiCutsIt(t *testing.T) {
	both(t, func(t *testing.T, m ansi.Method) {
		for _, s := range texts {
			if s == keycaps || m == ansi.WcWidth && ansi.StringWidth(s) != ansi.StringWidthWc(s) {
				continue
			}
			for n := range Width(s) + 2 {
				for name, got := range map[string][2]string{
					"Truncate":     {Truncate(s, n, "…"), ansi.Truncate(s, n, "…")},
					"TruncateLeft": {TruncateLeft(s, n, "…"), ansi.TruncateLeft(s, n, "…")},
					"Wordwrap":     {Wordwrap(s, n, ""), ansi.Wordwrap(s, n, "")},
					"Hardwrap":     {Hardwrap(s, n, false), ansi.Hardwrap(s, n, false)},
					"Wrap":         {Wrap(s, n, " "), ansi.Wrap(s, n, " ")},
				} {
					// In lines of one cell x/ansi leaves some of two and more.
					if got[0] != got[1] && (n > 1 || name != "Wrap") {
						t.Errorf("%s of %q at %d is %q, and %q of x/ansi", name, s, n, got[0], got[1])
					}
				}
			}
		}
	})
}

// A box in the middle and two boxes side by side are where lipgloss puts them, and keep
// their borders in line whatever is written in them.
func TestBoxesStandWhereTheyAreDrawn(t *testing.T) {
	both(t, func(t *testing.T, _ ansi.Method) {
		boxed := func(lines ...string) string {
			w := Width(strings.Join(lines, "\n"))
			for i, l := range lines {
				lines[i] = "|" + l + strings.Repeat(" ", w-Width(l)) + "|"
			}
			return strings.Join(lines, "\n")
		}
		// Lines of three lengths as well, which are each put in the middle of their own.
		uneven := "one\n\nfour of them"
		for _, size := range [][2]int{{20, 7}, {21, 8}, {20, 3}, {12, 9}, {4, 9}, {4, 1}} {
			for _, box := range []string{boxed("one", "three"), uneven, "one"} {
				if got, want := Center(size[0], size[1], box), lipgloss.Place(size[0], size[1], lipgloss.Center, lipgloss.Center, box); got != want {
					t.Errorf("in %v a box is put at\n%q\nand lipgloss puts it at\n%q", size, got, want)
				}
			}
		}
		for _, two := range [][2]string{{boxed("one", "three", "x"), boxed("two", "four")}, {uneven, boxed("two", "four", "six", "eight")}} {
			got, want := strings.Split(Beside(two[0], two[1]), "\n"), strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, two[0], two[1]), "\n")
			for i := range got {
				if len(got) != len(want) || strings.TrimRight(got[i], " ") != strings.TrimRight(want[i], " ") {
					t.Fatalf("two boxes are drawn\n%q\nand lipgloss draws them\n%q", got, want)
				}
			}
		}
		for _, s := range texts[4:] {
			for y, line := range strings.Split(Center(120, 6, boxed("one", s, "three")), "\n") {
				if w := Width(line); w != 120 {
					t.Errorf("line %d around %q is %d cells wide, want 120", y, s, w)
				}
			}
			for y, line := range strings.Split(Beside(boxed("one", s), boxed(s, "three")), "\n") {
				if got, want := Width(line), Width(boxed("one", s))+Width(boxed(s, "three")); got != want {
					t.Errorf("line %d of two boxes with %q is %d cells wide, want %d", y, s, got, want)
				}
			}
		}
	})
}

// Every renderer measures and cuts by what is here. lipgloss and x/ansi count by one of the
// two counts whatever the terminal does, and one call to them is a column out of line on the
// terminals of the other.
//
// Parsed and not searched for: comments name those functions to say why they are not used.
func TestTheRenderersMeasureHere(t *testing.T) {
	theirs := map[string]*regexp.Regexp{
		"lipgloss": regexp.MustCompile(`^(Width|Size|Place|PlaceHorizontal|PlaceVertical|JoinHorizontal|JoinVertical)$`),
		"ansi":     regexp.MustCompile(`^(StringWidth|Truncate|TruncateLeft|Cut|Wrap|Wordwrap|Hardwrap)(Wc)?$`),
	}
	// The rule beside a title fills its line on a terminal of either count, which a command
	// cannot ask which one it is.
	const both = "fold.go: ansi.StringWidthWc"
	calls, found := 0, false
	for _, dir := range []string{"../cli", "../tui"} {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok {
					return true
				}
				if pkg.Name == "measure" {
					calls++
				}
				if rule := theirs[pkg.Name]; rule != nil && rule.MatchString(sel.Sel.Name) {
					if says := filepath.Base(name) + ": " + pkg.Name + "." + sel.Sel.Name; says == both {
						found = true
					} else {
						t.Errorf("%s: %s.%s counts by one of the two counts whatever the terminal does: call it of this package",
							fset.Position(sel.Pos()), pkg.Name, sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
	if calls < 100 || !found {
		t.Errorf("read %d calls to this package, and the one exception: %v, so this looks in the wrong place", calls, found)
	}
}
