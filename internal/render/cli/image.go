package cli

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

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

// imageWarnings is what a picture carries and, after it, what is wrong with its bytes
// where they are no picture: said beside the answer, since whatever else the picture
// says of itself still stands.
func imageWarnings(i view.Image) []view.Error {
	if _, err := i.Info(); err != nil {
		return append(slices.Clone(i.Warnings), *err)
	}
	return i.Warnings
}

// prettyImage draws a picture in words: what it shows, and what it is.
func prettyImage(w io.Writer, i view.Image, st styles) error {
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
	return prettyWarnings(w, imageWarnings(i), st)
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
