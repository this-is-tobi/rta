// Package config loads rta's configuration. Zero config is a valid config:
// everything works without a file, and `rta config set` and `rta config edit`
// write one when the user wants persistent choices.
//
// Loading is deliberately small — goccy-yaml, already a dependency, plus the
// RTA_* environment overrides — and stays so on purpose: the file's shape is
// the product's own, its precedence rules are stated in this package where a
// reader can check them, and a layering framework would decide those rules
// for it.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/shellquote"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Tile configures one dashboard pane: a capability and optional inputs.
type Tile struct {
	ID   string         `yaml:"id" json:"id"`
	With map[string]any `yaml:"with,omitempty" json:"with,omitempty"`
	// Profile pins the tile to one configured connection — `prod`, or
	// `staging/analytics` for a labeled instance — the way --profile does on
	// the CLI. Empty, the tile follows whatever environment is switched on,
	// which is what every tile did before this field existed and is still
	// right for a tile about *here*: switch to staging and the pg tile is
	// about staging. Named, the tile is about that connection whatever is
	// switched on, which is what lets one capability sit on the dashboard
	// twice, once per cluster, with the name on each tile.
	//
	// A field of its own rather than a key under With, because a profile is
	// the host's question and not the capability's: With fills declared
	// inputs, and nothing declares an input called profile. A `profile:`
	// written under `with:` reached the handler as a key it never read, so
	// the tile refreshed against the switched-on environment regardless —
	// while enter on that same tile, which goes through the form's own
	// picker, ran against the named one. The screen and the page disagreed
	// about where the numbers came from, in the direction that hides it.
	Profile string `yaml:"profile,omitempty" json:"profile,omitempty"`
	// Width is how many twelfths of the screen this tile is wide: 12 is the
	// whole row, 6 half of it, 4 a third, 3 a quarter. A demand, which beats
	// what the capability's own MinWidth works out to; the same key on a
	// section and on the screen states the width of the tiles under it, as a
	// default that yields to a capability's minimum. 0 leaves it to them, and to
	// the terminal's width, which is right almost always — this is for the
	// person who wants their task list twice as wide as everything else because
	// that is the one they read. Held to what a tile can be drawn in at the width
	// of the terminal (see GridTracks).
	Width int `yaml:"width,omitempty" json:"width,omitempty"`
	// Height is how many lines tall the tile's box is, borders included. 0 leaves
	// it to what the tile has to say, up to ten lines or half of what the screen
	// has for tiles, and up to twenty where the screen has lines to spare. A
	// number is the height of the tile whatever it has to say, held to the screen,
	// and of no other: the ones beside it and under it keep theirs. The same key,
	// the same reading, on a section and on the screen (see MinHeight, MaxHeight).
	Height int `yaml:"height,omitempty" json:"height,omitempty"`
	// Section is the group this tile is drawn in, under a header that folds:
	// `databases`, `staging`. Empty, the tile is in none, which is what every
	// tile was before this field existed and still draws exactly as it did. An
	// entry that expands into several panels is in the section this names for
	// all of them, or in its own automatic one when it names none (sections.go).
	//
	// Not part of Key. The section is where the tile sits, not which tile it is,
	// so two entries that differ only in it are one tile to `order:`, to `rm` and
	// to a second `add`, which replaces the entry — and so moves it to the section
	// it now names, or out of every section when it names none.
	Section string `yaml:"section,omitempty" json:"section,omitempty"`
	// Refresh is how often this tile is re-run: `30s`, `5m`, `1h`. The same key
	// on a section and on the dashboard states the default for the tiles under
	// it, and the nearest one wins (ParseRefresh, plugin.ClampPace). Empty
	// leaves it to the section, then the screen, then the capability.
	Refresh string `yaml:"refresh,omitempty" json:"refresh,omitempty"`
	// Ask makes the tile one that never runs by itself: it offers the capability,
	// and enter opens its form with what With states already in it. It is how a
	// capability that has to be told something, http.get and its url, is on the
	// dashboard at all, since a tile that runs on a timer has nobody to ask.
	//
	// Stated, and not concluded from an input that is missing: an entry that forgot
	// its `with:` would otherwise become a tile that quietly never shows anything,
	// where it is refused by name today. Refresh does nothing beside it, which
	// `rta config check` says.
	//
	// Not part of Key, for Section's reason: it is how the tile runs and not which
	// tile it is.
	Ask bool `yaml:"ask,omitempty" json:"ask,omitempty"`
}

// Key is how Order refers to a tile and how `rta dashboard rm` addresses
// one: the capability alone, or capability@profile for a tile pinned to a
// connection. Two tiles of one capability against two profiles are two
// keys, which is what lets each be moved and removed on its own. Two
// entries that share a key — the same capability against the same
// connection, differing only in With — are one tile to those operations.
func (t Tile) Key() string { return TileKey(t.ID, t.Profile) }

