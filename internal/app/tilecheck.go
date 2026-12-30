package app

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/tui"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a screen states that is no tile, or a tile that would show a refusal in place of
// what it is for: the one place `rta config check` and `rta doctor` ask.
//
// An entry that names no tile is left out of the dashboard without a word, since one file
// is read on machines that differ in what they have installed. So the screen lacks what
// the file states, and nothing on it says so (entryProblems). A tile that is there and
// cannot run says so where it is drawn, which is the day somebody looks at that screen
// (refusedTiles).

// screenBlock is one screen a configuration states: the dotted path it is written
// under, the name the commands know it by ("" for the `dashboard:` block), and what it
// says.
type screenBlock struct {
	prefix, view string
	d            config.Dashboard
}

// screenBlocks are the screens own states: the `dashboard:` block, each view, and the
// screen a profile writes in its own entry.
func screenBlocks(own config.Config) []screenBlock {
	blocks := []screenBlock{{"dashboard", "", own.Dashboard}}
	for _, name := range slices.Sorted(maps.Keys(own.Dashboard.Views)) {
		blocks = append(blocks, screenBlock{"dashboard.views." + name, name, own.Dashboard.Views[name].Dashboard()})
	}
	for _, name := range own.ProfileNames() {
		if inline := own.Profiles[name].Dashboard.Inline; inline != nil {
			blocks = append(blocks, screenBlock{"profiles." + name + ".dashboard", name, inline.Dashboard()})
		}
	}
	return blocks
}

// entryProblem is an entry of a screen that names no tile, under its dotted path.
type entryProblem struct {
	key, text string
	// away is the plugin of the ID when it is not on this machine. That is a problem to
	// the doctor and none to the check, which holds the file: it is right wherever the
	// plugin is (configProblem.Away).
	away string
}

// entryProblems is every ID in the screens own states that names no tile.
//
// Of `hidden:` and `order:`, only the IDs of a plugin that is here: on a machine
// without the plugin there is nothing to hide or to place, and the screen is the one
// the lines ask for.
func entryProblems(reg *registry.Registry, own config.Config) []entryProblem {
	var out []entryProblem
	for _, b := range screenBlocks(own) {
		say := func(key, entry, does string, verr *view.Error, away string) {
			out = append(out, entryProblem{key: b.prefix + "." + key, away: away,
				text: entry + inView(b.view) + " " + does + " nothing: " + verr.Message + " — " + verr.Hint})
		}
		for _, list := range []struct {
			key   string
			tiles []config.Tile
		}{{"tiles", b.d.Tiles}, {"add", b.d.Add}} {
			for i, t := range list.tiles {
				if verr := noTile(reg, t.ID); verr != nil {
					away := ""
					if pluginMissing(reg, t.ID) {
						away = plugin.Namespace(t.ID)
					}
					say(fmt.Sprintf("%s[%d].id", list.key, i), "tile "+t.ID, "draws", verr, away)
				}
			}
		}
		for _, list := range []struct {
			key, does string
			entries   []string
		}{{"hidden", "hides", b.d.Hidden}, {"order", "places", b.d.Order}} {
			for i, entry := range list.entries {
				id, _, _ := strings.Cut(entry, "@")
				if !isCapability(reg, id) && !pluginMissing(reg, id) {
					say(fmt.Sprintf("%s[%d]", list.key, i), list.key+" "+entry, list.does, capabilityNotFound(reg, id), "")
				}
			}
		}
	}
	return out
}

// noTile is why a tile of the ID would draw nothing, or nil. A capability this rta
// refuses to run is not one: its tile is there, and draws the refusal.
func noTile(reg *registry.Registry, id string) *view.Error {
	if c, ok := reg.Capability(id); ok && c.Safety != plugin.Read {
		return notARead(id)
	}
	if !isCapability(reg, id) {
		return capabilityNotFound(reg, id)
	}
	return nil
}

// isCapability is whether a plugin that is here declares the ID, one this rta refuses
// to run included.
func isCapability(reg *registry.Registry, id string) bool {
	if _, ok := reg.Capability(id); ok {
		return true
	}
	_, refused := reg.RefusedCapability(id)
	return refused
}

