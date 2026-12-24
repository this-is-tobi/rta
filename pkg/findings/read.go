package findings

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/view"
)

// unchecked is the word the row of a check that could not run is valued as, beside the
// Info it is drawn as: the two are one colour and one word to a reader, who has the detail
// to tell them by, and a program has the word alone.
const unchecked = "unchecked"

// Read is the report v was drawn from, by Table or by Page, and false for any other view.
// about is what a page says first that it is about — a domain, a URL, a realm —, and ""
// for a table, which says nothing of it.
//
// **By its shape, and by no mark a report would carry.** What a capability answers is a
// view and stays one: a mark on it would be one more field of the wire for the host to
// believe, and an audit released before the mark would be no report. The columns are this
// package's, in their order and none beside them, and a status is one of its four words, so
// a listing that has a Status of its own is not taken for one.
//
// What a table does not hold is not made up. How many checks one row stands for is in
// its words alone (Count, Failed). And a table has neither the group of a finding nor what
// the control it cites says, which a page has: ask for the page where both can be had.
func Read(v view.View) (r *Report, about string, ok bool) {
	switch t := v.(type) {
	case view.Table:
		if r, ok = readTable(t); ok && len(r.Findings) > 0 && r.Findings[0].Check == view.OverallRow {
			r.Findings = r.Findings[1:]
		}
		return r, "", ok
	case view.Sections:
		return readPage(t)
	}
	return nil, "", false
}

// readPage is the findings of each section that is a group of them. A section of another
// shape is one the audit put beside them (Page's extra).
func readPage(page view.Sections) (*Report, string, bool) {
	about, graded := opening(page)
	cited, listed := citations(page)
	if !graded || !listed {
		return nil, "", false
	}
	r := &Report{}
	for _, s := range page.Items {
		t, isTable := s.View.(view.Table)
		if !isTable {
			continue
		}
		section, isReport := readTable(t)
		if !isReport {
			continue
		}
		for _, f := range section.Findings {
			f.Group = Group{ID: s.Key(), Title: s.Title}
			if ref, known := cited[f.Ref.String()]; known {
				f.Ref.Title = ref.Title
				if f.Ref.URL() != ref.Link {
					f.Ref.Link = ref.Link
				}
			}
			r.Findings = append(r.Findings, f)
		}
	}
	return r, about, true
}

// opening is what the page's summary says it is about, the line above its grade, and
// whether it has a grade at all.
func opening(page view.Sections) (about string, graded bool) {
	i := slices.IndexFunc(page.Items, func(s view.Section) bool { return s.Key() == summarySection })
	if i < 0 {
		return "", false
	}
	summary, _ := page.Items[i].View.(view.KeyValue)
	at := slices.IndexFunc(summary.Pairs, func(p view.Pair) bool { return p.Key == view.GradeKey })
	if at > 0 {
		about = summary.Pairs[0].Value
	}
	return about, at >= 0
}

// citations is what the page's references say of each control it cites, by the citation,
// and whether it has them.
func citations(page view.Sections) (map[string]Reference, bool) {
	i := slices.IndexFunc(page.Items, func(s view.Section) bool { return s.Key() == referencesSection })
	if i < 0 {
		return nil, false
	}
	t, _ := page.Items[i].View.(view.Table)
	cited := make(map[string]Reference, len(t.Rows))
	for _, row := range t.Rows {
		if len(row) == 3 {
			cited[row[0]] = Reference{Title: row[1], Link: row[2]}
		}
	}
	return cited, true
}

// readTable is the findings of one table of them, each as its row says it.
func readTable(t view.Table) (*Report, bool) {
	at := map[string]int{}
	for i, c := range t.Columns {
		at[c.Name] = i
	}
	link, linked := at["Link"]
	file, filed := at["File"]
	if !slices.EqualFunc(t.Columns, columns(linked, filed), func(a, b view.Column) bool {
		return a.Name == b.Name && a.Kind == b.Kind
	}) {
		return nil, false
	}
	r := &Report{Findings: make([]Finding, 0, len(t.Rows))}
	for i, row := range t.Rows {
		if len(row) != len(t.Columns) || !slices.Contains([]string{OK, Warn, Fail, Info}, row[1]) {
			return nil, false
		}
		f := Finding{Check: row[0], Status: row[1], Detail: row[2], Ref: cite(row[3]),
			Unchecked: t.GradeWord(i, 1) == unchecked}
		if linked {
			f.Link = row[link]
		}
		if filed {
			// The path itself, which the cell draws quoted where it does not read as
			// itself.
			if f.File = t.Value(i, file); f.File == "" {
				f.File = row[file]
			}
		}
		r.Findings = append(r.Findings, f)
	}
	return r, true
}

// cite is the reference that is written as citation (Reference.String).
//
// Cut at the last blank where it names a framework and a control: a framework's name has
// blanks and most controls have none. Wrongly for one that does, whose name and control
// are then not the ones it was made of, and which is written the same all the same: that
// is what it is found by.
func cite(citation string) Reference {
	if owasp, cwe, ok := strings.Cut(citation, weaknessMark); ok {
		return Reference{OWASP: owasp, CWE: "CWE-" + cwe}
	}
	if i := strings.LastIndexByte(citation, ' '); i >= 0 {
		return Reference{Source: citation[:i], Control: citation[i+1:]}
	}
	return Reference{}
}

// weaknessMark is what stands between an OWASP category and the number of a CWE weakness
// in the citation of the two.
const weaknessMark = " · CWE-"
