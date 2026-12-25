package app

import (
	"encoding/csv"
	"strings"
	"testing"
)

const widthDropIn = `dashboard:
  width: 4
  sections:
    databases:
      width: 6
    hosts: {}
  add:
  - id: db.status
    profile: prod
    section: databases
  - id: db.status
    profile: staging
    section: databases
    width: 12
  - id: db.status
    profile: other
    section: hosts
`

// The width of a tile is stated at three levels, the nearest of which wins, so a list
// that said only the number would send a person to the wrong one of them.
func TestDashboardListSaysHowWideATileIsAndWhereThatIsStated(t *testing.T) {
	run := session(t, paceRegistry(t))
	for _, name := range []string{"prod", "staging", "other"} {
		if _, errOut, err := run("profile", "set", name, "--plugin", "db", "--set", "host="+name+".internal"); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
	}
	widths := func() map[string]string {
		t.Helper()
		out, errOut, err := run("dashboard", "list", "-o", "csv")
		if err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		got, at := map[string]string{}, -1
		for i, name := range rows[0] {
			if name == "Width" {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("no column of widths in %q", rows[0])
		}
		for _, row := range rows[1:] {
			got[row[0]+" "+row[1]] = row[at]
		}
		return got
	}

	if _, errOut, err := run("dashboard", "add", "db.status", "--profile", "prod"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if got := widths()["db.status prod"]; got != "auto" {
		t.Errorf("a tile with no width stated anywhere is %q, want auto", got)
	}
	if _, errOut, err := run("dashboard", "rm", "db.status", "--profile", "prod"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	dropIn(t, "10-width.yaml", widthDropIn)
	got := widths()
	for tile, want := range map[string]string{
		"db.status prod": "6 (section)", "db.status staging": "12 (tile)", "db.status other": "4 (screen)",
	} {
		if got[tile] != want {
			t.Errorf("%s is %q, want %q", tile, got[tile], want)
		}
	}
}
