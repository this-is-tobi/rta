// Package pluginconf answers one question: which of the operator's stated
// values does this plugin get?
//
// The answer is not "the ones under its namespace", and that is the whole
// reason this package exists. A plugin's namespace comes from its own
// declaration, decoded off the wire — internal/pluginhost/discover.go says so
// in as many words: "Name is what comes after the prefix. It is NOT the
// plugin's namespace: the namespace comes from Describe, over the wire."
// Registration is first-come and $PATH decides the order, so a binary in any
// directory ahead of the real one can declare Name: "pg" and win. It can
// already impersonate pg.query and receive whatever somebody types. What it
// must not also get is the operator's stated values, unprompted, on the
// dashboard's five-second timer, forever.
//
// So a section is keyed on the artifact, using the pin grammar an operator
// already knows from `rta plugin trust`:
//
//	plugins:
//	  sys:                  # built-in: no pin, and a pin is refused
//	    ...
//	  pg@1a2b3c4d5e6f:      # on $PATH: a pin, prefix-matched against the digest
//	    host: db.internal
//
// The three branches are Options.destructiveAllowed's, deliberately: an
// unknown namespace is refused rather than assumed harmless, a built-in
// refuses a pin because it names an artifact with no separate identity, and
// an external plugin without a matching pin gets nothing.
package pluginconf

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Resolver holds the sections that survived the pin check, by namespace, and
// the heading each was written under.
type Resolver struct {
	sections map[string]map[string]any
	headings map[string]string
	// withheld is, by namespace, why the section the operator's own file wrote
	// for a registered plugin was not applied, when no other section for it
	// was. Every call of that plugin is refused until it is (see Withheld).
	withheld map[string]Problem
	// displaced is the namespaces a run gave another artifact than the one
	// their section was matched to (Without).
	displaced map[string]bool
	// pins is what the sections were matched against, for the other block of the
	// file that names an artifact and is read at each call (ResolveLogins).
	pins Pins
}

// Origin is what is registered under namespace now, and whether anything is.
func (r *Resolver) Origin(namespace string) (registry.Origin, bool) {
	if r == nil || r.pins == nil {
		return registry.Origin{}, false
	}
	return r.pins.Origin(namespace)
}

// block is one of the blocks of the file that name a plugin by its artifact, in the
// words a problem with one of its headings is said in.
type block struct {
	// name is the block's key, and entry what one heading of it is.
	name, entry string
	// holds is what an entry says of the plugin.
	holds string
}

var (
	sectionBlock = block{name: "plugins", entry: "section", holds: "config"}
	loginBlock   = block{name: "logins", entry: "line", holds: "login"}
)

// named is the plugin heading names and whether it is registered, with the problem
// of one that does not name the artifact registered under it: nil is a heading whose
// entry applies.
//
// One reading for both blocks, because what it decides is which bytes an operator's
// statement was about, and two would disagree the day one was corrected.
func (b block) named(cat Pins, heading string) (ns string, p *Problem, known bool) {
	ns, pin, pinned := strings.Cut(heading, "@")
	o, known := cat.Origin(ns)
	problem := func(reason, hint string) *Problem {
		return &Problem{Block: b.name, Section: heading, Reason: reason, Hint: hint}
	}
	switch {
	case !known:
		hint := "`rta plugin list` shows what is installed"
		if a, ok := cat.(advising); ok {
			if advice := a.MissingHint(ns); advice != "" {
				hint = advice
			}
		}
		return ns, problem(fmt.Sprintf("no plugin named %q is registered", ns), hint), false
	case !o.External():
		// Built-in. A pin would name an artifact that has no separate
		// identity, so accepting one would imply a check that is not
		// happening.
		if pinned {
			return ns, problem(fmt.Sprintf("%q is built in and has no artifact to pin", ns), "write it as `"+ns+":`"), true
		}
	case !pinned:
		reason := fmt.Sprintf("%q is an installed plugin, so its %s must name the artifact it is for", ns, b.holds)
		hint := "write it as `" + ns + "@" + o.Short() + ":`" + b.repinTail(ns, o)
		if o.Dev {
			reason = o.Called(ns) + " is not built in, so its " + b.holds + " must name the artifact it is for"
			hint = o.Which(ns) + "; pin the " + b.entry + " to the build you install"
		}
		return ns, problem(reason, hint), true
	case len(pin) < registry.MinPinLen:
		// Below the floor every digest-prefix match shares
		// (registry.MinPinLen): short enough to be cheap to grind, which
		// turns "survives a rebuild without silently re-trusting a
		// different artifact" — pinning's whole point — back into
		// trusting whatever currently answers to the name. An empty pin
		// is the extreme case of this, not a separate one.
		return ns, problem(fmt.Sprintf("this pin for %q is too short to trust", ns),
			o.Which(ns)+" — at least "+strconv.Itoa(registry.MinPinLen)+" hex characters"+b.repinTail(ns, o)), true
	case !strings.HasPrefix(o.Digest, pin):
		// A stale pin is the ordinary case after an upgrade, and saying
		// which digest is installed is the whole point.
		return ns, problem("this pin does not match "+o.Called(ns), o.Which(ns)+b.repinTail(ns, o)), true
	}
	return ns, nil, true
}

