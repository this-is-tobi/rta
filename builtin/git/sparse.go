package git

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"slices"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/hash"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/this-is-tobi/rta/pkg/view"
)

// inFull is entries with each directory a sparse index holds in place of the files in it
// (`git sparse-checkout set --sparse-index`) replaced by them, marked as left out of the
// working tree, which is how git reads one for whatever asks for the files.
//
// **Held to what a comparison reads of a commit** (maxTreeEntries): one entry names a tree,
// and a tree of a few kilobytes describes millions of files.
func (s onDisk) inFull(entries []*index.Entry) ([]*index.Entry, error) {
	if !slices.ContainsFunc(entries, func(e *index.Entry) bool { return e.Mode == filemode.Dir }) {
		return entries, nil
	}
	full, seen := make([]*index.Entry, 0, len(entries)), 0
	var add func(dir string, h plumbing.Hash) error
	add = func(dir string, h plumbing.Hash) error {
		t, err := object.GetTree(s, h)
		if err != nil {
			return lostAs(err, "what the index has in "+dir, h)
		}
		for _, e := range t.Entries {
			name := dir + e.Name
			if seen += weighs(len(name)); seen > maxTreeEntries {
				return view.Errorf(treeTooLarge, "reading status: the directories in its sparse index have %s", errTreeEntries).
					WithHint(treeTooLargeWayOut())
			}
			if e.Mode == filemode.Dir {
				if err := add(name+"/", e.Hash); err != nil {
					return err
				}
				continue
			}
			full = append(full, &index.Entry{Name: name, Mode: e.Mode, Hash: e.Hash, SkipWorktree: true})
		}
		return nil
	}
	for _, e := range entries {
		if e.Mode != filemode.Dir {
			full = append(full, e)
			continue
		}
		if err := add(e.Name, e.Hash); err != nil {
			return nil, err
		}
	}
	return full, nil
}

// sparseAlone is nil where the index in f is one go-git read every entry of and stopped at
// the mark of a sparse one (sdir), left being what it has not read. The other mark that a
// reader may not pass over says that part of the entries is in another file (link).
//
// And the checksum is looked at here, since go-git comes to it after what it stopped at.
func sparseAlone(f billy.File, left io.Reader) error {
	rest, err := io.ReadAll(left)
	if err != nil {
		return err
	}
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	// go-git read the name and the length of the one it stopped at.
	const named = 8
	marks := make([]byte, named+len(rest))
	if _, err := f.ReadAt(marks, size-int64(len(marks))); err != nil {
		return err
	}
	var sum plumbing.Hash
	for len(marks) >= named+len(sum) {
		name, length := marks[:4], int64(binary.BigEndian.Uint32(marks[4:named]))
		if required := name[0] < 'A' || name[0] > 'Z'; required && string(name) != "sdir" {
			return errIndexNotWhole
		}
		if marks = marks[named:]; length > int64(len(marks)-len(sum)) {
			return index.ErrMalformedIndexFile
		}
		marks = marks[length:]
	}
	h := hash.New(hash.CryptoType)
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, size-int64(len(sum)))); err != nil {
		return err
	}
	if !bytes.Equal(h.Sum(nil), marks) && !hasNoChecksum(f) {
		return index.ErrInvalidChecksum
	}
	return nil
}

// treeTooLargeWayOut is the hint of a treeTooLarge.
func treeTooLargeWayOut() string {
	return fmt.Sprintf("it compares %d files and directories, and one held many times over counts each time; "+
		"git.log and git.branches answer here either way", maxTreeEntries)
}
