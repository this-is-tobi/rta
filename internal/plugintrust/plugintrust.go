// Package plugintrust decides which plugin artifacts rta is allowed to run.
//
// **Being on $PATH is not consent.** Discovery scans $PATH for `rta-plugin-*`
// and rta then *launches* each one to ask what it declares — so, before this,
// dropping a file called `rta-plugin-anything` into any directory on any
// $PATH entry bought code execution on the next `rta` invocation, including
// the `rta __complete` that a tab press runs. Nobody typed a command naming
// it, nobody approved anything, and the first sign of it would be a process.
//
// That is the same shape package managers spent years closing. npm's install
// scripts ran by virtue of a package being in the tree; bun and pnpm answered
// it with a trusted-dependency list, where an unapproved package is installed
// and its lifecycle scripts simply do not run until somebody says so. rta's
// version of "a lifecycle script" is the Describe handshake, because that is
// the point at which a stranger's code executes.
//
// So an artifact runs when the operator has said this artifact may run:
//
//	rta plugin trust weather
//
// # Keyed on the digest, because a name is not an artifact
//
// The same rule a grant's recorded digest and `plugins.<ns>@<digest>`
// already follow. Trusting a *name* would
// trust whatever is called that tomorrow, which is exactly the substitution
// the check exists to notice. Rebuilding a plugin therefore requires trusting
// it again — the same friction pnpm has on a version bump, and it is the
// feature rather than the cost: a plugin's bytes changing under a name you
// already approved is the event worth stopping for.
//
// # Kept where rta writes, not where people share
//
// The data directory, beside the grant file and the selection — never the
// config file. A digest names the same bytes on every machine, so config
// would work mechanically, and that is the problem: config is the file people
// commit, copy between machines and clone from a colleague's dotfiles. Trust
// that travels in a shared file is trust nobody granted.
//
// # Evaluated at load, so a revocation lands on the next command
//
// The check runs once per process, in LoadInto, before anything is launched.
// `rta plugin untrust` therefore does not reach into a session already
// running: an `rta mcp serve` or a TUI that loaded a plugin has the process,
// and taking the approval away does not take the process. The alternative —
// re-checking on every call — would take effect only for a plugin that had not
// yet been spawned, so revocation would work sometimes and not others with
// nothing on screen to say which, and a security control that is unpredictable
// about when it applies is one nobody can reason about. One rule, said out
// loud: a running session keeps what it loaded, and the next `rta` does not.
//
// # What it is not
//
// It is not a signature, an audit, or a claim that the artifact is safe. It is
// a record that a person decided to run this exact artifact, which is the one
// fact rta can establish and the one that was missing. Everything after it is
// still the safety class, the grant, the sandbox and the operator.
package plugintrust

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Entry is one artifact the operator has approved.
type Entry struct {
	// Digest is the sha256 of the file's contents, hex. The key.
	Digest string `json:"digest"`
	// Names is every name this artifact has been trusted under, oldest first,
	// and Path is where it was last seen. Both are informational — a plugin
	// that moves is still the same artifact — and both are worth keeping,
	// because "which of these is the one I approved in March" is answered by a
	// path far better than by twelve hex characters.
	//
	// **A list rather than one name, because a revocation must not miss.**
	// One file can sit on $PATH under two names, and trusting it twice
	// recorded only the second: `rta plugin untrust <first name>` then said
	// nothing called that is trusted — while that artifact stayed trusted and
	// kept executing under the name the operator had just tried to withdraw.
	// A revocation that reports failure and leaves the approval standing is
	// the wrong half of the outcome to get wrong, and the operator is left
	// believing the opposite of what happened.
	Names []string `json:"names,omitempty"`
	// Name is the pre-Names spelling, read and never written. Folded into
	// Names on load so an existing record keeps the labels it has: dropping
	// them would reintroduce, as a migration, exactly the miss Names exists to
	// remove.
	Name string `json:"name,omitempty"`
	Path string `json:"path,omitempty"`
	// At is when it was trusted.
	At time.Time `json:"at"`
	// Allow is the credential locations this artifact may read, from rta's
	// closed set of needs.
	//
	// **A second decision, on the same key.** Trust says the bytes may run;
	// this says they may read a location the confinement otherwise denies to
	// every plugin. Two separate commands write them, because "run this" and
	// "read my kubeconfig" are different questions and one answer must not
	// stand in for the other — but both attach to the digest, so a rebuild
	// asks both again. That is the property, not the friction: a plugin's
	// bytes changing under a name you already allowed is exactly the event
	// worth stopping for, and it is the more so when what was allowed is a
	// credential store.
	Allow []string `json:"allow,omitempty"`
	// Paths is what of this machine the operator named for this artifact to
	// read under `confine: strict` (`rta plugin access add <name> --path`):
	// directories and files, absolute, read only. The third decision on the key,
	// and the one Allow's closed set cannot make: a CA kept in ~/certs is no
	// credential location rta knows of, and strict fixes what a plugin may
	// open before any call names a file, so a call cannot bring it in either.
	//
	// **The operator asks here, where Allow is the plugin asking.** Allow holds
	// only what a declaration named, so that the widest a plugin reaches is what
	// it said it needed; a path is named by the person who knows where their
	// files are, and a credential location is never one (pluginhost.CheckPath):
	// those stay a need's, so that a plugin's own request is the only way to
	// one. Attached to the digest for Allow's reason.
	Paths []string `json:"paths,omitempty"`
	// System marks an entry read from the system root's record (paths.System)
	// rather than the operator's: trusted by whoever built the image or the
	// package, read by rta and never written by it. Not serialised — it is a
	// fact about where the entry was read from, and the two files never mix.
	System bool `json:"-"`
}

