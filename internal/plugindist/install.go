package plugindist

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Install is a decision, and the decision is a digest. The
// sequence is claims first, then evidence: resolve the manifest, fetch the
// bytes, hash them, check the index's checksum claim, launch the binary in
// the same sandbox any load uses, and refuse if what it declares is not what
// the index said — each failure naming the index that made the claim. Only
// after the evidence agrees does anything become durable: the store, the
// trust entry, the lockfile.

// Report is what one install computed, for the CLI to render — every field
// observed by rta except the ones labelled claims.
type Report struct {
	Name     string
	Version  string // the index's claim
	Index    string
	URL      string
	Digest   string // computed by rta from the binary
	Path     string
	Declared plugin.Plugin
	// Refused is what the artifact also declares and this rta will not run
	// (registry.Refused). It is installed with the rest, since a newer rta runs
	// it from these bytes.
	Refused []registry.Refused
}

// declaration is what an artifact declares: what this rta runs of it, and what
// it refuses to.
type declaration struct {
	plugin.Plugin
	refused []registry.Refused
	// refusedRuns is the programs that go with what is refused
	// (pluginhost.Client.RefusedRuns).
	refusedRuns []plugin.Program
	// later is what each refused capability says that this rta has no name for, by
	// ID (pluginhost.Client.Later).
	later map[string]map[string][]string
}

// declarationOf is what the plugin behind client declares.
func declarationOf(client *pluginhost.Client) declaration {
	return declaration{Plugin: client.Declared, refused: client.Refused, refusedRuns: client.RefusedRuns, later: client.Later()}
}

// whole is all of it, for what is decided about the artifact and not about this
// rta: whether an index told the truth, and what an upgrade would hand the
// plugin. A capability refused here runs on the day rta is upgraded, and nothing
// is weighed again on that day.
func (d declaration) whole() plugin.Plugin {
	p := d.Plugin
	p.Capabilities = registry.Declared(p.Capabilities, d.refused)
	p.Runs = slices.Concat(p.Runs, d.refusedRuns)
	return p
}

// unknown is what this rta does not know of one capability it refuses: the names it
// is refused for, and what it says that has no name here (declaration.later).
type unknown struct {
	names []string
	later map[string][]string
}

// unknowns is what this rta does not know of each capability it refuses, by ID: the
// one thing about them that whole does not say.
func (d declaration) unknowns() map[string]unknown {
	out := make(map[string]unknown, len(d.refused))
	for _, f := range d.refused {
		out[f.Capability.ID] = unknown{names: f.Unknown, later: d.later[f.Capability.ID]}
	}
	return out
}

// Install resolves spec ("name" or "index/name"), verifies, and places.
func Install(ctx context.Context, spec string) (Report, *view.Error) {
	return install(ctx, spec, false)
}

// PreviewInstall runs everything Install does — resolve, fetch, verify the
// checksum, launch sandboxed, check the declaration against the index's
// claims — but stops before any of the three durable writes: the managed
// store, the trust entry, rta.lock. For `rta plugin install --dry-run`,
// where the point is finding out whether an install would succeed without
// yet deciding to trust the artifact.
func PreviewInstall(ctx context.Context, spec string) (Report, *view.Error) {
	return install(ctx, spec, true)
}

func install(ctx context.Context, spec string, dryRun bool) (Report, *view.Error) {
	listed, verr := Resolve(spec)
	if verr != nil {
		return Report{}, verr
	}
	m := listed.Manifest
	_, held, verr := lockedForChange(m.Name)
	if verr != nil {
		return Report{}, verr
	}
	if held {
		return Report{}, view.Errorf("plugin.install.installed", "%s is already installed", m.Name).
			WithHint("`rta plugin upgrade " + m.Name + "` moves it; " +
				"`rta plugin rm " + m.Name + "` takes it out")
	}
	return installFrom(ctx, listed, dryRun, nil)
}

