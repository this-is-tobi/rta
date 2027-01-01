package pluginhost

import (
	"context"
	"fmt"
	"slices"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// counted refuses a declaration that lists more than a plugin may, by its length and
// before anything of it is decoded.
//
// Validation says the same later and too late: a declaration of half a megabyte holds a
// quarter of a million empty capabilities, each becomes one of hundreds of bytes with
// handlers of its own, and what is read across two lists costs their product. Nobody has
// approved the plugin yet, and neither its time limit nor a ^C reaches what rta does
// with an answer it has. Under these two nothing else that a declaration repeats is read
// more than a bounded number of times, whatever its length.
func counted(raw *rtav1.Plugin) error {
	if n := len(raw.GetCapabilities()); n > plugin.MaxCapabilities {
		return fmt.Errorf("declares %d capabilities, and rta takes at most %d", n, plugin.MaxCapabilities)
	}
	if n := len(raw.GetRuns()); n > plugin.MaxPrograms {
		return fmt.Errorf("declares %d programs it runs, and rta takes at most %d", n, plugin.MaxPrograms)
	}
	return nil
}

// split is a declaration as this rta can use it, and the capabilities of it
// that this rta will not run: those unknown names something of, by ID
// (wire.PluginFromProto). The programs are the ones only those name.
//
// **One capability at a time, and not the plugin.** A plugin is built once and
// run by whichever rta its operator has, so refusing all of it for the newest
// thing one capability says would take away everything else it does, on the rta
// that ran it the day before. What is newer is said by one capability and is
// about that one.
//
// What the rest of the declaration says about a refused one goes with it: the
// keys that opened it from another's result, and a program named only by a
// setting that it alone reads. Both are checked against the capabilities that
// are there, and would have the plugin refused whole for pointing at one that is
// not. The program is handed back all the same: the plugin declares it, so an
// upgrade that compared what is left would say it stopped.
func split(decl plugin.Plugin, unknown map[string][]string) (plugin.Plugin, []registry.Refused, []plugin.Program) {
	if len(unknown) == 0 {
		return decl, nil, nil
	}
	var refused []registry.Refused
	kept := make([]plugin.Capability, 0, len(decl.Capabilities))
	for _, c := range decl.Capabilities {
		if names := unknown[c.ID]; len(names) > 0 {
			refused = append(refused, registry.Refused{Capability: c, Unknown: names})
			continue
		}
		kept = append(kept, c)
	}
	for i := range kept {
		kept[i].Actions = slices.DeleteFunc(kept[i].Actions, func(a plugin.Action) bool {
			return len(unknown[a.Target]) > 0
		})
	}
	decl.Capabilities = kept
	// No setting is the one every plugin has: a program nothing renames.
	settings := map[string]bool{"": true}
	for _, c := range kept {
		for _, f := range c.Inputs {
			settings[f.Config] = true
		}
	}
	var runs, refusedRuns []plugin.Program
	for _, r := range decl.Runs {
		if settings[r.Setting] {
			runs = append(runs, r)
		} else {
			refusedRuns = append(refusedRuns, r)
		}
	}
	decl.Runs = runs
	return decl, refused, refusedRuns
}

// checked is the validation of a declaration in both halves.
//
// What runs is held to every rule. What does not is held to the ones about what
// a surface still does with it, look it up by its ID and print its summary, as a
// capability with nothing else to it: the rest of it was written to rules this
// rta may be too old to have. A program of one is held to its name, which an
// upgrade prints, and not to its setting, which is among that rest.
func checked(decl plugin.Plugin, refused []registry.Refused, refusedRuns []plugin.Program) error {
	whole := decl
	whole.Runs = slices.Clone(decl.Runs)
	for _, r := range refusedRuns {
		whole.Runs = append(whole.Runs, plugin.Program{Name: r.Name})
	}
	whole.Capabilities = slices.Clone(decl.Capabilities)
	for _, f := range refused {
		whole.Capabilities = append(whole.Capabilities, plugin.Capability{
			ID: f.Capability.ID, Summary: f.Capability.Summary, Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return nil, f.Refusal() },
		})
	}
	if err := whole.Validate(); err != nil {
		return err
	}
	if len(decl.Capabilities) > 0 || len(refused) == 0 {
		return nil
	}
	more := ""
	if n := len(refused) - 1; n > 0 {
		more = fmt.Sprintf(" (and %d more like it)", n)
	}
	return view.Errorf(registry.CodeRefused, "%s declares nothing this rta can run: %s%s",
		decl.Name, refused[0].Refusal().Message, more).WithHint(registry.UpgradeHint)
}
