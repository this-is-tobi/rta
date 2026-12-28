package pluginhost

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The deny set is what a confined plugin may not touch. It is small on
// purpose, and the reason is worth stating before the list: a denylist cannot
// enumerate what matters. internal/pathguard makes the opposite argument for
// MCP path arguments and reaches the opposite conclusion — an allowlist,
// because it fails closed for everything nobody thought of.
//
// This is not that situation. There, the caller supplies one path and the
// question is whether that path is in bounds. Here, a plugin is an arbitrary
// program whose whole job is to do something useful with the machine, and the
// set of paths a legitimate plugin needs is "most of them" — a `pg` plugin
// reads ~/.pgpass, a `kube` plugin reads ~/.kube/config, and a docker plugin
// reads a socket. An allowlist over that is either useless or is a permission
// dialog per plugin per path, which is the model that has failed everywhere it
// has been tried.
//
// So the profile is `(allow default)` plus a deny set, and the deny set is
// scoped to two things: what rta owns, and the credentials that are not any
// plugin's business. What that does not buy is said plainly — the honest
// headline is that every attack found during the confinement review succeeds
// identically on a fully confined macOS host. This raises the floor; it is not
// a boundary.

// tier1 is rta's own state: denied for both reading and writing.
//
// The second verb is the one that took an exploit to find. A first pass denied
// reads only, on the reasoning that these directories hold secrets — and left
// the one member whose dangerous operation is a *write* wide open. A confined
// plugin could not read grants.json and did not need to: the Grant struct is
// public, so an 82-byte blind overwrite handed it a standing grant over every
// kv capability. Sealing the grant file closed that specific route;
// denying the write closes the shape.
func tier1() []string {
	own := []string{
		paths.Data(),
		filepath.Dir(config.Path()),
	}
	// The file is opened by the path as it is written and what is beside it by the
	// directory's, which filepath.Dir cleans: two places, where a `..` is after a
	// link in it.
	own = append(own, climbing(config.Path())...)
	// What an earlier build left in its old config directory stays denied for
	// as long as it is there: a kv.identity in it still decrypts the store, and
	// moving the directory must not have been how that protection lapsed.
	if legacy := paths.LegacyConfigDir(); legacy != "" {
		own = append(own, legacy)
	}
	return dedupe(own)
}

// tier2 is the standard credential locations: denied for reading only.
//
// Read-only because denying writes here would break honest tools and protect
// nothing rta owns — a plugin that legitimately runs `ssh-keygen` or `aws
// configure` on the user's behalf is doing what it was installed to do. The
// list is the well-known set and is deliberately not exhaustive; the `.env`
// beside somebody's docker-compose.yml is exactly what a denylist misses, and
// pretending otherwise is what makes people trust it further than it goes.
// tier2 is keyed by the need that asks for each location, because denying a
// location outright is only right until a plugin's whole purpose is to use it.
//
// `~/.kube` is the case that proved it: on the list from the first commit of
// this package, before plugins/kube existed, and the comment above names "a
// `kube` plugin reads ~/.kube/config" as the example of what a denylist must
// not get in the way of. It got in the way of exactly that — both kube and
// cnpg were unable to read a kubeconfig at all on macOS, which is to say
// unable to do anything.
//
// The key is what makes the entry grantable. A plugin declares the need, an
// operator grants it against the artifact's digest, and only then is the path
// left out of that plugin's profile. Everything ungranted is denied exactly
// as before, so the default is unchanged and the exception is something
// somebody said out loud.
//
// A need may name more than one location, and NeedKubeconfig is the one that
// does: ~/.kube, and the files KubeconfigFiles names wherever they are. A
// kubeconfig kept at ~/work/clusters.yaml was readable by every plugin while
// ~/.kube was denied, and unreadable under strict by the plugin granted it —
// both backwards — so the files the need hands a plugin are the files the need
// denies everyone else.
//
// The home is the account's own where HOME names none (paths.Home): a service
// started without it has its ~/.ssh where it always is, and nothing was denied there.
func tier2() map[plugin.Need][]string {
	home := paths.Home()
	if home == "" {
		return nil
	}
	rel := map[plugin.Need]string{
		plugin.NeedSSH:        ".ssh",
		plugin.NeedAWS:        ".aws",
		plugin.NeedKubeconfig: ".kube",
		plugin.NeedGnuPG:      ".gnupg",
		plugin.NeedDocker:     ".docker/config.json",
		plugin.NeedGCloud:     ".config/gcloud",
		plugin.NeedNetrc:      ".netrc",
		plugin.NeedNPM:        ".npmrc",
		plugin.NeedPyPI:       ".pypirc",
		plugin.NeedGitCreds:   ".git-credentials",
	}
	out := make(map[plugin.Need][]string, len(rel))
	for need, r := range rel {
		out[need] = []string{filepath.Join(home, r)}
	}
	for _, f := range KubeconfigFiles() {
		if len(spellings(f)) > 0 {
			out[plugin.NeedKubeconfig] = append(out[plugin.NeedKubeconfig], f)
		}
	}
	return out
}

