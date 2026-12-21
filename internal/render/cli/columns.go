package cli

import (
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ColumnChoice is the columns a person asked to see of the tables of an
// answer, in the order they asked for them: the CLI's --columns, which names
// them for every table, and the TUI's C, which names them for the table the
// cursor is in.
//
// Only holds the names by the key of the section a table is drawn in
// (Mark.Section): "" for a table that is the whole view, and AllTables for
// every table a key of its own does not name. A name matches a column without
// regard to case, and a space, a hyphen and an underscore match each other,
// since a flag is typed and a heading is read: `expires-in` is "Expires In". A
// name the table lacks is skipped, and a table none of whose columns is named
// is drawn whole: narrowed to nothing it would be a heading over blank rows.
//
// **Narrowing never unmasks.** It is done to a table already masked
// (view.Redact), whose masked cells are their mask and whose masked values are
// gone, and it keeps the names Redacted masks columns by, so that a column
// chosen, in whichever spelling and in whichever place, comes out as it would
// have come out unchosen.
//
// **What is chosen is kept.** A narrow terminal draws the table as records
// before it gives up a column somebody named, and a chosen column with
// nothing in it is drawn empty rather than named under the table: either way
// the column asked for would be the one missing from the answer asked for. A
// column the choice left out is not named under the table either, since
// nothing hid it to fit: the person left it out.
//
// **Or only what is required.** Require, keyed as Only is, names which of the
// columns kept must be drawn, and leaves the others to the fit: given up for
// the width and named under the table as hidden to fit, or left off as empty,
// as they are with no choice. nil requires every column kept, which is
// --columns, where a column named is a column asked for. The TUI's C keeps
// every column a person did not turn off and requires only the ones they
// asked for: requiring all it keeps, turning one column off a grid too wide
// for the rest drew the table as records, a view made worse by taking a
// column away.
type ColumnChoice struct {
	Only    map[string][]string
	Require map[string][]string
}

// AllTables is the key in ColumnChoice.Only of the names that narrow every
// table: the CLI's, which has no table to name.
const AllTables = "*"

// names is what c chooses for the table keyed key: its own names, else the
// names for every table, else none.
func (c *ColumnChoice) names(key string) []string {
	if c == nil {
		return nil
	}
	if names, ok := c.Only[key]; ok {
		return names
	}
	return c.Only[AllTables]
}

// required is which of the names c keeps for the table keyed key must be
// drawn, found under the key its names are (names), and all where c requires
// every name it keeps (Require nil).
func (c *ColumnChoice) required(key string) (names []string, all bool) {
	if c == nil || c.Require == nil {
		return nil, true
	}
	if _, ok := c.Only[key]; ok {
		return c.Require[key], false
	}
	return c.Require[AllTables], false
}

// inSection is c for what the section keyed key draws on a page, keyed as a
// view of its own is: the names chosen for the key where first says the
// section holds the first table of it, which is the table a key names to a
// host that walks, sorts and narrows a page by its keys, as Options.Sorted
// reaches it; and the names chosen for every table otherwise, which reach into
// a page nested in the page as well. What is required of them goes with them.
func (c *ColumnChoice) inSection(key string, first bool) *ColumnChoice {
	if c == nil {
		return nil
	}
	if _, ok := c.Only[key]; !first || !ok {
		key = AllTables
	}
	names, ok := c.Only[key]
	if !ok {
		return nil
	}
	in := &ColumnChoice{Only: map[string][]string{AllTables: names}}
	if c.Require != nil {
		in.Require = map[string][]string{AllTables: c.Require[key]}
	}
	return in
}

// Project is v with each table c names columns of narrowed to them, for what
// writes a table as data rather than drawing it: json, yaml, csv and md, and
// the TUI's copy of what is in view. A page's tables are found by their
// section's key as a drawing finds them (inSection). v itself is left as it
// was.
//
// Hand it a view already masked: what it narrows is what it is given.
func (c *ColumnChoice) Project(v view.View) view.View {
	switch t := v.(type) {
	case view.Table:
		if idx := chosen(t, c.names("")); idx != nil {
			return pick(t, idx)
		}
	case view.Sections:
		if c == nil {
			return v
		}
		items := make([]view.Section, len(t.Items))
		first := map[string]bool{}
		for i, it := range t.Items {
			key := sectionKey(it)
			_, isTable := it.View.(view.Table)
			isFirst := isTable && !first[key]
			if isFirst {
				first[key] = true
			}
			if it.View != nil {
				it.View = c.inSection(key, isFirst).Project(it.View)
			}
			items[i] = it
		}
		t.Items = items
		return t
	}
	return v
}

// note writes to notes what of c's choice for every table no table of v has: a
// line naming those names with the columns v's tables do have, marked "#" as
// every note is (csvNote). Nothing where each name found a column, or where v
// has no table, which a confirmation's card and a text answer are.
//
// A note and not a refusal: the call has run by the time its answer is drawn,
// a write perhaps, and a failed exit would say it had not. The answer is drawn
// with the names that were found.
func (c *ColumnChoice) note(notes io.Writer, v view.View) {
	if c == nil || len(c.Only[AllTables]) == 0 {
		return
	}
	var tables []view.Table
	var walk func(view.View)
	walk = func(v view.View) {
		switch t := v.(type) {
		case view.Table:
			tables = append(tables, t)
		case view.Sections:
			for _, it := range t.Items {
				walk(it.View)
			}
		}
	}
	walk(v)
	if len(tables) == 0 {
		return
	}
	var columns []string
	held := map[string]bool{}
	for _, t := range tables {
		for _, col := range t.Columns {
			if name := textclean.Terminal(col.Name); !slices.Contains(columns, name) {
				columns = append(columns, name)
			}
			held[columnKey(col.Name)] = true
		}
	}
	var missing []string
	for _, name := range c.Only[AllTables] {
		if key := columnKey(name); key != "" && !held[key] {
			missing = append(missing, strconv.Quote(strings.TrimSpace(name)))
		}
	}
	if len(missing) > 0 {
		csvNote(notes, "--columns: no column "+format.Or(missing)+" (columns: "+strings.Join(columns, ", ")+")")
	}
}

// sectionKey is the key of it as a page is drawn (Mark.Section): cleaned of
// terminal controls, as every string a drawing holds is (sanitize).
func sectionKey(it view.Section) string {
	return view.Section{ID: textclean.Terminal(it.ID), Title: textclean.Terminal(it.Title)}.Key()
}

// chosen is the columns of t that names choose, by their index in t, in the
// order named and each once; nil where none is named.
//
// A column spelled exactly as a name is taken for it before one spelled only
// alike, so a table holding two columns a loose spelling cannot tell apart
// gives each name the column it spells.
func chosen(t view.Table, names []string) []int {
	var idx []int
	taken := make([]bool, len(t.Columns))
	find := func(same func(string) bool) int {
		for i, c := range t.Columns {
			if !taken[i] && same(c.Name) {
				return i
			}
		}
		return -1
	}
	for _, name := range names {
		key := columnKey(name)
		if key == "" {
			continue
		}
		i := find(func(n string) bool { return n == name })
		if i < 0 {
			i = find(func(n string) bool { return columnKey(n) == key })
		}
		if i >= 0 {
			taken[i] = true
			idx = append(idx, i)
		}
	}
	return idx
}

// columnKey is a column's name as a choice matches it: cleaned as a drawing
// cleans it, so that a name read off the table as it was returned finds its
// column in the copy that is drawn, in lower case, and with a hyphen and an
// underscore read as the space a heading has in their place.
func columnKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(textclean.Terminal(name)))
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' {
			return ' '
		}
		return r
	}, name)
}

// pick is t with the columns idx alone, in that order: each row's cells and
// its values taken with them, so that a value stays beside the cell it is the
// value of. A row short of a column has nothing in it.
func pick(t view.Table, idx []int) view.Table {
	cells := func(row []string) []string {
		out := make([]string, len(idx))
		for n, i := range idx {
			if i < len(row) {
				out[n] = row[i]
			}
		}
		return out
	}
	cols := make([]view.Column, len(idx))
	for n, i := range idx {
		cols[n] = t.Columns[i]
	}
	rows := make([][]string, len(t.Rows))
	for r, row := range t.Rows {
		rows[r] = cells(row)
	}
	var values [][]string
	if t.Values != nil {
		values = make([][]string, len(t.Values))
		for r, row := range t.Values {
			if row != nil {
				values[r] = cells(row)
			}
		}
	}
	t.Columns, t.Rows, t.Values = cols, rows, values
	return t
}
