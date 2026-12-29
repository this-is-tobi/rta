package app

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A config key is one setting of the file that `rta config get`, `set` and
// `unset` address by the dotted name `rta explain` prints it under:
// `output`, `theme.primary`, `dashboard.width`, `plugins.http.timeout`.
//
// Each carries its own parse, read and write, because what a key accepts is
// decided where the thing it configures is: an output format by the renderer, a
// colour by the palette, a plugin's key by that plugin's declaration. The file
// stays a typed Config and every change goes through config.Mutate, so a key
// written here is a key the loader reads back and a comment beside it survives.
type configKey struct {
	Name string
	Help string
	// Takes is what a value is, in words, for a key with no closed set of them
	// (Options): what `rta config set --help` lists beside the key.
	Takes string
	// Default is what the key does while the file states nothing, in words.
	Default string
	Example string
	Options []string
	// Honoured is true for a key that counts when it is read from the
	// working-directory ./.rta.yaml, which is only ever the output format and
	// the text colours of the theme: everything else, the status colours
	// included (theme.Resolve), is ignored from a file nobody named, so a write
	// there would change nothing.
	Honoured bool
	// afterChange is what a write that changed the key leaves to do, for a
	// key whose change reaches past the next command; "" when nothing. It is
	// handed the whole configuration before and after, as the files state
	// it, for a key whose effect depends on the keys beside it.
	afterChange func(was, now config.Config) string

	parse func(values []string) (any, *view.Error)
	read  func(config.Config) (any, bool)
	write func(*config.Config, any)
	drop  func(*config.Config) bool
}

// settingKeys are the keys of the file that belong to rta itself, in the order
// the file declares them.
func settingKeys(reg *registry.Registry) []configKey {
	slots := theme.Fields()
	keys := make([]configKey, 0, 5+len(slots))
	keys = append(keys, outputKey(), confineKey(), kubeconfigKey(), widthKey(), heightKey(), refreshKey(),
		hooksKeepKey(), hooksMaxMBKey())
	for _, name := range config.HookRuleNames() {
		keys = append(keys, hooksRuleKey(name))
	}
	keys = append(keys, hooksUsageKeepKey(), hooksCopilotKey())
	keys = append(keys,
		capabilityListKey(reg, "dashboard.hidden", "tiles to leave off the screen",
			"nothing is hidden",
			func(c *config.Config) *[]string { return &c.Dashboard.Hidden }),
		capabilityListKey(reg, "dashboard.order", "tiles to put first, in this order",
			"the automatic order",
			func(c *config.Config) *[]string { return &c.Dashboard.Order }))
	for _, slot := range slots {
		keys = append(keys, themeKey(slot))
	}
	return append(keys, themeStatusKey())
}

// confineKey is `confine`, how plugins are held beyond what the platform does:
// strict, the one word the file takes (config.Config.Confine). `rta doctor`
// tells a person to write it, so `config set` takes it rather than leaving it a
// line to type into the file by hand. Unset is the platform's own: the deny
// list on macOS, nothing on Linux.
func confineKey() configKey {
	const strict = "strict"
	return configKey{
		Name: "confine", Help: "how plugins are confined: strict holds each, on Linux, to what it needs, with Landlock",
		Default: "the platform's own: the deny list on macOS, none on Linux", Example: strict, Options: []string{strict},
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue("confine", strict, values); verr != nil {
				return nil, verr
			}
			if values[0] != strict {
				return nil, view.Errorf("core.config.set.option", "confine takes %s", strict).
					WithHint("`rta config unset confine` leaves plugins confined as the platform confines them")
			}
			return strict, nil
		},
		read:  func(c config.Config) (any, bool) { return c.Confine, c.Confine != "" },
		write: func(c *config.Config, v any) { c.Confine = v.(string) },
		drop: func(c *config.Config) bool {
			had := c.Confine != ""
			c.Confine = ""
			return had
		},
	}
}

