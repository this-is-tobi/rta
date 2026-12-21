package tui

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A tile is read at a glance, in a box a third of the screen wide, and the
// renderer that draws a result page does not know that. It draws a table as a
// grid while there is room for one and as one block per row when there is not,
// which is right for a page and wrong for a tile: a notebook of three entries
// took five lines each at 80 columns, so one and a half notes were on screen
// and the rest was "… enter for details". A path longer than the box wrapped
// over three lines of its own.
//
// The reshaping lives here, between the tile and the renderer, because it is a
// decision about the dashboard and not about the data: the capability returned
// one table, the page it opens on enter draws that same table, and the copy
// key reads what was returned. Only what the tile paints is changed.

const (
	// glanceGap is the cells between two columns of a glanced table.
	glanceGap = 2
	// glanceFlexMin is the narrowest a column that gives is squeezed to before
	// a column is dropped instead: the one that takes the slack, and a graded
	// column whose reason is longer than the box. Narrower and the text in it
	// is a stub nobody can read, which is no better than the column gone.
	glanceFlexMin = 10
	// glanceProse is how wide a text column's widest cell has to be to count as
	// prose, which is what is worth cutting. A column of short words is not cut
	// to ten cells, it is kept or dropped whole.
	glanceProse = 16
)

// tileBody draws a tile's view at the width its box leaves for content, and no
// glanced row past most lines, which is as many as its box can show
// (glanceTable), with the trend of each figure a line names beside it where
// there is room (cli.Options.Trends).
func tileBody(v view.View, inner, most int, trend map[string][]float64) string {
	if lines, ok := glanceTable(v, inner, most); ok {
		return strings.Join(lines, "\n")
	}
	// Cleaned before it is measured, because the renderer cleans what it draws
	// and a path whose escape sequences were zero cells wide to the measure
	// is longer than that once they are text.
	v = view.MapStrings(v, textclean.Terminal)
	var buf bytes.Buffer
	// Fill: a tile is drawn at the grid's width whether its content wants it
	// or not, so the slack belongs to the content rather than to the space
	// beside it.
	opts := tileRenderOptions(inner)
	if len(trend) > 0 {
		opts.Trends = &cli.Trends{Readings: trend}
	}
	if err := cli.Render(&buf, glanceKeyValue(v, inner), opts); err != nil {
		return ""
	}
	return buf.String()
}

func tileRenderOptions(inner int) cli.Options {
	return cli.Options{Format: cli.Pretty, Width: inner, Fill: true, Screen: true}
}

