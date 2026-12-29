package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/theme"
)

const typoFile = `# my machine
output: json   # json for the scripts

dashboard:
  widht: 3
  hidden: [gen.overview]

plugins:
  net:
    timout: 5
  gen:
    password.symbols: true
    password:
      symbols: false
theme:
  good: green
roles:
  morning:
    grnts: [fs.tree]
`

// Every kind of thing that does not apply is named, each with the line it is on
// where a line is known, and the exit status is the verdict.
func TestConfigCheckNamesWhatDoesNotApplyAndExitsNonZero(t *testing.T) {
	out, errOut, _, err := configRun(t, configRegistry(t), typoFile, "config", "check", "-o", "pretty")
	if err == nil || ExitCode(err) != 1 {
		t.Fatalf("exit %d, %v", ExitCode(err), err)
	}
	for _, want := range []string{
		"dashboard.widht", `did you mean "width"?`,
		"plugins.net.timout", `did you mean "timeout"?`,
		"plugins.gen.password.symbols", "stated twice, as one key and inside a block",
		"theme.good", "is not a color",
		"roles.morning.grnts", `did you mean "grants"?`,
		`role "morning" in`, "grants nothing",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("check does not say %q:\n%s", want, out)
		}
	}
	if !strings.Contains(errOut, "core.config.check") || !strings.Contains(errOut, "6 problems") {
		t.Errorf("no verdict on stderr:\n%s", errOut)
	}
}

// A confine: that is not strict is refused as a bad output: is, on the line it
// is on: on Linux the launch refuses it and no plugin starts, where it used to
// read it as not asking and start every one with this user's full access.
func TestConfigCheckRefusesAConfineThatIsNotStrict(t *testing.T) {
	out, _, _, err := configRun(t, configRegistry(t), "output: json\nconfine: Strict\n", "config", "check", "-o", "pretty")
	if err == nil || ExitCode(err) != 1 {
		t.Fatalf("exit %d, %v", ExitCode(err), err)
	}
	for _, want := range []string{"confine", `"Strict" is not a confinement rta knows`, "no plugin starts"} {
		if !strings.Contains(out, want) {
			t.Errorf("check does not say %q:\n%s", want, out)
		}
	}
}