// Short is the digest as a person quotes it.
func (e Entry) Short() string { return registry.ShortDigest(e.Digest) }

// Label is the name to show for this artifact: the one it was most recently
// trusted under, which is the one an operator has in mind — and the one Path
// was recorded under, so the two halves of a row describe the same thing.
//
// Add moves a repeated name to the end rather than leaving it where it first
// appeared, which is what makes "last" mean "most recent". Without that,
// trusting pg, then psql, then pg again left Names as [pg psql] and this
// returned "psql" while Path pointed at the pg binary — one row describing two
// different names.
func (e Entry) Label() string {
	if len(e.Names) == 0 {
		return ""
	}
	return e.Names[len(e.Names)-1]
}

// Knows reports whether this artifact has ever been trusted under this name.
func (e Entry) Knows(name string) bool {
	for _, n := range e.Names {
		if n == name {
			return true
		}
	}
	return false
}

// normalize folds the legacy single name in and drops duplicates, so the rest
// of the package only ever reads Names.
func (e Entry) normalize() Entry {
	var out []string
	seen := map[string]bool{}
	for _, n := range append(append([]string{}, e.Names...), e.Name) {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	e.Names, e.Name = out, ""
	return e
}

// Set is what may run, indexed by digest.
type Set struct {
	entries map[string]Entry
}

// Trusts reports whether this exact artifact has been approved.
//
// An empty digest is never trusted. That is the load-bearing zero value: a
// caller that could not hash a file must not get "yes" by default, and every
// failure path in Identify hands back an empty Identity.
func (s Set) Trusts(digest string) bool {
	if digest == "" {
		return false
	}
	_, ok := s.entries[digest]
	return ok
}

// Entry is what is recorded of one artifact, and whether anything is.
func (s Set) Entry(digest string) (Entry, bool) {
	e, ok := s.entries[digest]
	return e, ok
}

// Entries lists what is trusted, most recently trusted first.
func (s Set) Entries() []Entry {
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].Digest < out[j].Digest
	})
	return out
}

// Len is how many artifacts are trusted.
func (s Set) Len() int { return len(s.entries) }

// file is the on-disk shape, a separate type so the format can gain a field
// without every reader having to care.
type file struct {
	Trusted []Entry `json:"trusted"`
}

// Path is where the record lives.
func Path() string { return filepath.Join(paths.Data(), "trusted.json") }

// systemPath is the system root's record, or "" when there is no system
// root. Read by Load and by the two writers that need to know whether a
// digest is trusted at all; never written.
func systemPath() string {
	if root := paths.System(); root != "" {
		return filepath.Join(root, "trusted.json")
	}
	return ""
}

