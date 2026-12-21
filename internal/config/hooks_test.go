package config

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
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
	if got := c.TrustedHooks(); !got.IsZero() {
		t.Fatalf("an untrusted file's hooks: block was honoured: %+v", got)
	}
	c.trusted = true
	if got := c.TrustedHooks(); !reflect.DeepEqual(got, c.Hooks) {
		t.Fatalf("the operator's own file's hooks: block was not honoured: %+v", got)
	}
}

// The prices are the one hooks: key that is a map, and a map is not
// comparable, so the block is asked whether it states anything and never
// compared with its zero value.
func TestHooksIsZeroOnlyWhenNothingIsStated(t *testing.T) {
	if !(Hooks{}).IsZero() || !(Hooks{Prices: map[string]Price{}}).IsZero() {
		t.Error("a block that states nothing is not zero")
	}
	for name, h := range map[string]Hooks{
		"keep":         {Keep: "14d"},
		"max_mb":       {MaxMB: 10},
		"rules":        {Rules: HookRules{Nudge: RuleTell}},
		"usage_keep":   {UsageKeep: "90d"},
		"plans":        {Plans: HookPlans{Copilot: "1000 credits"}},
		"prices":       {Prices: map[string]Price{"mirai/code": {Input: dollars(0.2)}}},
		"a free price": {Prices: map[string]Price{"mirai/code": {}}},
	} {
		if h.IsZero() {
			t.Errorf("a block that states %s is zero", name)
		}
	}
}

func dollars(v float64) *float64 { return &v }

func TestUsageKeepTakesDaysWithinItsBounds(t *testing.T) {
	for _, c := range []struct {
		text string
		want time.Duration
	}{
		{"400d", 400 * 24 * time.Hour},
		{"", 0},
		{"  ", 0},
		{" 90d ", 90 * 24 * time.Hour},
		{"30d", MinUsageKeep},
		{"3650d", MaxUsageKeep},
		{"720h", 30 * 24 * time.Hour},
	} {
		got, err := ParseUsageKeep(c.text)
		if err != nil || got != c.want {
			t.Errorf("%q: %s, %v, want %s", c.text, got, err, c.want)
		}
	}
	for _, text := range []string{"29d", "3651d", "0", "12h"} {
		_, err := ParseUsageKeep(text)
		var outside *RangeError
		if !errors.As(err, &outside) || !strings.Contains(err.Error(), "from 30d to 3650d") {
			t.Errorf("%q: %v, want a range error naming 30d to 3650d", text, err)
		}
	}
	for _, text := range []string{"soon", "400", "-5d"} {
		_, err := ParseUsageKeep(text)
		var outside *RangeError
		if err == nil || errors.As(err, &outside) {
			t.Errorf("%q: %v, want an error that is no range error", text, err)
		}
	}
	if DefaultUsageKeep < MinUsageKeep || DefaultUsageKeep > MaxUsageKeep {
		t.Errorf("the default %s is outside what the totals can keep", DefaultUsageKeep)
	}
}

func TestACopilotAllowanceIsCreditsOrRequests(t *testing.T) {
	for text, want := range map[string]Allowance{
		"1000 credits":    {1000, "credits"},
		"1 credit":        {1, "credits"},
		"300 requests":    {300, "requests"},
		"1 request":       {1, "requests"},
		" 7000 credits ":  {7000, "credits"},
		"1000000 credits": {1000000, "credits"},
	} {
		got, err := ParseAllowance(text)
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v, want %+v", text, got, err, want)
		}
	}
	for _, text := range []string{
		"1,000 credits", "1000", "1000 tokens", "", "credits", "-5 credits", "+5 credits", "1.5 credits",
		"1000 Credits", "1000credits", "1000 credits a month",
	} {
		_, err := ParseAllowance(text)
		var outside *RangeError
		if err == nil || errors.As(err, &outside) || !strings.Contains(err.Error(), "`1000 credits` or `300 requests`") {
			t.Errorf("%q: %v, want an error that shows how to write it", text, err)
		}
	}
	for _, text := range []string{"0 credits", "1000001 credits", "99999999999999999999 requests"} {
		_, err := ParseAllowance(text)
		var outside *RangeError
		if !errors.As(err, &outside) {
			t.Errorf("%q: %v, want a range error", text, err)
		}
	}
}

