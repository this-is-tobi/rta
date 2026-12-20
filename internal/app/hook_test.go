package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/pkg/view"
)

// hookMachine is a machine for the hook commands: a home of its own, a PATH
// holding only the CLIs named, rta's own directories, and none of the CLIs'
// home variables. Every run of one test shares it.
func hookMachine(t *testing.T, onPath ...string) (home, dataDir string) {
	t.Helper()
	home = t.TempDir()
	bin := t.TempDir()
	for _, name := range onPath {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("RTA_OUTPUT", "")
	dataDir, _ = isolate(t)
	saved := confirmTerminal
	t.Cleanup(func() { confirmTerminal = saved })
	confirmTerminal = func() bool { return false }
	return home, dataDir
}

func hookRun(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := NewRoot(testRegistry(t), "test")
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err = root.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

func errCode(err error) string {
	var ve *view.Error
	if errors.As(err, &ve) {
		return ve.Code
	}
	return ""
}

// homeFiles is every file under home, relative to it.
func homeFiles(t *testing.T, home string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(home, path)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

func claudeHooksFile(home string) string {
	return filepath.Join(home, ".claude", "skills", "rta-hooks", "hooks", "hooks.json")
}

func TestHookInstallShowWritesNothing(t *testing.T) {
	home, dataDir := hookMachine(t, "claude")
	out, _, err := hookRun(t, "hook", "install", "claude", "--show")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{filepath.Join(".claude", "skills", "rta-hooks", "hooks", "hooks.json"),
		"hook claude PreToolUse --data " + dataDir, `"name": "rta-hooks"`} {
		if !strings.Contains(out, want) {
			t.Errorf("--show does not print %q:\n%s", want, out)
		}
	}
	if got := homeFiles(t, home); len(got) != 0 {
		t.Errorf("--show wrote %v", got)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "hook-files.json")); !os.IsNotExist(err) {
		t.Errorf("--show recorded files (%v)", err)
	}
}

func TestHookInstallAtNoTerminalWithoutYesIsRefused(t *testing.T) {
	home, _ := hookMachine(t, "claude")
	_, _, err := hookRun(t, "hook", "install")
	if errCode(err) != CodeConfirmRequired || ExitCode(err) != 3 {
		t.Fatalf("err = %v (exit %d), want %s and exit 3", err, ExitCode(err), CodeConfirmRequired)
	}
	var ve *view.Error
	if errors.As(err, &ve) && !strings.Contains(ve.Hint, "--yes") {
		t.Errorf("hint %q does not say how to confirm", ve.Hint)
	}
	if got := homeFiles(t, home); len(got) != 0 {
		t.Errorf("a refused install wrote %v", got)
	}

	// --dry-run is the plan and no question.
	out, _, err := hookRun(t, "hook", "install", "--dry-run")
	if err != nil || !strings.Contains(out, "rta hook uninstall claude") {
		t.Errorf("--dry-run = %q (%v), want the plan with its undo", out, err)
	}
	if got := homeFiles(t, home); len(got) != 0 {
		t.Errorf("--dry-run wrote %v", got)
	}
}

// An install with nothing named goes to the CLIs found here, and the plan says
// which it left out: a person who has both expects both, and the reason one
// was skipped is the plan's to give, not theirs to guess.
func TestHookInstallPlanNamesTheCLIsNotHere(t *testing.T) {
	hookMachine(t, "claude")
	out, _, err := hookRun(t, "hook", "install", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(out), "not on this machine") || !strings.Contains(out, "GitHub Copilot CLI") {
		t.Errorf("the plan does not say GitHub Copilot CLI is not on this machine:\n%s", out)
	}
}

// A person who has just installed has nothing left to type, and the answer
// is where they learn what reads the record the hooks start.
func TestHookInstallSaysWhereTheSessionsAreRead(t *testing.T) {
	hookMachine(t, "claude")
	out, _, err := hookRun(t, "hook", "install", "--yes", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "rta agent session list") {
		t.Errorf("the answer does not say what reads the sessions:\n%s", out)
	}
}

// Copilot CLI reads a hooks file of the person's own only from a 1.0 release
// on: 0.0.414 reads a repository's .github/hooks and its plugins' and nothing
// in COPILOT_HOME, so an install there succeeds and nothing ever reports. The
// plan says which version reads the file, where the person decides, and so
// does the answer to --yes, which is all that person sees.
func TestHookInstallSaysWhichCopilotCLIReadsTheFile(t *testing.T) {
	hookMachine(t, "copilot")
	plan, _, err := hookRun(t, "hook", "install", "--dry-run", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	answer, _, err := hookRun(t, "hook", "install", "--yes", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"the plan": plan, "the answer": answer} {
		if !strings.Contains(out, "Copilot CLI 1.0.115 or later") {
			t.Errorf("%s does not say which Copilot CLI reads the hooks file:\n%s", name, out)
		}
	}
}

func TestHookInstallAsksAtATerminalAndShowsThePlanFirst(t *testing.T) {
	home, _ := hookMachine(t, "claude", "copilot")
	asked := askedOf(t, "y\n", nil)
	out, errOut, err := hookRun(t, "hook", "install", "--no-color")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, errOut)
	}
	if len(*asked) != 1 || (*asked)[0] != "Install rta's hooks into Claude Code and GitHub Copilot CLI? [y/N] " {
		t.Fatalf("asked %q", *asked)
	}
	for _, want := range []string{"~/.claude/skills/rta-hooks/", "settings.json is not touched",
		"~/.copilot/hooks/rta.json", "rta hook uninstall claude", "rta hook uninstall copilot"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("the plan shown before the question lacks %q:\n%s", want, errOut)
		}
	}
	if _, err := os.Stat(claudeHooksFile(home)); err != nil {
		t.Errorf("not installed after yes: %v", err)
	}
	if !strings.Contains(out, "/reload-plugins") {
		t.Errorf("the answer does not say when it takes effect:\n%s", out)
	}

	// No is nothing written.
	other, _ := hookMachine(t, "claude")
	askedOf(t, "\n", nil)
	_, _, err = hookRun(t, "hook", "install")
	if errCode(err) != CodeConfirmRequired {
		t.Errorf("a declined install = %v, want %s", err, CodeConfirmRequired)
	}
	if got := homeFiles(t, other); len(got) != 0 {
		t.Errorf("a declined install wrote %v", got)
	}
}

