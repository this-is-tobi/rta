package usage

import (
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/internal/inorder"
)

// headLen is how much of a file's start names it. Every history file rta
// reads opens with a line no other file has — a session's id, its start
// time — so the first KiB tells a file from the one that took its place.
const headLen = 1 << 10

// settled is the file id of rows whose file is gone: they are kept, and no
// cursor can replace them.
const settled = 0

// File is where the reading of one history file stands.
type File struct {
	ID   int    `json:"id"`
	CLI  string `json:"cli"`
	Path string `json:"path"`
	Dev  uint64 `json:"dev"`
	Ino  uint64 `json:"ino"`
	// Size is the most the file was seen to hold: a file the CLIs only
	// append to never holds less, so one that does was written again.
	Size   int64 `json:"size"`
	Offset int64 `json:"offset"`
	// Head is the CRC-32 of the file's first HeadLen bytes. HeadLen grows
	// with a young file, to headLen: a checksum of a fixed length would
	// change on every read until the file reached it, and call a file that
	// only grew a new one.
	Head    uint32 `json:"head"`
	HeadLen int    `json:"head_len"`
	// Long counts the lines skipped for their length that could have held
	// a call's usage: what the views say was not counted.
	Long int `json:"long,omitempty"`
	// State is the reader's own cursor: what a CLI's format needs carried
	// from one read of a file to the next (the replies already counted, the
	// running totals a count is the difference of).
	State json.RawMessage `json:"state,omitempty"`
	// Folded is the hour, in Unix seconds, before which this file's rows are
	// already in the days Compact let go of. It outlives a reading that starts
	// over (Resolve, rule 1), so that the hours read again are not added to
	// those days a second time.
	Folded int64 `json:"folded,omitempty"`
	// From is the time, in Unix seconds, before which this file's calls are
	// counted already, by a cursor that was let go of (Tally.LetGo).
	From int64 `json:"from,omitempty"`
}

// Head is the CRC-32 of a file's first n bytes.
type Head func(n int) (uint32, error)

// HeadOf is the Head of what r reads.
func HeadOf(r io.ReaderAt) Head {
	return func(n int) (uint32, error) {
		buf := make([]byte, n)
		if _, err := r.ReadAt(buf, 0); err != nil && n > 0 {
			return 0, err
		}
		return crc32.ChecksumIEEE(buf), nil
	}
}

type cell struct {
	hour int64
	file int
	key  int
}

// day is a row Compact let go of: its day, and its key with only what Gone tells
// apart.
type day struct {
	start int64
	key   int
}

// Tally is the totals, by hour, file and key, and where the reading of each
// file stands.
//
// **Rows are kept per file** so that a file the CLI wrote again from the
// start can take back what it had added (Resolve): without that, a
// rewritten transcript would count every call in it twice.
type Tally struct {
	Files    []*File
	Refusals []Refusal

	keys  []Key
	index map[Key]int
	rows  map[cell]Counts
	gone  map[day]Counts
	next  int
	// counted is the time in Unix seconds before which a file with no cursor is
	// counted: for each root of history LetGo let go of cursors under, and for
	// what could not be looked at in it then, whose own time stands before the
	// root's (countedTo).
	counted map[string]int64
	byPath  map[string]*File
	dirty   bool
}

// New is an empty tally.
func New() *Tally {
	return &Tally{index: map[Key]int{}, rows: map[cell]Counts{}, gone: map[day]Counts{}, next: 1, counted: map[string]int64{}, byPath: map[string]*File{}}
}

// Changed says the tally changed since it was made or loaded.
func (t *Tally) Changed() bool { return t.dirty }

func (t *Tally) keyOf(k Key) int {
	if i, ok := t.index[k]; ok {
		return i
	}
	t.keys = append(t.keys, k)
	t.index[k] = len(t.keys) - 1
	return len(t.keys) - 1
}

