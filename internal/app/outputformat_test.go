package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// An output format nobody typed and nothing renders is refused as
// core.output.invalid, naming where it came from and what it takes, in
// pretty prose, exit 2 — on every command that renders, the app's own as well
// as a capability. It used to be the plain error ParseFormat returned, styled
// by fang with no code, which named neither the variable nor the file: the
// person reading it had typed no format at all.
func TestAnOutputFormatNobodyTypedIsRefusedNamingWhereItCameFrom(t *testing.T) {
	for _, tc := range []struct {
		name  string
		env   string
		yaml  string
		names string
	}{
		{"environment", "bogus", "", "RTA_OUTPUT"},
		{"config file", "", "output: bogus\n", "output:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RTA_OUTPUT", tc.env)
			for _, args := range [][]string{
				{"demo", "item", "list"},
				{"plugin", "list"},
				{"explain"},
				{"profile", "list"},
			} {
				_, _, err := runWith(t, testRegistry(t), tc.yaml, args...)
				var ve *view.Error
				if !errors.As(err, &ve) || ve.Code != CodeOutputInvalid || ExitCode(err) != 2 {
					t.Errorf("%v: err = %#v (exit %d), want %s and exit 2", args, err, ExitCode(err), CodeOutputInvalid)
					continue
				}
				if !strings.Contains(ve.Message, tc.names) || !strings.Contains(ve.Message, `"bogus"`) {
					t.Errorf("%v: %q does not name %s and the value", args, ve.Message, tc.names)
				}
				if !strings.Contains(ve.Hint, "pretty, json, yaml, csv or md") {
					t.Errorf("%v: hint %q does not list the formats", args, ve.Hint)
				}
				var buf bytes.Buffer
				root := NewRoot(testRegistry(t), "test")
				if !RenderTopLevelError(&buf, root, err) {
					t.Errorf("%v: the refusal was left for fang", args)
				}
				if !strings.Contains(buf.String(), CodeOutputInvalid) || json.Valid(buf.Bytes()) {
					t.Errorf("%v: rendered %q, want pretty prose carrying the code", args, buf.String())
				}
			}
		})
	}
}

// Refused before the command runs, not where it renders: the app's own
// commands render last, so a write had landed by the time the format failed,
// and the command exited 2 over it.
func TestABrokenOutputDefaultStopsAWriteBeforeItLands(t *testing.T) {
	t.Setenv("RTA_OUTPUT", "bogus")
	run := session(t, setRegistry(t))
	_, _, err := run("profile", "set", "staging", "--plugin", "db", "--set", "host=db.internal")
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != CodeOutputInvalid {
		t.Fatalf("err = %#v, want %s", err, CodeOutputInvalid)
	}
	if _, serr := os.Stat(config.Path()); !os.IsNotExist(serr) {
		t.Errorf("the profile was written before the refusal: %v", serr)
	}
}

// The setup commands answer with a view now, so they are held to the same
// check: refused before they write, where they used to write and then print
// prose that no default could break.
func TestABrokenOutputDefaultStopsASetupCommandBeforeItWrites(t *testing.T) {
	t.Setenv("RTA_OUTPUT", "bogus")
	dir := t.TempDir()
	t.Chdir(dir)
	run := session(t, testRegistry(t))
	for _, c := range []struct {
		args    []string
		written string
	}{
		{[]string{"policy", "init"}, filepath.Join(dir, policy.RepoFile)},
		{[]string{"policy", "require"}, policy.OperatorPath()},
		{[]string{"plugin", "new", "probe"}, filepath.Join(dir, "rta-plugin-probe")},
	} {
		_, _, err := run(c.args...)
		var ve *view.Error
		if !errors.As(err, &ve) || ve.Code != CodeOutputInvalid {
			t.Errorf("%v: err = %#v, want %s", c.args, err, CodeOutputInvalid)
		}
		if _, serr := os.Stat(c.written); !os.IsNotExist(serr) {
			t.Errorf("%v wrote %s before the refusal: %v", c.args, c.written, serr)
		}
	}
}

