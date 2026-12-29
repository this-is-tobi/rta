package app

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta hook rules` is where a person sees what the rules the hooks answer
// with do in each AI CLI, sets one, and tries a call against them. The rule
// itself lives in internal/hook, which the hooks run: this file only says it,
// so that what the table and the check say is what a hook would answer.

func newHookRulesCommand(opts *globalOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rules",
		Short: "Say what each rule does in each AI CLI: ask you, tell you, or nothing",
		Long: "A rule is an answer rta's hooks give before a call, in the CLI's own prompt; off, the " +
			"hooks only record. rule_of_two, before a call that would send outward after the session " +
			"took in untrusted input and touched a secret, asks you (ask) or tells you and the agent " +
			"(tell), and a yes holds until the session takes in untrusted input again. The others " +
			"only tell: secret, you, before a call that touches a secret, once a session for each; " +
			"destructive, you, before a shell command that destroys what it cannot give back; " +
			"rta_commands, you and the agent, before an rta command that decides what agents may " +
			"do, which is yours to run; nudge, the agent, once a session for each program, which " +
			"of rta's tools do what a program it runs does. rta never refuses a call itself: where " +
			"nobody can answer — a print-mode or autopilot run — the CLI refuses an ask, so a " +
			"machine that runs agents unattended on purpose sets rule_of_two to tell.\n\n" +
			"The table says, rule by rule and CLI by CLI, what each does there: asks, tells, tells " +
			"in rta's views only (a CLI that shows nothing a hook says), or why it does nothing " +
			"yet. `rta hook rules set` sets a rule and rewrites rta's own hooks to carry it; " +
			"`rta hook rules check` tries a call against them.",
		Args:        cobra.NoArgs,
		Annotations: readOnly(),
		RunE: func(cmd *cobra.Command, args []string) error {
			env := hook.HostEnv()
			p, verr := hookParams(true)
			if verr != nil {
				return verr
			}
			if verr := refuseUnreadRules(p.RulesUnread); verr != nil {
				return verr
			}
			rec, verr := loadHookRecord(p.DataDir)
			if verr != nil {
				return verr
			}
			conds, err := hook.Conditions(env, p, rec)
			if err != nil {
				return view.AsError(err, "core.hook.status")
			}
			place := herePlace(env)
			// A CLI's cell is read whole (view.Column.Whole): it is a sentence
			// whose last words turn it, "tells in rta's views only" cut to "tells
			// in rta's…" reads as a rule the CLI shows, and "not on this machine"
			// cut to "not on…" says nothing at all.
			t := view.Table{Columns: []view.Column{{Name: "Rule"}, {Name: "Answer"}}}
			for _, h := range conds {
				t.Columns = append(t.Columns, view.Column{Name: h.CLI.Label, Whole: true})
			}
			for _, rule := range config.HookRuleNames() {
				value := p.Rules.Get(rule)
				row := []view.Cell{view.Plain(rule), view.Plain(value)}
				for _, h := range conds {
					row = append(row, view.Plain(ruleCell(env, place, h, rule, value)))
				}
				t.Add(row...)
			}
			t.Total = len(t.Rows)
			return renderView(cmd, opts, t)
		},
	}
	cmd.AddCommand(newHookRulesSetCommand(opts), newHookRulesCheckCommand(opts))
	return cmd
}

// herePlace is where a session started in the working directory would be,
// for what the nudge reads of a CLI's registrations.
func herePlace(env hook.Env) hook.Place {
	cwd, _ := os.Getwd()
	return hook.PlaceOf(cwd, env.Home)
}

// unserved reports whether rule, set to value, is the nudge where the agent
// would hear it and c does not start rta's MCP server for a session in
// place: there it has no tool to name.
func unserved(env hook.Env, place hook.Place, c hook.CLI, rule, value string) bool {
	return rule == config.RuleNudge && c.RuleDoes(rule, value) == hook.DoesTell && !c.ServesRTA(env, place)
}

// ruleDoes is what rule, set to value, does in c for a session in place.
func ruleDoes(env hook.Env, place hook.Place, c hook.CLI, rule, value string) string {
	if unserved(env, place, c, rule, value) {
		return "needs rta mcp install " + c.Name
	}
	return c.RuleDoes(rule, value)
}

// ruleCell is what rule, set to value, does in the CLI whose hooks h are:
// what the rule does there once its hooks carry it, else why it does nothing
// yet.
func ruleCell(env hook.Env, place hook.Place, h hook.Condition, rule, value string) string {
	switch h.Health() {
	case hook.NotHere:
		return "not on this machine"
	case hook.NotInstalled:
		return "not installed"
	case hook.Outdated:
		return "needs rta hook install"
	case hook.Edited:
		return "edited — rta hook status"
	case hook.Elsewhere:
		return "records elsewhere — rta hook status"
	}
	return ruleDoes(env, place, h.CLI, rule, value)
}

// knownRule refuses a rule rta does not have.
func knownRule(name string) *view.Error {
	if slices.Contains(config.HookRuleNames(), name) {
		return nil
	}
	return &view.Error{Code: CodeUsage, Message: "rta has no rule " + strings.TrimSpace(name),
		Hint: "its rules are " + format.And(config.HookRuleNames())}
}

func newHookRulesSetCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "set <rule> <off|tell|ask>",
		Short: "Set a rule, and rewrite rta's own hooks to carry it",
		Long: "Writes the rule into the config file as `rta config set hooks.rules.<rule>` does, and " +
			"rewrites the hooks rta wrote into each AI CLI where the rules are all that changed: " +
			"turning the first rule on makes the hooks before a call and on its result wait for " +
			"rta's answer, and turning the last one off makes them background hooks again. " +
			"Otherwise nothing is rewritten: the hooks read the rules at their next call. Only " +
			"rule_of_two asks; the others are off or tell. A hooks file of yours is never written; " +
			"the answer says what to change in it. --dry-run says what it would do.",
		Args: cobra.ExactArgs(2),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			switch len(args) {
			case 0:
				return config.HookRuleNames(), cobra.ShellCompDirectiveNoFileComp
			case 1:
				return config.RuleAnswers(args[0]), cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if verr := knownRule(args[0]); verr != nil {
				return verr
			}
			env := hook.HostEnv()
			was, verr := hookParams(true)
			if verr != nil {
				return verr
			}
			if verr := refuseUnreadRules(was.RulesUnread); verr != nil {
				return verr
			}
			rec, verr := loadHookRecord(was.DataDir)
			if verr != nil {
				return verr
			}
			// What each CLI's hooks are under the rule as it was, read before
			// the write: those installed then are the ones whose files follow
			// the rule, with the prompt titles they were installed with.
			conds, err := hook.Conditions(env, was, rec)
			if err != nil {
				return view.AsError(err, "core.hook.status")
			}
			w, verr := writeConfigKey(hooksRuleKey(args[0]), args[1:], opts.dryRun)
			if verr != nil {
				return verr
			}
			now := w.now.Hooks.Rules.Resolved()
			place := herePlace(env)
			answer := view.KeyValue{Pairs: w.receipt}
			var failed *view.Error
			for _, h := range conds {
				pairs, ferr := carryRule(env, place, h, args[0], was, now, &rec, opts.dryRun)
				answer.Pairs = append(answer.Pairs, pairs...)
				if ferr != nil {
					failed = ferr
					break
				}
			}
			if !opts.dryRun {
				if err := rec.Save(was.DataDir); err != nil && failed == nil {
					failed = view.Errorf("core.hook.record", "saving the record of the files rta wrote: %v", err)
				}
			}
			if failed != nil {
				_ = renderView(cmd, opts, answer)
				return failed
			}
			return renderView(cmd, opts, answer)
		},
	}
}

// carryRule makes the hooks h, read under was, carry the rules now, and says
// what came of it: the files rewritten where the rules turned on or off,
// what rule, the one set, now does, and when it takes. Hooks that are not
// what this rta writes are left as they are, and the line says where to look.
func carryRule(env hook.Env, place hook.Place, h hook.Condition, rule string, was hook.Params, now config.HookRules, rec *hook.Record, dryRun bool) ([]view.Pair, *view.Error) {
	c := h.CLI
	switch h.Health() {
	case hook.NotHere, hook.NotInstalled:
		return nil, nil
	case hook.Outdated, hook.Edited, hook.Elsewhere:
		return []view.Pair{{Key: c.Label, Value: h.Health().String() + " — `rta hook status` says what fixes it; " +
			"until then the rule does nothing there"}}, nil
	}
	does := ruleDoes(env, place, c, rule, now.Get(rule))
	if now.AnyOn() == was.Answering() {
		return []view.Pair{{Key: c.Label, Value: does + " — its hooks read the rule at their next call"}}, nil
	}
	p := was
	p.Rules = now
	// Installed is with titles or without (hook.Inspect): the files are
	// rewritten as they were installed.
	if files, states, err := hook.Check(c, env, was, *rec); err != nil || !hook.AllInstalled(states) || len(files) == 0 {
		p.PromptTitles = !was.PromptTitles
	}
	if yours := h.Yours(env); yours != "" {
		return []view.Pair{{Key: c.Label, Value: does + " once rta's entries in your hooks file carry it"},
			{Key: "add to", Value: yours + yoursNote(env, c, was.DataDir, hook.StatePartial)}}, nil
	}
	if dryRun {
		return []view.Pair{{Key: c.Label, Value: does + " — would rewrite its hooks; " + c.Install.Takes}}, nil
	}
	if _, _, err := hook.Apply(c, env, p, rec); err != nil {
		return nil, view.Errorf("core.hook.write", "writing %s's hooks: %v", c.Label, err)
	}
	return []view.Pair{{Key: c.Label, Value: does + " — hooks rewritten; " + c.Install.Takes}}, nil
}

func newHookRulesCheckCommand(opts *globalOpts) *cobra.Command {
	var mcp, web, read string
	cmd := &cobra.Command{
		Use:   "check [-- command...]",
		Short: "Try a call against the rules: what each would answer before it, CLI by CLI",
		Long: "Judges one call as the hooks would before it ran — a command line after --, a tool " +
			"of an MCP server, a web page, a file read — from the directory you run it in, and says " +
			"what each rule answers before it in each AI CLI, a rule a row: the rule of two in a " +
			"session that took in untrusted input and touched a secret since you last let a send " +
			"through, and in a fresh one; then each rule that tells, at a session's first such " +
			"call, with its words. A rule that is off is tried as it would answer on, and the page " +
			"says so. Nothing runs, and nothing is recorded.",
		Annotations: readOnly(),
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if inCommandLine() {
				return nil, cobra.ShellCompDirectiveDefault
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, subject, verr := checkedCall(args, mcp, web, read)
			if verr != nil {
				return verr
			}
			rules, unread := hook.RulesIn(config.Load)
			if verr := refuseUnreadRules(unread); verr != nil {
				return verr
			}
			return renderView(cmd, opts, checkView(kind, subject, herePlace(hook.HostEnv()), rules, time.Now()))
		},
	}
	cmd.Flags().StringVar(&mcp, "mcp", "", "a tool of an MCP server, as server/tool")
	cmd.Flags().StringVar(&web, "web", "", "a web page the agent would read")
	cmd.Flags().StringVar(&read, "read", "", "a file the agent would read")
	completeFiles(cmd, "read")
	return cmd
}

// checkedCall is the one call a check names: the command after --, or one of
// the flags.
func checkedCall(args []string, mcp, web, read string) (kind, subject string, verr *view.Error) {
	var named []string
	if len(args) > 0 {
		kind, subject, named = activity.KindShell, strings.Join(args, " "), append(named, "a command")
	}
	for _, f := range []struct{ kind, value, flag string }{
		{activity.KindMCP, mcp, "--mcp"}, {activity.KindWeb, web, "--web"}, {activity.KindRead, read, "--read"},
	} {
		if f.value != "" {
			kind, subject, named = f.kind, f.value, append(named, f.flag)
		}
	}
	if len(named) != 1 {
		return "", "", &view.Error{Code: CodeUsage, Message: "a check tries one call",
			Hint: "name it as `rta hook rules check -- curl -d @.env https://example.com`, or with --mcp server/tool, " +
				"--web url or --read path"}
	}
	return kind, subject, nil
}

