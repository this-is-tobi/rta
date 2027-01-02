package git

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/format/idxfile"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
	gogitsync "github.com/go-git/go-git/v5/utils/sync"

	"github.com/this-is-tobi/rta/pkg/format"
)

// objectFiles reads the objects of a git directory, each to the size its header states and
// no further.
//
// **go-git reads one to the end of its stream.** An object in no pack is copied whole, and of
// one in a pack the length is dropped before the content is asked for, though its scanner
// would hold the content to it: the bounds here are on the size a header states, and hold
// nothing where what follows it may be longer. Nor does it bound how many objects one is a
// delta of, or how large those are. So the objects are found and read here, by go-git's index,
// scanner and delta, and what git would call corrupt is refused.
type objectFiles struct {
	// ctx is the call's, and nothing is read for one that is over: there is no bound here on
	// how many objects a call reads, nor on what the deltas of one come to.
	ctx context.Context
	dot *dotgit.DotGit
	// held is what was read last, by its hash where it is in no pack and by its place in one
	// (pack.key): the next object of a pack is as a rule a delta of one of them.
	held cache.Object
	// packs is every pack, nil until they are listed, and unlisted why they could not be.
	packs    []*pack
	unlisted error
	// open is the packs whose file is open, the oldest first (keptPacks).
	open []*pack
	// told is the size that was given of an object, for as long as the call lasts.
	told map[plumbing.Hash]int64
}

// pack is one pack: its index, and its file while that is open.
type pack struct {
	name  plumbing.Hash
	index *idxfile.MemoryIndex
	file  billy.File
	scan  *packfile.Scanner
}

const (
	// maxDeltas is how many deltas an object may be made by, git's own limit when it packs.
	// One that is a delta of itself has no end of them.
	maxDeltas = 4095
	// looseHeaderBytes is what git reads of an object in no pack for its kind and its size.
	looseHeaderBytes = 32
)

// isKind reports whether an object can be of kind, which is a number in a pack and, in go-git,
// a delta's as well.
func isKind(kind plumbing.ObjectType) bool {
	switch kind {
	case plumbing.CommitObject, plumbing.TreeObject, plumbing.BlobObject, plumbing.TagObject:
		return true
	}
	return false
}

// maxBytesOf is the most this reads of one object of kind. A file has no limit of its own:
// one larger than any directory is not held, and whoever asks for a smaller one bounds it by
// what it is read for.
func maxBytesOf(kind plumbing.ObjectType) int64 {
	switch kind {
	case plumbing.CommitObject, plumbing.TagObject:
		return maxCommitBytes
	}
	return maxTreeBytes
}

// tooLarge refuses the object h where size is more than is read of its kind. A file is there
// all the same, for whoever reads on without it, and its content is what is refused.
func (f *objectFiles) tooLarge(kind plumbing.ObjectType, h plumbing.Hash, size int64) (plumbing.EncodedObject, error) {
	limit := maxBytesOf(kind)
	if size <= limit {
		return nil, nil
	}
	err := fmt.Errorf("the %s %s is %s, larger than the %s this reads of one", kind, h, format.Bytes(size), format.Bytes(limit))
	if kind == plumbing.BlobObject {
		return largeFile{dotgit.NewEncodedObject(f.dot, h, kind, size), err}, nil
	}
	return nil, err
}

// heldAs is an object as held has it, by key.
type heldAs struct {
	plumbing.EncodedObject
	key plumbing.Hash
}

func (o heldAs) Hash() plumbing.Hash { return o.key }

// hold keeps o under key, for heldBy to give it back.
func (f *objectFiles) hold(key plumbing.Hash, o plumbing.EncodedObject) { f.held.Put(heldAs{o, key}) }

func (f *objectFiles) heldBy(key plumbing.Hash) (plumbing.EncodedObject, bool) {
	o, ok := f.held.Get(key)
	if !ok {
		return nil, false
	}
	return o.(heldAs).EncodedObject, true //nolint:forcetypeassert // hold alone puts any there
}

