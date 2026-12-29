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
	file = withoutCredentials(reg, file)
	text, err := config.ReadText()
	if err != nil {
		return nil, view.AsError(err, "core.config.read")
	}
	ignored, _ := config.Check()

	state := "no — every key is at its default; `rta config set <key> <value>` or `rta config edit` writes it, " +
		"and `rta config set --help` lists the keys"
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
// from: the file, or the environment where that outranks it. file is what
// withoutCredentials made of it.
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
		for _, leaf := range config.SectionLeaves(file.Plugins[h]) {
			value := strings.Join(configValueLines(leaf.Value), ", ")
			source := from("plugins", h)
			switch {
			case leaf.Value == redactedCredential:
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
	for _, h := range slices.Sorted(maps.Keys(file.Logins)) {
		ns := config.PluginNamespace(h)
		source := from("logins", h)
		if program, _ := plugin.LoginProgram(ns); program == "" {
			source += " (rta knows no program for " + ns + ")"
		} else if _, registered := reg.Origin(ns); !registered {
			source += " (no plugin named " + ns + " is registered)"
		}
		add("logins."+h, strings.Join(file.Logins[h], ", "), source)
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
	t.Empty = "Nothing is set, so every key is at its default. `rta config set <key> <value>` states one, and " +
		"`rta config set --help` lists them."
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

// unsetBlock opens what `config get` says of a block that is not there, whose
// message says that it is not set and not that it is a block.
const unsetBlock = "it is a block of keys, and "

// runConfigGet is `rta config get`: the value alone, so it can be captured.
// A key the file does not state is an error that says what it is instead,
// since an empty line is an answer a script would take for one.
func runConfigGet(reg *registry.Registry, raw string) (view.View, *view.Error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, view.AsError(err, "core.config.read")
	}
	cfg = withoutCredentials(reg, cfg)
	key, verr := resolveConfigKey(reg, raw)
	name := raw
	if verr == nil {
		name = key.Name
		if v, ok := key.read(cfg); ok {
			if verr := notPrinted(name, v); verr != nil {
				return nil, verr
			}
			return view.Text{Body: strings.Join(configValueLines(v), "\n")}, nil
		}
	}
	// What the file holds that no key stands for — a profile, a role, the
	// tiles, a whole block — is read off the file as it is, and printed as the
	// YAML that states it.
	if verr != nil && verr.Code == "core.config.key.secret" {
		return nil, verr
	}
	if sub, ok := configBlock(cfg, name); ok {
		if verr := notPrinted(name, sub); verr != nil {
			return nil, verr
		}
		out, merr := yamlguard.Marshal(sub)
		if merr != nil {
			return nil, view.Errorf("core.config.read", "encoding %s: %v", name, merr)
		}
		return view.Text{Body: strings.TrimRight(string(out), "\n"), Syntax: "yaml"}, nil
	}
	if verr != nil && verr.Code == "core.config.key.block" {
		return nil, view.Errorf("core.config.unset", "%s is not set", name).WithHint(unsetBlock + verr.Hint)
	}
	if verr != nil {
		return nil, verr
	}
	hint := "`rta config set " + key.Name + " " + exampleArg(key.Example) + "` states it"
	if key.Example == "" {
		hint = unsetBlock + blockHint(reg, key.Name)
	}
	if key.Default != "" {
		hint = "it is " + key.Default + " until then — " + hint
	}
	return nil, view.Errorf("core.config.unset", "%s is not set", key.Name).WithHint(hint)
}

// redactedCredential stands where a credential stated in the file would print.
const redactedCredential = redactedOpen + "a credential does not belong in this file)"

// redactedOpen begins what stands for a value that is not printed (unknownKeyShown), and
// the parenthesis it opens is closed after the reason.
const redactedOpen = "(redacted — "

// notPrinted is the refusal of `rta config get` for v, what the configuration states at name
// as withoutCredentials left it, nil where that is a value.
func notPrinted(name string, v any) *view.Error {
	said, _ := v.(string)
	if said == redactedCredential {
		return view.Errorf("core.config.key.secret", "%s is a credential, so it is not printed", name).
			WithHint("a config file is plaintext that is read on every call: `rta config edit` takes it out")
	}
	why, withheld := strings.CutPrefix(said, redactedOpen)
	if !withheld {
		return nil
	}
	return view.Errorf("core.config.key.secret", "%s is not printed: %s", name, strings.TrimSuffix(why, ")")).
		WithHint("`rta config edit` shows it, and `rta config check` says what is wrong with the key")
}

// withoutCredentials is cfg as `rta config` prints it: every credential it states replaced,
// in a profile, in a `plugins:` section and in what a tile is called with, by the one rule
// there is of what a screen may hold (profile.Shown). A section's keys were printed as they
// are written where a profile's were not, so a password under a mistyped name, or inside an
// address, was on the page that is read and pasted to ask what is wrong with the file.
//
// Done to the config and not to the tree it prints as: a key is reached by as many names as
// the file has levels, and each would have to be told apart again.
func withoutCredentials(reg *registry.Registry, cfg config.Config) config.Config {
	cfg = withoutProfileCredentials(reg, cfg)
	if cfg.Plugins != nil {
		sections := make(map[string]map[string]any, len(cfg.Plugins))
		for heading, section := range cfg.Plugins {
			ns := config.PluginNamespace(heading)
			sections[heading] = shownSection(ns, reg.DeclaredBy(ns), section)
		}
		cfg.Plugins = sections
	}
	if cfg.Logins != nil {
		// Servers, and shown as a setting is: a token pasted where one goes is not.
		logins := make(map[string][]string, len(cfg.Logins))
		for heading, servers := range cfg.Logins {
			for _, server := range servers {
				logins[heading] = append(logins[heading], textclean.Setting(server))
			}
		}
		cfg.Logins = logins
	}
	cfg.Dashboard = shownDashboard(reg, cfg.Dashboard)
	return cfg
}

// withoutProfileCredentials is withoutCredentials for the profiles, whose page
// (`rta profile show`) prints them by the same rule.
func withoutProfileCredentials(reg *registry.Registry, cfg config.Config) config.Config {
	profiles := make(map[string]config.Profile, len(cfg.Profiles))
	for name, p := range cfg.Profiles {
		plugins := make(map[string]config.Connection, len(p.Plugins))
		for key, conn := range p.Plugins {
			ns := config.PluginNamespace(key)
			declared := reg.DeclaredBy(ns)
			conn.Kube, conn.SSH = textclean.Setting(conn.Kube), textclean.Setting(conn.SSH)
			conn.SecretsFrom = textclean.Setting(conn.SecretsFrom)
			conn.Set = shownBlock(ns, declared, conn.Set)
			conn.Only = shownBlock(ns, declared, conn.Only)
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
		if screen := p.Dashboard.Inline; screen != nil {
			shown := shownDashboard(reg, screen.Dashboard()).View()
			p.Dashboard.Inline = &shown
		}
		profiles[name] = p
	}
	if cfg.Profiles != nil {
		cfg.Profiles = profiles
	}
	return cfg
}

// shownBlock is a connection's `set:` or its `only:` as it prints.
func shownBlock(ns string, declared []plugin.Capability, block map[string]any) map[string]any {
	if block == nil {
		return nil
	}
	out := make(map[string]any, len(block))
	for k, v := range block {
		out[k] = shownValue(ns, declared, k, v)
	}
	return out
}

// shownSection is a `plugins:` section as it prints, in the shape it is written in: a key is
// the same one whether it has dots in it or a block for each part (config.FlatSection), and
// is judged by the whole of it. One that ends in the name of a credential is that
// credential, however much of the capability's name somebody wrote before it.
func shownSection(ns string, declared []plugin.Capability, section map[string]any) map[string]any {
	var shown func(block map[string]any, at string) map[string]any
	shown = func(block map[string]any, at string) map[string]any {
		if block == nil {
			return nil
		}
		out := make(map[string]any, len(block))
		for k, v := range block {
			key := at + k
			if inner, isBlock := v.(map[string]any); isBlock {
				out[k] = shown(inner, key+".")
				continue
			}
			out[k] = shownValue(ns, declared, key, v)
			if _, why := profile.Shown(declared, key[strings.LastIndex(key, ".")+1:], v); why == profile.WithheldCredential {
				out[k] = redactedCredential
			}
		}
		return out
	}
	return shown(section, "")
}

func shownValue(ns string, declared []plugin.Capability, key string, v any) any {
	shown, why := profile.Shown(declared, key, v)
	switch why {
	case profile.WithheldCredential:
		return redactedCredential
	case profile.WithheldUnknown:
		return unknownKeyShown(ns, declared, key)
	}
	return shown
}

// shownDashboard is d with what each of its tiles is called with as it prints.
func shownDashboard(reg *registry.Registry, d config.Dashboard) config.Dashboard {
	tiles := func(stated []config.Tile) []config.Tile {
		out := slices.Clone(stated)
		for i, t := range out {
			out[i], _ = profile.ShownTile(reg.DeclaredBy(plugin.Namespace(t.ID)), t)
		}
		return out
	}
	d.Tiles, d.Add = tiles(d.Tiles), tiles(d.Add)
	if d.Views != nil {
		views := make(map[string]config.View, len(d.Views))
		for name, v := range d.Views {
			views[name] = shownDashboard(reg, v.Dashboard()).View()
		}
		d.Views = views
	}
	return d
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
