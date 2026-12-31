package findings

import (
	"context"
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
)

// graded is a report with one of everything a finding can be.
func graded() *Report {
	r := &Report{}
	r.AddLinked(grpVulnerable, "lodash", Fail, "4.17.4 — 9 advisories", refVulnerableDep, "https://osv.dev/vulnerability/GHSA-jf85-cpcp-j695")
	r.InFile("web app/package-lock.json")
	r.Add(grpVulnerable, "crypto", Warn, "0.1.0 — 1 advisory", refVulnerableDep)
	r.FoundIn("web, admin (Deployment/admin)")
	r.Add(grpInventory, "pod security", OK, "restricted", Reference{Source: "Pod Security Standards", Control: "Restricted: runAsNonRoot",
		Title: "Containers must be required to run as non-root users", Link: "https://kubernetes.io/docs/concepts/security/pod-security-standards/"})
	r.Add(grpInventory, "dependencies", Info, "2 components", Reference{})
	r.AddUnchecked(grpInventory, "advisories", "osv.dev did not answer", refVulnerableDep)
	r.AddFailed(grpInventory, "manifest", Warn, "go.mod could not be read", refVulnerableDep)
	r.InFile("a\u202eb/go.mod")
	return r
}

// asDrawn is what of a finding a table of them shows, which is what can be read back: how
// many checks a row stands for is said in words, and what it cites by its name alone.
func asDrawn(f Finding, page bool) Finding {
	f.Count, f.Failed = 0, 0
	if page {
		return f
	}
	f.Group = Group{}
	f.Ref.Title, f.Ref.Link = "", ""
	return f
}

func reread(t *testing.T, v view.View) (*Report, string) {
	t.Helper()
	r, about, ok := Read(v)
	if !ok {
		t.Fatalf("not read as a report: %+v", v)
	}
	return r, about
}

func sameFindings(t *testing.T, got, want *Report, page bool) {
	t.Helper()
	if len(got.Findings) != len(want.Findings) {
		t.Fatalf("%d findings read back, want %d: %+v", len(got.Findings), len(want.Findings), got.Findings)
	}
	for i, f := range want.Findings {
		// Where a framework's name ends and its control begins is not in the text.
		g, w := got.Findings[i], asDrawn(f, page)
		if g.Ref.String() != w.Ref.String() || g.Ref.URL() != w.Ref.URL() || g.Ref.Title != w.Ref.Title {
			t.Errorf("finding %d cites %+v, want %+v", i, g.Ref, w.Ref)
		}
		g.Ref, w.Ref = Reference{}, Reference{}
		if g != w {
			t.Errorf("finding %d = %+v, want %+v", i, g, w)
		}
	}
}

// What a report draws is read back as the report, from its table with its overall row and
// without, and from its page, where each finding has its group again and each reference its
// title.
func TestAReportIsReadBackFromWhatItDraws(t *testing.T) {
	want := graded()
	for _, summary := range []bool{true, false} {
		got, about := reread(t, want.Table(summary))
		sameFindings(t, got, want, false)
		if about != "" {
			t.Errorf("a table is about %q, and says nothing of it", about)
		}
	}
	got, about := reread(t, page(want, view.Pair{Key: "path", Value: "."}, view.Pair{Key: "manifests", Value: "2"}))
	sameFindings(t, got, want, true)
	if about != "." {
		t.Errorf("the page is about %q, want what it opens with", about)
	}
	if status, tally := got.Worst(); status != Fail {
		t.Errorf("read back, the report is %s (%s)", status, tally)
	}
}

func page(r *Report, opens ...view.Pair) view.View {
	images := view.Section{ID: "images", Title: "images not graded", View: view.Table{
		Columns: []view.Column{{Name: "Image"}, {Name: "Why"}}, Rows: [][]string{{"nginx", "floating"}}}}
	return r.Page(context.Background(), plugin.Request{}, []Group{grpVulnerable, grpInventory},
		view.KeyValue{Pairs: append(opens, r.Grade()...)}, images)
}

// A report with nothing in it is a report, and not an answer of another shape.
func TestAnEmptyReportIsReadAsOne(t *testing.T) {
	for name, v := range map[string]view.View{
		"table": (&Report{}).Table(false), "graded table": (&Report{}).Table(true), "page": page(&Report{}),
	} {
		if r, _ := reread(t, v); len(r.Findings) != 0 {
			t.Errorf("%s: %+v", name, r.Findings)
		}
	}
}

// Any other answer is none, and so is one that comes near: a list with a status, a page
// whose summary has no grade, a report in words no check is graded in.
func TestOnlyAReportIsReadAsOne(t *testing.T) {
	odd := (&Report{Findings: []Finding{{Check: "a", Status: "failed"}}}).Table(false)
	other := graded().Table(false)
	other.Columns[2].Name = "Message"
	more := graded().Table(false)
	more.Columns = append(more.Columns, view.Column{Name: "Owner"})
	untyped := graded().Table(false)
	untyped.Columns[1].Kind = ""
	for name, v := range map[string]view.View{
		"nothing":   nil,
		"text":      view.Text{Body: "ok"},
		"pairs":     view.KeyValue{Pairs: graded().Grade()},
		"a list":    view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Status", Kind: view.KindStatus}}},
		"no column": view.Table{},
		"odd word":  odd, "another column": other, "a column more": more, "a status that is none": untyped,
		"no grade": view.Sections{Items: []view.Section{
			{ID: "summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "path", Value: "."}}}},
			{ID: "references", View: graded().References()},
		}},
		"no references": view.Sections{Items: []view.Section{
			{ID: "summary", View: view.KeyValue{Pairs: graded().Grade()}},
		}},
		"no page": view.Sections{},
	} {
		if r, _, ok := Read(v); ok {
			t.Errorf("%s was read as a report: %+v", name, r.Findings)
		}
	}
}

// A check that could not run is told from a fact by what its row says, to a person, an
// agent and a program alike, and is no worse than one.
func TestAnUncheckedRowSaysSo(t *testing.T) {
	r := &Report{}
	r.Add(grpInventory, "dependencies", Info, "2 components", Reference{})
	r.AddUnchecked(grpInventory, "advisories", "osv.dev did not answer", Reference{})
	table := r.Table(false)
	if got := []string{table.Rows[0][1], table.Rows[1][1]}; !slices.Equal(got, []string{Info, Unchecked}) {
		t.Errorf("the rows say %q", got)
	}
	if got := []view.Grade{table.Grade(0, 1), table.Grade(1, 1)}; !slices.Equal(got, []view.Grade{view.GradeInfo, view.GradeInfo}) {
		t.Errorf("graded %q", got)
	}
}

// A plugin's report reaches the host over the wire, where a view is no longer what the
// plugin built.
func TestAReportIsReadBackFromTheWire(t *testing.T) {
	want := graded()
	sent := page(want, view.Pair{Key: "realm", Value: "main"})
	got, about := reread(t, wire.ViewFromProto(wire.ViewToProto(sent)))
	sameFindings(t, got, want, true)
	if about != "main" {
		t.Errorf("about %q", about)
	}
}