// repinTail is what a hint about an entry's pin adds for an installed plugin:
// the command that writes the installed pin into the heading. Not for a build
// made for one run, which no entry should be pinned to, and which the same
// command, typed in that run, refuses.
func (b block) repinTail(ns string, o registry.Origin) string {
	if o.Dev {
		return ""
	}
	return "; `rta config repin --plugin " + ns + "` points the " + b.entry + " at it"
}

// unhonoured is the problem of an entry of a file nobody named.
func (b block) unhonoured(heading string) Problem {
	return Problem{Block: b.name, Section: heading,
		Reason: "read from a working-directory config file, so it is not honoured",
		Hint:   "set $RTA_CONFIG to name this file deliberately"}
}

// Problem is one stated thing rta could not honour, and what to do about it.
//
// Reported rather than fatal. A config file that names a plugin which is not
// installed today is an ordinary state — the operator uninstalled it, or has
// not installed it yet, or is sharing one file across machines — and refusing
// to start over it would make config a liability. `rta doctor` prints these.
type Problem struct {
	// Block is the key of the file Section stands under, "" for `plugins:`.
	Block   string
	Section string
	// Key is the config key the problem is about, as the section states it,
	// and "" for a problem with the section as a whole. What a caller finds the
	// line of the key by.
	Key    string
	Reason string
	Hint   string
	// Replaced marks a value the calls run without: each takes its own nearest bound
	// instead and none refuses, so nothing but this says that the file is not followed.
	Replaced bool
}

func (p Problem) String() string {
	if p.Hint == "" {
		return fmt.Sprintf("%s: %s", p.Heading(), p.Reason)
	}
	return fmt.Sprintf("%s: %s (%s)", p.Heading(), p.Reason, p.Hint)
}

// Heading is the line of the file the problem is about, as a key of it.
func (p Problem) Heading() string { return cmp.Or(p.Block, sectionBlock.name) + "." + p.Section }

// Origin is what Resolve needs to know about a namespace: where it came from,
// and whether rta has heard of it at all. registry.Registry.Origin has this
// shape, and so does mcp.Options.Origin — one accessor, three readers.
type Origin func(namespace string) (registry.Origin, bool)

// Pins is what an entry's pin is matched against: where each plugin came from, and
// whether there is one. *registry.Registry is one.
type Pins interface {
	Origin(namespace string) (registry.Origin, bool)
}

// Catalogue is what Resolve reads of what is installed: where each plugin
// came from, to match a section's pin, and what each declares, to hold a
// section to the keys something reads: the capabilities this rta runs, and the
// ones it refuses, whose keys an operator has as much reason to state (Unused).
// *registry.Registry is one.
type Catalogue interface {
	Pins
	Plugins() []plugin.Plugin
	RefusedBy(namespace string) []registry.Refused
}

// advising is implemented by a Catalogue that can say what to do about a plugin it
// does not have: install it, approve it, or read why it did not start. Optional, as it
// is for a profile's report (internal/profile), since a registry knows nothing of where
// plugins come from.
type advising interface {
	MissingHint(namespace string) string
}