// object is h, read whole, or the kind and the size of a file too large for that.
//
// **Never one larger than size said it is.** What a call reads is bounded by the sizes it asks
// for first, and a damaged copy of an object may say another one than the good copy that is
// read in its place.
func (f *objectFiles) object(h plumbing.Hash) (o plumbing.EncodedObject, err error) {
	o, held := f.heldBy(h)
	if !held {
		err = f.either(func() error {
			o, err = f.packed(h)
			return err
		}, func() error {
			o, err = f.loose(h)
			return err
		})
	}
	if err != nil {
		return nil, err
	}
	if told, asked := f.told[h]; asked && o.Size() > told {
		return nil, damaged(h, fmt.Errorf("one copy of it is %s, and another says it is %s", format.Bytes(o.Size()), format.Bytes(told)))
	}
	return o, nil
}

// either asks the packs and then the objects in none, or the other way round until the packs
// are listed: a commit made since git last packed is found without reading an index.
//
// **One that is damaged is asked of the other as well**, as git does: an object may be in
// both, and a file that a full disk cut short hid the one in the pack, and with it every
// commit before it. Where neither answers, what is wrong with the first is the reason.
func (f *objectFiles) either(packed, loose func() error) error {
	if f.packs == nil {
		packed, loose = loose, packed
	}
	first := packed()
	if first == nil || f.ctx.Err() != nil {
		return first
	}
	if err := loose(); err == nil || errors.Is(first, plumbing.ErrObjectNotFound) {
		return err
	}
	return first
}

// size is what the header of h says it is, and the same each time it is asked for.
func (f *objectFiles) size(h plumbing.Hash) (size int64, err error) {
	if told, asked := f.told[h]; asked {
		return told, nil
	}
	if o, ok := f.heldBy(h); ok {
		return o.Size(), nil
	}
	err = f.either(func() error {
		return f.eachPack(h, func(p *pack, at int64) (err error) {
			size, err = p.sizeAt(at, h)
			return err
		})
	}, func() error {
		return f.openLoose(h, func(_ plumbing.ObjectType, stated int64, _ io.Reader) error {
			size = stated
			return nil
		})
	})
	if err != nil {
		return 0, err
	}
	if f.told == nil {
		f.told = map[plumbing.Hash]int64{}
	}
	f.told[h] = size
	return size, nil
}

// has is an error where h is neither in a pack nor by itself.
func (f *objectFiles) has(h plumbing.Hash) error {
	return f.either(func() error {
		return f.eachPack(h, func(*pack, int64) error { return nil })
	}, func() error {
		_, err := f.dot.ObjectStat(h)
		return absent(err)
	})
}

// startingWith is the objects whose hash starts with prefix, which is one byte at least.
func (f *objectFiles) startingWith(prefix []byte) ([]plumbing.Hash, error) {
	hashes, err := f.dot.ObjectsWithPrefix(prefix)
	if err != nil {
		return nil, err
	}
	if err := f.list(); err != nil {
		return nil, err
	}
	seen := make(map[plumbing.Hash]bool, len(hashes))
	for _, h := range hashes {
		seen[h] = true
	}
	for _, p := range f.packs {
		at := p.index.FanoutMapping[prefix[0]]
		if at < 0 {
			continue
		}
		for names := p.index.Names[at]; len(names) >= len(plumbing.Hash{}); names = names[len(plumbing.Hash{}):] {
			if h := plumbing.Hash(names[:len(plumbing.Hash{})]); bytes.HasPrefix(h[:], prefix) && !seen[h] {
				seen[h] = true
				hashes = append(hashes, h)
			}
		}
	}
	return hashes, nil
}

// absent is err, or that there is no such object where it is that there is no such file.
func absent(err error) error {
	if errors.Is(err, iofs.ErrNotExist) {
		return plumbing.ErrObjectNotFound
	}
	return err
}

// loose reads h where it is in no pack.
func (f *objectFiles) loose(h plumbing.Hash) (o plumbing.EncodedObject, err error) {
	err = f.openLoose(h, func(kind plumbing.ObjectType, size int64, content io.Reader) error {
		o, err = f.whole(kind, h, h, size, content)
		return err
	})
	return o, err
}

