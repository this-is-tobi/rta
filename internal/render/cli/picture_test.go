package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// inColour is v as Render writes it to a terminal of profile.
func inColour(t *testing.T, v view.View, profile colorprofile.Profile, opts Options) string {
	t.Helper()
	var out bytes.Buffer
	opts.Format, opts.Screen = Pretty, true
	if err := Render(&colorprofile.Writer{Forward: &out, Profile: profile}, v, opts); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// The words, and under them the picture in half blocks, as wide as the terminal and no
// taller than the lines it was given.
func TestAPictureIsDrawnOnATerminalWithColours(t *testing.T) {
	i := aPicture()
	words, _ := written(t, i, Options{Format: Pretty, NoColor: true, Screen: true, Width: 40})
	for _, profile := range []colorprofile.Profile{colorprofile.ANSI256, colorprofile.TrueColor} {
		out := inColour(t, i, profile, Options{Width: 40, Pictures: Pictures{Rows: 12}})
		plain := ansi.Strip(out)
		drawn, ok := strings.CutPrefix(plain, words+"\n")
		if !ok {
			t.Fatalf("%v: the words are not first:\n%s", profile, plain)
		}
		// 64 by 48 pixels in 12 lines of two are 32 by 24.
		if want := strings.Repeat(strings.Repeat("▀", 32)+"\n", 12); drawn != want {
			t.Errorf("%v: drawn as\n%s\nwant\n%s", profile, drawn, want)
		}
		if coloured := map[colorprofile.Profile]string{colorprofile.ANSI256: "\x1b[38;5;", colorprofile.TrueColor: "\x1b[38;2;"}[profile]; !strings.Contains(out, coloured) {
			t.Errorf("%v: no colour of its own: %.200q", profile, out)
		}
	}
	// Where nobody says how many lines there are, a terminal nobody has made larger.
	tall := view.Image{Data: viewtest.PNG(30, 300), Alt: "a tower"}
	if got := strings.Count(ansi.Strip(inColour(t, tall, colorprofile.TrueColor, Options{})), "▀\n"); got != pictureRows {
		t.Errorf("a tall picture is %d lines", got)
	}
}

func TestAPictureInAPageIsDrawnUnderItsHeading(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "of", Title: "Of", View: view.Text{Body: "before"}}, {ID: "page", Title: "Page", View: aPicture()}, {ID: "after", Title: "After", View: view.Text{Body: "after"}},
	}}
	plain := ansi.Strip(inColour(t, page, colorprofile.TrueColor, Options{Width: 60, Pictures: Pictures{Rows: 4}}))
	at := -1
	for _, want := range []string{"before", "PAGE", "invoice.pdf", "64x48", "▀▀▀▀", "AFTER"} {
		next := strings.Index(plain, want)
		if next <= at {
			t.Fatalf("%q is not after what comes before it:\n%s", want, plain)
		}
		at = next
	}
}

// Sixteen colours make a pattern of a photograph, ASCII has no half block, and a screen
// with no colour has nothing to draw one with.
func TestAPictureIsSaidInWordsWhereItCannotBeDrawn(t *testing.T) {
	// CLICOLOR_FORCE has a pipe keep its colours, and what reads it is no screen for that.
	var piped bytes.Buffer
	if err := Render(&colorprofile.Writer{Forward: &piped, Profile: colorprofile.TrueColor}, aPicture(), Options{Format: Pretty, Width: 40}); err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{
		"sixteen colours": inColour(t, aPicture(), colorprofile.ANSI, Options{Width: 40}),
		"no colours":      inColour(t, aPicture(), colorprofile.ASCII, Options{Width: 40}),
		"--no-color":      inColour(t, aPicture(), colorprofile.TrueColor, Options{Width: 40, NoColor: true}),
		"ASCII":           inColour(t, aPicture(), colorprofile.TrueColor, Options{Width: 40, ASCII: true}),
		"a tile":          inColour(t, aPicture(), colorprofile.TrueColor, Options{Width: 40, Tile: true}),
		"a coloured pipe": piped.String(),
	} {
		if strings.Contains(out, "▀") || !strings.Contains(out, "invoice.pdf") || !strings.Contains(out, "64x48") {
			t.Errorf("%s: drawn as\n%s", name, out)
		}
	}
}