// glanceTable draws a table that is too wide to be a grid in the box as a
// borderless one line per row, and says false for every other view and for a
// table that has the room, which the renderer draws as it always did.
//
// Redacted and cleaned first, because the lines are built from the cells and
// not by the renderer: a column the capability marked secret is masked in the
// table the renderer would have drawn, and a cell holding a terminal escape
// sequence — a note's title is what an agent with a grant writes — is made
// harmless there. A reshaping that read the raw cells would be the one place
// neither reached the screen.
//
// Which columns survive when there is not room for all of them is decided from
// the table alone, by rules a reader can predict. The first column is the row's
// name and stays. A column that says nothing — empty in every row, or the same
// in every row of several — goes first: "open" down a list of open notes is not
// a thing to glance at. Then the mostly empty ones, which are an annotation on a
// row and not the row. Then the plain ones, last to first, because the columns
// at the end of a table are the secondary facts. Then the ones that say when (a
// duration, a timestamp), then the ones that grade themselves (status, usage):
// a glance is for a verdict. The rightmost column of prose takes the slack and
// is cut with an ellipsis before anything else is dropped.
//
// A column that grades is cut the same way before it goes. Its first word is
// the verdict and the rest is its reason, and one host that did not answer put
// eighty-five cells of reason in the column of every row of the tile, which took
// the verdict of the hosts that did off the screen with it. So when it is the
// next to go it is squeezed to ten cells first, the cell keeping the colour its
// first word gave it, and the prose goes before the verdict does: a path is what
// a box gives up when it cannot hold the path and the grade.
//
// No line is drawn past most, the lines the box can show: the rows under it are
// cut there, and what follows them, the count and the warnings, is past the cut
// with them. Every row is still measured, so a column is as wide, and kept or
// dropped, as it would be with the whole table drawn. A dashboard draws each
// tile more than once a frame, and drew every row of a list of five hundred
// pods each time to show nine of them, which a held arrow key felt.
func glanceTable(v view.View, inner, most int) ([]string, bool) {
	t, ok := view.Redact(v).(view.Table)
	if !ok || len(t.Rows) == 0 || len(t.Columns) < 2 || inner < glanceFlexMin*2 {
		return nil, false
	}
	t, ok = view.MapStrings(t, textclean.Terminal).(view.Table)
	if !ok {
		return nil, false
	}
	rows := evenRows(t)
	for _, r := range rows {
		for i := range r {
			r[i] = oneLine(r[i])
		}
	}
	for i := range t.Columns {
		t.Columns[i].Name = oneLine(t.Columns[i].Name)
	}
	widths := glanceWidths(t, rows)
	if gridWidth(widths) <= inner {
		return nil, false
	}
	kept, flex, cut, ok := glanceKept(t, rows, widths, inner)
	if !ok {
		return nil, false
	}
	glanceShare(kept, flex, cut, widths, inner-glanceSpan(kept, widths, cut))

	lines := []string{glanceLine(t, kept, widths, cut, func(i int) (string, lipgloss.Style) {
		return strings.ToUpper(t.Columns[i].Name), theme.Header
	})}
	for _, row := range rows {
		if len(lines) > most {
			return lines, true
		}
		lines = append(lines, glanceLine(t, kept, widths, cut, func(i int) (string, lipgloss.Style) {
			return row[i], glanceCellStyle(t.Columns[i].Kind, row[i])
		}))
	}
	return append(lines, glanceFooter(t, inner)...), true
}

// lineBreaks is the whitespace that moves a cursor to another line or another
// column, with the spaces around it.
var lineBreaks = regexp.MustCompile(`[ \t]*[\r\n\v\f\t][ \t\r\n\v\f]*`)

// oneLine is a cell on a single line. The renderer lets a cell take several
// lines of a row, which a borderless table has no way to show: a note title
// with a newline in it, free text an agent with a grant can write, put its
// second half at the left edge of the tile where it reads as a line of the
// tile's own.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n\v\f\t") {
		return s
	}
	return lineBreaks.ReplaceAllString(s, " ")
}

// evenRows is every row at exactly one cell per column, the way the renderer
// reads them: a short row is padded and a long one has nothing to be named by.
func evenRows(t view.Table) [][]string {
	rows := make([][]string, len(t.Rows))
	for i, r := range t.Rows {
		cells := make([]string, len(t.Columns))
		copy(cells, r)
		rows[i] = cells
	}
	return rows
}

// glanceWidths is each column's natural width: the widest of its heading and
// its cells.
func glanceWidths(t view.Table, rows [][]string) []int {
	out := make([]int, len(t.Columns))
	for i, c := range t.Columns {
		out[i] = lipgloss.Width(strings.ToUpper(c.Name))
		for _, r := range rows {
			out[i] = max(out[i], lipgloss.Width(r[i]))
		}
	}
	return out
}

// gridWidth is what the renderer's bordered grid would need: every column and
// its two cells of padding, and a border beside each and one to close it.
func gridWidth(widths []int) int {
	n := len(widths) + 1
	for _, w := range widths {
		n += w + 2
	}
	return n
}

