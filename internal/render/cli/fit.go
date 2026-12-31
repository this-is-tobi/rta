package cli

import (
	"slices"
	"strings"
	"unicode"

	"github.com/this-is-tobi/rta/internal/grading"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Layout is the arrangement Fit chooses for a table.
type Layout int

const (
	// LayoutGrid draws the columns side by side under one heading line, a row
	// to a line, or to as many as its values wrap to.
	LayoutGrid Layout = iota
	// LayoutRecords draws a block a row, its title over every other field: what
	// a table is when the columns it cannot give up do not fit side by side.
	LayoutRecords
)

// PlacedColumn is a column Fit draws: its index in the table, the cells it is
// given, and whether it is set flush right, its heading with it.
type PlacedColumn struct {
	Index, Width int
	Right        bool
}

// HiddenColumn is a column Fit leaves off, by name, which the footer under the
// table says: given up for the width, or Empty in every row.
type HiddenColumn struct {
	Name  string
	Empty bool
}

// Plan is how a table is drawn: its layout, the columns it draws in the order
// the table declares them, the ones it leaves off, whether usage cells carry
// their bars, and the cells a row's lead takes before its first column (the
// cursor's gutter, Options.Cursor).
type Plan struct {
	Layout Layout
	Cols   []PlacedColumn
	Hidden []HiddenColumn
	Bars   bool
	Lead   int
	// wrapped and join are what Fate needs of the options the plan was made
	// under: whether a cell keeps its lines and so is never cut to one, and the
	// mark the lines of a cell are joined with where it is not.
	wrapped bool
	join    string
}

// Fate is what a list did with one field of a row it drew.
type Fate int

const (
	// FateWhole is a value drawn as the row has it, in a column the list drew.
	FateWhole Fate = iota
	// FateCut is a value the list cut to its column's width: the one line it
	// draws a row on, with an ellipsis where something was left out.
	FateCut
	// FateHidden is a value whose column the list did not draw: given up for
	// the width, or empty in every row.
	FateHidden
)

// Fate is what the list drawn with p did with the cell of t at row and col, for
// a reader that says so beside the cell when it shows the row whole.
//
// t is the table PlanFor handed back, cleaned and masked as the list measured
// it: a masked cell is as wide as its mask, not as the secret behind it. A cell
// is cut when it is wider than its column once its lines are joined, which is
// how a row of one line draws it, and never when the list let it wrap
// (Options.Wrap), nor when its column asks to be read whole (view.Column.Whole),
// since a value there takes the lines it needs. With no width, and with
// Options.Wide, the list draws every cell at its natural width, and none is cut.
//
// A plan that is records names no width to cut a value to, since a block lays
// a value out by its own room, so none of its fields is cut. The list a host
// draws beside a record is a grid.
func (p Plan) Fate(t view.Table, row, col int) Fate {
	at := slices.IndexFunc(p.Cols, func(c PlacedColumn) bool { return c.Index == col })
	if at < 0 {
		return FateHidden
	}
	if p.wrapped || p.Layout == LayoutRecords || col >= len(t.Columns) || t.Columns[col].Whole ||
		row < 0 || row >= len(t.Rows) || col >= len(t.Rows[row]) {
		return FateWhole
	}
	if measure.Width(oneLine(t.Rows[row][col], p.join)) > p.Cols[at].Width {
		return FateCut
	}
	return FateWhole
}

// PlanFor is the plan the list of the table under section is drawn with, and
// that table, cleaned and masked as the plan measured it (Plan.Fate). False when
// v holds no such table.
//
// The table is found the way a page marks one (prettySections): by the key of
// its section as it is drawn, the first table under it, and none nested in
// another page; or, for a view that is one table, under no key at all. The plan
// is Fit's under the options narrowed for that section, which is what makes it
// the list's own: a sort mark of the section widens its column's heading, and
// the mark of another section does not.
func PlanFor(v view.View, section string, o Options) (Plan, view.Table, bool) {
	var t view.Table
	switch v := v.(type) {
	case view.Table:
		if section != "" {
			return Plan{}, view.Table{}, false
		}
		t = v
	case view.Sections:
		found := false
		for _, item := range v.Items {
			tbl, isTable := item.View.(view.Table)
			key := view.Section{ID: textclean.Terminal(item.ID), Title: textclean.Terminal(item.Title)}.Key()
			if isTable && key == section {
				t, found = tbl, true
				o = o.inSection(key, true)
				break
			}
		}
		if !found {
			return Plan{}, view.Table{}, false
		}
	default:
		return Plan{}, view.Table{}, false
	}
	st := stylesFor(o)
	t, _ = view.Redact(o.clean(t)).(view.Table)
	return fitCleaned(t, st, o.Sorted.at("")), t, true
}

const (
	// columnGap is the space between two columns. Two cells, because with no
	// border between them one space reads as a space inside a value: a
	// column of names beside a column of words ran together into a sentence.
	columnGap = 2
	// cursorLead is the cells before the first column that hold the cursor's
	// marker on its row: glyphs.marker's width in either character set.
	cursorLead = 2
	// minTitle is the least the title is cut to when it has to be cut, on a
	// page: the column a row is read by, below which the rows of a listing
	// stop being told apart.
	minTitle = 20
	// subjectLine is the width a title is given before the columns a table can do without
	// get more than their floors: what the subject of a commit is kept to, and most
	// titles are shorter.
	subjectLine = 72
	// minCut is the least any other column of text is cut to: below it a cut
	// value is its ellipsis and a few cells that say nothing, a stub nobody can
	// read, which is no better than the column gone. A tile gives such a column
	// up (giveUpRanking) rather than draw it narrower, and cuts its title and a
	// grade's reason to no less.
	minCut = 10
	// minID is the least an id is cut to: both its ends and the ellipsis
	// between them (ShapeMiddle), which is what tells one id from the next.
	minID = 12
	// wideLine is the line from which a short figure is kept beside text that is cut
	// for it: a terminal of a hundred columns, less what a pane takes of it for its
	// frame. On a narrower one the ten cells and the gap are most of what a sentence
	// has.
	wideLine = 96
	// leastSaved is the fewest cells a cut is made to save. A cut of one or two
	// spends the ellipsis and the cells it stands for on room no other column
	// notices, and draws a value that is not the one in the row: an eleven-cell
	// LSN cut to ten was `16/B3…D848`, a position that never was.
	leastSaved = 3
	// minWrapped is the narrowest a column of text is wrapped to before the
	// grid stops being worth drawing and the table is drawn as records.
	//
	// Four cells above minWrap rather than equal to it, and the gap is
	// deliberate. minWrap is the point below which wrap() gives up entirely; a
	// column at exactly that width still renders, it just renders one short
	// word per line. This is the point below which the arrangement is worse
	// than the alternative, which arrives first: five columns of prose at
	// sixty cells, at twelve each, read an audit finding as "advisories :
	// GHSA- qw6h-vgh9- j6wx" down a column of syllables.
	minWrapped = minWrap + 4
	// minSqueezed is the least a status is wrapped to, its heading and its
	// first word aside: a verdict and a few words of reason, which a narrow
	// grid can afford where it cannot afford a column of prose.
	minSqueezed = 12
	// maxProtectedToken is the widest single word a wrapped column makes room
	// for. A log position, a WAL segment file name, a short hash, a timestamp
	// is one token that means nothing once it is broken, and 24 cells holds
	// each of them. A longer one is a path, a URL, a digest or a
	// pseudo-version: every renderer breaks those, and a column that kept
	// room for its one long outlier would starve its neighbours (`rta pkg
	// outdated go` drew its pseudo-version over two lines so that the other
	// five columns could keep their headings). Such a token is not ignored
	// by the grid, it is simply the one thing allowed to wrap.
	maxProtectedToken = 24
)

// Fit decides how Render draws t on a page with o: which columns it keeps and
// how wide each is, which it gives up and why, and whether it is a grid or
// records. It is the one layout a table has, and it is pure: the table is
// measured, never changed.
//
// t is measured as Render draws it, cleaned and redacted, so that a masked
// value takes the room its mask does and not the room of the secret.
//
// The rules, in the order they are applied:
//
//   - A choice of columns (Options.Columns) narrows the table to them, in the
//     order chosen, each one it requires kept whatever the width and drawn
//     even empty, and the rest fitted by the rules below. The plan's columns
//     still index t, and a column the choice left out is not named in
//     Hidden: nothing hid it.
//   - On a screen, a column that holds nothing in any row is left off and named,
//     unless it is the title or the column the rows are sorted by.
//   - At no width (a pipe) or with Options.Wide, every other column is drawn at
//     its natural width, whatever the terminal: the terminal is then the one to
//     wrap the line, or `less -S` to scroll it.
//   - Every column has a floor, the least it is drawn at. A figure's is its
//     whole width: a size or a time cut short is a different one. A column
//     that asks to be read whole takes the floor Options.Wrap gives, and is
//     wrapped where the others are cut; one that a cut would save fewer than
//     leastSaved cells of is not cut.
//   - The columns a page never gives up (all but view.Table.DropOrder's, and
//     never the title or the sorted column) are required, but for a long id on a
//     list its host keeps a grid (Options.KeepGrid, longIDs). When their floors
//     do not fit side by side, the table is records; or, for such a host, only
//     the title, the sorted column and the ones asked for are required, and the
//     others are given up as a tile gives them up (giveUpRanking) and named.
//   - The optional ones are admitted in the reverse of the order they are given
//     up in, while each required column still has its natural width beside them
//     and the title half the line: an optional column never squeezes a required
//     one, a digest or a UUID aside (idNeed). The first that does not fit stops
//     the admission, so what is shown is always the front of one ranking, and a
//     wider terminal never shows fewer. On a wide line (wideLine) the first of
//     them is kept where it is a short figure, one no wider than text is ever cut
//     to (minCut), and the sentences and the values that wrap have the room for it
//     (besideFigure): a sentence cut a word shorter still says what it is about,
//     and how long is left says nothing once it is off.
//   - What is left over goes first to a column of names or ids whose values a
//     cut would make alike, until they are told apart. Then to an id somebody
//     types, to the title up to half the line, to a status's reason, to any
//     other id, to the other required text, to the title up to a subject line, and
//     last to the rest of it and the optional columns, each up to its natural width.
//     What a column of paths does not fill of its own, being cut at a directory, is
//     handed on the same way (filledWidths).
//     Nothing is spread past that: a borderless grid has no right edge for a gap to
//     show against.
//
// For a tile (Options.Tile) the same steps run with the changes of giveUpRanking:
// only the title is required, a column that says the same in every row is let in
// last and only whole beside every other one whole (spare), one the table says it can
// do without is let in once every other one is whole beside it, the title with them,
// and has what they leave, the floors may cut a heading, a table is never records, and
// no note names what was left off.
func Fit(t view.Table, o Options) Plan {
	st := stylesFor(o)
	t, _ = view.Redact(o.clean(t)).(view.Table)
	return fitCleaned(t, st, o.Sorted.at(""))
}

// fitCleaned is Fit for a table already cleaned and redacted, which it evens
// and puts on the lines a row is drawn on before it is measured.
func fitCleaned(t view.Table, st styles, sorted SortMark) Plan {
	t.Rows = rowsAsDrawn(t, st)
	return fit(t, st, sorted)
}

// fit is Fit for a table already cleaned, redacted and evened, under the
// styles of the render drawing it.
func fit(t view.Table, st styles, sorted SortMark) Plan {
	if idx := chosen(t, st.columns.names("")); idx != nil {
		return fitChosen(t, idx, st, sorted)
	}
	plan := Plan{Layout: LayoutGrid, wrapped: st.lines, join: st.glyphs.join}
	if st.cursor {
		plan.Lead = cursorLead
	}
	if len(t.Columns) == 0 {
		return plan
	}
	title := t.TitleColumn()
	isSorted := func(i int) bool { return sorted.Column != "" && t.Columns[i].Name == sorted.Column }
	asked := func(i int) bool { return i < len(st.asked) && st.asked[i] }

	// A column that says nothing is noise, and it is width: `rta dashboard
	// list` drew Profile, Section and With empty down all eight of its rows,
	// and at 80 columns that width is what tipped a grid into records. Named
	// under the table, as a column hidden to fit is, so that the reader knows
	// the column exists and had nothing in it rather than wondering whether
	// it was ever there.
	//
	// On a screen only, the rule Options.Screen gives the empty sentence: a
	// pipe's grid is the one a script that reads columns by position was
	// written against, and a column that came and went with what was in it
	// would move every column after it. Not the title, which is what the row
	// is read by, nor the one the rows are sorted by, and not in a table with
	// no rows, where every column is empty and the headings are what says
	// what would be there. Nor with --wide, which asked for every column, nor
	// for a column somebody asked for (ColumnChoice).
	//
	// A tile leaves the same off, and sets one more aside: a column that holds the
	// same in every one of several rows (sameInEveryRow). What a box that is a third
	// of a screen has room for is what tells the rows apart, so "open" down a list of
	// open notes takes no cell from another column. It is on a tile that has the cells
	// to spare (spare): off it whatever the room, a wide panel of databases that are
	// all well was three names beside forty empty cells, and nothing on it said that
	// they were well. Neither is named, since a tile has nowhere to say it.
	left := make([]bool, len(t.Columns))
	same := make([]bool, len(t.Columns))
	var shown []int
	var blank []HiddenColumn
	for i, c := range t.Columns {
		movable := i != title && !isSorted(i) && !asked(i)
		switch {
		case st.screen && !st.wide && len(t.Rows) > 0 && movable && EmptyColumn(t.Rows, i):
			left[i] = true
			if !st.tile {
				blank = append(blank, HiddenColumn{Name: c.Name, Empty: true})
			}
			continue
		case st.tile && !st.wide && movable && sameInEveryRow(t.Rows, i):
			left[i], same[i] = true, true
			continue
		}
		shown = append(shown, i)
	}
	// The columns given up for the width are said first, and the empty ones
	// after them: the first are what a reader is missing, the others what
	// they are not.
	done := func() Plan {
		plan.Hidden = append(plan.Hidden, blank...)
		return plan
	}
	headers := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		headers[i] = heading(c, sorted, st.glyphs)
	}
	natural := naturalWidths(t.Rows, headers)
	place := func(cols []int, widths []int) []PlacedColumn {
		out := make([]PlacedColumn, len(cols))
		for n, i := range cols {
			out[n] = PlacedColumn{Index: i, Width: widths[i], Right: rightAligned(t.Columns[i].Kind)}
		}
		return out
	}
	// A bar beside every usage number, when the table drawn with them at its
	// natural width still fits the screen. On a screen only: what a pipe
	// receives is what a script parses, and a bar is not a number. And only
	// whole: a bar is the first thing a narrow terminal gives up, before a
	// column and before the grid, because the number it stands beside says
	// the same thing and the column it would have cost says something else.
	bars := func(cols []int) []int {
		if !st.screen || st.width <= 0 {
			return nil
		}
		barred, ok := usageBars(t, st.glyphs)
		if !ok {
			return nil
		}
		widths := naturalWidths(barred, headers)
		if spanOf(cols, widths, plan.Lead) > st.width {
			return nil
		}
		return widths
	}

	if st.width <= 0 || st.wide {
		shown = append(shown, spare(t, same, title)...)
		slices.Sort(shown)
		widths := natural
		if barred := bars(shown); barred != nil {
			widths, plan.Bars = barred, true
		}
		plan.Cols = place(shown, widths)
		return done()
	}

	floor := floors(t, headers, natural, st, title)
	var optional, required []int
	var isOptional []bool
	giveUp := func(order []int) {
		optional, required, isOptional = slices.DeleteFunc(order, asked), nil, make([]bool, len(t.Columns))
		for _, i := range optional {
			isOptional[i] = true
		}
		for _, i := range shown {
			if !isOptional[i] {
				required = append(required, i)
			}
		}
	}
	var order, ranks []int
	if st.tile {
		order, ranks = giveUpRanking(t, left, title)
	} else {
		order = dropRanking(t, left, isSorted, title)
		if st.keepGrid {
			order = append(order, longIDs(t, left, isSorted, title, natural)...)
		}
	}
	giveUp(order)
	// short says the columns the table cannot do without do not fit, and that
	// its host would rather have the list without some of them than a block a
	// row (Options.KeepGrid).
	short := !st.tile && st.keepGrid && len(t.Rows) > 1 && spanOf(required, floor, plan.Lead) > st.width
	if short {
		order, _ = giveUpRanking(t, left, title)
		giveUp(slices.DeleteFunc(order, isSorted))
	}

	if spanOf(required, floor, plan.Lead) > st.width {
		if st.tile {
			// Every other column goes and the title is cut to what is left of the
			// line: the box is what it is, and a block a row would be the whole
			// of it for one row.
			widths := slices.Clone(natural)
			widths[title] = max(st.width-plan.Lead, 1)
			plan.Cols = place([]int{title}, widths)
			return done()
		}
		plan.Layout = LayoutRecords
		plan.Cols = place(shown, natural)
		return done()
	}

	// need is what a required column is owed before any optional one is let
	// in: its natural width, and for the title no more than half the line.
	// Half and not all of it, so that a title as long as the line does not
	// keep every optional column off it; and no less, so that the columns let
	// in beside it never leave the name of a row a stub. It grows by half a
	// cell for every cell the terminal does, which is what keeps admission
	// monotone: a cell more of width is never a column less.
	need := make([]int, len(t.Columns))
	copy(need, natural)
	need[title] = min(natural[title], max(floor[title], st.width/2))
	for i, c := range t.Columns {
		if c.Role == view.RoleID && i != title {
			need[i] = idNeed(natural[i], floor[i])
		}
	}
	// A tile lets a grading column take the title's half of the line down to the
	// title's floor, which nothing else is let: a glance is for a verdict, and a
	// verdict kept beside a title cut shorter says more than a title kept whole
	// beside none. That is also what "squeezed to its floor before it goes" asks:
	// the floor is the verdict's own, and a column the title's share keeps out is
	// dropped without ever having been squeezed.
	//
	// A column the table says it can do without (view.Column.Priority) is the other
	// way about, and is owed nothing until every other one is whole, the title with
	// them: the number of a note is for the next command, which nobody types from a
	// dashboard, and its four cells were the end of the title; and how often an event
	// was seen is no use beside half of what happened. lacking is what the columns let
	// in so far are short of that. A page lets one in beside half the line of title,
	// where the number is read, and says what it left off.
	give, lacking := 0, 0
	if st.tile {
		give, lacking = need[title]-floor[title], natural[title]-need[title]
	}
	admitted := map[int]bool{}
	kept := append([]int(nil), required...)
	used := spanOf(required, need, plan.Lead)
	// Short of room for what the table requires, the columns let in are still
	// that: each beside the title at its floor, as they all are a few cells
	// wider, and not beside half the line of it.
	if short {
		used = spanOf(required, floor, plan.Lead)
	}
	for n := len(optional) - 1; n >= 0; n-- {
		i := optional[n]
		room := st.width - used - columnGap - floor[i]
		if st.tile {
			switch ranks[i] {
			case giveGraded:
				room += give
			case giveDeclared:
				room -= lacking
			}
		}
		if room < 0 {
			break
		}
		if st.tile && ranks[i] != giveDeclared {
			lacking += natural[i] - floor[i]
		}
		used += columnGap + floor[i]
		admitted[i] = true
		kept = append(kept, i)
	}
	if len(admitted) == 0 && len(optional) > 0 && !short && st.width >= wideLine {
		figure := optional[len(optional)-1]
		if held := besideFigure(t, required, figure, floor, need, natural, title, plan.Lead, st); held != nil {
			admitted[figure], floor = true, held
			kept = append(kept, figure)
		}
	}
	every := len(admitted) == len(optional)
	if every {
		// Measured with the bars where the table has any, and so whether or not the
		// line has room for them: a column that says nothing new costs no row its bar,
		// and one more cell never takes the column off again for a bar.
		whole := natural
		if barred, ok := usageBars(t, st.glyphs); ok && slices.Contains(same, true) {
			whole = naturalWidths(barred, headers)
		}
		for _, i := range spare(t, same, title) {
			if spanOf(append(kept, i), whole, plan.Lead) > st.width {
				break
			}
			admitted[i] = true
			kept = append(kept, i)
		}
	}
	// In the order the table declares them, which is the order a grid draws
	// them in: a column given up and let back in comes back to its place,
	// not to the end of the line.
	slices.Sort(kept)
	for _, i := range shown {
		// An optional column with nothing in any row, off a screen, is given up
		// first and is not named: nothing was lost with it. Nor is any a tile
		// gives up, whatever is in it.
		if isOptional[i] && !admitted[i] && !st.tile && !EmptyColumn(t.Rows, i) {
			plan.Hidden = append(plan.Hidden, HiddenColumn{Name: t.Columns[i].Name})
		}
	}

	if every {
		if barred := bars(kept); barred != nil {
			plan.Bars = true
			plan.Cols = place(kept, barred)
			return done()
		}
	}
	// And each is owed its share of what is left over, as a required column is.
	if short {
		admitted = nil
	}
	plan.Cols = place(kept, allocate(t, kept, admitted, floor, need, natural, title, st.width-spanOf(kept, floor, plan.Lead), st))
	return done()
}

