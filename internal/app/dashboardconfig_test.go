package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/tui"
)

// The dashboard counts what the file states and rta passes over, and leaves out what a
// call is refused over, which its tile says. What is for a plugin that this machine does
// not have is no fault of the file, and one shared between two machines would never be rid
// of the count.
func TestTheDashboardCountsWhatTheConfigStatesInVain(t *testing.T) {
	reg := setRegistry(t)
	session(t, reg)
	for name, tc := range map[string]struct {
		text string
		want tui.ConfigProblems
	}{
		"nothing":                         {"output: pretty\n", tui.ConfigProblems{}},
		"a misspelled block":              {"dashbord:\n  tiles: []\n", tui.ConfigProblems{Idle: 1}},
		"a colour that is none":           {"theme:\n  primary: purpleish\n", tui.ConfigProblems{Idle: 1}},
		"one in a profile":                {"profiles:\n  staging:\n    color: purpleish\n    plugins:\n      db: {}\n", tui.ConfigProblems{Idle: 1}},
		"a tile that draws nothing":       {"dashboard:\n  tiles:\n  - id: db.staus\n", tui.ConfigProblems{Idle: 1}},
		"a number that is replaced":       {"plugins:\n  db:\n    port: 99999\n", tui.ConfigProblems{Idle: 1}},
		"a section beside the one in use": {"plugins:\n  db:\n    host: a\n  db@1a2b3c4d5e6f:\n    host: b\n", tui.ConfigProblems{Idle: 1}},
		"a line no read of it follows":    {"profiles:\n  staging:\n    plugins:\n      db:\n        set:\n          port: 99999\n", tui.ConfigProblems{Idle: 1}},
		"three of them":                   {"dashbord: {}\noutputs: json\ntheme:\n  primary: purpleish\n", tui.ConfigProblems{Idle: 3}},
		"a key that no call takes":        {"plugins:\n  db:\n    hots: a\n", tui.ConfigProblems{}},
		"a profile that does not resolve": {"profiles:\n  staging:\n    plugins:\n      db:\n        set:\n          hots: a\n", tui.ConfigProblems{}},
		"a value that no call takes":      {"plugins:\n  db:\n    sslmode: perhaps\n    port: many\n", tui.ConfigProblems{}},
		"a plugin that is not here":       {"plugins:\n  redis:\n    host: a\nprofiles:\n  prod:\n    plugins:\n      redis:\n        set:\n          host: a\n", tui.ConfigProblems{}},
		"a tile of one":                   {"dashboard:\n  add:\n  - id: redis.overview\n", tui.ConfigProblems{}},
		"a role's line of one":            {"roles:\n  dev:\n    grants: [redis.overview]\n", tui.ConfigProblems{}},
		"what does not parse":             {"dashboard: [unclosed\n", tui.ConfigProblems{Unreadable: true}},
	} {
		if err := os.WriteFile(config.Path(), []byte(tc.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := dashboardConfigProblems(reg); got != tc.want {
			problems, _, _ := checkFiles(reg)
			t.Errorf("%s: %+v, want %+v of\n%+v", name, got, tc.want, problems)
		}
	}
	if err := os.Remove(config.Path()); err != nil {
		t.Fatal(err)
	}
	if got := dashboardConfigProblems(reg); got != (tui.ConfigProblems{}) {
		t.Errorf("no config file at all: %+v", got)
	}
}

// Two files of which one does not parse are not a configuration with a line too many:
// none of it is read, whatever the other one says.
func TestTheDashboardSaysWhenOneOfTheConfigsFilesDoesNotParse(t *testing.T) {
	reg := setRegistry(t)
	session(t, reg)
	dir := filepath.Join(filepath.Dir(config.Path()), "config.d")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{config.Path(): "dashbord: {}\n", filepath.Join(dir, "10-more.yaml"): "theme: [\n"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := dashboardConfigProblems(reg); got != (tui.ConfigProblems{Unreadable: true}) {
		t.Errorf("one of two files does not parse, and the dashboard is told %+v", got)
	}
}