// TileKey spells a tile's key from its parts; see Tile.Key.
func TileKey(id, profile string) string {
	if profile == "" {
		return id
	}
	return id + "@" + profile
}

// AddArgs spells this entry as the arguments `rta dashboard add` takes to
// write it again. The receipts and the TUI's footer name the way back as
// the exact command, and the whole entry has to be in it: one that took an
// automatic tile's place is refused without the --span or --with that made
// it more than that tile. A list-shaped input is one --with per element,
// which is how the flag states a list.
//
// Each argument is one shell word. Joined as they came, a value holding a
// space, a ';' or a '$(' made a line that, pasted, passed a stray argument
// or ran a second command rather than put the tile back, and one holding an
// escape sequence printed as nothing at all.
func (t Tile) AddArgs() string {
	args := []string{t.ID}
	if t.Profile != "" {
		args = append(args, "--profile", t.Profile)
	}
	if t.Width > 0 {
		args = append(args, "--width", strconv.Itoa(t.Width))
	}
	if t.Height > 0 {
		args = append(args, "--height", strconv.Itoa(t.Height))
	}
	if t.Section != "" {
		args = append(args, "--section", t.Section)
	}
	if t.Refresh != "" {
		args = append(args, "--refresh", t.Refresh)
	}
	if t.Ask {
		args = append(args, "--ask")
	}
	keys := make([]string, 0, len(t.With))
	for k := range t.With {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch v := t.With[k].(type) {
		case []any:
			for _, each := range v {
				args = append(args, "--with", fmt.Sprintf("%s=%v", k, each))
			}
		case []string:
			for _, each := range v {
				args = append(args, "--with", k+"="+each)
			}
		default:
			args = append(args, "--with", fmt.Sprintf("%s=%v", k, v))
		}
	}
	for i, arg := range args {
		args[i] = shellquote.Arg(arg)
	}
	return strings.Join(args, " ")
}

// AddCommand is the `rta dashboard add` line that puts this entry back where it
// was: AddArgs, and the view it was written to when that is not the dashboard:
// block ("" for the block). It is the one place the way back is spelled, for the
// receipt `rta dashboard rm` prints and for the note H leaves in the TUI, so that
// a field the entry gains cannot be in one of them and not the other.
func (t Tile) AddCommand(view string) string {
	line := "rta dashboard add " + t.AddArgs()
	if view != "" {
		line += " --view " + shellquote.Arg(view)
	}
	return line
}

// Dashboard configures the landing screen.
//
// With none of these set the dashboard builds itself: one tile per
// registered plugin, so nothing a plugin offers is invisible — including
// plugins installed later. Hidden, Order and Add adjust that automatic set
// without freezing it, which is why they are separate from Tiles: a plugin
// added next month still appears. Tiles is the escape hatch for people who
// want to state the whole dashboard themselves, and it replaces the
// automatic set entirely.
type Dashboard struct {
	// Tiles states the dashboard exactly. When set, Hidden and Order are
	// not consulted — the list is already both — and Add is appended after
	// it, though a person stating the dashboard can as well write a pinned
	// tile into this list directly.
	Tiles []Tile `yaml:"tiles,omitempty" json:"tiles,omitempty"`
	// Add joins named tiles to the automatic set. It is how a capability
	// the automatic dashboard leaves out gets on screen — every kube, pg,
	// s3 and vault capability declines to run unasked, and an entry here is
	// the asking — and how one capability appears more than once, each
	// entry pinned to its own Profile. Removing the entry is what takes such
	// a tile down: Hidden is about the automatic set, and an entry somebody
	// wrote is not hidden but withdrawn. `rta dashboard add` and `rm` write
	// this list; so does the TUI.
	Add []Tile `yaml:"add,omitempty" json:"add,omitempty"`
	// Hidden lists what to leave off the screen: a capability ID, which
	// hides an automatic tile and every panel it expanded into, or a tile
	// key (Tile.Key), which hides that one panel of an entry that expanded
	// into several connections. An added entry is withdrawn, not hidden.
	Hidden []string `yaml:"hidden,omitempty" json:"hidden,omitempty"`
	// Order lists tile keys (Tile.Key) to place first, in this order.
	// Anything not named keeps its natural position after them.
	Order []string `yaml:"order,omitempty" json:"order,omitempty"`
	// Width is the width, in twelfths of the screen, of every tile that states
	// none and whose section states none: 6 draws two to a row, 4 three, 3 four.
	// 0 leaves each tile to its capability and to the terminal, which is what
	// almost everybody wants: the dashboard was two columns at every size, so a
	// 200-cell terminal drew two 100-cell tiles of a six-line summary and called
	// it a screen. The same key, in the same words, on a section and on a tile.
	Width int `yaml:"width,omitempty" json:"width,omitempty"`
	// Height is the height of every tile that states none and whose section
	// states none, in lines; 0 is each tile's own. The same key as on a tile.
	Height int `yaml:"height,omitempty" json:"height,omitempty"`
	// Refresh is the pace of every tile that states none and whose section
	// states none: `30s`, `5m`. Empty leaves each tile at its capability's own
	// (plugin.Capability.Pace). The same key, in the same words, on a section
	// and on a tile.
	Refresh string `yaml:"refresh,omitempty" json:"refresh,omitempty"`
	// Sections states, by name, how each section the tiles name starts out and
	// how wide it draws (DashboardSection). A tile is in a section by saying so
	// (Tile.Section), or by being one of the panels an entry expanded into; this
	// is only the state of the group, so it is read for the names that have tiles
	// and an entry that names none is the one `rta config check` reports.
	Sections map[string]DashboardSection `yaml:"sections,omitempty" json:"sections,omitempty"`
	// Views are named arrangements of the same fields, each a whole
	// dashboard of its own, and a profile links some (Profile.Dashboard): the
	// screen that is drawn while it is switched on. A profile can also write
	// its screen in its own entry, which is a view named after the profile and
	// is not in this map. See views.go.
	Views map[string]View `yaml:"views,omitempty" json:"views,omitempty"`
}

