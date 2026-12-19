package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
)

// A profile or a view is named by a key in a config file, and a config file can
// be a team's drop-in. The names the loader accepts as a profile and refuses to
// use were still printed as they were, and a newline in one was a second line:
// a table row of its own with every other cell empty, a break in the middle of
// the hint that lists the configured profiles. A name that is not plain is
// listed as every listed name is (quoted, with the character written out) in
// every listing that carries one.
const hostileNames = `profiles:
  "pE\nline2":
    plugins:
      db: {}
dashboard:
  views:
    "vE\nline3":
      add:
      - id: db.status
`

func TestANameWithANewlineIsOneLineInEveryListing(t *testing.T) {
	run := session(t, setRegistry(t))
	dropIn(t, "30-hostile.yaml", hostileNames)

	for _, args := range [][]string{
		{"profile", "list", "-o", "json"},
		{"dashboard", "views", "-o", "json"},
		{"config", "check", "-o", "json"},
	} {
		out, _, _ := run(args...)
		var v struct {
			Rows [][]string `json:"rows"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		for _, row := range v.Rows {
			for _, cell := range row {
				if strings.Contains(cell, "\n") {
					t.Errorf("%v: a cell spans two lines: %q", args, cell)
				}
			}
		}
	}

	_, errOut, _ := run("use", "nosuch")
	if strings.Contains(errOut, "\nline2") {
		t.Errorf("the hint listing the configured profiles was cut at a name's newline:\n%s", errOut)
	}
}

// A listing draws a name that does not read as itself quoted, so that it stays
// one line, and hands a program the name itself: what a script passes back to
// rta is what json's values hold, and the drawing names nothing it could.
func TestAListingHandsAProgramEachNameAsItIs(t *testing.T) {
	for _, c := range []struct {
		fixture string
		args    []string
		column  string
		name    string
	}{
		{hostileNames, []string{"profile", "list"}, "Profile", "pE\nline2"},
		{hostileNames, []string{"dashboard", "views"}, "View", "vE\nline3"},
		{hostileNames, []string{"config", "check"}, "Key", "dashboard.views.vE\nline3"},
		{hostileSections, []string{"dashboard", "sections"}, "View", "vE\nline2"},
		{hostileSections, []string{"dashboard", "sections"}, "Section", "red\x1b[31m"},
		{hostileSections, []string{"dashboard", "list"}, "Section", "two\nlines"},
	} {
		run := session(t, setRegistry(t))
		dropIn(t, "30-hostile.yaml", c.fixture)
		// Not the error: config check prints its table and then fails, since
		// the problems it found are what this asks it to find.
		out, errOut, _ := run(append(c.args, "-o", "json")...)
		var doc struct {
			Columns []struct{ Name, Kind string }
			Rows    [][]string
			Values  [][]any
		}
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("%v: %v\n%s%s", c.args, err, out, errOut)
		}
		col := slices.IndexFunc(doc.Columns, func(k struct{ Name, Kind string }) bool { return k.Name == c.column })
		if col < 0 {
			t.Fatalf("%v: no %s column in %v", c.args, c.column, doc.Columns)
		}
		if doc.Columns[col].Kind != "name" {
			t.Errorf("%v: the %s column is %q, want names", c.args, c.column, doc.Columns[col].Kind)
		}
		drawn := glyph.Name(c.name)
		found := false
		for i, r := range doc.Rows {
			if col >= len(r) || r[col] != drawn {
				continue
			}
			found = true
			var value any
			if i < len(doc.Values) && col < len(doc.Values[i]) {
				value = doc.Values[i][col]
			}
			if value != c.name {
				t.Errorf("%v: the row drawn %s hands a program %#v, want the name", c.args, drawn, value)
			}
		}
		if !found {
			t.Errorf("%v: no row draws %s in its %s column:\n%s", c.args, drawn, c.column, out)
		}
	}
}

// The writers refuse a view name that is not lower case, digits and hyphens,
// and the reader took any. A view the writers could not have made is named by
// the check, with what a view may be called, so a name that reached the file by
// hand is not the only place the rule is unsaid.
func TestConfigCheckNamesAViewWhoseNameNoWriterWouldMake(t *testing.T) {
	run := session(t, setRegistry(t))
	dropIn(t, "30-bigops.yaml", "dashboard:\n  views:\n    Big Ops:\n      add:\n      - id: db.status\n")
	out, _, _ := run("config", "check", "-o", "json")
	if !strings.Contains(out, "dashboard.views.Big Ops") || !strings.Contains(out, "not a name a view can have") {
		t.Errorf("config check does not name the view:\n%s", out)
	}
}
