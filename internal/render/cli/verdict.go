package cli

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// verdictOf is the verdict of a cell as a row draws it. A line break ends one
// (theme.SplitVerdict), and a row of one line draws the break as the join glyph
// (rowsAsDrawn), which ends it too: in either character set, so that a cell
// reads the same in both.
func (st styles) verdictOf(cell string) string {
	verdict, _ := theme.SplitVerdict(cell)
	verdict, _, _ = strings.Cut(verdict, st.glyphs.join)
	return verdict
}

// verdictSlots is where a grid keeps what is left to colour of each placed
// column's verdict while it draws a row, and nil for a grid that colours none,
// which then looks for no verdict either.
func verdictSlots(t view.Table, plan Plan, st styles) []string {
	if !st.color {
		return nil
	}
	for _, c := range plan.Cols {
		if t.Columns[c.Index].Kind == view.KindStatus {
			return make([]string, len(plan.Cols))
		}
	}
	return nil
}

// verdictOnLine is the part of a line of a graded value that is still its
// verdict, which verdict is what is left of, and what remains of it for the
// lines below. theme.SplitVerdict decides where a verdict ends; this only finds
// it again once a column has wrapped or cut the value.
//
// A line cut inside the verdict ends in the ellipsis, and all of it is verdict:
// a phrase is cut between its own words. One cut anywhere else matches neither
// way, so it is split as a value of its own and nothing follows it.
func (st styles) verdictOnLine(line, verdict string) (painted, left string) {
	switch {
	case verdict == "":
		return "", ""
	case strings.HasPrefix(line, verdict):
		return verdict, ""
	case strings.HasPrefix(verdict, line):
		return line, strings.TrimLeft(verdict[len(line):], " \n")
	}
	if head, cut := strings.CutSuffix(line, st.glyphs.ellipsis); cut && strings.HasPrefix(verdict, head) {
		return line, ""
	}
	return st.verdictOf(line), ""
}

// paintVerdict is drawn, the graded value as it is about to be written, with
// style on its verdict alone.
//
// A line at a time: Render pads the lines of a block to the widest of them,
// which colour would then add to a value that NO_COLOR draws without.
func (st styles) paintVerdict(verdict, drawn string, style lipgloss.Style) string {
	painted, _ := st.verdictOnLine(drawn, verdict)
	lines := strings.Split(painted, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = style.Render(line)
		}
	}
	return strings.Join(lines, "\n") + drawn[len(painted):]
}