// Resolve matches every stated section to the artifact it names, and applies
// one only when every key it states is read: flattened, so a key is the same
// key written as one with dots in it or nested a block per segment
// (config.FlatSection), and refused whole otherwise.
//
// **A key nothing reads withholds the section**, and every call of the plugin
// is refused until it is fixed, as a profile's `set:` already was. It used to
// be reported by `rta doctor` and run on the plugin's default: a key a plugin
// renamed, `sslmode` become `tls`, was then a silent downgrade to the default
// mode, and a typo in a host ran against wherever the plugin points by
// default, with the operator's credential. The refusal names what the key
// was likely meant as (NearestKey). One stray key stopping the whole plugin
// is the blast radius a profile already had, and the price of the operator's
// file meaning what it says.
//
// A key that only a capability this rta refuses reads is read: by the plugin,
// under an rta new enough to run it. It is no typo and no rename, so it is left
// where it stands and used by nothing until then (Unused).
func Resolve(cfg config.Config, cat Catalogue) (*Resolver, []Problem) {
	r := &Resolver{sections: map[string]map[string]any{}, headings: map[string]string{},
		withheld: map[string]Problem{}, displaced: map[string]bool{}, pins: cat}
	var problems []Problem

	// Sorted, so `rta doctor` prints the same order twice running and a
	// diff of two machines' output is about the machines.
	names := make([]string, 0, len(cfg.Plugins))
	for name := range cfg.Plugins {
		names = append(names, name)
	}
	sort.Strings(names)

	// First, and structurally before origin() is consulted for any section: a
	// file rta has decided not to honour must not be able to ask questions of
	// the installation. Every arm below answers one — whether a namespace is
	// registered at all, and in three of them the digest of the artifact that
	// is installed, handed over as the fix to paste. `rta doctor` prints
	// those and app.ConfigNotApplied puts them on a failing call's Hint.
	// internal/profile's Lookup already refuses to let a refusal become "an
	// oracle for the operator's connection inventory"; a plugins: section is
	// that same question asked about artifacts.
	//
	// Reported and not fatal, one Problem per section, which is Problem's own
	// severity and internal/profile.Check's own wording for the identical
	// state. The section's values simply never reach a capability, which is
	// what a stale pin already produces; refusing to start would let a file in
	// whatever directory somebody is standing in stop rta from running.
	//
	// An early return rather than a first switch arm, because `o, known :=
	// origin(ns)` is evaluated above the switch: an arm would still query the
	// registry on behalf of a file rta has refused. It also gives one true
	// reason per section instead of a wrong one — an untrusted unpinned `pg:`
	// would otherwise be told to write `pg@1a2b3c4d5e6f`, an instruction that
	// fixes nothing.
	if !cfg.Trusted() {
		for _, section := range names {
			problems = append(problems, sectionBlock.unhonoured(section))
		}
		return r, problems
	}

	// The first section of each registered plugin that could not be applied, for
	// withheld below. Sorted like everything else here, so which one a refusal
	// names is the same one twice running.
	unapplied := map[string]Problem{}
	refuse := func(ns string, p Problem) {
		problems = append(problems, p)
		if _, seen := unapplied[ns]; !seen {
			unapplied[ns] = p
		}
	}
	declared := cat.Plugins()
	// apply makes section the one ns runs with, or refuses it: a path stated
	// twice, which no reader can choose between, or a key nothing in ns reads.
	apply := func(ns, section string) {
		flat, twice := config.FlatSection(cfg.Plugins[section])
		if len(twice) > 0 {
			refuse(ns, Problem{Section: section, Key: twice[0],
				Reason: twice[0] + " is stated twice, as one key and inside a block",
				Hint:   "keep one of the two: they are the same key, and which was meant is not rta's to guess"})
			return
		}
		var readers map[string][]plugin.Field
		for _, p := range declared {
			if p.Name == ns {
				readers = readersIn(p.Capabilities, ns)
			}
		}
		waits := Waits(cat.RefusedBy(ns), readers)
		for _, key := range slices.Sorted(maps.Keys(flat)) {
			if waits(key) || len(readers[key]) > 0 {
				continue
			}
			hint := NearestKey(RenamedIn(declared, ns), readers, waits, key).Hint(ns, Quoted)
			if hint == "" {
				hint = "`rta explain` lists the keys a capability reads"
			}
			refuse(ns, Problem{Section: section, Key: key,
				Reason: fmt.Sprintf("nothing in %q reads %q", ns, key), Hint: hint})
			return
		}
		r.sections[ns], r.headings[ns] = flat, section
	}
	for _, section := range names {
		ns, p, known := sectionBlock.named(cat, section)
		switch {
		case p == nil:
			apply(ns, section)
		case known:
			refuse(ns, *p)
		default:
			problems = append(problems, *p)
		}
	}
	// A plugin with a section that applied is not withheld for a second one
	// that did not: that is the old pin an upgrade left beside the new one, and
	// `rta doctor` reports it as the leftover it is.
	for ns, p := range unapplied {
		if _, applied := r.sections[ns]; !applied {
			r.withheld[ns] = p
		}
	}
	return r, problems
}

