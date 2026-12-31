package findings

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	grpVulnerable = Group{ID: "vulnerabilities", Title: "known vulnerabilities"}
	grpInventory  = Group{ID: "inventory", Title: "inventory"}

	refVulnerableDep = Reference{OWASP: OWASPSupplyChain, CWE: "CWE-1395", Title: "Dependency on Vulnerable Third-Party Component"}
)

// The grade is the worst finding, and the tally says how many of each; a
// report with nothing wrong, or nothing at all, is ok — an empty report is
// "nothing found", never "nothing ran", which the producer says in its own
// words when that is what happened.
func TestWorstIsTheWorstFindingWithATally(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []string
		status   string
		tally    string
	}{
		{"empty", nil, OK, "no issues found"},
		{"info only", []string{Info, Info}, OK, "no issues found"},
		{"one warning", []string{OK, Warn}, Warn, "1 warning"},
		{"warnings", []string{Warn, Warn}, Warn, "2 warnings"},
		{"failing", []string{Fail, OK}, Fail, "1 failing"},
		{"both", []string{Fail, Warn, Warn, Fail}, Fail, "2 failing, 2 warnings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Report{}
			for i, s := range tc.statuses {
				r.Add(grpInventory, "check"+string(rune('a'+i)), s, "d", refVulnerableDep)
			}
			status, tally := r.Worst()
			if status != tc.status || tally != tc.tally {
				t.Errorf("Worst() = %q, %q; want %q, %q", status, tally, tc.status, tc.tally)
			}
		})
	}
}

// A check that could not run grades nothing about the subject, and it is not
// nothing either: "no issues found" over a report whose DMARC lookup timed
// out is a claim about a record nobody read. The tally says what did not run,
// whatever the grade.
func TestAnUncheckedFindingIsCountedAndNeverGraded(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statuses  []string
		unchecked int
		status    string
		tally     string
	}{
		{"alone", nil, 1, OK, "no issues in what was checked, but 1 check could not run"},
		{"beside ok", []string{OK, Info}, 3, OK, "no issues in what was checked, but 3 checks could not run"},
		{"beside a warning", []string{Warn}, 1, Warn, "1 warning, 1 check could not run"},
		{"beside both", []string{Fail, Warn, Warn}, 2, Fail, "1 failing, 2 warnings, 2 checks could not run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Report{}
			for i, s := range tc.statuses {
				r.Add(grpInventory, "check"+string(rune('a'+i)), s, "d", refVulnerableDep)
			}
			for i := range tc.unchecked {
				r.AddUnchecked(grpInventory, "lookup"+string(rune('a'+i)), "lookup failed", refVulnerableDep)
			}
			status, tally := r.Worst()
			if status != tc.status || tally != tc.tally {
				t.Errorf("Worst() = %q, %q; want %q, %q", status, tally, tc.status, tc.tally)
			}
			for _, f := range r.Findings {
				if f.Unchecked && f.Status != Info {
					t.Errorf("an unchecked finding graded %q, want %q", f.Status, Info)
				}
			}
		})
	}
}

// How much of a detail fits is the width's to say, and the drawing's to cut. Cut here, it
// was cut for every reader there is: a flag that shows every character of a table showed an
// ellipsis, and so did json, which is exact.
func TestEveryDetailIsHandedOverWhole(t *testing.T) {
	long := strings.Repeat("a long list that names every verb\n\ta role was given. ", 14)
	whole := strings.Join(strings.Fields(long), " ")
	r := &Report{}
	r.Add(grpInventory, "next step", Info, long, refVulnerableDep)

	detail := func(tbl view.Table) string { return tbl.Rows[len(tbl.Rows)-1][columnIndex(t, tbl, "Detail")] }
	if got := detail(r.Table(true)); got != whole {
		t.Errorf("the table has %d of %d characters, on one line: %q", len(got), len(whole), got)
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		page, ok := r.Page(context.Background(), plugin.Request{}.WithSurface(sf), []Group{grpInventory},
			view.KeyValue{Pairs: r.Grade()}).(view.Sections)
		if !ok {
			t.Fatal("Page did not return sections")
		}
		if got := detail(page.Items[1].View.(view.Table)); got != whole {
			t.Errorf("%v: the page has %d of %d characters", sf, len(got), len(whole))
		}
	}
}

