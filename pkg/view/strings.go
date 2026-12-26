package view

import "slices"

// MapStrings returns v with f applied to every string a renderer will show.
//
// It exists so that "walk every displayable string in a view" is written once.
// There are at least two consumers with different ideas of what to do with
// those strings — a terminal renderer neutralising escape sequences, an MCP
// bridge neutralising what a model would read as instructions — and the walk
// is the part that has to be exhaustive. A traversal per consumer means the
// second one misses Chart.Unit, and misses it silently, because a view with no
// chart in it tests identically either way.
//
// Nothing is exempt, and two things used to be. Both exemptions rested on the
// same premise — that the value is an identifier constrained where it is
// produced — and that premise died when plugins arrived:
//
//   - Error.Code was exempt as "the stable identifier callers branch on,
//     whose shape Validate already constrains at the producer". Validate
//     constrains *declared* text at registration. An error code is
//     per-call output, and wire.ErrorFromProto copies it off the wire
//     verbatim, so a plugin's code is neither declared nor validated and went
//     straight to a model.
//
//   - Section.ID was exempt as "addressed by scripts and agents and never
//     printed". It is emitted in JSON now, and it arrives from the wire the
//     same way.
//
// Mapping them costs nothing a legitimate value would notice: textclean
// strips control characters, bidi overrides and invisible characters, and an
// identifier that is genuinely an identifier passes through byte for byte. A
// value the cleaner does change was never one a caller could safely branch on.
//
//   - Table.Redacted and KeyValue.Redacted name columns and keys, and ARE
//     mapped, precisely because they are matched against Column.Name and
//     Pair.Key. This comment used to say the opposite — that they were
//     "covered by mapping the names they refer to, and only by that" — which
//     is the argument for mapping them, applied backwards. Mapping one side
//     and not the other is exactly what turns a mask off.
//
//     Reproduced before the fix: a key containing a zero-width space, marked
//     Redacted, went through internal/mcp.viewResult — which maps with
//     textclean.Model and then calls Redact. The map stripped the space from
//     Pair.Key, Redacted still held the original, IsRedacted no longer
//     matched, and the secret reached the model in plaintext. Mapping both
//     sides with the same pure f keeps them equal by construction, which
//     also makes the order of map-then-redact irrelevant rather than
//     load-bearing.
//
//   - KeyValue.Numbers is named by its keys, and they are visited too. They
//     were the last strings this walk skipped — the drift test filled struct
//     fields and never a map's keys — so a plugin's number named with
//     invisible characters reached a model as sent, beside pairs that had
//     every one of them stripped. A number whose name f would change is
//     dropped rather than renamed: a name is lower case with underscores,
//     which no cleaning touches, two odd names could clean to one, and
//     Redact matches the mapped Redacted against these names.
//
// f must be pure. It is called once per string and may be called on strings
// that turn out not to need it.
//
// The result shares everything f left alone: a view f does not change is
// returned as itself rather than as a copy, so a host re-rendering the same
// view on every keystroke does not allocate one per frame.
func MapStrings(v View, f func(string) string) View {
	out, _ := mapStrings(v, f, f)
	return out
}

// MapStringsExceptCursors is MapStrings leaving every table's cursor
// (Cursor.Next) as it is, at whatever depth a page holds one, for a reader
// that has to be handed it back exact.
//
// A cursor is the one string of a view its reader gives back: a listing that
// resumes after its last key makes the key the cursor, and any character a
// key may hold, a cursor may. Rewritten as a cell is, a key with a control or
// a zero-width character in it was handed to a model without them, and the
// call resuming after the rewritten key started somewhere else, past keys
// nobody had listed, with nothing to say so. A terminal only shows a cursor,
// so MapStrings cleans it there with the rest. The MCP bridge hands it on,
// and writes it exact, each character a reader would not see as its JSON
// escape (internal/mcp's encoded), so nothing invisible reaches the model
// and the agent's parser reads back the key. The input that takes it is
// still mapped: that is a name a model is told to give, read and not given
// back.
func MapStringsExceptCursors(v View, f func(string) string) View {
	out, _ := mapStrings(v, f, asItIs)
	return out
}

func asItIs(s string) string { return s }