// For returns the operator's values for one namespace, or nil.
//
// nil is the answer for every plugin that stated nothing, every plugin whose
// pin did not match, and every plugin rta has not heard of. Whether a call may
// run at all without the values is not For's to say: Withheld answers that,
// before anything is resolved.
func (r *Resolver) For(namespace string) map[string]any {
	if r == nil {
		return nil
	}
	return r.sections[namespace]
}

// Withheld reports why the section the operator wrote for namespace was not
// applied, when it was not and no other section for it was: a stale pin after
// an upgrade, a heading with no pin or one too short, a pin on a built-in. A
// call of that plugin is refused rather than run, and every surface asks this
// before it resolves anything for the call (Problem.Refusal words it for a
// person).
//
// **It used to run on the plugin's declared defaults instead**, and that was
// the plugin's default destination with the operator's own credentials: after
// `rta plugin upgrade pg` the host in `plugins.pg@<old>:` stopped applying,
// `rta pg status` went to localhost, and an exported RTA_PG_PASSWORD went with
// it. The run said so only when it failed. A stale profile has always
// refused instead (core.profile.stalepin); a stale section is the same
// statement about the same artifact.
//
// Only for the operator's own file. A config file read from the working
// directory is not honoured at all (Resolve), and a section of one is never
// withheld: refusing on its word would let a file in whatever directory
// somebody is standing in stop a plugin from running.
func (r *Resolver) Withheld(namespace string) (Problem, bool) {
	if r == nil {
		return Problem{}, false
	}
	p, ok := r.withheld[namespace]
	return p, ok
}

// Displaced reports whether this run gave namespace another artifact than the
// one its section was matched to (Without): a `plugin dev` build in place of
// an installed copy whose section therefore does not apply.
func (r *Resolver) Displaced(namespace string) bool {
	return r != nil && r.displaced[namespace]
}

// Refusal is p as the refusal of a call of the plugin it is about, for a
// person: what was not applied, and that the plugin does not run without it.
func (p Problem) Refusal() *view.Error {
	ns, _, _ := strings.Cut(p.Section, "@")
	verr := view.Errorf("core.config.unapplied",
		"rta did not apply your `plugins.%s` section (%s), and %s does not run without it", p.Section, p.Reason, ns)
	if p.Hint != "" {
		verr = verr.WithHint(p.Hint)
	}
	return verr
}

// Without is r for a run in which namespace names another artifact than the
// one its section was matched to: the section, and the heading it was read
// under, are left out, and every other namespace answers as it did.
//
// A section is resolved once, at startup, against the artifact installed under
// its namespace, and For answers by namespace alone from then on — the pin was
// checked before and is not looked at again. That holds for as long as the
// namespace keeps naming that artifact. `rta plugin dev` is the one command
// that changes it mid-process, by running a directory in place of an installed
// copy, and the values an operator pinned to the installed bytes are exactly
// what the package exists not to hand to whatever else answers to the name.
// Nil stays nil, and r itself is not changed.
//
// A section withheld for the installed copy is left out with it: what it
// refused was a call of the installed bytes, and this run calls others. The
// namespace is Displaced from then on, which is what keeps the operator's
// ambient credentials from following the run's default destination
// (plugin.Inputs.HoldAmbient).
func (r *Resolver) Without(namespace string) *Resolver {
	if r == nil {
		return nil
	}
	out := &Resolver{
		sections:  make(map[string]map[string]any, len(r.sections)),
		headings:  make(map[string]string, len(r.headings)),
		withheld:  make(map[string]Problem, len(r.withheld)),
		displaced: map[string]bool{namespace: true},
		pins:      r.pins,
	}
	for ns, section := range r.sections {
		if ns != namespace {
			out.sections[ns], out.headings[ns] = section, r.headings[ns]
		}
	}
	for ns, p := range r.withheld {
		if ns != namespace {
			out.withheld[ns] = p
		}
	}
	for ns := range r.displaced {
		out.displaced[ns] = true
	}
	return out
}

