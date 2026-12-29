package cli

import (
	"strings"
	"unicode/utf8"

	"github.com/guptarohit/asciigraph"
)

// glyphs are the characters the renderer draws structure with, as opposed to
// the text it is handed. The set is no reason to rewrite text: a value with an
// accent in it is the capability's, and the console, whose font has no rounded
// corner, reads it as UTF-8 all the same. What is rewritten is what a terminal
// would read as something else (Options.Spell).
type glyphs struct {
	// rule is the heading band a section draws to the width of the terminal.
	rule string
	// join separates the parts of a footer, and the lines of a cell drawn on
	// its row's one line (rowsAsDrawn); dash a message from the hint that
	// follows it.
	join, dash string
	// nothing is what stands in a cell that holds nothing (nothingHere).
	nothing string
	// branch, last, trunk and gap are a tree's connectors, each four cells.
	branch, last, trunk, gap string
	// full and empty are a bar's two parts, and half the cell between them that
	// is full to its middle, for a bar that has to say 35% in ten cells
	// (barOf). None in ASCII, which rounds to whole cells.
	//
	// A heavy line and a light one, and not blocks: a block is as high as its
	// line, so the bars of a column touch from row to row and are one slab with a
	// ragged edge. Lines keep the rows apart, and two weights are told apart
	// where there is no colour.
	full, empty, half string
	// levels are the heights of a trend, lowest first (figureLine.trend). None in
	// ASCII, which draws no trend: no seven of its characters read as heights.
	// Seven and not eight, since the eighth is a full cell, which touches the
	// line over it.
	levels []string
	// shades are a heat chart's four levels of a cell above zero, lightest
	// first, and zero the cell of nothing. The glyph is what says the level
	// where there is no colour, so no two are alike in either charset.
	shades []string
	zero   string
	// mark is the sign on the one cell a heat chart points at (view.Mark), like
	// no shade and not the cell of nothing.
	mark string
	// marker points at the selected record, and is as wide as its absence. opened stands
	// in for it on the heading of a section that is open: the marker is the sign a screen
	// puts before something folded (sectionHeading).
	marker, opened string
	// ellipsis ends a name cut to fit, as a line chart's legend cuts one.
	ellipsis string
	// ascending and descending follow the heading of the column a table is
	// sorted by (Options.Sorted).
	ascending, descending string
	// notShown and cutMark stand before a field of a row drawn whole (Inspect),
	// for what the list beside it did with it: left its column off, or cut its
	// value. The cut mark is not what ends a value that was cut (ellipsis): it
	// stands before one that is whole, and says only that the list's was not.
	// ASCII has a character for it where its ellipsis is three.
	notShown, cutMark string
	// bullet heads an item of a markdown list, and quote the lines of a quoted
	// block, as a note's body draws them (prettyMarkdown).
	bullet, quote string
	// plots are what a line chart's series are drawn with, one set a series
	// and the first again after the last, and axis the ticks down its left
	// edge, which asciigraph draws with characters of its own that no option
	// reaches: the plain one when axis is ASCII.
	//
	// A set a series, and no two sets sharing a character, because the line
	// is what tells two series apart where there is no colour (NO_COLOR, a
	// pipe, --no-color) and is how the colour finds its series where there is
	// (seriesRunes): a light line, a double one, a heavy one and a dashed one,
	// which read as four in any font that draws the box at all. ASCII has no
	// second line, so its sets past the first are a character a series.
	plots []asciigraph.CharSet
	axis  *strings.Replacer
}

var unicodeGlyphs = glyphs{
	rule: "─",
	join: " · ",
	dash: " — ", nothing: nothingHere,
	branch: "├── ", last: "└── ", trunk: "│   ", gap: "    ",
	full: "━", empty: "─", half: "╾",
	levels:    []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇"},
	shades:    []string{"░", "▒", "▓", "█"},
	zero:      "·",
	mark:      "◆",
	marker:    "▸ ",
	opened:    "▾ ",
	ellipsis:  "…",
	ascending: "↑", descending: "↓",
	notShown: "+", cutMark: "…",
	bullet: "•", quote: "│ ",
	plots: []asciigraph.CharSet{
		asciigraph.DefaultCharSet,
		{Horizontal: "═", VerticalLine: "║", ArcDownRight: "╔", ArcDownLeft: "╗", ArcUpRight: "╚", ArcUpLeft: "╝", EndCap: "═", StartCap: "═"},
		{Horizontal: "━", VerticalLine: "┃", ArcDownRight: "┏", ArcDownLeft: "┓", ArcUpRight: "┗", ArcUpLeft: "┛", EndCap: "╸", StartCap: "╺"},
		{Horizontal: "┄", VerticalLine: "┆", ArcDownRight: "┌", ArcDownLeft: "┐", ArcUpRight: "└", ArcUpLeft: "┘", EndCap: "┄", StartCap: "┄"},
	},
}

var asciiGlyphs = glyphs{
	rule: "-",
	join: " - ",
	dash: " - ", nothing: "-",
	branch: "|-- ", last: "`-- ", trunk: "|   ", gap: "    ",
	full: "#", empty: ".",
	shades:    []string{"-", "+", "*", "#"},
	zero:      ".",
	mark:      "@",
	marker:    "> ",
	opened:    "v ",
	ellipsis:  "...",
	ascending: "^", descending: "v",
	notShown: "+", cutMark: "~",
	bullet: "*", quote: "| ",
	plots: []asciigraph.CharSet{
		{
			Horizontal: "-", VerticalLine: "|",
			ArcDownRight: "+", ArcDownLeft: "+", ArcUpRight: "+", ArcUpLeft: "+",
			EndCap: "-", StartCap: "-", UpRight: "+", DownHorizontal: "+",
		},
		asciiPlot("*"), asciiPlot("o"), asciiPlot("x"),
	},
	axis: strings.NewReplacer("┤", "|", "┼", "+"),
}

// asciiPlot is a series drawn in one character, its runs and its turns alike.
func asciiPlot(c string) asciigraph.CharSet {
	return asciigraph.CharSet{
		Horizontal: c, VerticalLine: c, ArcDownRight: c, ArcDownLeft: c, ArcUpRight: c, ArcUpLeft: c,
		EndCap: c, StartCap: c, UpRight: "+", DownHorizontal: "+",
	}
}

// plotOf is the set series i of a line chart is drawn with.
func (g glyphs) plotOf(i int) asciigraph.CharSet { return g.plots[i%len(g.plots)] }

// seriesRunes says which set each character a series is drawn with belongs
// to, which is how a line of plot is coloured after asciigraph has drawn it:
// its own colours are the 256 of an old terminal, and the theme's are not
// among them.
func (g glyphs) seriesRunes() map[rune]int {
	owner := map[rune]int{}
	for i, set := range g.plots {
		for _, s := range []string{set.Horizontal, set.VerticalLine, set.ArcDownRight, set.ArcDownLeft, set.ArcUpRight, set.ArcUpLeft, set.EndCap, set.StartCap} {
			r, _ := utf8.DecodeRuneInString(s)
			owner[r] = i
		}
	}
	return owner
}

func glyphsFor(ascii bool) glyphs {
	if ascii {
		return asciiGlyphs
	}
	return unicodeGlyphs
}
