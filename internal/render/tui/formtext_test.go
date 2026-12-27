package tui

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// textForm is a form whose second box is a text that holds body, as a record being edited
// has it: given, and not a default.
func textForm(t *testing.T, body any) Model {
	t.Helper()
	seed := map[string]any{"title": "a"}
	if body != nil {
		seed["body"] = body
	}
	m := seededForm(t, seed, plugin.Field{Name: "title", Type: plugin.String}, plugin.Field{Name: "body", Type: plugin.Text})
	m.form.derived = nil
	return m
}

// inBody is m after msgs came to it with the cursor in the text.
func inBody(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	m.form.focusField("body")
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func bodyOf(m Model) any { return m.form.values()["body"] }

// The title of a note was changed, and the Makefile in its body was saved with spaces for
// its tabs, which make refuses.
func TestATextNobodyTypedInIsTheOneThatWasThere(t *testing.T) {
	for name, body := range map[string]string{
		"tabs":                         "all:\n\tgo build\n\tgo test",
		"a line end at the end":        "all:\n\tgo build\n",
		"the first line indented":      "\tgo build\ndone",
		"tabs between words":           "id\tname\n1\tada\n",
		"a tab beside spaces":          "    \t    x",
		"nothing but words and spaces": "a b\n\n  c",
	} {
		t.Run(name, func(t *testing.T) {
			m := textForm(t, body)
			if got := bodyOf(m); got != body {
				t.Errorf("opened: %q, want %q", got, body)
			}
			m = inBody(t, m, nil, tea.KeyPressMsg{Code: tea.KeyUp}, tea.KeyPressMsg{Code: tea.KeyRight})
			m.form.focusField("title")
			if got := bodyOf(m); got != body {
				t.Errorf("walked through: %q, want %q", got, body)
			}
		})
	}
}

// Each of them takes one place in the text, and the rest is as it was.
func TestAnEditChangesOnlyWhereItIsMade(t *testing.T) {
	const body = "all:\n\tgo build\n\tgo test"
	key := func(code rune) tea.Msg { return tea.KeyPressMsg{Code: code} }
	typed := func(r rune) tea.Msg { return tea.KeyPressMsg{Code: r, Text: string(r)} }
	repeat := func(msg tea.Msg, times int) (out []tea.Msg) {
		for range times {
			out = append(out, msg)
		}
		return out
	}
	for name, tc := range map[string]struct {
		msgs []tea.Msg
		want string
	}{
		"at the end":        {[]tea.Msg{typed('s')}, body + "s"},
		"a character less":  {[]tea.Msg{key(tea.KeyBackspace)}, body[:len(body)-1]},
		"behind the tab":    {append(repeat(key(tea.KeyLeft), len("go test")), typed('@')), "all:\n\tgo build\n\t@go test"},
		"in front of it":    {[]tea.Msg{key(tea.KeyHome), typed('x')}, "all:\n\tgo build\nx\tgo test"},
		"a column of it":    {append(repeat(key(tea.KeyLeft), len("go test")), key(tea.KeyBackspace)), "all:\n\tgo build\n   go test"},
		"in the middle":     {append(repeat(key(tea.KeyLeft), len("go test")+2), typed('x')), "all:\n\tgo build\n  x  go test"},
		"the first line":    {[]tea.Msg{key(tea.KeyUp), key(tea.KeyUp), key(tea.KeyHome), typed('x')}, "x" + body},
		"to the line above": {append(repeat(key(tea.KeyLeft), len("go test")+4), key(tea.KeyBackspace)), "all:\n\tgo build\tgo test"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := bodyOf(inBody(t, textForm(t, body), tc.msgs...)); got != tc.want {
				t.Errorf("the text is %q, want %q", got, tc.want)
			}
		})
	}
}

