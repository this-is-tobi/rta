package plugindist

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Pruned is what one plugin gave up: the stored versions nothing runs.
type Pruned struct {
	Name string
	// Kept are the digests that stay — the one bin/ points at and the one
	// rta.lock records, which agree unless an install is mid-way.
	Kept []string
	// InUse are the ones that stay for now: an open rta still runs them.
	InUse []string
	// Removed are the digests taken out, trust withdrawn from each.
	Removed []string
	// Bytes is what they held, or would have.
	Bytes int64
	// Unclear marks a plugin whose store names no current version at all —
	// no bin/ link and no lock record. It is left exactly as it is, and said
	// so: nothing here may guess which copy somebody runs.
	Unclear bool
	// Problem is what kept the rest of Removed from going. The other plugins are
	// pruned all the same.
	Problem *view.Error
}

// Cleared is what an upgrade took out of the store behind it.
type Cleared struct {
	// Removed are the digests taken out, trust withdrawn from each, and Bytes
	// what they held. In a preview, what would be.
	Removed []string
	Bytes   int64
	// Approved are those of Removed whose approval stays, because it is for the
	// same bytes outside the store as well (approvedOutside).
	Approved []string
	// InUse are the older ones an open rta still runs, left for a later upgrade
	// or a prune.
	InUse []string
	// Problem is what kept the rest of them from going. The upgrade stands: it
	// had landed before any of this began.
	Problem *view.Error
}

// Prune removes every stored version of every managed plugin that nothing
// runs, and reports what went.
//
// An upgrade keeps the digest it moves off, and leaves the ones an open rta
// still runs (clearOlder). What stays here is only what runs: the digest bin/
// points at, the one rta.lock records, and those of an open rta. A move back
// fetches its bytes again in any case. Trust is withdrawn from each pruned
// digest the way remove withdraws it: the approval was for those bytes, and the
// bytes are going. What went before an error is answered with it.
func Prune() ([]Pruned, *view.Error) { return prune(false) }

// PreviewPrune answers what Prune would do without touching the store or
// the trust record, for `rta plugin prune --dry-run`.
func PreviewPrune() ([]Pruned, *view.Error) { return prune(true) }