// fitChosen is fit for a table narrowed to the columns idx a person chose, in
// their order: laid out as the narrowed table is, the columns of it the choice
// requires (ColumnChoice.Require) kept whatever the width and the others
// fitted as any column is, and its columns placed by their index in t.
//
// In t and not in the narrowed copy, so that a plan says the same thing about
// the table it was asked about whatever was chosen: a reader of it maps a
// column back to the table it holds by index, and the copy is gone once the
// plan is made.
func fitChosen(t view.Table, idx []int, st styles, sorted SortMark) Plan {
	names, all := st.columns.required("")
	required := chosen(t, names)
	st.asked = make([]bool, len(idx))
	for n, i := range idx {
		st.asked[n] = all || slices.Contains(required, i)
	}
	st.columns = nil
	plan := fit(pick(t, idx), st, sorted)
	for n, c := range plan.Cols {
		plan.Cols[n].Index = idx[c.Index]
	}
	return plan
}

// idNeed is what an id is owed before any optional column is let in, natural
// being its whole width and floor what it is cut to: the whole of one short
// enough to be read off the screen and typed into the next command, since cut in
// its middle it names nothing. A digest or a UUID is only ever copied, and at its
// whole width would keep every optional column off a narrow page to do it.
func idNeed(natural, floor int) int {
	if natural <= maxProtectedToken {
		return natural
	}
	return floor
}

