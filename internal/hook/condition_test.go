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