// Where the width is short the file goes and then the reference, and what was found stays,
// with where that is: the link goes for the places, and for nothing else.
func TestTheFileAndThenTheReferenceAreTheFirstColumnsToGo(t *testing.T) {
	for where, want := range map[string]string{
		"":           "File, Reference",
		"web, admin": "File, Reference, Link",
	} {
		r := &Report{}
		r.AddLinked(grpVulnerable, "lodash", Fail, "vulnerable", refVulnerableDep, "https://osv.dev/vulnerability/GHSA-35jh-r3h4-6jhm")
		r.InFile("web/package-lock.json")
		r.FoundIn(where)
		tbl := r.Table(true)
		var order []string
		for _, i := range tbl.DropOrder() {
			order = append(order, tbl.Columns[i].Name)
		}
		if got := strings.Join(order, ", "); got != want {
			t.Errorf("found in %q, the columns go in the order %q, want %q", where, got, want)
		}
	}
}

// A finding says which file it is about, in the report's own column and nowhere else in the
// row, and a name that does not read as itself is handed to a program as it is. A report
// that is about no file has no such column.
func TestAFindingSaysWhichFileItIsAbout(t *testing.T) {
	r := &Report{}
	r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
	if got := r.Table(true); got.Columns[len(got.Columns)-1].Name != "Reference" {
		t.Errorf("a report about no file ends on the column %q", got.Columns[len(got.Columns)-1].Name)
	}
	odd := "a b" + string(rune(0x202e)) + "/go.mod"
	r.Add(grpVulnerable, "x/text", Fail, "vulnerable", refVulnerableDep)
	r.InFile(odd)
	for name, tbl := range map[string]view.Table{"compact": r.Table(true), "of the group": r.only(grpVulnerable).Table(false)} {
		at, last := len(tbl.Columns)-1, len(tbl.Rows)-1
		if c := tbl.Columns[at]; c.Name != "File" || c.Kind != view.KindName {
			t.Fatalf("%s: the last column is %+v, want the file", name, c)
		}
		if got := tbl.Value(last, at); got != odd {
			t.Errorf("%s: the file is valued %q, want %q", name, got, odd)
		}
		if strings.Contains(tbl.Rows[last][at], string(rune(0x202e))) {
			t.Errorf("%s: the file is drawn as it is: %q", name, tbl.Rows[last][at])
		}
	}
	if got := r.only(grpInventory).Table(false); len(got.Columns) != 4 {
		t.Errorf("a section with no file in it has %d columns", len(got.Columns))
	}
	// Of nothing yet, it is about nothing.
	(&Report{}).InFile("go.mod")
}

// Where a thing is found is a column beside what is wrong with it, and not the end of a
// sentence, which is what a list cuts. A report of what is in one place has no such column.
func TestAFindingSaysWhereItIsFound(t *testing.T) {
	r := &Report{}
	r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
	r.Add(grpVulnerable, "redis:6.2", Fail, "out of support", refVulnerableDep)
	r.FoundIn("cache (StatefulSet/redis),\n\tshop (Deployment/web)")
	tbl := r.Table(true)
	at := columnIndex(t, tbl, "Where")
	if at != columnIndex(t, tbl, "Detail")+1 {
		t.Errorf("the places are column %d, want them beside the detail", at)
	}
	var said []string
	for _, row := range tbl.Rows {
		said = append(said, row[at])
	}
	if want := []string{"", "", "cache (StatefulSet/redis), shop (Deployment/web)"}; !slices.Equal(said, want) {
		t.Errorf("the rows say they are in %q, want %q", said, want)
	}
	if got := r.only(grpInventory).Table(false); len(got.Columns) != 4 {
		t.Errorf("a section with no place in it has %d columns", len(got.Columns))
	}
	// Of nothing yet, it is about nothing.
	(&Report{}).FoundIn("shop")
}

