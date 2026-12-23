package hook

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/aicli"
)

// touch writes an empty file at path, last written at at.
func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// Each CLI's sessions, as it writes them: the newest is when it was last used,
// whatever the folders above them say. Every folder here is written now, after
// the sessions, so a reading that took a folder's time for a session's would
// say "now" for all of them.
func TestLastUsedIsTheNewestSessionEachCLIWrote(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	older, newest := now.Add(-48*time.Hour), now.Add(-time.Hour)
	for _, tc := range []struct {
		cli            string
		older, newest  string
		notSessions    []string
		leftOutOfBound string
	}{
		{cli: "claude",
			older:  ".claude/projects/-Users-me-src-app/0b1c.jsonl",
			newest: ".claude/projects/-Users-me-src-web/9f2e.jsonl",
			// A file beside the projects is no session.
			notSessions: []string{".claude/projects/index.json"}},
		{cli: "copilot",
			older: ".copilot/session-state/0b1c/events.jsonl",
			// Before 1.0, a session was one file.
			newest: ".copilot/session-state/9f2e.jsonl",
			// What else a session's folder holds is not what it ran.
			notSessions: []string{".copilot/session-state/0b1c/plan.md", ".copilot/session-state/77aa/workspace.yaml"}},
		{cli: "codex",
			older:       ".codex/sessions/2026/12/18/rollout-2026-12-18T09-00-00-0b1c.jsonl",
			newest:      ".codex/sessions/2026/12/20/rollout-2026-12-20T08-00-00-9f2e.jsonl",
			notSessions: []string{".codex/sessions/2026/12/notes.txt", ".codex/history.jsonl"}},
		{cli: "antigravity",
			older: ".gemini/antigravity-cli/brain/0b1c/.system_generated/logs/transcript.jsonl",
			// The app and the IDE keep theirs apart from the CLI's.
			newest:      ".gemini/antigravity-ide/brain/9f2e/.system_generated/logs/transcript.jsonl",
			notSessions: []string{".gemini/antigravity/brain/77aa/task.md", ".gemini/settings.json"}},
	} {
		t.Run(tc.cli, func(t *testing.T) {
			env := machine(t)
			touch(t, filepath.Join(env.Home, tc.older), older)
			touch(t, filepath.Join(env.Home, tc.newest), newest)
			for _, f := range tc.notSessions {
				touch(t, filepath.Join(env.Home, f), now)
			}
			if got := entry(t, tc.cli).LastUsed(env); !got.Equal(newest) {
				t.Errorf("LastUsed = %v, want the newest session's time %v", got, newest)
			}
		})
	}
}

// A CLI's home moved by its variable is where its sessions are too.
func TestLastUsedReadsTheHomeTheCLIIsTold(t *testing.T) {
	env := machine(t)
	elsewhere := t.TempDir()
	env.Getenv = func(name string) string {
		if name == "CODEX_HOME" {
			return elsewhere
		}
		return ""
	}
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	touch(t, filepath.Join(elsewhere, "sessions/2026/12/20/rollout-a.jsonl"), at)
	touch(t, filepath.Join(env.Home, ".codex/sessions/2026/12/20/rollout-b.jsonl"), time.Now())
	if got := entry(t, "codex").LastUsed(env); !got.Equal(at) {
		t.Errorf("LastUsed = %v, want the session under CODEX_HOME, %v", got, at)
	}
}