// Config is the persisted configuration.
type Config struct {
	// Output is the default --output format when the flag is not given.
	Output string `yaml:"output,omitempty" json:"output,omitempty"`
	// Confine is how plugin processes are confined beyond what the platform
	// does by default. "strict", the one value, holds each plugin on Linux to
	// what it needs — the system, a temporary directory of its own, its own
	// binary, the tools on its PATH outside the home directory and the
	// credential locations `rta plugin access add` gave it — with Landlock, and
	// refuses to start a plugin where the kernel cannot
	// (pluginhost.ResolveAllowing).
	// macOS confines every plugin with its deny list either way.
	//
	// A layer can set it and none can unset it: a file that does not state
	// it leaves what another states, and strict is the only word it takes.
	Confine string `yaml:"confine,omitempty" json:"confine,omitempty"`
	// Kubeconfig is the kubeconfig files a plugin granted the kubeconfig need
	// reads, merged in this order as KUBECONFIG merges them. Unset, it reads
	// what $KUBECONFIG names where rta was started, and kubectl's own
	// ~/.kube/config when that is unset too (pluginhost.KubeconfigFiles).
	//
	// A key of rta's rather than an environment variable crossing on its own:
	// the plugin environment is an allowlist (pluginhost.allowedEnv), and a
	// server an agent starts inherits whatever shell started the agent, so the
	// cluster a plugin reaches was decided by whichever terminal it happened
	// to be. Only a file somebody named can set it (TrustedKubeconfig): a
	// kubeconfig runs the exec credential helper it names, so one chosen by a
	// working directory's .rta.yaml is a program chosen by that directory.
	Kubeconfig []string  `yaml:"kubeconfig,omitempty" json:"kubeconfig,omitempty"`
	Dashboard  Dashboard `yaml:"dashboard,omitempty" json:"dashboard,omitempty"`
	// Hooks is how much of the record of what the AI CLIs reported to their
	// hooks is kept. Honoured only from a file somebody named (TrustedHooks).
	Hooks Hooks `yaml:"hooks,omitempty" json:"hooks,omitempty"`
	// Plugins holds each plugin's own settings, so an operator states a
	// connection once instead of retyping it on every invocation.
	//
	// The key is not a namespace. It is a namespace for a built-in and
	// `<namespace>@<digest>` for anything on $PATH, because a plugin's
	// namespace is something the plugin declares about itself and $PATH order
	// decides who gets to declare it first. internal/pluginconf carries the
	// whole argument and does the matching; this is untyped here because what
	// a key means is decided by the capability that declared it, and rta must
	// not need to know a plugin's schema in order to hand it its own file.
	Plugins map[string]map[string]any `yaml:"plugins,omitempty" json:"plugins,omitempty"`
	// Logins is the servers a person agreed their own calls of a plugin act with
	// another program's login on: gh's for github, glab's for gitlab. The key is
	// the plugin's as Plugins spells it, artifact pin and all, and the value is
	// the servers by the name the program signs in to them under.
	//
	// The program is not in it. There is one for each plugin, in a table of
	// rta's (plugin.LoginProgram), so that no file can choose what rta runs; the
	// server is, because it is what the person said yes to. Honoured only from a
	// file somebody named, and for what a person runs and never an agent
	// (internal/ownlogin).
	Logins map[string][]string `yaml:"logins,omitempty" json:"logins,omitempty"`
	// Profiles are named connections an operator switches between with
	// --profile and issues agent grants against, keyed by profile name.
	//
	// Top level, and deliberately NOT under Plugins. The TUI's plugin-config
	// form writes a namespace's section back wholesale, so a profiles block
	// living inside one would be deleted the first time somebody edited that
	// plugin's config — and the deletion fails *open* for a connection: pg
	// falls back to its declared localhost:5432 while a credential still
	// resolves, so "connect to prod" silently becomes "connect to whatever is
	// on localhost, with the prod password". The placement is a security
	// constraint rather than tidiness.
	Profiles map[string]Profile `yaml:"profiles,omitempty" json:"profiles,omitempty"`
	// Theme overrides the built-in palette. Keys are the names
	// internal/render/theme.Fields lists ("primary", "good", "label", …),
	// each a "#rrggbb" string — and "status", the one entry that is a choice
	// among the words theme.GradeModes lists and not a colour: how much of the
	// colour that grades is drawn.
	//
	// Untyped for the same reason Plugins is: what a key means and whether a
	// value is valid is internal/render/theme's decision (Apply for this block,
	// Resolve for the layers a profile's own block joins), not this
	// package's, and config stays the leaf package it already was — loaded
	// before anything has decided whether this run even has a renderer to
	// color, and read by `rta mcp serve` too, which colors nothing at all.
	Theme map[string]string `yaml:"theme,omitempty" json:"theme,omitempty"`
	// Roles are the operator's own bundles for `rta grant issue`: a name,
	// a list of grant lines, a default duration. A role here is the
	// operator's word for something they would otherwise type line by
	// line; the team's live in the policy file beside the ceiling that
	// bounds them. See internal/role.
	Roles map[string]Role `yaml:"roles,omitempty" json:"roles,omitempty"`

	// trusted records that this file is one somebody named, rather than the
	// ./.rta.yaml fallback. Unexported and set by the loader, exactly as
	// Profile.trusted is: a config file must not be able to declare itself
	// trustworthy, so `trusted: true` in a hostile file is an unclaimed key
	// rather than a self-issued grant.
	//
	// On the file rather than per block, because provenance is a fact about
	// the file. LoadFile asks once and three readers get the same answer:
	// profiles (internal/profile's Lookup and Check), plugin sections
	// (internal/pluginconf.Resolve) and the dashboard (TrustedDashboard
	// below). Stamping each block separately is how the second one came to be
	// forgotten for a whole release.
	trusted bool
}

