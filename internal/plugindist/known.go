package plugindist

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The first-party index, known by name.
//
// For as long as rta shipped, there was no default index and the reason was
// concrete: the official repository did not exist, and hardcoding its future
// URL would have made rta reach for a name nobody controlled on the day
// somebody registered it. That reason ended when the repository was pushed.
//
// What survives is the shape of the decision. rta still attaches nothing on
// its own — `rta plugin index add official` is typed, once, and reaches one
// URL rta ships — and the name is *reserved*: `index add official <elsewhere>`
// is refused, so `official` in `index list`, in a lock entry or in a search
// result means the repository rta names here and cannot mean anything else.
// Without that, the word would be an assertion of provenance anybody could
// attach to any URL, which is the reason nothing in rta drew a rule from it
// before.
//
// Not auto-attached on first use, deliberately: that would have rta reach a
// network destination the operator never named, and the docs promise it does
// not. What rta may do is ask: `rta plugin install pg` with no index attached
// offers to attach this one, at a terminal, naming the URL, and a "yes" typed
// there is the operator naming the destination.
//
// A var rather than a const so a test can point the name at a repository on
// this machine; nothing outside this package writes it.
var knownIndexes = map[string]string{
	FirstPartyIndex: "https://github.com/this-is-tobi/rta-plugins",
}

// FirstPartyIndex is the name the first-party index is attached under.
const FirstPartyIndex = "official"

// firstParty is every plugin that repository publishes, by the name `rta
// plugin install` takes.
//
// Static, and in the binary, because the moment it is needed is the moment
// nothing else knows it: on a machine with no index attached, `rta pg` has no
// manifest to read, and fetching one to answer a word that may be a typo would
// reach the network for a guess. Before this the plugin hint was given or
// withheld by how close the word lay to a command: `rta pg` was told it meant
// "pkg" and `rta docker` that it meant "doctor", while `rta redis`, a word no
// command resembles, was told it was a plugin.
//
// A claim about names and nothing else: it grants nothing, installs nothing
// and is not consulted by anything that decides what may run. Whether a name
// is installable is still the attached index's statement, and what an install
// trusts is still the digest of the bytes it verified.
var firstParty = []string{
	"archive", "cnpg", "convert", "docker", "etcd", "github", "gitlab",
	"keycloak", "kube", "mariadb", "mysql", "openstack", "pdf", "pg",
	"qdrant", "redis", "s3", "terraform", "vault",
}

// firstPartyAliases are other names a first-party plugin is called by, and
// only the ones nobody would dispute: the long spelling of the service, which
// is what a person types before they have learned rta's short one.
var firstPartyAliases = map[string]string{
	"postgres":   "pg",
	"postgresql": "pg",
	"k8s":        "kube",
	"kubernetes": "kube",
}

// FirstPartyNames lists the first-party plugins, sorted.
func FirstPartyNames() []string { return slices.Clone(firstParty) }

// FirstParty is the first-party plugin a word names, spelled as `rta plugin
// install` takes it: the plugin's own name, or one it is known by.
func FirstParty(word string) (name string, ok bool) {
	word = strings.ToLower(word)
	if slices.Contains(firstParty, word) {
		return word, true
	}
	name, ok = firstPartyAliases[word]
	return name, ok
}

// FirstPartyHint answers a word that names a first-party plugin which is not
// installed: that it is one, and the command that gets it. "" for any other
// word.
//
// loaded says whether a plugin of that name is on this machine and running,
// and a word whose plugin is loaded gets nothing: `rta postgres` and `explain
// pg.qury` are typos for something that is there, and "`rta plugin install pg`
// installs it" would send the person to fetch what they already have. A nil
// loaded knows of nothing running, for a caller that has already established
// the plugin is absent.
//
// The command is the install and not the index attach, because the install is
// the whole of what the person wants and attaches the index itself when it has
// to (a terminal is asked first; anything else is told how).
func FirstPartyHint(word string, loaded func(namespace string) bool) string {
	name, ok := FirstParty(word)
	if !ok || (loaded != nil && loaded(name)) {
		return ""
	}
	install := "`rta plugin install " + name + "` installs it"
	if strings.ToLower(word) != name {
		return word + " is the first-party plugin " + name + " — " + install
	}
	return name + " is a first-party plugin — " + install
}

