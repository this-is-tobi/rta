package grant

import (
	"fmt"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	core "github.com/this-is-tobi/rta/internal/grant"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/role"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// RoleFault is one thing a role says that `grant issue` refuses: the key of its entry the
// thing is under, "" for the entry itself, and the refusal, in the words of the command.
type RoleFault struct {
	Key string
	Err *view.Error
}

// RoleFaults is what `grant issue` would refuse src for, every line of it and not the first
// alone, by the checks the command makes. cfg is where the profiles a line names are looked
// for, and may be a text nobody has saved.
//
// What the role says, and not what the day or the machine is: the ceiling of a team's
// policy depends on where the command is run, and the agent on who has connected. A line
// for a plugin that is not here may be right wherever the plugin is, and so may one for a
// capability this rta refuses to run, which a newer one may.
func RoleFaults(src role.Source, cfg config.Config, catalog func() []plugin.Capability, artifact func(string) (string, bool),
	refused RefusedBy,
) []RoleFault {
	var out []RoleFault
	say := func(key string, verr *view.Error) {
		if verr != nil {
			out = append(out, RoleFault{key, verr})
		}
	}
	say("", src.CheckName())
	say("agent", core.CheckAgent(strings.TrimSpace(src.Role.Agent)))
	// A time that is none leaves the lines the one a grant has when nothing is said, so
	// that each is not refused for it too.
	ttl, window, verr := roleWindow("", src)
	say("ttl", verr)
	if len(src.Role.Grants) == 0 {
		_, err := src.Lines()
		say("", unreadRole(err))
	}
	iss := issuance{role: &src, ttl: ttl, window: window}
	for n := range src.Role.Grants {
		say(fmt.Sprintf("grants[%d]", n), iss.lineRefused(n, cfg, registryView{catalog, artifact, refused}))
	}
	return out
}

// lineRefused is why the line of the role at n is one no issuance would make a grant of, or
// nil.
func (i issuance) lineRefused(n int, cfg config.Config, reg registryView) *view.Error {
	alone := *i.role
	alone.Role.Grants = alone.Role.Grants[n : n+1]
	lines, err := alone.Lines()
	if err != nil {
		return unreadRole(err)
	}
	l := lines[0]
	ttl, verr := i.lineTTL(l)
	if verr != nil {
		return verr
	}
	target := core.Normalize(l.Target)
	if _, here := reg.artifact(core.Namespace(target)); !here {
		return nil
	}
	for _, f := range reg.refused(core.Namespace(target)) {
		if target == f.Capability.ID || target == core.Namespace(target) {
			return nil
		}
	}
	// Built as the answer to a call is, whose agent and connection are for the caller to
	// say: nobody has said the agent yet, and the connection is looked for in cfg.
	sf := plugin.SurfaceCLI
	_, _, verr = build(sf, reg.catalog, reg.artifact, reg.refused, operatorid.IssueSpec{
		Target: l.Target, Scope: l.Scope, Profile: l.Profile, TTL: ttl, MaxUses: l.MaxUses, Rate: l.Rate,
	}, "", &answered{})
	if ref := strings.TrimSpace(l.Profile); verr == nil && ref != "" {
		_, _, verr = connectionIn(cfg, target, ref)
	}
	if verr == nil {
		return nil
	}
	return view.Errorf(verr.Code, "%s: %s", i.where(l), verr.Message).WithHint(verr.Hint)
}