func TestConfigCheckGivesEachKeyItsLine(t *testing.T) {
	out, _, _, _ := configRun(t, configRegistry(t), typoFile, "config", "check", "-o", "json")
	var table struct {
		Rows [][]string `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &table); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	line := map[string]string{}
	for _, r := range table.Rows {
		line[r[1]] = r[0]
	}
	for key, want := range map[string]string{
		"dashboard.widht": "5", "plugins.net.timout": "10", "plugins.gen.password.symbols": "12",
		"theme.good": "16", "roles.morning.grnts": "19",
	} {
		if line[key] != want {
			t.Errorf("%s is on line %s, check says %q", key, want, line[key])
		}
	}
}

func TestConfigCheckOnAFileThatIsRightSaysSoAndExitsZero(t *testing.T) {
	out, errOut, _, err := configRun(t, configRegistry(t),
		"output: json\ndashboard:\n  width: 2\nplugins:\n  net:\n    timeout: 20\n", "config", "check", "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	var table struct {
		Rows [][]string `json:"rows"`
	}
	if jerr := json.Unmarshal([]byte(out), &table); jerr != nil || table.Rows == nil || len(table.Rows) != 0 {
		t.Errorf("a clean check is a table with no rows: %v\n%s", jerr, out)
	}
}

// `rta config check` answers about the file, and the file is the same on a
// machine that has a store and on one that has not made it yet. A profile that
// maps a credential onto the store is right in the file either way; saying it
// here would fail a pre-commit hook on any machine without a store, and a CI
// runner never has one. `rta profile list`, the TUI and `rta doctor` are the
// pages that speak for the machine.
func TestConfigCheckHoldsTheFileAndNotTheMachineToTheStoreAProfileNames(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	out, errOut, _, err := configRun(t, configRegistry(t),
		"profiles:\n  staging:\n    plugins:\n      net:\n        secrets:\n          token: kv:staging-token\n",
		"config", "check", "-o", "json")
	if err != nil {
		t.Fatalf("a profile reading a store this machine lacks failed the check: %v\n%s", err, errOut)
	}
	if strings.Contains(out, "store") {
		t.Errorf("config check speaks for the machine's store:\n%s", out)
	}
}

func TestConfigCheckWithNoFileHasNothingToCheck(t *testing.T) {
	_, errOut, _, err := configRun(t, configRegistry(t), "", "config", "check")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
}

func TestConfigCheckNamesAFileThatDoesNotParseWithItsLine(t *testing.T) {
	out, _, _, err := configRun(t, configRegistry(t), "output: json\ndashboard: [unclosed\n", "config", "check", "-o", "json")
	if ExitCode(err) != 1 {
		t.Fatalf("exit %d", ExitCode(err))
	}
	var table struct {
		Rows [][]string `json:"rows"`
	}
	if jerr := json.Unmarshal([]byte(out), &table); jerr != nil || len(table.Rows) != 1 || table.Rows[0][0] == "" {
		t.Errorf("%v: %s", jerr, out)
	}
}

// Checking one file must not leave its colours on the screen. Asked of the
// check itself and not of the command around it, which paints the palette of
// the configuration it was started with before it runs.
// A value of the wrong kind stops the file from loading, and the key has the column
// that names keys, with the line it is on and none of the decoder's words.
func TestConfigCheckNamesTheKeyWhoseValueStopsTheFile(t *testing.T) {
	for text, want := range map[string][]string{
		"output: json\ndashboard:\n  width: wide\n":        {"3", "dashboard.width", "is text, and takes a whole number from 0 to 12"},
		"hooks:\n  max_mb: lots\n":                         {"2", "hooks.max_mb", fmt.Sprintf("is text, and takes a whole number from 1 to %d", config.MaxHooksMB)},
		"profiles:\n  shop:\n    dashboard: [1, 2]\n":      {"3", "profiles.shop.dashboard", "is a list of something other than names, and takes the name of a view, a list of names or a block of keys: tiles, add, hidden, order, width, height, refresh, sections"},
		"output:json\n":                                    {"1", "", "the file is text, and takes a block of keys: output, "},
		"dashboard:\n\twidth: 3\n":                         {"2", "", "a tab indents this line, and YAML takes spaces only"},
		"profiles:\n  shop:\n    plugin:\n      net: {}\n": {"2", "profiles.shop", `has plugin, which nothing reads (did you mean "plugins"? a profile takes `},
	} {
		out, _, _, err := configRun(t, configRegistry(t), text, "config", "check", "-o", "json")
		if ExitCode(err) != 1 {
			t.Errorf("%q: exit %d, %v", text, ExitCode(err), err)
		}
		var table struct{ Rows [][]any }
		if json.Unmarshal([]byte(out), &table) != nil || len(table.Rows) != 1 || len(table.Rows[0]) != 3 {
			t.Errorf("%q: want one row, got %s", text, out)
			continue
		}
		row := table.Rows[0]
		if fmt.Sprint(row[0]) != want[0] || row[1] != want[1] || !strings.HasPrefix(fmt.Sprint(row[2]), want[2]) {
			t.Errorf("%q: row = %q, want %q", text, row, want)
		}
	}
}

func TestConfigCheckLeavesThePaletteAsItFoundIt(t *testing.T) {
	theme.Apply(map[string]string{"good": "#112233"})
	t.Cleanup(func() { theme.Apply(nil) })
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	configProblems(configRegistry(t), path, []byte("theme:\n  good: \"#aabbcc\"\n  bad: red\n"))
	if got := theme.Current()["good"]; got != "#112233" {
		t.Errorf("good = %s after a check of another file", got)
	}
}

func TestStartupNoticeNamesTheKeysRtaIgnores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	root := NewRoot(configRegistry(t), "test")
	sys, _, _ := root.Find([]string{"gen"})

	var buf bytes.Buffer
	WarnConfigProblems(&buf, sys, false)
	if buf.Len() != 0 {
		t.Errorf("a machine with no file was told something: %q", buf.String())
	}
	if err := os.WriteFile(path, []byte("oputput: json\nwidth: 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	WarnConfigProblems(&buf, sys, false)
	got := buf.String()
	if !strings.Contains(got, "2 keys rta does not read are in "+path) || !strings.Contains(got, "rta config check") {
		t.Errorf("notice = %q", got)
	}
	if strings.Count(got, "\n") != 1 {
		t.Errorf("the notice is not one line: %q", got)
	}
}

func TestStartupNoticeIsForAPersonAtATerminalOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	if err := os.WriteFile(path, []byte("oputput: json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := NewRoot(configRegistry(t), "test")
	cmd := func(words ...string) *cobra.Command {
		c, _, err := root.Find(words)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	var buf bytes.Buffer
	WarnConfigProblems(&buf, cmd("gen"), true)
	if buf.Len() != 0 {
		t.Errorf("machine-readable output got a notice: %q", buf.String())
	}
	// The commands that report the file in full do not say it twice.
	for _, words := range [][]string{{"config"}, {"config", "check"}, {"doctor"}, {"init"}} {
		WarnConfigProblems(&buf, cmd(words...), false)
	}
	if buf.Len() != 0 {
		t.Errorf("a command that reports the file itself was told too: %q", buf.String())
	}
}

// The notice reaches a person through the root's own startup hook.
func TestStartupNoticeIsPrintedThroughTheRootHook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("oputput: json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := stderrIsTerminal
	stderrIsTerminal = func() bool { return true }
	t.Cleanup(func() { stderrIsTerminal = was })
	_, errOut, err := runConfigAt(t, configRegistry(t), path, "gen", "overview", "-o", "pretty")
	_ = err
	if !strings.Contains(errOut, "1 key rta does not read is in") {
		t.Errorf("stderr:\n%s", errOut)
	}
	_, errOut, _ = runConfigAt(t, configRegistry(t), path, "gen", "overview", "-o", "json")
	if strings.Contains(errOut, "does not read") {
		t.Errorf("a script's stderr got the notice:\n%s", errOut)
	}
}

// What is wrong with a profile is at its own line, as a tile's fault and a role's are: at the
// entry when it is one entry's, at the profile when it is the profile's, and at the first of
// those it is about when they are several, which it names.
func TestConfigCheckPutsAProfilesProblemAtItsLine(t *testing.T) {
	run := session(t, setRegistry(t))
	if err := os.WriteFile(config.Path(), []byte(`profiles:
  prod:
    plugins:
      db: {set: {hsot: a}}
  staging:
    color: purpleish
    plugins:
      db: {set: {port: 99999}}
  west:
    plugins:
      ghost: {}
  east:
    plugins:
      ghost: {}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"4", "profiles.prod.plugins.db", `nothing in db reads "hsot"`},
		{"5", "profiles.staging", "has color purpleish, which is not a colour"},
		{"8", "profiles.staging.plugins.db", "`set: port` is outside"},
		{"14", "profiles.east.plugins.ghost", `2 entries in 2 profiles (east: ghost; west: ghost): profile names "ghost"`},
	}
	got := checkRows(t, run)
	if !slices.EqualFunc(got, want, func(g, w []string) bool {
		return g[0] == w[0] && g[1] == w[1] && strings.HasPrefix(g[2], w[2])
	}) {
		t.Errorf("the check lists\n%s\nwant\n%s", rowLines(got), rowLines(want))
	}
}
