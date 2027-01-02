package git

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// packedApart is a repository of three commits, the first two each in a pack of its own and
// the last in none, and the content of the file each of them adds.
func packedApart(t *testing.T) (dir string, blobs [3]plumbing.Hash) {
	t.Helper()
	dir, _ = testRepo(t)
	for i, name := range []string{"a.txt", "b.txt", "c.txt"} {
		// The second is longer than what is read of a pack at a time.
		content := name + "\n"
		if i == 1 {
			content = strings.Repeat("a line of "+name+"\n", 4<<10)
		}
		commitByGit(t, dir, name, content)
		blobs[i] = plumbing.NewHash(strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD:"+name)))
		if i < 2 {
			byGit(t, dir, "repack", "-q", "-d")
		}
	}
	if packs := packsIn(t, dir); len(packs) != 2 {
		t.Fatalf("the packs are %v, want two", packs)
	}
	return dir, blobs
}

// commitByGit has git commit a file, since the repository a test holds open is one that go-git
// has listed the packs of.
func commitByGit(t *testing.T, dir, name, content string) {
	t.Helper()
	writeFile(t, dir, name, content)
	byGit(t, dir, "add", name)
	byGit(t, dir, "commit", "-q", "-m", "adds "+name)
}

func packsIn(t *testing.T, dir string) []string {
	t.Helper()
	packs, err := filepath.Glob(filepath.Join(dir, ".git", packDir, "*.pack"))
	if err != nil {
		t.Fatal(err)
	}
	return packs
}

// repacked has git write what the repository at dir holds into one new pack, and delete the
// packs it had and the objects that were in none.
func repacked(t *testing.T, dir string) {
	t.Helper()
	before := packsIn(t, dir)
	byGit(t, dir, "repack", "-q", "-a", "-d")
	after := packsIn(t, dir)
	if len(after) != 1 {
		t.Fatalf("the packs are %v after a repack, want one", after)
	}
	for _, pack := range before {
		if pack == after[0] {
			t.Fatalf("the repack left %s in place", pack)
		}
	}
}

// contentOf is what the object o holds.
func contentOf(o plumbing.EncodedObject) (string, error) {
	r, err := o.Reader()
	if err != nil {
		return "", err
	}
	content, err := io.ReadAll(r)
	return string(content), errors.Join(err, r.Close())
}

// **git replaces the packs while they are read.** `git gc`, which git starts by itself after a
// fetch or a commit, writes what is there into a new pack and deletes the old ones, and go-git
// lists the packs once: what a call had not read by then was looked for in files that were
// gone, and the repository was said to have lost it.
func TestARepackWhileARepositoryIsReadLosesNothing(t *testing.T) {
	for surface, at := range map[string]func(t *testing.T, dir string) plugin.Request{
		"at a terminal": func(t *testing.T, dir string) plugin.Request { return req(t, dir, nil).WithSurface(plugin.SurfaceCLI) },
		"over MCP":      func(t *testing.T, dir string) plugin.Request { return withBounds(t, dir, dir, nil) },
		"from a worktree": func(t *testing.T, dir string) plugin.Request {
			other := filepath.Join(t.TempDir(), "other")
			byGit(t, dir, "worktree", "add", "-q", "--detach", other)
			return req(t, other, nil).WithSurface(plugin.SurfaceCLI)
		},
	} {
		for name, read := range map[string]func(store onDisk, h plumbing.Hash) error{
			"its content": func(store onDisk, h plumbing.Hash) error {
				o, err := store.EncodedObject(plumbing.BlobObject, h)
				if err != nil {
					return err
				}
				content, err := contentOf(o)
				if got := plumbing.ComputeHash(plumbing.BlobObject, []byte(content)); err == nil && got != h {
					return errors.New("another content was read")
				}
				return err
			},
			"its size": func(store onDisk, h plumbing.Hash) error {
				_, err := store.EncodedObjectSize(h)
				return err
			},
			"whether it is there": func(store onDisk, h plumbing.Hash) error { return store.HasEncodedObject(h) },
			"by the start of its name": func(store onDisk, h plumbing.Hash) error {
				hashes, err := store.HashesWithPrefix(h[:4])
				if err == nil && len(hashes) != 1 {
					return plumbing.ErrObjectNotFound
				}
				return err
			},
		} {
			t.Run(surface+", "+name, func(t *testing.T) {
				dir, blobs := packedApart(t)
				repo, done, verr := openRepo(context.Background(), at(t, dir))
				if verr != nil {
					t.Fatal(verr)
				}
				defer done()
				store, ok := storageOf(repo)
				if !ok {
					t.Fatal("the repository was not read from the disk")
				}
				// go-git lists the packs for the first object it is asked for that is in one.
				if err := store.HasEncodedObject(blobs[0]); err != nil {
					t.Fatal(err)
				}
				repacked(t, dir)
				for i, h := range blobs {
					if err := read(store, h); err != nil {
						t.Errorf("the content %d: %v", i, err)
					}
				}
			})
		}
	}
}

// An object is read as it is found, and its content is asked for after the pack it was in is
// gone, too.
func TestAnObjectFoundBeforeARepackIsReadAfterIt(t *testing.T) {
	dir, blobs := packedApart(t)
	repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
	if verr != nil {
		t.Fatal(verr)
	}
	defer done()
	var found []plumbing.EncodedObject
	for _, h := range blobs {
		o, err := repo.Storer.EncodedObject(plumbing.BlobObject, h)
		if err != nil {
			t.Fatal(err)
		}
		found = append(found, o)
	}
	repacked(t, dir)
	for i, o := range found {
		content, err := contentOf(o)
		if err != nil {
			t.Errorf("the content %d: %v", i, err)
		} else if got := plumbing.ComputeHash(plumbing.BlobObject, []byte(content)); got != blobs[i] {
			t.Errorf("the content %d was read as another", i)
		}
	}
}

// What the repository has lost is lost after a repack as before one.
func TestWhatIsLostIsLostAfterARepack(t *testing.T) {
	dir, blobs := packedApart(t)
	repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
	if verr != nil {
		t.Fatal(verr)
	}
	defer done()
	gone := plumbing.NewHash(strings.Repeat("1", 40))
	lost := func(when string) {
		t.Helper()
		// go-git compares this error and does not look into one.
		if _, err := repo.Storer.EncodedObject(plumbing.AnyObject, gone); err != plumbing.ErrObjectNotFound { //nolint:errorlint // as go-git does
			t.Errorf("%s a repack, EncodedObject = %v", when, err)
		}
		if _, err := repo.Storer.EncodedObjectSize(gone); err != plumbing.ErrObjectNotFound { //nolint:errorlint // as go-git does
			t.Errorf("%s a repack, EncodedObjectSize = %v", when, err)
		}
		if err := repo.Storer.HasEncodedObject(gone); err != plumbing.ErrObjectNotFound { //nolint:errorlint // as go-git does
			t.Errorf("%s a repack, HasEncodedObject = %v", when, err)
		}
		if _, err := repo.ResolveRevision(plumbing.Revision(gone.String()[:8])); !errors.Is(err, plumbing.ErrReferenceNotFound) {
			t.Errorf("%s a repack, ResolveRevision = %v", when, err)
		}
		if _, err := repo.Storer.EncodedObject(plumbing.TreeObject, blobs[0]); err != plumbing.ErrObjectNotFound { //nolint:errorlint // as go-git does
			t.Errorf("%s a repack, a file asked for as a directory = %v", when, err)
		}
	}
	lost("before")
	repacked(t, dir)
	lost("after")
}

// countedPacks is a git directory that counts how often its packs are listed, and calls then, if
// it has one, after each time.
type countedPacks struct {
	billy.Filesystem
	of   *int
	then func(n int)
}

func (l countedPacks) ReadDir(name string) ([]os.FileInfo, error) {
	infos, err := l.Filesystem.ReadDir(name)
	if filepath.ToSlash(filepath.Clean(name)) == packDir {
		*l.of++
		if l.then != nil {
			l.then(*l.of)
		}
	}
	return infos, err
}

func listingsOf(dir string, then func(n int)) (store onDisk, listed *int) {
	listed = new(int)
	return storageAt(context.Background(), countedPacks{gitFiles(hostFilesAt(filepath.Join(dir, ".git"))), listed, then}, nil, nil), listed
}

// changedAt makes at the time the packs of the repository at dir last changed.
func changedAt(t *testing.T, dir string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(filepath.Join(dir, ".git", packDir), at, at); err != nil {
		t.Fatal(err)
	}
}

// A partial clone lacks thousands of objects, and to list the packs is to read the index of
// each: it is done again where they have changed, and not for each object that is missing.
func TestThePacksAreListedAgainOnlyWhereTheyChanged(t *testing.T) {
	dir, blobs := packedApart(t)
	hourAgo := time.Now().Add(-time.Hour)
	changedAt(t, dir, hourAgo)
	store, listed := listingsOf(dir, nil)
	defer func() { _ = store.Close() }()
	missing := func() {
		t.Helper()
		for i := range 1000 {
			h := plumbing.ComputeHash(plumbing.BlobObject, []byte{byte(i), byte(i >> 8), 0xff})
			if _, err := store.EncodedObject(plumbing.AnyObject, h); !errors.Is(err, plumbing.ErrObjectNotFound) {
				t.Fatalf("an object that is not there: %v", err)
			}
		}
	}
	missing()
	if *listed != 1 {
		t.Errorf("the packs were listed %d times for a thousand objects that are missing, want once", *listed)
	}
	repacked(t, dir)
	changedAt(t, dir, hourAgo.Add(time.Minute))
	missing()
	if *listed != 2 {
		t.Errorf("the packs were listed %d times once they had changed, want once more", *listed)
	}
	if err := store.HasEncodedObject(blobs[2]); err != nil {
		t.Error(err)
	}
}

// What a commit has just written is in no pack, and a call that reads it alone need not read
// the index of each.
func TestAnObjectInNoPackIsReadWithoutThePacks(t *testing.T) {
	dir, blobs := packedApart(t)
	store, listed := listingsOf(dir, nil)
	defer func() { _ = store.Close() }()
	if err := store.HasEncodedObject(blobs[2]); err != nil {
		t.Error(err)
	}
	if o, err := store.EncodedObject(plumbing.BlobObject, blobs[2]); err != nil {
		t.Error(err)
	} else if content, err := contentOf(o); err != nil || content != "c.txt\n" {
		t.Errorf("the content is %q, %v", content, err)
	}
	if *listed != 0 {
		t.Errorf("the packs were listed %d times, want none", *listed)
	}
}

// Two changes that follow each other closely may leave the folder the same time, and the
// second is seen as well.
func TestPacksThatChangedTwiceInAMomentAreListedAgain(t *testing.T) {
	defer func(was time.Duration) { packTick = was }(packTick)
	packTick = time.Hour
	dir, blobs := packedApart(t)
	now := time.Now()
	changedAt(t, dir, now)
	store, _ := listingsOf(dir, nil)
	defer func() { _ = store.Close() }()
	if err := store.HasEncodedObject(blobs[0]); err != nil {
		t.Fatal(err)
	}
	repacked(t, dir)
	changedAt(t, dir, now)
	if err := store.HasEncodedObject(blobs[2]); err != nil {
		t.Error(err)
	}
}

// git deletes the old packs one after the other, so a listing made meanwhile names some that
// are gone when they are read.
func TestPacksThatGoAsTheyAreListedAreListedAgain(t *testing.T) {
	dir, blobs := packedApart(t)
	store, listed := listingsOf(dir, func(n int) {
		if n != 2 {
			return
		}
		commitByGit(t, dir, "d.txt", "d\n")
		repacked(t, dir)
	})
	defer func() { _ = store.Close() }()
	if err := store.HasEncodedObject(blobs[0]); err != nil {
		t.Fatal(err)
	}
	repacked(t, dir)
	if o, err := store.EncodedObject(plumbing.BlobObject, blobs[2]); err != nil {
		t.Error(err)
	} else if content, err := contentOf(o); err != nil || content != "c.txt\n" {
		t.Errorf("the content is %q, %v", content, err)
	}
	if *listed != 3 {
		t.Errorf("the packs were listed %d times, want 3", *listed)
	}
}

// Packs that can no longer be listed are said to be so of each object, and not that the
// repository has none.
func TestPacksThatCannotBeListedAgainAreNotLost(t *testing.T) {
	dir, blobs := packedApart(t)
	store, _ := listingsOf(dir, nil)
	defer func() { _ = store.Close() }()
	if err := store.HasEncodedObject(blobs[0]); err != nil {
		t.Fatal(err)
	}
	repacked(t, dir)
	large := filepath.Join(dir, ".git", packDir, "large.idx")
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, maxPackIndexBytes+1); err != nil {
		t.Fatal(err)
	}
	changedAt(t, dir, time.Now().Add(-time.Hour))
	for range 2 {
		if err := store.HasEncodedObject(blobs[2]); !errors.Is(err, errPackIndexes) {
			t.Errorf("with indexes that are too large: %v", err)
		}
	}
	if err := os.Remove(large); err != nil {
		t.Fatal(err)
	}
	if err := store.HasEncodedObject(blobs[2]); err != nil {
		t.Error(err)
	}
}
