package tui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Where the value a key takes off a row or a node is, for an action that says it is
// beneath a path of the capability on screen (plugin.Action.Under).

// foldersOf are the paths req ran c with for the inputs that what its keys take is
// beneath, by the name of each.
//
// Kept with the answer, and not asked again when a key is pressed: a default, the
// configuration and a profile each give a path nobody typed, and any of them may have
// changed since the listing on screen was read from the one it was.
func foldersOf(c plugin.Capability, req plugin.Request) map[string]string {
	var out map[string]string
	for _, a := range c.Actions {
		if a.Under == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[a.Under] = req.String(a.Under)
	}
	return out
}

// putBeneath is a with the value base has for the path its target takes put where the answer
// on screen says it is, and outside what the key says where that is not beneath it.
//
// **Three values, and one of them runs.** One beneath the folder is a line of the listing
// a person opened, and opens as any row does. One that climbs out of it names nothing
// the listing holds, so the key goes nowhere: a name out of an archive or a bucket reads
// `../../.ssh/config` as easily as `docs`. An absolute one is another place that a
// listing may well mean, and is asked about (capAction.boxed): it leaves base for the box
// of the form, since whoever wrote the row is not who chooses where the key goes.
func (m Model) putBeneath(a capAction, base map[string]any) (_ capAction, outside string) {
	keys := firstPositional(a.cap)
	if a.under == "" || len(keys) == 0 {
		return a, ""
	}
	name := keys[0].Name
	value, _ := base[name].(string)
	if value == "" {
		return a, ""
	}
	if filepath.IsAbs(value) {
		delete(base, name)
		a.boxed = map[string]any{name: value}
		return a, ""
	}
	folder := cmp.Or(m.result.folders[a.under], ".")
	at, within := beneath(folder, value)
	if !within {
		listed := "the folder listed here"
		if folder != "." {
			listed += ", " + textclean.Name(folder)
		}
		return a, fmt.Sprintf("%s is outside %s — %s %s opened nothing", textclean.Name(value), listed, a.key, a.label)
	}
	base[name] = at
	return a, ""
}

// beneath is value as a path under folder, and false for one that climbs out of it.
//
// folder is kept as it was given, a `~` at its start and all, so that the target reads it
// as the capability on screen did. It also has the value never start the path, where an
// entry called `~` would be somebody's home.
func beneath(folder, value string) (string, bool) {
	value = filepath.Clean(value)
	switch {
	case !filepath.IsLocal(value):
		return "", false
	case value == ".":
		return folder, true
	}
	return strings.TrimSuffix(folder, "/") + "/" + value, true
}