// What a broken default does not stop: the commands that write no view in it,
// and doctor, which reports it.
func TestABrokenOutputDefaultLeavesTheViewlessCommandsAlone(t *testing.T) {
	root := NewRoot(testRegistry(t), "test")
	for _, c := range []struct {
		path  []string
		needs bool
	}{
		{[]string{"mcp", "serve"}, false},
		{[]string{"mcp", "install"}, true},
		{[]string{"doctor"}, false},
		{[]string{"init"}, true},
		{[]string{"config", "schema"}, false},
		{[]string{"plugin", "doc"}, false},
		{[]string{"plugin", "new"}, true},
		{[]string{"plugin", "manifest"}, false},
		{[]string{"plugin", "dev"}, false},
		{[]string{"help"}, false},
		{[]string{"completion", "zsh"}, false},
		{[]string{"profile"}, false},
		{[]string{"profile", "list"}, true},
		{[]string{"policy", "init"}, true},
		{[]string{"policy", "require"}, true},
		{[]string{"plugin", "untrust"}, true},
		{[]string{"plugin", "install"}, true},
		{[]string{"demo", "item", "list"}, true},
	} {
		cmd, _, err := root.Find(c.path)
		if err != nil || cmd.Name() != c.path[len(c.path)-1] {
			t.Errorf("%v: found %v, %v", c.path, cmd, err)
			continue
		}
		if got := needsOutputFormat(cmd); got != c.needs {
			t.Errorf("%v: needsOutputFormat = %v, want %v", c.path, got, c.needs)
		}
	}
	t.Setenv("RTA_OUTPUT", "bogus")
	out, errOut, err := run(t, testRegistry(t), "config", "schema")
	if err != nil || !json.Valid([]byte(out)) {
		t.Errorf("config schema stopped: %v %q", err, errOut)
	}
}

// plugin manifest and plugin dev draw a view on one path only. A broken default
// refuses that path before it writes or builds anything, and leaves the other
// to run as it did: the manifest's bytes are no view, and a command run under
// dev is checked by the root it runs in. Every path here fails on its missing
// binary or directory; what matters is which failure comes first.
func TestABrokenOutputDefaultRefusesOnlyThePathThatRenders(t *testing.T) {
	t.Setenv("RTA_OUTPUT", "bogus")
	missing := filepath.Join(t.TempDir(), "no-such-plugin")
	index := t.TempDir()
	for _, tc := range []struct {
		args    []string
		refused bool
	}{
		{[]string{"plugin", "manifest", missing, "--index", index}, true},
		{[]string{"plugin", "manifest", missing}, false},
		{[]string{"plugin", "dev", missing}, true},
		{[]string{"plugin", "dev", missing, "--", "mcp", "serve", "--as", "dev"}, false},
	} {
		_, _, err := run(t, testRegistry(t), tc.args...)
		var ve *view.Error
		if refused := errors.As(err, &ve) && ve.Code == CodeOutputInvalid; err == nil || refused != tc.refused {
			t.Errorf("%v: err = %v, want refused as %s: %v", tc.args, err, CodeOutputInvalid, tc.refused)
		}
	}
}

