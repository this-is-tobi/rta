package tui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A form is read before it is filled in: what it asks, what it already holds and
// what it cannot do without have to be on the screen at once, and a box drawn as
// four rows showed four boxes of ten on a terminal of twenty-four.

// rowsCap is a form of every kind of box, ten of them, each with a help line that
// wraps nowhere near its own row.
func rowsCap() plugin.Capability {
	return plugin.Capability{
		ID: "demo.rows", Summary: "do a thing", Safety: plugin.Write,
		Examples: []plugin.Example{{Title: "one record", Inputs: map[string]any{"target": "kv.get", "subject": "db-password"}}},
		Run:      func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
		Inputs: []plugin.Field{
			{Name: "target", Type: plugin.String, Required: true, Help: "the help of target"},
			{Name: "subject", Type: plugin.String, Help: "the help of subject"},
			{Name: "ttl", Type: plugin.Duration, Default: "15m", Help: "the help of ttl"},
			{Name: "max-uses", Type: plugin.Int, Help: "the help of max-uses"},
			{Name: "body", Type: plugin.Text, Help: "the help of body"},
			{Name: "format", Type: plugin.String, Options: []string{"table", "yaml", "json"}, Default: "yaml", Help: "the help of format"},
			{Name: "kinds", Type: plugin.StringSlice, Options: []string{"view", "index", "sequence"}, Help: "the help of kinds"},
			{Name: "dry", Type: plugin.Bool, Help: "the help of dry"},
			{Name: "token", Type: plugin.Secret, Help: "the help of token"},
			{Name: "note", Type: plugin.String, Help: "the help of note"},
		},
	}
}

// rowsForm is rowsCap's form on a window of w by h, the cursor on its first box.
func rowsForm(t *testing.T, w, h int) Model {
	t.Helper()
	noHistory(t)
	return sizedForm(t, rowsCap(), w, h)
}

// formLines is what the frame of the open form holds, one string a row, borders
// taken off.
func formLines(m Model) []string { return framed(plain(m.formView())) }

// framed is what a frame holds, one string a row, borders taken off.
func framed(view string) []string {
	var out []string
	for _, row := range strings.Split(view, "\n") {
		if inner, ok := strings.CutPrefix(row, "│"); ok {
			out = append(out, strings.TrimRight(strings.TrimSuffix(inner, "│"), " "))
		}
	}
	return out
}

// rowNamed is the row that begins with a box's name, and its place, or -1.
func rowNamed(rows []string, name string) (string, int) {
	begins := regexp.MustCompile(`^ *┃? *` + regexp.QuoteMeta(name) + `( \*)?( |$)`)
	for i, row := range rows {
		if begins.MatchString(row) {
			return row, i
		}
	}
	return "", -1
}

func TestAFormOfTenBoxesIsWholeOnATerminalOf24Rows(t *testing.T) {
	m := rowsForm(t, 80, 24)
	rows := formLines(m)
	last := -1
	column := -1
	for _, f := range rowsCap().Inputs {
		row, at := rowNamed(rows, f.Name)
		if at < 0 {
			t.Fatalf("%s is not on the screen:\n%s", f.Name, strings.Join(rows, "\n"))
		}
		if at <= last {
			t.Errorf("%s is on row %d, above the box declared before it", f.Name, at)
		}
		last = at
		lead := strings.IndexAny(row, ">▾")
		if column < 0 {
			column = lead
		}
		if lead < 0 || lipgloss.Width(row[:lead]) != column && f.Name != "target" {
			// The first row has the rail, a glyph of three bytes in one cell.
			if lead < 0 || lipgloss.Width(row[:lead]) != lipgloss.Width(rows[firstRowOf(t, rows)][:strings.IndexAny(rows[firstRowOf(t, rows)], ">▾")]) {
				t.Errorf("the answer of %s does not begin in the column the others do:\n%s", f.Name, strings.Join(rows, "\n"))
			}
		}
	}
}

