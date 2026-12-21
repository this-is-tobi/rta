package config

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
)

// Hooks is how much of the record of what the AI CLIs reported to their hooks
// rta keeps (internal/activity, `rta hook install`), what those hooks say
// before a call, and how the tokens those CLIs used are totalled and priced.
// Unset, a field is the default: 30 days, 64 MB, every rule off, totals kept
// 400 days, no Copilot allowance and rta's own prices.
type Hooks struct {
	// Keep is how long a day of the record is kept: `14d`, `90d`.
	Keep string `yaml:"keep,omitempty" json:"keep,omitempty"`
	// MaxMB is the most the record takes on disk, in megabytes; the oldest day
	// goes first.
	MaxMB int `yaml:"max_mb,omitempty" json:"max_mb,omitempty"`
	// Rules is what the hooks answer an AI CLI before a call.
	Rules HookRules `yaml:"rules,omitempty" json:"rules,omitempty"`
	// UsageKeep is how long the totals of tokens are kept, which is not the
	// record's: the CLIs prune their own history, and the totals are what
	// outlives it.
	UsageKeep string `yaml:"usage_keep,omitempty" json:"usage_keep,omitempty"`
	// Plans is what each plan includes, for the CLI that bills a plan.
	Plans HookPlans `yaml:"plans,omitempty" json:"plans,omitempty"`
	// Prices is what a model costs per million tokens, by model name, that
	// replaces or completes rta's own table of list prices.
	Prices map[string]Price `yaml:"prices,omitempty" json:"prices,omitempty"`
}

// IsZero says whether the block states nothing. Prices is a map, which cannot
// be compared with its zero value, so the places that ask whether a file
// states hooks: ask this.
func (h Hooks) IsZero() bool {
	return h.Keep == "" && h.MaxMB == 0 && h.Rules == (HookRules{}) &&
		h.UsageKeep == "" && h.Plans == (HookPlans{}) && len(h.Prices) == 0
}

// HookPlans is what a plan includes each month, written the way the vendor
// counts it: Copilot as `1000 credits`, or `300 requests` on the plans that
// still count premium requests.
type HookPlans struct {
	// Copilot is the monthly allowance of the person's Copilot plan.
	Copilot string `yaml:"copilot,omitempty" json:"copilot,omitempty"`
}

// Price is what a model costs, in dollars per million tokens. A figure left
// out is one the entry does not state, which is not a price of 0: a model that
// costs nothing says `input: 0`.
type Price struct {
	Input        *float64 `yaml:"input,omitempty" json:"input,omitempty"`
	Output       *float64 `yaml:"output,omitempty" json:"output,omitempty"`
	CacheRead    *float64 `yaml:"cache_read,omitempty" json:"cache_read,omitempty"`
	CacheWrite   *float64 `yaml:"cache_write,omitempty" json:"cache_write,omitempty"`
	CacheWrite1h *float64 `yaml:"cache_write_1h,omitempty" json:"cache_write_1h,omitempty"`
}

// HookRules is each rule the hooks hold a call to, and what they do when it
// fires: RuleOff or RuleTell, and RuleAsk for the rule of two.
type HookRules struct {
	// RuleOfTwo fires before a call that would send outward after the session
	// took in untrusted input, since the person last let such a send through,
	// and touched a secret.
	RuleOfTwo string `yaml:"rule_of_two,omitempty" json:"rule_of_two,omitempty"`
	// Secret fires before a call, not to rta's server, that touches a secret,
	// once a session for each file or command.
	Secret string `yaml:"secret,omitempty" json:"secret,omitempty"`
	// Destructive fires before a shell command that destroys what it cannot
	// give back: a forced push, a hard reset, a dropped table.
	Destructive string `yaml:"destructive,omitempty" json:"destructive,omitempty"`
	// Nudge fires before a program rta has tools for, run directly, where
	// those tools are offered to the CLI, once a session for each program.
	Nudge string `yaml:"nudge,omitempty" json:"nudge,omitempty"`
	// RTACommands fires before a shell call to an rta command that decides
	// what agents may do: those are the person's to run.
	RTACommands string `yaml:"rta_commands,omitempty" json:"rta_commands,omitempty"`
}

// The rules, as the config, the command line and the record name each.
const (
	RuleOfTwo       = "rule_of_two"
	RuleSecret      = "secret"
	RuleDestructive = "destructive"
	RuleNudge       = "nudge"
	RuleRTACommands = "rta_commands"
)

// HookRuleNames is every rule, in the order the config's reference, `rta hook
// rules` and the docs list them.
func HookRuleNames() []string {
	return []string{RuleOfTwo, RuleSecret, RuleDestructive, RuleNudge, RuleRTACommands}
}

