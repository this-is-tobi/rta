package git

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1" //nolint:gosec // the checksum a pack ends with
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/idxfile"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// inPack is one object of a pack this makes: what its header states, the base it names where
// it is a delta, and what its stream holds, which need not be what was stated.
type inPack struct {
	name   plumbing.Hash
	kind   plumbing.ObjectType
	stated int64
	base   []byte
	stream []byte
}

// deflated is head and then n zeros, as git stores them.
func deflated(t *testing.T, head string, n int64) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	if _, err := io.WriteString(w, head); err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(w, zeros{}, n); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// named is a hash no object of these tests has by its content.
func named(n int) plumbing.Hash {
	return plumbing.ComputeHash(plumbing.BlobObject, []byte("object "+strconv.Itoa(n)))
}

// packOf puts objects into a pack of the repository at dir, with the index git would want.
func packOf(t *testing.T, dir string, objects ...inPack) {
	t.Helper()
	pack := []byte("PACK")
	pack = binary.BigEndian.AppendUint32(pack, 2)
	pack = binary.BigEndian.AppendUint32(pack, uint32(len(objects))) //nolint:gosec // a few
	index := new(idxfile.Writer)
	for _, o := range objects {
		index.Add(o.name, uint64(len(pack)), 0)
		c, left := byte(o.kind)<<4|byte(o.stated&15), o.stated>>4
		for ; left > 0; left >>= 7 {
			pack = append(pack, c|0x80)
			c = byte(left & 127)
		}
		pack = append(append(append(pack, c), o.base...), o.stream...)
	}
	sum := sha1.Sum(pack) //nolint:gosec // what a pack ends with
	if err := index.OnFooter(sum); err != nil {
		t.Fatal(err)
	}
	idx, err := index.Index()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if _, err := idxfile.NewEncoder(&b).Encode(idx); err != nil {
		t.Fatal(err)
	}
	stem := "pack-" + plumbing.Hash(sum).String()
	writeFile(t, dir, filepath.Join(".git", packDir, stem+".pack"), string(append(pack, sum[:]...)))
	writeFile(t, dir, filepath.Join(".git", packDir, stem+".idx"), b.String())
}

// looseAs is an object of the repository at dir in no pack, whose file holds stream.
func looseAs(t *testing.T, dir string, name plumbing.Hash, stream []byte) {
	t.Helper()
	file := filepath.Join(dir, ".git", "objects", name.String()[:2], name.String()[2:])
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(file)
	if err := os.WriteFile(file, stream, 0o600); err != nil {
		t.Fatal(err)
	}
}

// emptyStore is a repository with no object in it, and its storage.
func emptyStore(t *testing.T) (string, onDisk) {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q")
	store := storageAt(context.Background(), gitFiles(hostFilesAt(filepath.Join(dir, ".git"))), nil, nil)
	t.Cleanup(func() { _ = store.Close() })
	return dir, store
}

// contentRefused reports whether the content of h is refused, by its name and for why.
func contentRefused(store onDisk, h plumbing.Hash, why string) (string, bool) {
	o, err := store.EncodedObject(plumbing.AnyObject, h)
	if err == nil {
		_, err = o.Reader()
	}
	if err == nil {
		return "it was read", false
	}
	return err.Error(), strings.Contains(err.Error(), h.String()) && strings.Contains(err.Error(), why)
}

