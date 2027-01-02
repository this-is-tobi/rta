package git

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"strconv"
	"strings"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
	gogitbinary "github.com/go-git/go-git/v5/utils/binary"

	"github.com/this-is-tobi/rta/pkg/format"
)

// onDisk is the storage of a repository on this machine: go-git's, held to what one object
// and the index may take in memory.
//
// **What a repository takes on disk does not bound that.** An object is compressed, and a
// commit whose message is one letter over and over is a thousandth of its size; an index
// may give each path as what it adds to the one before (version 4), so that twenty thousand
// paths of a hundred thousand bytes are a megabyte and a half. go-git reads both whole, and
// a repository of a few megabytes took all the memory of the server that a call asked for
// its status.
type onDisk struct {
	*filesystem.Storage
	objects *objectFiles
	packs   *packsSeen
	// tree is the working tree, nil for a bare repository (worktreeOf).
	tree billy.Filesystem
}

// storageAt is the storage of the repository whose git directory is dot, and whose common
// directory is common: an untyped nil where it has none, which is how dotgit is told so, as
// tree, its working tree, is for a bare one. It is read for the call of ctx, and until that is
// over.
func storageAt(ctx context.Context, dot, common, tree billy.Filesystem) onDisk {
	fs := dotgit.NewRepositoryFilesystem(dot, common)
	// go-git's own storage reads no object here, and what it would hold them in stays empty.
	s := onDisk{filesystem.NewStorage(fs, cache.NewObjectLRUDefault()),
		&objectFiles{ctx: ctx, dot: dotgit.New(fs), held: cache.NewObjectLRUDefault()}, &packsSeen{}, tree}
	s.packs.look(s.Filesystem())
	return s
}

// storageOf is the storage of repo by its type, and whether it is on this machine rather
// than cloned in memory.
func storageOf(repo *git.Repository) (onDisk, bool) {
	s, ok := repo.Storer.(onDisk)
	return s, ok
}

const (
	// maxCommitBytes bounds one commit, and one tag, each read whole for any line of it. The
	// longest messages, a squashed branch's or a generated list of changes, are a tenth of it.
	maxCommitBytes = 4 << 20
	// maxTreeBytes bounds one directory: about a million and a half files in one.
	maxTreeBytes = 64 << 20
	// maxIndexNames bounds the paths of an index as they are read, however few bytes the
	// file gives them in, to what the file itself may be.
	maxIndexNames = maxIndexBytes
	// maxIndexPaths bounds the path of each directory that a path of the index goes
	// through, all of which a comparison of it keeps, taken for as long as the path itself.
	// The largest repositories in the open have a little over half of it.
	maxIndexPaths = 512 << 20
)

// EncodedObject is the object h, where it is not larger than this reads of its kind
// (objectFiles).
func (s onDisk) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	var o plumbing.EncodedObject
	if err := s.find(func() (err error) {
		o, err = s.objects.object(h)
		return err
	}); err != nil {
		return nil, err
	}
	if t != plumbing.AnyObject && o.Type() != t {
		return nil, plumbing.ErrObjectNotFound
	}
	return o, nil
}

// IterEncodedObjects refuses: nothing here goes through every object there is, and go-git's
// own reads each to the end of its stream.
func (s onDisk) IterEncodedObjects(plumbing.ObjectType) (storer.EncodedObjectIter, error) {
	return nil, errors.ErrUnsupported
}

// Reference is the ref name, or why there is none where its file holds no commit (refsOf).
//
// go-git looks for such a ref in packed-refs, which has it where it was before, or nowhere: a
// history that ends at an older commit, or one that has none yet.
func (s onDisk) Reference(name plumbing.ReferenceName) (*plumbing.Reference, error) {
	fs := s.Filesystem()
	if info, err := fs.Stat(name.String()); err == nil && !info.IsDir() && holdsNoCommit(fs, name.String(), info) {
		return nil, refOfNothing(name)
	}
	ref, err := s.Storage.Reference(name)
	if err == nil && ref.Type() == plumbing.HashReference && ref.Hash().IsZero() {
		return nil, refOfNothing(name)
	}
	return ref, err
}