// installFrom is the shared half of Install and Upgrade: everything after
// "which manifest", up to and including the durable writes — skipped, with
// dest computed the same way place would name it, when dryRun says to stop
// short of them.
// installFrom fetches, verifies and lands one plugin. gate, when not nil, is
// asked about the declaration rta just read out of the artifact, at the one
// moment both halves of the question are answerable: the bytes are staged and
// launched, so what they declare is known, and nothing durable has happened
// yet, so a refusal costs the operator nothing. Install passes nil — an
// operator naming a plugin has nothing to compare it against.
func installFrom(ctx context.Context, listed Listed, dryRun bool,
	gate func(declared declaration) *view.Error) (Report, *view.Error) {
	m := listed.Manifest
	plat, ok := m.PlatformFor(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return Report{}, view.Errorf("plugin.install.platform",
			"%s offers no %s/%s build", m.Name, runtime.GOOS, runtime.GOARCH).
			WithHint("it offers: " + m.Offered())
	}

	// The file:// gate, before anything is fetched or staged: what an index
	// may make rta open is a fact about the index, and this is the first
	// point where both the manifest and the index that carried it are in
	// hand. Refusing here creates nothing at all.

	if verr := checkLocalArtifacts(ctx, listed, plat); verr != nil {
		return Report{}, verr
	}

	if _, err := paths.EnsureData(); err != nil {
		return Report{}, view.Errorf("plugin.install.place", "%v", err)
	}
	if err := os.MkdirAll(pluginhost.ManagedStaging(), 0o700); err != nil {
		return Report{}, view.Errorf("plugin.install.place", "%v", err)
	}
	pluginhost.Sweep()
	// The fetch into staging and the verification launch from it are not held
	// off a forced exit (the hold is on the writes that land the plugin,
	// below), and os.Exit skips a deferred removal, so an exit taken during
	// either left the staged download here until an install a day later swept
	// it. The exit removes it instead. Made, and its removal registered, under a
	// brief hold of their own so that no exit falls between the two, and
	// unregistered only after the install's own removal has run.
	release := shutdown.Hold()
	staging, err := os.MkdirTemp(pluginhost.ManagedStaging(), "*")
	if err != nil {
		release()
		return Report{}, view.Errorf("plugin.install.place", "%v", err)
	}
	defer shutdown.OnExit(func() { _ = os.RemoveAll(staging) })()
	defer os.RemoveAll(staging)
	release()

	artifact, err := os.Create(filepath.Join(staging, "artifact"))
	if err != nil {
		return Report{}, view.Errorf("plugin.install.place", "%v", err)
	}
	gotSHA, verr := Fetch(ctx, plat.URL, artifact)
	if cerr := artifact.Close(); verr == nil && cerr != nil {
		verr = view.Errorf("plugin.install.fetch", "%v", cerr)
	}
	if verr != nil {
		return Report{}, verr
	}
	// The index's checksum is a claim, and this is the claim being checked —
	// what gets recorded is never this value but the binary digest below. A
	// mismatch here means the index lied or the transport swapped the bytes,
	// and either way the declaration claims are no longer worth verifying.
	if gotSHA != plat.SHA256 {
		return Report{}, view.Errorf("plugin.install.checksum",
			"the artifact's sha256 is %s and index %q claims %s — refusing the bytes",
			registry.ShortDigest(gotSHA), listed.Index, registry.ShortDigest(plat.SHA256)).
			WithHint("the index lied, or something between it and you rewrote the artifact; " +
				"`rta plugin index update " + listed.Index + "` may resolve a stale claim")
	}

	// The staged binary carries its final name: the filename is the
	// operator-side half of the identity check, and the verification
	// launch below must see the same one the store will.
	staged := filepath.Join(staging, pluginhost.BinaryName(m.Name))
	if plat.Bin != "" {
		archive, err := os.Open(filepath.Join(staging, "artifact"))
		if err != nil {
			return Report{}, view.Errorf("plugin.install.place", "%v", err)
		}
		out, err := os.OpenFile(staged, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = archive.Close()
			return Report{}, view.Errorf("plugin.install.place", "%v", err)
		}
		_, verr = ExtractMember(archive, plat.Bin, out)
		_ = archive.Close()
		if cerr := out.Close(); verr == nil && cerr != nil {
			verr = view.Errorf("plugin.install.place", "%v", cerr)
		}
		if verr != nil {
			return Report{}, verr
		}
	} else {
		if err := os.Rename(filepath.Join(staging, "artifact"), staged); err != nil {
			return Report{}, view.Errorf("plugin.install.place", "%v", err)
		}
		if err := os.Chmod(staged, 0o755); err != nil {
			return Report{}, view.Errorf("plugin.install.place", "%v", err)
		}
	}

	digest, verr := DigestFile(staged)
	if verr != nil {
		return Report{}, verr
	}

	declared, verr := describe(ctx, staged)
	if verr != nil {
		return Report{}, verr
	}
	if verr := verifyClaims(listed, declared.whole()); verr != nil {
		return Report{}, verr
	}
	if gate != nil {
		if verr := gate(declared); verr != nil {
			return Report{}, verr
		}
	}

	if dryRun {
		// Named the same way place would, without moving anything there —
		// the path is a deterministic function of name and digest, both
		// already in hand.
		dest := filepath.Join(StoreDir(), m.Name, digest, pluginhost.BinaryName(m.Name))
		return Report{
			Name: m.Name, Version: m.Version, Index: listed.Index, URL: plat.URL,
			Digest: digest, Path: dest, Declared: declared.Plugin, Refused: declared.refused,
		}, nil
	}

	// Three durable writes — the artifact placed, its trust entry, its line in
	// rta.lock — held off a forced exit as one (internal/shutdown). An exit
	// between them left a plugin on disk that nothing trusts, or a trusted one
	// rta.lock does not know was installed, which install then refuses as
	// present and upgrade as unmanaged: the exit lets all three finish, or,
	// taken before the first, begins none. Nothing before this is held — the
	// fetch and the verification launch run as long as they run.
	//
	// The first two run inside recordInstall, under rta.lock's own lock and
	// after it has been read, so that a record which cannot be read refuses
	// the install before anything lands rather than after (mutateLock). The
	// approval goes before the artifact for the same reason: placing it is what
	// makes it the current build, and one that is current with an approval that
	// was refused is a plugin that is switched off.
	defer shutdown.Hold()()
	entry := LockEntry{
		Name: m.Name, Digest: digest, Version: m.Version,
		Index: listed.Index, URL: plat.URL, Artifact: gotSHA, Bin: plat.Bin,
		InstalledAt: time.Now().UTC().Truncate(time.Second),
	}
	var dest string
	verr = recordInstall(entry, func() *view.Error {
		// Install is the trust decision: the operator typed it, against a
		// digest rta just computed and a declaration rta just verified.
		// Recording it here is what makes the plugin loadable without a
		// second command.
		before, approved := plugintrust.Load().Entry(digest)
		if verr := plugintrust.Add(digest, m.Name, approvedPath(digest, storedPath(m.Name, digest))); verr != nil {
			return verr
		}
		var verr *view.Error
		if dest, verr = place(m.Name, digest, staged); verr != nil && (!approved || before.System) {
			// What is answered is why the build was not placed. An approval that
			// cannot be taken back either is of bytes that were just verified.
			_ = plugintrust.Withdraw(digest)
		}
		return verr
	})
	if verr != nil {
		return Report{}, verr
	}
	return Report{
		Name: m.Name, Version: m.Version, Index: listed.Index, URL: plat.URL,
		Digest: digest, Path: dest, Declared: declared.Plugin, Refused: declared.refused,
	}, nil
}