// Nothing bounds a detail after the check that wrote it, so a text somebody else chose is
// bounded where it is quoted: high enough for the longest mail policy a domain can publish,
// and far below what a name server can send.
func TestAQuotedTextIsBounded(t *testing.T) {
	policy := "v=spf1 " + strings.Repeat("include:_spf.example.com ", 18) + "-all"
	if got := Clip(policy); got != policy {
		t.Errorf("a policy of %d characters was cut to %d", len(policy), len(got))
	}
	if got := Clip(strings.Repeat("policy ", 9000)); utf8.RuneCountInString(got) != mostQuoted || !strings.HasSuffix(got, "…") {
		t.Errorf("sixty-three thousand characters became %d", utf8.RuneCountInString(got))
	}
	if got := Clip("a\n  b\tc"); got != "a b c" {
		t.Errorf("a quote over three lines = %q", got)
	}
}

// The column is earned, not always present: an audit with nothing to link to
// must not spend width on an empty column, which is exactly the width the
// prose beside it needed on a narrow terminal.
func TestNoLinkColumnWithoutALink(t *testing.T) {
	r := &Report{}
	r.Add(grpInventory, "advisories", OK, "none of the checked dependencies is named", refVulnerableDep)
	for _, c := range r.Table(true).Columns {
		if c.Name == "Link" {
			t.Fatal("a Link column appeared with no finding to link")
		}
	}
}

// Every row carries exactly one cell per column, whichever shape the table
// took. A row longer than its headers puts a value in a column nothing can
// name — and view.Redact masks by column name.
func TestEveryRowMatchesTheColumns(t *testing.T) {
	for _, tc := range []struct {
		name    string
		build   func(*Report)
		summary bool
	}{
		{"linked", func(r *Report) {
			r.AddLinked(grpVulnerable, "lodash", Fail, "d", refVulnerableDep, "https://osv.dev/x")
			r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
		}, true},
		{"unlinked", func(r *Report) {
			r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
		}, true},
		{"in a file", func(r *Report) {
			r.Add(grpVulnerable, "lodash", Fail, "d", refVulnerableDep)
			r.InFile("go.mod")
			r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
		}, true},
		{"in several places", func(r *Report) {
			r.AddLinked(grpVulnerable, "redis", Fail, "d", refVulnerableDep, "https://osv.dev/x")
			r.FoundIn("shop, cache")
			r.InFile("go.mod")
			r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
		}, true},
		{"unlinked, no summary", func(r *Report) {
			r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Report{}
			tc.build(r)
			tbl := r.Table(tc.summary)
			for i, row := range tbl.Rows {
				if len(row) != len(tbl.Columns) {
					t.Errorf("row %d has %d cells for %d columns: %v", i, len(row), len(tbl.Columns), row)
				}
			}
		})
	}
}

// A detail page is the compact findings rearranged, nothing more: one
// section per group that has something to say, in the order the audit
// fixed, opened by the summary it was handed and closed by the references.
// A group with no finding gets no heading — an empty section reads as a
// check that failed to run.
func TestPageIsTheFindingsGroupedInOrder(t *testing.T) {
	r := &Report{}
	r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
	r.AddLinked(grpVulnerable, "lodash", Fail, "GHSA-x", refVulnerableDep, "https://osv.dev/x")
	empty := Group{ID: "provenance", Title: "provenance"}

	page, ok := r.Page(context.Background(), plugin.Request{}, []Group{grpVulnerable, empty, grpInventory},
		view.KeyValue{Pairs: r.Grade()}).(view.Sections)
	if !ok {
		t.Fatal("Page did not return sections")
	}
	var ids []string
	for _, s := range page.Items {
		ids = append(ids, s.ID)
	}
	if got, want := strings.Join(ids, ","), "summary,vulnerabilities,inventory,references"; got != want {
		t.Errorf("sections = %s, want %s", got, want)
	}
	// The summary says the grade and leaves the findings to their sections: a
	// finding listed in both is a page that says everything twice.
	summary, ok := page.Items[0].View.(view.KeyValue)
	if !ok || len(summary.Pairs) == 0 || summary.Pairs[0].Key != "grade" {
		t.Errorf("summary = %#v, want a KeyValue opening with the grade", page.Items[0].View)
	}
	if page.Items[1].Title != grpVulnerable.Title {
		t.Errorf("section title = %q, want the group's title", page.Items[1].Title)
	}
	// The page's bound is wider than the row's: this is the same finding at
	// the length the reader opened the page for.
	if detail := page.Items[1].View.(view.Table).Rows[0][2]; detail != "GHSA-x" {
		t.Errorf("section detail = %q", detail)
	}
}

