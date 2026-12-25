package hook

import (
	"os"
	"path/filepath"
	"testing"
)

func healthOf(t *testing.T, env Env, p Params, rec Record) map[string]Health {
	t.Helper()
	conds, err := Conditions(env, p, rec)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Health{}
	for _, c := range conds {
		if c.CLI.Install == nil {
			t.Errorf("Conditions read %s, which rta puts no hooks into", c.CLI.Name)
		}
		out[c.CLI.Name] = c.Health()
	}
	return out
}

func TestConditionsSayWhatEachCLIsHooksAre(t *testing.T) {
	env, p, rec := machine(t, "claude"), params(t), emptyRecord()
	if got := healthOf(t, env, p, rec); got["claude"] != NotInstalled || got["copilot"] != NotHere {
		t.Fatalf("before install: %v, want claude not installed and copilot not here", got)
	}

	if _, _, err := Apply(entry(t, "claude"), env, p, &rec); err != nil {
		t.Fatal(err)
	}
	if got := healthOf(t, env, p, rec)["claude"]; got != Installed {
		t.Errorf("after install: %v, want installed", got)
	}

	// Installed without prompt titles is still installed: how it was asked
	// for is not a fault.
	untitled := p
	untitled.PromptTitles = false
	if got := healthOf(t, env, untitled, rec)["claude"]; got != Installed {
		t.Errorf("read by a reader that asks for no titles: %v, want installed", got)
	}

	// rta moved: its own files, no longer what it writes.
	moved := p
	moved.Binary = "/usr/local/bin/rta"
	if got := healthOf(t, env, moved, rec)["claude"]; got != Outdated {
		t.Errorf("after rta moved: %v, want outdated", got)
	}

	// Hooks recording into a data directory this rta does not read.
	other := p
	other.DataDir = filepath.Join(t.TempDir(), "other")
	if got := healthOf(t, env, other, emptyRecord())["claude"]; got != Elsewhere {
		t.Errorf("read by an rta with another data directory: %v, want elsewhere", got)
	}

	// A file somebody edited.
	hooks := filepath.Join(env.Home, ".claude", "skills", "rta-hooks", "hooks", "hooks.json")
	if err := os.WriteFile(hooks, []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := healthOf(t, env, p, rec)["claude"]; got != Edited {
		t.Errorf("after an edit: %v, want edited", got)
	}
}

// A CLI that is gone while rta's files stay is still reported: its files are
// rta's to take out.
func TestConditionsReportHooksOfACLIThatIsGone(t *testing.T) {
	env, p, rec := machine(t, "claude"), params(t), emptyRecord()
	if _, _, err := Apply(entry(t, "claude"), env, p, &rec); err != nil {
		t.Fatal(err)
	}
	gone := env
	gone.LookPath = machine(t).LookPath
	conds, err := Conditions(gone, p, rec)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range conds {
		if c.CLI.Name == "claude" && (c.Health() != Installed || !c.Found) {
			t.Errorf("claude = %v (found %v), want installed: its home directory is still there", c.Health(), c.Found)
		}
	}
}

func TestHostParamsNameAnAbsoluteBinaryAndDataDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("RTA_DATA_DIR", "data")
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	p, err := HostParams(false)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(dir)
	if p.DataDir != filepath.Join(dir, "data") && p.DataDir != filepath.Join(real, "data") {
		t.Errorf("DataDir = %q, want %q", p.DataDir, filepath.Join(dir, "data"))
	}
	if !filepath.IsAbs(p.Binary) || p.PromptTitles {
		t.Errorf("params = %+v, want an absolute binary and no prompt titles", p)
	}
}

// The hooks carry the rules when the person's own config turns one on, and
// only then.
func TestHostParamsCarryTheRuleFromTheConfig(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", cfg)
	for text, want := range map[string]bool{
		"": false, "hooks:\n  rules:\n    rule_of_two: ask\n": true,
		"hooks:\n  rules:\n    rule_of_two: tell\n": true, "hooks:\n  rules:\n    rule_of_two: off\n": false,
		"hooks: [not, a, block\n": false, "hooks:\n  rules:\n    nudge: tell\n": true,
		"hooks:\n  rules:\n    secret: ask\n": false,
	} {
		if err := os.WriteFile(cfg, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := HostParams(true)
		if err != nil || p.Answering() != want {
			t.Errorf("config %q: answering %v (%+v), %v; want %v", text, p.Answering(), p.Rules, err, want)
		}
	}
}

// Which rules are on is not known while the configuration does not read, and is
// not said to be none of them: hooks that carry the rules are then what this rta
// wrote, and an install over them, which would leave the rules out, is not what
// they need.
func TestHooksThatCarryTheRulesAreNotOutdatedByAConfigurationThatDoesNotRead(t *testing.T) {
	env, rec := machine(t, "claude", "codex"), emptyRecord()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", cfg)
	write := func(text string) Params {
		t.Helper()
		if err := os.WriteFile(cfg, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := HostParams(true)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	apply := func(name string, p Params) {
		t.Helper()
		if _, _, err := Apply(entry(t, name), env, p, &rec); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p Params) map[string]Condition {
		t.Helper()
		conds, err := Conditions(env, p, rec)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Condition{}
		for _, c := range conds {
			out[c.CLI.Name] = c
		}
		return out
	}
	apply("codex", write(""))
	apply("claude", write("hooks:\n  rules:\n    secret: tell\n"))
	p := write("hooks:\n  rules:\n    secret: tell\n  keep: [\n")
	if p.RulesUnread == nil {
		t.Fatal("the parameters do not say that the rules could not be read")
	}
	got := read(p)
	if c := got["claude"]; c.Health() != Installed || !c.RulesUnread || c.OtherRules || c.Since.IsZero() {
		t.Errorf("Claude Code's, which carry the rules: %v, unread %v, other rules %v, since %v",
			c.Health(), c.RulesUnread, c.OtherRules, c.Since)
	}
	if c := got["codex"]; c.Health() != Installed || c.RulesUnread {
		t.Errorf("Codex's, written with every rule off: %v, unread %v", c.Health(), c.RulesUnread)
	}
	moved := p
	moved.Binary = "/usr/local/bin/rta"
	if c := read(moved)["claude"]; c.Health() != Outdated || c.RulesUnread {
		t.Errorf("hooks an rta at another path wrote: %v, unread %v", c.Health(), c.RulesUnread)
	}
	if mended := write("hooks:\n  rules:\n    secret: tell\n"); mended.RulesUnread != nil || read(mended)["claude"].RulesUnread {
		t.Error("mended, the rules are still said not to be read")
	}
}