// allocate hands the slack a grid has over its floors to the columns kept,
// in the order of who is owed it first, and gives back every column's width.
//
// An id somebody types first, whole (idNeed). Then the title, to half the line,
// because it is what a row is read by. Then a status's reason after its verdict,
// and any other id, both what a person acts on. Then the other required text, in
// equal shares and not in proportion: neither the column with a forty-character
// outlier nor the one with a sentence has a better claim to the last cell. Then
// the title to the width of a subject line (subjectLine), since it is the last long
// column a cut should reach. And last the rest of it and the optional columns, which
// were let in at their floors, in equal shares: given to the title alone, one title of
// two hundred characters kept every one of them a stub in every row, on any terminal.
// A status or an id the table can do without is one of those: what lets it in is that the
// required text is whole beside it, and its reason before that text cut what it had waited
// for. On a tile they come after the title too, which is whole there before one is let in.
//
// What a column of paths was given and none of its cells reaches is then handed on, in
// the same order (filledWidths).
//
// Ahead of all of them, where values are cut rather than wrapped, a column that
// rows are told apart by (tellsRows) whose values a cut would make alike, up to the width that tells
// them apart (apartAt): two files cut to one text are one file on the screen,
// and the row a person acts on is the one they read. Ahead of the title's half
// of the line too, and for an optional id as for a required name: it is the one
// place an optional column is given room before a required one, because a
// title cut shorter still says which row it is and an id read twice does not.
//
// Seldom needed, since a cut shows what tells two values apart wherever there is
// room for it beside what the value is read by (distinct.cut): it is for a column too
// narrow for both.
//
// Where the slack cannot tell a column's values apart, the column is given all
// it can have, and two of its values still read alike. That is not refused or
// turned into records: what is cut is the drawing, and the value a row's
// action, its page and a copy read is the row's own, whole.
func allocate(t view.Table, kept []int, admitted map[int]bool, floor, need, natural []int, title, slack int, st styles) []int {
	widths := make([]int, len(t.Columns))
	copy(widths, floor)
	grow := func(cols []int, to []int) {
		for slack > 0 {
			grew := false
			for _, i := range cols {
				if slack > 0 && widths[i] < to[i] {
					widths[i]++
					slack--
					grew = true
				}
			}
			if !grew {
				return
			}
		}
	}
	var status, ids, text, extra, last []int
	for _, i := range kept {
		c := t.Columns[i]
		switch {
		case i == title:
		case admitted[i] && c.Priority > 0 && st.tile:
			last = append(last, i)
		case admitted[i] && c.Priority > 0:
			extra = append(extra, i)
		case c.Kind == view.KindStatus || c.Kind == view.KindUsage:
			status = append(status, i)
		case c.Role == view.RoleID:
			ids = append(ids, i)
		case admitted[i]:
			extra = append(extra, i)
		default:
			text = append(text, i)
		}
	}
	subject := slices.Clone(natural)
	subject[title] = min(natural[title], max(need[title], subjectLine))
	apart := make([]int, len(t.Columns))
	var alike []int
	for _, i := range kept {
		if st.wraps(t.Columns[i]) || !tellsRows(t.Columns, i, title) || floor[i] >= natural[i] {
			continue
		}
		if apart[i] = apartAt(t.Rows, i, t.Columns[i], floor[i], natural[i], st.ascii); apart[i] > floor[i] {
			alike = append(alike, i)
		}
	}
	grow(alike, apart)
	share := func(need, subject, natural []int) {
		grow(ids, need)
		grow([]int{title}, need)
		grow(status, natural)
		grow(ids, natural)
		grow(text, natural)
		grow([]int{title}, subject)
		grow(append(extra, title), natural)
		grow(last, natural)
	}
	share(need, subject, natural)

	filled := filledWidths(t, kept, widths, floor, natural, st)
	need, subject, natural = slices.Clone(need), slices.Clone(subject), slices.Clone(natural)
	for _, i := range kept {
		if filled[i] < widths[i] {
			slack += widths[i] - filled[i]
			widths[i], need[i], subject[i], natural[i] = filled[i], filled[i], filled[i], filled[i]
		}
	}
	share(need, subject, natural)
	return widths
}

