package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/theme"
)

// The palette's editor is a form like the others: a box to a row under its
// preview, the line about a box under the one the cursor is in, and a colour it does
// not take refused where it was typed.

// paletteForm is the editor on the top-level block, on a window of w by h.
func paletteForm(t *testing.T, stored map[string]string, w, h int) Model {
	t.Helper()
	resetTheme(t)
	m := New(registry.New(), config.Dashboard{}, nil)
	m.width, m.height = w, h
	m.themeForm, m.mode = newThemeForm(globalTarget(stored)), modeTheme
	m.themeForm.form = startedHuhForm(m.themeForm.form)
	m.fitThemeForm()
	return m
}

func TestThePalettesFormIsABoxToARow(t *testing.T) {
	m := paletteForm(t, map[string]string{"accent": "#123456"}, 80, 24)
	view := plain(m.themeView())
	rows := framed(view)
	last := 0
	for _, key := range m.themeForm.target.fields() {
		row, at := rowNamed(rows, key)
		if at <= last {
			t.Fatalf("%s is on row %d, want one row a box in the order they are asked:\n%s", key, at, view)
		}
		last = at
		want := "(currently " + theme.Current()[key] + ")"
		switch key {
		case "accent":
			want = "> #123456"
		case theme.GradesKey:
			want = "(currently all)"
		}
		if !strings.Contains(row, want) {
			t.Errorf("the row of %s is %q, want %q in it", key, row, want)
		}
	}
	if got := strings.Count(view, themeFieldHelp["primary"]); got != 1 {
		t.Errorf("the line about the box the cursor is in is drawn %d times:\n%s", got, view)
	}
	if strings.Contains(view, themeFieldHelp["accent"]) {
		t.Errorf("a box the cursor is not in says what it is for:\n%s", view)
	}
	if !strings.Contains(view, "1 of 11") {
		t.Errorf("the head does not say where the cursor is:\n%s", view)
	}
}

func TestAColourThePaletteRefusesIsSaidUnderItsBox(t *testing.T) {
	m := paletteForm(t, nil, 80, 24)
	m = pump(t, typed(t, m, "red"), pressFor("tab"))
	m = pump(t, m, pressFor("enter"))
	if at := focusedPaletteBox(m); at != "label" {
		t.Fatalf("premise: tab leaves a refused box and enter an empty one, at %q", at)
	}
	rows := framed(plain(m.themeView()))
	_, at := rowNamed(rows, "primary")
	if at < 0 || at+1 >= len(rows) || strings.TrimSpace(rows[at+1]) != "✗ primary: must be #rrggbb" {
		t.Errorf("the refused colour is not said under its box:\n%s", strings.Join(rows, "\n"))
	}
	if bar := plain(m.footerFor(modeTheme)); strings.Contains(bar, "✗") {
		t.Errorf("the bar repeats it:\n%s", bar)
	}

	m = pump(t, m, pressFor("ctrl+s"))
	if m.themeForm == nil || focusedPaletteBox(m) != "primary" {
		t.Fatalf("ctrl+s with a colour that is refused did not go to its box: mode %v, %q", m.mode, focusedPaletteBox(m))
	}
	if m = typed(t, m, "x"); *m.themeForm.bindings["primary"] != "redx" {
		t.Errorf("the box holds %q, want what was typed in it", *m.themeForm.bindings["primary"])
	}
}

// What the window does not show is counted on the border, as on every form, and a
// refused colour is still said there where it has room for nothing else.
func TestThePalettesFormSaysWhatIsOutOfSight(t *testing.T) {
	m := paletteForm(t, nil, 60, 14)
	border := func(w int) string {
		m.width = w
		m.fitThemeForm()
		rows := strings.Split(plain(m.themeView()), "\n")
		return rows[slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "╰") })]
	}
	if got := border(60); !strings.Contains(got, "↓ ") || !strings.Contains(got, " more") {
		t.Errorf("the border says %q, want the boxes below it counted", got)
	}

	m = pump(t, typed(t, m, "red"), pressFor("tab"))
	for range 6 {
		m = pump(t, m, pressFor("enter"))
	}
	if got := border(60); !strings.Contains(got, " more, 1 ✗") {
		t.Fatalf("premise: the refused colour is above the window: %q", got)
	}
	if got := border(24); !strings.Contains(got, "↑ 1 ✗") {
		t.Errorf("at 24 columns the border says %q, and nothing of the refused colour", got)
	}
}

// focusedPaletteBox is the box of the palette's form the cursor is in, "" on a form
// that is gone.
func focusedPaletteBox(m Model) string {
	name, _ := m.themeForm.focusedInput()
	return name
}
