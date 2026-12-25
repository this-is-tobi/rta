package app

import (
	"encoding/csv"
	"strings"
	"testing"
)

const widthDropIn = `dashboard:
  width: 4
  height: 9
  sections:
    databases:
      width: 6
      height: 14
    hosts: {}
  add:
  - id: db.status
    profile: prod
    section: databases
  - id: db.status
    profile: staging
    section: databases
    width: 12
    height: 20
  - id: db.status
    profile: other
    section: hosts
`

// The width of a tile is stated at three levels, the nearest of which wins, so a list
// that said only the number would send a person to the wrong one of them. And its height.
func TestDashboardListSaysHowLargeATileIsAndWhereThatIsStated(t *testing.T) {
	run := session(t, paceRegistry(t))
	for _, name := range []string{"prod", "staging", "other"} {
		if _, errOut, err := run("profile", "set", name, "--plugin", "db", "--set", "host="+name+".internal"); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
	}
	sizes := func(column string) map[string]string {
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
			if name == column {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("no column %s in %q", column, rows[0])
		}
		for _, row := range rows[1:] {
			got[row[0]+" "+row[1]] = row[at]
		}
		return got
	}

	if _, errOut, err := run("dashboard", "add", "db.status", "--profile", "prod"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	for _, column := range []string{"Width", "Height"} {
		if got := sizes(column)["db.status prod"]; got != "auto" {
			t.Errorf("%s of a tile nothing states one for is %q, want auto", column, got)
		}
	}
	if _, errOut, err := run("dashboard", "rm", "db.status", "--profile", "prod"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	dropIn(t, "10-width.yaml", widthDropIn)
	for column, want := range map[string]map[string]string{
		"Width":  {"db.status prod": "6 (section)", "db.status staging": "12 (tile)", "db.status other": "4 (screen)"},
		"Height": {"db.status prod": "14 (section)", "db.status staging": "20 (tile)", "db.status other": "9 (screen)"},
	} {
		got := sizes(column)
		for tile, size := range want {
			if got[tile] != size {
				t.Errorf("%s of %s is %q, want %q", column, tile, got[tile], size)
			}
		}
	}
}

// The receipt said everything the entry holds but the size it was given, so whoever had
// just typed a width was not told it had been taken.
func TestDashboardAddSaysTheSizeItWasGiven(t *testing.T) {
	run := session(t, setRegistry(t))
	out, errOut, err := run("dashboard", "add", "db.status", "--width", "4", "--height", "12", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	for _, want := range []string{"4 of the 12 parts the screen is wide", "12 lines"} {
		if !strings.Contains(out, want) {
			t.Errorf("the receipt does not say %q:\n%s", want, out)
		}
	}
	out, errOut, err = run("dashboard", "add", "db.status", "--section", "host", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if strings.Contains(out, "width") || strings.Contains(out, "height") {
		t.Errorf("a receipt for an entry that states no size speaks of one:\n%s", out)
	}
}