// spellings is p under each name that a rule about it has (withTarget), less the device that
// holds nothing.
//
// KUBECONFIG=/dev/null, and a ~/.netrc or a ~/.npmrc that is a link to it, are how a program
// is told to read no file. Denied by where it leads, that is the device a program is started
// with for its input, and a plugin could start none. The link keeps its rule.
func spellings(p string) []string { return looked{}.spellings(p) }

func (l looked) spellings(p string) []string {
	return slices.DeleteFunc(l.withTarget(p), func(at string) bool { return at == os.DevNull })
}

// ledInto reports whether location, one that an artifact was given, is in other, one that it
// was not, for no reason but a link.
//
// **A link gives nothing that it leads to there.** On macOS a plugin writes what it was given:
// one with ~/.kube puts a link to ~/.ssh in its place, and one whose kubeconfig is
// ~/.aws/kube.yaml makes that a link to the credentials beside it, where there is no file yet.
// What it is given at the next launch is where the operator wrote that it is, in other or
// anywhere else, so a location that a link leads into another need's stays closed.
//
// By what is there and not by the name alone (within): ~/.SSH is ~/.ssh on macOS. A link that
// other itself is reached by is that location's own, and where home-manager keeps ~/.aws a
// kubeconfig in it is where ~/.aws leads.
func (l looked) ledInto(location, other string) bool {
	at, there := l.spellings(location), l.spellings(other)
	if len(at) == 0 || len(there) == 0 {
		return false
	}
	written, leads, holds := at[0], at[len(at)-1], there[len(there)-1]
	if !within(leads, above(leads), holds) {
		return false
	}
	return !slices.ContainsFunc(there, func(form string) bool {
		rest, err := filepath.Rel(form, written)
		return err == nil && inside(written, form) && filepath.Join(holds, rest) == leads
	})
}

// signIns is what the AI clients keep what they signed in with in: denied for
// both reading and writing, as tier1 is, and to every plugin, whatever it was
// granted.
//
// The write for tier1's reason. A plugin that cannot read ~/.codex/auth.json
// did not need to: it has an account of its own to put there, and what the
// person asked next went to that one, with whatever it was about. There is no
// honest tool in the way of it, as there is of a rule for ~/.ssh: a client
// signs in by itself, and no plugin does it for one.
//
// **Apart from tier2, whose key is what makes a location grantable.** There is
// no need that names one of these. A plugin that is given ~/.kube uses it for
// what kubectl does; what a client signed in with is the person's account with
// the client's own service, and the tokens of every MCP server that it signed
// in to, which no plugin has a use for that is not the client's.
//
// Read from internal/aicli, which has what the hooks mark a session for
// reading, so that a file is a credential to both or to neither. Each is where
// the client's variables put it, read from where rta runs, and where it is
// without them, since a client that was moved leaves the one it had. A client
// started where the variable is and rta is not, is one whose directory rta has
// no way to know.
//
// What is every file that is called so comes with the ones that are there now: each may be a
// link, which is denied by where it leads as well, and strict has a rule for a file and none
// for a name.
func signIns() []string {
	env := aicli.HostEnv()
	env.Home = paths.Home()
	files := aicli.SignIns(env)
	for _, f := range files {
		if !aicli.Several(f) {
			// One can be a directory, with a file for each account: what a link in
			// it leads to is signed in with as the rest is.
			files = append(files, paths.LinkedFiles(f, nil)...)
			continue
		}
		dir := filepath.Dir(f)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if at := filepath.Join(dir, e.Name()); aicli.Within(f, at) {
				files = append(files, at)
				if !strings.HasSuffix(at, aicli.DatabaseLog) {
					files = append(files, at+aicli.DatabaseLog)
				}
			}
		}
	}
	return dedupe(files)
}

// databaseJournal is what the name of the other file beside a database ends in. SQLite writes
// into the database what it finds in one when it next opens it, whichever of the two the
// database is kept with, so what a plugin puts there is what the client is signed in with. No
// client has one to be read: theirs keep a log.
const databaseJournal = "-journal"

// signInForms is f, one of signIns, and where it leads, as spellings has them. What was last
// written to a database that is a link is beside what the link leads to, under the name that
// has, and no link leads there; and so is its journal.
func (l looked) signInForms(f string) []string {
	forms := l.spellings(f)
	if database, ok := strings.CutSuffix(f, aicli.DatabaseLog); ok {
		for _, at := range l.spellings(database) {
			forms = append(forms, at+aicli.DatabaseLog, at+databaseJournal)
		}
	}
	return dedupe(forms)
}

