package git

import (
	"bufio"
	"encoding/binary"
	"io"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/storage/filesystem"
	gitbinary "github.com/go-git/go-git/v5/utils/binary"
)

// leaveOutMarked takes out of status what the working tree holds of each path
// git was told not to look at there, with `git update-index --assume-unchanged`
// or --skip-worktree, which a sparse checkout does for every file it leaves
// out. What is staged of one is still listed. unread are the files the status
// left not compared, and lose the same paths.
//
// **go-git keeps the second mark and drops the first.** A file marked
// assume-unchanged, how a person keeps a local edit of a tracked file to
// themselves, was listed as modified or deleted where git lists nothing, and
// git.diff showed the edit.
//
// A file in place that a sparse checkout should have left out is compared after
// all, as git takes the mark off one it finds.
func leaveOutMarked(store *filesystem.Storage, idx *index.Index, status git.Status, unread map[string]readThrough,
	configs []scopedConfig,
) {
	changed := false
	for _, fs := range status {
		changed = changed || changedOnDisk(fs)
	}
	if !changed {
		return
	}
	assumed, sparse := assumedUnchanged(store, idx), sparseCheckout(configs)
	for _, e := range idx.Entries {
		if e.Stage != 0 || !e.SkipWorktree && !assumed[e.Name] {
			continue
		}
		fs := status[e.Name]
		if fs == nil || !changedOnDisk(fs) || sparse && !assumed[e.Name] && fs.Worktree != git.Deleted {
			continue
		}
		unmodified(status, e.Name)
		delete(unread, e.Name)
	}
}

// changedOnDisk reports whether fs says that a tracked file is not on disk as
// the index has it.
func changedOnDisk(fs *git.FileStatus) bool {
	return fs.Worktree != git.Unmodified && fs.Worktree != git.Untracked
}

// sparseCheckout reports whether git keeps part of the working tree out of it:
// core.sparseCheckout, as the last of configs that sets it has it, unless
// sparse.expectFilesOutsideOfPatterns says that files outside of it are meant.
func sparseCheckout(configs []scopedConfig) bool {
	sparse, expected := false, false
	for _, f := range configs {
		if core := f.config.Raw.Section("core"); core.HasOption("sparseCheckout") {
			sparse = gitBool(core.Option("sparseCheckout"))
		}
		if s := f.config.Raw.Section("sparse"); s.HasOption("expectFilesOutsideOfPatterns") {
			expected = gitBool(s.Option("expectFilesOutsideOfPatterns"))
		}
	}
	return sparse && !expected
}

// The parts of an index entry on disk, as git's index-format documentation
// lays them out: what comes before its mode and its flags, the flag that says that
// it is assumed unchanged, the one that says that two more bytes of flags follow, and
// how long its name is, or that it is at least that long.
const (
	indexHeader     = 12
	entryMode       = 24
	entryFlags      = 60
	entryFixed      = 62
	entryAssumed    = 0x8000
	entryMoreFlags  = 0x4000
	entryNameLength = 0x0fff
)

// assumedUnchanged is the paths idx marks assume-unchanged, read from the
// index file itself, whose entries are gone through beside the ones go-git
// decoded: its decoder reads the flags the mark is one of and does not hand it
// on. A directory a sparse one holds is gone through as the files it was replaced
// by (inFull). An index that no longer names the files the decoded one does, or that
// ends early, gives none, and what is marked in it is listed.
func assumedUnchanged(store *filesystem.Storage, idx *index.Index) map[string]bool {
	f, err := store.Filesystem().Open("index")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReaderSize(f, 1<<16)
	if _, err := r.Discard(indexHeader); err != nil {
		return nil
	}
	assumed := map[string]bool{}
	var fixed [entryFixed]byte
	before := ""
	for entries := idx.Entries; len(entries) > 0; {
		if _, err := io.ReadFull(r, fixed[:]); err != nil {
			return nil
		}
		flags, size := binary.BigEndian.Uint16(fixed[entryFlags:]), entryFixed
		if flags&entryMoreFlags != 0 {
			size += 2
			if _, err := r.Discard(2); err != nil {
				return nil
			}
		}
		length := int(flags & entryNameLength)
		if length == entryNameLength {
			length = len(entries[0].Name)
		}
		name, ok := entryName(r, length, before, size, idx.Version)
		if !ok {
			return nil
		}
		before = name
		if binary.BigEndian.Uint32(fixed[entryMode:]) == uint32(filemode.Dir) {
			for len(entries) > 0 && strings.HasPrefix(entries[0].Name, name) {
				entries = entries[1:]
			}
			continue
		}
		if name != entries[0].Name {
			return nil
		}
		entries = entries[1:]
		if flags&entryAssumed != 0 {
			assumed[name] = true
		}
	}
	return assumed
}

// entryName reads the name that ends an entry whose size bytes were read, and
// which is length bytes long, or in a version 4 index what it does not share with
// the name before it.
func entryName(r *bufio.Reader, length int, before string, size int, version uint32) (name string, ok bool) {
	if version != 4 {
		// Followed by one to eight NULs, up to a multiple of eight.
		held := make([]byte, (size+length+8)&^7-size)
		_, err := io.ReadFull(r, held)
		return string(held[:length]), err == nil
	}
	dropped, err := gitbinary.ReadVariableWidthInt(r)
	if err != nil || dropped < 0 || dropped > int64(len(before)) {
		return "", false
	}
	held, err := r.ReadSlice(0)
	if err != nil {
		return "", false
	}
	return before[:len(before)-int(dropped)] + string(held[:len(held)-1]), true
}

// unmarkedIndex is a repository's storage whose index marks no entry as one to
// skip, for go-git's status to read.
//
// **It skips a marked entry by its place in the walk, and loses the place.**
// go-git passes over the entry when the file beside it has another name, and
// then meets the file itself with nothing to compare it to: a marked file with
// an untracked one sorted before it was listed as untracked, and git.diff showed
// it whole, and one sorted after a file staged for deletion was listed as
// deleted too. Compared as any other, it is left out afterwards
// (leaveOutMarked).
//
// And each path is in it as go-git is given it (standIn).
type unmarkedIndex struct{ noSubmodules }

func (s unmarkedIndex) Index() (*index.Index, error) {
	idx, err := s.noSubmodules.Index()
	if err != nil {
		return nil, err
	}
	for _, e := range idx.Entries {
		e.SkipWorktree, e.Name = false, standInPath(e.Name)
	}
	return idx, nil
}
