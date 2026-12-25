package app

import (
	"os"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/shellquote"
	"github.com/this-is-tobi/rta/pkg/view"
)

// refuseUnhonouredKey stops a write that would land where nothing reads it.
// config.Path falls back to ./.rta.yaml when there is no config directory, and
// that file is honoured for the output format and the palette alone, less the
// status colours: anything else in a file nobody named is ignored, because a
// cloned repository must not be able to state a plugin's host or arrange a
// screen, or make one status read as another.
func refuseUnhonouredKey(key configKey) *view.Error {
	if key.Honoured || config.TrustedPath() {
		return nil
	}
	return view.Errorf("core.config.untrusted",
		"%s is not honoured from %s, so writing it there would do nothing", key.Name, config.Path()).
		WithHint("set $RTA_CONFIG to the file you mean — a config file found in the working " +
			"directory states nothing but the output format and the text colours, because a " +
			"cloned repository must not")
}

// runConfigSet is `rta config set`.
//
// Idempotent on purpose, as `rta profile set` is: it states what the key is, so
// running it twice is running it once, and a script that sets a key on every
// boot leaves the file as it found it.
func runConfigSet(reg *registry.Registry, raw string, values []string, dryRun bool) (view.View, *view.Error) {
	key, verr := resolveConfigKey(reg, raw)
	if verr != nil {
		return nil, verr
	}
	w, verr := writeConfigKey(key, values, dryRun)
	if verr != nil {
		return nil, verr
	}
	var next []view.Pair
	if w.changed && key.afterChange != nil {
		if s := key.afterChange(w.was, w.now); s != "" {
			next = []view.Pair{{Key: "next", Value: s}}
		}
	}
	return view.KeyValue{Pairs: slices.Concat(w.receipt, next,
		outputOutranked(key, strings.Join(configValueLines(w.after), "")))}, nil
}

// configWrite is what writing a key did: the receipt's lines, the key's value
// before and after, the whole configuration before and after as the files
// state it, and whether it changed.
type configWrite struct {
	receipt       []view.Pair
	before, after any
	was, now      config.Config
	changed       bool
}

// writeConfigKey is `rta config set` for one key, already resolved: the
// write a command that sets a key of its own (`rta hook rules set`) makes
// the same way, receipt and all.
func writeConfigKey(key configKey, values []string, dryRun bool) (configWrite, *view.Error) {
	value, verr := key.parse(values)
	if verr != nil {
		return configWrite{}, verr
	}
	if verr := refuseUnhonouredKey(key); verr != nil {
		return configWrite{}, verr
	}

	var before, after any
	var had, has bool
	var was, now config.Config
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		was = cfg
		before, had = key.read(cfg)
		key.write(&cfg, value)
		after, has = key.read(cfg)
		now = cfg
		changed := had != has || strings.Join(configValueLines(before), "\n") != strings.Join(configValueLines(after), "\n")
		return cfg, changed && !dryRun
	}); err != nil {
		return configWrite{}, view.AsError(err, "core.config.write")
	}
	w := configWrite{before: before, after: after, was: was, now: now}
	if had == has && strings.Join(configValueLines(before), "\n") == strings.Join(configValueLines(after), "\n") {
		w.receipt = []view.Pair{{Key: "unchanged",
			Value: key.Name + " " + configStated(key, after, has) + " — nothing written to " + configFileOf(key.Name)}}
		return w, nil
	}

	label, verb := "wrote", "set "+key.Name+" to "+strings.Join(shownLines(key, after), ", ")
	if !has {
		verb = key.Name + " " + configStated(key, after, has) + ", so the key is left out of the file"
	}
	if dryRun {
		label = "would write"
		verb = "would " + verb
	}
	w.changed = true
	w.receipt = []view.Pair{
		{Key: label, Value: verb + " in " + configFileOf(key.Name)},
		{Key: "back", Value: configBack(key, before, had)},
	}
	return w, nil
}