// firstRow is the row of the first box.
func firstRowOf(t *testing.T, rows []string) int {
	t.Helper()
	_, at := rowNamed(rows, "target")
	if at < 0 {
		t.Fatalf("the first box is not on the screen:\n%s", strings.Join(rows, "\n"))
	}
	return at
}

func TestOnlyTheBoxWithTheCursorSaysWhatItIsFor(t *testing.T) {
	m := rowsForm(t, 80, 24)
	for _, on := range []string{"target", "subject", "ttl", "format"} {
		if !m.form.focusField(on) {
			t.Fatalf("premise: the cursor goes to %s", on)
		}
		rows := formLines(m)
		_, at := rowNamed(rows, on)
		for _, f := range rowsCap().Inputs {
			said := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, f.Help) })
			switch {
			case f.Name == on && said <= at:
				t.Errorf("on %s its help is not under it:\n%s", on, strings.Join(rows, "\n"))
			case f.Name != on && said >= 0:
				t.Errorf("on %s the form says what %s is for:\n%s", on, f.Name, strings.Join(rows, "\n"))
			}
		}
	}
}

// A form's rows stand still as the cursor goes down it, but for what the help
// under the cursor takes.
func TestTheRowsAboveTheCursorDoNotMove(t *testing.T) {
	m := rowsForm(t, 80, 40)
	_, first := rowNamed(formLines(m), "target")
	for _, on := range []string{"subject", "ttl", "max-uses", "body", "format"} {
		m.form.focusField(on)
		if _, at := rowNamed(formLines(m), "target"); at != first {
			t.Errorf("on %s the first box moved from row %d to %d", on, first, at)
		}
	}
}

// A flag in a help line or a refusal is one somebody types: broken after its dash it
// reads as two words.
func TestTheWordsUnderABoxBreakBetweenWords(t *testing.T) {
	noHistory(t)
	c := rowsCap()
	c.Inputs[0].Help = "which agent it is for, the name its server is started as (`rta mcp serve --as`), and `rta grant issue --max-uses 3`"
	for w := 50; w <= 100; w++ {
		m := sizedForm(t, c, w, 30)
		for _, flag := range []string{"--as", "--max-uses"} {
			if rows := formLines(m); !strings.Contains(strings.Join(rows, "\n"), flag) {
				t.Fatalf("%d columns: %s is cut:\n%s", w, flag, strings.Join(rows, "\n"))
			}
		}
	}
}

// A message takes a row of the bar for one key. A form that leaves the panel rows to
// spare gives one of those, and one that fills it gives the blank row over it.
func TestAMessageInTheBarMovesNoBoxOfAFormWithRowsToSpare(t *testing.T) {
	for _, h := range []int{14, 16, 17, 18, 24, 40} {
		m := rowsForm(t, 100, h)
		quiet := formLines(m)
		_, was := rowNamed(quiet, "target")
		spare := quiet[len(quiet)-1] == ""
		m.flash = strings.Repeat("a message as long as the bar ", 4)
		told := formLines(m)
		if len(told) != len(quiet)-1 {
			t.Fatalf("%d rows: the message took %d rows, want 1", h, len(quiet)-len(told))
		}
		_, is := rowNamed(told, "target")
		if (is == was) != spare || (!spare && is != was-1) {
			t.Errorf("%d rows, some to spare %v: the first box went from row %d to %d", h, spare, was, is)
		}
		if at := m.boxClicked(m.form.layout, m.banner+1+is); at != 0 {
			t.Errorf("%d rows: a click on the first box is for box %d", h, at)
		}
	}
}