// Role is what one `rta grant issue` issues: grant lines in the grammar
// `rta grant allow` parses, and how long the grants last unless the
// operator says otherwise. Adding one to a file grants nothing — a person
// issues it, under the guard where there is one, and the ceiling caps each
// line; what it saves is one prompt per line.
type Role struct {
	Grants []string `yaml:"grants" json:"grants"`
	TTL    string   `yaml:"ttl,omitempty" json:"ttl,omitempty"`
	// Agent is who this role is issued to when `grant issue` is not told:
	// the morning's --agent, written once. Honoured from the operator's own
	// config only — a policy file naming a principal is refused, because
	// which agent receives a list is the one allow-shaped decision a
	// repository edit must not make.
	Agent string `yaml:"agent,omitempty" json:"agent,omitempty"`
}

// Trusted reports whether this configuration came from a path somebody named.
func (c Config) Trusted() bool { return c.trusted }

// Stamp returns p carrying this file's provenance, as the loader stamps every
// profile it reads from it.
//
// For a profile built in memory to be written into c: `rta profile set
// --dry-run` reports the card of a profile nothing wrote, and a new one is a
// zero Profile, untrusted, so the preview named a working-directory file
// beside a write that is honoured. The answer has to come from a Config the
// loader stamped rather than from a bool the caller passes, or any caller
// could assert what the unexported field exists to keep from being asserted.
func (c Config) Stamp(p Profile) Profile {
	p.trusted = c.trusted
	return p
}

// ConfineStrict is the one word confine: takes.
const ConfineStrict = "strict"

// StrictConfinement says whether the file asks for strict confinement, and
// refuses a confine: that is not a word it takes.
//
// **Because a misspelt confine: ran every plugin unconfined.** The launch asked
// "is it strict" and nothing else, so `confine: Strict` or `confine: stric` —
// typed by hand, or in a drop-in somebody else keeps — was a file asking for
// confinement that Linux read as not asking, with nothing anywhere saying so,
// while `rta config set` refused the same word. A security setting that does
// not read must not fail open: the launch refuses it as it refuses a file that
// does not load, since either may be the file that asks (pluginhost).
func (c Config) StrictConfinement() (bool, *view.Error) {
	switch c.Confine {
	case "":
		return false, nil
	case ConfineStrict:
		return true, nil
	}
	return false, view.Errorf("config.confine", "confine: %q in %s is not a confinement rta knows",
		c.Confine, Where("confine", "")).
		WithHint("confine takes " + ConfineStrict + " — or remove the key, and plugins are confined as the platform confines them")
}