// kubeconfigKey is `kubeconfig`, the files a plugin granted the kubeconfig
// need reads (config.Config.Kubeconfig). Each value is one file, as a
// KUBECONFIG list holds them, and a value holding the list separator is
// refused rather than split: a path with a colon in it is a file name, and a
// list typed as one value is two files the operator meant to name apart.
func kubeconfigKey() configKey {
	return configKey{
		Name: "kubeconfig", Help: "the kubeconfig files plugins read, merged in order as KUBECONFIG merges them",
		Takes:   "file names, one argument each",
		Default: "$KUBECONFIG where rta was started, then ~/.kube/config", Example: "~/.kube/work.yaml",
		parse: func(values []string) (any, *view.Error) {
			out := make([]string, 0, len(values))
			for _, v := range values {
				v = strings.TrimSpace(v)
				switch {
				case v == "":
					return nil, view.Errorf("core.config.set.kubeconfig", "an empty kubeconfig path names no file").
						WithHint("`rta config unset kubeconfig` goes back to $KUBECONFIG and ~/.kube/config")
				case strings.ContainsRune(v, os.PathListSeparator):
					return nil, view.Errorf("core.config.set.kubeconfig", "%q is a list, and kubeconfig takes one file per value", v).
						WithHint("name the files apart: `rta config set kubeconfig " +
							strings.ReplaceAll(v, string(os.PathListSeparator), " ") + "`")
				}
				out = append(out, v)
			}
			return out, nil
		},
		read:  func(c config.Config) (any, bool) { return c.Kubeconfig, len(c.Kubeconfig) > 0 },
		write: func(c *config.Config, v any) { c.Kubeconfig = v.([]string) },
		drop: func(c *config.Config) bool {
			had := len(c.Kubeconfig) > 0
			c.Kubeconfig = nil
			return had
		},
	}
}

func oneValue(name, example string, values []string) *view.Error {
	if len(values) == 1 {
		return nil
	}
	return view.Errorf("core.config.set.arity", "%s takes one value, and %d were given", name, len(values)).
		WithHint("quote a value that holds spaces: `rta config set " + name + " " + example + "`")
}

func outputKey() configKey {
	formats := cli.Formats()
	names := make([]string, 0, len(formats))
	for _, f := range formats {
		name, _, _ := strings.Cut(f, "\t")
		names = append(names, name)
	}
	return configKey{
		Name: "output", Help: "the default --output format", Default: "pretty", Example: "json",
		Options: names, Honoured: true,
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue("output", "json", values); verr != nil {
				return nil, verr
			}
			f, err := cli.ParseFormat(values[0])
			if err != nil || values[0] == "" {
				return nil, view.Errorf("core.config.set.option", "output takes one of %s", formatNames()).
					WithHint("write it as `rta config set output json`")
			}
			// The default is no key at all: writing it would pin a value that
			// is only ever the default, the same way `rta init` leaves it out.
			if f == cli.Pretty {
				return "", nil
			}
			return string(f), nil
		},
		read: func(c config.Config) (any, bool) { return c.Output, c.Output != "" },
		write: func(c *config.Config, v any) {
			c.Output = v.(string)
		},
		drop: func(c *config.Config) bool {
			had := c.Output != ""
			c.Output = ""
			return had
		},
	}
}

// gridKey is dashboard.width and dashboard.height: one declaration of a whole
// number in a range, since the two are the same kind of key and read the same.
func gridKey(name, help, example, def string, lo, hi int, field func(*config.Config) *int) configKey {
	takes := fmt.Sprintf("a whole number from %d to %d, or 0", lo, hi)
	return configKey{
		Name: name, Help: help, Example: example, Default: def, Takes: takes,
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue(name, example, values); verr != nil {
				return nil, verr
			}
			n, err := strconv.Atoi(values[0])
			if err != nil || (n != 0 && (n < lo || n > hi)) {
				return nil, view.Errorf("core.config.set.type", "%s takes %s", name, takes).
					WithHint("0 leaves it to each tile: write it as `rta config set " + name + " " + example + "`")
			}
			return n, nil
		},
		read:  func(c config.Config) (any, bool) { n := *field(&c); return n, n > 0 },
		write: func(c *config.Config, v any) { *field(c) = v.(int) },
		drop: func(c *config.Config) bool {
			p := field(c)
			had := *p != 0
			*p = 0
			return had
		},
	}
}

func widthKey() configKey {
	return gridKey("dashboard.width", "how wide a tile is, in twelfths of the screen (6 is half, 4 a third)", "4",
		"each tile's own, from the terminal's width", 1, config.GridTracks,
		func(c *config.Config) *int { return &c.Dashboard.Width })
}

func heightKey() configKey {
	return gridKey("dashboard.height", "how tall a tile is, in lines of its box", "14",
		"what each tile has to say, up to ten lines", config.MinHeight, config.MaxHeight,
		func(c *config.Config) *int { return &c.Dashboard.Height })
}