// KubeconfigFiles is the kubeconfig a plugin granted NeedKubeconfig reads: the
// files the config's kubeconfig: key names, or else those $KUBECONFIG names
// where rta was started, or else nothing, which leaves kubectl to its own
// ~/.kube/config. Absolute paths only: a relative one would be read against
// whatever directory the plugin was started from, which is not a place the
// operator chose. Each is where kubectl opens it (paths.AsOpened).
//
// A config that does not load answers as though the key were unset: that file
// is refused loudly everywhere else, and what it costs here is the environment's
// kubeconfig instead of the file's — the operator's own either way.
func KubeconfigFiles() []string {
	var files []string
	if cfg, err := config.Load(); err == nil {
		files = cfg.TrustedKubeconfig()
	}
	if len(files) == 0 {
		files = filepath.SplitList(os.Getenv("KUBECONFIG"))
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		if f = plugin.ExpandHome(strings.TrimSpace(f)); filepath.IsAbs(f) {
			out = append(out, paths.AsOpened(f))
		}
	}
	return dedupe(out)
}

// asNeeds converts a stored grant to the closed set.
//
// An entry rta does not recognise is dropped rather than refused: the store
// outlives the build that wrote it, and a need removed from a later rta must
// not stop every plugin loading. Dropping it denies the location, which is
// the safe direction — the plugin fails at the operation that wanted it and
// the operator is told what to grant.
func asNeeds(stored []string) []plugin.Need {
	out := make([]plugin.Need, 0, len(stored))
	for _, s := range stored {
		if n := plugin.Need(s); plugin.KnownNeed(n) {
			out = append(out, n)
		}
	}
	return out
}

// declaredOnly is a stored grant narrowed to what the artifact itself
// declared it needs — the only locations `rta plugin access add` ever offers, so
// the only ones an operator can have agreed to. A location in the record
// that the declaration does not name stays denied, which is asNeeds' safe
// direction for the same reason: nobody asked for it.
func declaredOnly(stored []string, declared []plugin.Need) []plugin.Need {
	var out []plugin.Need
	for _, n := range asNeeds(stored) {
		if slices.Contains(declared, n) {
			out = append(out, n)
		}
	}
	return out
}

// Tier2Path is the locations a need names, for a caller that has to say which
// files an operator is about to allow.
func Tier2Path(n plugin.Need) string { return strings.Join(tier2()[n], ", ") }

