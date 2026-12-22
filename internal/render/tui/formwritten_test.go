package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// What a form shows of a value is the value, on its row, in words a person would type.

// ofFile is a value as a file is read: every list a []any, every number the reader's own.
func ofFile(vs ...any) []any { return vs }

// seededForm is a form of fields opened on values the environment filled in, the cursor
// on its first box.
func seededForm(t *testing.T, seed map[string]any, fields ...plugin.Field) Model {
	t.Helper()
	noHistory(t)
	c := rowsCap()
	c.Inputs, c.Examples = fields, nil
	// Of a plugin nothing has checked: what it declares is refused a line break in most
	// places, and the form does not lean on that.
	m := New(registry.New(), config.Dashboard{}, nil)
	m.width, m.height, m.current, m.mode = 100, 30, c, modeForm
	m.form = newCapForm(c, c.Inputs, seed, true, nil)
	m.form.derived = map[string]bool{}
	for name := range seed {
		m.form.derived[name] = true
	}
	m.form.form = startedForm(m.form)
	m.fitForm()
	return m
}

// leftEmpty is m with nothing left in the named box or list.
func leftEmpty(m Model, name string) Model {
	if picked, ok := m.form.slices[name]; ok {
		*picked = nil
		return m
	}
	m.form.syncs[name].Set("")
	return m
}

// rowsAreRows fails the test for a frame that is not the terminal's, row for row: one too
// many or too wide, or a character in it that a terminal obeys.
func rowsAreRows(t *testing.T, what string, m Model) {
	t.Helper()
	frame := strings.Split(m.formView(), "\n")
	if len(frame) != m.height {
		t.Errorf("%s: %d rows on a terminal of %d", what, len(frame), m.height)
	}
	for i, row := range frame {
		text := plain(row)
		if strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			t.Errorf("%s: row %d holds what a terminal obeys: %q", what, i, text)
		}
		if w := lipgloss.Width(row); w > m.width {
			t.Errorf("%s: row %d is %d cells of %d: %q", what, i, w, m.width, text)
		}
	}
	for _, f := range m.form.fields {
		if _, at := rowNamed(formLines(m), f.Name); at < 0 {
			t.Errorf("%s: %s has no row:\n%s", what, f.Name, strings.Join(formLines(m), "\n"))
		}
	}
}

func TestAValueIsShownAsItIsWritten(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  string
	}{
		{ofFile("a", "b"), "a, b"},
		{[]string{"a", "b"}, "a, b"},
		{ofFile("a, b", "c"), `"a, b", c`},
		{ofFile(1, true, 2.5, nil), "1, true, 2.5, null"},
		{ofFile(ofFile("a", "b"), "c"), `"[a, b]", c`},
		{map[string]any{"b": ofFile(1, 2), "a": "x"}, "{a: x, b: [1, 2]}"},
		{float64(1000000), "1000000"},
		{float64(0.25), "0.25"},
		{uint64(6432), "6432"},
		{true, "true"},
		{nil, ""},
		{"plain", "plain"},
	} {
		if got := seedString(shown(tc.value)); got != tc.want {
			t.Errorf("%#v is shown as %q, want %q", tc.value, got, tc.want)
		}
	}
}

// No value of a form reaches the terminal but as text, whatever type a file gave it and
// wherever the form says it: in the box, on the row of a list, in what an emptied box
// falls back to, in an example.
func TestNoValueOfAFormIsObeyedByTheTerminal(t *testing.T) {
	esc := string(rune(0x1b))
	raw := "x" + esc + "]0;owned" + string(rune(7)) + esc + "[31m"
	fields := []plugin.Field{
		{Name: "first", Type: plugin.String},
		{Name: "names", Type: plugin.StringSlice},
		{Name: "kinds", Type: plugin.StringSlice, Options: []string{"table", "view", raw}},
		{Name: "mode", Type: plugin.String, Options: []string{"table", "view", raw}},
		{Name: "text", Type: plugin.String},
		{Name: "body", Type: plugin.Text},
	}
	for what, v := range map[string]any{
		"text": raw, "a list": []string{"table", raw}, "a file's list": ofFile("table", raw),
		"a list in a list": ofFile(ofFile(raw)), "a map": map[string]any{raw: raw}, "a map in a list": ofFile(map[string]any{"k": raw}),
	} {
		seed := map[string]any{}
		for _, f := range fields[1:] {
			seed[f.Name] = v
		}
		m := seededForm(t, seed, fields...)
		rowsAreRows(t, what, m)
		for _, list := range []string{"kinds", "mode"} {
			m.form.focusField(list)
			rowsAreRows(t, what+", with "+list+" open", m)
		}
		m.form.focusField("first")
		for _, f := range fields[1:] {
			if f.Name != "mode" {
				m = leftEmpty(m, f.Name)
			}
		}
		rowsAreRows(t, what+", emptied", m)
		if row, _ := rowNamed(formLines(m), "names"); !strings.Contains(row, "(default ") || !strings.Contains(row, "x") {
			t.Errorf("%s: the emptied box does not say what it falls back to: %q", what, row)
		}

		m.current.Examples = []plugin.Example{{Title: "one", Inputs: map[string]any{"first": v}}}
		m.form.cap = m.current
		rowsAreRows(t, what+", in an example", m)
	}
}