// openLoose gives read what the header of h says and the content after it, where h is in no
// pack.
func (f *objectFiles) openLoose(h plumbing.Hash, read func(kind plumbing.ObjectType, size int64, content io.Reader) error) error {
	file, err := f.dot.Object(h)
	if err != nil {
		return absent(err)
	}
	defer func() { _ = file.Close() }()
	stream, err := gogitsync.GetZlibReader(file)
	defer gogitsync.PutZlibReader(stream)
	if err != nil {
		return damaged(h, err)
	}
	start := make([]byte, looseHeaderBytes)
	n, err := io.ReadFull(stream.Reader, start)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return damaged(h, err)
	}
	header, content, whole := bytes.Cut(start[:n], []byte{0})
	name, stated, _ := strings.Cut(string(header), " ")
	kind, kindErr := plumbing.ParseObjectType(name)
	size, sizeErr := strconv.ParseUint(stated, 10, 63)
	if !whole || kindErr != nil || !isKind(kind) || sizeErr != nil {
		return damaged(h, errors.New("its header does not say what it is"))
	}
	return read(kind, int64(size), io.MultiReader(bytes.NewReader(content), stream.Reader)) //nolint:gosec // parsed to 63 bits
}

// whole reads the object h from content, where its size is one this reads of its kind, and
// holds it by key.
func (f *objectFiles) whole(kind plumbing.ObjectType, h, key plumbing.Hash, size int64, content io.Reader) (plumbing.EncodedObject, error) {
	if o, err := f.tooLarge(kind, h, size); o != nil || err != nil {
		return o, err
	}
	o := &plumbing.MemoryObject{}
	o.SetType(kind)
	if err := exactly(o, content, size); err != nil {
		return nil, damaged(h, err)
	}
	f.hold(key, o)
	return o, nil
}

// exactly copies content to w, which is to be size bytes long.
func exactly(w io.Writer, content io.Reader, size int64) error {
	n, err := io.Copy(w, io.LimitReader(content, size+1))
	switch {
	case n > size, errors.Is(err, packfile.ErrInflatedSizeMismatch):
		return fmt.Errorf("it holds more than the %s its header says", format.Bytes(size))
	case err != nil:
		return err
	case n < size:
		return fmt.Errorf("it holds %s, and its header says %s", format.Bytes(n), format.Bytes(size))
	}
	return nil
}

// damaged is why the object h, which is there, cannot be read.
func damaged(h plumbing.Hash, err error) error {
	return fmt.Errorf("the object %s is damaged: %w", h, err)
}

// largeFile is a file larger than any this holds, whose kind and size are all it has to say.
type largeFile struct {
	plumbing.EncodedObject
	refused error
}

func (o largeFile) Reader() (io.ReadCloser, error) { return nil, o.refused }

// list reads the index of every pack, once until forget.
func (f *objectFiles) list() error {
	if f.packs != nil || f.unlisted != nil {
		return f.unlisted
	}
	names, err := f.dot.ObjectPacks()
	packs := make([]*pack, 0, len(names))
	for _, name := range names {
		p := &pack{name: name}
		if p.index, err = f.indexOf(name); err != nil {
			break
		}
		packs = append(packs, p)
	}
	if err != nil {
		f.unlisted = err
		return err
	}
	f.packs = packs
	return nil
}

