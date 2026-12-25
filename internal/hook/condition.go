package hook

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
)

// Health is what one CLI's hooks are, against what this rta writes. It is read
// once, here, and worded by each page that shows it — `rta hook status`, the
// doctor's row and the agent tile — so the three can never disagree about a
// hook, only say it at their own length.
type Health int

const (
	// NotHere is a CLI that is not on this machine, with no hook of rta's.
	NotHere Health = iota
	// NotInstalled is a CLI on this machine that none of rta's files are in.
	NotInstalled
	// Elsewhere is rta's hooks, written for a data directory this rta does not
	// read: installed from a shell with another RTA_DATA_DIR. Their events are
	// recorded, and no page of this rta shows them.
	Elsewhere
	// Edited is a hook file somebody changed since rta wrote it, which rta
	// neither rewrites nor removes.
	Edited
	// Outdated is rta's own files, no longer what this rta writes: rta moved,
	// or the hooks it writes changed.
	Outdated
	// Installed is every file what this rta writes.
	Installed
)

func (h Health) String() string {
	switch h {
	case NotHere:
		return "not here"
	case NotInstalled:
		return "not installed"
	case Elsewhere:
		return "elsewhere"
	case Edited:
		return "edited"
	case Outdated:
		return "outdated"
	case Installed:
		return "installed"
	}
	return fmt.Sprintf("Health(%d)", int(h))
}

// Condition is one CLI's hooks as they are on disk.
type Condition struct {
	CLI    CLI
	Found  bool
	Files  []File
	States []FileState
	// RecordsTo is the data directory the hooks on disk record to, "" when no
	// file of rta's names one.
	RecordsTo string
	// Since is when the hooks were last written, read for hooks that are
	// Installed; a use of the CLI before it owes them nothing (Unheard).
	Since time.Time
	// OtherRules is Outdated hooks that are what this rta writes with the
	// rule the other way: written before a rule was turned on, or off. The
	// rule is then all that differs, and what is said of them names it.
	OtherRules bool
	// RulesUnread is hooks that carry the rules while the configuration that says
	// which are on does not read (Params.RulesUnread). They are Installed, being
	// what this rta writes for rules that are on, and a session that starts has
	// none. Hooks written with every rule off lose nothing, and are not this.
	RulesUnread bool
	dataDir     string
}

// Conditions reads every CLI rta puts hooks into, against what p writes.
func Conditions(env Env, p Params, rec Record) ([]Condition, error) {
	var out []Condition
	for _, c := range CLIs() {
		if c.Install == nil {
			continue
		}
		files, states, err := Inspect(c, env, p, rec)
		if err != nil {
			return nil, err
		}
		cond := Condition{CLI: c, Found: c.Found(env), Files: files, States: states,
			RecordsTo: RecordsTo(c, env), dataDir: p.DataDir}
		if cond.Health() == Outdated {
			flip := p
			flip.Rules = config.HookRules{RuleOfTwo: config.RuleAsk}
			if p.Answering() {
				flip.Rules = config.HookRules{}
			}
			others, other, err := Inspect(c, env, flip, rec)
			if err != nil {
				return nil, err
			}
			switch {
			case !AllInstalled(other):
			case p.RulesUnread != nil:
				cond.RulesUnread, cond.Files, cond.States = true, others, other
			default:
				cond.OtherRules = true
			}
		}
		if cond.Health() == Installed {
			cond.Since = written(c.HomeIn(env), cond.Files)
		}
		out = append(out, cond)
	}
	return out, nil
}

// Health says what the hooks are. A file written for another data directory
// is said to be that before it is said to be edited: it is rta's, and what
// fixes it is an uninstall from that directory, not a deletion by hand. A
// hooks file of the person's with none of rta's entries is no hook of rta's.
func (c Condition) Health() Health {
	absent := len(c.States) > 0
	for _, s := range c.States {
		absent = absent && (s == StateAbsent || s == StateTheirs)
	}
	installed := AllInstalled(c.States)
	switch {
	case !c.Found && absent:
		return NotHere
	case absent:
		return NotInstalled
	case !installed && c.RecordsTo != "" && c.RecordsTo != c.dataDir:
		return Elsewhere
	case slices.Contains(c.States, StateChanged):
		return Edited
	case !installed:
		return Outdated
	}
	return Installed
}

// Edited is the files of the CLI's hooks somebody changed, as a page shows a
// path (Env.Shown).
func (c Condition) Edited(env Env) []string {
	home := c.CLI.HomeIn(env)
	var out []string
	for i, s := range c.States {
		if s == StateChanged {
			out = append(out, env.Shown(filepath.Join(home, c.Files[i].Path)))
		}
	}
	return out
}

// Yours is the hooks file of the person's that the CLI's hooks are in, or go
// into, as a page shows a path; "" when they are in files of rta's own. A page
// says what to change in it where it would say what to run, since rta never
// writes it.
func (c Condition) Yours(env Env) string {
	for i, s := range c.States {
		if s.Yours() {
			return env.Shown(filepath.Join(c.CLI.HomeIn(env), c.Files[i].Path))
		}
	}
	return ""
}

// HostParams is what this rta writes into the CLIs: the path another program
// starts it by (paths.Executable), its data directory made absolute, since a
// hook runs in whatever directory its CLI is in, and whether a rule is on.
//
// The rule is read here, from the configuration as this rta reads it, so that
// an install, status, the doctor and the session pages agree on what the
// hooks should carry. A configuration that does not read says nothing of them
// (RulesUnread), and is no reason to fail here: where the hooks are, and what they
// record to, is known without it.
func HostParams(titles bool) (Params, error) {
	binary, err := paths.Executable()
	if err != nil {
		return Params{}, fmt.Errorf("rta cannot say where its own binary is: %w", err)
	}
	dir, err := filepath.Abs(paths.Data())
	if err != nil {
		return Params{}, fmt.Errorf("the data directory %s: %w", paths.Data(), err)
	}
	p := Params{Binary: binary, DataDir: dir, PromptTitles: titles}
	p.Rules, p.RulesUnread = RulesIn(config.Load)
	return p, nil
}

// RulesIn is what the configuration load reads says of the rules, each as
// the hooks read it, and why there is none to say when it does not read.
func RulesIn(load func() (config.Config, error)) (config.HookRules, error) {
	cfg, err := load()
	if err != nil {
		return config.HookRules{}.Resolved(), err
	}
	return cfg.TrustedHooks().Rules.Resolved(), nil
}