// A typed --output is the format asked for, whatever the default says, so a
// broken default does not stand between a script and the format it names.
func TestATypedOutputOverridesABrokenDefault(t *testing.T) {
	t.Setenv("RTA_OUTPUT", "bogus")
	out, errOut, err := run(t, testRegistry(t), "demo", "item", "list", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !json.Valid([]byte(out)) {
		t.Errorf("-o json wrote %q", out)
	}
}

// doctor is where somebody goes to find what is wrong, so a broken default
// is a failing row there rather than the reason it will not run — and the
// report is drawn in pretty, the one format left to draw it in.
func TestDoctorRunsAndReportsABrokenOutputDefault(t *testing.T) {
	for _, tc := range []struct {
		env, yaml, names string
	}{
		{"bogus", "", "RTA_OUTPUT"},
		{"", "output: bogus\n", "output:"},
	} {
		t.Setenv("RTA_OUTPUT", tc.env)
		out, errOut, err := runWith(t, testRegistry(t), tc.yaml, "doctor")
		if !isDoctorFailure(err) || out == "" || json.Valid([]byte(out)) {
			t.Fatalf("doctor did not draw its report in pretty and exit 1: %v %q\n%s", err, errOut, out)
		}
		// Read back as json, typed, which the broken default does not stand
		// in the way of.
		out, errOut, err = runWith(t, testRegistry(t), tc.yaml, "doctor", "-o", "json")
		if !isDoctorFailure(err) {
			t.Fatalf("%v %q", err, errOut)
		}
		var report struct{ Rows [][]string }
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		var row []string
		for _, r := range report.Rows {
			if r[0] == "output" {
				row = r
			}
		}
		if len(row) != 3 || row[1] != "error" || !strings.Contains(row[2], tc.names) || !strings.Contains(row[2], "bogus") {
			t.Errorf("no failing output row naming %s: %q", tc.names, row)
		}
	}
}

// RTA_OUTPUT is not the config file, and holds when the file does not parse.
// Load returned before reading the variable, so `RTA_OUTPUT=json` answered a
// script in pretty prose whenever the file had a typo in it, and a variable
// naming no format was neither refused nor reported by doctor.
func TestRTAOutputHoldsOverAConfigFileThatDoesNotParse(t *testing.T) {
	broken := "profiles: [unclosed\n"
	t.Setenv("RTA_OUTPUT", "json")
	out, errOut, err := runWith(t, testRegistry(t), broken, "demo", "item", "list")
	if err != nil || !json.Valid([]byte(out)) {
		t.Errorf("RTA_OUTPUT=json over a broken file wrote %q: %v %q", out, err, errOut)
	}
	t.Setenv("RTA_OUTPUT", "bogus")
	_, _, err = runWith(t, testRegistry(t), broken, "demo", "item", "list")
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != CodeOutputInvalid || !strings.Contains(ve.Message, "RTA_OUTPUT") {
		t.Errorf("err = %#v, want %s naming RTA_OUTPUT", err, CodeOutputInvalid)
	}
	out, errOut, err = runWith(t, testRegistry(t), broken, "doctor", "-o", "json")
	if !isDoctorFailure(err) {
		t.Fatalf("%v %q", err, errOut)
	}
	var report struct{ Rows [][]string }
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range report.Rows {
		found = found || (len(r) == 3 && r[0] == "output" && r[1] == "error" && strings.Contains(r[2], "RTA_OUTPUT"))
	}
	if !found {
		t.Errorf("doctor has no failing output row over a broken file:\n%s", out)
	}
}

// A good default is no row at all: the config row already says what it is.
func TestDoctorSaysNothingAboutAWorkingOutputDefault(t *testing.T) {
	t.Setenv("RTA_OUTPUT", "")
	out, errOut, err := runWith(t, testRegistry(t), "output: yaml\n", "doctor", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if strings.Contains(out, `"output"`) {
		t.Errorf("a working default earned a row:\n%s", out)
	}
}

// --wide draws a table at its natural width whatever the terminal is: every
// column, every value whole, a row a line. A format a script reads is never
// fitted to a width, so the flag changes nothing in one.
func TestWideDrawsTheWholeTableAndLeavesTheMachineFormatsAlone(t *testing.T) {
	t.Setenv("COLUMNS", "40")
	const note = "a note long enough that forty cells cannot hold it beside the rest"
	const profiles = "profiles:\n  staging:\n    note: " + note + "\n    plugins:\n      db: {}\n"
	const heading = "PROFILE  PLUGINS  STATUS  SCREEN  THEME  NOTE"
	narrow, errOut, err := runWith(t, setRegistry(t), profiles, "profile", "list")
	if err != nil {
		t.Fatalf("%v %s", err, errOut)
	}
	if strings.HasPrefix(narrow, heading) {
		t.Fatalf("forty cells drew the whole grid, so --wide shows nothing here:\n%s", narrow)
	}
	wide, errOut, err := runWith(t, setRegistry(t), profiles, "profile", "list", "--wide")
	if err != nil {
		t.Fatalf("%v %s", err, errOut)
	}
	if !strings.HasPrefix(wide, heading) || !strings.Contains(wide, note) {
		t.Errorf("--wide did not draw every column with every value whole:\n%s", wide)
	}
	for _, format := range []string{"json", "yaml", "csv", "md"} {
		plain, _, _ := runWith(t, setRegistry(t), profiles, "profile", "list", "-o", format)
		widened, _, _ := runWith(t, setRegistry(t), profiles, "profile", "list", "-o", format, "--wide")
		if plain != widened {
			t.Errorf("--wide changed -o %s:\n%s\nwant\n%s", format, widened, plain)
		}
	}
}

// --no-trunc fits a table to the width as a plain run does, and lets a value
// too long for its column wrap inside it where a plain run cuts it to the
// row's one line. Beside --wide, --wide wins: at its natural width a value has
// nothing to wrap. A format a script reads is changed by neither.
func TestNoTruncWrapsWhatTheWidthWouldCut(t *testing.T) {
	t.Setenv("COLUMNS", "60")
	const note = "a note long enough that sixty cells cannot hold it beside the rest of its row"
	const profiles = "profiles:\n  staging:\n    note: " + note + "\n    plugins:\n      db: {}\n"
	run := func(args ...string) string {
		t.Helper()
		out, errOut, err := runWith(t, setRegistry(t), profiles, append([]string{"profile", "list"}, args...)...)
		if err != nil {
			t.Fatalf("%v %s", err, errOut)
		}
		return out
	}
	widest := func(out string) int {
		n := 0
		for _, line := range strings.Split(out, "\n") {
			n = max(n, len([]rune(line)))
		}
		return n
	}
	cut := run()
	if strings.Contains(cut, note) || !strings.Contains(cut, "…") || widest(cut) > 60 {
		t.Fatalf("a plain run did not cut the note to the width:\n%s", cut)
	}
	wrapped := run("--no-trunc")
	if strings.Contains(wrapped, "…") || widest(wrapped) > 60 {
		t.Errorf("--no-trunc cut a value or ran past the width:\n%s", wrapped)
	}
	for _, word := range strings.Fields(note) {
		if !strings.Contains(wrapped, word) {
			t.Errorf("--no-trunc lost %q:\n%s", word, wrapped)
		}
	}
	if both, wide := run("--no-trunc", "--wide"), run("--wide"); both != wide {
		t.Errorf("--wide did not win over --no-trunc:\n%s\nwant\n%s", both, wide)
	}
	for _, format := range []string{"json", "yaml", "csv", "md"} {
		if plain, untrunc := run("-o", format), run("-o", format, "--no-trunc"); plain != untrunc {
			t.Errorf("--no-trunc changed -o %s:\n%s\nwant\n%s", format, untrunc, plain)
		}
	}
}

// A capability cuts what it says to fit a screen only where the answer is drawn on
// one, and a json answer is exact however json was asked for. It is told which it
// is before it runs, by whichever of the flag, the environment and the config file
// won: read from the first two alone, `output: json` in the file was a json of the
// columns a screen has room for.
func TestACapabilityIsToldWhichReaderItsAnswerIsWrittenFor(t *testing.T) {
	was := stdio.MachineReadable()
	t.Cleanup(func() { stdio.SetMachineReadable(was) })
	for _, tc := range []struct {
		name, file, env string
		args            []string
		want            bool
	}{
		{"nothing asks for one", "", "", nil, false},
		{"the file", "output: json\n", "", nil, true},
		{"the long name of one in the file", "output: markdown\n", "", nil, true},
		{"pretty in the file", "output: pretty\n", "", nil, false},
		{"the environment", "", "csv", nil, true},
		{"the environment over the file", "output: json\n", "pretty", nil, false},
		{"the flag", "", "", []string{"-o", "yaml"}, true},
		{"the flag over the file", "output: json\n", "", []string{"-o", "pretty"}, false},
		{"the flag over the environment", "", "json", []string{"--output=pretty"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RTA_OUTPUT", tc.env)
			stdio.SetMachineReadable(!tc.want)
			asked, told := 0, false
			reg := registry.New()
			if err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo plugin", Capabilities: []plugin.Capability{{
				ID: "demo.reader", Summary: "says who reads it", Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) {
					asked, told = asked+1, stdio.MachineReadable()
					return view.Text{Body: "ok"}, nil
				},
			}}}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := runWith(t, reg, tc.file, append([]string{"demo", "reader"}, tc.args...)...); err != nil || asked != 1 {
				t.Fatalf("the capability ran %d times: %v", asked, err)
			}
			if told != tc.want {
				t.Errorf("it is told a program reads its answer: %v, want %v", told, tc.want)
			}
		})
	}
}