// Describe launches one explicit binary — sandboxed, exactly as a load
// would — and returns what it declares. The plugin dev path, reused: an
// install verification that skipped confinement would run somebody else's
// fresh download with fewer guards than the plugin it is vetting. The one way
// rta learns anything about a plugin, whether to check an index's claims,
// write a manifest, or document it.
//
// A declaration this rta refuses a part of is refused here, naming the part.
// What asks for one writes it down for other people, as a manifest or a page,
// and neither has a place to say that a capability declares something the rta
// that wrote it could not read: it would be published as if it did not.
func Describe(ctx context.Context, path string) (plugin.Plugin, *view.Error) {
	d, verr := describe(ctx, path)
	if verr != nil {
		return plugin.Plugin{}, verr
	}
	if len(d.refused) > 0 {
		refusal := d.refused[0].Refusal()
		return plugin.Plugin{}, view.Errorf(refusal.Code, "%s cannot be described whole: %s", d.Name, refusal.Message).
			WithHint(refusal.Hint)
	}
	return d.Plugin, nil
}

// describe is Describe for a caller that keeps the two halves apart.
func describe(ctx context.Context, path string) (declaration, *view.Error) {
	host := pluginhost.NewAsking()
	defer host.CloseAll()
	client, err := host.Open(ctx, path)
	if verr := launchRefusal(err); verr != nil {
		return declaration{}, indexRefusal(verr)
	}
	if err != nil {
		// Neutrally coded, because this is reached from install and from
		// `rta plugin manifest`, and a code naming the wrong one of those is
		// a code that misleads whoever pastes it into a search.
		verr := view.Errorf("plugin.declaration.unreadable", "%v", err)
		// Nothing was learned of a plugin nobody waited for, so there is nothing
		// to say about it: the hint below would call it one rta cannot use.
		if ctx.Err() != nil {
			return declaration{}, verr
		}
		// No file at all is the commonest way to get here from the command line,
		// and for a person who has installed a plugin the commonest argument is
		// its name — `rta plugin doc pg` — which is a plugin and not the program
		// the command wants. The general hint below is about a binary that ran
		// and could not answer, and tells that person nothing of the mistake.
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			return declaration{}, verr.WithHint("this takes the plugin's executable itself: a path to it " +
				"(`./rta-plugin-mytool`), or its file name `rta-plugin-<name>` when that is on $PATH; " +
				"an installed plugin is read with `rta explain <capability>`")
		}
		return declaration{}, verr.WithHint("rta learns what a plugin declares by running it and asking, which is " +
			"how an index's claims get checked and how a manifest gets written; " +
			"a binary that cannot answer is not one rta will use")
	}
	return declarationOf(client), nil
}

