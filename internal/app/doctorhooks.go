package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/pkg/format"
)

// doctorHooks is the report's one row about the hooks in the AI CLIs: none when
// no CLI rta puts hooks into is on this machine, a warning that names the
// command when one's hooks are edited, outdated or record where this rta does
// not read, where to look when a CLI ran since its hooks last reported it, and
// that the rules they carry could not be read, and otherwise when each was last
// heard and how far back the record goes against what it may take.
//
// One row and not one per CLI: `rta hook status` is the table, and a report
// that grows a row for every CLI rta knows reads as a report about them.
func doctorHooks(add func(check, status, detail string)) {
	env := hook.HostEnv()
	anyHere := false
	for _, c := range installableCLIs() {
		anyHere = anyHere || c.Found(env)
	}
	if !anyHere {
		return
	}
	p, verr := hookParams(true)
	if verr != nil {
		add("hooks", "warn", verr.Message)
		return
	}
	rec, verr := loadHookRecord(p.DataDir)
	if verr != nil {
		add("hooks", "warn", verr.Message+" — "+verr.Hint)
		return
	}
	retention := hookRetention(config.Load)
	conds, err := hookConditions(env, p, rec, retention.Keep, time.Now())
	if err != nil {
		add("hooks", "warn", err.Error())
		return
	}

	var problems, heard, bare []string
	for _, h := range conds {
		name, label := h.CLI.Name, h.CLI.Label
		health := h.Health()
		// A hooks file of the person's is theirs to change, whatever is wrong
		// with rta's entries in it: the install says what to put there.
		if yours := h.Yours(env); yours != "" && (health == hook.Elsewhere || health == hook.Outdated) {
			what := "are not what this rta writes"
			if h.OtherRules {
				what = ruleNotCarried(p)
			}
			problems = append(problems, fmt.Sprintf("%s's entries in %s %s — "+
				"`rta hook install %s` says what to put in their place", label, yours, what, name))
			continue
		}
		switch health {
		case hook.NotHere:
		case hook.NotInstalled:
			bare = append(bare, label)
		case hook.Elsewhere:
			problems = append(problems, fmt.Sprintf("%s's hooks record to %s, which this rta does not read — "+
				"`RTA_DATA_DIR=%s rta hook uninstall %s`, then `rta hook install %s`",
				label, env.Shown(h.RecordsTo), h.RecordsTo, name, name))
		case hook.Edited:
			problems = append(problems, fmt.Sprintf("%s's %s was edited since rta wrote it, so rta leaves it — "+
				"delete it, then `rta hook install %s`", label, format.And(h.Edited(env)), name))
		case hook.Outdated:
			what := "are not what this rta writes"
			if h.OtherRules {
				what = ruleNotCarried(p)
			}
			problems = append(problems, fmt.Sprintf("%s's hooks %s — "+
				"`rta hook install %s` updates them", label, what, name))
		case hook.Installed:
			if h.Unheard(h.used, h.heard.Last) {
				problems = append(problems, h.UnheardLine(h.used, h.heard.Last)+" — "+h.CLI.Install.Unheard.Hint)
				continue
			}
			if h.heard.Last.IsZero() {
				heard = append(heard, label+" installed, not heard yet")
			} else {
				heard = append(heard, label+" heard "+format.Ago(h.heard.Last))
			}
		}
	}
	if unruled := unreadRulesOf(conds); len(unruled) > 0 {
		problems = append(problems, rulesUnreadIn(unruled)+" — the config row says why")
	}
	if len(problems) > 0 {
		add("hooks", "warn", strings.Join(problems, "; "))
		return
	}
	if len(heard) == 0 {
		verb := "does"
		if len(bare) > 1 {
			verb = "do"
		}
		add("hooks", "ok", format.And(bare)+" found here — `rta hook install` records what "+
			pronoun(len(bare))+" "+verb)
		return
	}
	detail := strings.Join(heard, ", ")
	if len(bare) > 0 {
		detail += " · no hooks in " + format.And(bare)
	}
	if ext, err := activity.Measure(p.DataDir); err == nil && ext.Files > 0 {
		detail += fmt.Sprintf(" · the record goes back to %s, %s of %s", ext.Oldest.Format(time.DateOnly),
			format.Bytes(ext.Bytes), format.Bytes(retention.MaxBytes))
	}
	add("hooks", "ok", detail)
}

// ruleNotCarried is what is wrong with hooks whose only difference from this
// rta's is the rules: a rule set in the file and not carried does nothing,
// and every rule turned off leaves each call waiting on a hook with nothing
// to answer.
func ruleNotCarried(p hook.Params) string {
	var on []string
	for _, name := range config.HookRuleNames() {
		if v := p.Rules.Get(name); v != config.RuleOff && v != "" {
			on = append(on, "hooks.rules."+name+" ("+v+")")
		}
	}
	if len(on) > 0 {
		return "do not carry " + format.And(on) + ", so " + format.Plural(len(on), "it does", "they do") +
			" nothing there"
	}
	return "still wait for a rule, and every rule is off"
}

func pronoun(n int) string {
	if n == 1 {
		return "it"
	}
	return "they"
}