func TestARequiredBoxIsMarkedAndTheMarkIsExplained(t *testing.T) {
	m := rowsForm(t, 80, 24)
	rows := formLines(m)
	if row, _ := rowNamed(rows, "target"); !strings.Contains(row, "target * ") {
		t.Errorf("the required box is not marked beside its name: %q", row)
	}
	if row, _ := rowNamed(rows, "note"); strings.Contains(row, "*") {
		t.Errorf("an optional box is marked: %q", row)
	}
	if frame := strings.Split(plain(m.formView()), "\n"); !slices.ContainsFunc(frame, func(r string) bool {
		return strings.HasPrefix(r, "╰") && strings.Contains(r, "* required")
	}) {
		t.Errorf("nothing under the form says what the mark means:\n%s", strings.Join(frame, "\n"))
	}
	if !strings.Contains(headOf(m), "write · 1 of 10") {
		t.Errorf("the title lost the class and the position: %q", headOf(m))
	}

	free := sizedForm(t, plugin.Capability{ID: "demo.free", Summary: "s", Safety: plugin.Write,
		Inputs: []plugin.Field{{Name: "a", Type: plugin.String}, {Name: "b", Type: plugin.String}},
		Run:    rowsCap().Run}, 80, 24)
	if frame := plain(free.formView()); strings.Contains(frame, "required") {
		t.Errorf("a form with nothing required explains a mark that is not there:\n%s", frame)
	}
}

// What an empty box stands for: the capability's own example of it, or what shape
// it takes. A box somebody emptied of its default says what the call takes then.
func TestAnEmptyBoxSaysItsExampleItsShapeOrItsDefault(t *testing.T) {
	m := rowsForm(t, 80, 24)
	rows := formLines(m)
	for name, want := range map[string]string{
		"subject": "> e.g. db-password", "max-uses": "> (whole number)", "token": "> (secret)", "body": "> (multi-line)",
	} {
		if row, _ := rowNamed(rows, name); !strings.HasSuffix(row, want) {
			t.Errorf("%s reads %q, want %q", name, row, want)
		}
	}
	if row, _ := rowNamed(rows, "note"); !strings.HasSuffix(row, ">") {
		t.Errorf("a box that takes any words says %q of itself", row)
	}
	m.form.focusField("ttl")
	m = pump(t, m, pressFor("backspace"))
	for range 3 {
		m = pump(t, m, pressFor("backspace"))
	}
	if row, _ := rowNamed(formLines(m), "ttl"); !strings.Contains(row, "(default 15m)") {
		t.Errorf("emptied, ttl reads %q, want its default", row)
	}
}

func TestAMultiLineBoxOpensAtTwoRowsAndGrowsWithWhatIsTyped(t *testing.T) {
	m := rowsForm(t, 80, 40)
	tall := func() int {
		rows := formLines(m)
		_, at := rowNamed(rows, "body")
		_, next := rowNamed(rows, "format")
		help := 0
		for _, r := range rows[at:next] {
			if strings.Contains(r, "the help of body") {
				help++
			}
		}
		return next - at - help
	}
	if got := tall(); got != 2 {
		t.Errorf("an empty body is %d rows, want 2", got)
	}
	m.form.focusField("body")
	if got := tall(); got != 2 {
		t.Errorf("an empty body with the cursor in it is %d rows, want 2", got)
	}
	for i := range 4 {
		m = typed(t, m, fmt.Sprintf("line %d", i))
		m = pump(t, m, pressFor("ctrl+j"))
	}
	if got := tall(); got != 5 {
		t.Errorf("a body of five lines is %d rows:\n%s", got, strings.Join(formLines(m), "\n"))
	}
	if rows := strings.Join(formLines(m), "\n"); !strings.Contains(rows, "line 0") || !strings.Contains(rows, "line 3") {
		t.Errorf("the body does not show all it holds:\n%s", rows)
	}
}

