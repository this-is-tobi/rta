package grant

import (
	"cmp"
	"slices"

	core "github.com/this-is-tobi/rta/internal/grant"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The grants that answer a call an agent made, for the two commands that issue them:
// `agent approve --ttl` for a call that waits, and `grant allow --from` for one that
// was refused and is on the record.
//
// **One builder, because the values are the agent's.** A person who types `grant
// allow` chose what they typed. Here the capability, the record and the profile were
// chosen by whoever is asking for the authority, and shown to the person as one call:
// a grant that reaches past that call is one they did not agree to. What keeps it to
// the call is said once, here, so that the second command cannot be held to less than
// the first.

// Asked is a call that went without a grant, as the grants that answer it are built
// from it.
type Asked struct {
	// Cap is the capability's ID, as the call was recorded under.
	Cap string
	// Records are what the call named, as the gate read them, none for a call about
	// the capability itself.
	Records []string
	// Profile is the connection the call named, and Pin the one a grant is to be
	// about.
	Profile, Pin string
	// Agent is the name of the server that asked, empty for one launched with none.
	Agent string
}

// records is what a grant has to be issued on for the call to run: each record, or the
// empty one a call about the capability itself names.
func (a Asked) records() []string {
	if len(a.Records) == 0 {
		return []string{""}
	}
	return a.Records
}

// Terms are what the person who answers says of a grant, where the call says the rest:
// how long it lasts, how often it may be used, and why.
type Terms struct {
	TTL, Rate, Note string
	MaxUses         int
}

// Answer builds the grants that would have let call run: exactly the grants a person
// would have typed, one for each record it names, or one on the capability for a call
// naming none. It returns them unsigned, with the note a capped window earns, in grant
// allow's words.
//
// Built by grant allow's own builder, so a grant issued from a call is
// indistinguishable from one issued deliberately — it appears in `rta grant list`,
// expires the same way, is bound to the same connection and build, and was held to the
// same checks on the way in. A second builder is a second thing to audit, and this one
// was: it had drifted from grant allow's three times before it went.
//
// Every grant is built before the folders are asked about (withinTheCall), so what the
// builder refuses is said first: the folder refusal's hint is a grant.allow call, and
// built from a target or a record grant allow would refuse, or from a plugin's name a
// forged request put where the capability goes, it handed the operator a call that
// would be refused in turn or one wider than the call they were shown.
func Answer(sf plugin.Surface, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy,
	call Asked, terms Terms, from string) ([]core.Grant, string, *view.Error) {
	if verr := emptyBeside(sf, call); verr != nil {
		return nil, "", verr
	}
	var prepared []core.Grant
	capped := ""
	for _, record := range call.records() {
		g, note, verr := buildAnswered(sf, catalog, artifact, refused, operatorid.IssueSpec{
			Target: call.Cap,
			Scope:  record,
			// The name and, below, the connection behind it: the pin is what makes
			// this a grant against a place rather than against a label.
			Profile: call.Profile,
			// And who asked. Without it, answering a named agent would issue a grant
			// covering the *unnamed* server — a grant that reads as consent, lists as
			// live, and never authorizes the agent it was granted to.
			Agent:   call.Agent,
			TTL:     terms.TTL,
			MaxUses: terms.MaxUses,
			Rate:    terms.Rate,
			Note:    terms.Note,
		}, from, call.Pin)
		if verr != nil {
			return nil, "", verr
		}
		if verr := asNamed(call, record, g); verr != nil {
			return nil, "", verr
		}
		prepared, capped = append(prepared, g), note
	}
	if verr := withinTheCall(sf, call, terms); verr != nil {
		return nil, "", verr
	}
	return prepared, capped, nil
}

// emptyBeside refuses a call that names an empty record among others.
//
// The empty record is every record to a grant. Alone it is a call about the capability
// itself, which says so where it is shown; beside "a" it reads as one name that did not
// come through, and the grant for it would reach everything while the line above it
// named one record.
func emptyBeside(sf plugin.Surface, call Asked) *view.Error {
	if len(call.Records) < 2 || !slices.Contains(call.Records, "") {
		return nil
	}
	return view.Errorf("grant.answer.empty", "the call named %s, and a grant on the empty one would be on every record of %s",
		textclean.CallRecords(call.Records), call.Cap).
		WithHint("`" + sf.Call("grant.allow") + "` issues a grant on each record that is meant")
}

// asNamed refuses a grant that does not name what the call named, byte for byte.
//
// The builder reads what a person typed, and forgives white space round a profile and
// an agent. A call is no typing: the gate compares each of its names exactly, so a
// profile sent as "staging" with a space after it is another profile, one nobody has,
// and the grant built for it was a grant on staging.
func asNamed(call Asked, record string, g core.Grant) *view.Error {
	for _, name := range []struct{ what, asked, granted string }{
		{"capability", call.Cap, g.Target},
		{"record", record, g.Scope},
		{"profile", call.Profile, g.Profile},
		{"agent", call.Agent, g.Agent},
	} {
		if name.asked != name.granted {
			return view.Errorf("grant.answer.inexact", "the call named the %s %q, and a grant for it would name %q, which is another",
				name.what, name.asked, name.granted)
		}
	}
	return nil
}

// folderRecord is the refusal of a record that names all there is under it.
const folderRecord = "grant.answer.folder"

// withinTheCall refuses the grants of a call when they would reach past its records, or
// answers nil when a grant for each keeps to them. The case is a width the person was
// never shown: what they answered named one call and its records.
//
// A record ending in a slash is a folder to the grant matcher (grant.IsFolderScope),
// "https://" included. The agent chose that record, a grant on it covers every record
// under it, those not yet written included, and every screen named it as one record —
// so an agent parking kv.get on "prod/" came away, one --ttl later, with every secret
// under prod/, and one parking http.get on "https://" with the whole web. A folder is
// grant.allow's decision, where the width is said out loud, and the hint is the calls
// that issue it, one for each record the call names.
//
// Several records are not such a case. A grant for each covers them and no record the
// call did not name — a kv.rename's key and where it goes, and nothing else under
// either. They were refused as one, which made every parked kv.rename, naming its
// destination since a rename grant has to cover it, a call --ttl could never answer.
//
// Asked once every grant is built (Answer), so each record has passed grant allow's
// checks and the target is the capability's ID: the calls the hint hands over are ones
// grant allow takes, and no wider than they read.
func withinTheCall(sf plugin.Surface, call Asked, terms Terms) *view.Error {
	var folders []string
	calls := make([]string, 0, len(call.Records))
	for _, record := range call.Records {
		if core.IsFolderScope(record) {
			folders = append(folders, textclean.Record(record))
		}
		calls = append(calls, "`"+typed(sf, call, record, terms)+"`")
	}
	if len(folders) == 0 {
		return nil
	}
	return view.Errorf(folderRecord,
		"%s %s in a slash, so a grant on it would cover every record under it, not this call's alone",
		format.And(folders), format.Plural(len(folders), "ends", "end")).
		WithHint(format.And(calls) + " " + format.Plural(len(calls), "issues", "issue") +
			" that, if every record under it is what you mean")
}

// typed is the grant allow call a person would make by hand for a call on record, which
// is a string, or a plugin.Placeholder where the record is not one to hand on.
func typed(sf plugin.Surface, call Asked, record any, terms Terms) string {
	args := []plugin.Arg{{Name: "target", Value: call.Cap, Positional: true}}
	if record != "" {
		args = append(args, plugin.Arg{Name: "scope", Value: record, Positional: true})
	}
	if call.Profile != "" {
		args = append(args, plugin.Arg{Name: "profile", Value: call.Profile})
	}
	if call.Agent != "" {
		args = append(args, plugin.Arg{Name: "agent", Value: call.Agent})
	}
	args = append(args, plugin.Arg{Name: "ttl", Value: cmp.Or(terms.TTL, format.Duration(core.DefaultTTL))})
	if terms.MaxUses != 0 {
		args = append(args, plugin.Arg{Name: "max-uses", Value: terms.MaxUses})
	}
	if terms.Rate != "" {
		args = append(args, plugin.Arg{Name: "rate", Value: terms.Rate})
	}
	return sf.Call("grant.allow", args...)
}

// buildAnswered is buildGrant for a grant that answers a call (Answer). It returns the
// grant unsigned, and the note a capped window earns, in grant allow's words.
//
// The same function and not a copy of it. The answer to a parked call built its grants
// by hand from the request file, which nothing seals, and drifted: it skipped the
// plugin build once (see boundArtifact), parsed --ttl under a code and a hint of its
// own, and never asked whether the agent's name is one a server can run as, so a
// request naming a lookalike issued a grant `grant list` shows as the real agent's and
// that authorized nothing. Three things differ, and only these, because only these are
// the call's to say rather than the config's:
//
//   - the target is the one capability the call named, by its ID exactly
//     (answeredTarget), where grant allow takes a plugin's name too.
//   - pin is the connection the caller says the grant is about, rather than whatever
//     the profile resolves to now. A parked call carries the one it was made through:
//     the answer is consent about the place the agent asked about, and a profile
//     edited since makes this grant cover nothing rather than follow the name.
//   - an empty agent is the server launched with no name, which asked, and not a name
//     nobody typed: it is still held to CheckAgent like any other.
func buildAnswered(sf plugin.Surface, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy,
	spec operatorid.IssueSpec, from, pin string) (core.Grant, string, *view.Error) {
	if verr := refusedTarget(refused, spec.Target); verr != nil {
		return core.Grant{}, "", verr
	}
	if verr := answeredTarget(sf, catalog, spec.Target); verr != nil {
		return core.Grant{}, "", verr
	}
	g, notes, verr := build(sf, catalog, artifact, refused, spec, from, &answered{pin: pin})
	if verr != nil {
		return core.Grant{}, "", verr
	}
	return g, cappedNote(notes), nil
}

// answered is what an answer to a call brings that a typed grant reads for itself; see
// buildAnswered.
type answered struct{ pin string }

// answeredTarget refuses an answer's grant on anything but a capability ID in
// the catalog, compared as given and never normalized.
//
// A call names the one capability it is, always, so a target that is a plugin's name,
// or one build turns into a plugin's name by trimming its ".*", came from a file
// something other than rta wrote: nothing seals a request, and its digest is unkeyed.
// build takes a plugin's name, because a person typing grant allow may mean the whole
// plugin; from an answer it was a grant on every capability the plugin has, destructive
// ones included, and signed if the guard is on, to an operator who was shown one call.
func answeredTarget(sf plugin.Surface, catalog func() []plugin.Capability, target string) *view.Error {
	for _, c := range catalog() {
		if c.ID == target {
			return nil
		}
	}
	return view.Errorf("grant.answer.target",
		"%q is not the ID of a capability rta has, and a grant answering a call is on the one capability it named",
		target).
		WithHint("a call names one capability by its ID, so this one was written by something other " +
			"than rta, or for a plugin since removed; a grant on more than one capability is `" +
			sf.Call("grant.allow") + "`'s to issue, on purpose")
}
