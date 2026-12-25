package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The IDs a screen states that name no tile: the one place `rta config check` and
// `rta doctor` ask.
//
// The dashboard leaves such an entry out without a word, since one file is read on
// machines that differ in what they have installed. So the screen lacks what the file
// states, and nothing on it says so.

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
	// missing says no plugin of the name is on this machine. That is the doctor's to
	// say and not the check's, which holds the file: it is right wherever the plugin is.
	missing bool
}

// entryProblems is every ID in the screens own states that names no tile.
//
// Of `hidden:` and `order:`, only the IDs of a plugin that is here: on a machine
// without the plugin there is nothing to hide or to place, and the screen is the one
// the lines ask for.
func entryProblems(reg *registry.Registry, own config.Config) []entryProblem {
	var out []entryProblem
	for _, b := range screenBlocks(own) {
		say := func(key, entry, does string, verr *view.Error, missing bool) {
			out = append(out, entryProblem{key: b.prefix + "." + key, missing: missing,
				text: entry + inView(b.view) + " " + does + " nothing: " + verr.Message + " — " + verr.Hint})
		}
		for _, list := range []struct {
			key   string
			tiles []config.Tile
		}{{"tiles", b.d.Tiles}, {"add", b.d.Add}} {
			for i, t := range list.tiles {
				if verr := noTile(reg, t.ID); verr != nil {
					say(fmt.Sprintf("%s[%d].id", list.key, i), "tile "+t.ID, "draws", verr, pluginMissing(reg, t.ID))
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
					say(fmt.Sprintf("%s[%d]", list.key, i), list.key+" "+entry, list.does, capabilityNotFound(reg, id), false)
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