// An object is what its header says it is, and a stream that holds more or less is one that
// git calls corrupt. Nothing past the size is read, of which the memory a call takes is the
// measure (TestAnObjectTakesNoMoreMemoryThanItStates).
func TestAnObjectHoldsWhatItsHeaderSays(t *testing.T) {
	for _, kind := range []plumbing.ObjectType{plumbing.CommitObject, plumbing.TreeObject, plumbing.BlobObject, plumbing.TagObject} {
		for holds, why := range map[int64]string{199: "its header says 200 B", 200: "", 201: "more than the 200 B its header says"} {
			dir, store := emptyStore(t)
			alone, packed := named(1), named(2)
			looseAs(t, dir, alone, deflated(t, kind.String()+" 200\x00", holds))
			packOf(t, dir, inPack{name: packed, kind: kind, stated: 200, stream: deflated(t, "", holds)})
			for where, h := range map[string]plumbing.Hash{"in no pack": alone, "in a pack": packed} {
				if size, err := store.EncodedObjectSize(h); err != nil || size != 200 {
					t.Errorf("a %s %s: its size is %d, %v", kind, where, size, err)
				}
				if why == "" {
					o, err := store.EncodedObject(kind, h)
					if err != nil {
						t.Errorf("a %s %s: %v", kind, where, err)
					} else if content, err := contentOf(o); err != nil || content != strings.Repeat("\x00", 200) {
						t.Errorf("a %s %s was read as another: %v", kind, where, err)
					}
					continue
				}
				if said, ok := contentRefused(store, h, why); !ok {
					t.Errorf("a %s %s of 200 bytes that holds %d: %s, want that it is damaged: %q", kind, where, holds, said, why)
				}
			}
		}
	}
}

// What is said of the object reaches whoever asked for the history it is in.
func TestALogStopsAtACommitThatHoldsMoreThanItSays(t *testing.T) {
	dir, repo := testRepo(t)
	h := commitFile(t, repo, dir, "a.txt", "one\n", "first")
	looseAs(t, dir, h, deflated(t, "commit 200\x00", 1<<20))
	for name, read := range map[string]plugin.Handler{"log": runLog, "status": runStatus, "diff": runDiff} {
		if _, err := read(context.Background(), req(t, dir, nil)); err == nil || !strings.Contains(err.Error(), "more than the 200 B its header says") {
			t.Errorf("git.%s: %v, want what is wrong with the commit", name, err)
		}
	}
}

// A header in no pack is a kind, a size and a zero, and git looks no further for one.
func TestAnObjectWhoseHeaderIsNoneIsDamaged(t *testing.T) {
	dir, store := emptyStore(t)
	for i, header := range []string{
		"", "commit", "commit 200", "commit \x00", "200\x00", "commit -200\x00", "commit +200\x00", "commit 0x8\x00",
		"commit 99999999999999999999\x00", "ofs-delta 200\x00", "folder 200\x00", "commit " + strings.Repeat("0", 40) + "200\x00",
	} {
		h := named(i)
		looseAs(t, dir, h, deflated(t, header, 0))
		if said, ok := contentRefused(store, h, "damaged"); !ok {
			t.Errorf("%q: %s", header, said)
		}
		if size, err := store.EncodedObjectSize(h); err == nil {
			t.Errorf("%q: its size is %d", header, size)
		}
	}
	h := named(100)
	looseAs(t, dir, h, []byte("no stream"))
	if said, ok := contentRefused(store, h, "damaged"); !ok {
		t.Errorf("a file that is no object: %s", said)
	}
	packOf(t, dir, inPack{name: named(101), kind: 5, stated: 1, stream: deflated(t, "x", 0)})
	if said, ok := contentRefused(store, named(101), "damaged"); !ok {
		t.Errorf("an object of no kind in a pack: %s", said)
	}
}

// delta is one that applies to an object of from bytes and says that it writes to.
func delta(from, to uint64, commands ...byte) string {
	b := binary.AppendUvarint(nil, from)
	return string(append(binary.AppendUvarint(b, to), commands...))
}

// deltaOf is a delta of the object base by its hash, in a pack that states its length.
func deltaOf(t *testing.T, name, base plumbing.Hash, content string) inPack {
	return inPack{name: name, kind: plumbing.REFDeltaObject, stated: int64(len(content)), base: base[:], stream: deflated(t, content, 0)}
}