// filledWidths is what each column needs of the width it was given for its cells to
// be drawn as they are at that width, which is less only for a column of paths or URLs.
// One is cut at its directories, so a column of them can end in cells that none
// reaches: ten of fifty-five, beside a sentence that was cut for want of them. The
// column keeps them where no other sort of column is cut, there being none to hand
// them to, and where cutting to what is left would change what a cell shows. Its
// heading is counted with its cells, and the floor, which on a page is the heading with
// the mark of a sort; a tile's floor is no promise of one, and one that fitted there is
// not cut for this.
//
// It reads a column's cells once more, and stops at the first that fills it, which in
// a long list is soon.
func filledWidths(t view.Table, kept, widths, floor, natural []int, st styles) []int {
	filled := slices.Clone(widths)
	var paths []int
	wanted := false
	for _, i := range kept {
		switch {
		case widths[i] >= natural[i] || st.wraps(t.Columns[i]):
		case cutsPathsOnly(t, i, widths[i]):
			paths = append(paths, i)
		default:
			wanted = true
		}
	}
	if !wanted {
		return filled
	}
	cells := newCuts(t, t.Rows, st.ascii)
	for _, i := range paths {
		n := max(filledBy(cells, i, widths[i]), floor[i], textWidth(t.Columns[i].Name))
		if n < widths[i] && cutsAlike(cells, i, widths[i], n) {
			filled[i] = n
		}
	}
	return filled
}