// mu serialises this process's writes, and a file lock serialises everybody
// else's — the same mechanism internal/grant and builtin/kv use, for the same
// reason and with the same durations.
//
// Not the trade internal/recent makes. There, a lost write costs a suggestion.
// Here the dangerous direction is a lost *untrust*: two processes read the
// same list, one removes an approval, the other adds an unrelated one, and the
// second write puts the removed entry back. An approval that resurrects itself
// is the one outcome a revocation must not have, and it is worth a lock file
// on a command somebody runs occasionally.
var mu sync.Mutex

const (
	lockStale   = 5 * time.Second
	lockRetry   = 10 * time.Millisecond
	lockTimeout = 2 * time.Second
)

func lock() (func(), *view.Error) {
	if dir, err := paths.EnsureData(); err != nil {
		return nil, filelock.Failed(err, "plugin.trust.mkdir", "creating "+dir)
	}
	release, err := filelock.Acquire(filepath.Join(paths.Data(), "trusted.lock"),
		lockStale, lockRetry, lockTimeout)
	if err != nil {
		return nil, filelock.Failed(err, "plugin.trust.lock", "acquiring the trust file lock")
	}
	return release, nil
}

// Load reads what has been trusted.
//
// **Every failure answers the empty set**, and the direction is deliberate.
// This is a gate: a file that cannot be read, cannot be parsed, or has been
// truncated must cost the operator a plugin, never cost them the check. The
// opposite default — "unreadable, so allow" — is how a security control
// becomes a formality the first time a disk fills up.
// maxTrustFile bounds every read of the trust store, for the reason
// internal/atomicfile.ReadCapped states — and this is the file where that
// reason bites hardest: it decides which plugin binaries are allowed to run
// at all, and Load's own contract below is that an unreadable store costs the
// operator a plugin rather than the check. An oversized store now takes that
// same fail-closed path instead of taking the process with it.
//
// An entry is a digest, a path and a few fields, some 320 bytes, so 1 MiB is
// three thousand of them. It was 256 KiB, and a store that kept every build of
// eighteen plugins came to 253 of them within the year (write).
const maxTrustFile = 1 << 20

func Load() Set {
	s, _ := LoadWhole()
	return s
}

// LoadWhole is Load, and whether every record there is was read. One that does not
// read trusts nothing, which keeps a plugin from running and is no reason to throw
// away what belongs to the approvals in it.
func LoadWhole() (Set, bool) {
	s := Set{entries: map[string]Entry{}}
	own, whole := readQuietly(Path())
	for _, e := range own {
		s.entries[e.Digest] = e
	}
	// The system root's record joins underneath the operator's: an entry the
	// operator also holds is the operator's — it may carry an Allow the
	// image's cannot — and one only the image holds is trusted because the
	// image said so, marked as such for anything that shows where trust came
	// from. Each file fails closed on its own, so an unreadable system record
	// costs the image's plugins and nothing of the operator's.
	sys, read := loadSystem()
	for digest, e := range sys {
		if _, held := s.entries[digest]; !held {
			s.entries[digest] = e
		}
	}
	return s, whole && read
}

// readQuietly is Load's reading of one record: every failure is the empty
// list, entries without a digest are dropped, the rest normalised. With it, whether
// the record was read, as one that is not there is.
func readQuietly(path string) ([]Entry, bool) {
	data, err := atomicfile.ReadCapped(path, maxTrustFile)
	if err != nil {
		return nil, os.IsNotExist(err)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, false
	}
	out := make([]Entry, 0, len(f.Trusted))
	for _, e := range f.Trusted {
		if e.Digest == "" {
			continue
		}
		out = append(out, e.normalize())
	}
	return out, true
}

// loadSystem is the system root's record by digest, every entry marked
// System, and empty when there is no root or no record. With it, whether the
// record was read (readQuietly).
//
// **Trust and nothing else.** An image may decide which bytes run; which of
// the operator's credential files those bytes may read is not the image's to
// decide, for a file none of its users has mounted yet. The record's Allow
// was read as if the operator had typed it, and the sandbox opened those
// locations on every machine running the image, with `rta plugin access add` and
// doctor reporting the grant as the operator's. Dropped here, where the
// record is read, so nothing downstream can mistake it for one: an
// operator's own grant starts from nothing and lives in their record.
func loadSystem() (map[string]Entry, bool) {
	out := map[string]Entry{}
	p := systemPath()
	if p == "" {
		return out, true
	}
	entries, read := readQuietly(p)
	for _, e := range entries {
		e.System = true
		e.Allow, e.Paths = nil, nil
		out[e.Digest] = e
	}
	return out, read
}