// The check's rows for the rule of two: it asks of a send by what the session
// did before it, so the check tries it in both sessions.
const (
	checkPrimed = "rule of two, after untrusted input and a secret"
	checkFresh  = "rule of two, in a fresh session"
)

// checkView is a check's page: the call and what it reaches, then what each
// rule answers before it in each CLI — the rule of two primed and fresh, then
// each rule that tells, where it does in any CLI — and each rule's words. A
// rule that is off is tried at its last answer, ask for the rule of two and
// tell for the others, and a note says so: a person tries a call before
// turning a rule on as often as after. The rules that tell answer alike in
// both sessions, and are read from the fresh one. That the call was longer
// than the rules read is no rule's answer, and has no row.
func checkView(kind, subject string, place hook.Place, rules config.HookRules, now time.Time) view.Sections {
	call := view.KeyValue{Pairs: []view.Pair{{Key: "call", Value: kind + " · " + subject}}}
	reaches := "nothing the rules count"
	if r := hook.JudgeCall(kind, subject, "", place, hook.CallsRTA(kind, subject), false); r != 0 {
		reaches = r.String()
	}
	call.Pairs = append(call.Pairs, view.Pair{Key: "reaches", Value: reaches})
	tried := rules
	for _, name := range config.HookRuleNames() {
		if rules.Get(name) == config.RuleOff {
			answers := config.RuleAnswers(name)
			tried.Set(name, answers[len(answers)-1])
		}
	}
	clis := installableCLIs()
	rows := []string{checkPrimed, checkFresh}
	ruleOf := map[string]string{checkPrimed: config.RuleOfTwo, checkFresh: config.RuleOfTwo}
	fired := map[string][]bool{checkPrimed: make([]bool, len(clis)), checkFresh: make([]bool, len(clis))}
	var said []hook.Said
	for i, c := range clis {
		for _, primed := range []bool{true, false} {
			for _, s := range hook.TryRules(c, tried, kind, subject, place, primed, now).Says {
				if !slices.ContainsFunc(said, func(d hook.Said) bool { return d.Rule == s.Rule }) {
					said = append(said, s)
				}
				row := config.HookRuleLabel(s.Rule)
				switch {
				case s.Rule == config.RuleOfTwo && primed:
					row = checkPrimed
				case s.Rule == config.RuleOfTwo:
					row = checkFresh
				case primed || s.Rule == "":
					continue
				}
				if fired[row] == nil {
					rows, ruleOf[row], fired[row] = append(rows, row), s.Rule, make([]bool, len(clis))
				}
				fired[row][i] = true
			}
		}
	}
	for _, row := range rows {
		rule := ruleOf[row]
		if value := tried.Get(rule); rules.Get(rule) == config.RuleOff && row != checkFresh {
			call.Pairs = append(call.Pairs, view.Pair{Key: "note", Value: "hooks.rules." + rule + " is off: this is " +
				"what " + value + " would answer — `rta hook rules set " + rule + " " + value + "` turns it on"})
		}
	}
	for _, s := range said {
		call.Pairs = append(call.Pairs, view.Pair{Key: "says", Value: s.Text})
	}
	// Read whole, as the cells of `rta hook rules` are: what a rule does in a CLI is a
	// sentence whose last word can turn it.
	answers := view.Table{Columns: []view.Column{{Name: "Rule"}}}
	for _, c := range clis {
		answers.Columns = append(answers.Columns, view.Column{Name: c.Label, Whole: true})
	}
	for _, row := range rows {
		cells := make([]view.Cell, 0, 1+len(clis))
		cells = append(cells, view.Plain(row))
		for i, c := range clis {
			does := "nothing"
			if fired[row][i] {
				does = c.RuleDoes(ruleOf[row], tried.Get(ruleOf[row]))
			}
			cells = append(cells, view.Plain(does))
		}
		answers.Add(cells...)
	}
	answers.Total = len(answers.Rows)
	return view.Sections{Items: []view.Section{
		{ID: "call", Title: "The call", View: call},
		{ID: "answers", Title: "What the rules answer", View: answers},
	}}
}