// cutsPathsOnly reports whether every cell of column i that is wider than width is a
// path or a URL.
func cutsPathsOnly(t view.Table, i, width int) bool {
	return !slices.ContainsFunc(t.Rows, func(row []string) bool {
		if textWidth(row[i]) <= width {
			return false
		}
		shape := ShapeOf(t.Columns[i], row[i])
		return shape != ShapePath && shape != ShapeURL
	})
}

// filledBy is the width of the widest cell of column i cut to width, read no further
// than the first that fills it.
func filledBy(cells *cuts, i, width int) int {
	widest := 0
	for _, row := range cells.rows {
		if widest = max(widest, textWidth(cells.cell(i, row[i], width))); widest == width {
			break
		}
	}
	return widest
}

// cutsAlike reports whether every cell of column i is drawn the same cut to either of
// two widths.
func cutsAlike(cells *cuts, i, a, b int) bool {
	return !slices.ContainsFunc(cells.rows, func(row []string) bool {
		return cells.cell(i, row[i], a) != cells.cell(i, row[i], b)
	})
}

// tellsRows reports whether rows are told apart by column i of a table titled by the
// column title: one that names them, or the first, which a reader begins each row
// with. Two pods of one name are told apart by the namespace in front of it, which
// is no title and which its producer may declare no name of the row either.
func tellsRows(columns []view.Column, i, title int) bool {
	return i == 0 || names(columns[i], i == title)
}

// names reports whether c is a column a row is told from the others by, whose
// values two rows sharing would be a mistake to read: the title (title), a
// name, and an id.
func names(c view.Column, title bool) bool {
	return title || c.Kind == view.KindName || c.Role == view.RoleID
}

