package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/role"
)

// roleProblem is one thing a role of the file says that `rta grant issue` refuses, under
// its dotted path. Or, in place of the text, the plugin a line is for that this machine does
// not have (entryProblem.away).
type roleProblem struct{ key, text, away string }

// roleProblems is every one of them in the roles own states, which file holds. A role is
// read by nothing until somebody issues it, in a hurry as often as not, so this is where a
// line that names nothing is found before then. The profile a line is for is looked for in
// whole, every file taken together.
func roleProblems(reg *registry.Registry, own, whole config.Config, file string) []roleProblem {
	if len(own.Roles) == 0 {
		return nil
	}
	if !own.Trusted() {
		return []roleProblem{{key: "roles", text: "are read from a working-directory config file, so `rta grant issue` has none of them " +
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
			out = append(out, roleProblem{key: key, text: text})
		}
		out = append(out, awayFromRole(reg, src)...)
	}
	return out
}

// awayFromRole is the plugin of each line of src that is not on this machine. A line that
// does not read names none, and is a fault of the role.
func awayFromRole(reg *registry.Registry, src role.Source) []roleProblem {
	var out []roleProblem
	for n, raw := range src.Role.Grants {
		l, err := role.Parse(raw)
		if err != nil {
			continue
		}
		name := grant.Namespace(grant.Normalize(l.Target))
		if _, here := reg.Origin(name); !here {
			out = append(out, roleProblem{key: fmt.Sprintf("roles.%s.grants[%d]", src.Name, n), away: name})
		}
	}
	return out
}