// outputOutranked says so when the key just written is the output format and
// $RTA_OUTPUT is exported, which outranks the file: the next command prints in
// the variable's format, and a receipt that only said "set output to json" would
// leave the person looking for the reason in the file they just edited.
func outputOutranked(key configKey, now string) []view.Pair {
	env := os.Getenv("RTA_OUTPUT")
	if now == "" {
		now = "pretty"
	}
	if key.Name != "output" || env == "" || env == now {
		return nil
	}
	return []view.Pair{{Key: "note", Value: "RTA_OUTPUT=" + env +
		" is exported in this shell and outranks the file, so commands keep printing " + env +
		" until it is unset"}}
}

// configStated is what a key is, for a sentence: its value, or what it is while
// the file says nothing.
func configStated(key configKey, v any, has bool) string {
	if has {
		return "is already " + strings.Join(shownLines(key, v), ", ")
	}
	def := key.Default
	if def == "" {
		def = "unset"
	}
	return "is " + def
}

// shownLines is configValueLines for a receipt, which holds no more of a plugin's setting
// than `rta config get` prints of it (withoutCredentials).
func shownLines(key configKey, v any) []string {
	if strings.HasPrefix(key.Name, "plugins.") {
		v = profile.WithoutCredential(v)
	}
	return configValueLines(v)
}

// configBack is the command that undoes a write, which the receipt gives right
// after the write: the old value if there was one, and a removal if there was
// none. An old value with a password in it is in no command: one that is masked
// would write the mask.
func configBack(key configKey, before any, had bool) string {
	if !had {
		return "`rta config unset " + key.Name + "` returns it to " + defaultWords(key)
	}
	lines := configValueLines(before)
	if !slices.Equal(lines, shownLines(key, before)) {
		return "the value before held a credential, so it is not printed: `rta config set " + key.Name + " <value>` states it again"
	}
	args := []string{"rta", "config", "set", key.Name}
	for _, line := range lines {
		args = append(args, shellquote.Arg(line))
	}
	return "`" + strings.Join(args, " ") + "` puts it back"
}

func defaultWords(key configKey) string {
	if key.Default == "" {
		return "its default"
	}
	return "its default, " + key.Default
}

// runConfigUnset is `rta config unset`.
func runConfigUnset(reg *registry.Registry, raw string, dryRun bool) (view.View, *view.Error) {
	key, verr := resolveConfigKey(reg, raw)
	if verr != nil {
		return nil, verr
	}
	if verr := refuseUnhonouredKey(key); verr != nil {
		return nil, verr
	}
	var before any
	var had, removed bool
	var was, now config.Config
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		was = cfg
		before, had = key.read(cfg)
		removed = key.drop(&cfg)
		now = cfg
		return cfg, removed && !dryRun
	}); err != nil {
		return nil, view.AsError(err, "core.config.write")
	}
	if !removed {
		return view.KeyValue{Pairs: []view.Pair{{Key: "unchanged",
			Value: key.Name + " is not set — nothing written to " + configFileOf(key.Name)}}}, nil
	}
	label, verb := "wrote", "removed "+key.Name+" from "+configFileOf(key.Name)
	if dryRun {
		label, verb = "would write", "would remove "+key.Name+" from "+configFileOf(key.Name)
	}
	pairs := []view.Pair{{Key: label, Value: verb + ", so it is back to " + defaultWords(key)}}
	if had {
		pairs = append(pairs, view.Pair{Key: "back", Value: configBack(key, before, true)})
	}
	if key.afterChange != nil {
		if s := key.afterChange(was, now); s != "" {
			pairs = append(pairs, view.Pair{Key: "next", Value: s})
		}
	}
	return view.KeyValue{Pairs: append(pairs, outputOutranked(key, "")...)}, nil
}

// configFileOf is the file a write to a key lands in: the one that states the
// unit the key is part of — the plugin's section, the dashboard block, the
// theme, `output` — and the config file when nothing does yet.
func configFileOf(key string) string {
	unit, rest, _ := strings.Cut(key, ".")
	switch unit {
	case "plugins":
		heading, _, _ := strings.Cut(rest, ".")
		return config.Where("plugins", heading)
	case "output", "theme", "dashboard":
		return config.Where(unit, "")
	}
	return config.Path()
}