// indexRefusal is verr, the refusal of a build that an index has, or that somebody made. The
// hint of one that is too old to run is for a plugin whose index has a newer one, and names the
// upgrade that this is.
func indexRefusal(verr *view.Error) *view.Error {
	if verr.Code != pluginhost.CodeOlder {
		return verr
	}
	return verr.WithHint("`rta plugin index update` reads the newer build its index " +
		"may have by now; one you build yourself needs rta v0.98.0 or later in its go.mod")
}

// launchRefusal is the refusal a failed launch already carries, coded by the
// host (pluginhost), or nil when err carries none and the caller names it.
//
// A coded refusal names its own cause and its own fix — a TMPDIR that cannot hold
// the plugin's own directory (pluginhost's tempDir), a build from before what rta
// speaks now (pluginhost.CodeOlder) — and each caller here re-coded every failure as
// its own, plugin.declaration.unreadable or plugin.upgrade.old, with a hint
// of its own: an install was told the binary cannot answer, an upgrade to
// remove and reinstall a plugin that was fine, and neither heard of TMPDIR.
// plugin dev passes it on the same way (internal/app's devLoadError).
func launchRefusal(err error) *view.Error {
	var verr *view.Error
	if errors.As(err, &verr) && verr != nil {
		return verr
	}
	return nil
}

// hexDigest is what a lockfile digest must look like before it is allowed to
// become a path.
var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// describeStored is describe for bytes that are already installed, and
// it is the admission check Upgrade was missing.
//
// The store path *states* a digest and rta.lock *records* one; neither is the
// bytes. Upgrade used to join the lockfile's digest onto the store path and
// launch whatever sat there, so `rta plugin upgrade` was the one path that ran
// plugin code with no admission check at all — every other place hashes first
// and refuses what the operator does not trust (discover.go's LoadInto).
//
// Three refusals, in the order they have to happen:
//
// The shape first, because the digest is a *path component* before it is
// anything else. ReadLock admits any non-empty string, so a hand-edited
// rta.lock naming "../../../tmp/evil" made filepath.Join clean the climb and
// rta launched a binary from outside the store entirely. That falsifies what
// lock.go says about itself — "nothing authorizes through this record" — and
// it is one line, but it is the line that turns rta.lock into an execution
// input. Checking the shape before the Join is what closes it; the digest
// comparison below would also refuse it, but only by accident, and only after
// having already resolved and read the attacker's path.
//
// Then the bytes, against what the lockfile claims. Then trust, because
// `rta plugin untrust` promises the artifact will not load again and an
// upgrade is a load. Each is a different fact for the operator, so each gets
// its own code rather than one "it did not work".
//
// The launch names the Identity that was checked, not the path — hashing once
// to decide and again to run is two reads of a file that can change in
// between, which is the window pluginhost's own split exists to close.
//
// stays is a build that nothing is to replace. It is started and asked, since what rta
// remembers of it does not say that it still runs.
func describeStored(ctx context.Context, name, want string, stays bool) (declaration, *view.Error) {
	if !hexDigest.MatchString(want) {
		return declaration{}, view.Errorf("plugin.upgrade.lock",
			"rta.lock records %q as %s's digest, which is not a digest", want, name).
			WithHint("the lockfile has been edited by hand or corrupted; `rta plugin rm " +
				name + "` and a fresh install rewrite it")
	}
	path := filepath.Join(StoreDir(), name, want, pluginhost.BinaryName(name))
	id, err := pluginhost.Identify(path)
	if err != nil {
		return declaration{}, view.Errorf("plugin.upgrade.old",
			"the installed %s cannot be read: %v", name, err).
			WithHint("`rta plugin rm " + name + "` and a fresh install replace it")
	}
	if id.Digest != want {
		return declaration{}, view.Errorf("plugin.upgrade.drift",
			"the installed %s hashes to %s and rta.lock records %s — refusing to run it",
			name, registry.ShortDigest(id.Digest), registry.ShortDigest(want)).
			WithHint("something rewrote the store after rta placed it there; `rta plugin rm " +
				name + "` and a fresh install replace it")
	}
	if !plugintrust.Load().Trusts(id.Digest) {
		return declaration{}, view.Errorf("plugin.upgrade.untrusted",
			"%s (%s) is installed and not trusted — refusing to run it to read its declaration",
			name, registry.ShortDigest(id.Digest)).
			WithHint("`rta plugin trust " + name + "` restores the approval, or `rta plugin rm " +
				name + "` takes the artifact out")
	}
	host := pluginhost.New()
	if stays {
		host = pluginhost.NewAsking()
	}
	defer host.CloseAll()
	client, err := host.OpenIdentified(ctx, id)
	// One too old to run is what an upgrade is for, and its own hint says to run one. Where
	// there is a newer one it comes here only if what it declared is not remembered any more:
	// rta reads that from its cache, whichever build it was.
	if verr := launchRefusal(err); verr != nil && (stays || verr.Code != pluginhost.CodeOlder) {
		return declaration{}, indexRefusal(verr)
	}
	if err != nil {
		return declaration{}, view.Errorf("plugin.upgrade.old",
			"the installed %s cannot describe itself: %v", name, err).
			WithHint("`rta plugin rm " + name + "` and a fresh install replace it")
	}
	return declarationOf(client), nil
}