// besideFigure is the least each column is drawn at with the short figure of column i
// kept beside the required ones on a wide line, or nil where i is no such figure or
// there is no room for it. What it takes is taken from the columns that still say what
// they say with less (givesWords); every other one is held at the width it would have
// had without the figure, whole or cut.
func besideFigure(t view.Table, required []int, i int, floor, need, natural []int, title, lead int, st styles) []int {
	if !fixedWidth(t.Columns[i].Kind) || floor[i] > minCut {
		return nil
	}
	without := allocate(t, required, nil, floor, need, natural, title, st.width-spanOf(required, floor, lead), st)
	held := slices.Clone(floor)
	for _, c := range required {
		if !givesWords(t, c, floor[c], c == title, st) {
			held[c] = without[c]
		}
	}
	if spanOf(required, held, lead)+columnGap+held[i] > st.width {
		return nil
	}
	return held
}

// givesWords reports whether column i of t, drawn at its floor, still says what its
// values say. A sentence does, being read from its first word, and so does a value
// that wraps in its cell. A path, a URL or an id that has to be cut does not, declared
// as a name or not: which environment a key is in is as often in the middle of it. Nor
// does what a row is told by, a figure or a grade.
func givesWords(t view.Table, i, floor int, title bool, st styles) bool {
	c := t.Columns[i]
	if names(c, title) || fixedWidth(c.Kind) || c.Kind == view.KindStatus || c.Kind == view.KindUsage {
		return false
	}
	return st.wraps(c) || !slices.ContainsFunc(t.Rows, func(row []string) bool {
		return i < len(row) && textWidth(row[i]) > floor && ShapeOf(c, row[i]) != ShapeEnd
	})
}

// apartAt is the width from from to to at which no two different values of
// column col are cut to the same text (distinct.cut), to being a width at which none
// is cut at all, and from where that already tells them apart. It is found by
// halving, which takes a few passes over the values and not one for every cell
// between the two, and which leans on a wider cut being no worse at telling values
// apart than a narrower one. Where a shape breaks that (a prose cut goes back to
// the last whole word, so a cell more can cut at the same word), what halving
// finds is still a width at which the values are told apart, if not always the
// least one.
func apartAt(rows [][]string, col int, c view.Column, from, to int, ascii bool) int {
	values := distinctOf(valuesOf(rows, col), c, ascii)
	apart := func(width int) bool { return len(alike(values.cut(width))) == 0 }
	if apart(from) {
		return from
	}
	for to-from > 1 {
		if mid := (from + to) / 2; apart(mid) {
			to = mid
		} else {
			from = mid
		}
	}
	return to
}

// floors is the least each column of t is drawn at in a grid.
//
// A figure is never less than its whole: a size or a time cut short or broken
// in two reads as a different one, so a column of them is as wide as it will
// ever be before any text is given less. No floor is under the column's
// heading either, which is never cut: a heading is how a column is found.
//
// The rest depends on whether values wrap inside their column or are cut to
// one line (styles.wraps): every column under Options.Wrap, and otherwise a
// column that asks to be read whole. Wrapped, a column of text is never
// narrower than minWrapped, below which a grid of prose is a column of
// syllables, nor than its widest word up to maxProtectedToken, since a word
// broken in half is a different one: a position or a WAL file name drawn over
// two lines reads as two values, and nothing on the screen says where the
// break was. A status keeps the same words whole and wraps its reason down to
// minSqueezed. Cut, the title keeps minTitle, an id minID, a status its verdict
// (verdictWidths) and the ellipsis after it, and any other text minCut; and a column whose
// floor would save fewer than leastSaved cells of its natural width is not cut
// at all.
//
// On a tile the title keeps minCut like any other text, since a box a third of
// a screen wide has no room to hold a name at twenty, and the heading is no
// floor: a column kept at its floor is kept for what is in it, and its heading
// is cut with it. A figure's floor is its natural width, heading included, so
// that a column of figures is never the one that is cut.
func floors(t view.Table, headers []string, natural []int, st styles, title int) []int {
	var words, verdicts []int
	if slices.ContainsFunc(t.Columns, st.wraps) {
		words = unbreakableWidths(t.Rows, headers)
	}
	if !st.wrap {
		verdicts = verdictWidths(t.Rows, t.Columns)
	}
	ell := measure.Width(st.glyphs.ellipsis)
	out := make([]int, len(t.Columns))
	for i, c := range t.Columns {
		var f int
		graded := c.Kind == view.KindStatus || c.Kind == view.KindUsage
		wraps := st.wraps(c)
		switch {
		case fixedWidth(c.Kind):
			f = natural[i]
		case wraps && graded:
			f = max(minSqueezed, words[i])
		case wraps:
			f = max(minWrapped, words[i])
		case graded:
			f = max(minCut, verdicts[i]+ell)
		case i == title && st.tile:
			f = minCut
		case i == title:
			f = minTitle
		case c.Role == view.RoleID:
			f = minID
		default:
			f = minCut
		}
		if !st.tile {
			f = max(f, measure.Width(headers[i]))
		}
		out[i] = min(natural[i], f)
		if !wraps && natural[i]-out[i] < leastSaved {
			out[i] = natural[i]
		}
	}
	return out
}

// dropRanking is the columns a page may give up for its width, first to go
// first: an optional column off a screen that holds nothing in any row, then
// view.Table.DropOrder's. Never the title, the sorted column, or a column already
// left off (left).
//
// A page gives up nothing else while it can. A column that declares no priority
// is one its table says it cannot do without (view.Column.Priority), and a page
// that cannot fit those is drawn as records, which keep every one of them, or
// gives those up too where its host shows a row whole (Options.KeepGrid).
//
// An id is one of those. It was the first to go after the declared ones, as what
// a program keys the row on, and it is as often what a person types: the number
// `rta agent log <seq>` opens was given up to keep a long record whole beside it,
// and the list then named twenty calls and no way to any of them. A host whose
// keys take the id from the row has less use for a long one (longIDs).
func dropRanking(t view.Table, left []bool, isSorted func(int) bool, title int) []int {
	droppable := func(i int) bool { return i != title && !left[i] && !isSorted(i) }
	var said, silent []int
	for _, i := range t.DropOrder() {
		switch {
		case !droppable(i):
		case EmptyColumn(t.Rows, i):
			silent = append(silent, i)
		default:
			said = append(said, i)
		}
	}
	return append(silent, said...)
}