// Add records an artifact as trusted. Trusting one already trusted refreshes
// where it was seen and remembers the name it was trusted under this time,
// and is not an error: re-running the command after moving a binary is a
// reasonable thing to do and refusing it teaches nothing.
func Add(digest, name, path string) *view.Error {
	if digest == "" {
		return view.Errorf("plugin.trust.nodigest", "cannot trust an artifact with no digest")
	}
	mu.Lock()
	defer mu.Unlock()
	release, verr := lock()
	if verr != nil {
		return verr
	}
	defer release()
	f, verr := read()
	if verr != nil {
		return verr
	}
	e := Entry{Digest: digest, Path: path, At: time.Now().UTC().Truncate(time.Second)}
	out := make([]Entry, 0, len(f.Trusted)+1)
	for _, existing := range f.Trusted {
		if existing.Digest != digest {
			out = append(out, existing)
			continue
		}
		// Every name it has carried, so a revocation typed against any of
		// them finds it.
		e.Names = existing.normalize().Names
		// And whatever it was allowed to read. Re-trusting the same bytes is
		// a refresh of where they were seen, so dropping the grant here would
		// make `rta plugin trust` a silent revocation — the operator's own
		// artifact, still the same digest, quietly losing access with nothing
		// said. The digest is what both decisions hang on; while it stands,
		// both stand.
		e.Allow = append([]string{}, existing.Allow...)
		e.Paths = slices.Clone(existing.Paths)
	}
	if name != "" {
		// Appended after dropping any earlier occurrence, so the list stays in
		// least-to-most-recently-used order and Label means what it says.
		kept := e.Names[:0]
		for _, n := range e.Names {
			if n != name {
				kept = append(kept, n)
			}
		}
		e.Names = append(kept, name)
	}
	return write(file{Trusted: append(out, e.normalize())})
}

// Allowed is the credential locations an artifact may read, empty for one that
// has been granted none — which is every artifact until somebody says
// otherwise.
func (s Set) Allowed(digest string) []string {
	for _, e := range s.entries {
		if e.Digest == digest {
			return append([]string{}, e.Allow...)
		}
	}
	return nil
}

// Paths is what of this machine an artifact may read under strict confinement,
// the paths the operator named for it (Entry.Paths), empty for one given none.
func (s Set) Paths(digest string) []string {
	for _, e := range s.entries {
		if e.Digest == digest {
			return slices.Clone(e.Paths)
		}
	}
	return nil
}

// AllowPaths records the paths an artifact may read under strict confinement,
// replacing those it had, for Allow's reasons; the caller checks each path
// (pluginhost.CheckPath) before it is recorded.
func AllowPaths(digest string, paths []string) *view.Error {
	return update(digest, func(e *Entry) {
		e.Paths = slices.Clone(paths)
		if len(e.Paths) == 0 {
			e.Paths = nil
		}
	})
}

// Allow records that an artifact may read the named locations, replacing
// whatever it was allowed before rather than adding to it.
//
// Replacing, because the command states the whole grant: adding would make a
// location impossible to withdraw without withdrawing all of them, and a
// permission you can only accumulate is one nobody trims. `rta plugin
// access rm` is the taking away spelled as its own command, so taking access
// away is a thing somebody typed rather than a subtlety of an argument list.
//
// Refused for an artifact that is not trusted: allowing bytes to read a
// credential store while they are not even allowed to run is a record that
// means nothing and would outlive the reason it was written.
func Allow(digest string, locations []string) *view.Error {
	return update(digest, func(e *Entry) {
		e.Allow = append([]string{}, locations...)
		if len(e.Allow) == 0 {
			e.Allow = nil
		}
	})
}

