package app

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
)

// The profile chapter showed a connection as
//
//	plugins:
//	  pg:
//	    host: pg.example.internal
//	    set: {sslmode: verify-ca}
//
// which is not a profile — there is no `profiles: <name>:` above it, so a
// reader who pasted it got the plugin section of the config — and whose `host`
// is a key nothing reads, so one who wrapped it themselves got a profile that
// `rta profile list` marks invalid. Both sat in a fenced block, which the
// command checks beside this one never look inside: they read what a shell
// runs, and a config example is not a command.
//
// So every yaml block that is written as rta's own config — its top-level keys
// all ones the config file has — is read the way the file is: strictly, so a
// key no field claims fails the page that wrote it, and then held to what a
// profile is held to when it loads. A plugin's own section that carries a
// connection's `kube:`, `ssh:` or `secrets:` is the first example above with
// its profile missing, which strict reading cannot see: a plugin section is
// free-form, since only the plugin knows its keys.
//
// What the plugin knows is asked of the recorded declarations
// (documentedRegistry), by the calls `rta config check` makes: a key the plugin
// renamed stops every call of it, and the examples that still said pg's
// `sslmode:` after it became `tls:` read as well as any other to a check that
// did not ask. A block that is only a fragment (`secrets:`
// alone, a policy file, an index manifest) names a key the config does not have
// and is left to the reader's judgement, which is the line that keeps a gate
// like this from being turned off: it fires on what is plainly a config file,
// not on anything that happens to be yaml.
func TestEveryConfigBlockTheDocsShowLoadsAsWritten(t *testing.T) {
	isolate(t)
	repo, reg := repoRoot(t), documentedRegistry(t)
	checked := 0
	for _, rel := range markdownPages(t, repo) {
		for _, block := range yamlFences(readDoc(t, repo, rel)) {
			if !isConfigBlock(block.text) {
				continue
			}
			checked++
			if err := yaml.UnmarshalWithOptions([]byte(block.text), new(config.Config), yaml.Strict()); err != nil {
				t.Errorf("%s:%d: the config block does not read as the config file: %v", rel, block.line, err)
				continue
			}
			cfg, err := config.Parse([]byte(block.text))
			if err != nil {
				t.Errorf("%s:%d: the loader refuses the config block: %v", rel, block.line, err)
				continue
			}
			for name, section := range cfg.Plugins {
				for key := range section {
					if connectionOnlyKeys[key] {
						t.Errorf("%s:%d: plugins.%s has %s, which is a profile's plugin entry — "+
							"written with no `profiles: <name>:` above it, it is a key the plugin's own section does not read",
							rel, block.line, name, key)
					}
				}
			}
			for _, problem := range blockProblems(cfg, reg) {
				t.Errorf("%s:%d: %s", rel, block.line, problem)
			}
		}
	}
	if checked < 5 {
		t.Fatalf("found only %d config blocks in the docs, which cannot be right — has the fence changed?", checked)
	}
}

// blockProblems is what `rta config check` finds wrong with the plugin sections,
// the profiles and the hooks of cfg, sorted, as far as the block alone shows it. A heading
// is judged without the digest it is pinned to, which is a build on the
// reader's machine and not something a page can get right, and one naming a
// plugin that is neither built in nor first-party is an example's own and is
// left out.
func blockProblems(cfg config.Config, reg *registry.Registry) []string {
	judged := func(heading string) (string, bool) {
		ns, _, pin := config.SplitKey(heading)
		_, known := reg.Origin(ns)
		return strings.TrimSuffix(heading, "@"+pin), known
	}
	sections := map[string]map[string]any{}
	for heading, section := range cfg.Plugins {
		if name, known := judged(heading); known {
			sections[name] = section
		}
	}
	cfg.Plugins = sections
	for profileName, p := range cfg.Profiles {
		entries := map[string]config.Connection{}
		for heading, conn := range p.Plugins {
			if name, known := judged(heading); known {
				entries[name] = conn
			}
		}
		p.Plugins = entries
		cfg.Profiles[profileName] = p
	}

	var out []string
	resolver, stated := pluginconf.Resolve(cfg, reg)
	for _, p := range append(stated, resolver.Check(reg)...) {
		out = append(out, "plugins."+p.Section+": "+p.Reason)
	}
	for _, p := range profile.Check(cfg, reg) {
		out = append(out, "profile "+p.Name+", "+p.Plugin+": "+p.Reason)
	}
	for _, p := range hooksProblems(cfg) {
		out = append(out, p.key+": "+p.text)
	}
	slices.Sort(out)
	return out
}

// yamlBlock is one fenced yaml block and the line its first row is on.
type yamlBlock struct {
	line int
	text string
}

// yamlFences is every block fenced as yaml or yml.
func yamlFences(body string) []yamlBlock {
	var out []yamlBlock
	var cur []string
	start := 0
	in := false
	for i, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case !in && (trimmed == "```yaml" || trimmed == "```yml"):
			in, cur, start = true, nil, i+2
		case in && trimmed == "```":
			out = append(out, yamlBlock{line: start, text: strings.Join(cur, "\n") + "\n"})
			in = false
		case in:
			cur = append(cur, line)
		}
	}
	return out
}

// configKeys are the top-level keys of rta's config file, read off the file's own type: a
// key left out of a list kept here is a block no page is held to.
var configKeys = func() map[string]bool {
	keys := map[string]bool{}
	file := reflect.TypeFor[config.Config]()
	for i := range file.NumField() {
		if key, _, _ := strings.Cut(file.Field(i).Tag.Get("yaml"), ","); key != "" {
			keys[key] = true
		}
	}
	return keys
}()

// connectionOnlyKeys are the keys of a profile's plugin entry that a plugin's
// own configuration section never carries.
var connectionOnlyKeys = map[string]bool{
	"kube": true, "ssh": true, "tunnel-tls": true, "secrets": true, "secrets-from": true,
}

var topLevelKey = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):`)

// isConfigBlock says whether a block is written as the config file: it has
// top-level keys and every one is a key the file has.
func isConfigBlock(text string) bool {
	keys := 0
	for _, line := range strings.Split(text, "\n") {
		m := topLevelKey.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if !configKeys[m[1]] {
			return false
		}
		keys++
	}
	return keys > 0
}

// A block with a `hooks:` in it was read as no config file, and nothing in it was held to
// anything.
func TestADocsBlockWithHooksIsHeldToThem(t *testing.T) {
	isolate(t)
	text := "hooks:\n  keep: a while\n"
	if !isConfigBlock(text) {
		t.Fatal("a block with hooks: is not read as the config file")
	}
	cfg, err := config.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if got := blockProblems(cfg, documentedRegistry(t)); len(got) != 1 || !strings.HasPrefix(got[0], "hooks.keep: ") {
		t.Errorf("the block's problems are %q, want its keep", got)
	}
}