// TrustedKubeconfig is the kubeconfig: key with a leading ~ expanded, and
// nothing when the file is the working-directory fallback rather than one
// somebody named (Config.Kubeconfig says why).
func (c Config) TrustedKubeconfig() []string {
	if !c.trusted {
		return nil
	}
	out := make([]string, 0, len(c.Kubeconfig))
	for _, p := range c.Kubeconfig {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, plugin.ExpandHome(p))
		}
	}
	return out
}

// TrustedDashboard is the arrangement to actually draw: the stated one when
// somebody named this config file, and the empty one otherwise — which is not
// a blank screen but the automatic dashboard, one tile per registered plugin,
// exactly what a machine with no dashboard: block already gets.
//
// buildTiles already refuses a tile that is not plugin.Read, because a tile
// runs on load and again on a timer with no form and no confirmation. But
// http.get IS Read and takes a caller-chosen URL, so `{id: http.get, with:
// {url: …}}` in a cloned repository's ./.rta.yaml is a beacon that starts the
// moment somebody opens the TUI in that directory. `hidden:` is the same
// hazard pointed the other way, and is why this refuses the whole block
// rather than only `tiles:`: it can take the agent tile off the screen, and
// that tile is where a person notices a parked consent request before its
// clock runs out.
func (c Config) TrustedDashboard() Dashboard { return c.TrustedDashboardFor("") }

// Path returns the config file location. RTA_CONFIG overrides it (tests,
// portable setups).
func Path() string { return paths.ConfigFile() }

// writtenTwice finds the key in the parser's sentence about one that is there
// already.
var writtenTwice = regexp.MustCompile(`"([^"]*)" already defined`)

// parseHint turns the YAML parser's own message into a next step.
//
// A repeated mapping key earns its own sentence because the general advice is
// wrong for it: the file is not corrupt, and starting it over would throw away
// every profile in it to fix one duplicated line.
//
// It is also the one parse error rta's own writers cannot produce — a
// profile's plugins: block is a Go map, so marshalling it can only ever emit a
// key once. Reaching this means the file was edited by hand, and in practice
// for one of two reasons. A key was added without seeing that it was there
// already; or a connection, which is keyed by plugin namespace and pin, was
// copied to add a second database of the same kind, and its `pg@<digest>:`
// collides with the first instead of joining it. The second is told by the pin
// in the key, and gets the name that keeps two connections apart: saying so is
// the difference between a fix and an afternoon.
func parseHint(err error) string {
	if twice := writtenTwice.FindStringSubmatch(err.Error()); twice != nil {
		if plugin, _, pin := SplitKey(twice[1]); pin != "" {
			return fmt.Sprintf("two connections of one plugin are told apart by a name after the plugin's own: "+
				"write the second as `%s/<name>@%s`", plugin, pin)
		}
		return "a key stands once in its block: keep one of the two, or put what both hold under one"
	}
	return "fix it — `rta config edit` opens the file and says what is wrong when you save; `rta config schema` lists every key it reads"
}

// maxConfigBytes is far beyond any configuration an operator writes by hand and
// short of what a file put there to exhaust memory would be.
const maxConfigBytes = 8 << 20

// LoadFile reads the config file and the drop-ins beside it (missing file =
// defaults), without applying environment overrides. Anything that reads the config in order to
// write it back must start here: Load would fold this session's RTA_* into
// the value, and saving that would bake one shell's environment into the
// file for every future run.
func LoadFile() (Config, error) {
	// Every file is capped and opened without waiting: the config file is the
	// operator's, but the working-directory fallback is whatever a directory
	// somebody else filled holds, and a named pipe there held every command for
	// good. No file is zero-config mode, and a stack of nothing is the zero
	// Config.
	s, err := readStack()
	if err != nil {
		return Config{}, err
	}
	return s.merged(), nil
}

// ReadText is the config file's bytes as the loader reads them, capped and
// opened without waiting, and nil when there is no file. What `rta config edit`
// and `rta config check` hold the file to is this text, not a reading of it.
func ReadText() ([]byte, error) { return ReadFile(Path()) }

// ReadFile is the text of the file at path as the loader reads it — a config
// file or one of its drop-ins — and nil when there is none.
func ReadFile(path string) ([]byte, error) {
	data, err := readFile(path)
	switch {
	case os.IsNotExist(err):
		return nil, nil
	case err != nil:
		return nil, view.Errorf("config.unreadable", "reading %s: %v", path, err)
	}
	return data, nil
}