// A long text takes what the panel leaves and scrolls inside that, with the cursor
// on screen; left, it gives the rows back.
func TestAPasteTallerThanThePanelScrollsInsideItsBox(t *testing.T) {
	m := rowsForm(t, 80, 24)
	m.form.focusField("body")
	var lines []string
	for i := range 60 {
		lines = append(lines, fmt.Sprintf("line %02d of it", i))
	}
	m = pump(t, m, tea.PasteMsg{Content: strings.Join(lines, "\n")})
	rows := formLines(m)
	shown := 0
	for _, r := range rows {
		if strings.Contains(r, " of it") {
			shown++
		}
	}
	if shown < 9 || shown > 20 {
		t.Errorf("%d rows of the text are shown on a panel of 20:\n%s", shown, strings.Join(rows, "\n"))
	}
	if !strings.Contains(strings.Join(rows, "\n"), "line 59 of it") {
		t.Errorf("the end of the paste, where the cursor is, is out of sight:\n%s", strings.Join(rows, "\n"))
	}
	if got := *m.form.bindings["body"]; got != strings.Join(lines, "\n") {
		t.Errorf("the body holds %d lines, want the 60 pasted", strings.Count(got, "\n")+1)
	}
	m.form.focusField("note")
	rows = formLines(m)
	if joined := strings.Join(rows, "\n"); !strings.Contains(joined, "line 00 of it") || !strings.Contains(joined, "more lines") {
		t.Errorf("left, the body does not say how it begins and that it goes on:\n%s", joined)
	}
	if _, at := rowNamed(rows, "note"); at < 0 {
		t.Errorf("the box the cursor went to is not on screen:\n%s", strings.Join(rows, "\n"))
	}
}

// A choice is its answer on one row, and its list under the row while the cursor
// is on it: a select, a list that takes several and a yes or no alike.
func TestAChoiceOpensItsListUnderItsRowOnlyWithTheCursorOnIt(t *testing.T) {
	m := rowsForm(t, 80, 24)
	rows := formLines(m)
	for name, want := range map[string]string{"format": "▾ yaml (default)", "kinds": "▾ (none picked)", "dry": "▾ no"} {
		row, at := rowNamed(rows, name)
		if !strings.Contains(row, strings.TrimSuffix(want, " (default)")) {
			t.Errorf("%s reads %q, want %q", name, row, want)
		}
		if next := rows[at+1]; strings.TrimSpace(next) != "" && !regexp.MustCompile(`^ {2,4}[a-z]`).MatchString(next) {
			t.Errorf("%s has %q under it without the cursor", name, next)
		}
	}
	for name, options := range map[string][]string{
		"format": {"table", "yaml", "json"}, "kinds": {"view", "index", "sequence"}, "dry": {"yes", "no"},
	} {
		m := rowsForm(t, 80, 24)
		m.form.focusField(name)
		rows := formLines(m)
		row, at := rowNamed(rows, name)
		under := strings.Join(rows[at+1:min(at+5, len(rows))], "\n")
		for _, o := range options {
			if !strings.Contains(under, o) {
				t.Errorf("%s does not list %s under %q:\n%s", name, o, row, under)
			}
		}
	}
	m.form.focusField("kinds")
	m = pump(t, m, pressFor("space"))
	m = pump(t, m, pressFor("down"))
	m = pump(t, m, pressFor("space"))
	if row, _ := rowNamed(formLines(m), "kinds"); !strings.Contains(row, "▾ view, index") {
		t.Errorf("with two picked the row reads %q", row)
	}
}

// The filter of a list is typed where its answer stood, so it is seen.
func TestTheFilterOfAListIsOnItsRow(t *testing.T) {
	for _, name := range []string{"format", "kinds"} {
		m := rowsForm(t, 80, 24)
		m.form.focusField(name)
		m = pump(t, m, pressFor("/"))
		m = typed(t, m, "e")
		if row, _ := rowNamed(formLines(m), name); !strings.Contains(row, "/ e") && !strings.Contains(row, "/e") {
			t.Errorf("%s being narrowed reads %q:\n%s", name, row, strings.Join(formLines(m), "\n"))
		}
	}
}