// verifyClaims is the check no opaque-executable manager can perform:
// the index said what this plugin declares, the binary just
// declared itself, and a disagreement is an install failure naming the index.
//
// The fields checked are the ones an authorization hangs off — the ID set,
// each capability's safety class, and whether it needs a grant — in both
// directions: a capability the binary declares beyond the claim is the
// motivating case, and one the index promised that is not there means the
// operator decided from a menu the kitchen does not serve. Summaries are
// display and are not compared; once installed, the binary's own win.
func verifyClaims(listed Listed, declared plugin.Plugin) *view.Error {
	m := listed.Manifest
	lied := func(format string, args ...any) *view.Error {
		return view.Errorf("plugin.install.claims",
			"index %q claims %s and the binary disagrees: %s",
			listed.Index, m.Name, fmt.Sprintf(format, args...)).
			WithHint("the claim in the index is wrong or the artifact is not the one it " +
				"describes; either way this is the index's to fix, and nothing was installed")
	}
	if declared.Name != m.Name {
		return lied("it declares namespace %q", declared.Name)
	}
	claimed := map[string]CapabilityClaim{}
	for _, c := range m.Capabilities {
		claimed[c.ID] = c
	}
	var extra, missing []string
	for _, c := range declared.Capabilities {
		claim, ok := claimed[c.ID]
		if !ok {
			line := c.ID + " (" + string(c.Safety)
			if c.NeedsGrant {
				line += ", needs a grant"
			}
			extra = append(extra, line+")")
			continue
		}
		if c.Safety == "" {
			return view.Errorf(registry.CodeRefused, "%s declares a safety class for %s that this rta does not know, "+
				"so what index %q claims of it cannot be checked", m.Name, c.ID, listed.Index).WithHint(registry.UpgradeHint)
		}
		if string(c.Safety) != claim.Safety {
			return lied("%s is %s, not %s", c.ID, c.Safety, claim.Safety)
		}
		if c.NeedsGrant != claim.Grant {
			if c.NeedsGrant {
				return lied("%s needs a grant, and the claim says it does not", c.ID)
			}
			return lied("%s needs no grant, and the claim says it does", c.ID)
		}
		delete(claimed, c.ID)
	}
	for id := range claimed {
		missing = append(missing, id)
	}
	sort.Strings(extra)
	sort.Strings(missing)
	if len(extra) > 0 {
		return lied("it also declares %s, which the index never mentioned", strings.Join(extra, ", "))
	}
	if len(missing) > 0 {
		return lied("it does not declare %s", strings.Join(missing, ", "))
	}

	// The same two directions, for the same reason. A need the binary asks for
	// and the index never mentioned is the motivating case — the operator read
	// "all read" and is about to install something that wants their kubeconfig
	// — and one the index promised that is not there means they weighed a
	// question the artifact never asked.
	claimedNeeds := map[plugin.Need]bool{}
	for _, n := range m.Needs {
		claimedNeeds[n] = true
	}
	var unasked, unclaimed []string
	for _, n := range declared.Needs {
		if !claimedNeeds[n] {
			unclaimed = append(unclaimed, string(n))
			continue
		}
		delete(claimedNeeds, n)
	}
	for n := range claimedNeeds {
		unasked = append(unasked, string(n))
	}
	sort.Strings(unclaimed)
	sort.Strings(unasked)
	if len(unclaimed) > 0 {
		return lied("it asks to read %s, which the index never mentioned",
			strings.Join(unclaimed, ", "))
	}
	if len(unasked) > 0 {
		return lied("it does not ask for %s", strings.Join(unasked, ", "))
	}
	return nil
}

// Removed is what an uninstall leaves for the CLI to say: what went, and the
// statements elsewhere that now point at nothing — named rather than
// silently orphaned, because nothing else knows an uninstall happened
// (found while walking the install path end to end).
type Removed struct {
	Name    string
	Digests []string
	// Orphans are config locations still naming this plugin.
	Orphans []string
}

// nearestManaged is the plugin rta installed that name was most likely meant as, ""
// when none is near.
func nearestManaged(name string) string {
	entries := ReadLock()
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return near.Word(name, names)
}

// Remove uninstalls a managed plugin: the store, the trust entries for every
// stored digest, and the lockfile record.
func Remove(name string) (Removed, *view.Error) {
	return remove(name, false)
}

// PreviewRemove answers what Remove would report — the same validation, the
// same digests and orphans — without withdrawing trust or touching the
// store or the lockfile, for `rta plugin rm --dry-run`.
func PreviewRemove(name string) (Removed, *view.Error) {
	return remove(name, true)
}

