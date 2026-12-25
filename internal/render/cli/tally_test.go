package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// nodes is a listing of nodes with a status and a usage, one row a pair.
func nodes(rows ...[3]string) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Node"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Memory", Kind: view.KindUsage},
	}}
	for _, r := range rows {
		t.Rows = append(t.Rows, r[:])
	}
	t.Total = len(t.Rows)
	return t
}

func TestATallyCountsWhatAnAnswerDrawsInRedAndAmber(t *testing.T) {
	declared := view.Table{Columns: []view.Column{{Name: "Job"}, {Name: "State", Kind: view.KindStatus}}}
	declared.Add(view.Plain("build"), view.Status("timed out", "fail"))
	declared.Add(view.Plain("lint"), view.Status("failed, and allowed to", "plain"))

	for name, c := range map[string]struct {
		view view.View
		want Tally
	}{
		"a red row and an amber one": {
			nodes([3]string{"a", "ok", "12%"}, [3]string{"b", "warn", "1%"}, [3]string{"c", "NotReady: no route", "3%"}),
			Tally{Bad: 1, Warn: 1, Worst: "c: NotReady", Graded: true},
		},
		"a usage in the red": {
			nodes([3]string{"a", "ok", "93%"}, [3]string{"b", "ok", "81%"}),
			Tally{Bad: 1, Warn: 1, Worst: "a: 93%", Graded: true},
		},
		"a row red twice is one row": {
			nodes([3]string{"a", "failed", "99%"}),
			Tally{Bad: 1, Worst: "a: failed", Graded: true},
		},
		"the first of two as bad": {
			nodes([3]string{"a", "warn", ""}, [3]string{"b", "warn soon", ""}),
			Tally{Warn: 2, Worst: "a", Graded: true},
		},
		"all well":            {nodes([3]string{"a", "ok", "12%"}), Tally{Graded: true}},
		"an empty listing":    {nodes(), Tally{Graded: true}},
		"a word it declares":  {declared, Tally{Bad: 1, Worst: "build: timed out", Graded: true}},
		"a page that is fine": {view.KeyValue{Pairs: []view.Pair{view.StatusLine("ok", "")}}, Tally{Graded: true}},
		"a page's status line": {
			view.KeyValue{Pairs: []view.Pair{view.StatusLine("fail", "the daemon did not answer")}},
			Tally{Bad: 1, Worst: "status: fail — the daemon did not answer", Graded: true},
		},
		"a line of a page nobody declared, drawn red all the same": {
			view.KeyValue{Pairs: []view.Pair{{Key: "api", Value: "unreachable since 14:02"}}},
			Tally{Bad: 1, Worst: "api: unreachable since 14:02", Graded: true},
		},
		"a page with a line that declares it is well": {
			view.KeyValue{Pairs: []view.Pair{{Key: "api", Value: "serving", Status: "ok"}}},
			Tally{Graded: true},
		},
		"a status line beside what it sums up": {
			view.Sections{Items: []view.Section{
				{Title: "summary", View: view.KeyValue{Pairs: []view.Pair{view.StatusLine("fail", "2 nodes are not ready")}}},
				{Title: "nodes", View: nodes([3]string{"a", "NotReady", ""}, [3]string{"b", "NotReady", ""})},
			}},
			Tally{Bad: 2, Worst: "a: NotReady", Graded: true},
		},
		"a status line worse than what is under it": {
			view.Sections{Items: []view.Section{
				{Title: "summary", View: view.KeyValue{Pairs: []view.Pair{view.StatusLine("fail", "no quorum")}}},
				{Title: "nodes", View: nodes([3]string{"a", "warn", ""})},
			}},
			Tally{Bad: 1, Warn: 1, Worst: "status: fail — no quorum", Graded: true},
		},
		"an answer that says a part of it is missing": {
			view.Text{Body: "two of three", Warnings: []view.Error{{Code: "x.partial", Message: "zone c did not\nanswer"}}},
			Tally{Warn: 1, Worst: "partial: zone c did not answer", Graded: true},
		},
		"an advisory beside a whole answer": {
			view.Text{Body: "all three", Warnings: []view.Error{{Code: "x.note", Message: "an old server", Advisory: true}}},
			Tally{},
		},
		"nothing that carries a grade": {
			view.Sections{Items: []view.Section{
				{Title: "a", View: view.Text{Body: "failed"}},
				{Title: "b", View: view.KeyValue{Pairs: []view.Pair{{Key: "uptime", Value: "up 3 days"}, {Key: "id", Value: "42"}}}},
				{Title: "c", View: view.Table{Columns: []view.Column{{Name: "Id"}}, Rows: [][]string{{"failed"}}}},
				{Title: "d", View: view.Tree{Roots: []view.Node{{Label: "failed"}}}},
				{Title: "e"},
			}},
			Tally{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TallyOf(c.view); got != c.want {
				t.Errorf("tallied as\n%+v, want\n%+v", got, c.want)
			}
		})
	}
}

