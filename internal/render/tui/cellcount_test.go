package tui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// countsBy has the terminal of a test count cells by method, from the start of its session on.
func countsBy(t *testing.T, method ansi.Method) {
	t.Helper()
	measure.By(method)
	t.Cleanup(func() { measure.By(ansi.GraphemeWidth) })
}

// onTerminal is what a terminal that counts by method has on its screen when it is sent m's
// frame: a cell to a column, a character of two cells followed by an empty one.
func onTerminal(m Model, method ansi.Method) [][]string {
	buf := uv.NewScreenBuffer(m.width, m.height)
	buf.Method = method
	uv.NewStyledString(m.View().Content).Draw(buf, buf.Bounds())
	screen := make([][]string, m.height)
	for y := range screen {
		screen[y] = make([]string, m.width)
		for x := range screen[y] {
			if c := buf.CellAt(x, y); c != nil {
				screen[y][x] = c.Content
			}
		}
	}
	return screen
}

// columnOf is the column of the screen text begins at in row, and -1 where row has it nowhere.
func columnOf(row []string, text string) int {
	for x := range row {
		if strings.HasPrefix(strings.Join(row[x:], ""), text) && row[x] != "" {
			return x
		}
	}
	return -1
}

func shownRows(screen [][]string) string {
	rows := make([]string, len(screen))
	for y, row := range screen {
		rows[y] = strings.Join(row, "")
	}
	return strings.Join(rows, "\n")
}

// twoCounts are names the two counts there are differ on, by more or by less.
var twoCounts = []string{
	"plain",
	"\u0e01\u0e33\u0e01\u0e33\u0e01\u0e33",              // Thai, a vowel with a cell of its own on most terminals
	"\u0e01" + strings.Repeat("\u0e33", 80),             // more of them than the window is wide
	"\u0915\u093f\u0924\u093e\u092c",                    // Devanagari
	"\U0001f468\u200d\U0001f469\u200d\U0001f467 family", // one picture of three
	"\u26a0\ufe0f \u26a0\ufe0f \u26a0\ufe0f",            // two cells as one, one cell apart
	"\u1112\u1161\u11ab\u1100\u116e\u11a8",              // Korean in letters
	"e\u0301t\u00e9" + strings.Repeat(" \U0001f1eb", 9), // half a flag, nine times
	strings.Repeat("1\ufe0f\u20e3", 40),                 // a digit in a box, two cells or one
}

func callsOfTwoCounts() view.View {
	rows := make([][]string, len(twoCounts))
	for i, name := range twoCounts {
		rows[i] = []string{fmt.Sprintf("call-%d", i), name, "here", fmt.Sprintf("refused-%d", i)}
	}
	return view.Table{Columns: []view.Column{{Name: "Call"}, {Name: "Record"}, {Name: "Where"}, {Name: "Result"}}, Rows: rows}
}

// terminals are the two there are. The one that draws a character and its marks as one says so
// once the session is on (tea.ModeReportMsg), and what was drawn before is laid out again.
var terminals = map[string]ansi.Method{"apart": ansi.WcWidth, "as one": ansi.GraphemeWidth}

func onEach(t *testing.T, check func(t *testing.T, told func(Model) Model, method ansi.Method)) {
	t.Helper()
	for name, method := range terminals {
		t.Run(name, func(t *testing.T) {
			countsBy(t, ansi.WcWidth)
			check(t, func(m Model) Model {
				if method == ansi.WcWidth {
					return m
				}
				// Another model of the test may have been told already, and the count is the process's.
				measure.By(ansi.WcWidth)
				next, _ := m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
				return next.(Model)
			}, method)
		})
	}
}

