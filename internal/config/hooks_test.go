package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHooksRetentionReadsWhatTheFileSays(t *testing.T) {
	for _, c := range []struct {
		name string
		h    Hooks
		keep time.Duration
		max  int64
	}{
		{"nothing stated", Hooks{}, 0, 0},
		{"two weeks and 10 MB", Hooks{Keep: "14d", MaxMB: 10}, 14 * 24 * time.Hour, 10 << 20},
		{"a value that is no length of time", Hooks{Keep: "banana"}, 0, 0},
		{"less than a day", Hooks{Keep: "2h"}, 0, 0},
		{"more than ten years", Hooks{Keep: "3651d"}, 0, 0},
		{"a size out of range", Hooks{Keep: "7d", MaxMB: 20000}, 7 * 24 * time.Hour, 0},
	} {
		keep, max := c.h.Retention()
		if keep != c.keep || max != c.max {
			t.Errorf("%s: %+v keeps %s and %d bytes, want %s and %d", c.name, c.h, keep, max, c.keep, c.max)
		}
	}
}

// A working directory's .rta.yaml is a file somebody else filled: one that
// could shorten the record would delete the person's history when an agent
// starts a session in that directory.
func TestTrustedHooksIgnoresAFileNobodyNamed(t *testing.T) {
	c := Config{Hooks: Hooks{Keep: "1d", MaxMB: 1}}
	if got := c.TrustedHooks(); got != (Hooks{}) {
		t.Fatalf("an untrusted file's hooks: block was honoured: %+v", got)
	}
	c.trusted = true
	if got := c.TrustedHooks(); got != c.Hooks {
		t.Fatalf("the operator's own file's hooks: block was not honoured: %+v", got)
	}
}

// A rule the receiver cannot read is off, never an error: the hook answers an
// AI CLI before each call, and a typo in this file must not fail every one of
// them. `rta config check` is where the typo is named.
func TestRuleOfTwoReadsOffTellAsk(t *testing.T) {
	for text, want := range map[string]string{
		"": RuleOff, "off": RuleOff, "tell": RuleTell, "ask": RuleAsk, " ask ": RuleAsk,
		"maybe": RuleOff, "ASK": RuleOff,
	} {
		if got := (HookRules{RuleOfTwo: text}).Resolved().RuleOfTwo; got != want {
			t.Errorf("rule_of_two %q reads as %q, want %q", text, got, want)
		}
	}
}

// The rules that tell take off or tell; only the rule of two asks, since a
// question in the CLI's prompt is for the one call that completes it.
func TestEveryRuleParses(t *testing.T) {
	for _, name := range HookRuleNames() {
		for text, want := range map[string]string{"": RuleOff, "off": RuleOff, " tell ": RuleTell} {
			if got, err := ParseRule(name, text); err != nil || got != want {
				t.Errorf("%s %q: %q, %v, want %q", name, text, got, err, want)
			}
		}
	}
	if got, err := ParseRule(RuleOfTwo, "ask"); err != nil || got != RuleAsk {
		t.Fatalf("rule_of_two ask: %q, %v", got, err)
	}
	if _, err := ParseRule(RuleOfTwo, "maybe"); err == nil || !strings.Contains(err.Error(), "off, tell or ask") {
		t.Fatalf("rule_of_two maybe: %v, want an error naming the three words", err)
	}
	if _, err := ParseRule(RuleSecret, "ask"); err == nil || !strings.Contains(err.Error(), "write off or tell") {
		t.Fatalf("secret ask: %v, want an error saying the rule only tells", err)
	}
	if _, err := ParseRule("nope", "tell"); err == nil || !strings.Contains(err.Error(), "rule_of_two") {
		t.Fatalf("an unknown rule: %v, want an error naming the rules", err)
	}
	if got := HookRuleNames(); strings.Join(got, " ") != "rule_of_two secret destructive nudge rta_commands" {
		t.Fatalf("the rules, in the order they are listed: %v", got)
	}
}