// update changes the access an artifact's entry records, under the record's
// lock: in the operator's entry for it, or, for an artifact only the system
// root trusts, in a copy of that entry made the operator's.
func update(digest string, change func(*Entry)) *view.Error {
	if digest == "" {
		return view.Errorf("plugin.access.nodigest", "cannot give access to an artifact with no digest")
	}
	mu.Lock()
	defer mu.Unlock()
	release, verr := lock()
	if verr != nil {
		return verr
	}
	defer release()
	f, verr := read()
	if verr != nil {
		return verr
	}
	found := false
	out := make([]Entry, 0, len(f.Trusted))
	for _, e := range f.Trusted {
		if e.Digest == digest {
			found = true
			change(&e)
		}
		out = append(out, e)
	}
	if !found {
		// Trusted by the image, not yet by the operator: the grant is the
		// operator's decision and lives in the operator's record, so the
		// system entry is copied there with the grant on it. Trust is not
		// changed by this — the digest was already allowed to run — and the
		// copy is what lets `access rm` and `untrust` find it later.
		image, _ := loadSystem()
		sys, ok := image[digest]
		if !ok {
			return view.Errorf("plugin.access.untrusted",
				"that artifact is not trusted, so there is nothing to give access to").
				WithHint("`rta plugin trust <name>` first — running it at all is the decision " +
					"that comes before reading anything")
		}
		sys.System = false
		change(&sys)
		out = append(out, sys)
	}
	return write(file{Trusted: out})
}

// fullDigestLen is a sha256 hex digest's length. A string this long can
// only equal one artifact's digest — cryptographic collision aside — so
// only a shorter string is a prefix Remove has to check for ambiguity.
const fullDigestLen = 64

// Remove withdraws trust from an artifact, by digest or by the name it was
// trusted under. It reports how many entries went.
//
// By name as well as by digest because that is how somebody will reach for
// it: an operator taking back a plugin after a rebuild has a name in their
// head, and every digest that name ever had is a thing they want gone —
// deliberately more than one entry when that is what the name matches. A
// digest given in full or as a prefix is a different promise: matched
// exactly, so `rta plugin untrust 1a2b3c4d` means one artifact and nothing
// else, which is why a prefix short enough to match more than one trusted
// digest is refused up front rather than quietly taking all of them.
func Remove(which string) (int, *view.Error) {
	if strings.TrimSpace(which) == "" {
		return 0, view.Errorf("plugin.untrust.empty", "nothing named")
	}
	mu.Lock()
	defer mu.Unlock()
	release, verr := lock()
	if verr != nil {
		return 0, verr
	}
	defer release()
	f, verr := read()
	if verr != nil {
		return 0, verr
	}
	kept, removed, verr := matchRemove(f, which)
	if verr != nil {
		return 0, verr
	}
	if removed == 0 {
		return 0, systemOnly(which)
	}
	if verr := write(file{Trusted: kept}); verr != nil {
		return 0, verr
	}
	before := make([]string, len(f.Trusted))
	for i, e := range f.Trusted {
		before[i] = e.Digest
	}
	forget(kept, before...)
	return removed, nil
}

// Declarations is the directory, in rta's data one, where pluginhost keeps what each
// artifact declared, and DeclarationPath the file of one. They are named here because what
// an artifact declared first is what its approval is of, and the two go together (forget).
const Declarations = "plugin-cache"

// DeclarationPath is where pluginhost keeps what the artifact digest declared.
func DeclarationPath(digest string) string {
	return filepath.Join(paths.Data(), Declarations, digest+".pb")
}

// forget drops what the artifacts of digests declared, of those that nothing trusts any
// more, with kept for the operator's record as it is now. Approved again, one of them is
// asked again.
//
// In the two withdrawals and under their lock, and not in the commands that make them:
// there are five of those, and one that forgot this would leave a plugin refused for
// declaring otherwise than it did under an approval that is gone.
func forget(kept []Entry, digests ...string) {
	trusted, read := loadSystem()
	if !read {
		return
	}
	for _, e := range kept {
		trusted[e.Digest] = e
	}
	for _, digest := range digests {
		// The record can be written by hand, and a digest in it can be a path to elsewhere.
		_, err := hex.DecodeString(digest)
		if _, held := trusted[digest]; !held && err == nil && len(digest) == fullDigestLen {
			_ = os.Remove(DeclarationPath(digest))
		}
	}
}