func remove(name string, dryRun bool) (Removed, *view.Error) {
	if !plugin.ValidName(name) {
		return Removed{}, view.Errorf("plugin.remove.spec", "%q is not a plugin name", textclean.Address(name))
	}
	digests := StoredDigests(name)
	_, locked, verr := lockedForChange(name)
	if verr != nil {
		return Removed{}, verr
	}
	if len(digests) == 0 && !locked {
		hint := "`rta plugin list` shows what is loadable; a plugin you copied onto " +
			"$PATH yourself is yours to remove the same way"
		if guess := nearestManaged(name); guess != "" {
			hint = near.Asked(guess) + " " + hint
		}
		return Removed{}, view.Errorf("plugin.remove.unknown", "%s is not managed by rta", name).WithHint(hint)
	}
	if dryRun {
		return Removed{Name: name, Digests: digests, Orphans: orphanedConfig(name)}, nil
	}
	// Three durable writes — trust withdrawn from every stored digest, the
	// store and its bin/ link removed, the line in rta.lock dropped — held off
	// a forced exit as one, as an install's are. An exit between them left a
	// plugin rta.lock still records and nothing trusts, which install then
	// refuses as present and upgrade as untrusted, or a lock entry naming a
	// store that is gone: the exit lets all three finish, or, taken before the
	// first, begins none. The first two run inside recordRemoval, after
	// rta.lock has been read, as an install's do (mutateLock).
	defer shutdown.Hold()()
	verr = recordRemoval(name, func() *view.Error {
		// By digest, never by name: untrusting by name would also revoke an
		// unmanaged same-named binary the operator trusted deliberately.
		if verr := plugintrust.Withdraw(digests...); verr != nil {
			return verr
		}
		return removeStored(name)
	})
	if verr != nil {
		return Removed{}, verr
	}
	return Removed{Name: name, Digests: digests, Orphans: orphanedConfig(name)}, nil
}

// Upgraded is one upgrade's outcome: the move, and the declaration diff that
// is the supply-chain event worth reading.
type Upgraded struct {
	Report
	UpToDate    bool
	FromDigest  string
	FromVersion string
	Diff        []string
	// Widenings is the subset of Diff that hands the plugin authority the
	// operator has not weighed. Only a guarded upgrade fills it, and when it
	// is non-empty the upgrade was refused before anything landed.
	Widenings []string
	// Older is the index's claim being below the installed version by its
	// first three numbers (compareClaims): a move back. Refused with
	// CodeDowngrade, before anything is fetched, unless it is the move
	// somebody agreed to (Downgrade), and then the move itself.
	Older bool
	// Cleared is what the move took out of the store: the builds from before the
	// one it replaced.
	Cleared Cleared
	// FromDeclared is the declaration of the build moved off, read from the
	// installed binary before anything changed. Its renamed keys, read
	// backwards, are what a move back is told a key the newer build
	// introduced was called before.
	FromDeclared plugin.Plugin
}

// CodeDowngrade is the refusal of an index's claim older than the version
// installed, which is taken only once somebody has agreed to that version.
const CodeDowngrade = "plugin.upgrade.downgrade"

// Upgrade moves one installed plugin to what its index now claims, printing
// the declaration diff. The digest it moves off keeps its store directory, and
// its trust entry with it, because the operator's approval named that artifact
// and the artifact has not changed: an index that moves back to it lands on
// bytes already approved, with what they were given. They are fetched again — a
// move always fetches before it can know which digest it is moving to. The
// builds from before that one go (clearOlder). Where the index claims what is
// installed, nothing is (unchanged).
//
// A claim older than the installed version is refused before anything is
// fetched (CodeDowngrade): moving back is Downgrade's, given the version a
// person agreed to.
func Upgrade(ctx context.Context, name string) (Upgraded, *view.Error) {
	return upgrade(ctx, name, false, false, "")
}

// PreviewUpgrade is Upgrade without the durable writes — see PreviewInstall,
// which it shares installFrom's dryRun branch with.
func PreviewUpgrade(ctx context.Context, name string) (Upgraded, *view.Error) {
	return upgrade(ctx, name, true, false, "")
}

// Downgrade is Upgrade for an index whose claim is older than the version
// installed, given the version somebody agreed to move back to. The claim is
// read again, and one older than the installed version but not to is refused,
// so a yes is to the version it was given for and not to whatever the index
// says by the time it is acted on; a claim that is newer by then is simply
// upgraded to. The bytes are verified as any install's are.
func Downgrade(ctx context.Context, name, to string) (Upgraded, *view.Error) {
	return upgrade(ctx, name, false, false, to)
}

