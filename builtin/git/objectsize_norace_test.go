//go:build !race

// The race detector's own bookkeeping allocates, so a bound on allocated bytes holds only
// without it.

package git

import (
	"runtime"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
)

// A stream of some kilobytes that inflates to megabytes is left where its header says it ends:
// the object on its own, the one in a pack, the delta, and a header that does not end.
func TestAnObjectTakesNoMoreMemoryThanItStates(t *testing.T) {
	const holds = 64 << 20
	dir, store := emptyStore(t)
	blob := inPack{name: named(0), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, "", 200)}
	endless := deltaOf(t, named(1), named(0), delta(200, 200, copied(200)...))
	endless.stream = deflated(t, delta(200, 200, copied(200)...), holds)
	packOf(t, dir, blob, endless, inPack{name: named(2), kind: plumbing.CommitObject, stated: 200, stream: deflated(t, "", holds)})
	looseAs(t, dir, named(3), deflated(t, "tree 200\x00", holds))
	looseAs(t, dir, named(4), deflated(t, "commit ", holds))
	// Once, for what reading any object sets up.
	if _, err := store.EncodedObject(plumbing.AnyObject, named(0)); err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]plumbing.Hash{"a delta": named(1), "a commit in a pack": named(2), "a tree in no pack": named(3), "a header": named(4)} {
		for what, read := range map[string]func() error{
			"its content": func() error { _, err := store.EncodedObject(plumbing.AnyObject, h); return err },
			"its size":    func() error { _, err := store.EncodedObjectSize(h); return err },
		} {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			err := read()
			runtime.ReadMemStats(&after)
			if what == "its content" && err == nil {
				t.Errorf("%s that holds more than it says was read", name)
			}
			if asked := after.TotalAlloc - before.TotalAlloc; asked > 1<<20 {
				t.Errorf("%s, %s: %d bytes of memory were asked for", name, what, asked)
			}
		}
	}
}

// A delta may give its base by its place in the pack. An index has the place of each name and
// not the name at each place, and turned round it takes several times what it is.
func TestABaseIsFoundByItsPlaceAlone(t *testing.T) {
	dir, store := emptyStore(t)
	blob := inPack{name: named(0), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, "", 200)}
	objects := []inPack{blob, deltaAfter(t, named(1), blob, delta(200, 200, copied(200)...))}
	for i := range 50_000 {
		objects = append(objects, inPack{name: named(i + 2), kind: plumbing.BlobObject, stream: blob.stream[:1]})
	}
	packOf(t, dir, objects...)
	if err := store.HasEncodedObject(named(0)); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := store.EncodedObject(plumbing.AnyObject, named(1))
	runtime.ReadMemStats(&after)
	if asked := after.TotalAlloc - before.TotalAlloc; err != nil || asked > 1<<20 {
		t.Errorf("a delta of one of %d objects: %v, and %d bytes of memory were asked for", len(objects), err, asked)
	}
}