func prune(dryRun bool) (out []Pruned, verr *view.Error) {
	entries, err := os.ReadDir(StoreDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, view.Errorf("plugin.prune.store", "%v", err)
	}
	open, verr := openServers()
	if verr != nil {
		return nil, verr
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := Pruned{Name: e.Name()}
		// The lock for one plugin at a time: an install that comes meanwhile
		// waits for the builds of one and not of all.
		verr := whileNothingLands(dryRun, func(locked []LockEntry) *view.Error {
			keep := runs(p.Name, locked)
			if len(keep) == 0 {
				p.Unclear, p.Kept = true, StoredDigests(p.Name)
				return nil
			}
			for _, d := range StoredDigests(p.Name) {
				if keep[d] {
					p.Kept = append(p.Kept, d)
				}
			}
			c := takeOut(p.Name, keep, open, dryRun)
			p.Removed, p.InUse, p.Bytes, p.Problem = c.Removed, c.InUse, c.Bytes, c.Problem
			return nil
		})
		if verr != nil {
			return out, verr
		}
		if p.Unclear || len(p.Removed)+len(p.InUse) > 0 || p.Problem != nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// clearOlder takes out the stored builds of a plugin that an upgrade has just
// left two moves behind: all but the ones in stay, which are the digest it moved
// to and the one it moved off, what runs, and what an open rta still does.
//
// **An upgrade added a directory and removed none.** A plugin followed through
// fifty releases held fifty copies, each with its approval: ten gigabytes in 710
// copies, measured, for eighteen plugins. Prune took them out for whoever knew
// to ask. The one moved off is kept, since a move back is the next thing
// somebody does about a bad release; nobody goes back two.
//
// The approvals go with the bytes, as a prune's do. That is the safe direction,
// and an index that moves back further than one build installs bytes the
// operator approves again by naming the plugin, as any others.
//
// What goes wrong here is told beside the upgrade and does not undo it: the new
// build is placed, trusted and recorded by now, and old copies are only space.
func clearOlder(name string, dryRun bool, stay ...string) (c Cleared) {
	open, verr := openServers()
	if verr != nil {
		return Cleared{Problem: verr}
	}
	verr = whileNothingLands(dryRun, func(locked []LockEntry) *view.Error {
		keep := runs(name, locked)
		for _, d := range stay {
			keep[d] = true
		}
		c = takeOut(name, keep, open, dryRun)
		return c.Problem
	})
	c.Problem = verr
	return c
}

// whileNothingLands runs do under the lock an install places a build with
// (underLock). Outside it, a build placed and not yet linked is one nothing
// names, and was taken out from under the install that had just placed it. A
// preview takes no lock, since it writes nothing, and reads the record the same
// way: one that cannot be read refuses it, since shown as empty it left bin/
// alone to say which copy was current, and a copy the record names while an
// install is mid-way was then pruned (ReadLockForChange).
func whileNothingLands(dryRun bool, do func(locked []LockEntry) *view.Error) *view.Error {
	if !dryRun {
		return underLock(do)
	}
	locked, verr := ReadLockForChange()
	if verr != nil {
		return verr
	}
	return do(locked)
}

// runs is the digests of name that are current: the one bin/ points at and the
// one rta.lock records.
func runs(name string, locked []LockEntry) map[string]bool {
	keep := map[string]bool{}
	if cur, ok := CurrentDigest(name); ok {
		keep[cur] = true
	}
	for _, l := range locked {
		if l.Name == name && l.Digest != "" {
			keep[l.Digest] = true
		}
	}
	return keep
}

// openServers is the servers whose record has to speak for the builds they run.
//
// An open rta says it itself, by its hold (pluginhost.ClaimStored). A server from
// before there was a hold, or on a disk where none can be seen, says it in its
// record, and there a silent one counts as well: a machine that just woke has not
// heard from any of them yet. A list of them that cannot be read refuses: taken
// for none, it let the build of one that is open go. A record can only keep a
// build, since it is a file that anything that runs as the operator can write.
func openServers() ([]session.Record, *view.Error) {
	open, silent, err := session.Records()
	if err != nil {
		return nil, view.Errorf("plugin.prune.open", "which servers are open could not be read: %v", err)
	}
	for _, r := range silent {
		if !r.Holds {
			open = append(open, r)
		}
	}
	return open, nil
}

// atOnce is how many builds takeOut claims at a time. Each claim is an open file,
// and a store can hold more builds of one plugin than a process may have open.
const atOnce = 32

// takeOut removes the stored builds of name that are not in keep, and leaves the
// ones an open rta runs. What went before a problem is still answered.
//
// Not through a link: with one in the place of the plugin's directory, what is
// there is wherever it leads, and may be anybody's.
func takeOut(name string, keep map[string]bool, open []session.Record, dryRun bool) (c Cleared) {
	if info, err := os.Lstat(filepath.Join(StoreDir(), name)); err != nil || !info.IsDir() {
		return c
	}
	old := slices.DeleteFunc(StoredDigests(name), func(d string) bool { return keep[d] })
	inUse := func(digest string) bool {
		return slices.ContainsFunc(open, func(r session.Record) bool { return r.Plugins[name] == digest })
	}
	trust := plugintrust.Load()
	for batch := range slices.Chunk(old, atOnce) {
		if verr := c.takeOut(name, batch, inUse, trust, dryRun); verr != nil {
			c.Problem = verr
			break
		}
	}
	return c
}

// takeOut adds what becomes of some builds of name to c, and answers why the ones
// after them are not to be tried.
//
// The approvals and the copies are held off a forced exit together, as an
// install's and a remove's writes are. An exit between them left copies in the
// store whose approval was gone, kept for a move back they could no longer serve,
// and holding their space until a prune ran again. That is also how one that
// cannot be removed is left, with the rest gone all the same: the next prune
// takes it.
func (c *Cleared) takeOut(name string, builds []string, inUse func(string) bool, trust plugintrust.Set, dryRun bool) *view.Error {
	var going, withdrawn []string
	for _, d := range builds {
		release, free := pluginhost.ClaimStored(filepath.Join(StoreDir(), name, d))
		defer release()
		if !free || inUse(d) {
			c.InUse = append(c.InUse, d)
			continue
		}
		going = append(going, d)
		if !approvedOutside(trust, d) {
			withdrawn = append(withdrawn, d)
		}
	}
	if !dryRun && len(withdrawn) > 0 {
		defer shutdown.Hold()()
		// By digest, as remove does: untrusting by name would also revoke a
		// same-named binary the operator trusted on $PATH.
		if verr := plugintrust.Withdraw(withdrawn...); verr != nil {
			return verr
		}
	}
	for _, d := range going {
		dir := filepath.Join(StoreDir(), name, d)
		size := dirSize(dir)
		if !dryRun {
			if err := removeAll(dir); err != nil {
				c.Problem = view.Errorf("plugin.prune.store", "%v", err)
				continue
			}
		}
		c.Removed, c.Bytes = append(c.Removed, d), c.Bytes+size
		if !slices.Contains(withdrawn, d) {
			c.Approved = append(c.Approved, d)
		}
	}
	return nil
}

// approvedOutside reports whether the approval of a stored build is for more than
// the store's copy of it, and has to stay when that goes: the operator approved a
// file of their own with these bytes, or the system root has them too, where
// their entry is what says which files the plugin may read.
func approvedOutside(trust plugintrust.Set, digest string) bool {
	_, own := ownFile(trust, digest)
	return own || len(plugintrust.SystemTrusted(digest)) > 0
}

// ownFile is the file outside the store that the operator approved digest for,
// where it still has those bytes: the name alone may hold a later build by now.
func ownFile(trust plugintrust.Set, digest string) (path string, ok bool) {
	e, ok := trust.Entry(digest)
	if !ok || e.System || e.Path == "" || InStore(e.Path) {
		return "", false
	}
	id, err := pluginhost.Identify(e.Path)
	// Nor a link that leads into the store: that is the store's copy again.
	return e.Path, err == nil && id.Digest == digest && !InStore(id.Path)
}

// approvedPath is the path an install records with its approval: stored, where it
// places the build, or that of a file of the operator's own that has the same
// approval already. There is one path to an approval, and with the store's in its
// place nothing said that the other file needs it when the store's copy goes.
func approvedPath(digest, stored string) string {
	if own, ok := ownFile(plugintrust.Load(), digest); ok {
		return own
	}
	return stored
}

// PruneCopies removes the private copies of plugins on $PATH that nobody has
// started in a day and no rta is running (pluginhost.ManagedRun), and answers
// how many went and what they held, or would have. A launch and an install
// sweep the same ones: this is for the person who asks rta for its space back
// and does neither. No trust goes with them, since it was given to the plugin
// on $PATH, which is still there; and one that cannot be removed is left
// uncounted.
func PruneCopies(dryRun bool) (copies int, size int64) {
	for _, dir := range pluginhost.StaleCopies() {
		held := dirSize(dir)
		if !dryRun && !pluginhost.RemoveStale(dir) {
			continue
		}
		copies++
		size += held
	}
	return copies, size
}

// dirSize is the bytes under dir, for the receipt. An entry that cannot be
// read counts as nothing rather than failing the prune over a number.
func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil //nolint:nilerr // an entry that cannot be read is worth nothing on the receipt, and no reason to stop counting the rest
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