// InDevRun is problems as a `rta plugin dev` run that registered a build under
// namespace states them: each one about a section of namespace says that the
// build, o, reads none of it, and every other is left as it was. problems
// itself is not changed.
//
// A section is judged once, at startup, against what answered to its namespace
// then: nothing, for a plugin that is not installed, or the installed copy the
// build now runs in place of. A call of the build that failed quoted that
// judgment, and about a plugin it had not run: "no plugin named "weather" is
// registered", of the plugin that had just answered, with a hint pointing at
// `rta plugin list`, which does not list it. What holds of every such section
// in the run is one thing, whatever startup made of it — the build reads none
// of it, since a dev run reaches a service with what it is passed — and the
// problem says that instead. A build that is the installed artifact byte for
// byte keeps what is pinned to it, and is not given these.
func InDevRun(problems []Problem, namespace string, o registry.Origin) []Problem {
	out := make([]Problem, len(problems))
	for i, p := range problems {
		if ns, _, _ := strings.Cut(p.Section, "@"); ns == namespace {
			p = Problem{Section: p.Section, Reason: o.Called(namespace) + " reads none of it",
				Hint: "a dev run reaches a service with what you pass it"}
		}
		out[i] = p
	}
	return out
}

// Section returns the heading For's values were written under — `pg@1a2b3c4d`
// as the operator wrote the pin, `sys` for a built-in — or "" when nothing
// was matched. A refusal of one of those values names it
// (plugin.Inputs.ConfigSection), since the namespace alone is not a line the
// file has for a plugin that must be pinned.
func (r *Resolver) Section(namespace string) string {
	if r == nil {
		return ""
	}
	return r.headings[namespace]
}

// RawSection returns whatever is written for namespace, under whichever
// heading names it, regardless of whether that heading's pin matches what is
// installed now.
//
// Never call this to decide what a capability runs with — For is the only
// path that enforces the pin, and rightly so (Resolve's whole argument is
// above). This exists for the one caller that is itself the mechanism by
// which an operator re-examines and re-authorises those values: an
// interactive config editor, which needs to show a stale section's values
// in order to fix the stale pin, not the declared defaults For would hand
// back for the same namespace.
//
// It does not enforce the file's provenance either, and that is the same
// decision one axis over. Resolve refuses every section of a config file
// nobody named; this one still answers, because the caller it exists for is
// the editor an operator uses to move those values somewhere that *is*
// honoured, and an editor that cannot show what is written cannot help
// anybody do that. It applies nothing. `rta doctor` is the other caller, and
// it must keep telling the truth about a file it is diagnosing.
//
// A namespace named under two headings — an old pin never cleaned up after
// an upgrade, alongside a new one — is resolved by taking the
// lexicographically last, for the same reason Resolve sorts before it
// iterates: whichever heading is picked, it is the same one twice running.
// `rta doctor` already reports every such section as its own problem, so the
// operator has visibility into the duplicate this function silently prefers
// one side of.
func RawSection(cfg config.Config, namespace string) (heading string, values map[string]any, found bool) {
	var headings []string
	for section := range cfg.Plugins {
		if ns, _, _ := strings.Cut(section, "@"); ns == namespace {
			headings = append(headings, section)
		}
	}
	if len(headings) == 0 {
		return "", nil, false
	}
	sort.Strings(headings)
	last := headings[len(headings)-1]
	return last, cfg.Plugins[last], true
}