// deltaAfter is a delta of base by its place, which is right ahead of it in the pack.
func deltaAfter(t *testing.T, name plumbing.Hash, base inPack, content string) inPack {
	t.Helper()
	back := 2 + len(base.stream) // after a header of two bytes, and given in one
	if base.stated>>4 == 0 || base.stated>>11 != 0 || base.base != nil || back > 127 {
		t.Fatalf("a base of %d bytes, %d back", base.stated, back)
	}
	return inPack{name: name, kind: plumbing.OFSDeltaObject, stated: int64(len(content)), base: []byte{byte(back)}, stream: deflated(t, content, 0)}
}

// copied has a delta take the n first bytes of what it applies to, n being less than 256.
func copied(n byte) []byte { return []byte{0x90, n} }

// An object in a pack is as a rule what a few deltas make of another, and each step is held to
// what an object is: no delta writes more than it says, or more than is read of the kind, and
// there is an end to them.
func TestTheDeltasAnObjectIsMadeByAreBounded(t *testing.T) {
	entire := func(name plumbing.Hash, kind plumbing.ObjectType, size int64) inPack {
		return inPack{name: name, kind: kind, stated: size, stream: deflated(t, "", size)}
	}
	blob := entire(named(0), plumbing.BlobObject, 200)
	// chain is n deltas, the first of blob and each of the one before, that write 200 bytes each.
	chain := func(n int) []inPack {
		objects := []inPack{blob}
		for i := range n {
			objects = append(objects, deltaOf(t, named(i+1), named(i), delta(200, 200, copied(200)...)))
		}
		return objects
	}
	one := named(1)
	longer := deltaOf(t, one, named(0), delta(200, 200, copied(200)...))
	longer.stream = deflated(t, delta(200, 200, copied(200)...), 1)
	huge := deltaOf(t, one, named(0), delta(200, 200, copied(200)...))
	huge.stated = maxTreeBytes + 1
	for name, c := range map[string]struct {
		objects []inPack
		of      plumbing.Hash
		why     string
	}{
		"a delta":                           {chain(1), one, ""},
		"as many as git makes":              {chain(maxDeltas), named(maxDeltas), ""},
		"more than git makes":               {chain(maxDeltas + 1), named(maxDeltas + 1), "more than the 4095 deltas"},
		"a delta of itself":                 {[]inPack{deltaOf(t, one, one, delta(200, 200, copied(200)...))}, one, "more than the 4095 deltas"},
		"one that is longer than it says":   {[]inPack{blob, longer}, one, "more than the"},
		"one that says it is endless":       {[]inPack{blob, huge}, one, "one of the deltas that make it is 64.0 MiB"},
		"one that writes more than it says": {[]inPack{blob, deltaOf(t, one, named(0), delta(200, 100, copied(200)...))}, one, "invalid delta"},
		"one that writes less than it says": {[]inPack{blob, deltaOf(t, one, named(0), delta(200, 300, copied(200)...))}, one, "invalid delta"},
		"one that says no size":             {[]inPack{blob, deltaOf(t, one, named(0), "\xff\xff")}, one, "invalid delta"},
		"a commit that says it is too large": {[]inPack{entire(named(0), plumbing.CommitObject, 200),
			deltaOf(t, one, named(0), delta(200, maxCommitBytes+1))}, one, "larger than the 4.0 MiB this reads of one"},
		"a delta of one that is": {[]inPack{entire(named(0), plumbing.CommitObject, 200), deltaOf(t, one, named(0), delta(200, maxCommitBytes+1)),
			deltaOf(t, named(2), one, delta(maxCommitBytes+1, 200, copied(200)...))}, named(2), "a delta of an object of 4.0 MiB"},
		"a file that says it is too large": {[]inPack{blob, deltaOf(t, one, named(0), delta(200, maxTreeBytes+1))}, one, "the blob "},
		"a delta of a file that is not held": {[]inPack{{name: named(0), kind: plumbing.BlobObject, stated: maxTreeBytes + 1, stream: deflated(t, "", 0)},
			deltaOf(t, one, named(0), delta(maxTreeBytes+1, 200, copied(200)...))}, one, "is a delta of one of 64.0 MiB, larger than the 64.0 MiB"},
	} {
		dir, store := emptyStore(t)
		packOf(t, dir, c.objects...)
		if c.why != "" {
			if said, ok := contentRefused(store, c.of, c.why); !ok {
				t.Errorf("%s: %s, want %q", name, said, c.why)
			}
			continue
		}
		o, err := store.EncodedObject(plumbing.BlobObject, c.of)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if content, err := contentOf(o); err != nil || content != strings.Repeat("\x00", 200) {
			t.Errorf("%s was read as another: %v", name, err)
		}
	}
}