func (f *objectFiles) indexOf(name plumbing.Hash) (*idxfile.MemoryIndex, error) {
	file, err := f.dot.ObjectPackIdx(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	index := idxfile.NewMemoryIndex()
	if err := idxfile.NewDecoder(file).Decode(index); err != nil {
		return nil, err
	}
	if index.PackfileChecksum != name {
		return nil, fmt.Errorf("%w: the index of the pack %s is another's", idxfile.ErrMalformedIdxFile, name)
	}
	return index, nil
}

// forget closes the packs and has them listed again for the next object.
func (f *objectFiles) forget() {
	_ = f.close()
	f.packs, f.unlisted = nil, nil
}

// close closes the packs, each of which is opened again by what needs it.
func (f *objectFiles) close() error {
	var errs error
	for _, p := range f.open {
		errs = errors.Join(errs, p.close())
	}
	f.open = nil
	return errs
}

func (p *pack) close() error {
	err := p.file.Close()
	p.file, p.scan = nil, nil
	return err
}

// eachPack gives read each pack h is in, open, and its place there, until one of them answers.
// git packs an object again and leaves the old pack for a while, so the copy in one may be
// good where the one in another is damaged. Where none is, what is wrong with the first is
// the reason.
func (f *objectFiles) eachPack(h plumbing.Hash, read func(p *pack, at int64) error) error {
	if err := f.list(); err != nil {
		return err
	}
	first := plumbing.ErrObjectNotFound
	for _, p := range f.packs {
		at, err := p.index.FindOffset(h)
		if err != nil {
			continue
		}
		if err = f.opened(p); err == nil {
			err = read(p, at)
		}
		if err == nil || f.ctx.Err() != nil {
			return err
		}
		if errors.Is(first, plumbing.ErrObjectNotFound) {
			first = err
		}
	}
	return first
}

// opened opens p where it is not, and closes the one opened first where there are enough.
func (f *objectFiles) opened(p *pack) error {
	if p.scan != nil {
		return nil
	}
	file, err := f.dot.ObjectPack(p.name)
	if err != nil {
		return err
	}
	if len(f.open) == keptPacks {
		_ = f.open[0].close()
		f.open = f.open[1:]
	}
	p.file, p.scan = file, packfile.NewScanner(file)
	f.open = append(f.open, p)
	return nil
}

// key is what an object of p is held by: its place at, hashed with the pack's name as an object
// of a kind that is none, so that it is no object's own hash.
//
// **Not its name, which a delta need not give.** It may give its base by the place alone, and
// go-git has the name of that from the index turned round, all of it at the first one asked
// for: several times what the index takes, of which a repository may have hundreds of
// megabytes.
func (p *pack) key(at int64) plumbing.Hash {
	return plumbing.ComputeHash(plumbing.InvalidObject, strconv.AppendInt(p.name[:], at, 10))
}

// packed reads h where it is in a pack.
func (f *objectFiles) packed(h plumbing.Hash) (o plumbing.EncodedObject, err error) {
	err = f.eachPack(h, func(p *pack, at int64) error {
		o, err = f.unpacked(p, h, at)
		return err
	})
	return o, err
}

// unpacked reads h at the place at of p. What it is a delta of, and what that is a delta of in
// turn, is found by their headers alone, and the deltas are then applied from the last to its
// own.
func (f *objectFiles) unpacked(p *pack, h plumbing.Hash, at int64) (plumbing.EncodedObject, error) {
	var deltas []int64
	for {
		if o, held := f.heldBy(p.key(at)); held {
			return f.patched(p, h, deltas, o)
		}
		header, err := p.headerAt(at)
		if err != nil {
			return nil, err
		}
		switch {
		case !header.Type.IsDelta() && len(deltas) > 0 && header.Length > maxBytesOf(header.Type):
			return nil, fmt.Errorf("the %s %s is a delta of one of %s, larger than the %s this reads of one",
				header.Type, h, format.Bytes(header.Length), format.Bytes(maxBytesOf(header.Type)))
		case !header.Type.IsDelta():
			o, err := f.entire(p, h, at, header)
			if err != nil {
				return nil, err
			}
			return f.patched(p, h, deltas, o)
		case len(deltas) == maxDeltas:
			return nil, damaged(h, fmt.Errorf("it is made by more than the %d deltas git makes one of", maxDeltas))
		}
		deltas = append(deltas, at)
		if header.Type == plumbing.OFSDeltaObject {
			at = header.OffsetReference
		} else if at, err = p.index.FindOffset(header.Reference); err != nil {
			return nil, err
		}
	}
}

// entire reads the object at the place at of p, which is no delta and whose header was the last
// thing read, for h: itself, or what is made from it.
func (f *objectFiles) entire(p *pack, h plumbing.Hash, at int64, header *packfile.ObjectHeader) (plumbing.EncodedObject, error) {
	if !isKind(header.Type) {
		return nil, damaged(h, errors.New("its header does not say what it is"))
	}
	content, err := p.scan.ReadObject()
	if err != nil {
		return nil, damaged(h, err)
	}
	defer func() { _ = content.Close() }()
	return f.whole(header.Type, h, p.key(at), header.Length, content)
}

// patched is h, made from base by the deltas of p at the places deltas, its own first. Each
// object on the way is held: the next one asked for is as a rule a delta of it.
func (f *objectFiles) patched(p *pack, h plumbing.Hash, deltas []int64, base plumbing.EncodedObject) (plumbing.EncodedObject, error) {
	if len(deltas) == 0 {
		return base, nil
	}
	kind := base.Type()
	content, err := bytesOf(base)
	if err != nil {
		return nil, err
	}
	var delta bytes.Buffer
	for i, at := range slices.Backward(deltas) {
		if err := f.ctx.Err(); err != nil {
			return nil, err
		}
		size, err := p.deltaAt(at, kind, &delta)
		switch limit := maxBytesOf(kind); {
		case err != nil:
		case size > limit && i == 0:
			return f.tooLarge(kind, h, size)
		case size > limit:
			err = fmt.Errorf("it is a delta of an object of %s, larger than the %s this reads of one", format.Bytes(size), format.Bytes(limit))
		default:
			content, err = packfile.PatchDelta(content, delta.Bytes())
		}
		if err != nil {
			return nil, damaged(h, err)
		}
		o := &plumbing.MemoryObject{}
		o.SetType(kind)
		_, _ = o.Write(content)
		f.hold(p.key(at), o)
		base = o
	}
	return base, nil
}

// bytesOf is what o holds, which is in memory.
func bytesOf(o plumbing.EncodedObject) ([]byte, error) {
	r, err := o.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	content := make([]byte, o.Size())
	_, err = io.ReadFull(r, content)
	return content, err
}

// headerAt is the header of what is at the place at of p. One past the end of a pack that was
// cut short is not there.
func (p *pack) headerAt(at int64) (*packfile.ObjectHeader, error) {
	header, err := p.scan.SeekObjectHeader(at)
	if errors.Is(err, io.EOF) || errors.Is(err, iofs.ErrInvalid) {
		return nil, plumbing.ErrObjectNotFound
	}
	return header, err
}

// deltaAt reads into delta the one at the place at of p, which is no larger than this reads
// of an object of kind, and is the size of the object it writes.
func (p *pack) deltaAt(at int64, kind plumbing.ObjectType, delta *bytes.Buffer) (int64, error) {
	header, err := p.headerAt(at)
	if err != nil {
		return 0, err
	}
	limit := maxBytesOf(kind)
	if header.Length > limit {
		return 0, fmt.Errorf("one of the deltas that make it is %s, larger than the %s this reads of one",
			format.Bytes(header.Length), format.Bytes(limit))
	}
	stream, err := p.scan.ReadObject()
	if err != nil {
		return 0, err
	}
	defer func() { _ = stream.Close() }()
	delta.Reset()
	if err := exactly(delta, stream, header.Length); err != nil {
		return 0, err
	}
	return writtenBy(delta.Bytes())
}

// sizeAt is what the object h, at the place at of p, says it is. A delta says so in its first
// bytes.
func (p *pack) sizeAt(at int64, h plumbing.Hash) (int64, error) {
	header, err := p.headerAt(at)
	if err != nil {
		return 0, err
	}
	if !header.Type.IsDelta() {
		return header.Length, nil
	}
	stream, err := p.scan.ReadObject()
	if err != nil {
		return 0, damaged(h, err)
	}
	defer func() { _ = stream.Close() }()
	start := make([]byte, 2*binary.MaxVarintLen64)
	n, err := io.ReadFull(io.LimitReader(stream, header.Length), start)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, damaged(h, err)
	}
	size, err := writtenBy(start[:n])
	if err != nil {
		return 0, damaged(h, err)
	}
	return size, nil
}

// writtenBy is the size of the object that delta makes, which it says after the size of the
// one it applies to.
func writtenBy(delta []byte) (int64, error) {
	_, n := binary.Uvarint(delta)
	if n > 0 {
		if size, m := binary.Uvarint(delta[n:]); m > 0 && size <= math.MaxInt64 {
			return int64(size), nil
		}
	}
	return 0, packfile.ErrInvalidDelta
}