// HookRuleLabel is how a view names a rule: the words its tell starts with
// ("rta · destructive: …"), so that what a person read before a call is what
// the session's page says told it. The nudge's sentence names no rule, and
// keeps its name. A name that is no rule, from a record a later rta wrote, is
// shown as it came.
func HookRuleLabel(name string) string {
	switch name {
	case RuleOfTwo:
		return "rule of two"
	case RuleRTACommands:
		return "rta command"
	}
	return name
}

// What a rule does when it fires. A rule that tells says so and lets the call
// run; one that asks puts the question in the AI CLI's own prompt, where a
// CLI that cannot ask is told instead. Only the rule of two asks: it is the
// one whose call can complete what nobody meant, and a prompt before every
// secret read would teach a person to answer yes without reading.
const (
	RuleOff  = "off"
	RuleTell = "tell"
	RuleAsk  = "ask"
)

// RuleAnswers is what the rule name can be set to, nil for no such rule.
func RuleAnswers(name string) []string {
	switch name {
	case RuleOfTwo:
		return []string{RuleOff, RuleTell, RuleAsk}
	case RuleSecret, RuleDestructive, RuleNudge, RuleRTACommands:
		return []string{RuleOff, RuleTell}
	}
	return nil
}

// ParseRule reads hooks.rules.<name> wherever it is written. Nothing written
// is RuleOff.
func ParseRule(name, text string) (string, error) {
	answers := RuleAnswers(name)
	if answers == nil {
		return "", fmt.Errorf("rta has no rule %q — its rules are %s", name, strings.Join(HookRuleNames(), ", "))
	}
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return RuleOff, nil
	case slices.Contains(answers, text):
		return text, nil
	case len(answers) == 2 && text == RuleAsk:
		return "", fmt.Errorf("%s tells and never asks — write off or tell", name)
	case len(answers) == 2:
		return "", fmt.Errorf("%q is not something the rule can do — write off or tell", text)
	}
	return "", fmt.Errorf("%q is not something the rule can do — write off, tell or ask", text)
}

// Get is the rule name as the field says it, "" for no such rule.
func (r HookRules) Get(name string) string {
	if f := r.field(name); f != nil {
		return *f
	}
	return ""
}

// Set states the rule name; a name rta has no rule for changes nothing.
func (r *HookRules) Set(name, value string) {
	if f := r.field(name); f != nil {
		*f = value
	}
}

func (r *HookRules) field(name string) *string {
	switch name {
	case RuleOfTwo:
		return &r.RuleOfTwo
	case RuleSecret:
		return &r.Secret
	case RuleDestructive:
		return &r.Destructive
	case RuleNudge:
		return &r.Nudge
	case RuleRTACommands:
		return &r.RTACommands
	}
	return nil
}

// Resolved is every rule as its field says it, and RuleOff for one that says
// nothing this can read: the hook answers before every call, and a typo in
// this file must fail none of them. `rta config check` names it.
func (r HookRules) Resolved() HookRules {
	var out HookRules
	for _, name := range HookRuleNames() {
		rule, err := ParseRule(name, r.Get(name))
		if err != nil {
			rule = RuleOff
		}
		out.Set(name, rule)
	}
	return out
}