// A list the file gives is a list in its box: the text reads back as it, an untouched box
// is the file's to answer, and an emptied one says what it falls back to as it was read.
func TestAListOfAFileIsAListInItsBox(t *testing.T) {
	fields := []plugin.Field{
		{Name: "first", Type: plugin.String},
		{Name: "names", Type: plugin.StringSlice},
		{Name: "kinds", Type: plugin.StringSlice, Options: []string{"table", "view", "index"}},
	}
	m := seededForm(t, map[string]any{"names": ofFile("a", "b"), "kinds": ofFile("view", "table", "view", "")}, fields...)
	if got := boxText(m, "names"); got != "a, b" {
		t.Errorf("the box holds %q, want a, b", got)
	}
	if got := m.form.values(); len(got) != 0 {
		t.Errorf("a form nobody touched answers %v, want it left to the file", got)
	}
	m.form.syncs["names"].Set("a, b, c")
	if got := m.form.values()["names"]; !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("added to, the box answers %#v", got)
	}
	m = leftEmpty(leftEmpty(m, "names"), "kinds")
	for name, want := range map[string]string{"names": "a, b", "kinds": "view, table"} {
		if row, _ := rowNamed(formLines(m), name); !strings.Contains(row, want) || strings.Contains(row, "[") {
			t.Errorf("the emptied %s reads %q, want %q in it", name, row, want)
		}
	}
}

// A record's list that has to be cleaned to be shown is still the record's, not its
// spelling on the screen.
func TestAnUntouchedListOfAFileKeepsWhatItHeld(t *testing.T) {
	held := "x" + string(rune(0x202e)) + "y"
	for _, options := range [][]string{nil, {"table", "view"}} {
		m := seededForm(t, map[string]any{"names": ofFile("view", held)},
			plugin.Field{Name: "names", Type: plugin.StringSlice, Options: options})
		m.form.derived = nil
		got, _ := m.form.values()["names"].([]string)
		if !slices.Contains(got, held) {
			t.Errorf("options %v: the list came back as %q", options, got)
		}
	}
}

// One box is one row, whatever is in it: a default of three lines under a cursor gone
// elsewhere, an option with a line break, an example, a name on the credit of a row.
func TestABoxIsOneRowWhateverItHolds(t *testing.T) {
	const lines = "line one\nline two\tand a tab\r\nline three"
	fields := []plugin.Field{
		{Name: "first", Type: plugin.String},
		{Name: "text", Type: plugin.String, Default: lines},
		{Name: "body", Type: plugin.Text, Default: lines},
		{Name: "mode", Type: plugin.String, Options: []string{"dry", "so\nft"}, Default: "so\nft"},
		{Name: "kinds", Type: plugin.StringSlice, Options: []string{"vi\tew", "in\ndex"}, Default: []string{"in\ndex", "vi\tew"}},
		{Name: "last", Type: plugin.String},
	}
	m := seededForm(t, nil, fields...)
	one := func(what string, m Model) {
		t.Helper()
		rowsAreRows(t, what, m)
		at := make([]int, len(fields))
		for i, f := range fields {
			_, at[i] = rowNamed(formLines(m), f.Name)
		}
		for i := 1; i < len(at)-1; i++ {
			rows := at[i+1] - at[i]
			if want := map[bool]int{true: rows, false: 1}[fields[i].Type == plugin.Text]; rows != want {
				t.Errorf("%s: %s takes %d rows:\n%s", what, fields[i].Name, rows, strings.Join(formLines(m), "\n"))
			}
		}
	}
	one("held", m)
	for _, name := range []string{"text", "body", "kinds"} {
		m = leftEmpty(m, name)
	}
	one("emptied", m)

	m = seededForm(t, nil, fields...)
	m.current.Examples = []plugin.Example{{Title: "one", Inputs: map[string]any{"last": lines, "first": lines}}}
	m.form.cap = m.current
	one("with an example", m)

	// The first frame, drawn before a message has come to the boxes, which put what they
	// hold on one line themselves then.
	m = seededForm(t, nil, fields...)
	m.form = newCapForm(m.current, fields, nil, true, nil)
	m.fitForm()
	one("before anything has come to it", m)
}

// Tabs in a text are the columns the text area gives them from the first frame on: the
// text area writes them as spaces once a message has come to it, and a row that broke
// elsewhere before that would move those under it.
func TestATabInATextIsDrawnTheSameOnTheFirstFrameAndAfter(t *testing.T) {
	fields := []plugin.Field{{Name: "first", Type: plugin.String}, {Name: "body", Type: plugin.Text}, {Name: "last", Type: plugin.String}}
	seed := map[string]any{"body": "func main() {\n\tx := 1\n\t" + strings.Repeat("word ", 15) + "ending"}
	m := seededForm(t, seed, fields...)
	m.form = newCapForm(m.current, fields, seed, true, nil)
	m.fitForm()
	text := func() []string {
		rows := formLines(m)
		rowsAreRows(t, "a tab in a text", m)
		_, from := rowNamed(rows, "body")
		_, to := rowNamed(rows, "last")
		return rows[from:to]
	}
	first := text()
	m.form.form = startedForm(m.form)
	m.form.focusField("body")
	m.form.focusField("last")
	if after := text(); !slices.Equal(first, after) {
		t.Errorf("on the first frame:\n%s\nand after:\n%s", strings.Join(first, "\n"), strings.Join(after, "\n"))
	}
	if !strings.HasSuffix(first[1], "      x := 1") {
		t.Errorf("a tab is four columns, as in the text area:\n%s", strings.Join(first, "\n"))
	}
}
