package cli

import (
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The two forms of markdown that go over several lines and are laid out by columns: a
// block of code, and a table.

// codeBlock draws the lines of a fenced block, set in from the text around it, in the
// colours of the language it is labelled with or, for none and for one nobody here
// knows, muted.
//
// A line wider than a pane is wrapped, since a pane clips it and the end of the command
// is then nowhere. At a terminal it is left alone: the terminal wraps it, and gives back
// the one line it is to whoever copies it.
func codeBlock(lines []string, label string, st styles) []string {
	text := strings.Join(lines, "\n")
	shown := text
	if st.fill {
		shown = wrap(text, st.width-len(hangIndent), "")
	}
	word, _, _ := strings.Cut(strings.TrimSpace(label), " ")
	word = strings.ToLower(word)
	painted := st.paintsCode(word, text)
	if painted {
		shown = st.paintCode(shown, text, word)
	}
	out := strings.Split(shown, "\n")
	for i, line := range out {
		if !painted {
			line = st.muted.Render(line)
		}
		out[i] = hangIndent + line
	}
	return out
}

// mdDelimiter is the line under a table's heading, which is what makes a table of it.
var mdDelimiter = regexp.MustCompile(`^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?$`)

// tableAt is the table that begins with the first of lines, and how many of them it is.
//
// Drawn as rta's own tables are, by the code that draws them, so a narrow screen gets
// its rows whole and one after the other where the grid has no room. One that its lines
// leave mostly empty (mostLeftOut) is as it was written. ok is false for lines that are no
// table.
func tableAt(lines []string, st styles) (drawn string, n int, ok bool) {
	if len(lines) < 2 || !strings.Contains(lines[0], "|") || !strings.Contains(lines[1], "-") {
		return "", 0, false
	}
	under := strings.TrimSpace(lines[1])
	head, sides := tableCells(lines[0]), tableCells(under)
	if !mdDelimiter.MatchString(under) || len(sides) != len(head) {
		return "", 0, false
	}
	var t view.Table
	named := false
	for _, name := range head {
		name = drawInline(name, newStyles(true))
		named = named || name != ""
		t.Columns = append(t.Columns, view.Column{Name: name})
	}
	if !named {
		return "", 0, false
	}
	written := 0
	for n = 2; n < len(lines) && strings.Contains(lines[n], "|"); n++ {
		cells := tableCells(lines[n])
		cells = cells[:min(len(cells), len(head))]
		written += len(cells)
		t.Rows = append(t.Rows, cells)
	}
	if len(head)*len(t.Rows) > written+mostLeftOut {
		return asWritten(lines[:n]), n, true
	}
	for i, cells := range t.Rows {
		row := make([]string, len(head))
		for j, cell := range cells {
			row[j] = drawInline(cell, newStyles(true))
		}
		t.Rows[i] = row
	}
	for i, side := range sides {
		if setRight(side) && figures(t.Rows, i) {
			t.Columns[i].Kind = view.KindNumber
		}
	}
	var b strings.Builder
	if err := prettyTable(&b, t, st.forTable(), 0, SortMark{}); err != nil {
		return "", 0, false
	}
	return strings.TrimRight(b.String(), "\n"), n, true
}

// mostLeftOut is how many cells the lines of a table may leave out, beside as many as they
// write.
//
// A line may end before its table does, and what it leaves out is drawn all the same: a
// thousand columns over a thousand lines of one pipe are a million cells out of a few
// kilobytes, and one file in a repository somebody else wrote fills the memory of whoever
// opens it. Held to what is written, a table takes room as its text does.
const mostLeftOut = 1000

// asWritten is lines as they are, which is how this shows a form it does not draw.
func asWritten(lines []string) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = strings.TrimSpace(line)
	}
	return strings.Join(out, "\n")
}

// setRight is whether what stands under a heading sets its column flush right.
func setRight(side string) bool {
	return strings.HasSuffix(side, ":") && !strings.HasPrefix(side, ":")
}

// maxFigure is the widest value a column of figures has: `1,234,567,890 bytes` is one.
const maxFigure = 24

// figures is whether a column holds nothing wider than a figure. A column of them is
// never wrapped, which is too much to ask of a narrow screen for a sentence.
func figures(rows [][]string, col int) bool {
	return !slices.ContainsFunc(rows, func(row []string) bool { return measure.Width(row[col]) > maxFigure })
}

// forTable is st for a table inside a text: every value whole, and none of what was
// asked of the table the view is.
func (st styles) forTable() styles {
	return styles{
		color: st.color, width: st.width, screen: st.screen, ascii: st.ascii, wrap: true, asWritten: true,
		glyphs: st.glyphs, key: st.key, header: st.header, muted: st.muted, faint: st.faint, warn: st.warn,
		errBadge: st.errBadge, hintBadge: st.hintBadge,
	}
}

// tableCells is what the pipes of a line part. One with a backslash before it is a
// character of its cell.
func tableCells(line string) []string {
	line = strings.TrimPrefix(strings.TrimSpace(line), "|")
	if strings.HasSuffix(line, "|") && !strings.HasSuffix(line, `\|`) {
		line = line[:len(line)-1]
	}
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cell.WriteByte('|')
			i++
		case line[i] == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(line[i])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}
