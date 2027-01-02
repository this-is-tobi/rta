package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/this-is-tobi/rta/pkg/view"
)

// describes is a repository of two commits, the second of which renames f to g and adds a/,
// put together by a from the trees and the file it is given.
func describes(t *testing.T, a func(tree func(...object.TreeEntry) plumbing.Hash, file plumbing.Hash) plumbing.Hash) string {
	t.Helper()
	return holds(t, func(tree func(...object.TreeEntry) plumbing.Hash, file plumbing.Hash) []object.TreeEntry {
		return []object.TreeEntry{{Name: "a", Mode: filemode.Dir, Hash: a(tree, file)}}
	})
}

// holds is describes for what the second commit holds ahead of g, whatever it is.
func holds(t *testing.T, top func(tree func(...object.TreeEntry) plumbing.Hash, file plumbing.Hash) []object.TreeEntry) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q")
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(encode func(plumbing.EncodedObject) error) plumbing.Hash {
		t.Helper()
		o := &plumbing.MemoryObject{}
		if err := encode(o); err != nil {
			t.Fatal(err)
		}
		h, err := repo.Storer.SetEncodedObject(o)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	tree := func(entries ...object.TreeEntry) plumbing.Hash {
		return put((&object.Tree{Entries: entries}).Encode)
	}
	commit := func(root plumbing.Hash, parents ...plumbing.Hash) plumbing.Hash {
		return put((&object.Commit{Author: *signature(), Committer: *signature(), Message: "c",
			TreeHash: root, ParentHashes: parents}).Encode)
	}
	line := filepath.Join(t.TempDir(), "line")
	if err := os.WriteFile(line, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	one := plumbing.NewHash(strings.TrimSpace(byGit(t, dir, "hash-object", "-w", line)))
	first := commit(tree(object.TreeEntry{Name: "f", Mode: filemode.Regular, Hash: one}))
	second := commit(tree(append(top(tree, one), object.TreeEntry{Name: "g", Mode: filemode.Regular, Hash: one})...), first)
	byGit(t, dir, "update-ref", "HEAD", second.String())
	return dir
}

// repeated is a/ of n times one directory of n times one file, whose names end in name:
// three small objects, and n by n files.
func repeated(t *testing.T, n int, name string) string {
	return describes(t, func(tree func(...object.TreeEntry) plumbing.Hash, file plumbing.Hash) plumbing.Hash {
		times := func(mode filemode.FileMode, h plumbing.Hash) plumbing.Hash {
			entries := make([]object.TreeEntry, n)
			for i := range entries {
				entries[i] = object.TreeEntry{Name: fmt.Sprintf("x%06d%s", i, name), Mode: mode, Hash: h}
			}
			return tree(entries...)
		}
		return times(filemode.Dir, times(filemode.Regular, file))
	})
}

// beside is n files in no directory.
func beside(t *testing.T, n int) string {
	return holds(t, func(_ func(...object.TreeEntry) plumbing.Hash, file plumbing.Hash) []object.TreeEntry {
		entries := make([]object.TreeEntry, n)
		for i := range entries {
			entries[i] = object.TreeEntry{Name: fmt.Sprintf("a%06d", i), Mode: filemode.Regular, Hash: file}
		}
		return entries
	})
}

// deep is a/ of n directories, each with a file in it and the next one.
func deep(t *testing.T, n int) string {
	return describes(t, func(tree func(...object.TreeEntry) plumbing.Hash, file plumbing.Hash) plumbing.Hash {
		h := tree(object.TreeEntry{Name: "f", Mode: filemode.Regular, Hash: file})
		for range n {
			h = tree(object.TreeEntry{Name: "d", Mode: filemode.Dir, Hash: h}, object.TreeEntry{Name: "f", Mode: filemode.Regular, Hash: file})
		}
		return h
	})
}

// A directory is one object however often a commit holds it, and a few kilobytes describe
// more files than there is memory for a change of each, or paths as long in all.
func TestACommitOfMoreFilesThanAnyRealOneIsNotCompared(t *testing.T) {
	was := maxTreeEntries
	t.Cleanup(func() { maxTreeEntries = was })
	maxTreeEntries = 200
	const blame = "blame"
	all := []string{"status", "diff", "diff of a commit", "overview", blame}
	for name, c := range map[string]struct {
		dir     string
		refused []string
	}{
		"few files":        {repeated(t, 10, ""), nil},
		"many files":       {repeated(t, 20, ""), all},
		"long names":       {repeated(t, 10, strings.Repeat("n", 500)), all},
		"few at the top":   {beside(t, 190), nil},
		"many at the top":  {beside(t, 210), all},
		"few directories":  {deep(t, 20), nil},
		"many directories": {deep(t, 80), all[:4]},
	} {
		// What each says of the same commit, and whether that is a refusal.
		for read, does := range map[string]func() (bool, error){
			"status": func() (bool, error) { return describesTooMuch(runStatus(context.Background(), req(t, c.dir, nil))) },
			"diff":   func() (bool, error) { return describesTooMuch(runDiff(context.Background(), req(t, c.dir, nil))) },
			"diff of a commit": func() (bool, error) {
				return describesTooMuch(runDiff(context.Background(), req(t, c.dir, map[string]any{"commit": "HEAD"})))
			},
			"overview": func() (bool, error) {
				v, err := runOverview(context.Background(), req(t, c.dir, nil))
				return strings.Contains(fmt.Sprintf("%+v", v), errTreeEntries.Error()), err
			},
			// A blame says that the line may be older, as it does past its time.
			blame: func() (bool, error) {
				v, err := runBlame(context.Background(), req(t, c.dir, map[string]any{"file": filepath.Join(c.dir, "g")}))
				if err != nil {
					return false, err
				}
				return strings.HasPrefix(hashesOf(v.(view.Table))[0], "^"), nil
			},
		} {
			if refused, err := does(); err != nil || refused != slices.Contains(c.refused, read) {
				t.Errorf("the %s of a commit of %s is refused: %v, %v; want %v", read, name, refused, err, !refused)
			}
		}
	}
}

// describesTooMuch is whether an answer is the refusal of a commit that describes too much, and
// what else went wrong.
func describesTooMuch(_ view.View, err error) (bool, error) {
	var verr *view.Error
	if errors.As(err, &verr) && verr.Code == treeTooLarge {
		return true, nil
	}
	return false, err
}