// A finding can stand for several checks that could not run. The eol audit
// could not grade fifty-seven images and said so in one row; the overall line
// counted that row as one check, so a cluster where four images in five were
// never graded read "1 check could not run".
func TestWorstSumsCountedUncheckedFindings(t *testing.T) {
	r := &Report{}
	r.Add(grpInventory, "graded", OK, "d", refVulnerableDep)
	r.AddUncheckedN(grpInventory, "images not graded", "57 of 71", refVulnerableDep, 57)
	r.AddUnchecked(grpInventory, "kubelets", "not read", refVulnerableDep)

	status, tally := r.Worst()
	if status != OK || tally != "no issues in what was checked, but 58 checks could not run" {
		t.Errorf("Worst() = %q, %q", status, tally)
	}
	var checks string
	for _, p := range r.Grade() {
		if p.Key == "checks" {
			checks = p.Value
		}
	}
	if checks != "59" {
		t.Errorf("checks = %q, want 59: the graded one and the 58 that could not run", checks)
	}
	// A count below one is one check, not none: a row that exists stands for
	// something.
	z := &Report{}
	z.AddUncheckedN(grpInventory, "x", "d", refVulnerableDep, 0)
	if _, tally := z.Worst(); tally != "no issues in what was checked, but 1 check could not run" {
		t.Errorf("tally for a count of 0 = %q", tally)
	}
}

// A page can carry a table that is not a group of findings: what could not be
// graded and why is a table of its own, one row per thing, and a joined cell
// in a finding is how it came to be past reading. The extra sections
// sit after the groups and before the references.
func TestPageAppendsExtraSections(t *testing.T) {
	r := &Report{}
	r.Add(grpInventory, "dependencies", Info, "5 declared", refVulnerableDep)
	extra := view.Section{ID: "not-graded", Title: "not graded", View: view.Table{
		Columns: []view.Column{{Name: "Image"}}, Rows: [][]string{{"redis:7"}}, Total: 1}}

	page, ok := r.Page(context.Background(), plugin.Request{}, []Group{grpInventory},
		view.KeyValue{Pairs: r.Grade()}, extra).(view.Sections)
	if !ok {
		t.Fatal("Page did not return sections")
	}
	var ids []string
	for _, s := range page.Items {
		ids = append(ids, s.ID)
	}
	if got, want := strings.Join(ids, ","), "summary,inventory,not-graded,references"; got != want {
		t.Errorf("sections = %s, want %s", got, want)
	}
	if page.Items[2].Title != "not graded" {
		t.Errorf("extra title = %q", page.Items[2].Title)
	}
	// Source compatible: a call with none is the page it always was.
	plain := r.Page(context.Background(), plugin.Request{}, []Group{grpInventory},
		view.KeyValue{Pairs: r.Grade()}).(view.Sections)
	if len(plain.Items) != 3 {
		t.Errorf("a page without extras has %d sections, want 3", len(plain.Items))
	}
}

func TestPlural(t *testing.T) {
	for _, tc := range []struct {
		n    int
		noun string
		want string
	}{
		{1, "warning", "1 warning"},
		{2, "warning", "2 warnings"},
		{2, "advisory", "2 advisories"},
		{3, "key", "3 keys"},
		{0, "file", "0 files"},
	} {
		if got := Plural(tc.n, tc.noun); got != tc.want {
			t.Errorf("Plural(%d, %q) = %q, want %q", tc.n, tc.noun, got, tc.want)
		}
	}
}