// AnyOn says whether any rule, read as the hooks read it, answers before a
// call: the hooks are then written to wait for rta's answer.
func (r HookRules) AnyOn() bool {
	r = r.Resolved()
	for _, name := range HookRuleNames() {
		if r.Get(name) != RuleOff {
			return true
		}
	}
	return false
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

// The bounds of hooks.usage_keep. A month is the least a total is worth
// keeping, since Claude Code prunes its own transcripts after 30 days unless
// told otherwise and the totals are what is left; more than ten years is a typo
// and not a choice. The default is a year and a margin.
const (
	MinUsageKeep     = 30 * 24 * time.Hour
	MaxUsageKeep     = 3650 * 24 * time.Hour
	DefaultUsageKeep = 400 * 24 * time.Hour
)

// ParseUsageKeep reads hooks.usage_keep wherever it is written, as
// ParseHooksKeep reads hooks.keep: nothing written is zero and no error, which
// is "the default".
func ParseUsageKeep(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	d, err := format.ParseDuration(text)
	switch {
	case err != nil:
		return 0, fmt.Errorf("%q is not a length of time — write it with a unit: 400d, 730d", text)
	case d < MinUsageKeep || d > MaxUsageKeep:
		return 0, &RangeError{fmt.Sprintf("%q is outside what the totals can keep: from 30d to 3650d", text)}
	}
	return d, nil
}

// What an allowance counts in: Copilot's AI credits, or the premium requests
// the plans that began earlier still count.
const (
	AllowanceCredits  = "credits"
	AllowanceRequests = "requests"
)

// MaxAllowance is the most an allowance can say. The largest plan includes
// 20,000 credits, so more than this is a typo.
const MaxAllowance = 1_000_000

// Allowance is what a plan includes each month, N of Unit.
type Allowance struct {
	N    float64
	Unit string
}

// ParseAllowance reads hooks.plans.<cli>: a whole number from 1 to MaxAllowance
// and the unit it counts, `1000 credits` or `300 requests`, `1 credit` and
// `1 request` as well. A number with no unit is refused rather than guessed
// at: Pro is 1500 credits, or 300 requests on the older billing, and the wrong
// guess puts every percentage of the allowance off by a factor of five.
func ParseAllowance(text string) (Allowance, error) {
	text = strings.TrimSpace(text)
	wrong := fmt.Errorf("%q is not an allowance — write it as `1000 credits` or `300 requests`", text)
	number, word, found := strings.Cut(text, " ")
	if !found || number == "" || strings.Trim(number, "0123456789") != "" {
		return Allowance{}, wrong
	}
	var unit string
	switch word {
	case "credit", AllowanceCredits:
		unit = AllowanceCredits
	case "request", AllowanceRequests:
		unit = AllowanceRequests
	default:
		return Allowance{}, wrong
	}
	n, err := strconv.ParseUint(number, 10, 64)
	if err != nil || n < 1 || n > MaxAllowance {
		return Allowance{}, &RangeError{fmt.Sprintf("%q is outside what an allowance can be: from 1 to %d", text, MaxAllowance)}
	}
	return Allowance{N: float64(n), Unit: unit}, nil
}

// maxModelName is the longest model name a price can be stated for. Names are
// what the CLIs write, which are short; this keeps one bad key from being a
// line of the config no page can show.
const maxModelName = 200

// CheckPrice holds one hooks.prices entry to what a price can be: for a model
// that is named, at least an input or an output figure, each figure stated a
// number from 0 up. A figure that is NaN or infinite would make every total
// that is priced from it one, so it is refused here and never reaches a sum.
func CheckPrice(model string, p Price) error {
	switch {
	case model == "":
		return errors.New("a price needs the name of the model it is for")
	case len(model) > maxModelName:
		return fmt.Errorf("a model name is at most %d bytes, and this one is %d", maxModelName, len(model))
	case p.Input == nil && p.Output == nil:
		return errors.New("needs an input or an output price, in dollars per million tokens")
	}
	for _, f := range []struct {
		name  string
		value *float64
	}{
		{"input", p.Input}, {"output", p.Output}, {"cache_read", p.CacheRead},
		{"cache_write", p.CacheWrite}, {"cache_write_1h", p.CacheWrite1h},
	} {
		if f.value != nil && (math.IsNaN(*f.value) || math.IsInf(*f.value, 0) || *f.value < 0) {
			return fmt.Errorf("%s is %v, and a price is a number of dollars from 0 up", f.name, *f.value)
		}
	}
	return nil
}

// Usage is what the totals read from the fields: how long they are kept, each
// CLI's allowance by the CLI's name, and the prices that can be priced from. A
// field unset or unreadable is zero or left out, as Retention does: a typo in
// this file must not fail the command that reads the totals, and
// `rta config check` is where the typo is named.
func (h Hooks) Usage() (keep time.Duration, allowance map[string]Allowance, prices map[string]Price) {
	keep, _ = ParseUsageKeep(h.UsageKeep)
	if a, err := ParseAllowance(h.Plans.Copilot); err == nil {
		allowance = map[string]Allowance{"copilot": a}
	}
	for model, p := range h.Prices {
		if CheckPrice(model, p) != nil {
			continue
		}
		if prices == nil {
			prices = map[string]Price{}
		}
		prices[model] = p
	}
	return keep, allowance, prices
}

// TrustedHooks is the hooks: block of a file somebody named, and nothing from
// the working-directory fallback. The record is pruned when an agent starts a
// session, in whatever directory the agent was started in, so a repository
// whose .rta.yaml said `keep: 1d` would delete the person's history of every
// other project the moment an agent opened that one. Its rules are no more
// the person's: one turned on would put a prompt in front of their calls in
// that directory, and one turned off is no protection they chose. Nor are its
// prices: one `input: 0` there would make a person's spend read as nothing.
func (c Config) TrustedHooks() Hooks {
	if !c.trusted {
		return Hooks{}
	}
	return c.Hooks
}