// Check reports stated values of an applied section the catalogue cannot use
// as written: a value of a type its readers cannot read, a number outside
// every reader's range, an option none of them declares.
//
// Separate from Resolve because it needs the declarations and Resolve needs
// only the origins, and because these are reported once by `rta doctor`
// rather than on every call. A capability that ran and silently ignored a
// stated value is the failure this exists to prevent: the operator's file is
// right in their eyes, and nothing anywhere says otherwise.
func (r *Resolver) Check(reg *registry.Registry) []Problem {
	if r == nil || reg == nil {
		return nil
	}
	var problems []Problem
	namespaces := make([]string, 0, len(r.sections))
	for ns := range r.sections {
		namespaces = append(namespaces, ns)
	}
	sort.Strings(namespaces)

	for _, ns := range namespaces {
		// A key of an applied section with no reader here is one only a refused
		// capability reads: Resolve withheld any section stating another. What
		// that capability takes was written to rules this rta may be too old to
		// have, so the value is not judged.
		readers := Readers(reg, ns)
		for _, key := range slices.Sorted(maps.Keys(r.sections[ns])) {
			if len(readers[key]) == 0 {
				continue
			}
			f := SharedField(readers[key])
			v := r.sections[ns][key]
			// Before the Options check, and reported here for the reason the
			// rest of this function exists: a value whose type the handler
			// cannot read was not ignored, it was read as the zero — a
			// quoted `"true"` under a `tls` key left the connection
			// unencrypted while the file said otherwise. The host refuses
			// every call reading it now; this says so once, before any
			// call does.
			if problem, hint := plugin.StatedTypeProblem(f, v); problem != "" {
				problems = append(problems, Problem{Section: ns, Key: key,
					Reason: key + " " + problem, Hint: hint})
				continue
			}
			// Every capability reading it holds a number to its own range, so
			// one outside all of them runs everywhere with a bound nobody
			// wrote — worth saying, since the file then does not mean what it
			// says anywhere. Not echoed, like the type problem above.
			if bounds := f.Bounds(); bounds != "" {
				if _, ok := f.Range(v); !ok {
					problems = append(problems, Problem{Section: ns, Key: key, Replaced: true,
						Reason: key + " is outside what every capability reading it takes, " +
							"so each runs with its own nearest bound instead",
						Hint: "write a value " + bounds})
					continue
				}
			}
			if len(f.Options) == 0 {
				continue
			}
			// Matched the way a run matches it, in any case: `BASE32` runs as
			// base32, and a report calling it invalid sent the operator to
			// fix a file every call already reads correctly.
			for _, got := range OptionValues(v) {
				if _, named := f.CanonicalOption(got); got != "" && !named {
					problems = append(problems, Problem{Section: ns, Key: key,
						Reason: fmt.Sprintf("%s = %q is not one of the values %q accepts", key, got, f.Name),
						Hint:   "one of: " + strings.Join(f.Options, ", ")})
					break
				}
			}
		}
	}
	return problems
}

// Readers is every input of a namespace's capabilities that reads a config
// key, by that key: what a plugins: section may state for it, and the one
// answer to "what does this key mean" that doctor, `rta config set` and the
// schema all hold a stated value to.
func Readers(reg *registry.Registry, ns string) map[string][]plugin.Field {
	return readersIn(reg.Capabilities(), ns)
}

// ReadersOf is Readers for one plugin's declaration, which need not be the one
// registered: the build an upgrade moved to, before a run registers it.
func ReadersOf(p plugin.Plugin) map[string][]plugin.Field { return readersIn(p.Capabilities, p.Name) }

// Unused is the config keys that only capabilities this rta refuses to run read,
// of a plugin whose other readers are readers: what an operator stated for the
// whole of a plugin and nothing here uses yet. Every surface that says a key is
// read by nothing asks this first, since "remove it" is the wrong thing to say of
// a line the next rta reads.
//
// Each comes with the type the refused capability declares, "" when that is newer
// than this rta too, and with nothing else: its help, its options and its bounds
// are held to no rule (registry.Declared), and a value is not judged by them.
func Unused(refused []registry.Refused, readers map[string][]plugin.Field) map[string]plugin.Field {
	unused := map[string]plugin.Field{}
	for _, f := range refused {
		for _, in := range f.Capability.Inputs {
			if in.Config != "" && len(readers[in.Config]) == 0 {
				unused[in.Config] = plugin.Field{Name: in.Config, Config: in.Config, Type: in.Type}
			}
		}
	}
	return unused
}