// pluginMissing is whether the ID may be right on a machine with other plugins. One
// with no dot in it is the ID of no plugin's capability anywhere.
func pluginMissing(reg *registry.Registry, id string) bool {
	_, here := reg.Origin(plugin.Namespace(id))
	return !here && strings.Contains(id, ".")
}

// refusedTile is one thing wrong with a tile that names a capability this rta runs, under
// its dotted path.
type refusedTile struct {
	key, text string
	// drawn says that the tile shows it, in these words, in place of its answer.
	drawn bool
	// profiles says that what is wrong is the profile's own, whatever names it: a stale
	// pin, a key nothing reads. The check has it once under `profiles:`, and once more for
	// each tile of that profile would be nine lines for one to change.
	profiles bool
}

// refusedTiles is every thing wrong with the tiles of the screens own states, which file
// holds. A profile is looked for in whole, every file taken together: a tile is as likely
// to be in another one as the profile it names.
func refusedTiles(reg *registry.Registry, own, whole config.Config, file string) []refusedTile {
	var out []refusedTile
	held := newTileCheck(reg, whole, file)
	for _, b := range screenBlocks(own) {
		for _, list := range []struct {
			key   string
			tiles []config.Tile
		}{{"tiles", b.d.Tiles}, {"add", b.d.Add}} {
			for i, t := range list.tiles {
				c, ok := reg.Capability(t.ID)
				if !ok || c.Safety != plugin.Read {
					continue
				}
				for _, f := range held.faults(c, t) {
					p := refusedTile{key: fmt.Sprintf("%s.%s[%d].%s", b.prefix, list.key, i, f.key),
						drawn: f.verr.Code != codeTileCredential, profiles: f.key == "profile" && !aboutTheReference(f.verr)}
					does, remedy := " draws an error: ", f.verr.Hint
					if !p.drawn {
						does = ": "
					}
					if tileProfileGone(f.verr) {
						remedy += "; " + tileTakeDown(t, b.view, list.key == "tiles")
					}
					p.text = "tile " + t.Key() + inView(b.view) + does + f.verr.Message + " — " + remedy
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// tileCheck is what a tile is held to: the configuration it is drawn from, and the plugins
// there are.
type tileCheck struct {
	reg  *registry.Registry
	cfg  config.Config
	conf *pluginconf.Resolver
	// file is what holds the entry, or will.
	file string
	// typed says the entry is on a command line and not in a file. The words then name the
	// flags that state it. And an input the environment or the profile switched on may fill
	// counts as missing: nothing says that one will be, while an entry that is there may
	// have been written for one that is.
	typed bool
}

func newTileCheck(reg *registry.Registry, cfg config.Config, file string) tileCheck {
	conf, _ := pluginconf.Resolve(cfg, reg)
	return tileCheck{reg: reg, cfg: cfg, conf: conf, file: file}
}

// tileFault is one reason a tile would not show what it is for: the key of its entry the
// reason is about, and the refusal, in the words the tile draws it in.
type tileFault struct {
	key  string
	verr *view.Error
}

// faults is what is wrong with a tile of c stated as t: with the profile it names, then the
// first thing wrong with what it gives c, which is the one it would draw.
//
// Every one of them is refused on each refresh with nobody watching, so `rta dashboard add`
// refuses them before it writes the entry, and the check and the doctor name them in one
// that was written by hand. One function, so an entry that one writes the others pass.
func (h tileCheck) faults(c plugin.Capability, t config.Tile) []tileFault {
	var out []tileFault
	through := map[string]config.Connection{}
	refs := tileRefs(h.cfg, t.Profile, t.ID)
	switch {
	case t.Profile == "":
		refs = nil
	case !plugin.Profilable(c):
		refs = nil
		leave := "leave `profile:` out"
		if h.typed {
			leave = "leave --profile off"
		}
		out = append(out, tileFault{"profile", view.Errorf("core.dashboard.noprofile",
			"%s takes no connection a profile could fill", c.ID).
			WithHint(leave + " — `rta explain " + c.ID + "` lists what it does take")})
	}
	// Lookup's own refusals, in its own words: an unknown profile, one from a file nobody
	// named, one that says nothing about this plugin, an instance it does not hold. The one
	// refusal a tile does not share is a bare name over several connections — "your call",
	// which the CLI is right to say of a single run and the dashboard answers by showing
	// every one (tui.expandTiles) — so a profile that expands is checked connection by
	// connection. Once for each distinct refusal, since a profile-wide one is the same for
	// every panel.
	said := map[string]bool{}
	for _, ref := range refs {
		conn, verr := profile.Lookup(h.cfg, c, ref, withTrust{h.reg})
		if verr == nil {
			through[ref] = conn
		} else if !said[verr.Message] {
			said[verr.Message] = true
			out = append(out, tileFault{"profile", verr})
		}
	}
	verr := h.inputsRefused(c, t)
	for _, ref := range refs {
		if conn, ok := through[ref]; ok && verr == nil {
			verr = h.outsideFence(c, t, ref, conn)
			// Left out of an entry that asks, it is what the form is for.
			if verr != nil && t.Ask && !gives(t, verr.Input) {
				verr = nil
			}
		}
	}
	if verr != nil {
		out = append(out, tileFault{keyOfInputs(t, verr), verr})
	}
	return out
}

// inputsRefused is why a run of c would refuse what t gives it, whatever connection it is
// drawn through, or nil. What t does not give is no fault of one that asks for it.
func (h tileCheck) inputsRefused(c plugin.Capability, t config.Tile) *view.Error {
	ns := plugin.Namespace(c.ID)
	if verr := pluginconf.TileWith(c, pluginconf.RenamedIn(h.reg.Plugins(), ns), t.With); verr != nil {
		return verr
	}
	for _, f := range c.Inputs {
		if v := t.With[f.Name]; f.Type.Sensitive() && v != nil && v != "" {
			return credentialInTile(c, f, h.file).WithInput(f.Name)
		}
	}
	// The host holds every run to what the inputs declare, by this check.
	req := plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: t.With}), false, false).WithSurface(plugin.SurfaceTUI)
	if verr := plugin.CheckInputs(c, req); verr != nil {
		return tui.TileWorded(verr, c, t.With, t.Profile, h.conf.Section(ns))
	}
	if t.Ask {
		return nil
	}
	// An input stated with nothing in it is one the host finds missing.
	given := maps.Clone(t.With)
	for _, f := range plugin.Missing(c, t.With, plugin.SurfaceTUI) {
		delete(given, f.Name)
	}
	return tileCanRunUnasked(c, given, t.Profile != "" || !h.typed, h.typed)
}

// outsideFence is why conn, which ref names, refuses what t gives c: its `only:` does not
// reach there. Asked with the operator's own settings under the entry's, as the tile runs.
func (h tileCheck) outsideFence(c plugin.Capability, t config.Tile, ref string, conn config.Connection) *view.Error {
	ns := plugin.Namespace(c.ID)
	verr := profile.Fenced(ref, conn, c, plugin.Inputs{Caller: t.With, Config: h.conf.For(ns),
		ConfigSection: h.conf.Section(ns), HoldAmbient: h.conf.Displaced(ns)}, os.LookupEnv, plugin.SurfaceTUI)
	return tui.TileWorded(verr, c, t.With, ref, h.conf.Section(ns))
}

// keyOfInputs is the key of t's entry that a refusal of its inputs is about: the input it
// names where the entry states that one, or the nearest that is written.
func keyOfInputs(t config.Tile, verr *view.Error) string {
	if gives(t, verr.Input) {
		return "with." + verr.Input
	}
	if len(t.With) > 0 {
		return "with"
	}
	return "id"
}

// aboutTheReference is whether what is wrong with a tile's profile is the name the tile
// gives, and not the profile it finds under that name.
func aboutTheReference(verr *view.Error) bool {
	return tileProfileGone(verr) || verr.Code == "core.profile.invalid" || verr.Code == "core.dashboard.noprofile"
}

// gives is whether t's entry states the input called name.
func gives(t config.Tile, name string) bool {
	_, stated := t.With[name]
	return stated
}