func TestAPriceNeedsInputOrOutput(t *testing.T) {
	for name, p := range map[string]Price{
		"an input":           {Input: dollars(0.2)},
		"an output":          {Output: dollars(1.5)},
		"a free model":       {Input: dollars(0), Output: dollars(0)},
		"every figure":       {Input: dollars(3), Output: dollars(15), CacheRead: dollars(0.3), CacheWrite: dollars(3.75), CacheWrite1h: dollars(6)},
		"an input and cache": {Input: dollars(1), CacheRead: dollars(0.1)},
	} {
		if err := CheckPrice("mirai/code", p); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, p := range map[string]Price{
		"nothing":                {},
		"only a cache price":     {CacheRead: dollars(0.1)},
		"a negative input":       {Input: dollars(-1)},
		"a negative cache write": {Input: dollars(1), CacheWrite: dollars(-0.5)},
		"an input that is NaN":   {Input: dollars(math.NaN())},
		"an output at infinity":  {Output: dollars(math.Inf(1))},
		"a 1h write that is NaN": {Input: dollars(1), CacheWrite1h: dollars(math.NaN())},
	} {
		if err := CheckPrice("mirai/code", p); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAPriceNamesAModelOfAReasonableLength(t *testing.T) {
	p := Price{Input: dollars(1)}
	for _, model := range []string{"mirai/code", "gpt-5.1", strings.Repeat("m", 200)} {
		if err := CheckPrice(model, p); err != nil {
			t.Errorf("%.20q: %v", model, err)
		}
	}
	for _, model := range []string{"", strings.Repeat("m", 201)} {
		if err := CheckPrice(model, p); err == nil {
			t.Errorf("%.20q was accepted as a model name", model)
		}
	}
}

// Usage is read where the totals are kept, which never fails over a typo in
// this file: a value it cannot read is not set, and `rta config check` is where
// it is named.
func TestUsageReadsWhatTheHooksSayAndSetsAsideWhatItCannot(t *testing.T) {
	keep, allowance, prices := (Hooks{}).Usage()
	if keep != 0 || len(allowance) != 0 || len(prices) != 0 {
		t.Errorf("nothing stated: %s, %v, %v", keep, allowance, prices)
	}

	keep, allowance, prices = Hooks{
		UsageKeep: "90d",
		Plans:     HookPlans{Copilot: "1000 credits"},
		Prices: map[string]Price{
			"mirai/code": {Input: dollars(0.2)},
			"empty":      {},
			"":           {Input: dollars(1)},
			"negative":   {Input: dollars(-1)},
		},
	}.Usage()
	if keep != 90*24*time.Hour {
		t.Errorf("keep %s, want 90d", keep)
	}
	if want := map[string]Allowance{"copilot": {1000, "credits"}}; !reflect.DeepEqual(allowance, want) {
		t.Errorf("allowance %v, want %v", allowance, want)
	}
	if want := map[string]Price{"mirai/code": {Input: dollars(0.2)}}; !reflect.DeepEqual(prices, want) {
		t.Errorf("prices %v, want only the one that can be priced from", prices)
	}

	keep, allowance, prices = Hooks{
		UsageKeep: "2d", Plans: HookPlans{Copilot: "lots"}, Prices: map[string]Price{"x": {}},
	}.Usage()
	if keep != 0 || len(allowance) != 0 || len(prices) != 0 {
		t.Errorf("nothing that can be read: %s, %v, %v", keep, allowance, prices)
	}
}

// A file that states only the prices still states the hooks: block, which
// lives in one file like every unit, and a write to a key of it goes to that
// file and leaves the other alone.
func TestHooksWithPricesMergeAcrossLayers(t *testing.T) {
	dir := layout(t, map[string]string{
		"config.yaml":             "output: json\n",
		"config.d/10-prices.yaml": "hooks:\n  prices:\n    mirai/code:\n      input: 0.2\n      output: 1.5\n",
	})
	cfg, err := LoadFile()
	if err != nil {
		t.Fatalf("a file with only prices, beside one with no hooks: %v", err)
	}
	price, ok := cfg.Hooks.Prices["mirai/code"]
	if !ok || price.Input == nil || *price.Input != 0.2 || price.Output == nil || *price.Output != 1.5 || price.CacheRead != nil {
		t.Fatalf("the prices read back as %+v", cfg.Hooks.Prices)
	}
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		stated := false
		for _, unit := range f.Units {
			stated = stated || unit == "hooks"
		}
		if stated != (filepath.Base(f.Path) == "10-prices.yaml") {
			t.Errorf("%s states hooks = %v", filepath.Base(f.Path), stated)
		}
	}

	err = Mutate(func(cfg Config) (Config, bool) {
		cfg.Hooks.UsageKeep = "90d"
		return cfg, true
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "config.yaml")); got != "output: json\n" {
		t.Errorf("the config file after a write to hooks.usage_keep:\n%s\nwant it as it was", got)
	}
	drop := read(t, filepath.Join(dir, "config.d", "10-prices.yaml"))
	if !strings.Contains(drop, "usage_keep: 90d") || !strings.Contains(drop, "mirai/code:") || !strings.Contains(drop, "input: 0.2") {
		t.Errorf("the drop-in after the write:\n%s\nwant the new key beside the prices", drop)
	}

	writeFiles(t, dir, map[string]string{"config.yaml": "hooks:\n  keep: 14d\n"})
	if _, err := LoadFile(); err == nil || !strings.Contains(err.Error(), "the `hooks:` block is stated in both") {
		t.Errorf("hooks stated in two files: %v, want it refused", err)
	}
}

// A prices block moves the dollar figure of every count rta shows, so a
// repository's .rta.yaml, which anybody can have filled, may not state one.
func TestTrustedHooksIgnoresPricesFromAFileNobodyNamed(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{".rta.yaml": "hooks:\n  usage_keep: 30d\n  prices:\n    mirai/code:\n      input: 0.2\n"})
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	t.Chdir(dir)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Hooks.Prices) != 1 {
		t.Fatalf("the file was not the one read: %+v", cfg.Hooks)
	}
	if got := cfg.TrustedHooks(); got.Prices != nil || got.UsageKeep != "" {
		t.Fatalf("a working-directory file's prices or totals' keep were honoured: %+v", got)
	}

	layout(t, map[string]string{"config.yaml": "hooks:\n  prices:\n    mirai/code:\n      input: 0.2\n"})
	named, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := named.TrustedHooks().Prices; len(got) != 1 {
		t.Fatalf("a file the operator named lost its prices: %+v", got)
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