// longIDs is the declared ids, from the right, that a list whose rows are acted on
// where they are drawn (Options.KeepGrid) gives up after every column that declares
// a priority: those wider than an id is cut to (minID). Nobody types one there,
// and a deploy's ULID took the reason of its status off the line it was read on.
// A shorter one is how a row is spoken of, note 12 or call 41, and costs little.
func longIDs(t view.Table, left []bool, isSorted func(int) bool, title int, natural []int) []int {
	var out []int
	for i := len(t.Columns) - 1; i >= 0; i-- {
		c := t.Columns[i]
		if c.Role == view.RoleID && c.Priority == 0 && i != title && !left[i] && !isSorted(i) && natural[i] > minID {
			out = append(out, i)
		}
	}
	return out
}

// How reluctantly a column is given up where only the title is held on to, the
// least first.
const (
	giveDeclared = iota // the table says it can do without it (view.Column.Priority)
	giveID              // what a program keys a row on: its actions here take it from the row, and no one types it
	giveSparse          // mostly empty: an annotation on a row, not the row
	givePlain           // says something of every row, and is neither a figure, a time nor a verdict
	giveMetric          // a figure
	giveTimed           // says when
	giveGraded          // grades itself
)

// giveUpRanking is every column but the title, first to go first: what a tile
// gives up for its width, and a list kept a grid (Options.KeepGrid). Only the
// title is kept whatever the room: each is read down its rows, and the one thing
// that cannot do without is which row is which.
//
// Which columns survive when there is not room for all of them is decided from
// the table alone, by rules a reader can predict. A column that says nothing
// is already off (fit): empty in every row, or on a tile the same in every row
// of several, which has no part in this and is let in after all of it (spare).
// Then the ones the table said it can do without, by their priority
// (view.Table.DropOrder). Then the ids, which a program keys a row on and the
// title is what a person reads the row by. Then the mostly empty ones, which
// are an annotation on a row and not the row (sparse). Then the plain ones,
// last to first, because the columns at the end of a table are the secondary
// facts: the rightmost of them is the first to go, whatever is in it, and each
// is cut to its floor before it is given up at all. Then the figures, then the
// ones that say when (a duration, a timestamp), and last of all the ones that
// grade themselves (a status, a usage): what a list is glanced at for is a
// verdict.
//
// A column that grades is cut the same way before it goes, to its floor. Its
// first word is the verdict and the rest is its reason, and one host that did
// not answer put eighty-five cells of reason in the column of every row of a
// tile, which took the verdict of the hosts that did off the screen with it.
// So the reason is cut to ten cells, the cell keeping the colour its first word
// gave it, and the text goes before the verdict does: a path is what a box
// gives up when it cannot hold the path and the grade.
//
// Within a rank the rightmost goes first, and the order a table's priorities
// give is view.Table.DropOrder's: the highest first, and the rightmost of those.
//
// ranks is each column's rank, for the ones that are in the order.
func giveUpRanking(t view.Table, left []bool, title int) (order, ranks []int) {
	ranks = make([]int, len(t.Columns))
	for i := len(t.Columns) - 1; i >= 0; i-- {
		if i != title && !left[i] {
			order = append(order, i)
			ranks[i] = giveUpRank(t, i)
		}
	}
	inorder.By(order, func(a, b int) int {
		if ranks[a] != ranks[b] {
			return ranks[a] - ranks[b]
		}
		return t.Columns[b].Priority - t.Columns[a].Priority
	})
	return order, ranks
}

// giveUpRank is how reluctantly column i of t is given up: one of the constants
// above, the least first.
func giveUpRank(t view.Table, i int) int {
	switch c := t.Columns[i]; {
	case c.Priority > 0:
		return giveDeclared
	case c.Role == view.RoleID:
		return giveID
	case c.Kind == view.KindStatus || c.Kind == view.KindUsage:
		return giveGraded
	case c.Kind == view.KindDuration || c.Kind == view.KindTimestamp:
		return giveTimed
	case sparse(t.Rows, i):
		return giveSparse
	case fixedWidth(c.Kind):
		return giveMetric
	}
	return givePlain
}

// sparse reports whether fewer than half the rows have anything in column col:
// a grant's note, which most grants do not have, is on the screen for the one
// that does and costs the other rows a column of nothing, while the text of a
// notebook is on every row and is what the notebook is for.
func sparse(rows [][]string, col int) bool {
	full := 0
	for _, row := range rows {
		if !NoValue(row[col]) {
			full++
			if 2*full >= len(rows) {
				return false
			}
		}
	}
	return 2*full < len(rows)
}

// sameInEveryRow reports whether column col holds the same in every one of
// several rows. A single row is never "the same as the others", so a lone grant
// keeps its columns: there is nothing for it to be like.
func sameInEveryRow(rows [][]string, col int) bool {
	if len(rows) < 2 {
		return false
	}
	for _, row := range rows[1:] {
		if row[col] != rows[0][col] {
			return false
		}
	}
	return true
}

// spare is the columns among same, the ones that hold the same in every row, that a
// tile lets in with the cells no other column has a use for, the first to be let in
// first: the reverse of the order a tile gives columns up in (giveUpRanking), so what
// grades is before what only names. One the table says it can do without is not
// among them, which is off for a reason of its own.
func spare(t view.Table, same []bool, title int) []int {
	if !slices.Contains(same, true) {
		return nil
	}
	others := make([]bool, len(same))
	for i := range same {
		others[i] = !same[i] || t.Columns[i].Priority > 0
	}
	order, _ := giveUpRanking(t, others, title)
	slices.Reverse(order)
	return order
}