// mapStrings is MapStrings with the answer to "did anything change", and
// next mapping each table's cursor where f maps every other string.
//
// The nested cases need that answer and cannot get it by comparing: Table,
// Tree, Chart, KeyValue and Sections all hold slices, so == on an interface
// holding one of them is a runtime panic rather than a compile error. That
// surfaced as a nil-pointer panic inside a section carrying a table, which is
// every composed detail page in the catalogue.
func mapStrings(v View, f, next func(string) string) (View, bool) {
	switch t := v.(type) {
	case Text:
		body, empty := f(t.Body), f(t.Empty)
		warns, wc := mapErrors(t.Warnings, f)
		syntax := mapSyntax(t.Syntax, f)
		if body != t.Body || empty != t.Empty || syntax != t.Syntax || wc {
			t.Body, t.Empty, t.Syntax, t.Warnings = body, empty, syntax, warns
			return t, true
		}
	case KeyValue:
		pairs, pc := mapPairs(t.Pairs, f)
		red, rc := mapNames(t.Redacted, f)
		numbers, nc := mapNumbers(t.Numbers, f)
		warns, wc := mapErrors(t.Warnings, f)
		if pc || rc || nc || wc {
			t.Pairs, t.Redacted, t.Numbers, t.Warnings = pairs, red, numbers, warns
			return t, true
		}
	case Table:
		cols, cc := mapColumns(t.Columns, f)
		rows, rc := mapRows(t.Rows, f)
		// The values too, though a well-formed one is digits, a time or a word
		// that no cleaning changes: they reach a program beside the cells (-o
		// json, -o yaml), and a name among them is text somebody else chose.
		// One that f would change is dropped and not rewritten (mapValues).
		values, vc := mapValues(t.Values, f)
		// Page.Next is as much plugin-controlled text as a cell is: it round
		// trips through the caller and reaches a model in the text of an MCP
		// result, the one copy that is sent. It was the one string on a
		// Table this function did not visit. The input that takes it is the
		// plugin's text too, and is read as a name a model is told to give.
		// The cursor is next's and not f's: MapStringsExceptCursors says
		// whose reader needs it exact.
		page, pc := t.Page, false
		if t.Page != nil {
			cursor, input := next(t.Page.Next), f(t.Page.Input)
			if cursor != t.Page.Next || input != t.Page.Input {
				page, pc = &Cursor{Next: cursor, Input: input}, true
			}
		}
		red, dc := mapNames(t.Redacted, f)
		warns, wc := mapErrors(t.Warnings, f)
		empty := f(t.Empty)
		if cc || rc || vc || pc || dc || wc || empty != t.Empty {
			t.Columns, t.Rows, t.Values, t.Page, t.Redacted, t.Warnings, t.Empty = cols, rows, values, page, red, warns, empty
			return t, true
		}
	case Chart:
		series, sc := mapSeries(t.Series, f)
		unit := f(t.Unit)
		labels, lc := mapNames(t.Labels, f)
		mark, mc := t.Mark, false
		if t.Mark != nil {
			if label := f(t.Mark.Label); label != t.Mark.Label {
				mark, mc = &Mark{Series: t.Mark.Series, Point: t.Mark.Point, Label: label}, true
			}
		}
		warns, wc := mapErrors(t.Warnings, f)
		if sc || lc || mc || wc || unit != t.Unit {
			t.Series, t.Unit, t.Labels, t.Mark, t.Warnings = series, unit, labels, mark, warns
			return t, true
		}
	case Tree:
		roots, rc := mapNodes(t.Roots, f)
		warns, wc := mapErrors(t.Warnings, f)
		if empty := f(t.Empty); rc || wc || empty != t.Empty {
			t.Roots, t.Empty, t.Warnings = roots, empty, warns
			return t, true
		}
	case Sections:
		items, ic := mapSections(t.Items, f, next)
		warns, wc := mapErrors(t.Warnings, f)
		if empty := f(t.Empty); ic || wc || empty != t.Empty {
			t.Items, t.Warnings, t.Empty = items, warns, empty
			return t, true
		}
	case Image:
		warns, wc := mapErrors(t.Warnings, f)
		if alt := f(t.Alt); wc || alt != t.Alt {
			t.Alt, t.Warnings = alt, warns
			return t, true
		}
	case *Error:
		if t == nil {
			return v, false
		}
		if e := mapError(*t, f); !sameStrings(e, *t) {
			return &e, true
		}
	}
	// Unchanged, a nil view, or a type outside the union — the interface is
	// closed by an unexported method, so the last cannot happen from outside
	// this package.
	return v, false
}

// mapSyntax is the word a text's language goes by, or "" where f would change it, since
// a language's name cleaned is another language's.
func mapSyntax(word string, f func(string) string) string {
	if f(word) != word {
		return ""
	}
	return word
}

