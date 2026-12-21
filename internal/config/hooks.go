package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
)

// Hooks is how much of the record of what the AI CLIs reported to their hooks
// rta keeps (internal/activity, `rta hook install`), and what those hooks say
// before a call. Unset, a field is the default: 30 days, 64 MB, every rule off.
type Hooks struct {
	// Keep is how long a day of the record is kept: `14d`, `90d`.
	Keep string `yaml:"keep,omitempty" json:"keep,omitempty"`
	// MaxMB is the most the record takes on disk, in megabytes; the oldest day
	// goes first.
	MaxMB int `yaml:"max_mb,omitempty" json:"max_mb,omitempty"`
	// Rules is what the hooks answer an AI CLI before a call.
	Rules HookRules `yaml:"rules,omitempty" json:"rules,omitempty"`
}

// HookRules is each rule the hooks hold a call to, and what they do when it
// fires: RuleOff, RuleTell or RuleAsk.
type HookRules struct {
	// RuleOfTwo fires before a call that would send outward after the session
	// took in untrusted input, since the person last let such a send through,
	// and touched a secret.
	RuleOfTwo string `yaml:"rule_of_two,omitempty" json:"rule_of_two,omitempty"`
}

// What a rule does when it fires. A rule that tells says so to the person and
// the agent and lets the call run; one that asks puts the question in the AI
// CLI's own prompt, where a CLI that cannot ask is told instead.
const (
	RuleOff  = "off"
	RuleTell = "tell"
	RuleAsk  = "ask"
)

// ParseRuleOfTwo reads hooks.rules.rule_of_two wherever it is written. Nothing
// written is RuleOff.
func ParseRuleOfTwo(text string) (string, error) {
	switch text = strings.TrimSpace(text); text {
	case "":
		return RuleOff, nil
	case RuleOff, RuleTell, RuleAsk:
		return text, nil
	}
	return "", fmt.Errorf("%q is not something the rule can do — write off, tell or ask", text)
}

// RuleOfTwo is what the rule of two does, as the field says it, and RuleOff
// when it says nothing this can read: the hook answers before every call, and
// a typo in this file must fail none of them. `rta config check` names it.
func (h Hooks) RuleOfTwo() string {
	rule, err := ParseRuleOfTwo(h.Rules.RuleOfTwo)
	if err != nil {
		return RuleOff
	}
	return rule
}

// The bounds of what hooks: can say. Less than a day would drop the day being
// written; more than ten years, or ten gigabytes, is a typo and not a choice.
const (
	MinHooksKeep = 24 * time.Hour
	MaxHooksKeep = 3650 * 24 * time.Hour
	MaxHooksMB   = 10240
)

// ParseHooksKeep reads hooks.keep wherever it is written: by `rta config set`,
// by `rta config check`, and by the hook that prunes the record. Nothing
// written is zero and no error, which is "the default".
func ParseHooksKeep(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	d, err := format.ParseDuration(text)
	switch {
	case err != nil:
		return 0, fmt.Errorf("%q is not a length of time — write it with a unit: 14d, 90d", text)
	case d < MinHooksKeep || d > MaxHooksKeep:
		return 0, &RangeError{fmt.Sprintf("%q is outside what the record can keep: from 1d to 3650d", text)}
	}
	return d, nil
}

// CheckHooksMaxMB reads hooks.max_mb: 0 is the default, and anything else is
// held to 1 through MaxHooksMB.
func CheckHooksMaxMB(n int) error {
	if n == 0 || (n >= 1 && n <= MaxHooksMB) {
		return nil
	}
	return &RangeError{fmt.Sprintf("%d MB is outside what the record can take: from 1 to %d", n, MaxHooksMB)}
}

// RangeError is a value of the right kind outside its bounds, told apart from
// one that cannot be read at all, so that `rta config set` names the two
// differently.
type RangeError struct{ Text string }

func (e *RangeError) Error() string { return e.Text }

// Retention is what the record keeps, as the fields say it: how long, and how
// many bytes. A field unset or unreadable is zero, which the record reads as
// its default — the hook that prunes it never fails over a typo in this file,
// and `rta config check` is where the typo is named.
func (h Hooks) Retention() (keep time.Duration, maxBytes int64) {
	keep, _ = ParseHooksKeep(h.Keep)
	if h.MaxMB != 0 && CheckHooksMaxMB(h.MaxMB) == nil {
		maxBytes = int64(h.MaxMB) << 20
	}
	return keep, maxBytes
}

// TrustedHooks is the hooks: block of a file somebody named, and nothing from
// the working-directory fallback. The record is pruned when an agent starts a
// session, in whatever directory the agent was started in, so a repository
// whose .rta.yaml said `keep: 1d` would delete the person's history of every
// other project the moment an agent opened that one. Its rules are no more
// the person's: one turned on would put a prompt in front of their calls in
// that directory, and one turned off is no protection they chose.
func (c Config) TrustedHooks() Hooks {
	if !c.trusted {
		return Hooks{}
	}
	return c.Hooks
}