// The next object asked for is as a rule a delta of the last, so each on the way to one is
// kept: a history of as many versions as there are deltas would else apply them all for each.
func TestTheDeltasOfAnObjectAreAppliedOnce(t *testing.T) {
	dir, _ := emptyStore(t)
	blob := inPack{name: named(0), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, "", 200)}
	objects := []inPack{blob, deltaAfter(t, named(1), blob, delta(200, 200, copied(200)...))}
	for i := range 50 {
		objects = append(objects, deltaOf(t, named(i+2), named(i+1), delta(200, 200, copied(200)...)))
	}
	packOf(t, dir, objects...)
	const looks = 1 << 20
	ctx := overAfter(looks)
	store := storageAt(ctx, gitFiles(hostFilesAt(filepath.Join(dir, ".git"))), nil, nil)
	defer func() { _ = store.Close() }()
	for _, c := range []struct{ of, looks int }{{51, 60}, {50, 5}, {1, 5}, {0, 5}} {
		*ctx.left = looks
		if _, err := store.EncodedObject(plumbing.AnyObject, named(c.of)); err != nil {
			t.Errorf("the object %d: %v", c.of, err)
		}
		if got := looks - *ctx.left; got > c.looks {
			t.Errorf("the object %d had the call looked at %d times, want at most %d", c.of, got, c.looks)
		}
	}
}

// git reads an object that is damaged where it looks first from wherever else there is one,
// as where a disk that was full cut the file of one that was packed since. What is wrong with
// the one that was found is the answer only where there is no other.
func TestADamagedObjectIsReadWhereThereIsAnother(t *testing.T) {
	const good, cut, none = "good", "cut", "none"
	whole := inPack{name: named(0), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, "", 200)}
	short := whole
	short.stream = deflated(t, "", 100)
	for _, c := range []struct {
		loose, packed string
		first         string // where it is looked for first
		want          string // why it is refused, "" where it is read
	}{
		{cut, good, "loose", ""},
		{cut, good, "packed", ""},
		{good, cut, "loose", ""},
		{good, cut, "packed", ""},
		{cut, cut, "loose", "its header says 300 B"},
		{cut, cut, "packed", "its header says 200 B"},
		{cut, none, "loose", "its header says 300 B"},
		{cut, none, "packed", "its header says 300 B"},
		{none, cut, "loose", "its header says 200 B"},
		{none, cut, "packed", "its header says 200 B"},
	} {
		dir, store := emptyStore(t)
		objects := []inPack{{name: named(1), kind: plumbing.BlobObject, stated: 200, stream: whole.stream}}
		switch c.packed {
		case good:
			objects = append(objects, whole)
		case cut:
			objects = append(objects, short)
		}
		packOf(t, dir, objects...)
		switch c.loose {
		case good:
			looseAs(t, dir, named(0), deflated(t, "blob 200\x00", 200))
		case cut:
			looseAs(t, dir, named(0), deflated(t, "blob 300\x00", 100))
		}
		if c.first == "packed" {
			// The packs are asked first once they have been read.
			if err := store.HasEncodedObject(named(1)); err != nil {
				t.Fatal(err)
			}
		}
		if c.want != "" {
			if said, ok := contentRefused(store, named(0), c.want); !ok {
				t.Errorf("%+v: %s", c, said)
			}
			continue
		}
		o, err := store.EncodedObject(plumbing.BlobObject, named(0))
		if err != nil {
			t.Errorf("%+v: %v", c, err)
		} else if content, err := contentOf(o); err != nil || content != strings.Repeat("\x00", 200) {
			t.Errorf("%+v: read as another: %v", c, err)
		}
		if size, err := store.EncodedObjectSize(named(0)); err != nil || size != 200 {
			t.Errorf("%+v: of %d bytes, %v", c, size, err)
		}
	}
}