// A report of findings says its overall grade as well, in a row of its table and in a line
// of its page, and neither is one finding more.
func TestATallyCountsTheFindingsOfAReportOnce(t *testing.T) {
	g := findings.Group{ID: "deps", Title: "deps"}
	var r findings.Report
	r.Add(g, "lodash 4.17.20", findings.Fail, "one advisory", findings.Reference{})
	r.Add(g, "unpinned", findings.Warn, "a range", findings.Reference{})
	r.Add(g, "listed", findings.Info, "two", findings.Reference{})
	want := Tally{Bad: 1, Warn: 1, Worst: "lodash 4.17.20", Graded: true}
	page := r.Page(context.Background(), plugin.Request{}, []findings.Group{g}, view.KeyValue{Pairs: r.Grade()})
	for name, v := range map[string]view.View{"table": r.Table(true), "page": page} {
		if got := TallyOf(v); got != want {
			t.Errorf("the %s is tallied as %+v, want %+v", name, got, want)
		}
	}
}

// The grade of a masked value is as good as the value, and a cell a caller may not
// read is no evidence that all is well either. A masked name is not what the worst is
// called by.
func TestATallyReadsNoMaskedValue(t *testing.T) {
	table := nodes([3]string{"a", "failed", ""})
	table.Columns = table.Columns[:2]
	table.Rows[0] = table.Rows[0][:2]
	table.Redacted = []string{"Status"}
	page := view.KeyValue{Pairs: []view.Pair{{Key: "seal", Value: "sealed", Status: "fail"}}, Redacted: []string{"seal"}}
	for name, v := range map[string]view.View{"a column": table, "a line": page} {
		if got := TallyOf(v); got != (Tally{}) {
			t.Errorf("%s that is masked is tallied as %+v", name, got)
		}
	}
	named := nodes([3]string{"a-secret-name", "failed", ""})
	named.Redacted = []string{"Node"}
	if got := TallyOf(named); got.Bad != 1 || strings.Contains(got.Worst, "a-secret-name") {
		t.Errorf("a row whose name is masked is tallied as %+v", got)
	}
}

// A line that holds code is drawn in the colours of its language and in no grade's.
func TestATallyReadsNoGradeInALineOfCode(t *testing.T) {
	v := view.KeyValue{Pairs: []view.Pair{{Key: "policy", Value: "deny: all", Syntax: "yaml", Status: "fail"}}}
	if got := TallyOf(v); got != (Tally{}) {
		t.Errorf("a line of yaml is tallied as %+v", got)
	}
}