// PreviewDowngrade is Downgrade without the durable writes.
func PreviewDowngrade(ctx context.Context, name, to string) (Upgraded, *view.Error) {
	return upgrade(ctx, name, true, false, to)
}

// upgrade is Upgrade's body. guard asks it to refuse, before anything lands,
// when the new declaration hands the plugin more than the old one had — what a
// sweep needs and what an operator naming a single plugin does not, since they
// are already reading the diff this would be protecting them from. agreed is
// the older version somebody agreed to move back to, "" for none.
func upgrade(ctx context.Context, name string, dryRun, guard bool, agreed string) (Upgraded, *view.Error) {
	locked, held, verr := lockedForChange(name)
	if verr != nil {
		return Upgraded{}, verr
	}
	if !held {
		shown := textclean.Address(name)
		hint := "`rta plugin install " + shown + "` installs it; a copy you put on $PATH " +
			"yourself upgrades the same way it arrived"
		// Not beside the install, which for a misspelled name is of a plugin nobody has.
		if guess := nearestManaged(name); guess != "" {
			hint = near.Asked(guess) + " `rta plugin list` shows what is installed"
		}
		return Upgraded{}, view.Errorf("plugin.upgrade.unknown", "%s is not managed by rta", shown).WithHint(hint)
	}
	listed, verr := Resolve(locked.Index + "/" + name)
	if verr != nil {
		return Upgraded{}, verr
	}
	// An older claim is decided here, before the old binary is launched and the
	// new one fetched, so a held move back costs nothing and changes nothing.
	claim := listed.Manifest.Version
	order, ordered := compareClaims(claim, locked.Version)
	older := ordered && order < 0
	if older && claim != agreed {
		return Upgraded{
			Report:     Report{Name: name, Version: claim, Index: listed.Index},
			FromDigest: locked.Digest, FromVersion: locked.Version, Older: true,
		}, olderClaim(listed.Index, name, locked.Version, claim, agreed)
	}

	// The old declaration, read before anything changes — from the installed
	// binary itself, which is the only honest source: the manifest's old
	// claim may never have matched and the declaration cache is a cache.
	//
	// Reading it means *running* it, and this is the only place in the tree
	// that runs bytes out of the store. describeStored is what makes that a
	// load rather than an exec.
	same := unchanged(listed, locked)
	oldDecl, verr := describeStored(ctx, name, locked.Digest, same)
	if verr != nil {
		return Upgraded{}, verr
	}

	// The record's word for it and the build's: rta.lock is a file like any other, and one that
	// was changed to say what the index does would keep an old build in place. The two have to
	// say the same, for versions that rta cannot order say nothing of which of them is newer.
	if same && strings.TrimPrefix(oldDecl.Version, "v") == strings.TrimPrefix(claim, "v") {
		// What an index says a plugin declares can change with the plugin as it is.
		if verr := verifyClaims(listed, oldDecl.whole()); verr != nil {
			return Upgraded{}, verr
		}
		return Upgraded{
			Report: Report{
				Name: name, Version: claim, Index: listed.Index, URL: locked.URL, Digest: locked.Digest,
				Path: storedPath(name, locked.Digest), Declared: oldDecl.Plugin, Refused: oldDecl.refused,
			},
			FromDigest: locked.Digest, FromVersion: locked.Version, UpToDate: true,
		}, nil
	}

	var grew []string
	var newDecl declaration
	gate := func(declared declaration) *view.Error {
		newDecl = declared
		if !guard {
			return nil
		}
		if grew = widenings(oldDecl, declared); len(grew) == 0 {
			return nil
		}
		return view.Errorf("plugin.upgrade.authority",
			"%s would gain what your last approval did not cover", name).
			WithHint("`rta plugin upgrade " + name + "` upgrades it once you have read the change; " +
				"`--dry-run` shows the whole declaration diff first")
	}

	report, verr := installFrom(ctx, listed, dryRun, gate)
	if verr != nil {
		if len(grew) == 0 {
			return Upgraded{}, verr
		}
		// A refusal still has to be reportable. What the operator needs from a
		// held-back row is what they still have and what they declined to move
		// to — so the pin that stands comes from the lock and the version from
		// the index's claim. There is no new digest to name: those bytes were
		// never placed, which is the point.
		return Upgraded{
			Report: Report{Name: name, Version: listed.Manifest.Version,
				Index: listed.Index, Declared: oldDecl.Plugin, Refused: oldDecl.refused},
			FromDigest: locked.Digest, FromVersion: locked.Version,
			Widenings: grew,
		}, verr
	}
	if report.Digest == locked.Digest {
		return Upgraded{Report: report, UpToDate: true,
			FromDigest: locked.Digest, FromVersion: locked.Version, Older: older}, nil
	}
	return Upgraded{
		Report: report, FromDigest: locked.Digest, FromVersion: locked.Version,
		Diff:  declarationDiff(oldDecl, newDecl),
		Older: older, FromDeclared: oldDecl.Plugin,
		Cleared: clearOlder(name, dryRun, report.Digest, locked.Digest),
	}, nil
}