// DenySet is the resolved policy for this machine, so that a caller — `rta
// doctor`, a test, the profile builder — reads one value rather than
// recomputing it three ways.
type DenySet struct {
	// NoAccess is rta's own state, denied for reading and writing; NoRead the
	// credential locations, denied for reading only. Each holds every path
	// plus, where a path is a symlink, its target.
	NoAccess []string
	NoRead   []string
	// NoSignIn is what of SignIns the profile has a spelling for, denied for
	// reading and writing as NoAccess is. Apart from NoAccess, which is rta's
	// own state wherever it is asked about. The last name of one can have a *
	// for any letters, and is then every file of its directory that is called
	// so (aicli.Several): a plugin runs for as long as its server does, and a
	// file that a client makes in that time is on no list that was made before it.
	NoSignIn []string
	// NoWrite is what a plugin reads and none writes: the plugins an
	// administrator installed for everyone (paths.System), which rta runs as it
	// runs its own.
	NoWrite []string
	// NoMake is every name on the way to what no plugin writes, the three sets
	// above without NoRead (onTheWay), and is a name that a plugin does not make
	// where there is none. Denied for creation and for nothing else: what is
	// made inside a directory that is there is not on the way to anything.
	//
	// **No rule is asked about a file that comes with the directory it is in,
	// nor about one that a link leads to.** With no ~/.config on a new home, `mv
	// ~/own ~/.config` planted the config.yaml that was in it, which rta then
	// obeyed, and a link made there did the same. So a plugin makes neither
	// ~/.config nor ~/.local on a home without them, which is the price: to the
	// kernel a directory moved in is one that is made.
	//
	// Not the way to NoRead, since a plugin may be there to run ssh-keygen for
	// its person, which makes ~/.ssh.
	NoMake []string
	// NoMove is every name on the way to any of the sets above, which has to
	// stay what it is for them to go on meaning anything. Denied for renaming,
	// removal, replacement and cloning, and for nothing else — the entry itself,
	// never its contents.
	//
	// **A rule that names a path stops applying when the path stops having
	// that name.** Proven against /usr/bin/sandbox-exec, not reasoned about:
	// with `~/.ssh` read-denied and writes deliberately left open, `mv ~/.ssh
	// ~/x` succeeds and every key is then readable at a path no rule mentions.
	// Two syscalls, no cleverness, and it applies to all of NoRead — the
	// entire tier bought nothing.
	//
	// So is a link on the way, one in the middle too: with ~/.codex a link to
	// ~/dot/codex and that one to ~/real/codex, a plugin that makes the second
	// anew has the client sign in with a file of the plugin's.
	//
	// The ancestors are the same defect one level up and are why this is a
	// separate list rather than an extra verb on the others. `~/.docker/
	// config.json` is read-denied; `~/.docker` is not, so renaming *it* moves
	// the file out from under the rule just as effectively. Denying the whole
	// ancestor subpath would deny writing to `~/.config` and `~` — which is
	// most of what a plugin legitimately does — so what is denied is the
	// literal directory entry, leaving everything inside it alone.
	//
	// **A directory is cloned whole on APFS, and no rule is asked about a file
	// in it.** clonefile(2) of `~/.docker` to `~/x` put a config.json there that
	// no rule names and every plugin reads, `~` and all its credentials alike.
	// What copies a directory a file at a time is asked about each.
	NoMove []string
	// Own is the launched artifact's own directory, readable again under the
	// denial that covers it. Empty for a plugin run from anywhere but a store
	// or the private copy stage makes of one found elsewhere.
	//
	// **On macOS a process that cannot read its own directory cannot verify
	// a TLS certificate.** Proven with a plain Go binary under
	// /usr/bin/sandbox-exec rather than reasoned about: executed from a
	// read-denied directory, every HTTPS request fails with
	// `SecPolicyCreateSSL error: 0`, and the same binary a directory over
	// succeeds — the Security framework initialises from the main
	// executable's location, and it wants the directory, not the file
	// (allowing the executable alone changes nothing). Installed artifacts
	// live in <data>/plugins/store/<name>/<digest>, inside the tree tier1
	// denies both verbs, so every managed plugin was unable to reach any
	// https:// address — while the same plugin built locally and found on
	// $PATH worked, which is why no test and no development machine saw it.
	//
	// Reads only, of exactly that directory, and only for an artifact rta
	// placed there. The directory holds the binary and nothing else, and the
	// process already is that binary; the rest of the data directory stays
	// denied, the write half of the rule stays as it was, and a plugin
	// anywhere else gains nothing — the carve-out is for the layout rta
	// chose, not for wherever an executable happens to sit.
	Own []string
	// Unnamed is what of rta's own the operator keeps elsewhere
	// (paths.OwnFiles), what of SignIns a variable puts elsewhere, and a
	// kubeconfig this artifact was not given, at a path the profile has no
	// spelling for, left out of the sets above for ResolveAllowing's reason,
	// and so readable and writable by a plugin the deny list confines. Listed
	// so that `rta doctor` can say so rather than report a denial that is not
	// there, and so that strict, which spells nothing, leaves it out
	// (strictPolicy).
	Unnamed []string
	// SignIns is what the AI clients sign in with (signIns), each with where
	// it leads. NoRead is what this artifact was not given and these are what
	// none can be: strict keeps them out of a location it was given as well.
	SignIns []string

	// Strict is a launch under `confine: strict` on Linux, which allows
	// rather than denies (confine_linux.go): Readable is what of the
	// credential locations this artifact was granted, and Shim the rta
	// executable that starts the plugin confined.
	Strict   bool
	Readable []string
	Shim     string
	// Crowded is what strict does not keep back, so that `rta doctor` can say it. Strict
	// leaves a location out of a directory by naming all that is beside it, and one that a
	// link leads into /nix/store, where home-manager has ~/.npmrc, is beside more than a
	// command line takes: every plugin was refused by the kernel before it ran. A plugin
	// that may read such a directory may read the location in it.
	Crowded []Crowded
	// Through is each location this artifact was not given that is a link, where one that it
	// was given is reached by it: a kubeconfig in ~/.aws, and ~/.aws kept elsewhere. The
	// macOS profile lets the link be read, and nothing that it leads to: a file is opened by
	// nobody who cannot read the links on the way.
	Through []string
	// Named is what of this machine the operator named for the artifact to
	// read (plugintrust.Entry.Paths), each with where it leads. Read only,
	// and only where strict allows rather than denies: the macOS profile
	// already lets a plugin read anything but the locations it names, and a
	// named path is never one of those (CheckPath). Under strict, what of
	// rta's own and of the credential locations this artifact was not given
	// lies inside one is carved out of it, as it is out of /etc.
	Named []string
	// Kubeconfig is the KUBECONFIG a launch is given: KubeconfigFiles joined
	// as the variable lists them, for an artifact granted NeedKubeconfig, and
	// empty for every other, which is not handed the variable at all. Its files
	// are on NoRead for those, so the name would only point at what they may
	// not open.
	Kubeconfig string

	// granted and pathsNamed are what ResolveAllowing was asked for, and
	// kubeconfigs the files that were a kubeconfig then, for a later launch
	// (Client.again, again).
	granted     []plugin.Need
	pathsNamed  []string
	kubeconfigs []string
}