// Add counts c as spent by k's calls in file, in the hour of at.
func (t *Tally) Add(file int, at time.Time, k Key, c Counts) {
	if c.Zero() {
		return
	}
	id := cell{hour: at.Truncate(time.Hour).Unix(), file: file, key: t.keyOf(k)}
	sum := t.rows[id]
	sum.Add(c)
	t.rows[id] = sum
	t.dirty = true
}

// Refuse keeps r as its CLI's latest refusal in r's window, unless a later
// one is kept.
func (t *Tally) Refuse(r Refusal) {
	for i, old := range t.Refusals {
		if old.CLI == r.CLI && old.Root == r.Root && old.Window == r.Window {
			if !r.At.After(old.At) {
				return
			}
			t.Refusals[i] = r
			t.dirty = true
			return
		}
	}
	t.Refusals = append(t.Refusals, r)
	t.dirty = true
}

// Rows is what every key spent in each hour from the hour of from, summed
// over the files it was read from, by hour and then key.
func (t *Tally) Rows(from time.Time) []Row {
	start := from.Truncate(time.Hour).Unix()
	type at struct {
		hour int64
		key  int
	}
	sums := map[at]Counts{}
	for c, n := range t.rows {
		if c.hour < start {
			continue
		}
		s := sums[at{c.hour, c.key}]
		s.Add(n)
		sums[at{c.hour, c.key}] = s
	}
	out := make([]Row, 0, len(sums))
	for a, n := range sums {
		out = append(out, Row{Hour: time.Unix(a.hour, 0).UTC(), Key: t.keys[a.key], Counts: n})
	}
	inorder.By(out, func(a, b Row) int {
		if c := a.Hour.Compare(b.Hour); c != 0 {
			return c
		}
		return compareKeys(a.Key, b.Key)
	})
	return out
}

// Gone is what Compact let go of, as a row a day (Hour is the day's start,
// UTC) for each CLI, model, provider and tier, by day and then key.
//
// No view shows it: a view shows the days the tally still holds (Rows). It is
// for a sum that must never fall, the metrics' counters: summed over Rows
// alone they would fall each hour Compact lets the oldest one go, and a
// counter that falls is read as a restart, with the whole sum counted again.
func (t *Tally) Gone() []Row {
	out := make([]Row, 0, len(t.gone))
	for d, n := range t.gone {
		out = append(out, Row{Hour: time.Unix(d.start, 0).UTC(), Key: t.keys[d.key], Counts: n})
	}
	inorder.By(out, func(a, b Row) int {
		if c := a.Hour.Compare(b.Hour); c != 0 {
			return c
		}
		return compareKeys(a.Key, b.Key)
	})
	return out
}

// Resolve is the cursor to read path from, and whether it was replaced: a
// file written again from the start, whose earlier rows are dropped here and
// whose reading starts over. In order:
//
//  1. A cursor for this path, on the same device and inode, with the file at
//     least as large as it was seen and the same start, is continued.
//     Anything else at that path is the file written again.
//  2. A cursor whose path is gone, on this device and inode and with the same
//     start, is this file moved there (Codex moves a rollout it archives).
//  3. Anything else is a new file, even on an inode a gone file had: its
//     start is another, and the gone file's rows stay as they were.
//
// Before 2 and 3, a file with no cursor that was last written before LetGo's
// time for its root is one LetGo let go of. It is not to be read, and the cursor
// is nil.
//
// head is only asked for when the file changed: a catch-up resolves every
// history file there is, and most have not.
func (t *Tally) Resolve(cli, path string, info os.FileInfo, head Head) (*File, bool, error) {
	dev, ino := identity(info)
	size := info.Size()
	n := int(min(size, headLen))
	if f := t.byPath[path]; f != nil {
		if f.Dev == dev && f.Ino == ino && size >= f.Size {
			if size == f.Size {
				return f, false, nil
			}
			same, err := t.sameStart(f, head, n)
			if err != nil {
				return nil, false, err
			}
			if same {
				f.Size = size
				t.dirty = true
				return f, false, nil
			}
		}
		h, err := head(n)
		if err != nil {
			return nil, false, err
		}
		t.drop(f.ID)
		*f = File{ID: f.ID, CLI: cli, Path: path, Dev: dev, Ino: ino, Size: size, Head: h, HeadLen: n, Folded: f.Folded, From: f.From}
		t.dirty = true
		return f, true, nil
	}
	from := t.countedTo(path)
	if from > 0 && info.ModTime().Unix() < from {
		return nil, false, nil
	}
	for _, f := range t.Files {
		if f.Dev != dev || f.Ino != ino || f.HeadLen > n || size < f.Size || !gone(f.Path) {
			continue
		}
		same, err := t.sameStart(f, head, n)
		if err != nil {
			return nil, false, err
		}
		if same {
			delete(t.byPath, f.Path)
			f.Path, f.CLI, f.Size = path, cli, size
			t.byPath[path] = f
			t.dirty = true
			return f, false, nil
		}
	}
	h, err := head(n)
	if err != nil {
		return nil, false, err
	}
	f := &File{ID: t.next, CLI: cli, Path: path, Dev: dev, Ino: ino, Size: size, Head: h, HeadLen: n, From: from}
	t.next++
	t.Files = append(t.Files, f)
	t.byPath[path] = f
	t.dirty = true
	return f, false, nil
}