// Two names that begin and end alike are two boxes, and a cut that made them one
// word would leave a person to guess which.
func TestALongNameIsCutInItsMiddleAndNeverIntoAnother(t *testing.T) {
	names := []string{"destination-primary-hostname", "destination-replica-hostname", "short"}
	c := rowsCap()
	c.Inputs, c.Examples = nil, nil
	for _, n := range names {
		c.Inputs = append(c.Inputs, plugin.Field{Name: n, Type: plugin.String, Help: "for " + n})
	}
	m := sizedForm(t, c, 60, 24)
	rows := formLines(m)
	var short []string
	for _, r := range rows {
		if before, _, ok := strings.Cut(r, " > "); ok || strings.HasSuffix(r, " >") {
			short = append(short, strings.TrimSpace(strings.Trim(strings.TrimSuffix(before, ">"), " ┃")))
		}
	}
	if len(short) != 3 || short[0] == short[1] {
		t.Fatalf("the names read %q", short)
	}
	for i := range 2 {
		if !strings.HasPrefix(short[i], "dest") || !strings.HasSuffix(short[i], "name") || !strings.Contains(short[i], "…") {
			t.Errorf("%s is cut to %q, want both its ends", names[i], short[i])
		}
	}
	if !strings.Contains(strings.Join(rows, "\n"), names[0]+" —") {
		t.Errorf("the box the cursor is in does not say its whole name:\n%s", strings.Join(rows, "\n"))
	}
}

// With no room beside the names for an answer, the names go above, as they were.
func TestANarrowFormPutsTheNameOverTheBox(t *testing.T) {
	m := rowsForm(t, 40, 24)
	rows := formLines(m)
	_, at := rowNamed(rows, "target")
	if at < 0 || strings.Contains(rows[at], ">") || !strings.Contains(rows[at+1], ">") {
		t.Errorf("the answer is not under its name:\n%s", strings.Join(rows, "\n"))
	}
	if beside := rowsForm(t, 60, 24); !strings.Contains(formLines(beside)[firstRowOf(t, formLines(beside))], ">") {
		t.Errorf("at sixty columns the answer is not beside its name:\n%s", strings.Join(formLines(beside), "\n"))
	}
}

// A form taller than its panel says how many boxes are out of it either way.
func TestAFormThatGoesOnSaysHowMuch(t *testing.T) {
	m := rowsForm(t, 80, 15)
	foot := func() string {
		rows := strings.Split(plain(m.formView()), "\n")
		return rows[slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "╰") })]
	}
	if f := foot(); !strings.Contains(f, "↓ ") || strings.Contains(f, "↑ ") {
		t.Errorf("at the top the border says %q", f)
	}
	m.form.focusField("note")
	if f := foot(); !strings.Contains(f, "↑ ") || strings.Contains(f, "↓ ") {
		t.Errorf("at the end the border says %q", f)
	}
	if _, at := rowNamed(formLines(m), "note"); at < 0 {
		t.Errorf("the last box is not on screen with the cursor in it:\n%s", strings.Join(formLines(m), "\n"))
	}
	if whole := rowsForm(t, 80, 40); strings.Contains(plain(whole.formView()), " more") {
		t.Errorf("a form that is whole says it goes on:\n%s", plain(whole.formView()))
	}
}

// borderUnder is what the border under the open form says at a width.
func borderUnder(m Model, width int) string {
	m.width = width
	m.fitForm()
	rows := strings.Split(plain(m.formView()), "\n")
	at := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "╰") })
	return strings.Trim(rows[at], "╰─╯ ")
}