// Waits is Unused asked of one key.
func Waits(refused []registry.Refused, readers map[string][]plugin.Field) func(key string) bool {
	unused := Unused(refused, readers)
	return func(key string) bool {
		_, waits := unused[key]
		return waits
	}
}

// readersIn is Readers over a list of capabilities, ns's among them.
func readersIn(caps []plugin.Capability, ns string) map[string][]plugin.Field {
	readers := map[string][]plugin.Field{}
	for _, c := range caps {
		if !strings.HasPrefix(c.ID, ns+".") {
			continue
		}
		for _, f := range c.Inputs {
			if f.Config != "" {
				readers[f.Config] = append(readers[f.Config], f)
			}
		}
	}
	return readers
}

// OptionValues is a stated value as the option strings a run compares: one
// for a scalar, each element of a list. A shape the type check above already
// passed. Exported for internal/profile, which holds a profile's `set:` to
// the same rule this holds a plugins: section to.
func OptionValues(v any) []string {
	switch list := v.(type) {
	case []any:
		out := make([]string, 0, len(list))
		for _, e := range list {
			out = append(out, fmt.Sprint(e))
		}
		return out
	case []string:
		return list
	}
	return []string{fmt.Sprint(v)}
}

// SharedField is what a config key accepts when several inputs read it: the
// widest range any of them allows, and every option any of them offers — or
// no Options at all when one of them takes free text. The rest is the first
// reader's, which for the ordinary case of one declaration copied across a
// namespace is every reader's.
//
// **One key is not one input.** A namespace's key serves every capability
// that declares it, and they need not agree about it: net's `timeout` is read
// by six capabilities with three different maxima, fs's `limit` by two, pg's
// by five with four. plugin.Resolve holds a number from the file inside each
// reader's own range, so a value some reader accepts is one every reader can
// run with, and the value to refuse — or, for doctor, to report — is one no
// reader accepts. Held to one field instead, as the three writers of a key
// each were — doctor to the last declared, `rta profile set` to the last by
// ID, the TUI's config editor to the first — a writer refused values most of
// the namespace takes and wrote ones the rest refused on every call, and the
// three disagreed with each other about the same key.
//
// The widest range rather than the union of them, because a Field holds one
// interval: two readers bounded 1..10 and 20..30 would let 15 through, which
// each then holds to its own nearest bound. No declaration does that.
func SharedField(readers []plugin.Field) plugin.Field {
	if len(readers) == 0 {
		return plugin.Field{}
	}
	f := readers[0]
	f.Options = nil
	free := false
	for _, r := range readers {
		if len(r.Options) == 0 {
			free = true
		}
		for _, o := range r.Options {
			if _, named := f.CanonicalOption(o); !named {
				f.Options = append(f.Options, o)
			}
		}
		f.Min = widest(f.Min, r.Min, false)
		f.Max = widest(f.Max, r.Max, true)
		f.Required = f.Required && r.Required
	}
	if free {
		f.Options = nil
	}
	return f
}

// widest is the looser of two bounds: nil, which is none, beats anything.
//
// A Duration's bounds are text with a unit ("5m"), so they are compared as the
// lengths of time they are: left as text number reads nothing of, a shared
// duration key lost its range and `rta profile set` stored a value no reader
// accepts and each then clamped, silently, on every call.
func widest(a, b any, upper bool) any {
	x, okA := number(a)
	y, okB := number(b)
	if ta, ok := a.(string); ok {
		if tb, ok := b.(string); ok {
			da, errA := plugin.ParseDuration(ta)
			db, errB := plugin.ParseDuration(tb)
			x, y, okA, okB = float64(da), float64(db), errA == nil, errB == nil
		}
	}
	if !okA || !okB {
		return nil
	}
	if (upper && y > x) || (!upper && y < x) {
		return b
	}
	return a
}

// number reads a declared bound, which Validate has already held to being a
// number of one of these shapes.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}