// sameStart says the file starts as f did, and widens f's head to n bytes
// when it is still shorter.
func (t *Tally) sameStart(f *File, head Head, n int) (bool, error) {
	h, err := head(f.HeadLen)
	if err != nil || h != f.Head {
		return false, err
	}
	if f.HeadLen < n {
		if h, err = head(n); err != nil {
			return false, err
		}
		f.Head, f.HeadLen = h, n
		t.dirty = true
	}
	return true, nil
}

// Advance records that f was read to offset, with long more lines skipped
// for their length and the reader's cursor now state.
func (t *Tally) Advance(f *File, offset int64, long int, state json.RawMessage) {
	if offset == f.Offset && long == 0 && string(state) == string(f.State) {
		return
	}
	f.Offset = offset
	f.Size = max(f.Size, offset)
	f.Long += long
	f.State = state
	t.dirty = true
}

// Retire settles the rows of every file present says is gone, and drops its
// cursor: what a pruned transcript added stays counted.
//
// A caller resolves every file it finds before it retires the rest, so that
// a file moved since the last catch-up is found under its new path first
// (Resolve, rule 2) instead of being settled and read again as new.
func (t *Tally) Retire(present func(path string) bool) {
	gone := map[int]bool{}
	kept := t.Files[:0]
	for _, f := range t.Files {
		if present(f.Path) {
			kept = append(kept, f)
			continue
		}
		gone[f.ID] = true
		delete(t.byPath, f.Path)
	}
	clear(t.Files[len(kept):])
	t.Files = kept
	if len(gone) == 0 {
		return
	}
	t.move(func(c cell) (cell, bool) {
		if !gone[c.file] {
			return c, false
		}
		c.file = settled
		return c, true
	})
	t.dirty = true
}

// LetGo settles the rows of files and drops their cursors though they are still
// on disk, each last written before the time before and read to its end: what
// a tally too large to be read back is made smaller by. roots are the
// directories a catch-up has listed whole, so that a file under them with no
// cursor, last written before that, can only be one of these: but for what is at
// or under unseen, the paths it could not look at. All of that stays counted to
// where it was, so that what it holds is read once it can be, and what was let
// go of there before is not read again.
//
// One written to again since is read from its start, as new, and its calls from
// before that time are passed over (File.From): they are in the rows settled
// here. Dropped with nothing remembered, every cursor would be made again by
// the next catch-up and every call in those files counted twice.
func (t *Tally) LetGo(files []*File, before time.Time, roots, unseen []string) {
	drop := make(map[string]bool, len(files))
	for _, f := range files {
		drop[f.Path] = true
	}
	t.Retire(func(path string) bool { return !drop[path] })
	counted := map[string]int64{}
	for _, path := range unseen {
		if under(path, roots) {
			counted[path] = t.countedTo(path)
		}
	}
	for _, r := range roots {
		r = filepath.Clean(r)
		counted[r] = max(t.counted[r], before.Unix())
	}
	// A path that was unseen the last time and was looked at now has done with a
	// time of its own: what is there has a cursor, or is let go of with the rest.
	// One in a directory that is unseen now was not looked at, and keeps its own.
	maps.DeleteFunc(t.counted, func(path string, _ int64) bool { return under(path, roots) && !under(path, unseen) })
	maps.Copy(t.counted, counted)
	t.dirty = true
}

