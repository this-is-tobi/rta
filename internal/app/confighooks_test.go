package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestHooksRetentionIsASetting(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"hooks.keep", "14d"}, "keep: 14d"},
		{[]string{"hooks.keep", "336h"}, "keep: 14d"},
		{[]string{"hooks.max_mb", "128"}, "max_mb: 128"},
	} {
		_, errOut, file, err := configRun(t, reg, "", append([]string{"config", "set"}, c.args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.args, err, errOut)
		}
		if !strings.Contains(file, "hooks:") || !strings.Contains(file, c.want) {
			t.Errorf("%v: the file lacks %q:\n%s", c.args, c.want, file)
		}
	}
	_, errOut, file, err := configRun(t, reg, "hooks:\n  keep: 14d\n  max_mb: 128\n", "config", "unset", "hooks.keep")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if strings.Contains(file, "keep:") || !strings.Contains(file, "max_mb: 128") {
		t.Errorf("unset hooks.keep left:\n%s", file)
	}
}

func TestHooksRetentionRefusesWhatItCannotKeep(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		name, code string
		args       []string
	}{
		{"less than a day", "core.config.set.range", []string{"hooks.keep", "2h"}},
		{"more than ten years", "core.config.set.range", []string{"hooks.keep", "4000d"}},
		{"not a length of time", "core.config.set.type", []string{"hooks.keep", "soon"}},
		{"a size of nothing", "core.config.set.range", []string{"hooks.max_mb", "0"}},
		{"a size that is not a number", "core.config.set.type", []string{"hooks.max_mb", "big"}},
	} {
		_, errOut, file, err := configRun(t, reg, "", append([]string{"config", "set"}, c.args...)...)
		if err == nil || codeOf(t, errOut) != c.code {
			t.Errorf("%s: accepted, or refused as %q: %v", c.name, codeOf(t, errOut), err)
		}
		if file != "" {
			t.Errorf("%s: a refused value was written:\n%s", c.name, file)
		}
	}
}

func TestConfigCheckSaysARetentionItCannotRead(t *testing.T) {
	out, _, _, err := configRun(t, configRegistry(t), "hooks:\n  keep: banana\n  max_mb: 99999\n", "config", "check", "-o", "pretty")
	if err == nil || ExitCode(err) != 1 {
		t.Fatalf("exit %d, %v", ExitCode(err), err)
	}
	for _, want := range []string{"hooks.keep", "hooks.max_mb", "30 days"} {
		if !strings.Contains(out, want) {
			t.Errorf("check does not say %q:\n%s", want, out)
		}
	}
}

// The way back names the unit, as hooks.keep's does: "its default, 64" was a
// number with nothing to say what of.
func TestHooksMaxMBSaysItsDefaultInMegabytes(t *testing.T) {
	reg := configRegistry(t)
	out, errOut, _, err := configRun(t, reg, "", "config", "set", "hooks.max_mb", "128")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if !strings.Contains(out, "its default, 64 MB") {
		t.Errorf("the answer does not give the default with its unit:\n%s", out)
	}
	_, _, _, err = configRun(t, reg, "", "config", "set", "hooks.max_mb", "0")
	var ve *view.Error
	if !errors.As(err, &ve) || !strings.HasSuffix(ve.Hint, "goes back to 64 MB") {
		t.Errorf("max_mb 0: %v, want a hint giving the default with its unit", err)
	}
}

func TestTheRuleOfTwoIsASetting(t *testing.T) {
	reg := configRegistry(t)
	for _, answer := range []string{"ask", "tell", "off"} {
		_, errOut, file, err := configRun(t, reg, "", "config", "set", "hooks.rules.rule_of_two", answer)
		if err != nil {
			t.Fatalf("%s: %v\n%s", answer, err, errOut)
		}
		cfg, perr := config.Parse([]byte(file))
		if perr != nil || cfg.Hooks.Rules.RuleOfTwo != answer {
			t.Errorf("%s: the file reads back as %+v, %v:\n%s", answer, cfg.Hooks, perr, file)
		}
	}
	_, errOut, file, err := configRun(t, reg, "hooks:\n  keep: 14d\n  rules:\n    rule_of_two: ask\n",
		"config", "unset", "hooks.rules.rule_of_two")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if strings.Contains(file, "rule_of_two") || !strings.Contains(file, "keep: 14d") {
		t.Errorf("unset hooks.rules.rule_of_two left:\n%s", file)
	}
}

// Hooks written without a rule never read it, so turning one on takes an
// install, and turning it off leaves hooks that a call still waits for; between
// tell and ask, the hooks read the setting at their next call and there is
// nothing to do. The receipt says which, since nothing else would.
func TestTheRuleOfTwoSaysWhenTheHooksNeedAnInstall(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		file, set string
		want      bool
	}{
		{"", "ask", true},
		{"hooks:\n  rules:\n    rule_of_two: off\n", "tell", true},
		{"hooks:\n  rules:\n    rule_of_two: tell\n", "ask", false},
		{"hooks:\n  rules:\n    rule_of_two: ask\n", "off", true},
		{"", "off", false},
	} {
		out, errOut, _, err := configRun(t, reg, c.file, "config", "set", "hooks.rules.rule_of_two", c.set, "-o", "pretty")
		if err != nil {
			t.Fatalf("%q then %s: %v\n%s", c.file, c.set, err, errOut)
		}
		if got := strings.Contains(out, "rta hook install"); got != c.want {
			t.Errorf("%q then %s: names rta hook install = %v, want %v:\n%s", c.file, c.set, got, c.want, out)
		}
	}
}

