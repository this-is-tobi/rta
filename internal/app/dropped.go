package app

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/role"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// droppedBy is the ID of each capability the build moved off declared and the one moved to
// does not, one this rta refuses to run among what it does (refusedPairs says those).
func droppedBy(up plugindist.Upgraded) []string {
	kept := map[string]bool{}
	for _, c := range up.Declared.Capabilities {
		kept[c.ID] = true
	}
	for _, r := range up.Refused {
		kept[r.Capability.ID] = true
	}
	var out []string
	for _, c := range up.FromDeclared.Capabilities {
		if !kept[c.ID] {
			out = append(out, c.ID)
		}
	}
	return out
}

// droppedPairs names the roles and the dashboard tiles that name a capability the new build
// does not have.
//
// **Nothing said so on the day of the move.** A role with one such line is refused whole, at
// the next `rta grant issue`, which is a morning somebody meant to begin with it; and an
// entry that names no tile is left off the screen without a word. Said, and not rewritten:
// what takes the capability's place may read more, and which record or connection a line
// then names is the operator's to decide, as it was when they wrote it.
func droppedPairs(up plugindist.Upgraded, dryRun bool, move string) []view.Pair {
	dropped := droppedBy(up)
	if len(dropped) == 0 {
		return nil
	}
	to := up.Name + "@" + registry.ShortDigest(up.Digest)
	say := func(key string, n int, who string, named []string, now, then string) view.Pair {
		what := now
		if dryRun {
			what = then + " after the " + move
		}
		return view.Pair{Key: key, Value: who + " " + format.Plural(n, "names", "name") + " " + strings.Join(named, ", ") +
			", which " + to + " does not have, and " + what +
			" — `rta config check` names " + format.Plural(n, "the line", "each line") + ", and what may take its place"}
	}
	var pairs []view.Pair
	if roles, named := rolesNaming(dropped); len(roles) > 0 {
		n := len(roles)
		them := format.Plural(n, "it", "them")
		pairs = append(pairs, say("your roles", n, format.Count(n, "role", "roles")+" ("+strings.Join(roles, ", ")+")", named,
			"`rta grant issue` refuses "+them, "`rta grant issue` will refuse "+them))
	}
	if n, named := tilesNaming(dropped); n > 0 {
		pairs = append(pairs, say("your dashboard", n, format.Count(n, "dashboard tile", "dashboard tiles"), named,
			format.Plural(n, "draws", "draw")+" nothing", "will draw nothing"))
	}
	return pairs
}

// rolesNaming is each role this machine can issue that has a line for one of ids, and which
// of them those lines name. A role that does not read is doctor's to say.
func rolesNaming(ids []string) (roles, named []string) {
	available, verr := role.Available()
	if verr != nil {
		return nil, nil
	}
	for _, r := range available {
		lines, err := r.Lines()
		if err != nil {
			continue
		}
		for _, l := range lines {
			if slices.Contains(ids, l.Target) {
				roles, named = appendNew(roles, r.Name), appendNew(named, l.Target)
			}
		}
	}
	return roles, named
}

// tilesNaming is how many tiles the screens of the configuration state of one of ids, and
// which of them those tiles name.
func tilesNaming(ids []string) (n int, named []string) {
	cfg, err := config.Load()
	if err != nil {
		return 0, nil
	}
	for _, b := range screenBlocks(cfg) {
		for _, t := range slices.Concat(b.d.Tiles, b.d.Add) {
			if slices.Contains(ids, t.ID) {
				n++
				named = appendNew(named, t.ID)
			}
		}
	}
	return n, named
}

func appendNew(to []string, s string) []string {
	if slices.Contains(to, s) {
		return to
	}
	return append(to, s)
}