// What is not a session the CLI wrote says nothing of when it was used: a
// link, which could lead anywhere and round in a circle, and a hidden file,
// which the system leaves in any folder it shows.
func TestLastUsedFollowsNoLinkAndReadsNoHiddenFile(t *testing.T) {
	env := machine(t)
	now := time.Now().Truncate(time.Second)
	at := now.Add(-48 * time.Hour)
	projects := filepath.Join(env.Home, ".claude/projects")
	touch(t, filepath.Join(projects, "-Users-me-src-app/0b1c.jsonl"), at)
	touch(t, filepath.Join(projects, "-Users-me-src-app/.DS_Store"), now)

	outside := t.TempDir()
	touch(t, filepath.Join(outside, "9f2e.jsonl"), now)
	if err := os.Symlink(outside, filepath.Join(projects, "-Users-me-linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "9f2e.jsonl"), filepath.Join(projects, "-Users-me-src-app/9f2e.jsonl")); err != nil {
		t.Fatal(err)
	}
	// A loop: read as a folder, it would never end.
	if err := os.Symlink(projects, filepath.Join(projects, "-Users-me-src-app/loop")); err != nil {
		t.Fatal(err)
	}
	if got := entry(t, "claude").LastUsed(env); !got.Equal(at) {
		t.Errorf("LastUsed = %v, want the one session file, %v", got, at)
	}
}

func TestLastUsedOfACLIThatWroteNoSessionIsNever(t *testing.T) {
	env := machine(t)
	if err := os.MkdirAll(filepath.Join(env.Home, ".codex/sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "copilot", "codex", "antigravity"} {
		if got := entry(t, name).LastUsed(env); !got.IsZero() {
			t.Errorf("%s: LastUsed = %v, want none", name, got)
		}
	}
	touch(t, filepath.Join(env.Home, ".claude/projects"), time.Now())
	if got := entry(t, "claude").LastUsed(env); !got.IsZero() {
		t.Errorf("a file where the sessions go: LastUsed = %v, want none", got)
	}
}

// A pipe where the sessions' folder would be is not one, and opening it is not
// how to find out: the open waits for a writer, and a status or an overview
// with it.
func TestLastUsedNeverWaitsOnAPipe(t *testing.T) {
	env := machine(t)
	if err := os.MkdirAll(filepath.Join(env.Home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(env.Home, ".codex/sessions"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan time.Time, 1)
	go func() { done <- entry(t, "codex").LastUsed(env) }()
	select {
	case got := <-done:
		if !got.IsZero() {
			t.Errorf("LastUsed = %v, want none", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("LastUsed is waiting on a pipe")
	}
}

// The walk reads so many entries and no more: a home with years of sessions
// costs a status what this one does.
func TestLastUsedReadsNoMoreThanItsBudget(t *testing.T) {
	dir := t.TempDir()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		touch(t, filepath.Join(dir, name+".jsonl"), at)
	}
	budget := 2
	if got := newestSession(dir, aicli.SessionDir{Depth: 1}, 1, &budget); !got.Equal(at) {
		t.Errorf("a budget of two read %v, want a session's time", got)
	}
	if budget != 0 {
		t.Errorf("budget left = %d after two entries of five, want it spent and no more", budget)
	}
	if got := newestSession(dir, aicli.SessionDir{Depth: 1}, 1, &budget); !got.IsZero() {
		t.Errorf("a spent budget read %v", got)
	}
}

// Every CLI rta puts hooks into says where its sessions are, and what to look
// at when they ran unheard — the version it needs among it, when it needs one.
func TestEveryInstallSaysWhereToLookWhenItIsUnheard(t *testing.T) {
	for _, c := range CLIs() {
		if c.Install == nil {
			continue
		}
		if len(c.Sessions) == 0 {
			t.Errorf("%s says nowhere its sessions are", c.Name)
		}
		u := c.Install.Unheard
		if u.Next == "" || u.Hint == "" {
			t.Errorf("%s says nothing to look at when its hooks do not report (%+v)", c.Name, u)
		}
		if c.Install.Needs != "" {
			words := strings.Fields(strings.TrimSuffix(c.Install.Needs, " or later"))
			if version := words[len(words)-1]; !strings.Contains(u.Hint, version) {
				t.Errorf("%s needs %s and its hint %q does not say so", c.Name, c.Install.Needs, u.Hint)
			}
		}
	}
}

// conditionOf is the condition of the CLI named.
func conditionOf(t *testing.T, env Env, p Params, rec Record, name string) Condition {
	t.Helper()
	conds, err := Conditions(env, p, rec)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range conds {
		if c.CLI.Name == name {
			return c
		}
	}
	t.Fatalf("no condition for %s", name)
	return Condition{}
}

// writtenAt sets every file of the CLI's hooks to have been written at at.
func writtenAt(t *testing.T, env Env, c Condition, at time.Time) {
	t.Helper()
	for _, f := range c.Files {
		if err := os.Chtimes(filepath.Join(c.CLI.HomeIn(env), f.Path), at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHooksThatDidNotReportACLIThatRanAreUnheard(t *testing.T) {
	env, p, rec := machine(t, "codex"), params(t), emptyRecord()
	if _, _, err := Apply(entry(t, "codex"), env, p, &rec); err != nil {
		t.Fatal(err)
	}
	installed := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	writtenAt(t, env, conditionOf(t, env, p, rec, "codex"), installed)
	c := conditionOf(t, env, p, rec, "codex")
	if !c.Since.Equal(installed) {
		t.Fatalf("Since = %v, want when the hooks were written, %v", c.Since, installed)
	}
	for _, tc := range []struct {
		name        string
		used, heard time.Time
		want        bool
	}{
		{"never used", time.Time{}, time.Time{}, false},
		{"used before the install", installed.Add(-time.Hour), time.Time{}, false},
		{"used minutes after the install", installed.Add(5 * time.Minute), time.Time{}, false},
		{"used and never heard", installed.Add(time.Hour), time.Time{}, true},
		{"used and heard", installed.Add(time.Hour), installed.Add(59 * time.Minute), false},
		{"heard, then used unheard", installed.Add(3 * time.Hour), installed.Add(time.Hour), true},
		{"heard before the install, used after", installed.Add(time.Hour), installed.Add(-time.Hour), true},
	} {
		if got := c.Unheard(tc.used, tc.heard); got != tc.want {
			t.Errorf("%s: Unheard = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Hooks that are not installed are not unheard: what is wrong with them is
// what a page says, and an install is its answer.
func TestOnlyInstalledHooksAreUnheard(t *testing.T) {
	env, p, rec := machine(t, "codex"), params(t), emptyRecord()
	later := time.Now().Add(time.Hour)
	if c := conditionOf(t, env, p, rec, "codex"); c.Unheard(later, time.Time{}) || !c.Since.IsZero() {
		t.Errorf("not installed: Unheard = true or Since = %v, want neither", c.Since)
	}
	if _, _, err := Apply(entry(t, "codex"), env, p, &rec); err != nil {
		t.Fatal(err)
	}
	moved := p
	moved.Binary = "/usr/local/bin/rta"
	if c := conditionOf(t, env, moved, rec, "codex"); c.Health() != Outdated || c.Unheard(later, time.Time{}) {
		t.Errorf("outdated: %v, Unheard = true, want outdated and not unheard", c.Health())
	}
}

func TestUnheardLineSaysWhenItRanAndWhenItWasHeard(t *testing.T) {
	env, p, rec := machine(t, "codex"), params(t), emptyRecord()
	if _, _, err := Apply(entry(t, "codex"), env, p, &rec); err != nil {
		t.Fatal(err)
	}
	writtenAt(t, env, conditionOf(t, env, p, rec, "codex"), time.Now().Add(-48*time.Hour))
	c := conditionOf(t, env, p, rec, "codex")
	used := time.Now().Add(-20 * time.Minute)
	never := c.UnheardLine(used, time.Time{})
	if !strings.HasPrefix(never, "Codex was used 20m ago") || !strings.Contains(never, "not reported once") ||
		!strings.Contains(never, "2d ago") {
		t.Errorf("never heard: %q, want when it was used, and that its hooks written 2 days ago never reported", never)
	}
	last := c.UnheardLine(used, time.Now().Add(-26*time.Hour))
	if !strings.Contains(last, "last reported 1d ago") {
		t.Errorf("heard yesterday: %q, want when its hooks last reported", last)
	}
}