func refreshKey() configKey {
	return configKey{
		Name: "dashboard.refresh", Help: "how often a tile is re-run, unless its section or it says otherwise", Example: "30s",
		Takes:   "a length of time up to " + format.FormatDuration(config.MaxRefresh) + ", such as 30s",
		Default: "each capability's own: 30s for one that reaches a connection, 5s for the rest",
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue("dashboard.refresh", "30s", values); verr != nil {
				return nil, verr
			}
			d, err := config.ParseRefresh(values[0])
			if err != nil {
				return nil, view.Errorf("core.config.set.type", "dashboard.refresh %s", err.Error()).
					WithHint("write it as `rta config set dashboard.refresh 30s`")
			}
			return config.FormatRefresh(d), nil
		},
		read:  func(c config.Config) (any, bool) { return c.Dashboard.Refresh, c.Dashboard.Refresh != "" },
		write: func(c *config.Config, v any) { c.Dashboard.Refresh = v.(string) },
		drop: func(c *config.Config) bool {
			had := c.Dashboard.Refresh != ""
			c.Dashboard.Refresh = ""
			return had
		},
	}
}

// hooksKeepKey is `hooks.keep`, how long the record of what the AI CLIs reported
// to their hooks is kept (config.Hooks). Written back the way a duration prints,
// so `336h` and `14d` are one line in the file.
func hooksKeepKey() configKey {
	return keptForKey("hooks.keep", "30d", "30 days", "how long rta keeps what the AI CLIs reported to their hooks",
		config.MinHooksKeep, config.MaxHooksKeep, config.ParseHooksKeep, func(c *config.Config) *string { return &c.Hooks.Keep })
}

// hooksUsageKeepKey is `hooks.usage_keep`, how long the totals of tokens are
// kept, which outlasts the record: the CLIs prune their own history, and the
// totals are what is left of it.
func hooksUsageKeepKey() configKey {
	return keptForKey("hooks.usage_keep", "400d", "400 days", "how long rta keeps the totals of tokens the AI CLIs used",
		config.MinUsageKeep, config.MaxUsageKeep, config.ParseUsageKeep, func(c *config.Config) *string { return &c.Hooks.UsageKeep })
}

// keptForKey is a key that holds a length of time a record is kept, as
// hooks.keep and hooks.usage_keep are: the same refusals in the same words,
// against the bounds each one's parse names.
func keptForKey(name, example, def, help string, least, most time.Duration, parse func(string) (time.Duration, error),
	field func(*config.Config) *string) configKey {
	takes := "a length of time from " + format.FormatDuration(least) + " to " + format.FormatDuration(most)
	return configKey{
		Name: name, Help: help, Example: example, Default: def, Takes: takes,
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue(name, example, values); verr != nil {
				return nil, verr
			}
			d, err := parse(values[0])
			var outside *config.RangeError
			switch {
			case errors.As(err, &outside):
				return nil, view.Errorf("core.config.set.range", "%s %s", name, err.Error()).
					WithHint("write it as `rta config set " + name + " " + example + "`")
			case err != nil || d == 0:
				return nil, view.Errorf("core.config.set.type", "%s takes %s, with its unit", name, takes).
					WithHint("write it as `rta config set " + name + " " + example + "`")
			}
			return format.FormatDuration(d), nil
		},
		read: func(c config.Config) (any, bool) {
			v := *field(&c)
			return v, v != ""
		},
		write: func(c *config.Config, v any) { *field(c) = v.(string) },
		drop: func(c *config.Config) bool {
			had := *field(c) != ""
			*field(c) = ""
			return had
		},
	}
}

// hooksCopilotKey is `hooks.plans.copilot`, what the person's Copilot plan
// includes each month. The value holds a space, so it is quoted as one word,
// and it is written as it was given: `1 credit` stays that.
func hooksCopilotKey() configKey {
	const name, example = "hooks.plans.copilot", "1000 credits"
	hint := "quote it: `rta config set " + name + " " + exampleArg(example) + "`"
	return configKey{
		Name: name, Example: example, Default: "none: no allowance is shown", Takes: "credits or requests, as 1000 credits",
		Help: "what your Copilot plan includes each month, as 1000 credits or 300 requests",
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue(name, example, values); verr != nil {
				return nil, verr
			}
			_, err := config.ParseAllowance(values[0])
			var outside *config.RangeError
			switch {
			case errors.As(err, &outside):
				return nil, view.Errorf("core.config.set.range", "%s %s", name, err.Error()).WithHint(hint)
			case err != nil:
				return nil, view.Errorf("core.config.set.type", "%s %s", name, err.Error()).WithHint(hint)
			}
			return strings.TrimSpace(values[0]), nil
		},
		read:  func(c config.Config) (any, bool) { return c.Hooks.Plans.Copilot, c.Hooks.Plans.Copilot != "" },
		write: func(c *config.Config, v any) { c.Hooks.Plans.Copilot = v.(string) },
		drop: func(c *config.Config) bool {
			had := c.Hooks.Plans.Copilot != ""
			c.Hooks.Plans.Copilot = ""
			return had
		},
	}
}