// git packs an object again and leaves the old pack for a while, so a good copy may be in
// another pack than the first that has one.
func TestADamagedObjectIsReadFromAnotherPack(t *testing.T) {
	whole := inPack{name: named(0), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, "", 200)}
	headless := inPack{name: named(0), kind: plumbing.InvalidObject, stated: 200, stream: whole.stream}
	short := whole
	short.stream = deflated(t, "", 100)
	for name, c := range map[string]struct {
		copies [2]inPack
		cut    bool   // whether the pack of the second ends before it
		want   string // why it is refused, "" where it is read
	}{
		"cut short in one":                   {copies: [2]inPack{whole, short}},
		"without a header in one":            {copies: [2]inPack{whole, headless}},
		"past the end of one":                {copies: [2]inPack{whole, whole}, cut: true},
		"cut short in both":                  {copies: [2]inPack{short, short}, want: "its header says 200 B"},
		"cut short, and past the end of one": {copies: [2]inPack{short, whole}, cut: true, want: "its header says 200 B"},
	} {
		// Which of two packs is asked first goes by their names, and those by what is in them.
		first := map[bool]int{}
		for beside := range int64(12) {
			dir, store := emptyStore(t)
			other := inPack{name: named(2), kind: plumbing.BlobObject, stated: 300 + beside, stream: deflated(t, "", 300+beside)}
			packOf(t, dir, other, c.copies[1])
			if c.cut {
				if err := os.Truncate(packsIn(t, dir)[0], int64(12+2+len(other.stream))); err != nil {
					t.Fatal(err)
				}
			}
			packOf(t, dir, c.copies[0], inPack{name: named(1), kind: plumbing.BlobObject, stated: beside, stream: deflated(t, "", beside)})
			if err := store.HasEncodedObject(named(2)); err != nil {
				t.Fatal(err)
			}
			_, err := store.objects.packs[0].index.FindOffset(named(2))
			first[err == nil]++
			if c.want != "" {
				if said, ok := contentRefused(store, named(0), c.want); !ok {
					t.Errorf("%s: %s", name, said)
				}
				continue
			}
			if size, err := store.EncodedObjectSize(named(0)); err != nil || size != 200 {
				t.Errorf("%s: of %d bytes, %v", name, size, err)
			}
			o, err := store.EncodedObject(plumbing.BlobObject, named(0))
			if err != nil {
				t.Errorf("%s: %v", name, err)
			} else if content, err := contentOf(o); err != nil || content != strings.Repeat("\x00", 200) {
				t.Errorf("%s: read as another: %v", name, err)
			}
		}
		if len(first) != 2 {
			t.Errorf("%s: the same pack was asked first each time, so the other way round is not covered", name)
		}
	}
}

