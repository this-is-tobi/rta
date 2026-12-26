package app

import (
	"maps"
	"slices"
	"strings"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/role"
)

// roleProblem is one thing a role of the file says that `rta grant issue` refuses, under
// its dotted path.
type roleProblem struct{ key, text string }

// roleProblems is every one of them in the roles own states, which file holds. A role is
// read by nothing until somebody issues it, in a hurry as often as not, so this is where a
// line that names nothing is found before then. The profile a line is for is looked for in
// whole, every file taken together.
func roleProblems(reg *registry.Registry, own, whole config.Config, file string) []roleProblem {
	if len(own.Roles) == 0 {
		return nil
	}
	if !own.Trusted() {
		return []roleProblem{{"roles", "are read from a working-directory config file, so `rta grant issue` has none of them " +
			"(set $RTA_CONFIG to name this file deliberately)"}}
	}
	var out []roleProblem
	for _, name := range slices.Sorted(maps.Keys(own.Roles)) {
		src := role.Source{Name: name, Role: own.Roles[name], From: file}
		for _, f := range rtagrant.RoleFaults(src, whole, reg.Capabilities, reg.Artifact, reg.RefusedBy) {
			key := "roles." + name
			if f.Key != "" {
				key += "." + f.Key
			}
			// A line with a flag it cannot have says what a line is in its message as well.
			text := f.Err.Message
			if f.Err.Hint != "" && !strings.Contains(text, f.Err.Hint) {
				text += " — " + f.Err.Hint
			}
			out = append(out, roleProblem{key, text})
		}
	}
	return out
}
