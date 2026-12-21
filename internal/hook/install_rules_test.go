package hook

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
)

// handler is one hook as any of the four files writes it.
type handler struct {
	Command    string
	Async      bool
	Timeout    int
	TimeoutSec int
}

// handlers are the hooks a rendered file runs, by event, whichever CLI's
// shape it is in.
func handlers(t *testing.T, c CLI, p Params) map[string][]handler {
	t.Helper()
	files, err := c.Install.Render(c, p)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(files[len(files)-1].Content, &doc); err != nil {
		t.Fatal(err)
	}
	top, _ := doc.(map[string]any)
	events, _ := top["hooks"].(map[string]any)
	if c.Name == "antigravity" {
		events, _ = top["rta"].(map[string]any)
	}
	out := map[string][]handler{}
	for event, list := range events {
		items, _ := list.([]any)
		for _, item := range items {
			m, _ := item.(map[string]any)
			inner := []any{m}
			if hs, ok := m["hooks"].([]any); ok {
				inner = hs
			}
			for _, h := range inner {
				hm, _ := h.(map[string]any)
				b, _ := json.Marshal(hm)
				var got handler
				_ = json.Unmarshal(b, &got)
				if got.Command == "" {
					got.Command, _ = hm["bash"].(string)
				}
				out[event] = append(out[event], got)
			}
		}
	}
	return out
}

// With every rule off the files are phase one's: no hook carries --rules,
// Copilot CLI has no hook before a call, and Claude Code waits for none but
// the session's end (the tests above pin each file).
func TestRulesOffWritesPhaseOneFiles(t *testing.T) {
	for _, name := range []string{"claude", "copilot", "codex", "antigravity"} {
		c := entry(t, name)
		for event, hs := range handlers(t, c, params(t)) {
			for _, h := range hs {
				if strings.Contains(h.Command, "--rules") {
					t.Errorf("%s %s: %q carries --rules with every rule off", name, event, h.Command)
				}
			}
		}
	}
	if _, ok := handlers(t, entry(t, "copilot"), params(t))["PreToolUse"]; ok {
		t.Error("Copilot CLI has a hook before a call with every rule off")
	}
}

// Any rule on writes the same files, a rule that only tells included: the
// hooks then wait for rta on every call, so turning the rule of two on later
// is a setting the hooks read and not a rewrite.
func TestAnyRuleOnMakesThePreCallAndResultHooksWait(t *testing.T) {
	for _, rules := range []config.HookRules{{RuleOfTwo: config.RuleAsk}, {Destructive: config.RuleTell}} {
		p := params(t)
		p.Rules = rules
		rulesOnWait(t, p)
	}
}

func rulesOnWait(t *testing.T, p Params) {
	t.Helper()
	waits := map[string][]string{
		"claude":      {"PreToolUse", "PostToolUse", "PostToolUseFailure"},
		"codex":       {"PreToolUse", "PostToolUse"},
		"copilot":     {"PreToolUse", "PostToolUse", "PostToolUseFailure"},
		"antigravity": {"PreToolUse", "PostToolUse"},
	}
	for name, events := range waits {
		c := entry(t, name)
		got := handlers(t, c, p)
		for event, hs := range got {
			for _, h := range hs {
				if !strings.HasSuffix(h.Command, " --rules") {
					t.Errorf("%s %s: %q does not carry --rules", name, event, h.Command)
				}
			}
		}
		for _, event := range events {
			hs := got[event]
			if len(hs) != 1 {
				t.Errorf("%s %s: %d hooks, want one", name, event, len(hs))
				continue
			}
			h := hs[0]
			if h.Async || (h.Timeout != rulesTimeout && h.TimeoutSec != rulesTimeout) {
				t.Errorf("%s %s: async %v, timeout %d/%d, want it waited for with %d seconds",
					name, event, h.Async, h.Timeout, h.TimeoutSec, rulesTimeout)
			}
		}
	}
	// What the rules leave as phase one wrote it: Claude Code's prompt is
	// still heard in the background.
	if h := handlers(t, entry(t, "claude"), p)["UserPromptSubmit"]; len(h) != 1 || !h[0].Async {
		t.Errorf("UserPromptSubmit: %+v, want it in the background still", h)
	}
}

// A rule turned on after the install leaves the files phase one's: status
// says they are not what this rta writes, and an install rewrites them.
func TestStatusSaysOutdatedWhenTheRuleAndTheHooksDisagree(t *testing.T) {
	env := machine(t, "claude", "copilot")
	p := params(t)
	rec := emptyRecord()
	for _, name := range []string{"claude", "copilot"} {
		c := entry(t, name)
		if _, _, err := Apply(c, env, p, &rec); err != nil {
			t.Fatal(err)
		}
		on := p
		on.Rules = config.HookRules{RuleOfTwo: config.RuleTell}
		_, states, err := Inspect(c, env, on, rec)
		if err != nil {
			t.Fatal(err)
		}
		for i, s := range states {
			if s != StateOutdated {
				t.Errorf("%s file %d: %s with the rule on, want outdated", name, i, s)
			}
		}
	}
}

func TestRecordsToReadsADataDirectoryBeforeTheRules(t *testing.T) {
	env := machine(t, "codex")
	p := params(t)
	p.DataDir = filepath.Join(t.TempDir(), "it's here")
	p.PromptTitles, p.Rules = false, config.HookRules{RuleOfTwo: config.RuleAsk}
	rec := emptyRecord()
	c := entry(t, "codex")
	if _, _, err := Apply(c, env, p, &rec); err != nil {
		t.Fatal(err)
	}
	if got := RecordsTo(c, env); got != p.DataDir {
		t.Errorf("RecordsTo = %q, want %q", got, p.DataDir)
	}
}

func TestEachCLISaysWhatTheRuleDoesThere(t *testing.T) {
	for _, c := range []struct {
		cli, rule, does string
	}{
		{"claude", config.RuleAsk, DoesAsk},
		{"claude", config.RuleTell, DoesTell},
		{"codex", config.RuleAsk, DoesTell},
		{"copilot", config.RuleAsk, DoesAsk},
		{"copilot", config.RuleTell, DoesNote},
		{"antigravity", config.RuleTell, DoesNote},
		{"claude", config.RuleOff, DoesNothing},
		{"grok", config.RuleAsk, DoesNothing},
	} {
		cli, _ := Find(c.cli)
		if got := cli.RuleDoes(c.rule); got != c.does {
			t.Errorf("%s with %s: %q, want %q", c.cli, c.rule, got, c.does)
		}
		if c.does == DoesNothing {
			continue
		}
		if line := cli.RuleLine(c.rule); line == "" || (c.cli == "copilot" && c.does == DoesAsk && !strings.Contains(line, "autopilot")) {
			t.Errorf("%s with %s: the plan says %q", c.cli, c.rule, line)
		}
	}
}

// A CLI whose hooks answer is one an install can turn a rule on in, and its
// plan then has a promise and a cost to state: without them it would print an
// empty line where the person decides.
func TestEveryCLIThatAnswersSaysWhatTheRuleCosts(t *testing.T) {
	for _, c := range CLIs() {
		if c.Asks != nil && (c.Install.NeverRules == "" || c.Install.Waits == "") {
			t.Errorf("%s answers before a call, and its plan says never %q, waits %q", c.Name, c.Install.NeverRules, c.Install.Waits)
		}
	}
}