// What a list leaves out may be what is wrong, so a cut one says it is cut, unless a
// line beside it speaks for the whole.
func TestATallySaysThatAGradedTableIsCut(t *testing.T) {
	cut := nodes([3]string{"a", "ok", ""})
	cut.Total = 40
	if got := TallyOf(cut); !got.Cut || got.Rows != 1 || got.Total != 40 {
		t.Errorf("one row of forty is tallied as %+v", got)
	}
	paged := nodes([3]string{"a", "ok", ""})
	paged.Total, paged.Page = 0, &view.Cursor{Next: "tok"}
	goesOn := paged
	goesOn.Page, goesOn.More = nil, true
	if got := TallyOf(goesOn); !got.Cut || got.Rows != 1 || got.Total != 0 {
		t.Errorf("a table that goes on and counts nothing: %+v, want it cut", got)
	}
	if got := TallyOf(paged); !got.Cut || got.Rows != 1 || got.Total != 0 {
		t.Errorf("a page of a list with more after it is tallied as %+v", got)
	}
	names := view.Table{Columns: []view.Column{{Name: "Id"}}, Rows: [][]string{{"a"}}, Total: 40}
	if got := TallyOf(names); got.Cut {
		t.Error("a list that grades nothing is said to be cut")
	}
	summed := view.Sections{Items: []view.Section{
		{Title: "summary", View: view.KeyValue{Pairs: []view.Pair{view.StatusLine("ok", "")}}},
		{Title: "nodes", View: cut},
	}}
	if got := TallyOf(summed); got.Cut {
		t.Error("the first rows under a status line are said to be all that was looked at")
	}
	// Whoever names a pod or writes a label does not get to say that the rest is well.
	named := nodes([3]string{view.OverallRow, "ok", ""}, [3]string{"b", "ok", ""})
	named.Total = 40
	if got := TallyOf(named); !got.Cut || got.Rows != 2 || got.Total != 40 {
		t.Errorf("two rows of forty, the first called overall, are tallied as %+v", got)
	}
	labels := view.Section{Title: "labels", View: view.KeyValue{Pairs: []view.Pair{{Key: view.StatusKey, Value: "ok"}}}}
	about := view.Section{Title: "about", View: view.KeyValue{Pairs: []view.Pair{{Key: "name", Value: "a"}}}}
	if got := TallyOf(view.Sections{Items: []view.Section{about, labels, {Title: "nodes", View: cut}}}); !got.Cut {
		t.Error("a label called status speaks for the rows of a list")
	}
}

// A part of a page that this rta has no way to read is not a part with nothing wrong.
func TestATallyDoesNotPassWhatItCannotRead(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "summary", View: view.KeyValue{Pairs: []view.Pair{view.StatusLine("ok", "")}}},
		{Title: "nodes", View: view.Errorf("plugin.view.unknown", "the plugin answered in a form this rta does not know")},
	}}
	if got := TallyOf(page); got.Bad != 1 || !strings.Contains(got.Worst, "a form this rta does not know") {
		t.Errorf("a page with a part nobody could read is tallied as %+v", got)
	}
}

// The name and the words of the worst are somebody else's, on the one line that a
// job's log keeps.
func TestATallyNamesTheWorstOnOneCleanLine(t *testing.T) {
	bell, long := string(rune(7)), strings.Repeat("node-", 80)
	got := TallyOf(nodes([3]string{long + "\nx" + bell, "failed" + bell + " · again", ""})).Worst
	if strings.ContainsAny(got, "\n"+bell) || !strings.HasSuffix(got, ": failed") || len(got) > 120 {
		t.Errorf("the worst is named %q", got)
	}
	if got := TallyOf(nodes([3]string{"", "failed", ""})).Worst; got != "failed" {
		t.Errorf("a row with no name is named %q", got)
	}
}

// What is drawn red is what is counted red, for every word a status is drawn by and
// both sides of the bands of a usage: one classification, and not one for the screen
// and another for the exit status.
func TestATallyGradesACellAsItIsDrawn(t *testing.T) {
	words := []string{"ok", "warn", "failed", "NotReady", "disabled", "EOL", "expiring", "whatever", "sealed", "up", "unreachable"}
	usages := []string{"79%", "80%", "89.9%", "90%", "200%", "—"}
	check := func(row [3]string, value string) {
		tbl := nodes(row)
		out, got := drawnWith(t, tbl, Options{Width: 100}), TallyOf(tbl)
		red := strings.Contains(out, theme.BadText.Render(value))
		amber := strings.Contains(out, theme.WarnText.Render(value))
		if red != (got.Bad == 1) || amber != (got.Warn == 1) {
			t.Errorf("%q is drawn red: %v, amber: %v, and tallied as %+v", value, red, amber, got)
		}
	}
	for _, w := range words {
		check([3]string{"a", w, ""}, w)
	}
	for _, u := range usages {
		check([3]string{"a", "", u}, u)
	}
}
