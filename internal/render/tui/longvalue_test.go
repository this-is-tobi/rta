package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// longValues are longer than any box of a form is, and no two parts of one read the same.
func longValues() map[string]string {
	var word, words, wide, marks strings.Builder
	for i := range 90 {
		fmt.Fprintf(&word, "%03d", i)
		fmt.Fprintf(&words, "w%03d ", i)
		wide.WriteRune(rune(0x4e00 + i))
		wide.WriteRune(rune(0x5e00 + i))
		// Two cells on a terminal that draws a character and its marks as one, and one to
		// the widget, which counts a character at a time.
		fmt.Fprintf(&marks, "%03d\u26a0\ufe0f", i)
	}
	return map[string]string{
		"one word": word.String(), "words": strings.TrimSpace(words.String()),
		"of two cells": wide.String(), "marks": marks.String(), "one mark": word.String()[:200] + "\u26a0\ufe0f" + word.String()[200:],
	}
}

// boxesOn is the form of one capability that asks for fields, opened on values at w columns.
func boxesOn(t testing.TB, w int, fields []plugin.Field, values map[string]any) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "long", Summary: "long", Capabilities: []plugin.Capability{{
		ID: "long.ask", Summary: "asks", Safety: plugin.Read, Idempotent: true, Inputs: fields,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	m := resizedTo(New(reg, config.Dashboard{}, nil), w)
	m.current, _ = reg.Capability("long.ask")
	opened, _ := m.startForm(m.current, values)
	return opened.(Model)
}

func resizedTo(m Model, w int) Model {
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
	return next.(Model)
}

// typedIn is what the box the cursor is in shows of its value.
func typedIn(t *testing.T, m Model) string {
	t.Helper()
	for _, line := range screenLines(m) {
		if _, text, is := strings.Cut(line, "> "); is {
			return strings.TrimRight(strings.TrimSuffix(strings.TrimRight(text, " "), "│"), " ")
		}
	}
	t.Fatalf("no box on\n%s", plain(m.View().Content))
	return ""
}

// drawnCursor is the character the cursor is drawn on, on a terminal that counts by method,
// and what stands in front of it in its row.
func drawnCursor(m Model, method ansi.Method) (on, before string) {
	buf := uv.NewScreenBuffer(m.width, m.height)
	buf.Method = method
	uv.NewStyledString(m.View().Content).Draw(buf, buf.Bounds())
	for y := range m.height {
		var row strings.Builder
		for x := range m.width {
			c := buf.CellAt(x, y)
			if c != nil && c.Style.Attrs&uv.AttrReverse != 0 {
				return c.Content, row.String()
			}
			if c != nil {
				row.WriteString(c.Content)
			}
		}
	}
	return "", ""
}

// fullBox is whether the box shows about as much of a value longer than it as it has room
// for. Of one with marks it can be less by some of them, at the end the cursor is not at.
func fullBox(m Model, shown string) bool {
	room := m.form.layout.columns().input - leadWidth - 1
	return measure.Width(shown) >= room*4/5
}

var longBox = []plugin.Field{{Name: "name", Type: plugin.String, Help: "a name"}}

// A value longer than its box is shown to its end, where the cursor is: as the form opens,
// before any key or message, and at every width the window is given after that.
func TestAValueLongerThanItsBoxIsShownToItsEnd(t *testing.T) {
	widths := []int{50, 80, 130}
	onEach(t, func(t *testing.T, told func(Model) Model, method ansi.Method) {
		for kind, value := range longValues() {
			end := string([]rune(value)[len([]rune(value))-10:])
			for _, opened := range widths {
				m := told(boxesOn(t, opened, longBox, map[string]any{"name": value}))
				for _, w := range slices.Concat([]int{opened}, widths) {
					m = resizedTo(m, w)
					if shown := typedIn(t, m); !strings.HasSuffix(shown, end) || !fullBox(m, shown) {
						t.Errorf("%s, opened at %d and now %d wide, shows %q, want the box full and the value's end %q",
							kind, opened, w, shown, end)
					}
					if on, before := drawnCursor(m, method); on != " " || !strings.HasSuffix(before, end) {
						t.Errorf("%s at %d: the cursor is on %q after %q, want it after the value's end", kind, w, on, before)
					}
					for _, row := range strings.Split(m.form.form.View(), "\n") {
						if measure.Width(row) > formWidth(w) {
							t.Errorf("%s at %d: a row of the form is %d cells of %d", kind, w, measure.Width(row), formWidth(w))
						}
					}
				}
			}
		}
	})
}

// Of a value about as long as its box the end is in sight, and the cursor after it: whichever
// of the two counts says that it fits, and to the cell.
func TestAValueAboutAsLongAsItsBoxHasRoomForItsCursor(t *testing.T) {
	onEach(t, func(t *testing.T, told func(Model) Model, method ansi.Method) {
		for _, part := range []string{"", "\u26a0\ufe0f", "\u0e01\u0e33", "\U0001f468\u200d\U0001f469\u200d\U0001f467"} {
			for n := range 50 {
				var letters strings.Builder
				for i := range n {
					fmt.Fprintf(&letters, "%c", 'a'+i%26)
				}
				value := strings.Repeat(part, 4) + letters.String() + part + "end"
				m := told(boxesOn(t, 60, longBox, map[string]any{"name": value}))
				if on, before := drawnCursor(m, method); on != " " || !strings.HasSuffix(before, part+"end") {
					t.Errorf("%q: the cursor is on %q after %q, want it after the value's end", value, on, before)
				}
			}
		}
	})
}

// A window that changes size leaves the cursor where it was in the value, with what stands
// on both sides of it in sight.
func TestAValueLongerThanItsBoxStaysAroundItsCursor(t *testing.T) {
	onEach(t, func(t *testing.T, told func(Model) Model, method ansi.Method) {
		for kind, value := range longValues() {
			runes := []rune(value)
			m := told(boxesOn(t, 80, longBox, map[string]any{"name": value}))
			m = keysOn(t, m, "home")
			stands := 0
			for _, at := range []int{0, 1, 5, 40, len(runes) / 2, len(runes) - 5} {
				for ; stands < at; stands++ {
					m = press(t, m, "right")
				}
				for _, to := range []int{50, 130} {
					m = resizedTo(m, to)
					shown, around := typedIn(t, m), string(runes[max(at-4, 0):at+4])
					if !strings.Contains(shown, around) || !fullBox(m, shown) {
						t.Errorf("%s, the cursor at %d and the window %d wide: %q, want the box full and %q around the cursor",
							kind, at, to, shown, around)
					}
				}
				if on, _ := drawnCursor(m, method); on == "" || !strings.HasPrefix(string(runes[at:]), on) && on != "\ufe0f" {
					t.Errorf("%s, the cursor at %d is drawn on %q", kind, at, on)
				}
				// The cursor moves over a text that stands still.
				if still := typedIn(t, m); at > 0 {
					if m = press(t, m, "left"); typedIn(t, m) != still {
						t.Errorf("%s, the cursor from %d to the left: %q became %q", kind, at, still, typedIn(t, m))
					}
					m = press(t, m, "right")
				}
				m = press(t, m, "Z")
				if got, want := *m.form.bindings["name"], string(runes[:at])+"Z"+string(runes[at:]); got != want {
					t.Errorf("%s, a letter typed at %d after the window changed went to %d", kind, at, strings.Index(got, "Z"))
				}
				m = resizedTo(press(t, m, "backspace"), 80)
			}
		}
	})
}

// A value is what it was after any number of changes of the window, and the cursor where it
// was, whatever the value holds: what a line cannot hold goes from it with the first key.
func TestAChangeOfTheWindowIsNoEdit(t *testing.T) {
	for _, value := range []string{
		"", " ", "short", strings.Repeat(" ", 200), strings.Repeat("a\tb\nc", 40), strings.Repeat("\xff\u0301", 90),
		strings.Repeat("\U0001f468\u200d\U0001f469\u200d\U0001f467", 30), strings.Repeat("\u0e01\u0e33", 60),
	} {
		for _, back := range []int{0, 3, 45, 90} {
			edited := func(resized bool) string {
				m := boxesOn(t, 80, longBox, map[string]any{"name": value})
				for range back {
					m = press(t, m, "left")
				}
				if resized {
					for _, w := range []int{24, 130, 50} {
						m = resizedTo(m, w)
						if got := *m.form.bindings["name"]; back == 0 && got != strings.ToValidUTF8(value, "\ufffd") {
							t.Errorf("%.20q at %d is %.20q with no key pressed", value, w, got)
						}
						_ = m.View()
					}
				}
				return *press(t, m, "Z").form.bindings["name"]
			}
			if got, want := edited(true), edited(false); got != want {
				t.Errorf("%.20q, %d back: a letter typed after the window changed made it %q, want %q", value, back, got, want)
			}
		}
	}
}

// The text moves by a letter as the cursor walks out of the part shown, either way.
func TestALongValueMovesByALetterUnderItsCursor(t *testing.T) {
	value := longValues()["one word"]
	m := boxesOn(t, 80, longBox, map[string]any{"name": value})
	for _, key := range []string{"left", "right"} {
		for range len(value) {
			was := strings.Index(value, typedIn(t, m))
			m = press(t, m, key)
			if now := strings.Index(value, typedIn(t, m)); was < 0 || now < was-1 || now > was+1 {
				t.Fatalf("%s took the text from letter %d of the value to letter %d", key, was, now)
			}
		}
	}
}

// A value that no longer needs all of the room it had is shown from its beginning again.
func TestAValueThatFitsAWiderBoxIsShownWhole(t *testing.T) {
	value := longValues()["one word"][:60]
	m := resizedTo(boxesOn(t, 50, longBox, map[string]any{"name": value}), 130)
	if shown := typedIn(t, m); shown != value {
		t.Errorf("the box shows %q of %q", shown, value)
	}
}

// A box shows the part of its value that its cursor is in as the cursor of the form comes to
// it, in a window that has changed since it was last there.
func TestAValueLongerThanItsBoxIsShownAsTheCursorComesToIt(t *testing.T) {
	value := longValues()["one word"]
	for _, back := range []int{0, 100} {
		for _, to := range []int{50, 130} {
			m := boxesOn(t, 80, []plugin.Field{{Name: "first", Type: plugin.String}, {Name: "second", Type: plugin.String}},
				map[string]any{"first": "a", "second": value})
			m = pump(t, m, pressFor("enter"))
			for range back {
				m = press(t, m, "left")
			}
			_ = m.View()
			m = resizedTo(pump(t, m, pressFor("shift+tab")), to)
			_ = m.View()
			if m = pump(t, m, pressFor("enter")); m.form.layout.focused(m.form.form) != 1 {
				t.Fatal("the cursor is not in the second box")
			}
			var shown string
			for _, line := range screenLines(m) {
				if strings.Contains(line, "second") {
					_, shown, _ = strings.Cut(strings.TrimRight(strings.TrimRight(line, " │"), " "), "> ")
				}
			}
			at := len(value) - back
			if around := value[at-4 : min(at+4, len(value))]; !strings.Contains(shown, around) || !fullBox(m, shown) {
				t.Errorf("the cursor %d back and the window %d wide: the second box is %q, want it full and %q in it", back, to, shown, around)
			}
		}
	}
}

// What is wrong with a value goes on being said, whatever the window does.
func TestARefusedValueStaysRefusedAsTheWindowChanges(t *testing.T) {
	m := boxesOn(t, 80, []plugin.Field{{Name: "count", Type: plugin.Int, Help: "how many"}, {Name: "name", Type: plugin.String}}, nil)
	m = typed(t, m, strings.Repeat("x1", 60))
	m = keysOn(t, m, "home", "right", "right")
	m = pump(t, m, pressFor("enter"))
	refusal := m.form.refused(0)
	if refusal == "" {
		t.Fatal("letters are taken for a number")
	}
	for _, w := range []int{50, 130} {
		if m = resizedTo(m, w); !strings.Contains(plain(m.View().Content), refusedLead) || m.form.refused(0) != refusal {
			t.Errorf("at %d the box says %q, want %q", w, m.form.refused(0), refusal)
		}
	}
}

// A box completes from the whole of its value after a change of the window, and not from the
// part in front of the cursor.
func TestALongValueCompletesAfterTheWindowChanged(t *testing.T) {
	value := longValues()["one word"]
	offers := func(context.Context, plugin.Request) []string { return []string{value[:9] + " other", value + "9"} }
	m := boxesOn(t, 80, []plugin.Field{{Name: "name", Type: plugin.String, Suggest: offers}}, nil)
	m = pump(t, m, nil)
	for _, r := range value {
		m = pump(t, m, pressFor(string(r)))
	}
	for range 200 {
		m = press(t, m, "left")
	}
	m = resizedTo(m, 50)
	_ = m.View()
	if m = pump(t, m, pressFor("tab")); *m.form.bindings["name"] != value+"9" {
		t.Errorf("tab made it %q, want the one offer that begins with the value", *m.form.bindings["name"])
	}
}

// A masked box shows as many marks as it has room for, and nothing of what it holds.
func TestALongMaskedValueFillsItsBox(t *testing.T) {
	value := longValues()["one word"]
	m := boxesOn(t, 80, []plugin.Field{{Name: "key", Type: plugin.Secret}}, nil)
	m = keysOn(t, typed(t, m, value), "left", "left")
	for _, w := range []int{50, 130} {
		m = resizedTo(m, w)
		if shown := typedIn(t, m); strings.ContainsAny(shown, "0123456789") || !fullBox(m, shown) {
			t.Errorf("at %d a masked box shows %q", w, shown)
		}
	}
}
