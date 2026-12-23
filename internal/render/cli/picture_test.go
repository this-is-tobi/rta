package cli

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/picture"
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

// A host that lays pictures over the text is told where each goes, and the text has as
// many lines there with nothing on them.
func TestADrawingLeavesTheLinesOfAPictureBlank(t *testing.T) {
	small, tall := aPicture(), view.Image{Data: viewtest.PNG(300, 600), Alt: "a tower"}
	page := view.Sections{Items: []view.Section{
		{ID: "of", Title: "Of", View: view.Text{Body: "before"}}, {ID: "page", Title: "Page", View: small},
		{ID: "again", Title: "Again", View: small}, {ID: "tall", Title: "Tall", View: tall},
	}}
	opts := Options{Width: 60, Pictures: Pictures{Held: picture.ReadAll(page), Rows: 10, Cell: image.Pt(8, 16)}}
	drawn, err := Draw(page, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(drawn.Pictures) != 3 {
		t.Fatalf("%d pictures on\n%s", len(drawn.Pictures), ansi.Strip(drawn.Text))
	}
	lines := strings.Split(ansi.Strip(drawn.Text), "\n")
	// 64 by 48 pixels are few enough to be drawn twice as large, which is 16 cells of 8 by 6
	// of 16, and 300 by 600 in ten lines are 80 by 160.
	for i, want := range []image.Point{{16, 6}, {16, 6}, {10, 10}} {
		p := drawn.Pictures[i]
		if p.Size != want || p.Pixels.Rect.Size() != image.Pt(want.X*8, want.Y*16) {
			t.Errorf("picture %d is %v cells of %v pixels, want %v cells", i, p.Size, p.Pixels.Rect.Size(), want)
		}
		if said := lines[p.Line-2]; !strings.Contains(said, "PNG") {
			t.Errorf("picture %d has %q over it, and not what it is", i, said)
		}
		for _, line := range lines[p.Line : p.Line+p.Size.Y] {
			// Of something, though: a host takes off the empty lines an answer ends in.
			if line == "" || strings.TrimSpace(line) != "" {
				t.Errorf("a line left for picture %d holds %q", i, line)
			}
		}
	}
	if drawn.Pictures[0].Key != drawn.Pictures[1].Key || drawn.Pictures[0].Key == drawn.Pictures[2].Key {
		t.Error("the same pixels do not go by the same name, or others do")
	}
	opts.Pictures.Cell = image.Pt(4, 8)
	if finer, err := Draw(page, opts); err != nil || finer.Pictures[0].Key == drawn.Pictures[0].Key {
		t.Errorf("other pixels go by the same name (%v)", err)
	}
	if words, err := Draw(page, Options{Width: 60}); err != nil || len(words.Pictures) != 0 {
		t.Errorf("a drawing nobody asked a picture of has %d (%v)", len(words.Pictures), err)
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

// A page is read, so it is as wide as the terminal however many lines that takes, and a
// photograph is seen whole. The person's word goes before the picture's.
func TestAPageIsDrawnAsWideAsTheTerminal(t *testing.T) {
	photograph := view.Image{Data: viewtest.PNG(100, 200), Alt: "a tower"}
	page := photograph
	page.Page = true
	for _, c := range []struct {
		name string
		i    view.Image
		fit  PictureFit
		cols int
	}{
		{"a photograph", photograph, PictureFitsItself, 10}, {"a page", page, PictureFitsItself, 40},
		{"a page seen whole", page, PictureFitsRows, 10}, {"a photograph as wide as it can be", photograph, PictureFitsWidth, 40},
	} {
		out := ansi.Strip(inColour(t, c.i, colorprofile.TrueColor, Options{Width: 40, Pictures: Pictures{Rows: 10, Fit: c.fit}}))
		if want := strings.Repeat(strings.Repeat("▀", c.cols)+"\n", c.cols); !strings.HasSuffix(out, "\n\n"+want) {
			t.Errorf("%s is drawn as\n%s", c.name, out)
		}
		drawn, err := Draw(c.i, Options{Width: 40, Screen: true, Pictures: Pictures{Held: picture.ReadAll(c.i), Rows: 10, Fit: c.fit, Cell: image.Pt(2, 4)}})
		if err != nil {
			t.Fatal(err)
		}
		if p := drawn.Pictures[0]; p.Size != image.Pt(c.cols, c.cols) || p.Wide != (c.cols == 40) {
			t.Errorf("%s is laid out in %v, wide %v", c.name, p.Size, p.Wide)
		}
	}
}