func TestTheRuleOfTwoRefusesAWordItDoesNotKnow(t *testing.T) {
	_, errOut, file, err := configRun(t, configRegistry(t), "", "config", "set", "hooks.rules.rule_of_two", "maybe")
	if err == nil || codeOf(t, errOut) != "core.config.set.type" {
		t.Fatalf("accepted, or refused as %q: %v", codeOf(t, errOut), err)
	}
	if !strings.Contains(errOut, "off, tell or ask") {
		t.Errorf("the refusal does not name the words:\n%s", errOut)
	}
	if file != "" {
		t.Errorf("a refused value was written:\n%s", file)
	}
}

// Each rule is a key of its own, taking the answers that rule gives: a rule
// that only tells refuses ask.
func TestEachRuleIsAConfigKey(t *testing.T) {
	reg := configRegistry(t)
	for _, name := range config.HookRuleNames() {
		_, errOut, file, err := configRun(t, reg, "", "config", "set", "hooks.rules."+name, "tell")
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, errOut)
		}
		cfg, perr := config.Parse([]byte(file))
		if perr != nil || cfg.Hooks.Rules.Get(name) != config.RuleTell {
			t.Errorf("%s: the file reads back as %+v, %v:\n%s", name, cfg.Hooks, perr, file)
		}
	}
	_, errOut, file, err := configRun(t, reg, "", "config", "set", "hooks.rules.secret", "ask")
	if err == nil || codeOf(t, errOut) != "core.config.set.type" || !strings.Contains(errOut, "write off or tell") {
		t.Fatalf("secret ask: accepted, or refused as %q: %v\n%s", codeOf(t, errOut), err, errOut)
	}
	if file != "" {
		t.Errorf("a refused value was written:\n%s", file)
	}
}

// The hooks are rewritten when the rules go from none on to some, or back:
// a second rule turned on, or one of two turned off, is a setting the hooks
// read at their next call.
func TestATellRuleSaysWhenTheHooksNeedAnInstall(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		file, key, set string
		want           bool
	}{
		{"", "destructive", "tell", true},
		{"hooks:\n  rules:\n    rule_of_two: ask\n", "secret", "tell", false},
		{"hooks:\n  rules:\n    secret: tell\n    nudge: tell\n", "nudge", "off", false},
		{"hooks:\n  rules:\n    secret: tell\n", "secret", "off", true},
		{"hooks:\n  rules:\n    secret: tell\n", "rule_of_two", "ask", false},
	} {
		out, errOut, _, err := configRun(t, reg, c.file, "config", "set", "hooks.rules."+c.key, c.set, "-o", "pretty")
		if err != nil {
			t.Fatalf("%q then %s %s: %v\n%s", c.file, c.key, c.set, err, errOut)
		}
		if got := strings.Contains(out, "rta hook install"); got != c.want {
			t.Errorf("%q then %s %s: names rta hook install = %v, want %v:\n%s", c.file, c.key, c.set, got, c.want, out)
		}
	}
}

// Unsetting the last rule on leaves hooks that every call still waits for,
// which the receipt says as `rta config set ... off` does.
func TestUnsettingTheLastRuleSaysTheHooksStillWait(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		file string
		want bool
	}{
		{"hooks:\n  rules:\n    rule_of_two: ask\n", true},
		{"hooks:\n  rules:\n    rule_of_two: ask\n    secret: tell\n", false},
	} {
		out, errOut, _, err := configRun(t, reg, c.file, "config", "unset", "hooks.rules.rule_of_two", "-o", "pretty")
		if err != nil {
			t.Fatalf("%q: %v\n%s", c.file, err, errOut)
		}
		if got := strings.Contains(out, "rta hook install"); got != c.want {
			t.Errorf("%q: names rta hook install = %v, want %v:\n%s", c.file, got, c.want, out)
		}
	}
}

func TestConfigCheckNamesATellRuleItCannotRead(t *testing.T) {
	out, _, _, err := configRun(t, configRegistry(t), "hooks:\n  rules:\n    nudge: ask\n", "config", "check", "-o", "pretty")
	if err == nil || ExitCode(err) != 1 {
		t.Fatalf("exit %d, %v", ExitCode(err), err)
	}
	for _, want := range []string{"hooks.rules.nudge", "write off or tell", "so the rule is off"} {
		if !strings.Contains(out, want) {
			t.Errorf("check does not say %q:\n%s", want, out)
		}
	}
}

func TestConfigCheckSaysARuleItCannotRead(t *testing.T) {
	out, _, _, err := configRun(t, configRegistry(t), "hooks:\n  rules:\n    rule_of_two: maybe\n", "config", "check", "-o", "pretty")
	if err == nil || ExitCode(err) != 1 {
		t.Fatalf("exit %d, %v", ExitCode(err), err)
	}
	for _, want := range []string{"hooks.rules.rule_of_two", "off, tell or ask", "so the rule is off"} {
		if !strings.Contains(out, want) {
			t.Errorf("check does not say %q:\n%s", want, out)
		}
	}
}
