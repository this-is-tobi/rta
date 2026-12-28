package cli

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A text is what a pipe is owed byte for byte, and the line breaks it ends with are part of
// it: a stored value that ended in a blank line was written to a file without it.
func TestATextKeepsTheLineBreaksItEndsWithInAPipe(t *testing.T) {
	for body, want := range map[string]string{
		"": "", "one": "one\n", "one\n": "one\n", "one\n\n\n": "one\n\n\n", "\n": "\n",
	} {
		var out strings.Builder
		if err := Render(&out, view.Text{Body: body}, Options{Format: Pretty, NoColor: true}); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("%q is written as %q, want %q", body, out.String(), want)
		}
	}
	// A screen is read, and blank lines under the answer say nothing there.
	var out strings.Builder
	if err := Render(&out, view.Text{Body: "one\n\n\n"}, Options{Format: Pretty, NoColor: true, Screen: true}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "one\n" {
		t.Errorf("a screen is drawn %q", out.String())
	}
}