// Index is the index as go-git reads it, a sparse one in full (inFull), where its paths take
// no more than this reads.
func (s onDisk) Index() (_ *index.Index, err error) {
	idx := &index.Index{Version: 2}
	fs := s.Filesystem()
	f, err := fs.Open("index")
	if errors.Is(err, iofs.ErrNotExist) {
		return idx, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if info, err := fs.Stat("index"); err == nil {
		idx.ModTime = info.ModTime()
	}
	// Which opens with DIRC and its version. One cut short before that is go-git's to say.
	head := make([]byte, 8)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	content := io.MultiReader(bytes.NewReader(head[:n]), f)
	if binary.BigEndian.Uint32(head[4:]) == 4 {
		// Read whole, so that what is measured is what is then decoded.
		all, err := io.ReadAll(content)
		if err != nil {
			return nil, err
		}
		if err := namesInBounds(all); err != nil {
			return nil, err
		}
		content = bytes.NewReader(all)
	}
	// The one the decoder reads through, so that what it leaves is still to be read.
	left := bufio.NewReader(content)
	err = index.NewDecoder(left).Decode(idx)
	switch {
	case errors.Is(err, index.ErrInvalidChecksum) && hasNoChecksum(f):
		// The checksum is the last of the file, so all that comes before it was read.
	case errors.Is(err, index.ErrUnknownExtension):
		// As are all the entries, which come before what it does not know.
		if err := sparseAlone(f, left); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	}
	if idx.Entries, err = s.inFull(idx.Entries); err != nil {
		return nil, err
	}
	paths := 0
	for _, e := range idx.Entries {
		if noFileOf(e.Name) {
			return nil, fmt.Errorf("the index has a path that git keeps no file by: %s", strconv.Quote(e.Name))
		}
		// As a comparison is given it, which may be longer.
		given := standInPath(e.Name)
		if paths += len(given) * (strings.Count(given, "/") + 1); paths > maxIndexPaths {
			return nil, errors.New("the index names more directories, or longer paths, than this reads")
		}
	}
	return idx, nil
}

// errIndexNotWhole is why an index is not read that git marks as one that cannot be read
// without its other half (link).
var errIndexNotWhole = errors.New("its index is a split one, which this reader does not read")

// indexWayOut is what can be done about one.
const indexWayOut = "`git update-index --no-split-index` writes it whole; git.log and git.branches answer here either way"

// hasNoChecksum reports whether the index in f ends in zeros where its checksum goes, which
// is how git writes one that index.skipHash, or feature.manyFiles, has it write without. git
// reads one so as it is, and go-git takes the zeros for a checksum that is wrong.
func hasNoChecksum(f io.ReadSeeker) bool {
	var end plumbing.Hash
	if _, err := f.Seek(-int64(len(end)), io.SeekEnd); err != nil {
		return false
	}
	_, err := io.ReadFull(f, end[:])
	return err == nil && end.IsZero()
}

// namesInBounds is an error for a version 4 index whose paths are longer in all than
// maxIndexNames. One that is not as git writes it is left for go-git to say, which stops
// at the same byte of it.
func namesInBounds(content []byte) error {
	if len(content) < 12 {
		return nil
	}
	left, content := binary.BigEndian.Uint32(content[8:12]), content[12:]
	length, all := int64(0), int64(0)
	for ; left > 0; left-- {
		// What git keeps of the file beside its path, the flags last, and two bytes more
		// where they say so.
		const fixed, extended = 62, 1 << 14
		if len(content) < fixed+2 {
			return nil
		}
		flags := binary.BigEndian.Uint16(content[fixed-2 : fixed])
		content = content[fixed:]
		if flags&extended != 0 {
			content = content[2:]
		}
		// How much of the path before it goes, then what comes after the rest of it.
		r := bytes.NewReader(content)
		gone, err := gogitbinary.ReadVariableWidthInt(r)
		if err != nil || gone < 0 || gone > length {
			return nil //nolint:nilerr // go-git's to say
		}
		content = content[len(content)-r.Len():]
		end := bytes.IndexByte(content, 0)
		if end < 0 {
			return nil
		}
		content = content[end+1:]
		length += int64(end) - gone
		if all += length; all > maxIndexNames {
			return fmt.Errorf("the paths of the index are longer than the %s this reads of them in all", format.Bytes(int64(maxIndexNames)))
		}
	}
	return nil
}