func mapPairs(in []Pair, f func(string) string) ([]Pair, bool) {
	changed := false
	out := make([]Pair, len(in))
	for i, p := range in {
		out[i] = Pair{Key: f(p.Key), Value: f(p.Value), Figure: p.Figure, Status: p.Status, Syntax: mapSyntax(p.Syntax, f)}
		// A figure is a number's name, and dropped where the number would be
		// (mapNumbers): renamed, it could name another number.
		if f(p.Figure) != p.Figure {
			out[i].Figure = ""
		}
		// One of the grades has nothing to clean, and what is not one is text that
		// f would have to be asked about (KeyValue.Declared reads it as none anyway).
		if !p.Status.OK() {
			out[i].Status = ""
		}
		if out[i] != p {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

// mapNumbers keeps the numbers whose names f leaves as they are (MapStrings
// says why the others are dropped and not renamed).
func mapNumbers(in map[string]float64, f func(string) string) (map[string]float64, bool) {
	var dropped []string
	for name := range in {
		if f(name) != name {
			dropped = append(dropped, name)
		}
	}
	if len(dropped) == 0 {
		return in, false
	}
	out := make(map[string]float64, len(in)-len(dropped))
	for name, n := range in {
		out[name] = n
	}
	for _, name := range dropped {
		delete(out, name)
	}
	if len(out) == 0 {
		return nil, true
	}
	return out, true
}

func mapColumns(in []Column, f func(string) string) ([]Column, bool) {
	changed := false
	out := make([]Column, len(in))
	for i, c := range in {
		out[i] = c
		out[i].Name = f(c.Name)
		if out[i] != c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

// mapValues is mapRows for a table's values, except that a value f would
// change is dropped, and the cell left with none, rather than rewritten.
//
// **A value cleaned is another value.** A name is a value as it is
// (KindName), and a name cleaned of the escape it holds names another key,
// the one a program reading -o yaml would then act on; the text beside it is
// the quoted drawing, which no cleaning touches and which still says what the
// name was. A well-formed number, time or status word holds nothing f
// removes, so what goes besides is a value that was malformed to begin with,
// and cleaning one into shape would hand a program a value its producer never
// gave.
func mapValues(in [][]string, f func(string) string) ([][]string, bool) {
	changed := false
	out := make([][]string, len(in))
	for i, row := range in {
		out[i] = row
		cloned := false
		for j, v := range row {
			if v == "" || f(v) == v {
				continue
			}
			if !cloned {
				out[i], cloned = slices.Clone(row), true
			}
			out[i][j], changed = "", true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func mapRows(in [][]string, f func(string) string) ([][]string, bool) {
	changed := false
	out := make([][]string, len(in))
	for i, row := range in {
		cells := make([]string, len(row))
		rowChanged := false
		for j, cell := range row {
			cells[j] = f(cell)
			if cells[j] != cell {
				rowChanged = true
			}
		}
		if rowChanged {
			out[i], changed = cells, true
			continue
		}
		out[i] = row
	}
	if !changed {
		return in, false
	}
	return out, true
}

func mapSeries(in []Series, f func(string) string) ([]Series, bool) {
	changed := false
	out := make([]Series, len(in))
	for i, s := range in {
		out[i] = Series{Name: f(s.Name), Points: s.Points}
		if out[i].Name != s.Name {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

// mapNodes maps what is drawn of a tree, and drops a Ref f would change rather than
// rewrite it: it is a name a key acts on, and a name cleaned is another (mapValues).
func mapNodes(in []Node, f func(string) string) ([]Node, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make([]Node, len(in))
	for i, n := range in {
		kids, kc := mapNodes(n.Children, f)
		out[i] = Node{Label: f(n.Label), Detail: f(n.Detail), Children: kids, Ref: n.Ref}
		if f(n.Ref) != n.Ref {
			out[i].Ref = ""
		}
		if kc || out[i].Label != n.Label || out[i].Detail != n.Detail || out[i].Ref != n.Ref {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func mapSections(in []Section, f, next func(string) string) ([]Section, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make([]Section, len(in))
	for i, s := range in {
		inner, ic := mapStrings(s.View, f, next)
		out[i] = Section{ID: f(s.ID), Title: f(s.Title), View: inner}
		if ic || out[i].Title != s.Title || out[i].ID != s.ID {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func mapErrors(in []Error, f func(string) string) ([]Error, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make([]Error, len(in))
	for i, e := range in {
		out[i] = mapError(e, f)
		if !sameStrings(out[i], e) {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func mapError(e Error, f func(string) string) Error {
	e.Code, e.Message, e.Hint, e.Input = f(e.Code), f(e.Message), f(e.Hint), f(e.Input)
	e.Absent = f(e.Absent)
	return e
}

// sameStrings reports whether two errors hold the same strings mapError maps,
// which is what "f left it alone" means: the rest of an error is not f's to
// change, and a chain of certificates (Presented) makes Error a value == cannot
// compare.
func sameStrings(a, b Error) bool {
	return a.Code == b.Code && a.Message == b.Message && a.Hint == b.Hint && a.Input == b.Input && a.Absent == b.Absent
}

// MapErrorStrings is MapStrings for the pointer form the error surfaces carry.
// An error f leaves alone keeps its identity, so a caller comparing pointers
// still sees the error it was given.
func MapErrorStrings(e *Error, f func(string) string) *Error {
	if e == nil {
		return nil
	}
	c := mapError(*e, f)
	if sameStrings(c, *e) {
		return e
	}
	return &c
}

// mapNames maps a list of names that must stay equal to names elsewhere in
// the same view — Redacted against Column.Name and Pair.Key. Shared so the
// two cases cannot drift from each other.
func mapNames(in []string, f func(string) string) ([]string, bool) {
	changed := false
	out := in
	for i, s := range in {
		mapped := f(s)
		if mapped == s {
			continue
		}
		if !changed {
			out = make([]string, len(in))
			copy(out, in)
			changed = true
		}
		out[i] = mapped
	}
	return out, changed
}
