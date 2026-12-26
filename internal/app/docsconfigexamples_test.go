package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The two pages of examples are copied into a file and not read, so an example
// that rotted is found by the person who pasted it. The check over every page
// (docsyaml_test.go) asks whether a block loads and whether the plugins take
// its keys; these ask what the reader's own next commands do with it: `rta
// config check` over the file, `rta dashboard add` for each tile, `rta grant
// issue` for each role.
//
// The registry is the one with the first-party plugins' recorded declarations
// (documentedRegistry), so a kube or a redis key is held to what the plugin
// takes and there is no problem to let through: "not a registered plugin", what
// a machine without the plugins is told of a block that is right, would be let
// through for a plugin that is misspelled too.
//
// What the record does not hold is a plugin's own pace, so a `refresh:` faster
// than a plugin's capability runs is not caught here.
var configExamplePages = []string{
	"docs/20-using/26-config-examples.md",
	"docs/20-using/27-a-full-config-file.md",
}

// configExample is one block of a page, read as the config file it is.
type configExample struct {
	at   string
	text string
	cfg  config.Config
}

// configExamples is every yaml block of page. A block that is no config file is
// an error and not a block left out: a key the file does not have is how a
// misspelled heading looks.
func configExamples(t *testing.T, page string) []configExample {
	t.Helper()
	var out []configExample
	for _, block := range yamlFences(readDoc(t, repoRoot(t), page)) {
		at := fmt.Sprintf("%s:%d", page, block.line)
		cfg, err := config.Parse([]byte(block.text))
		if err != nil {
			t.Fatalf("%s: the block does not load: %v", at, err)
		}
		out = append(out, configExample{at: at, text: block.text, cfg: cfg})
	}
	if len(out) < 5 {
		t.Fatalf("found %d yaml blocks in %s, which cannot be right — has the fence changed?", len(out), page)
	}
	return out
}

// connectionsOf is the profiles a page states, each with the plugins of every
// block that names it, since a page that takes one need at a time states one
// environment over several blocks and its tiles and roles name the whole of it.
func connectionsOf(t *testing.T, examples []configExample) map[string]config.Profile {
	t.Helper()
	out := map[string]config.Profile{}
	for _, ex := range examples {
		for name, p := range ex.cfg.Profiles {
			whole, ok := out[name]
			if !ok {
				whole = config.Profile{Plugins: map[string]config.Connection{}}
			}
			for key, conn := range p.Plugins {
				if _, twice := whole.Plugins[key]; twice {
					t.Errorf("%s: profile %s has a second entry for %s on this page, so its blocks do not merge into one file", ex.at, name, key)
				}
				whole.Plugins[key] = conn
			}
			out[name] = whole
		}
	}
	return out
}

// exampleFileOf writes cfg as a config file of its own and answers its path.
func exampleFileOf(t *testing.T, cfg config.Config) string {
	t.Helper()
	text, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return writeConfigFile(t, string(text))
}

func writeConfigFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// commentedOption is a line that is a key with a `#` in front, which the pages
// say is valid once the `#` and its space are taken off.
var commentedOption = regexp.MustCompile(`(?m)^( *)# ([a-z][A-Za-z0-9_.-]*: .*)$`)

func TestEveryExampleOfTheConfigPagesPassesConfigCheck(t *testing.T) {
	isolate(t)
	reg := documentedRegistry(t)
	check := func(at, text string) {
		stdout, stderr, err := runConfigAt(t, reg, writeConfigFile(t, text), "config", "check", "--output", "json")
		rows := jsonRows(t, stdout)
		for _, row := range rows {
			t.Errorf("%s: `rta config check` names %s", at, squash(strings.Join(row, " ")))
		}
		if err != nil && len(rows) == 0 {
			t.Errorf("%s: `rta config check` failed: %v\n%s", at, err, stderr)
		}
	}
	options := 0
	for _, page := range configExamplePages {
		for _, ex := range configExamples(t, page) {
			check(ex.at, ex.text)
			for _, m := range commentedOption.FindAllStringSubmatchIndex(ex.text, -1) {
				options++
				check(ex.at+" with `"+ex.text[m[4]:m[5]]+"` taken out of its comment",
					ex.text[:m[3]]+ex.text[m[4]:])
			}
		}
	}
	if options < 5 {
		t.Fatalf("found %d commented options, which cannot be right — has their shape changed?", options)
	}
}