// The space around a text is nobody's answer, and how far in its first line begins is part of it.
func TestATextIsSentWithoutTheEmptyLinesAroundIt(t *testing.T) {
	for typed, want := range map[string]any{
		"\n \n\tgo build\n\tdone \n\n": "\tgo build\n\tdone", "  x": "  x", "x\n": "x", " \n\t\n": nil,
	} {
		if got := bodyOf(inBody(t, textForm(t, nil), tea.PasteMsg{Content: typed})); got != want {
			t.Errorf("%q is sent as %q, want %q", typed, got, want)
		}
	}
}

// A table copied from a sheet is told into columns by its tabs.
func TestAPasteKeepsItsTabs(t *testing.T) {
	paste := func(text string) tea.Msg { return tea.PasteMsg{Content: text} }
	left := tea.KeyPressMsg{Code: tea.KeyLeft}
	for name, tc := range map[string]struct {
		body any
		msgs []tea.Msg
		want string
	}{
		"in an empty box":         {nil, []tea.Msg{paste("id\tname\n1\tada")}, "id\tname\n1\tada"},
		"after a tab":             {"a\tb\t", []tea.Msg{paste("\tc")}, "a\tb\t\tc"},
		"between two":             {"\t\t.", []tea.Msg{left, left, left, left, left, paste("\tx\t")}, "\t\tx\t\t."},
		"in the columns of one":   {"\tb", []tea.Msg{left, left, left, paste("x\ty")}, "  x\ty  b"},
		"spaces beside a tab":     {"\tb", []tea.Msg{left, paste("    ")}, "\t    b"},
		"twice":                   {nil, []tea.Msg{paste("a\tb"), paste("\tc")}, "a\tb\tc"},
		"lines of another system": {nil, []tea.Msg{paste("a\tb\r\nc\td\re")}, "a\tb\nc\td\ne"},
		"then typed on":           {nil, []tea.Msg{paste("a\tb"), tea.KeyPressMsg{Code: 'c', Text: "c"}}, "a\tbc"},
		"what is not shown":       {nil, []tea.Msg{paste("a\t\x1bb\x00c")}, "a\tbc"},
		"then its width in spaces": {nil, []tea.Msg{paste("\t"), tea.KeyPressMsg{Code: tea.KeyExtended, Text: areaTab}, paste("x")},
			"\t" + areaTab + "x"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := bodyOf(inBody(t, textForm(t, tc.body), tc.msgs...)); got != tc.want {
				t.Errorf("the text is %q, want %q", got, tc.want)
			}
		})
	}
}

// A file with the line ends of another system had an empty line after each of its own.
func TestATextWithTheLineEndsOfAnotherSystemHasAsManyLines(t *testing.T) {
	const text = "one\r\n\ttwo\r\n\r\nthree"
	m := inBody(t, textForm(t, text), nil)
	if got := bodyOf(m); got != text {
		t.Errorf("a text nobody typed in is %q, want %q", got, text)
	}
	m = inBody(t, m, tea.KeyPressMsg{Code: 's', Text: "s"})
	if got, want := bodyOf(m), "one\n\ttwo\n\nthrees"; got != want {
		t.Errorf("the text is %q, want %q", got, want)
	}
}

// areaHolds is what the text area of the named box holds, by what it writes over an answer
// that is not read as an edit.
func areaHolds(m Model, name string) string {
	typed, held := m.form.syncs[name], ""
	value, mirror := typed.value, typed.mirror
	typed.tabbed, typed.mirror = false, &held
	i := slices.IndexFunc(m.form.fields, func(f plugin.Field) bool { return f.Name == name })
	bare(m.form.widgets[i]).Update(nil)
	typed.tabbed, typed.value, typed.mirror = true, value, mirror
	return held
}

