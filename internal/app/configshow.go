package app

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// runConfigShow is bare `rta config`: the file, and what it states.
//
// Read from the file and from the environment separately, since the answer to
// "why is it json" is one or the other: RTA_OUTPUT outranks the file, and a
// reader who sees only the effective value goes looking in the wrong place.
func runConfigShow(reg *registry.Registry) (view.View, *view.Error) {
	file, err := config.LoadFile()
	if err != nil {
		return nil, view.AsError(err, "core.config.read")
	}
	text, err := config.ReadText()
	if err != nil {
		return nil, view.AsError(err, "core.config.read")
	}
	ignored, _ := config.Check()

	state := "no — every key is at its default; `rta config set <key> <value>` or `rta config edit` writes it"
	if text != nil {
		state = "yes, " + format.Count(strings.Count(string(text), "\n"), "line", "lines")
	}
	pairs := []view.Pair{
		{Key: "file", Value: config.Path()},
		{Key: "exists", Value: state},
		{Key: "from", Value: configSource()},
	}
	if files, err := config.Files(); err == nil && len(files) > 1 {
		var names []string
		for _, f := range files[1:] {
			names = append(names, filepath.Base(f.Path))
		}
		pairs = append(pairs, view.Pair{Key: "drop-ins", Value: config.DropInDir() + " — " +
			format.Count(len(names), "file", "files") + " read after it, in this order: " + strings.Join(names, ", ")})
	}
	if len(ignored) > 0 {
		pairs = append(pairs, view.Pair{Key: "ignored",
			Value: format.Count(len(ignored), "key rta does not read", "keys rta does not read") +
				" — `rta config check` names them"})
	}
	return view.Sections{Items: []view.Section{
		{ID: "file", Title: "File", View: view.KeyValue{Pairs: pairs}},
		{ID: "settings", Title: "Settings", View: configTable(reg, file)},
	}}, nil
}

// configSource says where the path came from, so a file that is not where
// somebody expected is explained rather than only located.
func configSource() string {
	switch {
	case os.Getenv("RTA_CONFIG") != "":
		return "$RTA_CONFIG"
	case paths.OwnConfigDir() == "":
		return "the working directory, because there is no config directory — its plugins, " +
			"profiles and dashboard are not honoured"
	}
	if filepath.IsAbs(os.Getenv("XDG_CONFIG_HOME")) {
		return "$XDG_CONFIG_HOME/rta"
	}
	return "the default, ~/.config/rta"
}

// configTable is every key the file states, each with where its value comes
// from: the file, or the environment where that outranks it.
func configTable(reg *registry.Registry, file config.Config) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Key"}, {Name: "Value"}, {Name: "Source"}}}
	add := func(key, value, source string) { t.Rows = append(t.Rows, []string{key, value, source}) }
	// "file" is the config file; a unit a drop-in states is named by that
	// drop-in, which is the answer to "where do I change it".
	owner := config.Owners()
	from := func(kind, name string) string {
		if path := owner(kind, name); path != config.Path() {
			return configFileName(path)
		}
		return "file"
	}

	if env := os.Getenv("RTA_OUTPUT"); env != "" {
		source := "RTA_OUTPUT"
		if file.Output != "" && file.Output != env {
			says := "the " + from("output", "")
			source += " (" + says + " says " + file.Output + ")"
		}
		add("output", env, source)
	}
	for _, k := range settingKeys(reg) {
		if k.Name == "output" && os.Getenv("RTA_OUTPUT") != "" {
			continue
		}
		if v, ok := k.read(file); ok {
			unit, _, _ := strings.Cut(k.Name, ".")
			add(k.Name, strings.Join(configValueLines(v), ", "), from(unit, ""))
		}
	}
	if n := len(file.Dashboard.Tiles); n > 0 {
		add("dashboard.tiles", format.Count(n, "tile", "tiles")+" — `rta dashboard list`", from("dashboard", ""))
	}
	if n := len(file.Dashboard.Add); n > 0 {
		add("dashboard.add", format.Count(n, "tile", "tiles")+" — `rta dashboard list`", from("dashboard", ""))
	}
	if n := len(file.Dashboard.Sections); n > 0 {
		add("dashboard.sections", format.Count(n, "section", "sections")+" — `rta dashboard sections`", from("dashboard", ""))
	}
	headings := make([]string, 0, len(file.Plugins))
	for h := range file.Plugins {
		headings = append(headings, h)
	}
	sort.Strings(headings)
	for _, h := range headings {
		ns, _, _ := strings.Cut(h, "@")
		_, registered := reg.Origin(ns)
		readers := pluginconf.Readers(reg, ns)
		unused := pluginconf.Unused(reg.RefusedBy(ns), readers)
		credentials := credentialInputs(reg, ns)
		for _, leaf := range config.SectionLeaves(file.Plugins[h]) {
			value := strings.Join(configValueLines(leaf.Value), ", ")
			source := from("plugins", h)
			switch {
			case credentials[leaf.Key] || credentials[leaf.Key[strings.LastIndex(leaf.Key, ".")+1:]]:
				value = redactedCredential
				source += " (nothing reads it)"
			case !registered:
				source += " (no plugin named " + ns + " is registered)"
			case len(readers[leaf.Key]) == 0:
				if _, waits := unused[leaf.Key]; waits {
					source += " (read by a capability this rta refuses to run)"
					break
				}
				source += " (nothing in " + ns + " reads it)"
			}
			add("plugins."+h+"."+leaf.Key, value, source)
		}
	}
	if names := file.ProfileNames(); len(names) > 0 {
		add("profiles", strings.Join(names, ", ")+" — `rta profile list`", fromAll(from, "profiles", names))
	}
	if len(file.Roles) > 0 {
		roles := make([]string, 0, len(file.Roles))
		for name := range file.Roles {
			roles = append(roles, name)
		}
		sort.Strings(roles)
		add("roles", strings.Join(roles, ", ")+" — `rta grant roles`", fromAll(from, "roles", roles))
	}
	t.Total = len(t.Rows)
	t.Empty = "Nothing is set, so every key is at its default. `rta config set <key> <value>` states one."
	return t
}