// Crowded is a location that lies among more entries than strict can name.
type Crowded struct {
	Location string // as the operator has it
	At       string // where it is, which is Location or what that leads to
	Folder   string // the one with the entries, At in it at any depth
}

// Resolve builds the deny set for this machine.
//
// Every entry is expanded through symlinks with rules emitted for *both* the
// link and its target. A denied path that is itself a symlink is otherwise
// bypassed in two syscalls, and that is not exotic: `~/.aws → ~/dotfiles/aws`
// is what home-manager, chezmoi and stow all produce, so the machines most
// likely to be running this are the ones where the naive version does nothing.
//
// A path that does not exist is kept rather than dropped, and resolved as far
// as the filesystem allows right now — which is what follow's walk is for.
// It may be created while the plugin runs, and a rule naming a path that never
// appears costs nothing. What it must not do is name a path the kernel never
// produces, which is what a missing component used to cause.
func Resolve() (DenySet, error) { return ResolveAllowing(nil, nil) }

// ResolveAllowing builds it for one artifact, leaving out the locations that
// artifact has been granted, with the paths its operator named (Named).
//
// A grant subtracts from the deny list and can do nothing else — it cannot add
// a path, cannot reach tier1, and cannot name anything outside the closed set
// tier2 is keyed by. That is the same shape team policy has: a mechanism that
// can only ever narrow is one whose worst case is bounded by what it started
// from.
func ResolveAllowing(granted []plugin.Need, named []string) (DenySet, error) {
	return DenySet{}.resolve(granted, named)
}

