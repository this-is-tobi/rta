package aicli

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// The places are looked for by their names, one directory at a time, so one that is spelled
// another way is looked for and never found. A client with none is one whose places nobody
// has looked up, and there is none of those today: the next one says so in its entry, and
// here.
func TestAPlaceAClientReadsIsSpelledAsItIsLookedFor(t *testing.T) {
	for _, c := range Clients() {
		if len(c.Reads) == 0 {
			t.Errorf("%s: nobody has looked up what it reads of a project", c.Name)
		}
		for i, read := range c.Reads {
			name := strings.TrimSuffix(read, "/")
			if name == "" || name != path.Clean(name) || path.IsAbs(name) || strings.HasPrefix(name, "..") || strings.Contains(name, "*") {
				t.Errorf("%s: %q is no place under a directory", c.Name, read)
			}
			if slices.Contains(c.Reads[:i], read) {
				t.Errorf("%s has %s twice", c.Name, read)
			}
			if slices.ContainsFunc(c.Configs, func(f Config) bool { return f.Path == name }) {
				t.Errorf("%s: %s is a file of its configuration", c.Name, read)
			}
		}
	}
}

// What is read above a repository is looked for there by the same names, and by nobody who
// stops at its first directory: Codex, Gemini CLI, Antigravity and Grok Build say that they do.
func TestWhoReadsAboveTheRepository(t *testing.T) {
	want := map[string]string{
		"claude":   "CLAUDE.md CLAUDE.local.md AGENTS.md .claude/CLAUDE.md .claude/AGENTS.md .claude/rules/",
		"copilot":  ".github/skills/",
		"opencode": strings.Join(opencode.Reads, " "),
		"cursor":   "AGENTS.md CLAUDE.md",
	}
	for _, c := range Clients() {
		if got := strings.Join(c.ReadsAbove, " "); got != want[c.Name] {
			t.Errorf("%s reads %q above the repository, want %q", c.Name, got, want[c.Name])
		}
		for _, read := range c.ReadsAbove {
			if !slices.Contains(c.Reads, read) {
				t.Errorf("%s reads %s above the repository and not in it", c.Name, read)
			}
		}
	}
}

// A skill is read when it is called for, and everything else by itself.
func TestTheDirectoriesOfSkillsAreReadOnCall(t *testing.T) {
	var on []string
	for _, c := range Clients() {
		for _, read := range c.Reads {
			if OnCall(read) != strings.Contains(read, "skill") {
				t.Errorf("%s of %s: on call is %v", read, c.Name, OnCall(read))
			}
			if OnCall(read) && !slices.Contains(on, read) {
				on = append(on, read)
			}
		}
	}
	if len(on) < 8 {
		t.Errorf("the directories of skills are %v", on)
	}
}

// What a repository is most often given for an agent, by whom it is read. One that is
// dropped from an entry leaves a file nobody looks at, and nothing else says so.
func TestWhoReadsTheFilesARepositoryHasForAgents(t *testing.T) {
	for read, want := range map[string]string{
		"AGENTS.md":                       "vscode claude copilot codex antigravity opencode cursor grok",
		"CLAUDE.md":                       "vscode claude copilot opencode cursor grok",
		"GEMINI.md":                       "copilot gemini antigravity",
		".github/copilot-instructions.md": "vscode copilot",
		".cursorrules":                    "cursor",
		".agents/skills/":                 "vscode copilot codex gemini antigravity opencode cursor",
		".claude/skills/":                 "vscode claude copilot opencode cursor grok",
		".claude/commands/":               "claude copilot",
		".claude/rules/":                  "vscode claude copilot grok",
		".cursor/rules/":                  "cursor grok",
		".opencode/commands/":             "opencode",
		".codex/agents/":                  "codex",
		".gemini/commands/":               "gemini",
	} {
		var by []string
		for _, c := range Clients() {
			if slices.Contains(c.Reads, read) {
				by = append(by, c.Name)
			}
		}
		wanted := strings.Fields(want)
		slices.Sort(wanted)
		slices.Sort(by)
		if !slices.Equal(by, wanted) {
			t.Errorf("%s is read by %v, want %v", read, by, wanted)
		}
	}
}