// Each rule is named in a view by the words its tell starts with, and a name
// that is no rule is shown as it came.
func TestEveryRuleHasALabel(t *testing.T) {
	want := map[string]string{
		RuleOfTwo: "rule of two", RuleSecret: "secret", RuleDestructive: "destructive",
		RuleNudge: "nudge", RuleRTACommands: "rta command",
	}
	for _, name := range HookRuleNames() {
		if got := HookRuleLabel(name); got != want[name] {
			t.Errorf("%s: label %q, want %q", name, got, want[name])
		}
	}
	if got := HookRuleLabel("someday_rule"); got != "someday_rule" {
		t.Errorf("a name that is no rule: %q", got)
	}
}

// A rule the hooks cannot read is off, each on its own: one typo turns off
// the rule it is in and no other.
func TestResolvedReadsEveryRuleAndTurnsAnUnreadableOneOff(t *testing.T) {
	got := HookRules{Secret: "ask", Destructive: "tell", Nudge: " tell"}.Resolved()
	want := HookRules{RuleOfTwo: RuleOff, Secret: RuleOff, Destructive: RuleTell, Nudge: RuleTell, RTACommands: RuleOff}
	if got != want {
		t.Fatalf("resolved %+v, want %+v", got, want)
	}
	if !got.AnyOn() || (HookRules{}).AnyOn() || (HookRules{Secret: "ask"}).AnyOn() {
		t.Fatalf("AnyOn: %v for %+v, %v for none, %v for an unreadable one", got.AnyOn(), got,
			(HookRules{}).AnyOn(), (HookRules{Secret: "ask"}).AnyOn())
	}
	var r HookRules
	for i, name := range HookRuleNames() {
		r.Set(name, []string{"a", "b", "c", "d", "e"}[i])
	}
	if r != (HookRules{RuleOfTwo: "a", Secret: "b", Destructive: "c", Nudge: "d", RTACommands: "e"}) {
		t.Fatalf("Set put the values in the wrong fields: %+v", r)
	}
	for i, name := range HookRuleNames() {
		if r.Get(name) != []string{"a", "b", "c", "d", "e"}[i] {
			t.Fatalf("Get(%s) = %q", name, r.Get(name))
		}
	}
}

// A repository's .rta.yaml is a file somebody else filled. A rule it turned
// on would put a prompt in front of the person's calls in that directory, and
// one it turned off is no protection the person chose; neither is theirs.
func TestAWorkingDirectoryConfigTurnsNoRuleOn(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{".rta.yaml": "hooks:\n  rules:\n    rule_of_two: ask\n"})
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	t.Chdir(dir)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Hooks.Rules.RuleOfTwo != RuleAsk {
		t.Fatalf("the file was not the one read: %+v", cfg.Hooks)
	}
	if got := cfg.TrustedHooks().Rules.Resolved().RuleOfTwo; got != RuleOff {
		t.Fatalf("a working-directory file turned the rule %q", got)
	}
}

// The receiver re-reads the rules only when this changes, so it has to change
// with every byte the parse depends on, and with nothing else.
func TestFingerprintFollowsTheBytes(t *testing.T) {
	dir := layout(t, map[string]string{"config.yaml": "hooks:\n  rules:\n    rule_of_two: ask\n"})
	first, ok := Fingerprint()
	if !ok || len(first) != 64 {
		t.Fatalf("fingerprint %q, %v", first, ok)
	}
	if again, _ := Fingerprint(); again != first {
		t.Fatalf("the same bytes printed %q, then %q", first, again)
	}

	main := filepath.Join(dir, "config.yaml")
	info, err := os.Stat(main)
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{"config.yaml": "hooks:\n  rules:\n    rule_of_two: off\n"})
	if err := os.Chtimes(main, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	edited, _ := Fingerprint()
	if edited == first {
		t.Fatal("an edit of the same size at the same time left the print as it was")
	}

	writeFiles(t, dir, map[string]string{"config.d/10-more.yaml": "output: json\n"})
	if added, _ := Fingerprint(); added == edited {
		t.Fatal("a drop-in added left the print as it was")
	}

	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	if err := os.Chmod(main, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(main, 0o600) })
	if fp, ok := Fingerprint(); ok {
		t.Fatalf("a file that does not read printed %q", fp)
	}
}
