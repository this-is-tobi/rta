package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// panelHead is what goes in a panel's top border.
//
// Plain text, not styled strings, and that is the point. Every caller used to
// render its own title, and every caller independently reached for theme.Key
// or theme.Title — the same Primary the content inside the panel used for its
// keys — so a tile announced itself in exactly the colour of its own contents.
// A convention that four places have to remember is a convention that gets
// broken by the fifth; panel decides now, and there is nowhere left to decide
// it differently.
// Plain text also means text a terminal will not act on: a title is often a
// name out of a config file or off an artifact on $PATH, and panel cleans every
// field for the same reason renderBands cleans a band's name.
type panelHead struct {
	// Dot is the grade of what the panel shows, as a dot in front of its name;
	// gradeNone for a panel that grades nothing, which has none. Where a grade has
	// no colour to be told by, on such a terminal (Heavy) or under `status: off`, a
	// bad one is a cross, so it and a warning still differ.
	Dot grade
	// Old says what the panel shows is no longer current: a dot that would be green
	// is muted, as the rest of it is.
	Old   bool
	Title string // the pane's name, in theme.PanelTitle
	ID    string // muted, beside a title: the capability a person's name for it is for
	Note  string // muted, beside the title: a summary
	// NoteColor paints the note in a colour of its own instead of muted:
	// a pinned tile's profile name in that profile's colour — as itself, which
	// is what the palette cannot do for a tile, since the palette is the whole
	// screen's and a tile pinned to another profile does not move it. ""
	// keeps the note muted, and so does anything that is not a #rrggbb colour.
	NoteColor string
	About     string // muted, after the note: what the panel was asked about
	Right     string // muted, right-aligned in the top border: a cost, a count
	// RightGrade is the grade Right is the word for, whose colour it is drawn in;
	// gradeNone for a Right that is any other note.
	RightGrade grade
	// Foot is muted and right-aligned in the bottom border: how far down a
	// pane that scrolls is, in a pane whose top border has its own words to say.
	Foot string
	// Attention says the panel is asking for something: its border and its
	// Right text are drawn in the warning colour instead of the quiet ones. The
	// text carries the meaning, so a terminal that shows no colour loses the
	// emphasis and not the message; focus still paints the border in the
	// primary colour, because the selection has to stay visible on the panel
	// somebody is looking at.
	Attention bool
	// Severe draws an Attention panel in the bad colour instead of the warning
	// one: a tile that says something is down and not merely short. It means
	// nothing without Attention, and the words still carry the difference.
	Severe bool
	// Heavy says the terminal shows no colour, and draws a focused panel in heavy
	// lines and a bad Dot as a cross. Focus is otherwise the
	// border's primary colour and nothing else, so on a terminal that shows no
	// colour (NO_COLOR, TERM=dumb) the selected tile of the dashboard was
	// indistinguishable from its neighbours and the arrow keys moved a
	// selection nobody could see. The size is the same: the grid and the
	// mouse's hit-testing count on every panel being width by height cells.
	Heavy bool
	// Widest measures the note and the rows by the widest reading of them there is beside a
	// border (textclean.FramedCells): a body somebody else wrote part of, laid out so that
	// no terminal wraps a row of it. Filled up by the narrower one, a row would be
	// as many cells too wide as the two counts differ by. On a terminal that draws the
	// narrower one the border of such a row stands to the left of its place.
	Widest bool
}

// cells is how wide s is by the count this panel is measured with.
func (h panelHead) cells(s string) int {
	if h.Widest {
		return textclean.FramedCells(s)
	}
	return measure.Width(s)
}

// boxGlyphs are the characters a panel's border is drawn in.
type boxGlyphs struct {
	topLeft, topRight, bottomLeft, bottomRight, across, down string
}

// roundedBox is every panel's border; heavyBox replaces it on the focused one
// where colour cannot carry the difference.
var (
	roundedBox = boxGlyphs{"╭", "╮", "╰", "╯", "─", "│"}
	heavyBox   = boxGlyphs{"┏", "┓", "┗", "┛", "━", "┃"}
)