// Too large to decode and damaged halfway are found out by decoding, so a screen says
// so where a pipe's words cannot.
func TestAPictureThatCannotBeDrawnSaysWhyUnderItsWords(t *testing.T) {
	i := aPicture()
	i.Data = i.Data[:len(i.Data)/2]
	out := ansi.Strip(inColour(t, i, colorprofile.TrueColor, Options{Width: 200}))
	if strings.Contains(out, "▀") || !strings.Contains(out, "invoice.pdf") || strings.Count(out, "core.image.unreadable") != 1 {
		t.Errorf("drawn as\n%s", out)
	}
	i.Data = []byte("<html>")
	out = ansi.Strip(inColour(t, i, colorprofile.TrueColor, Options{Width: 200}))
	if strings.Count(out, "core.image.format") != 1 {
		t.Errorf("drawn as\n%s", out)
	}
}

// A pipe is handed the file, byte for byte, and what the picture says besides goes to
// the notes.
func TestAPipeIsHandedThePictureAsTheFileItIs(t *testing.T) {
	i := aPicture()
	i.Warnings = []view.Error{{Code: "demo.font", Message: "drawn without its \x07font", Advisory: true}}
	print := func(v view.View, opts Options) (string, string, bool) {
		var out, notes bytes.Buffer
		opts.Notes = &notes
		printed, err := PrintPicture(&out, v, opts)
		if err != nil {
			t.Fatal(err)
		}
		return out.String(), notes.String(), printed
	}
	out, notes, printed := print(i, Options{Format: Pretty})
	if !printed || out != string(i.Data) {
		t.Errorf("printed %v, %d bytes of %d", printed, len(out), len(i.Data))
	}
	if notes != "# demo.font drawn without its font\n" {
		t.Errorf("the notes are %q", notes)
	}
	// Not a picture, and still what was answered.
	out, notes, _ = print(view.Image{Data: []byte("<html>")}, Options{Format: Pretty})
	if out != "<html>" || !strings.HasPrefix(notes, "# core.image.format ") {
		t.Errorf("printed %q, and noted %q", out, notes)
	}
	for name, c := range map[string]struct {
		v    view.View
		opts Options
	}{
		"a screen": {i, Options{Format: Pretty, Screen: true}}, "json": {i, Options{Format: JSON}}, "a report": {i, Options{Format: Markdown}},
		"a text": {view.Text{Body: "a"}, Options{Format: Pretty}}, "a page": {view.Sections{Items: []view.Section{{View: i}}}, Options{Format: Pretty}},
		"nothing": {nil, Options{Format: Pretty}},
	} {
		if out, _, printed := print(c.v, c.opts); printed || out != "" {
			t.Errorf("%s was handed %d bytes", name, len(out))
		}
	}
}

// Render writes to a terminal's error stream too, whatever its options were made for, so
// it never writes a picture's bytes: only pixels, or words.
func TestRenderNeverWritesAPicturesBytes(t *testing.T) {
	i := view.Image{Data: append([]byte("\x89PNG\r\n\x1a\n"), "\x1b]0;owned\x07"...), Alt: "a trap"}
	page := view.Sections{Items: []view.Section{{Title: "A", View: i}}}
	for _, f := range []Format{Pretty, CSV, Markdown, YAML, JSON} {
		for _, screen := range []bool{true, false} {
			for _, v := range []view.View{i, page} {
				out, notes := written(t, v, Options{Format: f, Screen: screen})
				if strings.Contains(out+notes, "owned") || strings.Contains(out+notes, "\x1b]") {
					t.Errorf("%s, on a screen %v, writes the bytes of a %s", f, screen, view.TypeOf(v))
				}
			}
		}
	}
}