// Withdraw takes the operator's approval of artifacts whose copies are leaving
// the store, each named by its whole digest, in one write. One that is not in
// their record is passed over.
//
// **What the system root trusts is left to it, and is no reason to keep the
// file.** Remove refuses a digest only the system root's record holds, which is
// right for `rta plugin untrust`: it was asked to stop an artifact loading, and
// rta cannot take the image's trust away. Here the operator asked for the
// store's copy to go, which rta can do whatever the image trusts. Passed on, the
// refusal left remove and prune unable to delete that copy once the operator's
// own approval of it was gone — which is what `plugin untrust` leaves behind for
// an artifact the image ships too.
//
// One write, because a store can hold hundreds of old builds and the record is
// written whole: one at a time, a prune of seven hundred took four seconds, all
// of them under the lock that an install waits two seconds for.
func Withdraw(digests ...string) *view.Error {
	mu.Lock()
	defer mu.Unlock()
	release, verr := lock()
	if verr != nil {
		return verr
	}
	defer release()
	f, verr := read()
	if verr != nil {
		return verr
	}
	kept := slices.DeleteFunc(slices.Clone(f.Trusted), func(e Entry) bool { return slices.Contains(digests, e.Digest) })
	if len(kept) < len(f.Trusted) {
		if verr := write(file{Trusted: kept}); verr != nil {
			return verr
		}
	}
	forget(kept, digests...)
	return nil
}

// systemOnly is the refusal for a withdrawal that would only ever match the
// system root's record, which rta does not write. Nothing matched at all is
// not an error — the operator's own record simply does not hold it — so the
// refusal is raised only when the name or digest is really there, on the
// other side of the line.
func systemOnly(which string) *view.Error {
	sys, _ := loadSystem()
	if len(sys) == 0 {
		return nil
	}
	f := file{Trusted: make([]Entry, 0, len(sys))}
	for _, e := range sys {
		f.Trusted = append(f.Trusted, e)
	}
	if _, matched, verr := matchRemove(f, which); verr != nil || matched == 0 {
		return verr
	}
	return view.Errorf("plugin.untrust.system",
		"%s is trusted by the system root at %s, which rta reads and does not write", which, paths.System()).
		WithHint(SystemHint)
}

// SystemHint is what to do about an artifact the system root trusts, said
// wherever a withdrawal meets one: the plugin.untrust.system refusal, and
// every surface answering an untrust that SystemTrusted says left the
// artifact loading.
const SystemHint = "that trust is the image's or the package's decision: build one without the plugin, " +
	"or run with RTA_SYSTEM_DIR set to an empty value to read no system root at all"

// SystemTrusted is the system root's entries that which names, matched as
// Remove matches it: what a withdrawal by which leaves trusted, whatever it
// took out of the operator's record.
//
// **A withdrawal can succeed and the artifact go on loading.** Allow, and a
// trust of an artifact the image already trusts, each write the operator a
// copy of it — the copy is what lets `access rm` and untrust find it later — and
// Remove then takes the copy out and reports one approval gone, while Load
// reads the image's entry underneath and the plugin runs on the next
// command. Every surface answering an untrust asks this before it says the
// artifact will not load again: said after a removal that left it trusted,
// it leaves the operator believing the opposite of what happened.
func SystemTrusted(which string) []Entry {
	var out []Entry
	sys, _ := loadSystem()
	for _, e := range sys {
		if e.matchedBy(which) {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Digest < out[j].Digest })
	return out
}

// PreviewRemove answers what Remove would do — the same matching, the same
// ambiguity refusal — without writing anything, for `rta plugin untrust
// --dry-run`. Still under the lock: a preview reading a file mid-write by
// something else would report a count that the write which follows,
// moments later, might not match.
func PreviewRemove(which string) (int, *view.Error) {
	if strings.TrimSpace(which) == "" {
		return 0, view.Errorf("plugin.untrust.empty", "nothing named")
	}
	mu.Lock()
	defer mu.Unlock()
	release, verr := lock()
	if verr != nil {
		return 0, verr
	}
	defer release()
	f, verr := read()
	if verr != nil {
		return 0, verr
	}
	_, removed, verr := matchRemove(f, which)
	if verr == nil && removed == 0 {
		verr = systemOnly(which)
	}
	return removed, verr
}