func TestEveryTileOfTheConfigPagesIsOneTheDashboardTakes(t *testing.T) {
	isolate(t)
	reg := documentedRegistry(t)
	tiles := 0
	for _, page := range configExamplePages {
		examples := configExamples(t, page)
		path := exampleFileOf(t, config.Config{Profiles: connectionsOf(t, examples)})
		for _, ex := range examples {
			for _, screen := range screenBlocks(ex.cfg) {
				for _, tile := range slices.Concat(screen.d.Tiles, screen.d.Add) {
					tiles++
					at := ex.at + ": " + screen.prefix + ": " + tile.Key()
					_, stderr, err := runConfigAt(t, reg, path, addTileArgs(tile)...)
					if err != nil {
						t.Errorf("%s: `rta dashboard add` refuses the tile: %v\n%s", at, err, stderr)
						continue
					}
					if verr := outsideItsFence(t, reg, tile); verr != nil {
						t.Errorf("%s: the tile draws a refusal: %s — %s", at, verr.Message, verr.Hint)
					}
				}
			}
		}
	}
	if tiles < 30 {
		t.Fatalf("found %d tiles on the pages, which cannot be right — has their shape changed?", tiles)
	}
}

// addTileArgs is the command that adds tile. A tile that states no width is
// given one, since the bare entry of a tile the automatic dashboard has already
// is refused as one it has, which is about the screen and not about the tile.
func addTileArgs(tile config.Tile) []string {
	if tile.Width == 0 {
		tile.Width = config.GridTracks
	}
	args := []string{"dashboard", "add", tile.ID, "--dry-run"}
	for _, key := range slices.Sorted(maps.Keys(tile.With)) {
		values, isList := tile.With[key].([]any)
		if !isList {
			values = []any{tile.With[key]}
		}
		for _, v := range values {
			args = append(args, "--with", fmt.Sprintf("%s=%v", key, v))
		}
	}
	for flag, value := range map[string]string{"profile": tile.Profile, "section": tile.Section, "refresh": tile.Refresh} {
		if value != "" {
			args = append(args, "--"+flag, value)
		}
	}
	for flag, value := range map[string]int{"width": tile.Width, "height": tile.Height} {
		if value != 0 {
			args = append(args, fmt.Sprintf("--%s=%d", flag, value))
		}
	}
	return args
}

// outsideItsFence is what a tile pinned to a profile draws in place of its
// answer when its inputs leave what the profile's `only:` reaches, which
// `rta dashboard add` does not ask.
func outsideItsFence(t *testing.T, reg *registry.Registry, tile config.Tile) *view.Error {
	t.Helper()
	if tile.Profile == "" {
		return nil
	}
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := reg.Capability(tile.ID)
	for _, ref := range tileRefs(cfg, tile.Profile, tile.ID) {
		conn, verr := profile.Lookup(cfg, c, ref, withTrust{reg})
		if verr != nil {
			return verr
		}
		if verr := profile.Fenced(ref, conn, c, plugin.Inputs{Caller: tile.With}, os.LookupEnv, plugin.SurfaceTUI); verr != nil {
			return verr
		}
	}
	return nil
}

func TestEveryRoleOfTheConfigPagesIsOneThatIssues(t *testing.T) {
	isolate(t)
	reg := documentedRegistry(t)
	roles := 0
	for _, page := range configExamplePages {
		examples := configExamples(t, page)
		profiles := connectionsOf(t, examples)
		for _, ex := range examples {
			if len(ex.cfg.Roles) == 0 {
				continue
			}
			path := exampleFileOf(t, config.Config{Profiles: profiles, Roles: ex.cfg.Roles})
			for _, name := range slices.Sorted(maps.Keys(ex.cfg.Roles)) {
				roles++
				stdout, stderr, err := runConfigAt(t, reg, path, "grant", "issue", name, "--dry-run", "-o", "json")
				if err != nil {
					t.Errorf("%s: `rta grant issue %s` refuses the role: %v\n%s", ex.at, name, err, stderr)
					continue
				}
				if _, notes, warned := strings.Cut(issueSummary(t, stdout), "\n"); warned {
					t.Errorf("%s: `rta grant issue %s` warns of the role: %s", ex.at, name, notes)
				}
			}
		}
	}
	if roles < 4 {
		t.Fatalf("found %d roles on the pages, which cannot be right — has their shape changed?", roles)
	}
}

// issueSummary is what a dry run of `rta grant issue` says before its table:
// one line that counts the grants, and a line under it for each thing about them
// to think twice of, a window longer than a grant lasts or a line that covers a
// whole plugin.
func issueSummary(t *testing.T, out string) string {
	t.Helper()
	var page struct {
		Items []struct {
			ID   string `json:"id"`
			View struct {
				Body string `json:"body"`
			} `json:"view"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		t.Fatalf("a page was expected, got %q: %v", out, err)
	}
	for _, item := range page.Items {
		if item.ID == "role" && item.View.Body != "" {
			return item.View.Body
		}
	}
	t.Fatalf("the dry run says nothing of the role: %s", out)
	return ""
}