// byteOrderMark is what some editors put in front of a UTF-8 file. The YAML
// decoder keeps it as part of the first key, so `output: json` behind one is a
// key named "\ufeffoutput" that nothing reads and that prints exactly like the
// one that was meant.
const byteOrderMark = "\ufeff"

// trimBOM is text without a byte-order mark at its start.
func trimBOM(data []byte) []byte { return bytes.TrimPrefix(data, []byte(byteOrderMark)) }

// readFile is the file at path as every reader here sees it: capped, opened
// without waiting, and without a byte-order mark, so the text a writer compares
// and splices is the text the loader read.
func readFile(path string) ([]byte, error) {
	data, err := atomicfile.ReadCapped(path, maxConfigBytes)
	return trimBOM(data), err
}

// Parse reads configuration text as the loader reads the file: the same
// refusals, the same stamping of where it came from, the same errors naming
// the config path. It is what `rta config edit` holds the editor's result to
// before anything of it reaches the file, so a save that would have broken
// every later command is refused while the person is still looking at it.
func Parse(data []byte) (Config, error) { return parse(Path(), data) }

// Validate is data as the text of the file at path — the config file or one of
// its drop-ins, an existing one or a new one — read together with the others as
// they are now: the same refusals as Parse, and the one Parse cannot make, that
// a unit data states is not stated by another file too. What `rta config edit`
// holds the editor's result to, so that a save that would have made every later
// command fail with config.duplicate is refused while the person is still
// looking at it.
func Validate(path string, data []byte) (Config, error) {
	cfg, err := parse(path, data)
	if err != nil {
		return cfg, err
	}
	if _, err := readStackWith(path, data, cfg, true); err != nil {
		return cfg, err
	}

	return cfg, nil
}

// Together is the configuration every file states together, with the file at
// path taken to hold data: what a question that is about one file but has its
// answer in another is asked of. Whether a profile's view is stated is that
// kind of question — the profile is in a drop-in, the view in the config file —
// and read from the profile's own file alone it is "not stated" for every view
// that is anywhere else.
func Together(path string, data []byte) (Config, error) {
	cfg, err := parse(path, data)
	if err != nil {
		return cfg, err
	}
	s, err := readStackWith(path, data, cfg, true)
	if err != nil {
		return cfg, err
	}
	return s.merged(), nil
}

// parse reads the configuration text of the file at path, naming that file in
// what it refuses.
func parse(path string, data []byte) (Config, error) {
	var cfg Config
	data = trimBOM(data)
	// One parse of the text, which the anchor check, the decode and the read
	// of the raw profiles below all decode from. Each used to parse the same
	// bytes again, and three parses of every file were most of what a load
	// cost: about half of it goes with the two that are gone.
	var body ast.Node
	if len(data) > 0 {
		var err error
		if body, err = yamlguard.Parse(data); err != nil {
			return cfg, view.Errorf("config.invalid", "parsing %s: %v", path, err).
				WithHint(parseHint(err))
		}
		if yamlguard.NodeToValue(body, &cfg) != nil {
			return cfg, refuseWrongValue(path, body)
		}
	}
	// Stamped here, once, rather than asked at each point of use: a file that
	// came from the working-directory fallback carries trusted=false for the
	// rest of its life, and nothing downstream has to remember to check where
	// the file was. The field is unexported so the answer can only come from
	// this line — a config file cannot declare itself trustworthy.
	//
	// Outside the profiles branch, because provenance is a fact about the
	// file rather than about one block. Scoping it to profiles is precisely
	// what left `plugins:` and `dashboard:` honoured from a file nobody
	// named.
	cfg.trusted = trustedPath()
	if len(cfg.Profiles) > 0 {
		// Read back the raw profiles block to find keys no field claimed.
		// goccy drops an unrecognised key without a word, and a profile is
		// where that costs the most: `plguin: pg` is one keystroke from a
		// working profile and otherwise indistinguishable from one.
		var raw struct {
			Profiles map[string]map[string]any `yaml:"profiles"`
		}
		_ = yamlguard.NodeToValue(body, &raw)
		for name, p := range cfg.Profiles {
			p = cfg.Stamp(p)
			p.unknown = unclaimed(raw.Profiles[name], profileKeys)
			// One level down as well: `set:` and `secrets:` are keys of a plugin's
			// entry and not of the profile, so which of the two a stray one is in
			// decides what it is told.
			nested, _ := raw.Profiles[name]["plugins"].(map[string]any)
			for key, conn := range p.Plugins {
				fields, _ := nested[key].(map[string]any)
				conn.unknown = unclaimed(fields, connectionKeys)
				// `set:` and `only:` take a key as a plugins: section does,
				// flat or nested, and hold it flat from here on, so every
				// reader of a connection looks a key up one way.
				conn.Set, conn.twice = flatBlock(conn.Set, "set", nil)
				conn.Only, conn.twice = flatBlock(conn.Only, "only", conn.twice)
				p.Plugins[key] = conn
			}
			cfg.Profiles[name] = p
		}
	}
	return cfg, nil
}