func TestHookInstallNamedCLINotFoundIsRefused(t *testing.T) {
	home, _ := hookMachine(t)
	if _, _, err := hookRun(t, "hook", "install", "claude", "--yes"); errCode(err) != "core.hook.not_found" {
		t.Errorf("a CLI not on this machine = %v, want core.hook.not_found", err)
	}
	if _, _, err := hookRun(t, "hook", "install", "--yes"); errCode(err) != "core.hook.not_found" {
		t.Errorf("no CLI on this machine = %v, want core.hook.not_found", err)
	}
	if _, _, err := hookRun(t, "hook", "install", "nope", "--yes"); errCode(err) != CodeUsage {
		t.Errorf("an unknown CLI = %v, want %s", err, CodeUsage)
	}
	if _, _, err := hookRun(t, "hook", "install", "grok", "--yes"); errCode(err) != CodeUsage {
		t.Errorf("a CLI rta hears from but installs nothing into = %v, want %s", err, CodeUsage)
	}
	if got := homeFiles(t, home); len(got) != 0 {
		t.Errorf("a refused install wrote %v", got)
	}
}

func TestHookInstallTwiceIsAlreadyInstalledAndUninstallUndoesIt(t *testing.T) {
	home, _ := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	out, _, err := hookRun(t, "hook", "install", "--yes")
	if err != nil || !strings.Contains(out, "already installed") {
		t.Errorf("a second install = %q (%v), want already installed", out, err)
	}
	out, _, err = hookRun(t, "hook", "uninstall")
	if err != nil || !strings.Contains(out, "removed") {
		t.Errorf("uninstall = %q (%v), want what it removed", out, err)
	}
	if got := homeFiles(t, home); len(got) != 0 {
		t.Errorf("left after uninstall: %v", got)
	}
	out, _, err = hookRun(t, "hook", "uninstall", "claude")
	if err != nil || !strings.Contains(out, "not installed") {
		t.Errorf("a second uninstall = %q (%v), want nothing to remove", out, err)
	}
}