// The result of a call stands in its column whatever the record it asked for is called. A
// name in Thai pushed it to the right, and one of a letter under eighty marks pushed it off
// the screen: an agent chooses that name, and the result is that it was refused.
func TestAColumnStandsWhereItsHeadingDoes(t *testing.T) {
	onEach(t, func(t *testing.T, told func(Model) Model, method ansi.Method) {
		for _, w := range []int{80, 140} {
			screen := onTerminal(told(psOn(t, callsOfTwoCounts, w, 24)), method)
			head := slices.IndexFunc(screen, func(row []string) bool { return columnOf(row, "RESULT") >= 0 })
			if head < 0 {
				t.Fatalf("at %d the calls are drawn without a heading:\n%s", w, shownRows(screen))
			}
			for i := range twoCounts {
				y := slices.IndexFunc(screen, func(row []string) bool { return columnOf(row, fmt.Sprintf("call-%d", i)) >= 0 })
				if y < 0 {
					t.Fatalf("at %d call %d is not on screen:\n%s", w, i, shownRows(screen))
				}
				if got, want := columnOf(screen[y], fmt.Sprintf("refused-%d", i)), columnOf(screen[head], "RESULT"); got != want {
					t.Errorf("at %d the result of call %d is in column %d and its heading in %d:\n%s", w, i, got, want, shownRows(screen))
				}
				if edge := strings.Join(screen[y][w-1:], ""); edge != "│" {
					t.Errorf("at %d the row of call %d ends in %q, not in the border:\n%s", w, i, edge, shownRows(screen))
				}
			}
		}
	})
}

// The pane fills its cells and no more, scrolled down and aside, over lines longer than it is
// wide, lines in colour, a tab, a line with another in it, and past the end of what there is.
// It draws what the viewport it is made on draws, but for a tab and a character of two cells
// at its edge, for which the viewport drew a row more than it has.
func TestThePaneFillsItsCells(t *testing.T) {
	plainly := []string{"one", "\x1b[1;31mtwo in red\x1b[m and then some more of it", "", "two\nin one", "ends\r\nso", "last"}
	onEach(t, func(t *testing.T, _ func(Model) Model, method ansi.Method) {
		measure.By(method)
		for name, lines := range map[string][]string{"plainly": plainly, "with wide ones": append([]string{"a\ttab"}, twoCounts...)} {
			for _, size := range [][2]int{{0, 3}, {3, 0}, {1, 1}, {7, 3}, {12, 20}, {60, 4}} {
				for down := range 9 {
					for _, aside := range []int{0, 1, 6, 30} {
						p := newPane()
						p.SetWidth(size[0])
						p.SetHeight(size[1])
						p.SetContentLines(slices.Clone(lines))
						p.SetYOffset(down)
						p.change(func(v *viewport.Model) { v.SetXOffset(aside) })
						says := fmt.Sprintf("%s, %d by %d, %d down and %d aside, the pane draws", name, size[0], size[1], down, aside)
						got := p.View()
						if name == "plainly" && got != p.held().View() {
							t.Errorf("%s\n%q\nand its viewport\n%q", says, got, p.held().View())
						}
						if got == "" && size[0]*size[1] == 0 {
							continue
						}
						if rows := strings.Split(got, "\n"); len(rows) != size[1] || slices.ContainsFunc(rows, func(row string) bool { return measure.Width(row) != size[0] || strings.Contains(row, "\t") }) {
							t.Errorf("%s\n%q", says, got)
						}
					}
				}
			}
		}
	})
}

// unclosedBox is where a frame on the screen is broken: a side that does not run from its upper
// corner to its lower one, or "" where every box is closed.
func unclosedBox(screen [][]string) string {
	for y, row := range screen {
		for x := range row {
			if row[x] != "╭" {
				continue
			}
			end := slices.Index(row[x:], "╮")
			if end < 0 {
				return fmt.Sprintf("the box at %d,%d has no upper corner on the right", x, y)
			}
			for down := y + 1; ; down++ {
				if down == len(screen) {
					return fmt.Sprintf("the box at %d,%d has no lower edge", x, y)
				}
				left, right := screen[down][x], screen[down][x+end]
				if left == "╰" && right == "╯" {
					break
				}
				if left != "│" || right != "│" {
					return fmt.Sprintf("line %d of the box at %d,%d is between %q and %q", down-y, x, y, left, right)
				}
			}
		}
	}
	return ""
}