// unchanged is whether the index claims nothing of a plugin but what was installed from
// it: the same version of the same download. To fetch it is to be given what is there
// already, and an upgrade of everything did that for each plugin with nothing newer: a
// hundred megabytes, on the days when all it had to say was "up to date".
//
// Only while the store serves that build. Where it does not, installing the same again is
// what puts it right.
func unchanged(listed Listed, locked LockEntry) bool {
	plat, ok := listed.Manifest.PlatformFor(runtime.GOOS, runtime.GOARCH)
	current, linked := CurrentDigest(locked.Name)
	return ok && linked && current == locked.Digest && locked.Artifact != "" && cameIn(plat, locked) &&
		listed.Manifest.Version == locked.Version
}

// cameIn is whether plat is the download that locked was installed from, and the same member of
// it: by the hash rta took of that, wherever the index says that it is to be had now.
func cameIn(plat Platform, locked LockEntry) bool {
	return plat.SHA256 == locked.Artifact && plat.Bin == locked.Bin
}

// olderClaim is the refusal of a claim below the installed version: the move
// back nobody has agreed to, or one the index has changed since somebody did.
func olderClaim(index, name, installed, claim, agreed string) *view.Error {
	if agreed != "" {
		return view.Errorf(CodeDowngrade, "index %s now claims %s %s, not the %s agreed to — nothing was changed",
			index, name, claim, agreed).
			WithHint("`rta plugin upgrade " + name + "` asks about what it claims now")
	}
	return view.Errorf(CodeDowngrade, "index %s now claims %s %s, older than the %s installed",
		index, name, claim, installed).
		WithHint("`rta plugin upgrade " + name + "` asks before it moves a plugin back; --yes answers")
}

// namesLocalFile reports whether one manifest URL will be read off this
// machine's filesystem rather than fetched.
func namesLocalFile(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && u.Scheme == "file"
}

// checkLocalArtifacts is the file:// gate: a manifest may name a path on this
// machine only when the index that named it was attached from this machine
// too.
//
// checkArtifactURL admits file:// for every manifest and says why — "file://
// exists for local indexes" — and it has no way to enforce the second half of
// its own sentence. It is the manifest grammar, so it also runs inside `rta
// plugin manifest`, which legitimately writes file:// URLs with no index in
// sight; putting the restriction there would refuse the local rehearsal the
// generator exists for. The grammar admits the scheme, and this decides the
// case, here, where the index is known.
//
// What it stops: an index cloned from anywhere can name
// file:///home/you/.ssh/id_ed25519 as an artifact, and Fetch opens
// whatever absolute path a manifest gives it, in rta's own unconfined process
// — while pluginhost's denyset refuses a *plugin* those exact paths. Nothing
// leaves the machine: the checksum gate returns before anything is launched,
// and plugindist is not reachable over MCP. What is left is a read rta had no
// business making, and two oracles — the mismatch message's sha256 prefix, and
// ENOENT against a mismatch — that land on the operator's terminal.
//
// **What this does not buy, said plainly:** the question it answers is "was
// this index attached from a path on this machine", not "did somebody local
// write it". `git clone https://evil/rta-plugins && rta plugin index add
// community ./rta-plugins` produces a local origin for an index somebody else
// authored, and docs/40-plugins/24-testing-and-publishing.md teaches that
// attach-by-path shape. The gate stops a *remote* index from reaching into the filesystem; it does
// not vouch for the contents of a local one, and nothing here could.
//
// The origin is read only when a manifest actually names a local file, so an
// index directory with no git remote at all still installs https artifacts and
// loses only the one thing it cannot show it is entitled to. Any failure to
// read it refuses: "I could not tell where this came from" belongs on the
// closed side of a question about reading the operator's files.
func checkLocalArtifacts(ctx context.Context, listed Listed, plat Platform) *view.Error {
	if !namesLocalFile(plat.URL) {
		return nil
	}
	ix, ok := IndexByName(listed.Index)
	if !ok {
		return noSuchIndex(listed.Index)
	}
	origin, verr := IndexOrigin(ctx, ix)
	if verr != nil {
		return verr
	}
	if kind, cerr := classifyGitURL(origin); cerr == nil && kind == gitLocalURL {
		return nil
	}
	return view.Errorf("plugin.install.localfile",
		"index %q names a local file and it was attached from %s",
		listed.Index, OriginForDisplay(origin)).
		WithHint("a file:// URL is for an index on this machine — the local rehearsal " +
			"`rta plugin manifest --index` writes — and an index attached from elsewhere " +
			"naming one is asking rta to open a file of its choosing; nothing was fetched, " +
			"and the manifest is the index's to fix")
}