// panel draws a bordered pane with its title embedded in the top border —
// the shared visual grammar of dashboard tiles and the result pane:
//
//	╭─ title  note ────────── right ─╮
//	│ body                           │
//	╰────────────────────────────────╯
//
// width is the total rendered width and is guaranteed exactly: body lines
// are ANSI-aware truncated and padded, so grid math (and mouse hit-testing)
// can rely on every panel being width × height cells. height > 0 fixes the
// total height by padding or clipping body lines; 0 means natural height.
// focus switches the border to the primary accent.
func panel(h panelHead, body string, width, height int, focus bool) string {
	if width < 10 {
		return body // degenerate terminal: give the content back unframed
	}
	h.Title, h.ID, h.Note, h.Right, h.Foot = textclean.Terminal(h.Title), textclean.Terminal(h.ID),
		textclean.Terminal(h.Note), textclean.Terminal(h.Right), textclean.Terminal(h.Foot)
	h.About = textclean.Terminal(h.About)
	border := theme.Border
	asking, askingText := theme.Warn, theme.WarnText
	if h.Severe {
		asking, askingText = theme.Bad, theme.BadText
	}
	if h.Attention {
		border = lipgloss.NewStyle().Foreground(asking)
	}
	box := roundedBox
	if focus {
		border = lipgloss.NewStyle().Foreground(theme.Primary)
		if h.Heavy {
			box = heavyBox
		}
	}
	inner := width - 4 // "│ " + content + " │"

	// Top border: "╭─ " title " " ─fill─ " right " "─╮" — the fixed chrome is
	// 6 cells. Drop right when it would starve the title, then truncate.
	rightSeg := ""
	room, ok := nameRoom(width, h.Right)
	if h.Right != "" && ok {
		right := theme.Subtle
		switch {
		case h.RightGrade != gradeNone:
			right = theme.Grade(h.RightGrade.kind())
		case h.Attention:
			right = askingText
		}
		rightSeg = " " + right.Render(h.Right) + " "
	}
	title := theme.PanelTitle.Render(h.Title)
	if h.Dot != gradeNone {
		title = h.dot() + title
	}
	if h.ID != "" {
		title += theme.Subtle.Render("  " + h.ID)
	}
	if h.Note != "" {
		note := theme.Subtle
		if theme.HexColor.MatchString(h.NoteColor) {
			note = lipgloss.NewStyle().Foreground(lipgloss.Color(h.NoteColor))
		}
		title += note.Render("  " + h.Note)
	}
	if h.About != "" {
		title += theme.Subtle.Render("  " + h.About)
	}
	title = measure.Truncate(title, room, "…")
	fill := width - h.cells(title) - measure.Width(rightSeg) - 6
	top := border.Render(box.topLeft+box.across+" ") + title + " " +
		border.Render(strings.Repeat(box.across, max(fill, 0))) +
		rightSeg + border.Render(box.across+box.topRight)

	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if height > 0 {
		want := height - 2
		if len(lines) > want {
			lines = lines[:max(want, 0)]
		}
		for len(lines) < want {
			lines = append(lines, "")
		}
	}
	side := border.Render(box.down)
	var b strings.Builder
	b.WriteString(top)
	for _, line := range lines {
		line = framedLine(line, inner)
		pad := strings.Repeat(" ", max(inner-h.cells(line), 0))
		b.WriteString("\n" + side + " " + line + pad + " " + side)
	}
	// Bottom border: "╰─fill─ foot ─╯", the foot dropped when it would not leave
	// the corners and one stretch of line.
	if foot := " " + theme.Subtle.Render(h.Foot) + " "; h.Foot != "" && measure.Width(h.Foot) <= footRoom(width) {
		fill := width - measure.Width(foot) - 3
		b.WriteString("\n" + border.Render(box.bottomLeft+strings.Repeat(box.across, fill)) + foot +
			border.Render(box.across+box.bottomRight))
		return b.String()
	}
	b.WriteString("\n" + border.Render(box.bottomLeft+strings.Repeat(box.across, width-2)+box.bottomRight))
	return b.String()
}

// framedLine is line cut to inner cells, with a mark where that takes words. lipgloss fills
// the lines of a text in one style up to the longest of them, so what is past the edge may
// be blanks alone, and nothing of what the line says is missing then.
func framedLine(line string, inner int) string {
	if measure.Width(line) <= inner {
		return line
	}
	if strings.TrimSpace(ansi.Strip(measure.TruncateLeft(line, inner, ""))) == "" {
		return measure.Truncate(line, inner, "")
	}
	return measure.Truncate(line, inner, "…")
}

// footRoom is the cells a panel width cells wide has in its bottom border for the foot:
// all but the corners, a stretch of line on each side and the spaces between.
func footRoom(width int) int { return width - 6 }

// nameRoom is the cells a panel width cells wide has in its top border for its
// name and what is beside it, with right on the other side, and false when right
// would leave it too few and is not drawn: the room is then what it is without.
func nameRoom(width int, right string) (cells int, drawn bool) {
	cells = width - 7
	if right == "" {
		return cells, true
	}
	if beside := cells - measure.Width(right) - 2; beside >= 8 {
		return beside, true
	}
	return cells, false
}

// dot is the panel's grade in front of its name.
func (h panelHead) dot() string {
	style, mark := theme.Grade(h.Dot.kind()), "● "
	if h.Old && h.Dot == gradeGood {
		style = theme.Subtle
	}
	if h.Dot == gradeBad && (h.Heavy || !theme.Coloured(view.GradeFail)) {
		mark = "✗ "
	}
	return style.Render(mark)
}

// hint renders one footer key guide entry: the key in accent, its label
// muted — the visual grammar of every well-loved TUI footer.
func hint(key, label string) string {
	return lipgloss.NewStyle().Foreground(theme.Primary).Render(key) + " " + theme.Subtle.Render(label)
}