func columnIndex(t *testing.T, tbl view.Table, name string) int {
	t.Helper()
	for i, c := range tbl.Columns {
		if c.Name == name {
			return i
		}
	}
	t.Fatalf("no %q column in %v", name, tbl.Columns)
	return -1
}

// A check that was tried and could not be made fails the call, with the whole
// report beside the failure; one the report leaves out, by what it was asked or
// by what it is, does not, and nor does what it found.
func TestAnswerFailsForACheckThatCouldNotBeMadeAndForNothingElse(t *testing.T) {
	for _, tc := range []struct {
		name string
		add  func(r *Report)
		want string
	}{
		{"nothing wrong", func(r *Report) { r.Add(grpInventory, "a", OK, "d", refVulnerableDep) }, ""},
		{"a finding", func(r *Report) { r.Add(grpInventory, "a", Fail, "d", refVulnerableDep) }, ""},
		{"left out", func(r *Report) { r.AddUnchecked(grpInventory, "a", "d", refVulnerableDep) }, ""},
		{"many left out", func(r *Report) { r.AddUncheckedN(grpInventory, "a", "d", refVulnerableDep, 9) }, ""},
		{"a lookup that failed", func(r *Report) { r.AddFailed(grpInventory, "a", Info, "d", refVulnerableDep) },
			"1 check could not be made"},
		{"two, one a warning", func(r *Report) {
			r.AddFailed(grpInventory, "a", Info, "d", refVulnerableDep)
			r.AddUnchecked(grpInventory, "b", "d", refVulnerableDep)
			r.AddFailed(grpVulnerable, "c", Warn, "d", refVulnerableDep)
		}, "2 checks could not be made"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Report{}
			tc.add(r)
			drawn := r.Table(true)
			v, err := r.Answer(drawn, "audit.test.incomplete")
			if tc.want == "" {
				if err != nil || v == nil {
					t.Fatalf("Answer = %v, %v; want the report alone", v, err)
				}
				return
			}
			var answered *plugin.AnsweredError
			if !errors.As(err, &answered) || v != nil {
				t.Fatalf("Answer = %v, %v; want the report beside a failure", v, err)
			}
			if held, ok := answered.View.(view.Table); !ok || len(held.Rows) != len(drawn.Rows) {
				t.Errorf("the failure carries %v, want the whole report", answered.View)
			}
			if answered.Err.Code != "audit.test.incomplete" || answered.Err.Message != tc.want || answered.Err.Hint == "" {
				t.Errorf("err = %+v, want %q and a hint", answered.Err, tc.want)
			}
		})
	}
}

// A failed check is counted where its status puts it: with the checks that did
// not run when it says nothing about the subject, and as the warning it is
// otherwise, not as both.
func TestAFailedCheckIsCountedOnce(t *testing.T) {
	r := &Report{}
	r.AddFailed(grpInventory, "a", Info, "d", refVulnerableDep)
	r.AddFailed(grpInventory, "b", Warn, "d", refVulnerableDep)
	if status, tally := r.Worst(); status != Warn || tally != "1 warning, 1 check could not run" {
		t.Errorf("Worst() = %q, %q", status, tally)
	}
}

// A way to add a finding is one append of a large struct, short enough for the compiler to
// write it out wherever a check grades something, which is hundreds of places in an audit.
func TestAFindingIsNotWrittenOutAtEveryCheck(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "findings.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	adds := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || !strings.HasPrefix(fn.Name.Name, "Add") {
			continue
		}
		adds++
		if !slices.ContainsFunc(fn.Doc.List, func(c *ast.Comment) bool { return c.Text == "//go:noinline" }) {
			t.Errorf("%s has no //go:noinline (Add says why)", fn.Name.Name)
		}
	}
	if adds < 5 {
		t.Errorf("found %d ways to add a finding, want the five there are at least", adds)
	}
}