// countedTo is the time before which a file at path with no cursor is counted:
// the one kept for the path itself, or else for the nearest directory above it
// that has one. 0 where LetGo has let go of none.
func (t *Tally) countedTo(path string) int64 {
	for dir := filepath.Clean(path); ; dir = filepath.Dir(dir) {
		if to, ok := t.counted[dir]; ok {
			return to
		}
		if dir == filepath.Dir(dir) {
			return 0
		}
	}
}

// Compact lets go of the rows older than usageKeep, keeping only what they
// add to a day (Gone), and that once: a file read again from the start
// holds its old hours again, and File.Folded says they are there already.
// It forgets the session of the rows older than keep, as the record forgets
// the sessions themselves: a month-old total is still the person's, a
// month-old session id is nothing any view can open.
func (t *Tally) Compact(now time.Time, keep, usageKeep time.Duration) {
	oldest := now.Add(-usageKeep).Truncate(time.Hour).Unix()
	forget := now.Add(-keep).Truncate(time.Hour).Unix()
	byID := make(map[int]*File, len(t.Files))
	for _, f := range t.Files {
		byID[f.ID] = f
	}
	var folded []*File
	for c, n := range t.rows {
		if c.hour >= oldest {
			continue
		}
		delete(t.rows, c)
		t.dirty = true
		if f := byID[c.file]; f != nil {
			if c.hour < f.Folded {
				continue
			}
			folded = append(folded, f)
		}
		k := t.keys[c.key]
		k.Project, k.Session, k.Caller, k.Prompt = "", "", "", ""
		d := day{start: c.hour - c.hour%(24*60*60), key: t.keyOf(k)}
		sum := t.gone[d]
		n.Causes = Causes{} // which the counters do not tell apart either
		sum.Add(n)
		t.gone[d] = sum
	}
	for _, f := range folded {
		f.Folded = max(f.Folded, oldest)
	}
	t.move(func(c cell) (cell, bool) {
		k := t.keys[c.key]
		if c.hour >= forget || k.Session == "" {
			return c, false
		}
		k.Session = ""
		c.key = t.keyOf(k)
		return c, true
	})
	kept := t.Refusals[:0]
	for _, r := range t.Refusals {
		if r.Resets.Unix() >= oldest {
			kept = append(kept, r)
		}
	}
	if len(kept) != len(t.Refusals) {
		t.dirty = true
	}
	t.Refusals = kept
}

// move re-files the rows to for which it says so, adding a row to any it
// lands on.
func (t *Tally) move(to func(cell) (cell, bool)) {
	moved := map[cell]Counts{}
	for c, n := range t.rows {
		d, ok := to(c)
		if !ok {
			continue
		}
		delete(t.rows, c)
		sum := moved[d]
		sum.Add(n)
		moved[d] = sum
	}
	for d, n := range moved {
		sum := t.rows[d]
		sum.Add(n)
		t.rows[d] = sum
		t.dirty = true
	}
}

func (t *Tally) drop(file int) {
	for c := range t.rows {
		if c.file == file {
			delete(t.rows, c)
		}
	}
}

func identity(info os.FileInfo) (dev, ino uint64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return uint64(st.Dev), st.Ino //nolint:unconvert,gosec // Dev is int32 on darwin and uint64 on linux: the conversion is what builds on both, and an identity compared for equality is as unique sign-wrapped
}

func gone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}
