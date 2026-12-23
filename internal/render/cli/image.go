package cli

import (
	"fmt"
	"image"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/colorprofile"

	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// imageFacts is what a picture's bytes are, on one line: "PNG · 640x480 · 12.4 KiB".
// Bytes that are no picture have their weight alone, and none have nothing.
func imageFacts(i view.Image, join string) string {
	info, err := i.Info()
	var parts []string
	if err == nil {
		parts = append(parts, strings.ToUpper(info.Format), fmt.Sprintf("%dx%d", info.Width, info.Height))
	}
	if info.Bytes > 0 {
		parts = append(parts, format.Bytes(info.Bytes))
	}
	return strings.Join(parts, join)
}

// Pictures is how a host that can show pictures has them drawn (Options.Pictures).
type Pictures struct {
	// Held are the pictures of the answer, decoded (picture.ReadAll). One that is not
	// among them is said in words.
	Held *picture.Set
	// Rows is the most lines one is drawn in, and 0 is pictureRows. It is a part of the
	// screen: a picture is looked at whole, and one taller than the window is not.
	Rows int
	// Fit is whether one is drawn whole or as wide as there is room for, where the
	// person has said, and the zero value leaves it to what the picture is (view.Image.Page).
	Fit PictureFit
	// Cell is how many pixels a cell of the screen has, for a host that lays pictures
	// over the text: the drawing leaves the lines blank and says what goes there
	// (Drawing.Pictures). The zero value draws them in the text, in half blocks.
	Cell image.Point
}

// PictureFit is what a picture is fitted to.
type PictureFit int

const (
	// PictureFitsItself is a page as wide as there is room for, and any other whole.
	PictureFitsItself PictureFit = iota
	// PictureFitsRows is every one whole, in the lines there are (Pictures.Rows).
	PictureFitsRows
	// PictureFitsWidth is every one as wide as there is room for, however many lines
	// that takes.
	PictureFitsWidth
)

// PlacedPicture is a picture a drawing leaves room for, for the host to put there.
type PlacedPicture struct {
	// Line is the first of the lines left for it, counted as a Mark's are, and Size the
	// cells it takes from the start of that line.
	Line int
	Size image.Point
	// Pixels are exactly the ones those cells have (Pictures.Cell), and Key is the same
	// for the same ones, so that a host can tell without reading them.
	Pixels *image.RGBA
	Key    string
	// Wide is whether it was drawn for the width there is and not to be seen whole.
	Wide bool
}

// pictureRows is how many lines a picture is drawn in at most where the host does not
// say how many its screen has: those of a terminal nobody has made larger.
const pictureRows = 24

// picturesFor is how Render, writing to out, draws the pictures of v: in half blocks on a
// screen of 256 colours or more, and in words on any other.
//
// Fewer colours than that are sixteen, a palette the person chose for text, and a
// photograph in it is a pattern. A terminal drawn in ASCII has no half block, and one
// that is not a terminal has no colours either way.
func (o Options) picturesFor(v view.View, out io.Writer) Pictures {
	screen, ok := out.(*colorprofile.Writer)
	if !ok || screen.Profile < colorprofile.ANSI256 || !o.Screen || o.NoColor || o.ASCII || o.Tile {
		return Pictures{}
	}
	if o.Pictures.Held == nil {
		o.Pictures.Held = picture.ReadAll(v)
	}
	return o.Pictures
}

// imageWarnings is what a picture carries and, after it, what is wrong with its bytes
// where they are no picture: said beside the answer, since whatever else the picture
// says of itself still stands.
func imageWarnings(i view.Image) []view.Error {
	_, err := i.Info()
	return withError(i, err)
}

func withError(i view.Image, err *view.Error) []view.Error {
	if err == nil {
		return i.Warnings
	}
	return append(slices.Clone(i.Warnings), *err)
}

// prettyImage draws a picture: what it shows and what it is, in words, and under them the
// picture where the host draws one.
//
// The words first, warnings included, since the picture can be the height of the screen
// and what is under it would be off it.
func prettyImage(w io.Writer, i view.Image, st styles, pictures Pictures) error {
	alt := strings.TrimSpace(i.Alt)
	if st.tile {
		// A tile is counted in lines, and this is one of them.
		alt = strings.Join(strings.Fields(alt), " ")
	}
	if alt != "" {
		if !st.tile {
			alt = wrap(alt, st.width, "")
		}
		if _, err := fmt.Fprintln(w, alt); err != nil {
			return err
		}
	}
	if facts := imageFacts(i, st.glyphs.join); facts != "" {
		if _, err := fmt.Fprintln(w, st.muted.Render(facts)); err != nil {
			return err
		}
	}
	if st.tile {
		return prettyWarnings(w, imageWarnings(i), st)
	}
	shown, unread := pictures.Held.Of(i)
	if err := prettyWarnings(w, withError(i, unread), st); err != nil || shown == nil {
		return err
	}
	room := image.Pt(st.width, pictures.Rows)
	if room.X <= 0 {
		room.X = chartMaxWidth
	}
	if room.Y <= 0 {
		room.Y = pictureRows
	}
	wide := pictures.Fit == PictureFitsWidth || pictures.Fit == PictureFitsItself && i.Page
	fitted := func(cell image.Point) (*image.RGBA, image.Point) {
		if wide {
			return shown.Wide(room.X, cell)
		}
		return shown.Fitted(room, cell)
	}
	if pictures.Cell == (image.Point{}) {
		pixels, _ := fitted(picture.Half)
		_, err := fmt.Fprint(w, "\n"+picture.Blocks(pixels))
		return err
	}
	pixels, cells := fitted(pictures.Cell)
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	st.rec.place(PlacedPicture{
		Line: st.rec.line(), Size: cells, Pixels: pixels, Wide: wide,
		Key: fmt.Sprintf("%s %v in %v", shown.ID, pixels.Rect.Size(), cells),
	})
	// A space to a line, since a host takes off the empty lines an answer ends in, and
	// these are not empty.
	_, err := fmt.Fprint(w, strings.Repeat(" \n", cells.Y))
	return err
}

// PrintPicture writes an answer that is a picture as the file it is, when the answer is
// going to a pipe or a file, and reports whether it did: `rta … > page.png` is the page.
//
// Apart from Render, which is handed a terminal's error stream as well, and by a caller
// whose options describe where standard output goes: bytes somebody else chose are never
// written by the function that writes to a screen. The caller here writes the answer
// itself and nothing else, and only it knows the answer is one and not a preview of it.
//
// What the picture says besides, a font that was missing, goes to the notes, as a text's
// does (prettyText). Bytes that are no picture are handed on with a note that they are
// none: they are what the capability answered, and a pipe is where somebody finds out
// what they are.
func PrintPicture(w io.Writer, v view.View, opts Options) (bool, error) {
	i, ok := v.(view.Image)
	if !ok || opts.Format != Pretty || opts.Screen {
		return false, nil
	}
	if opts.Notes != nil {
		for _, e := range imageWarnings(sanitize(i).(view.Image)) {
			csvNote(opts.Notes, warningNote(e, glyphsFor(opts.ASCII)))
		}
	}
	_, err := w.Write(i.Data)
	return true, err
}

// imageTable is a picture as csv writes one: a row of what it is, and what it shows.
//
// Not its bytes. A spreadsheet has nothing to do with them, and stops a cell at 32,767
// characters, so a picture would be a cell nothing opens and nothing can read back.
// `-o json` has them, and a pipe is handed the file.
func imageTable(i view.Image) view.Table {
	t := view.Table{
		Columns:  []view.Column{{Name: "format"}, {Name: "width"}, {Name: "height"}, {Name: "bytes"}, {Name: "alt"}},
		Warnings: imageWarnings(i),
	}
	info, err := i.Info()
	if info.Bytes == 0 && i.Alt == "" {
		return t
	}
	row := []string{info.Format, "", "", strconv.Itoa(info.Bytes), i.Alt}
	if err == nil {
		row[1], row[2] = strconv.Itoa(info.Width), strconv.Itoa(info.Height)
	}
	t.Rows = [][]string{row}
	return t
}

// markdownImage writes a picture as what it shows and what it is, in words.
//
// Never as a data URI, which is what markdown would have for a picture that is in no
// file. GitHub, GitLab and most trackers take one out for safety and leave a broken
// picture, so a report would show nothing where the words say something, and what it
// would show nothing of is megabytes of base64 in the middle of a ticket. The file is a
// redirection away, and attaching it is the reader's to do.
func markdownImage(b *strings.Builder, i view.Image) {
	say := inlineMarkdown(strings.Join(strings.Fields(i.Alt), " "))
	var facts []string
	info, err := i.Info()
	if err == nil {
		facts = append(facts, strings.ToUpper(info.Format)+" picture", fmt.Sprintf("%dx%d", info.Width, info.Height))
	}
	if info.Bytes > 0 {
		facts = append(facts, format.Bytes(info.Bytes))
	}
	is := strings.Join(facts, ", ")
	switch {
	case say == "":
		say = is
	case is != "":
		say += " (" + is + ")"
	}
	if say != "" {
		b.WriteString("\n" + markdownLineStart(say) + "\n")
	}
	markdownWarnings(b, imageWarnings(i))
}
