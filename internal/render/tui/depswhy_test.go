package tui

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// depsPage is audit.deps' page for a project with one vulnerable package: three
// tables, each built as the findings are, whose first column is no package but in
// the first.
func depsPage() view.Sections {
	graded := func(rows ...[]string) view.Table {
		return view.Table{Columns: []view.Column{{Name: "Check"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Detail"}, {Name: "Reference"}},
			Rows: rows, Total: len(rows)}
	}
	return view.Sections{Items: []view.Section{
		{ID: "summary", Title: "summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "path", Value: "/work/shop"}}}},
		{ID: "vulnerabilities", Title: "known vulnerabilities", View: graded([]string{"lodash", "fail", "4.17.20 (npm)", "CWE-1395"})},
		{ID: "inventory", Title: "inventory", View: graded([]string{"dependencies", "info", "12 declared", "CWE-1395"})},
		{ID: "references", Title: "references", View: view.Table{Columns: []view.Column{{Name: "Reference"}, {Name: "Weakness"}, {Name: "Lookup"}},
			Rows: [][]string{{"CWE-1395", "a vulnerable component", "https://cwe.mitre.org"}}, Total: 1}},
	}}
}

// w on a vulnerable package asks what pulled it in, on the page the TUI opens the audit
// on and on the one table a tile refreshes. The page holds three tables, and the key was
// bound on none of them, so it was refused on the only screen most people read it on.
func TestWhyIsAskedOfAVulnerablePackageOnThePageAndOnTheList(t *testing.T) {
	compact := view.Table{Columns: []view.Column{{Name: "Check"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Detail"}, {Name: "Reference"}},
		Rows: [][]string{{"lodash", "fail", "4.17.20 (npm)", "CWE-1395"}}, Total: 1}
	for name, v := range map[string]view.View{"the page": depsPage(), "the list": compact} {
		m := homeResult(t, realRegistry(t), "audit.deps", v)
		if bar := barOf(m); !strings.Contains(bar, "w why") {
			t.Errorf("%s does not offer w on a vulnerable package:\n%s", name, bar)
		}
		asked := press(t, m, "w")
		if asked.current.ID != "audit.why" || asked.mode != modeRunning {
			t.Fatalf("%s: w left %s in mode %v and said %q, want audit.why running", name, asked.current.ID, asked.mode, asked.flashBad)
		}
		if got := asked.lastValues["package"]; got != "lodash" {
			t.Errorf("%s: w asks about %v, want lodash", name, got)
		}
	}
}

// The rows of the page's other tables name no package: the inventory's say what was
// read and the references cite a control, and w there would trace a word of the report.
func TestWhyIsNotAskedOfARowThatNamesNoPackage(t *testing.T) {
	m := homeResult(t, realRegistry(t), "audit.deps", depsPage())
	for _, section := range []string{"inventory", "references"} {
		m = pressAll(t, m, keyDown)
		if at, _ := m.cursorIn(m.result.view); at.section != section {
			t.Fatalf("the cursor is in %q, want %q", at.section, section)
		}
		if bar := barOf(m); strings.Contains(bar, "w why") {
			t.Errorf("w is offered on a row of %s:\n%s", section, bar)
		}
		said := press(t, m, "w")
		if want := "w why acts on a row of known vulnerabilities; the cursor is in " + section; said.mode != modeResult || said.flashBad != want {
			t.Errorf("w on a row of %s left mode %v and said %q, want %q", section, said.mode, said.flashBad, want)
		}
	}
}