// configValueLines is a value as the lines it prints on: one for a scalar, one
// per element for a list.
func configValueLines(v any) []string {
	switch list := v.(type) {
	case []string:
		return list
	case []any:
		out := make([]string, len(list))
		for i, e := range list {
			out[i] = fmt.Sprint(e)
		}
		return out
	}
	return []string{fmt.Sprint(v)}
}

// runConfigGet is `rta config get`: the value alone, so it can be captured.
// A key the file does not state is an error that says what it is instead,
// since an empty line is an answer a script would take for one.
func runConfigGet(reg *registry.Registry, raw string) (view.View, *view.Error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, view.AsError(err, "core.config.read")
	}
	key, verr := resolveConfigKey(reg, raw)
	name := raw
	if verr == nil {
		name = key.Name
		if v, ok := key.read(cfg); ok {
			return view.Text{Body: strings.Join(configValueLines(v), "\n")}, nil
		}
	}
	// What the file holds that no key stands for — a profile, a role, the
	// tiles, a whole block — is read off the file as it is, and printed as the
	// YAML that states it.
	if verr != nil && verr.Code == "core.config.key.secret" {
		return nil, verr
	}
	if sub, ok := configBlock(withoutProfileCredentials(reg, cfg), name); ok {
		sub = redactCredentials(reg, name, sub)
		switch sub {
		case redactedCredential:
			return nil, view.Errorf("core.config.key.secret", "%s is a credential, so it is not printed", name).
				WithHint("a config file is plaintext that is read on every call: `rta config edit` takes it out")
		case redactedUnknown:
			return nil, view.Errorf("core.config.key.secret",
				"nothing reads %s, so nothing says it is not a credential, and it is not printed", name).
				WithHint("`rta config edit` shows it, and `rta profile show` names the key it was likely meant as")
		}
		out, merr := yamlguard.Marshal(sub)
		if merr != nil {
			return nil, view.Errorf("core.config.read", "encoding %s: %v", name, merr)
		}
		return view.Text{Body: strings.TrimRight(string(out), "\n"), Syntax: "yaml"}, nil
	}
	if verr != nil {
		return nil, verr
	}
	hint := "`rta config set " + key.Name + " " + exampleArg(key.Example) + "` states it"
	if key.Example == "" {
		hint = key.Name + " is a block of keys: `rta config set --help` lists the ones it holds"
	}
	if key.Default != "" {
		hint = "it is " + key.Default + " until then — " + hint
	}
	return nil, view.Errorf("core.config.unset", "%s is not set", key.Name).WithHint(hint)
}

// redactedCredential stands where a credential stated in the file would print.
const redactedCredential = "(redacted — a credential does not belong in this file)"

// redactedUnknown stands where the value of a key would print that its plugin does not
// declare, in a profile: a password under a mistyped name is one of those.
const redactedUnknown = "(redacted — nothing reads this key, so nothing says it is not a credential)"