// --dry-run is listed on uninstall, which writes, and is what a person runs to
// see what would go before anything does.
func TestHookUninstallDryRunRemovesNothing(t *testing.T) {
	home, dataDir := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	before := homeFiles(t, home)
	record, err := os.ReadFile(filepath.Join(dataDir, "hook-files.json"))
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := hookRun(t, "hook", "uninstall", "--dry-run", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if got := homeFiles(t, home); !slices.Equal(got, before) {
		t.Errorf("--dry-run left %v, was %v", got, before)
	}
	if after, _ := os.ReadFile(filepath.Join(dataDir, "hook-files.json")); !bytes.Equal(after, record) {
		t.Error("--dry-run rewrote the record of the files rta wrote")
	}
	if !strings.Contains(out, "would remove 2 files") || !strings.Contains(out, "hooks.json") {
		t.Errorf("--dry-run does not say what it would remove:\n%s", out)
	}
}

// A dry run with nothing to write is still a dry run. Once every file was
// there, this rta's or edited since, it went on to the install, answered as
// one and saved the record of the files rta wrote: the same bytes, so only
// the record's time gave it away.
func TestHookInstallDryRunWithNothingToWriteWritesNothing(t *testing.T) {
	home, dataDir := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(dataDir, "hook-files.json")
	long := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, edited := range []bool{false, true} {
		if edited {
			if err := os.WriteFile(claudeHooksFile(home), []byte(`{"hooks":{}}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(record, long, long); err != nil {
			t.Fatal(err)
		}
		out, _, err := hookRun(t, "hook", "install", "--dry-run", "--no-color")
		if err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(record); err != nil || !info.ModTime().Equal(long) {
			t.Errorf("edited %v: --dry-run saved the record of the files rta wrote", edited)
		}
		if strings.Contains(out, "use the CLIs as you do") {
			t.Errorf("edited %v: --dry-run answered as an install:\n%s", edited, out)
		}
		want := "already installed"
		if edited {
			want = "edited since rta wrote it"
		}
		if !strings.Contains(strings.ToLower(out), want) {
			t.Errorf("edited %v: the plan does not say %q:\n%s", edited, want, out)
		}
	}
}

// Hooks rta wrote from a shell with another RTA_DATA_DIR are rta's, not an
// edit: `rta hook status` says so and names the uninstall that moves them,
// and the install said "edited since rta wrote it" and told the person to
// delete the file by hand.
func TestHookInstallSaysWhenTheHooksRecordElsewhere(t *testing.T) {
	_, first := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	plan, _, err := hookRun(t, "hook", "install", "--dry-run", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	answer, _, err := hookRun(t, "hook", "install", "--yes", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"the plan": plan, "the answer": answer} {
		flat := strings.Join(strings.Fields(out), " ")
		if strings.Contains(flat, "edited since rta wrote it") ||
			!strings.Contains(flat, "RTA_DATA_DIR="+first+" rta hook uninstall claude") {
			t.Errorf("%s does not say the hooks are rta's, recording to %s:\n%s", name, first, out)
		}
	}
	if flat := strings.Join(strings.Fields(answer), " "); strings.Contains(flat, "already installed") ||
		!strings.Contains(flat, "Claude Code records elsewhere") {
		t.Errorf("the answer does not say what rta hook status says, records elsewhere:\n%s", answer)
	}
}

// An install that keeps a hook file says of it what `rta hook status` says.
// It answered "already installed" above the very row that named the file as
// edited since rta wrote it.
func TestHookInstallAnswersAsStatusForAnEditedHook(t *testing.T) {
	home, _ := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "claude", "--yes"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeHooksFile(home), []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := hookRun(t, "hook", "install", "claude", "--yes", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(out), " ")
	if strings.Contains(flat, "already installed") || !strings.Contains(flat, "Claude Code edited") ||
		!strings.Contains(flat, "edited since rta wrote it") {
		t.Errorf("the answer does not say what rta hook status says, edited:\n%s", out)
	}
}

// Hooks rta wrote from a shell with another RTA_DATA_DIR are not in this data
// directory's record, and an uninstall said "not installed" and left them
// running. Status says "records elsewhere" and names the uninstall that takes
// them out; the uninstall and its dry run say the same, and that uninstall
// does take them out.
func TestHookUninstallNamesHooksThatRecordElsewhere(t *testing.T) {
	home, first := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	plan, _, err := hookRun(t, "hook", "uninstall", "claude", "--dry-run", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	answer, _, err := hookRun(t, "hook", "uninstall", "claude", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"the plan": plan, "the answer": answer} {
		flat := strings.Join(strings.Fields(out), " ")
		if strings.Contains(flat, "not installed") || !strings.Contains(flat, "Claude Code records elsewhere") ||
			!strings.Contains(flat, "RTA_DATA_DIR="+first+" rta hook uninstall claude") {
			t.Errorf("%s does not name the hooks that record to %s, and what takes them out:\n%s", name, first, out)
		}
	}
	if _, err := os.Stat(claudeHooksFile(home)); err != nil {
		t.Fatalf("the hooks of another data directory were removed: %v", err)
	}
	t.Setenv("RTA_DATA_DIR", first)
	if _, _, err := hookRun(t, "hook", "uninstall", "claude"); err != nil {
		t.Fatal(err)
	}
	if got := homeFiles(t, home); len(got) != 0 {
		t.Errorf("the uninstall the answer named left %v", got)
	}
}

// With no record of what rta wrote — a data directory deleted to start over —
// an uninstall said "not installed" while the hooks went on running, and on
// recording into the data directory they made again.
func TestHookUninstallNamesHooksItHasNoRecordOf(t *testing.T) {
	home, dataDir := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dataDir, "hook-files.json")); err != nil {
		t.Fatal(err)
	}
	out, _, err := hookRun(t, "hook", "uninstall", "claude", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(out), " ")
	if strings.Contains(flat, "not installed") || !strings.Contains(flat, "hooks.json") ||
		!strings.Contains(flat, "not in rta's record of the files it wrote") {
		t.Errorf("the uninstall does not name the hooks it has no record of:\n%s", out)
	}
	if _, err := os.Stat(claudeHooksFile(home)); err != nil {
		t.Errorf("a file rta has no record of writing was removed: %v", err)
	}
}

// "next" sends a person to the sessions the hooks report. An install that
// left every CLI's hooks as somebody else's has none to report, and its kept
// rows already say what to do instead.
func TestHookInstallSaysNextOnlyWhenAHookWillReport(t *testing.T) {
	home, _ := hookMachine(t, "claude")
	out, _, err := hookRun(t, "hook", "install", "claude", "--yes", "--no-color")
	if err != nil || !strings.Contains(out, "use the CLIs as you do") {
		t.Fatalf("the first install = %q (%v), want what to do next", out, err)
	}
	if err := os.WriteFile(claudeHooksFile(home), []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err = hookRun(t, "hook", "install", "claude", "--yes", "--no-color")
	if err != nil || strings.Contains(out, "use the CLIs as you do") {
		t.Errorf("an install that kept the only CLI's edited hooks = %q (%v), want no next", out, err)
	}
}

// A CLI whose one hook file was edited had nothing removed, and the answer
// said "not installed" above the row that named the file it left.
func TestHookUninstallOfAnEditedHookSaysItIsLeft(t *testing.T) {
	home, _ := hookMachine(t, "copilot")
	if _, _, err := hookRun(t, "hook", "install", "copilot", "--yes"); err != nil {
		t.Fatal(err)
	}
	dropIn := filepath.Join(home, ".copilot", "hooks", "rta.json")
	if err := os.WriteFile(dropIn, []byte(`{"version":1,"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := hookRun(t, "hook", "uninstall", "copilot", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(out), " ")
	if strings.Contains(flat, "not installed") || !strings.Contains(flat, "GitHub Copilot CLI left as it is") ||
		!strings.Contains(flat, "edited since rta wrote it") {
		t.Errorf("the uninstall does not say the edited hook is left:\n%s", out)
	}
}

func TestHookUninstallKeepsAnEditedFile(t *testing.T) {
	home, _ := hookMachine(t, "claude")
	if _, _, err := hookRun(t, "hook", "install", "claude", "--yes"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeHooksFile(home), []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := hookRun(t, "hook", "uninstall", "claude")
	if err != nil || !strings.Contains(out, "hooks.json") || !strings.Contains(out, "edited") {
		t.Errorf("uninstall = %q (%v), want the edited file named as kept", out, err)
	}
	if _, err := os.Stat(claudeHooksFile(home)); err != nil {
		t.Errorf("the edited file was removed: %v", err)
	}
}

// statusRows is `rta hook status -o json`'s rows by CLI.
func statusRows(t *testing.T) map[string][]string {
	t.Helper()
	out, _, err := hookRun(t, "hook", "status", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var tbl struct {
		Columns []struct{ Name string }
		Rows    [][]string
	}
	if err := json.Unmarshal([]byte(out), &tbl); err != nil {
		t.Fatalf("status -o json = %q: %v", out, err)
	}
	rows := map[string][]string{}
	for _, r := range tbl.Rows {
		rows[r[0]] = r
	}
	return rows
}

func TestHookStatusSaysLastHeardAndToday(t *testing.T) {
	_, dataDir := hookMachine(t, "claude")
	if r := statusRows(t)["Claude Code"]; len(r) < 5 || r[1] != "not installed" || !strings.Contains(r[4], "rta hook install claude") {
		t.Errorf("before install: %q, want not installed and the command", r)
	}
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	// Two events a second apart, both today however close to midnight this runs.
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	first := now.Add(-2 * time.Minute)
	if first.Before(midnight) {
		first = midnight
	}
	for i, event := range []string{activity.EventSessionStart, activity.EventCall} {
		e := activity.Event{V: 1, At: first.Add(time.Duration(i) * time.Second), CLI: "claude", Session: "s1", Event: event}
		if err := activity.Append(dataDir, e); err != nil {
			t.Fatal(err)
		}
	}
	rows := statusRows(t)
	r := rows["Claude Code"]
	heard := len(r) > 2 && (strings.HasSuffix(r[2], " ago") || r[2] == "just now")
	if len(r) < 5 || r[1] != "installed (plugin)" || !heard || r[3] != "2" || r[4] != "—" {
		t.Errorf("Claude Code = %q, want installed (plugin), heard a moment ago, 2 today, nothing next", r)
	}
	if r := rows["GitHub Copilot CLI"]; len(r) < 2 || r[1] != "not on this machine" {
		t.Errorf("GitHub Copilot CLI = %q, want not on this machine", r)
	}

	// Hooks that record somewhere this rta does not read are said to.
	elsewhere := t.TempDir()
	t.Setenv("RTA_DATA_DIR", elsewhere)
	r = statusRows(t)["Claude Code"]
	if len(r) < 5 || !strings.Contains(strings.Join(r, " "), dataDir) {
		t.Errorf("read from another data directory: %q, want the one the hooks record to", r)
	}
}

func TestDoctorHooksRow(t *testing.T) {
	hookMachine(t)
	if row, ok := report(t)["hooks"]; ok {
		t.Errorf("hooks row %v with no CLI on this machine, want none", row)
	}

	home, dataDir := hookMachine(t, "claude")
	if row := report(t)["hooks"]; row[0] != "ok" || !strings.Contains(row[1], "rta hook install") {
		t.Errorf("found and not installed: %v, want ok with the command", row)
	}
	if _, _, err := hookRun(t, "hook", "install", "--yes"); err != nil {
		t.Fatal(err)
	}
	if err := activity.Append(dataDir, activity.Event{V: 1, At: time.Now(), CLI: "claude", Session: "s", Event: activity.EventCall}); err != nil {
		t.Fatal(err)
	}
	if row := report(t)["hooks"]; row[0] != "ok" || !strings.Contains(row[1], "Claude Code heard") {
		t.Errorf("installed and heard: %v, want ok saying when Claude Code was heard", row)
	}

	if err := os.WriteFile(claudeHooksFile(home), []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if row := report(t)["hooks"]; row[0] != "warn" || !strings.Contains(row[1], "edited") ||
		!strings.Contains(row[1], "rta hook install claude") {
		t.Errorf("an edited hooks file: %v, want warn saying so and how to put rta's back", row)
	}
}

func codexHooksFile(home string) string { return filepath.Join(home, ".codex", "hooks.json") }

// yourCodexHooks is a Codex hooks file of the person's: a hook of theirs, and
// none of rta's.
const yourCodexHooks = `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "python3 ~/.codex/hooks/stop.py"}]}]}}`

func writeHookFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readHookFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// codexEntries is what `rta hook install codex --show -o json` prints, merged
// into a hooks file of the person's as the plan says: each event's group
// added to the same event in theirs. edit changes each command first.
func codexEntries(t *testing.T, into string, edit func(string) string) string {
	t.Helper()
	out, _, err := hookRun(t, "hook", "install", "codex", "--show", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var files struct {
		Pairs []view.Pair `json:"pairs"`
	}
	if err := json.Unmarshal([]byte(out), &files); err != nil || len(files.Pairs) != 1 {
		t.Fatalf("--show -o json = %q (%v), want one file", out, err)
	}
	var ours struct {
		Hooks map[string][]map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(files.Pairs[0].Value), &ours); err != nil {
		t.Fatal(err)
	}
	var doc map[string]map[string][]any
	if err := json.Unmarshal([]byte(into), &doc); err != nil {
		t.Fatal(err)
	}
	for event, groups := range ours.Hooks {
		for _, g := range groups {
			for _, h := range g["hooks"] {
				h["command"] = edit(h["command"].(string))
			}
			doc["hooks"][event] = append(doc["hooks"][event], g)
		}
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// With no hooks file of Codex's, rta writes one, says what Codex asks before
// it runs a hook, and takes it out again.
func TestHookInstallWritesCodexsHooksFileWhereThereIsNone(t *testing.T) {
	home, _ := hookMachine(t, "codex")
	out, _, err := hookRun(t, "hook", "install", "--yes", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(codexHooksFile(home)); err != nil {
		t.Fatalf("no hooks file written: %v", err)
	}
	if !strings.Contains(out, "trust them in /hooks") {
		t.Errorf("the answer does not say Codex runs a hook once it is trusted:\n%s", out)
	}
	if r := statusRows(t)["Codex"]; len(r) < 2 || r[1] != "installed (hooks file)" {
		t.Errorf("status = %q, want installed (hooks file)", r)
	}
	out, _, err = hookRun(t, "hook", "uninstall", "codex", "--no-color")
	if err != nil || !strings.Contains(out, "removed 1 file") {
		t.Errorf("uninstall = %q (%v), want the file rta wrote removed", out, err)
	}
	if got := homeFiles(t, home); len(got) != 0 {
		t.Errorf("left in the home: %v", got)
	}
}

// A hooks file of the person's is never written. The plan and the answer say
// where rta's entries go and how to print them, --show prints them as
// entries to add, status reads them as installed once they are added, and an
// uninstall leaves the file and says what of rta's to take out.
func TestHookInstallNeverWritesYourHooksFile(t *testing.T) {
	home, dataDir := hookMachine(t, "codex")
	path := codexHooksFile(home)
	writeHookFile(t, path, yourCodexHooks)

	plan, _, err := hookRun(t, "hook", "install", "--dry-run", "--no-color")
	if err != nil || !strings.Contains(plan, "add to") || !strings.Contains(plan, "rta hook install codex --show") ||
		!strings.Contains(plan, "never") {
		t.Errorf("plan = %q (%v), want where rta's entries go, how to print them, and what they never do", plan, err)
	}
	answer, _, err := hookRun(t, "hook", "install", "--yes", "--no-color")
	if err != nil || !strings.Contains(answer, "not installed") || !strings.Contains(answer, "rta hook install codex --show") {
		t.Errorf("answer = %q (%v), want not installed and how to print rta's entries", answer, err)
	}
	if strings.Contains(answer, "rta agent session list") {
		t.Errorf("the answer sends the person to sessions no hook reports:\n%s", answer)
	}
	if got := readHookFile(t, path); got != yourCodexHooks {
		t.Errorf("the person's hooks file was written:\n%s", got)
	}
	if r := statusRows(t)["Codex"]; len(r) < 5 || r[1] != "not installed" || r[2] != "—" || r[4] != "rta hook install codex" {
		t.Errorf("status = %q, want not installed, never heard, and the install", r)
	}

	show, _, err := hookRun(t, "hook", "install", "codex", "--show", "--no-color")
	if err != nil || !strings.Contains(show, "add to") || !strings.Contains(show, `under "hooks"`) ||
		!strings.Contains(show, "hook codex PreToolUse --data "+dataDir) {
		t.Errorf("--show = %q (%v), want rta's entries, to add to the person's file", show, err)
	}

	// Added by hand, as --show says.
	merged := codexEntries(t, yourCodexHooks, func(cmd string) string { return cmd })
	writeHookFile(t, path, merged)
	if r := statusRows(t)["Codex"]; len(r) < 2 || r[1] != "installed (in your hooks file)" {
		t.Errorf("status with rta's entries added = %q, want installed in the person's hooks file", r)
	}
	answer, _, err = hookRun(t, "hook", "install", "codex", "--yes", "--no-color")
	if err != nil || !strings.Contains(answer, "already installed") {
		t.Errorf("install with rta's entries added = %q (%v), want already installed", answer, err)
	}

	out, _, err := hookRun(t, "hook", "uninstall", "codex", "--no-color")
	if err != nil || !strings.Contains(out, "left as it is") || !strings.Contains(out, "rta hook codex") {
		t.Errorf("uninstall = %q (%v), want the file left and rta's entries in it named", out, err)
	}
	if got := readHookFile(t, path); got != merged {
		t.Errorf("the uninstall changed the person's hooks file:\n%s", got)
	}
}

// Entries of rta's in a person's hooks file that this rta does not write are
// theirs to change: status says outdated, the doctor and the install say
// what to put in their place, and nothing is written.
func TestHookStatusOfOldEntriesInYourHooksFile(t *testing.T) {
	home, _ := hookMachine(t, "codex")
	path := codexHooksFile(home)
	old := codexEntries(t, yourCodexHooks, func(cmd string) string {
		_, rest, _ := strings.Cut(cmd, " hook codex ")
		return "/opt/old/bin/rta hook codex " + rest
	})
	writeHookFile(t, path, old)
	if r := statusRows(t)["Codex"]; len(r) < 5 || r[1] != "outdated" || r[4] != "rta hook install codex" {
		t.Errorf("status = %q, want outdated and the install", r)
	}
	if row := report(t)["hooks"]; row[0] != "warn" || !strings.Contains(row[1], "~/.codex/hooks.json") ||
		!strings.Contains(row[1], "rta hook install codex") || strings.Contains(row[1], "delete") {
		t.Errorf("doctor = %v, want a warning naming the file and the install, and no deletion", row)
	}
	answer, _, err := hookRun(t, "hook", "install", "codex", "--yes", "--no-color")
	if err != nil || !strings.Contains(answer, "outdated") || !strings.Contains(answer, "take those out") {
		t.Errorf("install = %q (%v), want outdated and what to do with the old entries", answer, err)
	}
	show, _, err := hookRun(t, "hook", "install", "codex", "--show", "--no-color")
	if err != nil || !strings.Contains(show, "take the entries of rta's out of yours, then") {
		t.Errorf("--show = %q (%v), want the old entries taken out before this rta's go in", show, err)
	}
	if got := readHookFile(t, path); got != old {
		t.Errorf("the person's hooks file was written:\n%s", got)
	}
}