// Load reads the config file and applies env overrides. Precedence:
// flags > env (RTA_*) > file > defaults; the flag layer is cobra's,
// everything else is resolved here.
//
// The overrides apply over a file that does not parse too, beside its error.
// The CLI carries on without a broken file rather than refusing to start, and
// it used to carry on without the environment as well: `RTA_OUTPUT=json`
// answered a script in pretty prose whenever the file had a typo in it. Every
// other caller stops at the error, so what comes back with it is only ever
// read by the one that does not.
func Load() (Config, error) {
	r, err := Read()
	return r.Config(), err
}

// Reading is one read of the configuration's files, for a caller that asks
// more than one question of them: what they state together (Config), and
// which of their keys rta does not read (Check).
//
// It exists for the CLI's startup. Every file is parsed twice over in a read,
// and once more for Check, and a command run at a terminal read the whole set
// for its tree, again for the notice about ignored keys, and again for each
// step that looked at the environment switched on — four reads of one set of
// files in one process that had read them already. A Reading is not a cache:
// it is the files as they were when it was made, held by whoever made it, and
// a process that lives long enough for them to change (the TUI, `rta mcp
// serve`) reads them again rather than keep one. Loader is the one reader
// that keeps anything, and what it keeps is a parse of bytes it reads again
// every time.
type Reading struct{ s *stack }

// Read reads the configuration's files once. A set that does not read is an
// error and a Reading whose Config is the zero one, as LoadFile's is.
func Read() (Reading, error) {
	s, err := readStack()
	if err != nil {
		return Reading{}, err
	}
	return Reading{s: s}, nil
}

// Config is what Load answers for these files: what they state together, with
// the environment's overrides laid over it, a reading that failed included.
func (r Reading) Config() Config {
	var cfg Config
	if r.s != nil {
		cfg = r.s.merged()
	}
	if out := os.Getenv("RTA_OUTPUT"); out != "" {
		cfg.Output = out
	}
	return cfg
}

// lockFile is the sentinel beside the config file, named after the file
// rather than the directory so that RTA_CONFIG pointing somewhere else does
// not queue behind the default path.
const lockFile = ".lock"

// Mutate applies f to the configuration under a lock and writes the result,
// so a read-modify-write cannot lose another writer's.
//
// **Every writer has to use this, and the reason is measured.** Config was
// first edited by nine places — five in the profile forms, the plugin and theme
// forms, the dashboard arrangement, and the first-run setup, which no longer
// writes it — and each of them was doing
// LoadFile, mutate, Write with nothing in between stopping a second writer
// from doing the same and one of them silently losing. That was survivable
// while every writer was a keystroke in a form: a person cannot press two
// keys in two processes at once.
//
// `rta profile set` ends that. It is built to be scripted, and a script that
// states four environments states them in parallel as readily as in sequence.
// Eight concurrent writes to one config lost between one and three of them on
// three runs out of five, with all eight reporting success — which for this
// file means a profile an operator believes exists, and therefore a
// `--profile staging` that quietly reaches the base configuration instead.
//
// The identical shape has been fixed twice already, in internal/grant and in
// builtin/kv, and internal/filelock exists because of it. This is the third
// resource to need it, and it takes that same lock rather than growing a
// third copy of the argument.
//
// f receives the file as it is *now*, never a copy read earlier, and returns
// what to write plus whether to write it — so a caller that decides mid-edit
// to refuse returns false, nothing is written, and the lock is still released
// on the ordinary path.
func Mutate(f func(Config) (Config, bool)) error {
	release, err := lock()
	if err != nil {
		return err
	}
	defer release()

	// The files, not Load: Load folds this session's RTA_* over them, and
	// writing that back would bake one shell's environment into the file for
	// every future run. f is handed what the files state together, and a write
	// goes back to the file that states each unit (layers.go), so a profile in
	// a drop-in is edited in the drop-in and nothing of one is copied into the
	// config file.
	s, err := readStack()
	if err != nil {
		return err
	}
	next, save := f(s.merged())
	if !save {
		return nil
	}
	return s.writeBack(next)
}

// lock serializes access to the config file.
func lock() (func(), error) {
	path := Path()
	release, err := filelock.Acquire(filepath.Join(filepath.Dir(path), filepath.Base(path)+lockFile),
		filelock.DefaultStale, filelock.DefaultRetry, filelock.DefaultTimeout)
	if err != nil {
		return nil, filelock.Failed(err, "config.lock", "acquiring the config file lock")
	}
	return release, nil
}