// The border says as much as there is room for. How many boxes are out of sight is said
// by nothing else on the screen, and that a box has to be answered is said again by the
// form that is sent without it, so the mark's meaning goes first.
func TestTheBorderUnderAFormGivesUpTheMarkBeforeTheCount(t *testing.T) {
	m := rowsForm(t, 80, 14)
	m.form.focusField("format")
	says := map[string]string{}
	for w := 80; w >= 20; w-- {
		border := borderUnder(m, w)
		if lipgloss.Width(border) > w-lipgloss.Width("╰─  ─╯") {
			t.Errorf("%d columns: %q leaves no line between it and a corner", w, border)
		}
		switch count, marked := strings.CutSuffix(border, " · * required"); {
		case !strings.Contains(count, "more"):
			says["nothing"] += "."
			if border != "" || w > 26 {
				t.Errorf("%d columns: the border says %q", w, border)
			}
		case !strings.Contains(count, "↑ ") || !strings.Contains(count, "↓ "):
			t.Errorf("%d columns: %q says boxes are out of sight one way, and they are both ways", w, border)
		case !marked:
			says["the count"] += "."
			if strings.Contains(border, "*") || w >= 40 {
				t.Errorf("%d columns: %q has room for what the mark means", w, border)
			}
		default:
			says["both"] += "."
		}
	}
	if len(says) != 3 {
		t.Errorf("premise: from 80 columns to 20 the border says both, the count and nothing: %v", says)
	}
}

// A masked box says no more of its text left than it did with the cursor in it.
func TestAMaskedBoxLeftShowsOnlyMarks(t *testing.T) {
	m := rowsForm(t, 80, 24)
	m.form.focusField("token")
	secret := strings.Repeat("s3", 4)
	m = typed(t, m, secret)
	in, _ := rowNamed(formLines(m), "token")
	m.form.focusField("note")
	left, _ := rowNamed(formLines(m), "token")
	for state, row := range map[string]string{"in it": in, "left": left} {
		if strings.Contains(row, secret) || !strings.Contains(row, "> ********") {
			t.Errorf("%s, the masked box reads %q", state, row)
		}
	}
	if strings.Count(left, "*") > strings.Count(in, "*") {
		t.Errorf("left, the box says more of its length than before: %q, then %q", in, left)
	}
}

// Every size a terminal is used at, in colour and without: the frame is the
// window, no row is longer than it, and the box the cursor is in is on it, whole.
func TestAFormReadsAtEverySize(t *testing.T) {
	for _, w := range []int{60, 80, 120, 200} {
		for _, h := range []int{15, 24, 40} {
			for _, mono := range []bool{false, true} {
				t.Run(fmt.Sprintf("%dx%d mono=%v", w, h, mono), func(t *testing.T) {
					m := rowsForm(t, w, h)
					m.noColor = mono
					m.fitForm()
					for _, f := range rowsCap().Inputs {
						if !m.form.focusField(f.Name) {
							t.Fatalf("premise: the cursor goes to %s", f.Name)
						}
						frame := strings.Split(m.formView(), "\n")
						if len(frame) != h {
							t.Errorf("on %s the screen is %d rows", f.Name, len(frame))
						}
						for _, row := range frame {
							if lipgloss.Width(row) > w {
								t.Errorf("on %s a row is %d cells: %q", f.Name, lipgloss.Width(row), plain(row))
							}
						}
						rows := formLines(m)
						row, at := rowNamed(rows, f.Name)
						if at < 0 || !strings.Contains(row, "┃") || !strings.Contains(strings.Join(rows[at:], "\n"), f.Help) {
							t.Errorf("on %s the box is not whole on the screen:\n%s", f.Name, plain(strings.Join(frame, "\n")))
						}
					}
				})
			}
		}
	}
}

// The heading of a section is a row over its first box, and stays with it.
func TestASectionIsNamedOverItsFirstBox(t *testing.T) {
	m := New(fastFormRegistry(t, rowsCap()), config.Dashboard{}, nil)
	m.width, m.height, m.current, m.mode = 80, 15, rowsCap(), modeForm
	m.form = newCapForm(rowsCap(), rowsCap().Inputs, nil, true, nil, withSection("dry", "connection"))
	m.form.form = startedForm(m.form)
	m.fitForm()
	m.form.focusField("dry")
	rows := formLines(m)
	_, at := rowNamed(rows, "dry")
	if at < 1 || !strings.Contains(rows[at-1], "── connection ──") {
		t.Errorf("the section is not named over its first box:\n%s", strings.Join(rows, "\n"))
	}
}