// WordHint answers a word typed where a plugin's name goes — a command, a
// capability's namespace, a profile's plugin key, the dashboard's search box —
// that is the name of a plugin: one that is on this machine and was not
// started, or one rta knows to be first-party and finds nowhere. ok is false
// for every other word.
//
// untrusted and failed are what discovery found and did not run, which the
// caller holds because they are this run's and not a thing to look up again. An
// installed plugin that is waiting for approval is answered first, and then one
// that failed to start, before the first-party answer is asked: a first-party
// name that is installed is not a plugin to install, and the one-line answer for
// it is `rta plugin trust`. Callers that went straight to FirstPartyHint sent
// the person to an install that answers "already installed", the command line
// and the dashboard's search among them.
//
// loaded is how the caller knows a plugin is already running, and a word whose
// plugin is gives no answer from FirstPartyHint (see there).
func WordHint(word string, loaded func(namespace string) bool,
	untrusted []pluginhost.Untrusted, failed []pluginhost.Failed) (hint string, ok bool) {
	for _, u := range untrusted {
		if strings.EqualFold(u.Name, word) && !u.Taken {
			// The command before the path: a line that does not fit (the
			// dashboard's search is one) loses its end, and a path of forty
			// characters in front of the command cut it off at 80 columns.
			return u.Name + " has not been approved to run — `rta plugin trust " + u.Name +
				"` approves the build installed at " + u.Path, true
		}
	}
	for _, f := range failed {
		if strings.EqualFold(f.Name, word) {
			return f.Name + " is installed and failed to start — `rta plugin list` says why", true
		}
	}
	if hint := FirstPartyHint(word, loaded); hint != "" {
		return hint, true
	}
	return "", false
}

// IndexedHint is the answer for a word an attached index has a plugin of. It
// reads the manifests on this machine and reaches no network.
func IndexedHint(word string) (hint string, ok bool) {
	listed, verr := Resolve(word)
	if verr != nil {
		return "", false
	}
	return word + " is a plugin in the " + listed.Index + " index — `rta plugin install " + word + "` installs it", true
}

// MissingHint is what a profile or a config section naming a plugin that is not
// registered is told to do: install it when it is one rta ships or an attached
// index carries, read why it did not start when it is installed and failed. A
// name that is none of these is asked whether it is a slip for one that is here,
// or that rta ships: "" when it is near nothing either.
//
// Here and not on each surface, because the dashboard's profiles pane had a copy
// that ended at the first-party names: for an entry `rta profile show` answered
// with the install or with "did you mean", the pane pointed at `rta plugin list`.
func MissingHint(namespace string, running []plugin.Plugin,
	untrusted []pluginhost.Untrusted, failed []pluginhost.Failed) string {
	names := make([]string, 0, len(running))
	for _, p := range running {
		names = append(names, p.Name)
	}
	loaded := func(name string) bool { return slices.Contains(names, name) }
	if loaded(namespace) {
		return ""
	}
	if hint, ok := WordHint(namespace, loaded, untrusted, failed); ok {
		return hint
	}
	if hint, ok := IndexedHint(namespace); ok {
		return hint
	}
	if guess := near.Word(namespace, append(names, FirstPartyNames()...)); guess != "" {
		return "did you mean `" + guess + "`?"
	}
	return ""
}

// FirstPartyHintFor is FirstPartyHint for a capability ID or a target that may
// be one: `pg.query` is missing for the reason `pg` is, and the namespace
// before the first dot is the plugin to name. registered is every capability
// the caller can see, which is how it knows whether that plugin is there.
func FirstPartyHintFor(target string, registered []plugin.Capability) string {
	namespace, _, _ := strings.Cut(target, ".")
	return FirstPartyHint(namespace, func(name string) bool {
		return slices.ContainsFunc(registered, func(c plugin.Capability) bool {
			return plugin.Namespace(c.ID) == name
		})
	})
}

// KnownIndexURL is the repository rta ships for name, if it ships one.
func KnownIndexURL(name string) (string, bool) {
	url, ok := knownIndexes[name]
	return url, ok
}

// knownIndexHint is the one line every "no index is attached" refusal
// carries: the command that attaches the first-party index, and the general
// form for any other.
func knownIndexHint() string {
	return "`rta plugin index add official` attaches the first-party index (" +
		knownIndexes["official"] + "); `rta plugin index add <name> <repository>` any other"
}

// NoIndexAttached is the refusal every command that needs an index returns
// when none is attached, so the places that used to spell it out cannot
// disagree about which command fixes it.
func NoIndexAttached() *view.Error {
	return view.Errorf("plugin.index.none", "no index is attached").WithHint(knownIndexHint())
}
