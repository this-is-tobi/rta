package grant

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Where a call goes that names no place: what the configuration says of it, in a profile's
// connection or in its plugin's own section, and whether that is where it led when the call
// was made.
//
// **The record keeps no address.** An agent never gives one (plugin.Field.Local), and the
// row leaves out what it cannot give. What it keeps is a stamp (agentlog.Entry.Pin), which
// is compared with the one the files give now and says that they differ, and not how.

// since is what the record says of where a call led when it was made, beside where such a
// call would go now.
type since int

const (
	// samePlace is a call that led to the same place, or one the configuration decides
	// nothing of.
	samePlace since = iota
	// anotherPlace is one that led to another place.
	anotherPlace
	// unrecorded is one whose row does not say: an older rta wrote it, or it gave more
	// than a row holds and nobody can say how much of that was the agent's.
	unrecorded
)

// connectionWords is where conn leads and what opens it, as much of it as is no secret:
// every part of it a grant is bound to (profile.ConnStamp), so that no edit that would
// change what a grant is for reads the same as before it. key is the name the file gives
// the connection, which holds the build it is for.
//
// Written as the file writes it, with a value that holds a space quoted, so that none can
// be written to read as the part after it.
func (r registryView) connectionWords(ns, key string, conn config.Connection) string {
	declared := registry.Declared(r.of(ns), r.refused(ns))
	said := func(key string, value any) string {
		shown, _ := profiles.Shown(declared, key, value)
		return valueWords(shown)
	}
	var where []string
	if conn.Kube != "" {
		where = append(where, "kube:"+textclean.Record(textclean.Setting(conn.Kube)))
	}
	if conn.SSH != "" {
		where = append(where, "ssh:"+textclean.Record(textclean.Setting(conn.SSH)))
	}
	for _, key := range slices.Sorted(maps.Keys(conn.Set)) {
		where = append(where, textclean.Record(key)+"="+said(key, conn.Set[key]))
	}
	parts := []string{cmp.Or(strings.Join(where, " "), "a connection that sets nothing, and goes where the plugin goes by default")}
	if strings.Contains(key, "@") {
		parts = slices.Insert(parts, 0, textclean.Record(key))
	}
	for _, key := range slices.Sorted(maps.Keys(conn.Only)) {
		parts = append(parts, "only "+textclean.Record(key)+"="+said(key, conn.Only[key]))
	}
	for _, ref := range conn.SecretRefs() {
		parts = append(parts, textclean.Record(ref.Input)+" from "+textclean.Record(profiles.ShownRef(ref)))
	}
	if conn.SecretsFrom != "" {
		parts = append(parts, "secrets-from="+textclean.Record(textclean.Setting(conn.SecretsFrom)))
	}
	if conn.TunnelTLS {
		parts = append(parts, "tunnel-tls=true")
	}
	return strings.Join(parts, ", ")
}

// valueWords is a value that may be shown (profile.Shown) as the file writes it.
func valueWords(v any) string {
	list, isList := plugin.FenceList(v)
	if !isList {
		return textclean.Record(fmt.Sprint(v))
	}
	each := make([]string, len(list))
	for i, e := range list {
		each[i] = valueWords(e)
	}
	return "[" + strings.Join(each, ", ") + "]"
}

// Plugins is the catalogue as the plugins that declare it, for the matching of a section
// to the build it names (pluginconf.Catalogue).
func (r registryView) Plugins() []plugin.Plugin {
	var out []plugin.Plugin
	at := map[string]int{}
	for _, c := range r.catalog() {
		ns := core.Namespace(c.ID)
		if _, seen := at[ns]; !seen {
			at[ns] = len(out)
			out = append(out, plugin.Plugin{Name: ns})
		}
		out[at[ns]].Capabilities = append(out[at[ns]].Capabilities, c)
	}
	return out
}

// of is the capabilities of one plugin.
func (r registryView) of(ns string) []plugin.Capability {
	return slices.DeleteFunc(slices.Clone(r.catalog()), func(c plugin.Capability) bool { return core.Namespace(c.ID) != ns })
}

// capability is the one of that ID, and the zero one where the catalogue has none.
func (r registryView) capability(id string) plugin.Capability {
	for _, c := range r.catalog() {
		if c.ID == id {
			return c
		}
	}
	return plugin.Capability{}
}

// section is what the configuration says of a plugin outside any profile, less what c does
// not read of it, and why it is not applied where it is not (pluginconf.Resolver.Withheld).
type section struct {
	says map[string]any
	held string
}

func (r registryView) sectionFor(c plugin.Capability) section {
	cfg, err := config.Load()
	if err != nil {
		return section{held: err.Error()}
	}
	ns := core.Namespace(c.ID)
	resolved, _ := pluginconf.Resolve(cfg, r)
	if p, held := resolved.Withheld(ns); held {
		return section{held: p.Reason}
	}
	says := map[string]any{}
	for _, f := range c.Inputs {
		if v, stated := resolved.For(ns)[f.Config]; stated && f.Config != "" {
			says[f.Config] = v
		}
	}
	return section{says: says}
}