// A call bounds what it reads by the sizes it asks for first. Where the copy that says so is
// damaged and the one that is read in its place is larger, the bound would hold nothing.
func TestAnObjectIsNoLargerThanItWasSaidToBe(t *testing.T) {
	good := inPack{name: named(0), kind: plumbing.BlobObject, stated: 4000, stream: deflated(t, "", 4000)}
	lies := inPack{name: named(0), kind: plumbing.BlobObject, stated: 5, stream: deflated(t, "", 100)}
	other := inPack{name: named(1), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, "", 200)}
	for name, c := range map[string]struct {
		make func(dir string)
		// before and between list the packs, which are asked first from then on.
		before, between bool
	}{
		"in a pack, and good by itself": {make: func(dir string) {
			packOf(t, dir, lies, other)
			looseAs(t, dir, named(0), deflated(t, "blob 4000\x00", 4000))
		}, before: true},
		"by itself, and good in a pack": {make: func(dir string) {
			packOf(t, dir, good, other)
			looseAs(t, dir, named(0), deflated(t, "blob 5\x00", 100))
		}},
		"by itself, and good in a pack that is asked first by then": {make: func(dir string) {
			packOf(t, dir, good, other)
			looseAs(t, dir, named(0), deflated(t, "blob 5\x00", 100))
		}, between: true},
	} {
		dir, store := emptyStore(t)
		c.make(dir)
		list := func(now bool) {
			if !now {
				return
			}
			if err := store.HasEncodedObject(named(1)); err != nil {
				t.Fatal(err)
			}
		}
		list(c.before)
		for range 2 {
			if size, err := store.EncodedObjectSize(named(0)); err != nil || size != 5 {
				t.Errorf("%s: of %d bytes, %v, want the 5 it says", name, size, err)
			}
			list(c.between)
			if said, ok := contentRefused(store, named(0), "3.9 KiB, and another says it is 5 B"); !ok {
				t.Errorf("%s: %s", name, said)
			}
		}
	}

	// One that is smaller is within any bound, and git reads it.
	dir, store := emptyStore(t)
	packOf(t, dir, inPack{name: named(0), kind: plumbing.BlobObject, stated: 9000, stream: good.stream}, other)
	looseAs(t, dir, named(0), deflated(t, "blob 4000\x00", 4000))
	if err := store.HasEncodedObject(named(1)); err != nil {
		t.Fatal(err)
	}
	if size, err := store.EncodedObjectSize(named(0)); err != nil || size != 9000 {
		t.Errorf("of %d bytes, %v, want the 9000 its first copy says", size, err)
	}
	if o, err := store.EncodedObject(plumbing.BlobObject, named(0)); err != nil || o.Size() != 4000 {
		t.Errorf("one that is smaller than was said: %v, %v", o, err)
	}
}

// A base is held by its place, which is a place in one pack: each pack begins with an object
// at the same one.
func TestABaseAtTheSamePlaceOfAnotherPackIsAnother(t *testing.T) {
	dir, store := emptyStore(t)
	for i, letter := range []string{"a", "b"} {
		base := inPack{name: named(10 * i), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, strings.Repeat(letter, 200), 0)}
		packOf(t, dir, base, deltaAfter(t, named(10*i+1), base, delta(200, 200, copied(200)...)))
	}
	for i, letter := range []string{"a", "b"} {
		o, err := store.EncodedObject(plumbing.AnyObject, named(10*i+1))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := contentOf(o); err != nil || got != strings.Repeat(letter, 200) {
			t.Errorf("the object made from %q is %.20q, %v", letter, got, err)
		}
	}
}

// What an object is a delta of is in the same pack, and an object whose base is not there is
// lost as one that is not there itself.
func TestADeltaOfWhatIsNotThereIsLost(t *testing.T) {
	dir, store := emptyStore(t)
	packOf(t, dir, deltaOf(t, named(1), named(0), delta(200, 200, copied(200)...)))
	if _, err := store.EncodedObject(plumbing.AnyObject, named(1)); err != plumbing.ErrObjectNotFound { //nolint:errorlint // as go-git compares it
		t.Errorf("a delta of an object that is not there: %v", err)
	}
}