// screensOfTwoCounts are the kinds of screen there are, each with the names in it.
func screensOfTwoCounts(t *testing.T, w, h int) map[string]Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	var pairs []view.Pair
	var caps []plugin.Capability
	var tiles []config.Tile
	for i, name := range twoCounts {
		pairs = append(pairs, view.Pair{Key: fmt.Sprintf("name %d", i), Value: name})
	}
	// What a plugin declares is held to 120 characters.
	declared := strings.Join(twoCounts[3:7], " ")
	prose := strings.Repeat(strings.Join(twoCounts, " and ")+" ", 3)
	answers := []view.View{callsOfTwoCounts(), view.KeyValue{Pairs: pairs}, view.Text{Body: prose},
		view.Sections{Items: []view.Section{{ID: "a", Title: twoCounts[1], View: callsOfTwoCounts()}, {ID: "b", Title: twoCounts[4], View: view.Text{Body: prose}}}}}
	for i, answer := range answers {
		id := fmt.Sprintf("two.t%d", i)
		caps = append(caps, plugin.Capability{ID: id, Summary: "says " + declared, Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Help: declared, Default: twoCounts[3]}},
			Run:    func(context.Context, plugin.Request) (view.View, error) { return answer, nil }})
		tiles = append(tiles, config.Tile{ID: id})
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "two", Summary: declared, Capabilities: caps}); err != nil {
		t.Fatal(err)
	}
	next, _ := New(reg, config.Dashboard{Tiles: tiles}, nil).Update(tea.WindowSizeMsg{Width: w, Height: h})
	dash := next.(Model)
	for _, on := range dash.tiles {
		if !on.search {
			v, _ := on.cap.Run(context.Background(), plugin.Request{})
			next, _ = dash.Update(tileMsg{asks: on.asks, v: v})
			dash = next.(Model)
		}
	}
	browse := dash
	browse.mode = modeBrowse
	screens := map[string]Model{"dashboard": dash, "catalogue": browse, "form": formOn(t, dash, "two.t0", map[string]any{"name": twoCounts[1]})}
	for i, answer := range answers {
		shown, _ := dash.Update(resultMsg{cap: mustCap(t, reg, fmt.Sprintf("two.t%d", i)), view: answer, asked: twoCounts[2]})
		screens[fmt.Sprintf("answer %d", i)] = shown.(Model)
	}
	failed, _ := dash.Update(resultMsg{cap: mustCap(t, reg, "two.t0"), err: &view.Error{Code: "two.failed", Message: prose, Hint: prose}})
	screens["refusal"] = failed.(Model)
	list := screens["answer 0"]
	screens["row opened"] = keysOn(t, list, "down", "down", "space")
	screens["wrapped"] = keysOn(t, list, "W")
	screens["help"] = keysOn(t, list, "?")
	return screens
}

// Every box on every screen is closed, with names in it that the two counts differ on.
func TestEveryBoxIsClosedOnBothTerminals(t *testing.T) {
	for _, w := range []int{60, 100, 160} {
		onEach(t, func(t *testing.T, told func(Model) Model, method ansi.Method) {
			for name, m := range screensOfTwoCounts(t, w, 40) {
				m = told(m)
				screen := onTerminal(m, method)
				if broken := unclosedBox(screen); broken != "" {
					t.Errorf("%s at %d: %s\n%s", name, m.width, broken, shownRows(screen))
				}
				for y, line := range strings.Split(m.View().Content, "\n") {
					if cells := method.StringWidth(strings.TrimRight(ansi.Strip(line), " ")); cells > m.width {
						t.Errorf("%s at %d: line %d is %d cells wide", name, m.width, y, cells)
					}
				}
			}
		})
	}
}