// words is what the configuration says of a call of c now, as s, its plugin's section, does.
func (r registryView) words(c plugin.Capability, s section) string {
	ns := core.Namespace(c.ID)
	switch {
	case s.held != "":
		return fmt.Sprintf("its %s section is not applied now, so every call of %s is refused (%s)", ns, ns, s.held)
	case len(s.says) == 0:
		return fmt.Sprintf("it says nothing that %s reads now, so the call goes where the plugin goes by default", c.ID)
	}
	return fmt.Sprintf("its %s section says %s now", ns, r.connectionWords(ns, ns, config.Connection{Set: s.says}))
}

// besideProfile is what the plugin's own section fills of a call that conn leaves unsaid,
// as the end of what conn is said to be, or "" where it fills nothing.
func (r registryView) besideProfile(c plugin.Capability, conn config.Connection, s section) string {
	ns := core.Namespace(c.ID)
	if s.held != "" {
		return fmt.Sprintf(", and the %s section beside it is not applied, so every call of %s is refused (%s)", ns, ns, s.held)
	}
	says := profiles.Beside(c, conn, s.says)
	if len(says) == 0 {
		return ""
	}
	return fmt.Sprintf(", and the %s section beside it says %s", ns, r.connectionWords(ns, ns, config.Connection{Set: says}))
}

// ledTo compares where the call e led when it was made with where the configuration leads
// such a call now: by what s, the plugin's own section, decides of it, and where it named a
// profile through conn, stamped pin, and by what s fills in beside that. stamp is that of s,
// for whoever is to find out later whether it changed.
//
// By the stamp the server wrote, and not by when a file was written: a file renamed into
// place keeps its dates, a server goes by what it read when it started, and a file that was
// written may say what it said.
//
// Of a row with no stamp there is only what the call ran with. Where that is all that the
// configuration could have decided, and is what it would decide now, nothing moved that
// anybody has to be told of; anywhere else the row does not say. A row with the stamp of the
// connection alone is one of an rta that did not stamp what is beside it.
func ledTo(c plugin.Capability, e agentlog.Entry, conn config.Connection, pin string, s section) (stamp string, when since) {
	args := e.Args
	if e.ArgsOmitted() {
		args = nil
	}
	stamp, unsaid := profiles.SectionStamp(c, s.says, args)
	if s.held != "" {
		// No call is made with a section that is not applied, so this is no place one led.
		stamp, unsaid = profiles.ValuesStamp(s.held, nil), true
	}
	now := stamp
	alone := false
	if e.Profile != "" {
		now, unsaid = profiles.CallStamp(pin, c, conn, s.says, args), true
		if s.held != "" {
			now = stamp
		}
		alone, _ = e.Pinned(pin)
	}
	same, err := e.Pinned(now)
	if err == nil && !same && s.held == "" {
		same, err = asGiven(e, profiles.Either(c, s.says, args), func(given ...string) string {
			if e.Profile != "" {
				return profiles.CallStamp(pin, c, conn, s.says, args, given...)
			}
			as, _ := profiles.SectionStamp(c, s.says, args, given...)
			return as
		})
	}
	switch {
	case err != nil:
		return stamp, unrecorded
	case same || alone && s.held == "" && len(profiles.Beside(c, conn, s.says)) == 0:
		return stamp, samePlace
	case alone:
		return stamp, unrecorded
	case e.Pin == "" && !unsaid && (!e.ArgsOmitted() || !configured(c)):
		return stamp, samePlace
	case e.Pin == "" || e.ArgsOmitted():
		return stamp, unrecorded
	}
	return stamp, anotherPlace
}

// mostEither is how many inputs asGiven tries the givers of. The capabilities of rta and of its
// plugins have four at the most that a file fills and an agent gives, and each one more is twice
// the work. Beyond it a call is said to have moved that may not have.
const mostEither = 6

// asGiven reports whether e holds the stamp of the same call with some of either, the inputs that
// the configuration states now as the call had them, given by the agent (profile.Either).
//
// **A stamp that leaves an input out is proof that the agent gave it**: the server had the
// section and the call in front of it, and leaves out only what the call had otherwise than the
// section would have given it. So no edit that moved the call is taken for one that did not.
func asGiven(e agentlog.Entry, either []string, stamp func(given ...string) string) (bool, error) {
	either = either[:min(len(either), mostEither)]
	for some := 1; some < 1<<len(either); some++ {
		var given []string
		for i, name := range either {
			if some&(1<<i) != 0 {
				given = append(given, name)
			}
		}
		if same, err := e.Pinned(stamp(given...)); same || err != nil {
			return same, err
		}
	}
	return false, nil
}

// configured reports whether the configuration may state anything of a call of c but the
// record a grant for it is on.
func configured(c plugin.Capability) bool {
	return slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Config != "" && !plugin.IsScope(c, f) })
}