// Whatever was typed, deleted and pasted, wherever: the text that is sent is the one on the
// screen, but for its tabs.
func TestATextIsTheOneOnTheScreenWhateverIsDoneToIt(t *testing.T) {
	const alphabet = "a \t\n"
	random := rand.New(rand.NewPCG(1, 2))
	some := func(most int) string {
		var b strings.Builder
		for range random.IntN(most + 1) {
			b.WriteByte(alphabet[random.IntN(len(alphabet))])
		}
		return b.String()
	}
	keys := []tea.KeyPressMsg{
		{Code: tea.KeyLeft}, {Code: tea.KeyRight}, {Code: tea.KeyUp}, {Code: tea.KeyDown}, {Code: tea.KeyHome},
		{Code: tea.KeyBackspace}, {Code: tea.KeyDelete}, {Code: 'x', Text: "x"}, {Code: tea.KeySpace, Text: " "},
		{Code: 'j', Mod: tea.ModCtrl}, {Code: 'k', Mod: tea.ModCtrl}, {Code: 'w', Mod: tea.ModCtrl},
	}
	for range 60 {
		m := inBody(t, textForm(t, "x"+some(12)))
		for range 25 {
			before := *m.form.bindings["body"]
			var msg tea.Msg = keys[random.IntN(len(keys))]
			if random.IntN(4) == 0 {
				msg = tea.PasteMsg{Content: some(6)}
			}
			m = inBody(t, m, msg)
			text := *m.form.bindings["body"]
			if held := areaHolds(m, "body"); asInArea(text) != held {
				t.Fatalf("%#v on %q: the text is %q, and the area holds %q", msg, before, text, held)
			}
		}
	}
}

// The area reads the clipboard itself for this key, and what it answers with holds spaces.
func TestTheKeyThatPastesKeepsTheTabs(t *testing.T) {
	was := fromClipboard
	t.Cleanup(func() { fromClipboard = was })
	key := tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}

	fromClipboard = func() (string, error) { return "id\tname\r\n1\tada", nil }
	m := pump(t, inBody(t, textForm(t, nil)), key)
	if got, want := bodyOf(m), "id\tname\n1\tada"; got != want {
		t.Errorf("the text is %q, want %q", got, want)
	}

	fromClipboard = func() (string, error) { return "", errors.New("no clipboard program") }
	m = pump(t, m, key)
	if got, want := bodyOf(m), "id\tname\n1\tada"; got != want {
		t.Errorf("after a clipboard that was not read: %q, want %q", got, want)
	}
	if !strings.Contains(m.flashBad, "no clipboard program") {
		t.Errorf("the footer says %q, and not why nothing was pasted", m.flashBad)
	}
}

// The area takes no line past its last and says nothing, so a long note lost its end to a
// change of its title.
func TestATextLongerThanABoxKeepsItsEnd(t *testing.T) {
	const past = "\n\tpast\nthe end\n"
	held := strings.Repeat("\tx\n", areaLines-1) + "last"
	m := inBody(t, textForm(t, held+past), nil)
	if got := bodyOf(m); got != held+past {
		t.Errorf("opened, the text has %d bytes, want %d", len(got.(string)), len(held+past))
	}
	m = inBody(t, m, tea.KeyPressMsg{Code: 's', Text: "s"}, tea.KeyPressMsg{Code: 't', Text: "t"})
	if got, want := bodyOf(m), held+"st"+strings.TrimRight(past, "\n"); got != want {
		t.Errorf("the text ends in %q, want %q", got.(string)[len(held)-4:], want[len(held)-4:])
	}
}

func TestAPasteABoxHasNoRoomForIsRefused(t *testing.T) {
	m := pump(t, inBody(t, textForm(t, "a\nb")), tea.PasteMsg{Content: strings.Repeat("x\n", areaLines-1)})
	if got := bodyOf(m); got != "a\nb" {
		t.Errorf("the text has %d lines, want the two it had", strings.Count(got.(string), "\n")+1)
	}
	if !strings.Contains(m.flashBad, "nothing was pasted") {
		t.Errorf("the footer says %q, and not that nothing was pasted", m.flashBad)
	}
	m = pump(t, m, tea.PasteMsg{Content: strings.Repeat("x\n", areaLines-2)})
	if got, want := strings.Count(*m.form.bindings["body"], "\n")+1, areaLines; got != want {
		t.Errorf("the text has %d lines, want %d", got, want)
	}
}