// glanceKept picks the columns a glanced table keeps and the ones that give,
// which are cut to fit: the flex column, and a graded column that was squeezed
// rather than dropped. It says false when even the name and the squeezed
// columns do not fit.
func glanceKept(t view.Table, rows [][]string, widths []int, inner int) (kept []int, flex int, cut map[int]bool, ok bool) {
	kept = []int{0}
	for i := 1; i < len(t.Columns); i++ {
		if !saysNothing(rows, i) {
			kept = append(kept, i)
		}
	}
	flex = 0
	for _, i := range kept[1:] {
		if t.Columns[i].Priority == 0 && t.Columns[i].Kind.Textual() && !sparse(t, rows, i) && widths[i] >= glanceProse {
			flex = i
		}
	}
	cut = map[int]bool{flex: true}
	var droppable []int
	for _, tier := range []int{dropSparse, dropPlain, dropTimed, dropGraded} {
		var of []int
		for _, i := range kept[1:] {
			if i != flex && dropTier(t, rows, i) == tier {
				of = append(of, i)
			}
		}
		if tier != dropGraded {
			slices.Reverse(of)
		}
		droppable = append(droppable, of...)
	}
	slices.SortStableFunc(droppable, func(a, b int) int { return t.Columns[b].Priority - t.Columns[a].Priority })
	for glanceSpan(kept, widths, cut) > inner && len(droppable) > 0 {
		next := droppable[0]
		switch {
		case isGraded(t.Columns[next].Kind) && !cut[next] && widths[next] > glanceFlexMin:
			cut[next] = true
		case isGraded(t.Columns[next].Kind) && flex != 0:
			// The prose goes, and the name takes its place as the column that gives.
			kept = slices.DeleteFunc(kept, func(i int) bool { return i == flex })
			delete(cut, flex)
			flex = 0
			cut[flex] = true
		default:
			kept = slices.DeleteFunc(kept, func(i int) bool { return i == next })
			delete(cut, next)
			droppable = droppable[1:]
		}
	}
	if glanceSpan(kept, widths, cut) > inner {
		return nil, 0, nil, false
	}
	return kept, flex, cut, true
}

// How reluctantly a column is dropped, the least first.
const (
	dropSparse = iota // mostly empty: an annotation on a row, not the row
	dropPlain         // says something of every row, and is neither a time nor a verdict
	dropTimed         // says when
	dropGraded        // grades itself
)

func dropTier(t view.Table, rows [][]string, col int) int {
	switch k := t.Columns[col].Kind; {
	case isGraded(k):
		return dropGraded
	case k == view.KindDuration || k == view.KindTimestamp:
		return dropTimed
	case sparse(t, rows, col):
		return dropSparse
	}
	return dropPlain
}

// sparse reports whether fewer than half the rows have anything in a column that
// does not grade itself: a grant's note, which most grants do not have, is on
// the screen for the one that does and costs the other rows nothing, while the
// text of a notebook is on every row and is what the notebook is for.
func sparse(t view.Table, rows [][]string, col int) bool {
	if isGraded(t.Columns[col].Kind) {
		return false
	}
	full := 0
	for _, r := range rows {
		if r[col] != "" {
			full++
		}
	}
	return 2*full < len(rows)
}

// saysNothing reports whether a column tells a glance nothing: empty in every
// row, by the rule a page leaves such a column off by (cli.EmptyColumn), or the
// same in every one of several. A single row is never "the same as the others",
// so a lone grant keeps its columns.
func saysNothing(rows [][]string, col int) bool {
	same := true
	for _, r := range rows {
		if r[col] != rows[0][col] {
			same = false
		}
	}
	return cli.EmptyColumn(rows, col) || (same && len(rows) > 1)
}

func isGraded(k view.ColumnKind) bool { return k == view.KindStatus || k == view.KindUsage }

// glanceSpan is the width a set of columns takes with the ones that give at the
// narrowest they are squeezed to.
func glanceSpan(kept []int, widths []int, cut map[int]bool) int {
	n := glanceGap * (len(kept) - 1)
	for _, i := range kept {
		w := widths[i]
		if cut[i] {
			w = min(w, glanceFlexMin)
		}
		n += w
	}
	return n
}