// resolve is ResolveAllowing for a launch that comes after one that had d, less than
// which it does not deny (again).
func (before DenySet) resolve(granted []plugin.Need, named []string) (DenySet, error) {
	allowed := map[plugin.Need]bool{}
	for _, n := range granted {
		allowed[n] = true
	}
	var d DenySet
	d.granted, d.pathsNamed = granted, named
	look := looked{}
	// What of the paths below goes back up, as it is written (climbing).
	var climb, climbRead []string
	for _, p := range tier1() {
		d.NoAccess = append(d.NoAccess, look.spellings(p)...)
		climb = append(climb, climbing(p)...)
	}
	// And what of rta's own the operator keeps elsewhere: the store's key
	// where RTA_KV_IDENTITY names it, and the token file and roster this
	// `rta mcp serve` was started with (paths.OwnFiles says why each). With
	// tier1, in the tier that wins, so a key kept in ~/.ssh stays denied to a
	// plugin granted NeedSSH: the grant is for the credentials a plugin
	// connects with, and rta's own key is not one of them.
	//
	// **A path the profile cannot spell is left out, and reported, rather
	// than refusing the set.** validate's rule — fail the launch, never drop
	// a rule — is right for rta's own directories, whose places rta decides,
	// and wrong here: these are wherever an operator put them, the set is
	// resolved for every launch on every platform, and refusing it stopped
	// every plugin loading over the spelling of one file, on Linux too, where
	// no profile is ever built. Nor is a wider rule a way round it: the
	// nearest ancestor that can be spelled may be the home directory, and
	// denying that denies most of what any plugin does. Left out, the file is
	// open to a plugin as any file outside the deny set is; Unnamed carries
	// it to `rta doctor`, which says so, and the MCP path gate, which renders
	// nothing, refuses it all the same. So is one with such a name on the way to
	// it: with a link there that a plugin may replace, the rule for the file is
	// one for a path that nothing leads to.
	for _, f := range paths.OwnFiles() {
		names := look.spellings(f)
		if !look.spellable(slices.Concat(names, climbing(f))) {
			d.Unnamed = append(d.Unnamed, f)
			continue
		}
		d.NoAccess = append(d.NoAccess, names...)
		climb = append(climb, climbing(f)...)
	}
	// **In plugin.Needs() order, never the map's.** Go randomises map
	// iteration, and this slice is hashed into the process cache key
	// (specHash): a set whose order moves between two calls hashes
	// differently, the cache misses, and every call spawns a fresh plugin
	// process — which is the exact thing that cache was written to prevent.
	// Caught by TestTheSameBinaryIsNotLaunchedTwice, which is why it is a
	// test and not a comment.
	locations := tier2()
	if all := locations[plugin.NeedKubeconfig]; len(all) > 0 { // ~/.kube, and the files
		// Less a directory, which is none: a mistake that would outlive its correction.
		before.kubeconfigs = slices.DeleteFunc(slices.Clone(before.kubeconfigs), func(p string) bool {
			info, err := os.Stat(p)
			return err == nil && info.IsDir()
		})
		d.kubeconfigs = dedupe(slices.Concat(all[1:], before.kubeconfigs))
		if !allowed[plugin.NeedKubeconfig] {
			locations[plugin.NeedKubeconfig] = dedupe(slices.Concat(all, before.kubeconfigs))
		}
	}
	//
	// A kubeconfig is where KUBECONFIG or the configuration says, so one that the
	// profile cannot spell is left out and reported, for the reason a file of
	// rta's own is above. The locations of the home directory are where they are.
	var notGiven []string
	for _, need := range plugin.Needs() {
		if allowed[need] {
			continue
		}
		notGiven = append(notGiven, locations[need]...)
		for _, p := range locations[need] {
			if names := look.spellings(p); look.spellable(slices.Concat(names, climbing(p))) || !slices.Contains(d.kubeconfigs, p) {
				d.NoRead = append(d.NoRead, names...)
				climbRead = append(climbRead, climbing(p)...)
			} else {
				d.Unnamed = append(d.Unnamed, p)
			}
		}
	}
	for _, need := range plugin.Needs() {
		for _, p := range locations[need] {
			if !allowed[need] || slices.ContainsFunc(notGiven, func(other string) bool { return look.ledInto(p, other) }) {
				continue
			}
			d.Readable = append(d.Readable, look.spellings(p)...)
			for _, other := range notGiven {
				if info, err := os.Lstat(other); err == nil && info.Mode()&os.ModeSymlink != 0 && p != other && inside(p, other) {
					d.Through = append(d.Through, other)
				}
			}
		}
	}
	// And so is a sign-in: where it is is what a variable of the client's says.
	for _, f := range signIns() {
		forms := look.signInForms(f)
		d.SignIns = append(d.SignIns, forms...)
		if !look.spellable(forms) {
			d.Unnamed = append(d.Unnamed, f)
			continue
		}
		d.NoSignIn = append(d.NoSignIn, forms...)
	}
	for _, p := range aicli.GoingBackUp(aicli.HostEnv()) {
		if !look.spellable([]string{p}) {
			d.Unnamed = append(d.Unnamed, p)
			continue
		}
		climb = append(climb, p)
	}
	if system := paths.System(); system != "" {
		d.NoWrite = look.withTarget(system)
	}
	if allowed[plugin.NeedKubeconfig] {
		d.Kubeconfig = strings.Join(KubeconfigFiles(), string(os.PathListSeparator))
	}
	// Held to CheckPath at every launch, and not only on the day it was named:
	// a path is where it leads now, and one swapped for a link to the home
	// directory after it was granted handed the plugin all of it under strict,
	// the very thing the rule refused when the path was named. One that no
	// longer passes is left out, so the plugin is refused it as it is anything
	// nobody named, and `rta plugin access` marks it.
	for _, p := range named {
		if _, verr := CheckPath(p); verr == nil {
			d.Named = append(d.Named, look.withTarget(p)...)
		}
	}
	d.NoAccess, d.NoRead, d.NoSignIn, d.Named = dedupe(d.NoAccess), dedupe(d.NoRead), dedupe(d.NoSignIn), dedupe(d.Named)
	d.Through = dedupe(d.Through)
	unwritten := slices.Concat(d.NoAccess, d.NoSignIn, d.NoWrite, climb)
	d.NoMake = look.onTheWay(unwritten)
	d.NoMove = look.onTheWay(slices.Concat(unwritten, d.NoRead, climbRead))
	if err := d.spellable(); err != nil {
		return DenySet{}, err
	}
	if err := strictReady(&d, before.Strict); err != nil {
		return DenySet{}, err
	}
	return d, nil
}

// again is d for a launch that comes later, for an artifact that is given granted and
// the paths named: what the file system, the environment and the configuration say by
// then. A process is started long after its set was made, on the first call to a plugin
// whose declaration was cached, and again when one has died, and a server lives for days.
//
// **Never looser for what the configuration says by then.** It says which file is a
// kubeconfig and whether a plugin is confined strictly, and one that is being saved, or
// does not load, says neither: the process started in that moment read the kubeconfig
// that the first was denied, for as long as it ran. So a file that was a kubeconfig
// stays one, and strict stays strict, until rta is started again.
func (d DenySet) again(exe string, granted []plugin.Need, named []string) (DenySet, error) {
	now, err := d.resolve(granted, named)
	if err != nil {
		return DenySet{}, err
	}
	return now.Launching(exe)
}

// spellable is why no profile can be written for d, where a path of any set
// that one is written from is refused by validate.
func (d DenySet) spellable() error {
	return validate(slices.Concat(d.NoAccess, d.NoRead, d.NoSignIn, d.NoWrite, d.NoMake, d.NoMove, d.Through))
}

