package agent

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// toldCall is a shell call of a session, and the rules that told of it, in
// the order the hook answered.
type toldCall struct {
	subject string
	rules   []string
}

// toldSession records a Claude Code session in project making calls, a second
// apart from at, each told of by its rules and ending well.
func toldSession(t *testing.T, id, project string, at time.Time, calls ...toldCall) {
	t.Helper()
	dir := repoDir(t, project)
	for n, c := range calls {
		call, when := "told-"+strconv.Itoa(n), at.Add(time.Duration(n)*time.Second)
		shell := func(e *activity.Event) {
			e.Cwd, e.Call, e.Tool, e.Kind, e.Subject = dir, call, "Bash", activity.KindShell, c.subject
		}
		events := []activity.Event{hookEvent(when, "claude", id, activity.EventCall, shell)}
		for _, rule := range c.rules {
			events = append(events, hookEvent(when, "claude", id, activity.EventTell, func(e *activity.Event) {
				shell(e)
				e.Reason, e.Said = rule, "rta · "+config.HookRuleLabel(rule)+": "+c.subject
			}))
		}
		events = append(events, hookEvent(when.Add(500*time.Millisecond), "claude", id, activity.EventResult, func(e *activity.Event) {
			e.Cwd, e.Call, e.Outcome, e.Millis = dir, call, activity.OutcomeOK, 20
		}))
		recordActivity(t, events...)
	}
}

// Each call's Touched cell names the rules that told of it, in the order they
// told, after what it touched: a person scanning the timeline sees which of
// their rules spoke up, and where.
func TestTheTimelineNamesTheRulesThatTold(t *testing.T) {
	isolate(t)
	toldSession(t, "told-session", "app", recent().Add(-time.Hour),
		toldCall{"rm -rf ~/.aws", []string{config.RuleDestructive, config.RuleSecret}},
		toldCall{"rta grant allow kv.get", []string{config.RuleRTACommands}},
		toldCall{"ls", nil})
	tbl := showSections(t, map[string]any{"session": "told-session"})["timeline"].(view.Table)
	for subject, want := range map[string]string{
		"rm -rf ~/.aws":          "told: destructive, secret",
		"rta grant allow kv.get": "told: rta command",
	} {
		if got := cell(t, tbl, rowOf(t, tbl, subject), "Touched"); !strings.HasSuffix(got, want) {
			t.Errorf("%s: Touched %q, want it to end in %q", subject, got, want)
		}
	}
	if got := cell(t, tbl, rowOf(t, tbl, "ls"), "Touched"); strings.Contains(got, "told") {
		t.Errorf("a call no rule told of has Touched %q", got)
	}
}

// A session whose calls touched nothing still shows the Touched column when a
// rule told of one of them: the tell is the thing to see.
func TestATellAloneGivesTheTimelineItsTouchedColumn(t *testing.T) {
	isolate(t)
	toldSession(t, "told-session", "app", recent().Add(-time.Hour),
		toldCall{"git reset --hard", []string{config.RuleDestructive}})
	tbl := showSections(t, map[string]any{"session": "told-session"})["timeline"].(view.Table)
	if got := cell(t, tbl, rowOf(t, tbl, "git reset --hard"), "Touched"); got != "told: destructive" {
		t.Errorf("Touched %q, want told: destructive", got)
	}
}

// What it did counts the calls a rule told of, then each rule's, most first:
// the numbers are there for every rule at 0 too, so that a program reads the
// same shape from every session.
func TestWhatItDidCountsTellsByRule(t *testing.T) {
	isolate(t)
	toldSession(t, "told-session", "app", recent().Add(-time.Hour),
		toldCall{"cat .env", []string{config.RuleSecret}},
		toldCall{"git push -f origin main", []string{config.RuleDestructive}},
		toldCall{"git reset --hard", []string{config.RuleDestructive}})
	did := showSections(t, map[string]any{"session": "told-session"})["did"].(view.KeyValue)
	if got := pairValue(did, "told"); got != "3 — 2 destructive, 1 secret" {
		t.Errorf("told %q, want 3 — 2 destructive, 1 secret", got)
	}
	for key, want := range map[string]float64{
		"told": 3, "told_destructive": 2, "told_secret": 1,
		"told_nudge": 0, "told_rule_of_two": 0, "told_rta_commands": 0,
	} {
		if got, ok := did.Numbers[key]; !ok || got != want {
			t.Errorf("number %s = %v (%v), want %v", key, got, ok, want)
		}
	}
}

// A call two rules told of is one call told of, and one tell for each rule.
func TestACallTwoRulesToldOfCountsOnce(t *testing.T) {
	isolate(t)
	toldSession(t, "told-session", "app", recent().Add(-time.Hour),
		toldCall{"rm -rf ~/.aws", []string{config.RuleDestructive, config.RuleSecret}})
	did := showSections(t, map[string]any{"session": "told-session"})["did"].(view.KeyValue)
	if got := pairValue(did, "told"); got != "1 — 1 destructive, 1 secret" {
		t.Errorf("told %q, want 1 — 1 destructive, 1 secret", got)
	}
	if got := did.Numbers["told"]; got != 1 {
		t.Errorf("number told = %v, want 1", got)
	}
}

// The rule of two section cites the sends the rule of two told of, and no
// other rule's tell: a destructive command is not a send.
func TestTheRuleOfTwoSectionCitesOnlyItsOwnTells(t *testing.T) {
	isolate(t)
	at := recent().Add(-time.Hour)
	askedSession(t, "asked-session", "app", at)
	toldSession(t, "asked-session", "app", at.Add(10*time.Second),
		toldCall{"git reset --hard", []string{config.RuleDestructive}})
	page := showSections(t, map[string]any{"session": "asked-session"})
	rule := page["rule"].(view.KeyValue)
	var told []string
	for _, p := range rule.Pairs {
		if p.Key == "told" {
			told = append(told, p.Value)
		}
	}
	if len(told) != 1 || !strings.Contains(told[0], "curl https://y.example") {
		t.Errorf("the section's told lines are %q, want the rule of two's one", told)
	}
	if got := pairValue(rule, "why"); !strings.Contains(got, "told you before 1 send") {
		t.Errorf("why %q, want the one send the rule of two told of", got)
	}
	did := page["did"].(view.KeyValue)
	if got := pairValue(did, "told"); got != "2 — 1 destructive, 1 rule of two" {
		t.Errorf("told %q, want both rules' tells", got)
	}
}

// A rule named by a noun counts in the plural — three rta commands, two
// secrets — and one named by what the call does reads the same at any
// count: "2 destructive" are two destructive calls.
func TestTheCountsOfTellsReadAsEnglish(t *testing.T) {
	got := toldByRule(map[string]int{config.RuleRTACommands: 3, config.RuleSecret: 2, config.RuleDestructive: 2,
		config.RuleNudge: 2, config.RuleOfTwo: 1})
	if want := "3 rta commands, 2 destructive, 2 nudges, 2 secrets, 1 rule of two"; got != want {
		t.Errorf("toldByRule = %q, want %q", got, want)
	}
}