// A line that has room for all it says is not marked as cut. lipgloss fills the lines of a
// text in one style up to the longest of them, by its own count, and the blanks that were
// then past the edge of the frame were cut off with the mark that words are.
func TestBlanksAreCutWithoutAMark(t *testing.T) {
	onEach(t, func(t *testing.T, _ func(Model) Model, method ansi.Method) {
		measure.By(method)
		for _, name := range []string{twoCounts[1], twoCounts[3], twoCounts[4], twoCounts[6]} {
			body := theme.Subtle.Render("as wide as the whole frame\n" + name + "\nas wide as the whole frame and wider")
			rows := strings.Split(plain(panel(panelHead{Title: "t"}, body, len("as wide as the whole frame")+4, 0, false)), "\n")
			if strings.Contains(rows[1], "…") || strings.Contains(rows[2], "…") || !strings.Contains(rows[2], name) {
				t.Errorf("%q is framed as %q", name, rows[2])
			}
			if !strings.Contains(rows[3], "…") {
				t.Errorf("words are cut off with no mark: %q", rows[3])
			}
			for _, row := range rows {
				if got, want := measure.Width(row), measure.Width(rows[0]); got != want {
					t.Errorf("%q is %d cells wide, want %d", row, got, want)
				}
			}
		}
	})
}

// The frames are laid out by the count the renderer draws them by: the older one until the
// terminal says that it has the other, and that one from there on. Of the five answers there
// are, two say it knows of none.
func TestTheCountIsTheOneTheRendererGoesBy(t *testing.T) {
	for name, tc := range map[string]struct {
		msg  tea.ModeReportMsg
		want ansi.Method
	}{
		"it is off":            {tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset}, ansi.GraphemeWidth},
		"it is on":             {tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}, ansi.GraphemeWidth},
		"it is always on":      {tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModePermanentlySet}, ansi.GraphemeWidth},
		"it is never on":       {tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModePermanentlyReset}, ansi.WcWidth},
		"it is not known":      {tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeNotRecognized}, ansi.WcWidth},
		"another thing is off": {tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeReset}, ansi.WcWidth},
	} {
		t.Run(name, func(t *testing.T) {
			countsBy(t, ansi.WcWidth)
			sized(t, 80, 24).Update(tc.msg)
			if got := measure.Method(); got != tc.want {
				t.Errorf("the count is %v, want %v", got, tc.want)
			}
		})
	}
}

// Run begins with the count the renderer begins with, and leaves the process with the one it
// had: what is printed after the last frame is laid out as any command's answer.
func TestRunBeginsWithTheCountOfTheRenderer(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	nowhere, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	// A pipe that says nothing: a test's own input is the null device, which Linux has no way
	// to wait on, and a session that cannot wait for a key ends before its first frame.
	keys, unpressed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = keys, nowhere
	defer func() {
		os.Stdin, os.Stdout = stdin, stdout
		for _, f := range []*os.File{keys, unpressed, nowhere} {
			_ = f.Close()
		}
	}()

	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	seen := make(chan ansi.Method, 1)
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "two", Summary: "two", Capabilities: []plugin.Capability{{
		ID: "two.count", Summary: "says the count", Safety: plugin.Read, Idempotent: true,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			select {
			case seen <- measure.Method():
				stop()
			default:
			}
			return view.Text{Body: "ok"}, nil
		}}}}); err != nil {
		t.Fatal(err)
	}
	ended := Run(ctx, reg, config.Dashboard{Tiles: []config.Tile{{ID: "two.count"}}}, nil)
	select {
	case got := <-seen:
		if got != ansi.WcWidth {
			t.Errorf("a tile of the first frame is laid out by %v, and the renderer draws it by %v", got, ansi.WcWidth)
		}
	default:
		t.Fatalf("the session ended before a tile ran: %v", ended)
	}
	if got := measure.Method(); got != ansi.GraphemeWidth {
		t.Errorf("after the session the count is %v, want %v", got, ansi.GraphemeWidth)
	}
}