// hooksMaxMBKey is `hooks.max_mb`, the most disk that record takes.
func hooksMaxMBKey() configKey {
	const name, example = "hooks.max_mb", "64"
	takes := fmt.Sprintf("1 to %d megabytes", config.MaxHooksMB)
	return configKey{
		Name: name, Help: "the most disk, in megabytes, that record takes; the oldest day goes first", Example: example,
		Default: "64 MB", Takes: takes,
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue(name, example, values); verr != nil {
				return nil, verr
			}
			n, err := strconv.Atoi(values[0])
			if err != nil {
				return nil, view.Errorf("core.config.set.type", "%s takes a whole number of megabytes", name).
					WithHint("write it as `rta config set " + name + " " + example + "`")
			}
			if n == 0 || config.CheckHooksMaxMB(n) != nil {
				return nil, view.Errorf("core.config.set.range", "%s takes %s", name, takes).
					WithHint("`rta config unset " + name + "` goes back to 64 MB")
			}
			return n, nil
		},
		read:  func(c config.Config) (any, bool) { return c.Hooks.MaxMB, c.Hooks.MaxMB != 0 },
		write: func(c *config.Config, v any) { c.Hooks.MaxMB = v.(int) },
		drop: func(c *config.Config) bool {
			had := c.Hooks.MaxMB != 0
			c.Hooks.MaxMB = 0
			return had
		},
	}
}

// hooksRuleKey is `hooks.rules.<name>`: what the AI CLIs' hooks do before a
// call the rule fires on (config.HookRules).
func hooksRuleKey(rule string) configKey {
	name := "hooks.rules." + rule
	answers := config.RuleAnswers(rule)
	example := answers[len(answers)-1]
	return configKey{
		Name: name, Example: example, Default: config.RuleOff,
		Help:    ruleHelp(rule) + ": " + format.Or(answers),
		Options: answers,
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue(name, example, values); verr != nil {
				return nil, verr
			}
			value, err := config.ParseRule(rule, values[0])
			if err != nil {
				return nil, view.Errorf("core.config.set.type", "%s: %s", name, err.Error()).
					WithHint("write it as `rta config set " + name + " " + example + "`")
			}
			return value, nil
		},
		afterChange: rulesAfterChange,
		read: func(c config.Config) (any, bool) {
			v := c.Hooks.Rules.Get(rule)
			return v, v != ""
		},
		write: func(c *config.Config, v any) { c.Hooks.Rules.Set(rule, v.(string)) },
		drop: func(c *config.Config) bool {
			had := c.Hooks.Rules.Get(rule) != ""
			c.Hooks.Rules.Set(rule, "")
			return had
		},
	}
}

// rulesAfterChange is what a rule's write leaves to do. Hooks written with
// every rule off never read the rules, and hooks written with one on make
// each call wait for them, whichever rule it is; any other change the hooks
// read at their next call.
func rulesAfterChange(was, now config.Config) string {
	before, after := was.Hooks.Rules.AnyOn(), now.Hooks.Rules.AnyOn()
	switch {
	case after && !before:
		return "the AI CLIs' hooks answer before a call once `rta hook install` rewrites them; until then they only record"
	case before && !after:
		return "the hooks stop answering at their next call; `rta hook install` rewrites them so that no call waits for them"
	}
	return ""
}

// ruleHelp is what a rule is for, as `rta config` lists its key.
func ruleHelp(rule string) string {
	switch rule {
	case config.RuleSecret:
		return "whether the AI CLIs' hooks tell you before a call that touches a secret"
	case config.RuleDestructive:
		return "whether the AI CLIs' hooks tell you before a command that destroys what it cannot give back"
	case config.RuleNudge:
		return "whether the AI CLIs' hooks tell the agent which of rta's tools do what a program it runs does"
	case config.RuleRTACommands:
		return "whether the AI CLIs' hooks tell you and the agent before an rta command that is yours to run"
	}
	return "what the AI CLIs' hooks do before a send that would complete the rule of two"
}