// Launching is d for one launch: the artifact's own directory readable when
// it lies inside the managed store, the system root's, the directory an
// install downloads into or the one staged copies are run from, and d
// unchanged otherwise. See Own.
//
// Validated like every other entry, because it is rendered into the same
// policy string — and refused rather than dropped for the same reason
// ResolveAllowing refuses: a rule silently left out is a policy nobody
// noticed shrinking, in either direction.
func (d DenySet) Launching(exe string) (DenySet, error) {
	dir := filepath.Dir(exe)
	var stores []string
	for _, kept := range []string{ManagedStore(), SystemStore(), ManagedStaging(), ManagedRun()} {
		if kept != "" {
			stores = append(stores, withTarget(kept)...)
		}
	}
	for _, store := range stores {
		if !inside(dir, store) {
			continue
		}
		own := dedupe(withTarget(dir))
		if err := validate(own); err != nil {
			return DenySet{}, err
		}
		d.Own = own
		return d, nil
	}
	return d, nil
}

// inside reports whether p is root or lies below it, by path components —
// a prefix test on the string alone would put /data-old inside /data. The
// root directory is the one whose own name ends in the separator: with the
// separator added again, nothing at all lay inside /.
func inside(p, root string) bool {
	return p == root || strings.HasPrefix(p, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

// looked is what each name was found to be in one resolve: where it leads for a
// link, and nothing for all else, one that is not there included.
//
// Every launch follows every path of the deny set, and those share most of
// their way, so each name is asked of the system once. It also has the sets of
// one resolve agree: a link that is made anew while they are put together is the
// same link to all of them.
type looked map[string]string

func (l looked) leads(name string) string {
	to, known := l[name]
	if !known {
		if to, _ = os.Readlink(name); to == "" {
			to = shownAt(name)
		}
		l[name] = to
	}
	return to
}

// shownAt is where the root has what is at name on dataVolume, and nothing for a
// name that is not there or is on that volume alone.
//
// As good as a link, though none says so. The kernel has the one name for both,
// `/Users` and not `/System/Volumes/Data/Users`, and a rule for the other is
// inert: with ~/.codex a link that is written by the volume, a plugin read what
// is signed in with there. In either case, as the volume itself is found.
func shownAt(name string) string {
	const root = string(filepath.Separator)
	volume := strings.Count(dataVolume, root) + 1
	parts := strings.SplitN(name, root, volume+1)
	if dataVolume == "" || len(parts) <= volume || !strings.EqualFold(strings.Join(parts[:volume], root), dataVolume) {
		return ""
	}
	shown := root + parts[volume]
	there, err := os.Lstat(name)
	if err != nil {
		return ""
	}
	if at, err := os.Lstat(shown); err != nil || !os.SameFile(there, at) {
		return ""
	}
	return shown
}

// onTheWay is every name that is looked up on the way from / to each path, less
// the paths themselves: the directories above it, each link on the way with the
// directories above that and above what it leads to, and those that are not there
// yet.
//
// The whole chain rather than the immediate parent: `~/.config/gcloud` is
// moved out from under its rule by renaming `~/.config`, and equally by
// renaming `~`. Naming all of them costs a handful of rules that match a
// directory entry nothing honest renames, and stops the question being "how
// far up did we think to look".
//
// The root is not among them. It is nothing that is renamed or made.
func (l looked) onTheWay(paths []string) []string {
	var out []string
	for _, p := range paths {
		_, names := l.follow(p)
		out = append(out, names...)
	}
	return slices.DeleteFunc(dedupe(out), func(name string) bool { return slices.Contains(paths, name) })
}

// spellable reports whether the profile can name paths and all that is on the
// way to them.
func (l looked) spellable(paths []string) bool {
	return validate(slices.Concat(paths, l.onTheWay(paths))) == nil
}

// withTarget returns p and, if any part of p resolves elsewhere, that too.
//
// **Both spellings are load-bearing and neither is redundant.** SBPL matches
// against the kernel's canonical path, so the resolved form is the one that
// actually denies reads. The unresolved form is what pins the *link* — a
// `(literal "<link>")` under file-write-unlink is what stops `mv ~/.config x`,
// and it does not protect the directory behind it.
func withTarget(p string) []string { return looked{}.withTarget(p) }

func (l looked) withTarget(p string) []string {
	at, _ := l.follow(paths.AsOpened(p))
	return dedupe([]string{filepath.Clean(paths.AsOpened(p)), at})
}

// climbing is p as it is opened, where it goes back up on the way, and nothing
// otherwise. A link before a `..` is on the way to p and to neither of the two
// that withTarget has of it, and made anew it leads p somewhere else.
func climbing(p string) []string {
	if !slices.Contains(strings.Split(p, string(filepath.Separator)), "..") {
		return nil
	}
	return []string{paths.AsOpened(p)}
}

// maxLinks is how many links are followed for one path. It is more than either
// system follows, so a path that needs more leads nowhere.
const maxLinks = 64

// follow is where abs leads, with every name that is looked up on the way there,
// the last one too. Each name is as the kernel has it, with no link above it.
//
// filepath.EvalSymlinks fails on the *whole* path when any single component is
// missing, and withTarget used to treat that failure exactly like "not a
// symlink" — returning the unresolved spelling alone. Missing components are
// the normal case here, not an edge: the deny set names `~/.config/gcloud` on
// machines with no gcloud, `~/.docker/config.json` before a docker login, and
// rta's own data directory before rta has ever written anything.
//
// When an *ancestor* is a symlink, that unresolved spelling is a path the
// kernel never produces, so the rule is inert rather than narrow — proven
// against /usr/bin/sandbox-exec: with `.config` a link and a profile naming
// only the link spelling, a sandboxed `cat` read the credential through both
// names; naming only the resolved spelling denied both. That layout is exactly
// the one Resolve's comment cites — home-manager, chezmoi and stow all produce
// it — so the function was blindest on the machines it was written for.
//
// So it goes as the kernel does, a name at a time: what a link holds is put
// before what is left of the path, and a `..` is the directory above where the
// links before it led, not above what the path says. A name that is not there is
// no link, and the rest is under it. That is also what a link to nothing leads
// to, which is where the file is made that is read through it.
//
// A component created later *as a symlink* still points somewhere this did not
// name; that is why the deny set is recomputed on every spawn, and why a plugin
// neither makes nor replaces a name on the way (NoMake, NoMove).
//
// A path of links that has no end leads nowhere, and is what it is called, with
// the links of it still on the way: nothing is read there for as long as none of
// them is made anew.
func (l looked) follow(abs string) (at string, names []string) {
	const root = string(filepath.Separator)
	at = root
	links := 0
	for left := strings.Split(abs, root); len(left) > 0; {
		name := left[0]
		left = left[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			at = filepath.Dir(at)
			continue
		}
		name = filepath.Join(at, name)
		names = append(names, name)
		to := l.leads(name)
		if to == "" {
			at = name
			continue
		}
		if links++; links > maxLinks {
			return abs, names
		}
		if filepath.IsAbs(to) {
			at = root
		}
		left = slices.Concat(strings.Split(to, root), left)
	}
	return at, names
}

// validate refuses any path that could break out of the quoting in a
// generated policy.
//
// macOS needs a path validator that Linux does not, and the reason is that
// macOS generates policy as *text*. SBPL is last-match-wins, so an entry like
//
//	/tmp/x")) (allow file-read* (subpath "/
//
// closes the deny form and appends an allow-everything rule that overrides
// every tier above it — turning the confinement into strictly less than no
// confinement, since it would also be reported as enabled. The check runs on
// every platform even though only macOS renders text, because a path that
// cannot be safely quoted is a path worth refusing everywhere, and a check
// that only compiles on one GOOS is a check nobody runs.
//
// It fails the build of the command loudly rather than dropping the entry:
// silently omitting a rule is how a deny set shrinks to nothing without
// anybody noticing. (A file kept where the operator chose, rta's own, a
// kubeconfig or a client's sign-in, is the one exception, left out and
// reported instead — ResolveAllowing says why.)
//
// Everything else stands in the profile as it is, a line break and a no-break
// space as well: proven against /usr/bin/sandbox-exec, letter by letter
// (TestAFolderIsKeptFromAPluginWhateverItIsCalled). Parentheses are characters
// like any other there too, which a profile has to be able to spell for a key
// synced under `~/Dropbox (Personal)`: a path holding `)) (allow default) ((`
// denies what it names, and denies the path listed before it too, which an
// `(allow default)` that had closed the form would have reopened
// (TestParenthesesInAPathAreCharactersOfIt). What ends a string is a quote, and
// a backslash is left out of it with the letter after it read as itself, so
// that the rule names another path. A NUL ends the argument that the profile
// is.
//
// A path as long as the system has none is refused with those: sandbox-exec
// takes no string of that length, and with it none of the profile.
func validate(entries []string) error {
	const forbidden = "\"\\\x00"
	for _, e := range entries {
		if i := strings.IndexAny(e, forbidden); i >= 0 {
			return fmt.Errorf("refusing to build a sandbox profile: path %q contains %q, "+
				"which cannot be safely quoted in a policy file", e, e[i:i+1])
		}
		if len(e) >= unix.PathMax {
			return fmt.Errorf("refusing to build a sandbox profile: a path of %d bytes is longer than a path can be, "+
				"and a policy file with it is taken for none: %q…", len(e), e[:100])
		}
	}
	return nil
}

func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
