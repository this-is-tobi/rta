package plugindist

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Pruned is what one plugin gave up: the stored versions nothing runs.
type Pruned struct {
	Name string
	// Kept are the digests that stay — the one bin/ points at and the one
	// rta.lock records, which agree unless an install is mid-way.
	Kept []string
	// Removed are the digests taken out, trust withdrawn from each.
	Removed []string
	// Bytes is what they held, or would have.
	Bytes int64
	// Unclear marks a plugin whose store names no current version at all —
	// no bin/ link and no lock record. It is left exactly as it is, and said
	// so: nothing here may guess which copy somebody runs.
	Unclear bool
}

// Prune removes every stored version of every managed plugin that nothing
// runs, and reports what went.
//
// The store keeps a previous digest's directory, with its trust entry, so an
// index that moves back to it lands on bytes already approved (store.go), and
// nothing ever took the older ones out: an upgrade added a directory and
// removed none, so a machine that followed a plugin through ten releases held
// ten copies of it — a gigabyte and a half, measured, for twelve plugins. What
// stays is what runs: the digest bin/ points at and the one rta.lock records.
// A move back fetches its bytes again in any case. Trust is withdrawn from
// each pruned digest the way remove withdraws it: the approval was for those
// bytes, and the bytes are going.
func Prune() ([]Pruned, *view.Error) { return prune(false) }

// PreviewPrune answers what Prune would do without touching the store or
// the trust record, for `rta plugin prune --dry-run`.
func PreviewPrune() ([]Pruned, *view.Error) { return prune(true) }

func prune(dryRun bool) ([]Pruned, *view.Error) {
	entries, err := os.ReadDir(StoreDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, view.Errorf("plugin.prune.store", "%v", err)
	}
	// The record's half of what is kept, read so that one which cannot be
	// read refuses the prune: shown as empty, it left bin/ alone to say which
	// copy was current, and a copy the record names while an install is
	// mid-way was then pruned (ReadLockForChange).
	locked, verr := ReadLockForChange()
	if verr != nil {
		return nil, verr
	}
	recorded := map[string]string{}
	for _, l := range locked {
		recorded[l.Name] = l.Digest
	}
	var out []Pruned
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		keep := map[string]bool{}
		if cur, ok := CurrentDigest(name); ok {
			keep[cur] = true
		}
		if d := recorded[name]; d != "" {
			keep[d] = true
		}
		p := Pruned{Name: name}
		stored := StoredDigests(name)
		if len(keep) == 0 {
			p.Unclear, p.Kept = true, stored
			out = append(out, p)
			continue
		}
		for _, d := range stored {
			if keep[d] {
				p.Kept = append(p.Kept, d)
				continue
			}
			p.Removed = append(p.Removed, d)
			p.Bytes += dirSize(filepath.Join(StoreDir(), name, d))
		}
		if len(p.Removed) == 0 {
			continue
		}
		if !dryRun {
			for _, d := range p.Removed {
				if verr := pruneStored(name, d); verr != nil {
					return nil, verr
				}
			}
		}
		out = append(out, p)
	}
	return out, nil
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

// pruneStored takes one stored version out: its trust, then its copy.
//
// The two are held off a forced exit together, one version at a time, as an
// install's and a remove's writes are. An exit between them left a copy in
// the store whose trust was gone — kept for a move back it could no longer
// serve, and holding its space until a prune ran again. Between versions an
// exit leaves each one whole, gone or kept, which is all a prune promises:
// the next one takes what this one did not reach.
func pruneStored(name, digest string) *view.Error {
	defer shutdown.Hold()()
	// By digest, as remove does: untrusting by name would also revoke a
	// same-named binary the operator trusted on $PATH.
	if verr := withdrawStored(digest); verr != nil {
		return verr
	}
	if err := removeAll(filepath.Join(StoreDir(), name, digest)); err != nil {
		return view.Errorf("plugin.prune.store", "%v", err)
	}
	return nil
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