// matchRemove is Remove's matching rule, shared with PreviewRemove so the
// two can never drift into disagreeing about what "removed" would mean.
func matchRemove(f file, which string) (kept []Entry, removed int, verr *view.Error) {
	if len(which) >= registry.MinPinLen && len(which) < fullDigestLen {
		var matches []string
		for _, e := range f.Trusted {
			if strings.HasPrefix(e.Digest, which) {
				matches = append(matches, e.Digest)
			}
		}
		if len(matches) > 1 {
			return nil, 0, view.Errorf("plugin.untrust.ambiguous",
				"%q matches %d trusted artifacts, not one", which, len(matches)).
				WithHint("name one: " + strings.Join(matches, ", "))
		}
	}
	for _, e := range f.Trusted {
		if e.matchedBy(which) {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	return kept, removed, nil
}

// matchedBy reports whether a withdrawal naming which takes this entry: by
// any name it has ever been trusted under, not just the most recent — the
// operator is withdrawing a plugin, and every name it has carried is a name
// they might reach for — or by its digest, whole or as a prefix long enough
// to mean one artifact.
func (e Entry) matchedBy(which string) bool {
	return e.normalize().Knows(which) ||
		(len(which) >= registry.MinPinLen && strings.HasPrefix(e.Digest, which))
}

// read loads the file for a read-modify-write.
//
// **Unlike Load, every failure here is fatal to the write**, and the asymmetry
// is the point. Load answers the question "may this run", so it fails closed:
// an unreadable record trusts nothing. This answers "what is already
// approved", and failing open in the same direction means an unreadable or
// half-parsed file yields an empty list — which the caller then writes back
// with one entry in it, destroying every prior approval and reporting success.
// A hand-edited file, a file another user owns in a writable directory, or a
// future format change would each have done it silently.
//
// A file that is simply not there is not a failure: that is a machine with
// nothing trusted yet.
func read() (file, *view.Error) {
	var f file
	data, err := atomicfile.ReadCapped(Path(), maxTrustFile)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return f, view.Errorf("plugin.trust.unreadable", "reading %s: %v", Path(), err).
			WithHint("rta will not rewrite a record it could not read, because that would " +
				"withdraw every approval already in it")
	}
	if len(data) == 0 {
		return f, view.Errorf("plugin.trust.empty", "%s is empty", Path()).
			WithHint("delete it to start over — `rta plugin trust` then lists what is waiting")
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return f, view.Errorf("plugin.trust.invalid", "parsing %s: %v", Path(), err).
			WithHint("delete it to start over — every plugin then needs approving again, " +
				"which is the safe direction")
	}
	return f, nil
}

// write replaces the record, and refuses one that could not be read back.
//
// **A record over maxTrustFile trusts nothing.** Load answers the empty set for
// it, which is right for a file rta did not write, and nothing kept rta from
// writing one: the approval that went over the cap was reported as given, every
// plugin stopped loading at the next command, and untrust and prune, which read
// the record before they change it, could not make it smaller. A file that is
// written is a file that reads, as with the grants (grant.Save).
func write(f file) *view.Error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return view.Errorf("plugin.trust.encode", "encoding %s: %v", Path(), err)
	}
	// Without the indenting before it is refused: a record that somebody else
	// wrote compact has to stay one that an approval can be taken out of.
	if len(data) > maxTrustFile {
		if data, err = json.Marshal(f); err != nil {
			return view.Errorf("plugin.trust.encode", "encoding %s: %v", Path(), err)
		}
	}
	if len(data) > maxTrustFile {
		return view.Errorf("plugin.trust.full",
			"%d approvals stand, and %s would be %d KiB with them, more than the %d KiB rta reads back",
			len(f.Trusted), Path(), (len(data)+1023)>>10, maxTrustFile>>10).
			WithHint("`rta plugin prune` withdraws the ones of old builds nothing runs; the record is unchanged")
	}
	if dir, err := paths.EnsureData(); err != nil {
		return view.Errorf("plugin.trust.mkdir", "creating %s: %v", dir, err)
	}
	// 0600, like the grant file. It is not a secret, and it is a list of what
	// this machine will execute — which is nobody else's business to read on a
	// shared box, and nobody else's business at all to write.
	if err := atomicfile.Write(Path(), data, 0o600); err != nil {
		return view.Errorf("plugin.trust.write", "writing %s: %v", Path(), err)
	}
	return nil
}
