package git

import (
	"errors"
	"io"
	iofs "io/fs"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
)

// packsSeen is the folder of a repository's packs as it was when go-git last listed it, by
// which a change of it since is told.
type packsSeen struct {
	at time.Time
	// fresh is that it had changed so shortly before that a change since may have left it
	// the same time.
	fresh bool
}

// packTick is longer than two changes of a folder may follow each other and leave it the same
// time, which a kernel takes from a clock that it moves on some hundred times a second. A
// variable so a test can raise it.
var packTick = 100 * time.Millisecond

// packListings bounds how often the packs are listed again for one object, which somebody who
// goes on changing them would have go on.
const packListings = 3

// look notes the folder of the packs of fs as it is, before go-git lists it.
func (p *packsSeen) look(fs billy.Filesystem) {
	*p = packsSeen{}
	if info, err := fs.Stat(packDir); err == nil {
		p.at = info.ModTime()
		age := time.Since(p.at)
		p.fresh = age >= 0 && age < packTick
	}
}

// changed reports whether the packs of fs may be others than those go-git listed, and notes
// them as they are now.
func (p *packsSeen) changed(fs billy.Filesystem) bool {
	was := *p
	p.look(fs)
	return was.fresh || !p.at.Equal(was.at)
}

// notFound reports whether err is that an object, or the pack it was to be in, is not there.
func notFound(err error) bool {
	return errors.Is(err, plumbing.ErrObjectNotFound) || errors.Is(err, dotgit.ErrPackfileNotFound) || errors.Is(err, iofs.ErrNotExist)
}

// find is what get answers, asked again with the packs listed anew where what it is after was
// not found and they have changed since they were listed.
//
// **go-git lists the packs once, and git replaces them.** `git gc`, `git repack -d` and the
// maintenance git starts by itself write what is there into a new pack, and then delete the old
// ones and the objects that were in none. A call that was reading meanwhile looked for the rest
// in files that were gone, and failed, or said that the repository had lost it. git lists the
// packs again before it says that an object is missing.
//
// Only where they have changed: a partial clone lacks thousands of objects on purpose, and a
// listing reads the index of every pack. And more than once, since git deletes the old packs
// one after the other: a listing made meanwhile names some that are gone when they are read.
func (s onDisk) find(get func() error) error {
	err := get()
	for range packListings {
		if !notFound(err) || !s.packs.changed(s.Filesystem()) {
			break
		}
		s.Reindex()
		if err = get(); err != nil && !notFound(err) {
			// Where that is why the packs cannot be listed, go-git says it once, and of every
			// object after it that it is not there (packsReadable).
			s.packs.fresh = true
		}
	}
	return err
}

func (s onDisk) EncodedObjectSize(h plumbing.Hash) (size int64, err error) {
	err = s.find(func() (err error) {
		size, err = s.Storage.EncodedObjectSize(h)
		return err
	})
	return size, err
}

func (s onDisk) HasEncodedObject(h plumbing.Hash) error {
	return s.find(func() error { return s.Storage.HasEncodedObject(h) })
}

// HashesWithPrefix is what go-git takes the short name of a commit through.
func (s onDisk) HashesWithPrefix(prefix []byte) (hashes []plumbing.Hash, err error) {
	err = s.find(func() (err error) {
		hashes, err = s.Storage.HashesWithPrefix(prefix)
		if err == nil && len(hashes) == 0 {
			return plumbing.ErrObjectNotFound
		}
		return err
	})
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, nil
	}
	return hashes, err
}

// unreadObject is an object of store whose content go-git has not read yet. It keeps the name
// of the file a longer one is in, and opens that when the content is asked for, by when git may
// have put the object in another.
type unreadObject struct {
	plumbing.EncodedObject
	store onDisk
}

func (o unreadObject) Reader() (r io.ReadCloser, err error) {
	from := o.EncodedObject
	err = o.store.find(func() (err error) {
		if from == nil {
			if from, err = o.store.Storage.EncodedObject(o.Type(), o.Hash()); err != nil {
				return err
			}
		}
		r, err = from.Reader()
		from = nil
		return err
	})
	return r, err
}
