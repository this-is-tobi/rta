package git

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the checksum an index ends with
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// commitOf is a commit of dir's own tree whose object is size bytes, HEAD from then on.
func commitOf(t *testing.T, dir string, size int) {
	t.Helper()
	head := "tree " + strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD^{tree}")) +
		"\nauthor t <t@example.com> 1700000000 +0000\ncommitter t <t@example.com> 1700000000 +0000\n\nlong\n\n"
	file := filepath.Join(t.TempDir(), "commit")
	if err := os.WriteFile(file, []byte(head+strings.Repeat("m", size-len(head))), 0o600); err != nil {
		t.Fatal(err)
	}
	byGit(t, dir, "update-ref", "HEAD", strings.TrimSpace(byGit(t, dir, "hash-object", "-t", "commit", "-w", file)))
}

// A commit is read whole for its summary line, and one that is a few kilobytes on disk
// took gigabytes of memory to read.
func TestACommitLargerThanAnyRealOneIsNotRead(t *testing.T) {
	for _, packed := range []bool{false, true} {
		for size, refused := range map[int]bool{maxCommitBytes: false, maxCommitBytes + 1: true} {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q")
			writeFile(t, dir, "f", "one\n")
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-qm", "one")
			commitOf(t, dir, size)
			if packed {
				byGit(t, dir, "repack", "-qad")
			}
			for name, read := range map[string]plugin.Handler{"log": runLog, "status": runStatus, "blame": runBlame} {
				r := req(t, dir, nil)
				if name == "blame" {
					r = req(t, dir, map[string]any{"file": filepath.Join(dir, "f")})
				}
				_, err := read(context.Background(), r)
				if said := err != nil && strings.Contains(err.Error(), "larger than the 4.0 MiB this reads of one"); said != refused || err != nil && !said {
					t.Errorf("the %s of a commit of %d bytes, packed %v: %v; want it refused: %v", name, size, packed, err, refused)
				}
			}
		}
	}
}

// A directory has a limit of its own, and a file none: it is for whoever reads it to bound.
// What is past a limit is refused before it is read, where it is on disk by itself too.
func TestADirectoryLargerThanAnyRealOneIsNotRead(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q")
	repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
	if verr != nil {
		t.Fatal(verr)
	}
	defer done()
	entry := func(size int) []byte {
		return []byte("100644 " + strings.Repeat("n", size-28) + "\x00" + strings.Repeat("\x01", 20))
	}
	for name, c := range map[string]struct {
		kind    plumbing.ObjectType
		content []byte
		refused bool
	}{
		"a directory":        {plumbing.TreeObject, entry(maxTreeBytes), false},
		"a larger one":       {plumbing.TreeObject, entry(maxTreeBytes + 1), true},
		"a file as large":    {plumbing.BlobObject, entry(maxTreeBytes + 1), false},
		"a tag":              {plumbing.TagObject, entry(maxCommitBytes), false},
		"a tag that is long": {plumbing.TagObject, entry(maxCommitBytes + 1), true},
	} {
		file := filepath.Join(t.TempDir(), "object")
		if err := os.WriteFile(file, c.content, 0o600); err != nil {
			t.Fatal(err)
		}
		// By git, which the race detector does not slow, and literally: git checks what a
		// directory or a tag says, and these say nothing.
		h := plumbing.NewHash(strings.TrimSpace(byGit(t, dir, "hash-object", "-t", c.kind.String(), "--literally", "-w", file)))
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := repo.Storer.EncodedObject(plumbing.AnyObject, h)
		runtime.ReadMemStats(&after)
		if refused := err != nil && strings.Contains(err.Error(), "larger than"); refused != c.refused || err != nil && !refused {
			t.Errorf("%s of %d bytes: %v; want it refused: %v", name, len(c.content), err, c.refused)
		}
		if read := after.TotalAlloc - before.TotalAlloc; len(c.content) > maxTreeBytes && read > 1<<20 {
			t.Errorf("%s of %d bytes: %d bytes of memory were asked for before it was read", name, len(c.content), read)
		}
	}
}

