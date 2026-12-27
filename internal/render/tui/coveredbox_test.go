package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// theWord is the password of these tests, in no other word on a screen.
const theWord = "zq" + "xjvw"

var addressBoxes = []plugin.Field{
	{Name: "url", Type: plugin.String, Help: "where to"},
	{Name: "also", Type: plugin.StringSlice, Help: "and there"},
}

// partOf is as much of the password as says something of it: three letters in a row.
func partOf(screen string) string {
	for i := range len(theWord) - 2 {
		if part := theWord[i : i+3]; strings.Contains(screen, part) {
			return part
		}
	}
	return ""
}

// A password typed into an address was on the screen, in a box that says nothing of holding
// one: as it was typed, and for as long as the form stood open after that.
func TestABoxDoesNotShowThePasswordOfAnAddress(t *testing.T) {
	for _, w := range []int{50, 80, 130} {
		m := typeIn(t, boxesOn(t, w, addressBoxes, nil), "https://ana:")
		for _, letter := range theWord {
			m = typeIn(t, m, string(letter))
			if shown := typedIn(t, m); strings.ContainsRune(shown, letter) {
				t.Fatalf("at %d columns the box shows %q as %c is typed", w, shown, letter)
			}
		}
		m = typeIn(t, m, "@db.example/x")
		if shown := typedIn(t, m); !strings.HasSuffix(shown, "@db.example/x") || partOf(shown) != "" {
			t.Errorf("at %d columns the box shows %q", w, shown)
		}
		m = pump(t, m, pressFor("enter"))
		if screen := plain(m.View().Content); !strings.Contains(screen, "@db.example/x") || partOf(screen) != "" {
			t.Errorf("at %d columns, with the cursor in the next box:\n%s", w, screen)
		}
		m = typeIn(t, m, "https://a.example,https://b:"+theWord+"@b.example")
		if screen := plain(m.View().Content); !strings.Contains(screen, "@b.example") || partOf(screen) != "" {
			t.Errorf("at %d columns, with an address in the list too:\n%s", w, screen)
		}
		if got, want := boxOf(m, "url"), "https://ana:"+theWord+"@db.example/x"; got != want {
			t.Errorf("the box holds %q, want %q", got, want)
		}
	}
}

// One that the form opened with, which a configuration can hold, is covered in its box, and
// where an emptied box says what it is answered with.
func TestAFormOpensOnAnAddressWithoutItsPassword(t *testing.T) {
	address := "https://ana:" + theWord + "@db.example/x"
	seeded := boxesOn(t, 80, addressBoxes, map[string]any{"url": address})
	declared := boxesOn(t, 80, []plugin.Field{{Name: "url", Type: plugin.String, Help: "where to", Default: address}}, nil)
	for name, m := range map[string]Model{"a value it was given": seeded, "a default": declared} {
		if screen := plain(m.View().Content); !strings.Contains(screen, "@db.example/x") || partOf(screen) != "" {
			t.Errorf("%s:\n%s", name, screen)
		}
		for range len(address) {
			m = press(t, m, "backspace")
		}
		if screen := plain(m.View().Content); boxOf(m, "url") != "" || partOf(screen) != "" {
			t.Errorf("%s, with the box emptied:\n%s", name, screen)
		}
	}
	if screen := plain(declared.View().Content); !strings.Contains(screen, "db.example") {
		t.Errorf("the form says nothing of its default:\n%s", screen)
	}
}

// The cursor stands on the character that a key changes, in what is covered and past it, in a
// box that has room for the address and in one that has not.
func TestTheCursorOfACoveredAddressStandsWhereItEdits(t *testing.T) {
	address := "https://ana:" + theWord + "@db.example/" + strings.Repeat("abcdefghij", 6)
	covered := "https://" + strings.Repeat("*", len("ana:"+theWord)) + "@db.example/" + strings.Repeat("abcdefghij", 6)
	for _, w := range []int{50, 130} {
		m := boxesOn(t, w, addressBoxes, map[string]any{"url": address})
		for back := 1; back <= len(address); back++ {
			m = press(t, m, "left")
			at := len(address) - back
			on, row := drawnCursor(m, ansi.WcWidth)
			if _, before, _ := strings.Cut(row, "> "); on != covered[at:at+1] || !strings.HasSuffix(covered[:at], before) {
				t.Fatalf("at %d columns, %d back, the cursor is on %q in %q, want %q", w, back, on, row, covered[at:at+1])
			}
			if at == len("https://ana:")+2 {
				m = press(t, m, "Z")
				if got, want := boxOf(m, "url"), address[:at]+"Z"+address[at:]; got != want {
					t.Errorf("a letter typed in what is covered made it %q, want %q", got, want)
				}
				m = press(t, m, "backspace")
			}
		}
		if got := boxOf(m, "url"); got != address {
			t.Errorf("walking through it made it %q", got)
		}
	}
}