// capabilityListKey is a dashboard key that names tiles: each value is a
// capability, or capability@profile for one pinned tile, held to the catalogue
// so a typo is refused here rather than hiding or placing nothing.
func capabilityListKey(reg *registry.Registry, name, help, def string, field func(*config.Config) *[]string) configKey {
	return configKey{
		Name: name, Help: help, Default: def, Example: "gen.overview", Takes: "tiles by their ID, one argument each",
		parse: func(values []string) (any, *view.Error) {
			out := make([]string, 0, len(values))
			for _, v := range values {
				id, _, _ := strings.Cut(v, "@")
				if _, ok := reg.Capability(id); ok {
					out = append(out, v)
					continue
				}
				if f, ok := reg.RefusedCapability(id); ok {
					return nil, f.Refusal()
				}
				verr := view.Errorf("core.config.set.capability", "no capability named %q", id)
				all := reg.Capabilities()
				ids := make([]string, 0, len(all))
				for _, c := range all {
					ids = append(ids, c.ID)
				}
				if guess := near.Word(id, ids); guess != "" {
					return nil, verr.WithHint("did you mean `" + guess + "`?")
				}
				return nil, verr.WithHint("`rta explain` lists every one")
			}
			return out, nil
		},
		read: func(c config.Config) (any, bool) {
			list := *field(&c)
			return list, len(list) > 0
		},
		write: func(c *config.Config, v any) { *field(c) = v.([]string) },
		drop: func(c *config.Config) bool {
			list := field(c)
			had := len(*list) > 0
			*list = nil
			return had
		},
	}
}

// themeKey's example is the slot's own built-in colour, the one colour known to
// clear the palette guard in that slot, so a person who copies the line from a
// listing or a refusal does not set one the guard would refuse.
func themeKey(slot string) configKey {
	read, write, drop := themeEntry(slot)
	example := theme.Builtin(slot)
	return configKey{
		Name: "theme." + slot, Help: "the " + slot + " colour of the palette", Example: example,
		Takes: "a colour as #rrggbb", Default: "the built-in colour", Honoured: !theme.IsStatus(slot),
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue("theme."+slot, "'"+example+"'", values); verr != nil {
				return nil, verr
			}
			if !theme.HexColor.MatchString(values[0]) {
				return nil, view.Errorf("core.config.set.color", "theme.%s takes a colour as #rrggbb", slot).
					WithHint("quote it, since # starts a comment in a shell: `rta config set theme." + slot + " '" + example + "'`")
			}
			return values[0], nil
		},
		read: read, write: write, drop: drop,
	}
}

// themeStatusKey is theme.status, the entry of the palette that is a choice among
// three words and not a colour. Not honoured from a file nobody named, for the
// reason the status colours are not (theme.Resolve): a repository's own config does
// not get to make a failure read as plain text.
func themeStatusKey() configKey {
	const name = "theme." + theme.GradesKey
	read, write, drop := themeEntry(theme.GradesKey)
	return configKey{
		Name: name, Help: "how much of the colour that grades is drawn: all, only the alerts, or off",
		Default: theme.GradesAll.String(), Example: "alerts", Options: theme.GradeModes(),
		parse: func(values []string) (any, *view.Error) {
			if verr := oneValue(name, "alerts", values); verr != nil {
				return nil, verr
			}
			if _, ok := theme.ParseGrades(values[0]); !ok {
				return nil, view.Errorf("core.config.set.option", "%s takes one of %s",
					name, strings.Join(theme.GradeModes(), ", ")).
					WithHint("all draws every status colour, alerts only warn and bad, off none: " +
						"`rta config set " + name + " alerts`")
			}
			return values[0], nil
		},
		read: read, write: write, drop: drop,
	}
}

// themeEntry is how a key of the `theme:` block is read, written and dropped,
// which is the same for a colour and for the one entry that is not: the block is a
// map of strings, and what a value must be is each key's parse.
func themeEntry(slot string) (
	read func(config.Config) (any, bool),
	write func(*config.Config, any),
	drop func(*config.Config) bool,
) {
	read = func(c config.Config) (any, bool) {
		v, ok := c.Theme[slot]
		return v, ok
	}
	write = func(c *config.Config, v any) {
		if c.Theme == nil {
			c.Theme = map[string]string{}
		}
		c.Theme[slot] = v.(string)
	}
	drop = func(c *config.Config) bool {
		_, had := c.Theme[slot]
		delete(c.Theme, slot)
		if len(c.Theme) == 0 {
			c.Theme = nil
		}
		return had
	}
	return read, write, drop
}