// withoutProfileCredentials is cfg with every credential its profiles state replaced, by
// the rule `rta profile show` prints them by (profile.Shown). Done to the config and not
// to the tree it prints as: a profile's keys are reached by as many names as the file has
// levels, and each would have to be told apart again.
func withoutProfileCredentials(reg *registry.Registry, cfg config.Config) config.Config {
	profiles := make(map[string]config.Profile, len(cfg.Profiles))
	for name, p := range cfg.Profiles {
		plugins := make(map[string]config.Connection, len(p.Plugins))
		for key, conn := range p.Plugins {
			declared := reg.DeclaredBy(config.PluginNamespace(key))
			conn.Kube, conn.SSH = textclean.Setting(conn.Kube), textclean.Setting(conn.SSH)
			conn.SecretsFrom = textclean.Setting(conn.SecretsFrom)
			conn.Set = shownBlock(declared, conn.Set)
			conn.Only = shownBlock(declared, conn.Only)
			conn.Secrets = maps.Clone(conn.Secrets)
			for _, ref := range conn.SecretRefs() {
				if profile.ShownRef(ref) == textclean.Masked {
					conn.Secrets[ref.Input] = redactedCredential
				}
			}
			plugins[key] = conn
		}
		if p.Plugins != nil {
			p.Plugins = plugins
		}
		profiles[name] = p
	}
	if cfg.Profiles != nil {
		cfg.Profiles = profiles
	}
	return cfg
}

func shownBlock(declared []plugin.Capability, block map[string]any) map[string]any {
	if block == nil {
		return nil
	}
	out := make(map[string]any, len(block))
	for k, v := range block {
		shown, why := profile.Shown(declared, k, v)
		switch why {
		case profile.WithheldCredential:
			shown = redactedCredential
		case profile.WithheldUnknown:
			shown = redactedUnknown
		}
		out[k] = shown
	}
	return out
}

// credentialInputs is the name of every input of a plugin that holds a
// credential, whether or not a profile could fill it: a bearer token typed into
// a `plugins:` section is as much a credential on a screen as a passphrase is, and
// so is one of a capability this rta refuses to run.
func credentialInputs(reg *registry.Registry, ns string) map[string]bool {
	out := map[string]bool{}
	for _, c := range reg.DeclaredBy(ns) {
		for _, f := range c.Inputs {
			if profile.HoldsCredential(f) {
				out[f.Name] = true
			}
		}
	}
	return out
}

// redactCredentials is the block `rta config get` prints with every credential
// a `plugins:` section states replaced, wherever in it the key is written and
// however the name of the block reaches it: the whole of `plugins`, one plugin's
// section, or one of its keys. `rta config show` redacts the same ones, so one
// command cannot print what the other withholds.
func redactCredentials(reg *registry.Registry, name string, tree any) any {
	segs := strings.Split(name, ".")
	if segs[0] != "plugins" {
		return tree
	}
	var redact func(v any, credentials map[string]bool) any
	redact = func(v any, credentials map[string]bool) any {
		m, ok := v.(map[string]any)
		if !ok {
			return v
		}
		out := make(map[string]any, len(m))
		for k, e := range m {
			last := k[strings.LastIndex(k, ".")+1:]
			if credentials[k] || credentials[last] {
				out[k] = redactedCredential
				continue
			}
			out[k] = redact(e, credentials)
		}
		return out
	}
	heading := func(h string) map[string]bool {
		ns, _, _ := strings.Cut(h, "@")
		return credentialInputs(reg, ns)
	}
	if len(segs) == 1 {
		sections, ok := tree.(map[string]any)
		if !ok {
			return tree
		}
		out := make(map[string]any, len(sections))
		for h, section := range sections {
			out[h] = redact(section, heading(h))
		}
		return out
	}
	// plugins.<heading>[.<key>...]: the heading is the second segment, and what
	// follows it is the key's own path, which a credential's name may end.
	credentials := heading(segs[1])
	if len(segs) > 2 {
		if last := segs[len(segs)-1]; credentials[last] || credentials[strings.Join(segs[2:], ".")] {
			return redactedCredential
		}
	}
	return redact(tree, credentials)
}

// configBlock is the part of the file at a dotted name, as the tree the file
// parses to. A name that runs through a list is not one: tiles are addressed
// by `rta dashboard`, not by position.
func configBlock(cfg config.Config, name string) (any, bool) {
	data, err := yamlguard.Marshal(cfg)
	if err != nil {
		return nil, false
	}
	var tree any
	if yamlguard.Unmarshal(data, &tree) != nil {
		return nil, false
	}
	for _, seg := range strings.Split(name, ".") {
		m, ok := tree.(map[string]any)
		if !ok {
			return nil, false
		}
		if tree, ok = m[seg]; !ok {
			return nil, false
		}
	}
	return tree, true
}

// fromAll is where a set of units is stated: "file" when the config file states
// them all, and otherwise the files that do, once each.
func fromAll(from func(kind, name string) string, kind string, names []string) string {
	var files []string
	for _, name := range names {
		if f := from(kind, name); !slices.Contains(files, f) {
			files = append(files, f)
		}
	}
	return strings.Join(files, ", ")
}
