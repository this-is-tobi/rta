package tui

import (
	"cmp"
	"slices"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Where a tile opens for somebody the attention line brought to it (strip.go).
//
// The line says "orbit-mail failed" and leads to the tile that says it, and the page
// enter opens from there is the whole answer: the row the line was about is one of
// sixty, and below the pane as often as not. So the page opens with its cursor on that
// row (soughtIn), scrolled into sight.
//
// **Only for somebody the line brought there**: `!`, a click on an item of it or an
// item's entry in the command list. A tile reached by the arrows is opened to be read,
// and a page is read from its top. It stays asked until the selection leaves the tile,
// so the same key after esc opens the same place, and no longer.
//
// **By the row's name, and only while it is still not good.** The page is another run,
// often of more than the tile asks for, and a minute has gone by: the row is looked for
// again by what names it (rowName), and where it is gone or is fine now the cursor goes
// to the first row that is not. With none, nothing is asked for any more, and the page
// opens as any other.
//
// What the line says of no row, a line of a page or a part that could not be read,
// asks for no place: the page leads with those.

// soughtRow is the row the line named when it brought the selection to a tile, that
// tile by its key (rawKey), and the run that opens it, 0 for none on its way.
type soughtRow struct {
	tile string
	row  rowHold
	run  int
}

// seek is the row of the nth thing tile i says on the line, for the page that enter
// opens from there.
func (m *Model) seek(i, nth int) {
	m.sought = soughtRow{tile: rawKey(m.tiles[i]), row: m.rowSaid(i, nth)}
}

// rowSaid holds the row the nth thing tile i says is about, the first of them where it
// is about several, and nothing where it is about none.
func (m Model) rowSaid(i, nth int) rowHold {
	t, phrases := m.tilePhrases(i)
	if nth >= len(phrases) || phrases[nth].first == 0 {
		return rowHold{}
	}
	v := t.view
	if t.kept != nil {
		v = t.kept.view
	}
	for _, p := range partsOf(v) {
		table, isTable := p.view.(view.Table)
		if row := phrases[nth].first - 1 - p.first; isTable && row >= 0 && row < len(table.Rows) {
			h := rowHold{held: true, section: p.section, row: row}
			h.column, h.cell = rowName(table, row)
			return h
		}
	}
	return rowHold{}
}

// soughtIn is the row of r, as returned, that the page of a tile opens on for h: the
// row h names, while it is not good, in its own section before any other and nearest its
// old place, and otherwise the first that is not good. None where every row is fine, or
// says nothing.
//
// Its own section before any other, and not that section alone, because a tile is often
// one list and its page the same list beside others, under a key of its own.
//
// Graded as a person sees them, masked: a cursor that went to a row for what its hidden
// cell says would say it.
func (r resultMsg) soughtIn(h rowHold) (rowCursor, bool) {
	var bad []rowCursor
	for _, t := range walkedTables(r.returned) {
		shown, _ := view.Redact(t.table).(view.Table)
		graded := gradedColumns(shown.Columns)
		for i, row := range shown.Rows {
			if g, _, _ := rowVerdict(shown.Columns, graded, row); g >= gradeWarn {
				t.row = i
				bad = append(bad, t)
			}
		}
	}
	if len(bad) == 0 {
		return rowCursor{}, false
	}
	named := slices.DeleteFunc(slices.Clone(bad), func(t rowCursor) bool { return !h.names(t) })
	if len(named) == 0 {
		return bad[0], true
	}
	return slices.MinFunc(named, func(a, b rowCursor) int {
		elsewhere := func(t rowCursor) int {
			if t.section == h.section {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(elsewhere(a), elsewhere(b)), cmp.Compare(abs(a.row-h.row), abs(b.row-h.row)))
	}), true
}

// names reports whether the row at is the one h names, wherever its list is.
func (h rowHold) names(at rowCursor) bool {
	col := slices.IndexFunc(at.table.Columns, func(c view.Column) bool { return c.Name == h.column.Name })
	row := at.table.Rows[at.row]
	return h.cell != "" && col >= 0 && col < len(row) && textclean.Terminal(row[col]) == textclean.Terminal(h.cell)
}

// showing is r in lens l with the row at on screen: its section unfolded where a person
// had folded it, and the filter of its list dropped where that hides it. Both are of
// another visit to the page, and this one is for that row.
func (r resultMsg) showing(l lens, at rowCursor) resultMsg {
	in := r.inLens(l)
	if in.returnedRow(at.section, in.shownRow(at.section, at.row)) != at.row {
		l = l.filteredWith(at.section, "")
	}
	if page, ok := foldable(r.returned); ok && in.folded(at.at) {
		l = l.folding(sectionSpots(page)[at.at], handFold{})
	}
	return r.inLens(l)
}
