package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// written is v as Render writes it, and what it told the notes stream.
func written(t *testing.T, v view.View, opts Options) (string, string) {
	t.Helper()
	var out, notes bytes.Buffer
	opts.Notes = &notes
	if err := Render(&out, v, opts); err != nil {
		t.Fatal(err)
	}
	return out.String(), notes.String()
}

func aPicture() view.Image {
	return view.Image{Data: viewtest.PNG(64, 48), Alt: "page 2 of | invoice.pdf"}
}

// weight is what aPicture weighs, as a person reads it.
func weight() string { return format.Bytes(len(aPicture().Data)) }

func TestAPictureInWordsIsWhatItShowsAndWhatItIs(t *testing.T) {
	for ascii, join := range map[bool]string{false: " · ", true: " - "} {
		out, _ := written(t, aPicture(), Options{Format: Pretty, NoColor: true, ASCII: ascii, Width: 80, Screen: true})
		want := "page 2 of | invoice.pdf\n" + strings.Join([]string{"PNG", "64x48", weight()}, join) + "\n"
		if out != want {
			t.Errorf("ASCII %v: drawn as\n%s\nwant\n%s", ascii, out, want)
		}
	}
}

func TestAPicturesWordsWrapAndATilesDoNot(t *testing.T) {
	i := aPicture()
	i.Alt = strings.Repeat("a long caption ", 6) + "\nof two lines"
	page, _ := written(t, i, Options{Format: Pretty, NoColor: true, Width: 40, Screen: true})
	for _, line := range strings.Split(page, "\n") {
		if len(line) > 40 {
			t.Errorf("a line of %d cells in 40: %q", len(line), line)
		}
	}
	tile, _ := written(t, i, Options{Format: Pretty, NoColor: true, Width: 40, Screen: true, Tile: true})
	if lines := strings.Count(tile, "\n"); lines != 2 {
		t.Errorf("a tile gives a picture %d lines, want its words and what it is:\n%s", lines, tile)
	}
}

// Bytes that are no picture are said to be none beside whatever was said of them, on
// every surface that says anything.
func TestAPictureThatIsNoneSaysSo(t *testing.T) {
	i := view.Image{Data: []byte("<html>not here</html>"), Alt: "the diagram",
		Warnings: []view.Error{{Code: "demo.old", Message: "it is a day old", Advisory: true}}}
	for _, f := range []Format{Pretty, Markdown} {
		out, _ := written(t, i, Options{Format: f, NoColor: true, Screen: true})
		for _, want := range []string{"the diagram", "21 B", "demo.old", "core.image.format"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s does not say %q:\n%s", f, want, out)
			}
		}
		if strings.Contains(out, "<html>") {
			t.Errorf("%s writes the bytes:\n%s", f, out)
		}
	}
	out, notes := written(t, i, Options{Format: CSV})
	if want := "format,width,height,bytes,alt\n,,,21,the diagram\n"; out != want {
		t.Errorf("csv is\n%s\nwant\n%s", out, want)
	}
	if !strings.Contains(notes, "core.image.format") || !strings.Contains(notes, "demo.old") {
		t.Errorf("csv's notes say %q", notes)
	}
}

func TestAPictureInCSVIsWhatItIsAndNotItsBytes(t *testing.T) {
	i := aPicture()
	out, _ := written(t, i, Options{Format: CSV})
	if want := fmt.Sprintf("format,width,height,bytes,alt\npng,64,48,%d,page 2 of | invoice.pdf\n", len(i.Data)); out != want {
		t.Errorf("csv is\n%s\nwant\n%s", out, want)
	}
	page := view.Sections{Items: []view.Section{{ID: "page", Title: "Page", View: i}}}
	out, _ = written(t, page, Options{Format: CSV})
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range rows {
		got[row[0]] = row[1]
	}
	if got["items.0.view.width"] != "64" || got["items.0.view.alt"] != i.Alt {
		t.Errorf("a page's picture is %v", got)
	}
	if _, sent := got["items.0.view.data"]; sent {
		t.Error("a page's picture is a cell of base64")
	}
	if out, _ := written(t, view.Image{}, Options{Format: CSV}); out != "format,width,height,bytes,alt\n" {
		t.Errorf("no picture at all is %q", out)
	}
}

// A report has words, and nothing a tracker would take out of it.
func TestAPictureInMarkdownIsWords(t *testing.T) {
	out, _ := written(t, aPicture(), Options{Format: Markdown})
	if want := "page 2 of \\| invoice.pdf (PNG picture, 64x48, " + weight() + ")\n"; out != want {
		t.Errorf("written as\n%s\nwant\n%s", out, want)
	}
	out, _ = written(t, view.Image{Data: aPicture().Data, Alt: "# not a heading"}, Options{Format: Markdown})
	if !strings.HasPrefix(out, "\\# ") {
		t.Errorf("what a picture shows opened a heading: %q", out)
	}
	out, _ = written(t, view.Image{Data: aPicture().Data}, Options{Format: Markdown})
	if want := "PNG picture, 64x48, " + weight() + "\n"; out != want {
		t.Errorf("a picture nobody described is %q, want %q", out, want)
	}
}

func TestAPictureInJSONAndYAMLIsTheFile(t *testing.T) {
	i := aPicture()
	out, _ := written(t, i, Options{Format: JSON})
	var got struct {
		Type, Format, Data, Alt string
		Width, Height, Bytes    int
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	data, err := base64.StdEncoding.DecodeString(got.Data)
	if err != nil || !bytes.Equal(data, i.Data) {
		t.Errorf("the data does not read back as the file: %v", err)
	}
	if got.Type != "image" || got.Format != "png" || got.Width != 64 || got.Height != 48 || got.Bytes != len(i.Data) {
		t.Errorf("said to be %+v", got)
	}
	out, _ = written(t, i, Options{Format: YAML})
	for _, want := range []string{"type: image\n", "width: 64\n", "format: png\n", "data: " + got.Data} {
		if !strings.Contains(out, want) {
			t.Errorf("yaml has no %.60q", want)
		}
	}
}

// What a picture shows is somebody else's text, and cleaned as every string is.
func TestWhatAPictureShowsCannotDriveATerminal(t *testing.T) {
	i := aPicture()
	i.Alt = "a \x1b[31mred\x1b[0m cat"
	for _, f := range []Format{Pretty, CSV, Markdown, YAML} {
		if out, _ := written(t, i, Options{Format: f, NoColor: true, Screen: true}); strings.Contains(out, "\x1b") {
			t.Errorf("%s hands an escape on: %q", f, out)
		}
	}
}