// glanceShare gives the slack the squeezed columns left back to them, up to
// what each one says: the name first when it is the one that gives, then the
// graded columns, whose reason is worth more than a path, and the prose last.
func glanceShare(kept []int, flex int, cut map[int]bool, widths []int, slack int) {
	order := slices.DeleteFunc(slices.Clone(kept), func(i int) bool { return !cut[i] || (i == flex && flex != 0) })
	if flex != 0 {
		order = append(order, flex)
	}
	for _, i := range order {
		floor := min(widths[i], glanceFlexMin)
		grown := min(widths[i]-floor, slack)
		widths[i], slack = floor+grown, slack-grown
	}
}

// glanceLine is one line of a glanced table: a cell for every kept column,
// padded to the column's width and cut to it where the column gives.
func glanceLine(t view.Table, kept []int, widths []int, cut map[int]bool, cell func(int) (string, lipgloss.Style)) string {
	parts := make([]string, 0, len(kept))
	for _, i := range kept {
		text, style := cell(i)
		if cut[i] {
			text = shorten(text, widths[i])
		}
		pad := strings.Repeat(" ", max(widths[i]-lipgloss.Width(text), 0))
		if rightAligned(t.Columns[i].Kind) {
			parts = append(parts, pad+style.Render(text))
		} else {
			parts = append(parts, style.Render(text)+pad)
		}
	}
	return strings.TrimRight(strings.Join(parts, strings.Repeat(" ", glanceGap)), " ")
}

// rightAligned are the kinds the renderer sets flush right, so a number sits
// over its digits whichever layout draws it.
func rightAligned(k view.ColumnKind) bool {
	switch k {
	case view.KindNumber, view.KindBytes, view.KindPercent, view.KindDuration, view.KindUsage:
		return true
	}
	return false
}

// glanceCellStyle colours what the grid colours: a status or a usage cell by
// what it says, and nothing else.
func glanceCellStyle(k view.ColumnKind, cell string) lipgloss.Style {
	switch k {
	case view.KindStatus:
		return theme.StatusStyle(cell)
	case view.KindUsage:
		return theme.UsageStyle(cell)
	}
	return theme.Plain
}

// glanceFooter is what the renderer puts under a table it drew whole, and a
// glanced one owes the same: rows missing, a cursor to the rest, and the
// warnings a partial or flagged answer carries, which are the lines a reshaping
// must never be the reason somebody does not see.
func glanceFooter(t view.Table, inner int) []string {
	var lines []string
	var more []string
	if t.Total > len(t.Rows) {
		more = append(more, fmt.Sprintf("%d of %s", len(t.Rows), format.CountOf(t.Total, "row")))
	}
	if t.Page != nil && t.Page.Next != "" {
		more = append(more, "more rows after "+t.Page.Next)
	}
	if len(more) > 0 {
		lines = append(lines, theme.Subtle.Render(strings.Join(more, " · ")))
	}
	if len(t.Warnings) > 0 {
		var buf bytes.Buffer
		if err := cli.Render(&buf, view.Sections{Warnings: t.Warnings}, tileRenderOptions(inner)); err == nil {
			lines = append(lines, strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")...)
		}
	}
	return lines
}

// shorten cuts s to n cells: a path in the middle, where its end is the part
// that names the thing, and anything else at the end.
func shorten(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	if pathLike(s) {
		return middleEllipsis(s, n)
	}
	return ansi.Truncate(s, n, "…")
}

// pathLike is a value with a slash in it and no whitespace: a path or a URL,
// which wraps at no place a reader would choose. A log position is not one,
// though it has the same look: the slash joins two numbers, and the middle of a
// position cut out reads as a position that never was.
func pathLike(s string) bool {
	return strings.Contains(s, "/") && !strings.ContainsAny(s, " \t\n") && !logPosition(s)
}

// logPosition is a PostgreSQL write-ahead-log position as it prints, up to
// eight uppercase hex digits, a slash and up to eight more: 0/3000148,
// 16/B374D848.
func logPosition(s string) bool {
	high, low, ok := strings.Cut(s, "/")
	hex := func(part string) bool {
		return part != "" && len(part) <= 8 && !strings.ContainsFunc(part, func(r rune) bool {
			return (r < '0' || r > '9') && (r < 'A' || r > 'F')
		})
	}
	return ok && hex(high) && hex(low)
}

// middleEllipsis cuts s to n cells keeping its start and, more of, its end:
// /private/tmp/…/ux/G1/data/rta/kv.age.
func middleEllipsis(s string, n int) string {
	if n < 5 || lipgloss.Width(s) <= n {
		return ansi.Truncate(s, max(n, 0), "…")
	}
	head := max((n-1)/3, 1)
	tail := n - 1 - head
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, lipgloss.Width(s)-tail, "")
}