// indexOf is an index of version, as git writes one: an entry for path, marked as more than
// the first flags say where extended, then n more that differ from it in their last eight
// characters alone.
func indexOf(version uint32, extended bool, path string, n int) []byte {
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.BigEndian, v) }
	b.WriteString("DIRC")
	put(version)
	put(uint32(n + 1))
	for i := range n + 1 {
		b.Write(make([]byte, 24))
		put(uint32(0o100644))
		b.Write(make([]byte, 12))
		b.Write(bytes.Repeat([]byte{1}, 20))
		size := 62
		if extended {
			put(uint16(0x4fff))
			put(uint16(1 << 13))
			size += 2
		} else {
			put(uint16(0x0fff))
		}
		last := []byte{'0', '0', '0', '0', '0', '0', '0', '0'}
		for at, rest := len(last)-1, i; rest > 0; at, rest = at-1, rest/10 {
			last[at] += byte(rest % 10)
		}
		switch {
		case version == 4 && i > 0:
			b.WriteByte(byte(len(last)))
			b.Write(last)
			b.WriteByte(0)
		case version == 4:
			b.WriteByte(0)
			b.WriteString(path + string(last))
			b.WriteByte(0)
		default:
			b.WriteString(path + string(last))
			b.Write(make([]byte, 8-(size+len(path)+len(last))%8))
		}
	}
	sum := sha1.Sum(b.Bytes()) //nolint:gosec // as above
	b.Write(sum[:])
	return b.Bytes()
}

// A few kilobytes of an index name more, and deeper, paths than there is memory for.
func TestAnIndexOfLongerPathsThanAnyRealOneIsNotRead(t *testing.T) {
	// What is held to a bound here is the size. The race detector takes seconds over the
	// ones that are read.
	lowerStatusTime(t, time.Minute)
	const long, deep = "the paths of the index are longer than", "the index names more directories"
	name := strings.Repeat("b", 100<<10) + "/"
	dir := t.TempDir()
	byGit(t, dir, "init", "-q")
	writeFile(t, dir, "f", "one\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	for what, c := range map[string]struct {
		index   []byte
		refused string
	}{
		"few long paths":           {indexOf(4, false, name, 10), ""},
		"many short ones":          {indexOf(4, false, "", 6000), ""},
		"many":                     {indexOf(4, false, name, 1400), long},
		"many, their flags longer": {indexOf(4, true, name, 1400), long},
		"a deep path":              {indexOf(4, false, strings.Repeat("a/", 2000), 1), ""},
		"a deeper one":             {indexOf(4, false, strings.Repeat("a/", 20000), 1), deep},
		// Each name of it is longer as a comparison is given it (standIn).
		"names that are not safe": {indexOf(2, false, strings.Repeat(`\/`, 8000), 0), deep},
		"in an older version":     {indexOf(2, false, strings.Repeat("a/", 20000), 1), deep},
	} {
		if err := os.WriteFile(filepath.Join(dir, ".git", "index"), c.index, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := runStatus(context.Background(), req(t, dir, nil))
		if refused := err != nil && c.refused != "" && strings.Contains(err.Error(), c.refused); refused != (c.refused != "") || err != nil && !refused {
			t.Errorf("%s: %v; want %q", what, err, c.refused)
		}
		v, err := runOverview(context.Background(), req(t, dir, nil))
		if err != nil || c.refused != "" && !strings.Contains(textOf(v), c.refused) {
			t.Errorf("%s: the overview is %v, %v, and should say %q of the working tree alone", what, v, err, c.refused)
		}
	}
}

// An index is otherwise read as go-git reads it, in each version git writes.
func TestAnIndexIsReadAsGoGitReadsIt(t *testing.T) {
	for _, version := range []string{"2", "3", "4"} {
		dir := t.TempDir()
		byGit(t, dir, "init", "-q")
		for _, name := range []string{"a.txt", "sub/deep/b.txt", "sub/deep/c.txt", "sub/d.txt", "z"} {
			writeFile(t, dir, name, name+"\n")
		}
		byGit(t, dir, "add", ".")
		byGit(t, dir, "commit", "-qm", "one")
		writeFile(t, dir, "sub/new.txt", "new\n")
		byGit(t, dir, "add", "-N", "sub/new.txt")
		byGit(t, dir, "update-index", "--skip-worktree", "sub/d.txt")
		byGit(t, dir, "update-index", "--index-version", version)
		repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
		if verr != nil {
			t.Fatal(verr)
		}
		defer done()
		store, _ := storageOf(repo)
		want, err := store.Storage.Index()
		if err != nil {
			t.Fatal(err)
		}
		got, err := repo.Storer.Index()
		if err != nil || len(got.Entries) != 6 || !reflect.DeepEqual(got, want) {
			t.Errorf("version %s: %v, %v\nwant %v", version, got, err, want)
		}
		if err := os.Remove(filepath.Join(dir, ".git", "index")); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.Storer.Index(); err != nil || len(got.Entries) != 0 {
			t.Errorf("version %s, no index: %v, %v", version, got, err)
		}
	}
}

// textOf is all that a view says.
func textOf(v view.View) string {
	var b strings.Builder
	if kv, ok := v.(view.KeyValue); ok {
		for _, p := range kv.Pairs {
			b.WriteString(p.Key + ": " + p.Value + "\n")
		}
	}
	return b.String()
}