// Every object of a repository git packed is read as git reads it, whichever way a delta names
// its base, and so is every one in no pack.
func TestObjectsAreReadAsGitReadsThem(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q")
	var lines []string
	for i := range 60 {
		lines = append(lines, "a line of some length, the "+strconv.Itoa(i*i*i)+"th of them")
		writeFile(t, dir, "sub/log.txt", strings.Join(lines, "\n"))
		writeFile(t, dir, "n"+strconv.Itoa(i), strconv.Itoa(i))
		byGit(t, dir, "add", ".")
		byGit(t, dir, "commit", "-qm", "the version "+strconv.Itoa(i))
	}
	writeFile(t, dir, "empty", "")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "an empty file")
	byGit(t, dir, "tag", "-am", "a tag", "v1")
	all := strings.Fields(byGit(t, dir, "cat-file", "--batch-all-objects", "--batch-check=%(objectname) %(objecttype) %(objectsize)"))
	if len(all) < 3*200 {
		t.Fatalf("git names %d objects", len(all)/3)
	}
	compared := func(how string) {
		store := storageAt(context.Background(), gitFiles(hostFilesAt(filepath.Join(dir, ".git"))), nil, nil)
		defer func() { _ = store.Close() }()
		for i := 0; i < len(all); i += 3 {
			h, kind, size := plumbing.NewHash(all[i]), all[i+1], all[i+2]
			if err := store.HasEncodedObject(h); err != nil {
				t.Errorf("%s, %s %s is not there: %v", how, kind, h, err)
			}
			if n, err := store.EncodedObjectSize(h); err != nil || strconv.FormatInt(n, 10) != size {
				t.Errorf("%s, %s %s is %d bytes, %v, want %s", how, kind, h, n, err, size)
			}
			o, err := store.EncodedObject(plumbing.AnyObject, h)
			if err != nil {
				t.Errorf("%s, %s %s: %v", how, kind, h, err)
				continue
			}
			content, err := contentOf(o)
			if got := plumbing.ComputeHash(o.Type(), []byte(content)); err != nil || got != h || o.Type().String() != kind {
				t.Errorf("%s, %s %s is read as %s %s, %v", how, kind, h, o.Type(), got, err)
			}
		}
	}
	compared("in no pack")
	for _, byOffset := range []string{"true", "false"} {
		byGit(t, dir, "-c", "repack.useDeltaBaseOffset="+byOffset, "repack", "-qadf", "--depth=50", "--window=50")
		compared("packed, a base by its offset " + byOffset)
	}
}

// A file longer than any this holds is there, with its size, and has no content to give.
func TestAFileTooLargeToHoldSaysSo(t *testing.T) {
	dir, store := emptyStore(t)
	looseAs(t, dir, named(1), deflated(t, "blob "+strconv.Itoa(maxTreeBytes+1)+"\x00", 0))
	o, err := store.EncodedObject(plumbing.BlobObject, named(1))
	if err != nil || o.Size() != maxTreeBytes+1 || o.Hash() != named(1) {
		t.Fatalf("a file of a byte too many: %v, %v", o, err)
	}
	if _, err := contentOf(o); err == nil || !strings.Contains(err.Error(), "larger than the 64.0 MiB this reads of one") {
		t.Errorf("its content: %v", err)
	}
}

// A descriptor for each pack there is would be as many as whoever wrote them wanted.
func TestNoMorePacksAreKeptOpenThanAreAllowed(t *testing.T) {
	dir, store := emptyStore(t)
	for i := range keptPacks + 3 {
		packOf(t, dir, inPack{name: named(i), kind: plumbing.BlobObject, stated: 1, stream: deflated(t, string(rune('a'+i)), 0)})
	}
	for range 2 {
		for i := range keptPacks + 3 {
			if err := store.HasEncodedObject(named(i)); err != nil {
				t.Errorf("the object of pack %d: %v", i, err)
			}
			if size, err := store.EncodedObjectSize(named(i)); err != nil || size != 1 {
				t.Errorf("the object of pack %d is %d bytes, %v", i, size, err)
			}
		}
	}
	if open := len(store.objects.open); open != keptPacks {
		t.Errorf("%d packs are open, want %d", open, keptPacks)
	}
}