// glanceKeyValue keeps each value of a key/value tile to one line: a path cut in
// the middle, and anything else at the end of its last whole word, with an
// ellipsis. The box wrapped a value wider than itself over the lines under it,
// and a tile is cut at the lines its box holds, so a wrapped sentence cost the
// rows after it and could end on the tile's last line in the middle of a
// figure: `warn — pressure, 28.1 of`, with no denominator. The page that enter
// opens has the whole of it.
//
// Left as they are: a secret, which the renderer masks whatever its length; a
// value of several lines, which whoever wrote it laid out; and a log position,
// whose end is digits that would read as another position.
func glanceKeyValue(v view.View, inner int) view.View {
	kv, ok := v.(view.KeyValue)
	if !ok {
		return v
	}
	key := 0
	for _, p := range kv.Pairs {
		key = max(key, lipgloss.Width(p.Key))
	}
	beside, room := inner-key-2, cli.ValueRoom(key+2, inner)
	pairs := slices.Clone(kv.Pairs)
	changed := false
	for i, p := range pairs {
		if slices.Contains(kv.Redacted, p.Key) || strings.Contains(p.Value, "\n") || logPosition(p.Value) {
			continue
		}
		switch {
		// Beside its key whatever the room, as it always was: a path's end
		// is what names it, and that end is on the key's own line.
		case pathLike(p.Value):
			if beside >= glanceFlexMin && lipgloss.Width(p.Value) > beside {
				pairs[i].Value, changed = middleEllipsis(p.Value, beside), true
			}
		case room >= glanceFlexMin && lipgloss.Width(p.Value) > room:
			pairs[i].Value, changed = cutAtWord(p.Value, room), true
		}
	}
	if !changed {
		return v
	}
	kv.Pairs = pairs
	return kv
}

// cutAtWord cuts prose to n cells, ellipsis included, after the last whole word
// that keeps at least half of them, and with no separator left before the
// ellipsis. A cut inside a word leaves a fragment that reads as something: the
// "3" of "36.0 GiB" is a figure. So does a whole figure cut from its unit, "1…"
// of "1 hour ago", which is the word before it that the cut goes back to. A
// value of one long word is cut where it has to be.
func cutAtWord(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	head := ansi.Truncate(s, n-1, "")
	kept := func(at int) bool { return at > 0 && lipgloss.Width(head[:at]) >= (n-1)/2 }
	if !strings.HasPrefix(s[len(head):], " ") && !strings.HasSuffix(head, " ") {
		if at := strings.LastIndexByte(head, ' '); kept(at) {
			head = head[:at]
		}
	}
	for {
		head = strings.TrimRight(head, " ·,;:—–-(")
		at := strings.LastIndexByte(head, ' ')
		if !kept(at) || strings.Trim(head[at+1:], "0123456789.,") != "" {
			break
		}
		head = head[:at]
	}
	if head == "" {
		return ansi.Truncate(s, n, "…")
	}
	return head + "…"
}