// spanOf is the cells the columns cols take side by side at widths, with the
// gaps between them and the lead before them.
func spanOf(cols []int, widths []int, lead int) int {
	if len(cols) == 0 {
		return lead
	}
	n := lead + columnGap*(len(cols)-1)
	for _, i := range cols {
		n += widths[i]
	}
	return n
}

// fixedWidth reports the kinds whose values are never cut or wrapped where a
// layout can help it (ShapeWhole).
func fixedWidth(k view.ColumnKind) bool {
	switch k {
	case view.KindNumber, view.KindBytes, view.KindPercent, view.KindDuration, view.KindTimestamp:
		return true
	}
	return false
}

// rightAligned reports the kinds a grid sets flush right, heading included: a
// figure, whose digits line up by their place. A usage too, which is a number
// as well as a grade.
func rightAligned(k view.ColumnKind) bool {
	switch k {
	case view.KindNumber, view.KindBytes, view.KindPercent, view.KindDuration, view.KindUsage:
		return true
	}
	return false
}

// evenRows is every row of t at exactly one cell per column.
//
// view.Redact truncates a row longer than Columns itself (a cell past the last
// one has no name to mask it by, and used to reach every renderer in clear
// regardless), so a row here is never longer than its columns; what is left is
// padding a row that came back shorter, which view.Redact leaves alone since a
// missing cell is not a redaction question.
func evenRows(t view.Table) [][]string {
	rows := make([][]string, len(t.Rows))
	for i, row := range t.Rows {
		cells := make([]string, len(t.Columns))
		copy(cells, row)
		rows[i] = cells
	}
	return rows
}

// rowsAsDrawn is every row of t at one cell per column (evenRows), and each
// cell on one line where a row is drawn on one: its lines joined by
// glyphs.join, the mark a footer parts its parts with. A column that wraps
// keeps its lines (styles.wraps), a role's grants one to a line of the cell,
// and so does every column where Options.Wrap asked for them (styles.lines).
//
// Joined before the table is measured and not as a cell is drawn, so that a
// column is as wide as the text it shows: measured by its widest line, a cell
// of three grants would be cut at what was taken for its whole width, even at
// no width at all, where nothing is cut. A line break left in it would start a
// line that reads as a row of its own, with no border to say it is not. Each
// line is trimmed, and an empty one dropped, since what was its indentation or
// a blank line between two paragraphs is a run of spaces or a mark beside
// nothing once it is joined.
//
// A tab is the blanks it stands for (spread) at no width too, where a grid is
// drawn all the same: left in, it is no cell of its column and pushes the ones
// after it out of theirs.
//
// A cell with nothing in it is drawn as nothingHere.
func rowsAsDrawn(t view.Table, st styles) [][]string {
	rows := evenRows(t)
	for i, c := range t.Columns {
		joined := !st.lines && !st.wraps(c)
		for _, row := range rows {
			if joined {
				row[i] = oneLine(row[i], st.glyphs.join)
			}
			row[i] = spread(row[i])
			if !st.asWritten {
				row[i] = orNothingHere(row[i])
			}
		}
	}
	return rows
}

// oneLine is cell with its lines joined by join, each trimmed and the empty
// ones left out.
func oneLine(cell, join string) string {
	if !strings.Contains(cell, "\n") {
		return cell
	}
	var parts []string
	for _, line := range strings.Split(cell, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, join)
}

// textWidth is measure.Width with a way past it for what nearly every cell
// is: printable ASCII is as wide as it is long, and anything else, an escape
// sequence or a wide character, is measured. A layout asks for the width of
// every cell of a table each time it is drawn, and measuring a character at a
// time is most of what a long list's tile costs.
func textWidth(s string) int {
	if printable(s) {
		return len(s)
	}
	return measure.Width(s)
}

// printable reports whether s is printable ASCII, a cell a byte.
func printable(s string) bool {
	for i := range len(s) {
		if c := s[i]; c < ' ' || c >= 0x7f {
			return false
		}
	}
	return true
}

// naturalWidths is each column's width with nothing cut or wrapped: the
// widest of its heading and its cells, a cell of several lines by its widest.
func naturalWidths(rows [][]string, headers []string) []int {
	out := make([]int, len(headers))
	for i, h := range headers {
		out[i] = textWidth(h)
		for _, row := range rows {
			if i < len(row) {
				out[i] = max(out[i], textWidth(row[i]))
			}
		}
	}
	return out
}

// unbreakableWidths is, per column, the widest run of characters with no space
// in it that is no wider than maxProtectedToken, a heading's included. A cell
// wraps at spaces, so that run is the narrowest the column can be drawn
// without splitting a word in half.
func unbreakableWidths(rows [][]string, headers []string) []int {
	out := make([]int, len(headers))
	widest := func(i int, cell string) {
		for _, word := range strings.Fields(cell) {
			if w := measure.Width(word); w <= maxProtectedToken {
				out[i] = max(out[i], w)
			}
		}
	}
	for i, h := range headers {
		widest(i, h)
		for _, row := range rows {
			if i < len(row) {
				widest(i, row[i])
			}
		}
	}
	return out
}

// verdictWidths is, per graded column, the widest verdict of a cell, which a cut
// never reaches into (ShapeVerdict): the phrase it opens with, "WARN today", or
// its first word where that phrase is a sentence (maxPhrase). The others are left
// at nothing, since nothing reads a verdict there.
func verdictWidths(rows [][]string, columns []view.Column) []int {
	out := make([]int, len(columns))
	for i, c := range columns {
		if c.Kind != view.KindStatus && c.Kind != view.KindUsage {
			continue
		}
		for _, row := range rows {
			if i >= len(row) {
				continue
			}
			cell := strings.TrimLeftFunc(row[i], unicode.IsSpace)
			out[i] = max(out[i], textWidth(cell[:firstWord(cell)]))
			if verdict, _ := grading.Split(cell); textWidth(verdict) <= maxPhrase {
				out[i] = max(out[i], textWidth(verdict))
			}
		}
	}
	return out
}