// Write replaces the whole file with cfg, under the same lock.
//
// **This is not the writer to reach for.** It states the entire config, so a
// caller that read the file, changed part of it and calls this has already
// lost whatever another writer did in between — a lock cannot help with a
// value decided before it was taken. Everything that modifies part of the
// configuration goes through Mutate, and no production caller is left here;
// what remains are tests and any caller genuinely stating the whole file with
// nothing to merge.
//
// It takes the lock regardless, so such a caller cannot interleave with a
// Mutate already in flight and truncate its result.
func Write(cfg Config) error {
	release, err := lock()
	if err != nil {
		return err
	}
	defer release()
	return write(cfg)
}

// write persists cfg to Path(), creating parent directories. Atomically: the
// dashboard saves the arrangement on every tile move, so this is the file rta
// rewrites most often and the one a torn write would cost the user a
// `config.invalid` on every subsequent run.
//
// The file is not marshalled afresh. What the person typed into it — comments,
// the order of their keys, the blocks nothing changed, keys rta does not know —
// is theirs, and a write that dropped it made the file unsafe to annotate. See
// render for how the text that is already there is kept.
func write(cfg Config) error {
	path := Path()
	// A missing file is a new one. Anything else that stops it being read is
	// reported rather than written over: LoadFile has just failed the same way
	// for every caller that reads before it writes.
	old, err := readFile(path)
	if err != nil && !os.IsNotExist(err) {
		return view.Errorf("config.unreadable", "reading %s: %v", path, err)
	}
	data, err := render(old, cfg)
	if err != nil {
		var verr *view.Error
		if errors.As(err, &verr) {
			return verr
		}
		return view.Errorf("config.encode", "encoding config: %v", err)
	}
	if err := persist(path, old, data); err != nil {
		return err
	}
	if len(bytes.TrimSpace(old)) == 0 && bytes.Contains(data, []byte("$schema="+SchemaFile)) {
		ensureSchemaFile(filepath.Dir(path))
	}
	return nil
}

// ReplaceAt puts edited in place of the text of the file at path, the config
// file or one of its drop-ins, provided the file still holds original — what
// `rta config edit` read before it handed the file to an editor. The editor
// stays open for as long as a person looks at it, and a `rta profile set`
// that landed in the meantime is not the editor's to undo: the answer is a
// refusal, naming the way to start again from what is there.
//
// Under the same lock every other writer takes, and held for the compare and
// the write alone, never across the editor: serialising every writer behind a
// person reading their file is a worse regression than the race it closes.
// edited is validated by the caller (Parse); nothing here judges it.
func ReplaceAt(path string, original, edited []byte) error {
	release, err := lock()
	if err != nil {
		return err
	}
	defer release()

	current, err := readFile(path)
	if err != nil && !os.IsNotExist(err) {
		return view.Errorf("config.unreadable", "reading %s: %v", path, err)
	}
	if !bytes.Equal(current, original) {
		return view.Errorf("config.conflict", "%s changed while the editor was open", path).
			WithHint("nothing was written — run `rta config edit` again to start from the file as it is")
	}
	return persist(path, current, edited)
}

// writeTarget is the file a write to path lands in: path itself, or the file a
// symlink at path points to.
//
// The config is the one file rta keeps that people put in a dotfiles
// repository, linked into place by stow or chezmoi. An atomic write is a
// rename over the name, and a rename over a symlink replaces the link: the
// repository's copy stopped changing and the next checkout of it would have
// put the old text back over what `rta config set` wrote. Only a link that
// resolves to a regular file is followed; anything else is written where it
// is, as it was before.
//
// Not for the working-directory fallback, which is a file somebody else's
// directory chose: a link there is a way to have rta write YAML over any
// file its user can, and that file is read as untrusted for the same reason.
func writeTarget(path string) string {
	if !trustedPath() {
		return path
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		return path
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
		return path
	}
	return target
}

// persist writes data as the file at path, whose present text is old.
func persist(path string, old, data []byte) error {
	// Owner-only, the same as the data directory: this directory holds the
	// names of every environment, the `secrets:` references that point at
	// them, and remotes.yaml beside it — and plugin confinement already
	// denies it to plugins for exactly that reason (internal/pluginhost's
	// tier1). An existing directory keeps whatever mode it has.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return view.Errorf("config.mkdir", "creating %s: %v", filepath.Dir(path), err)
	}
	if bytes.Equal(data, old) {
		return nil
	}
	// A rewrite must not change a file's permissions, so an existing config
	// keeps whatever mode it has; a new one gets the mode rta has always
	// asked for.
	perm := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	if err := atomicfile.Write(writeTarget(path), data, perm); err != nil {
		return view.Errorf("config.write", "writing %s: %v", path, err)
	}
	return nil
}
