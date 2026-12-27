package usage

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/inorder"
)

// largestTally is the most of the tally file that is read, and the most that is
// written: one written larger was taken for damaged by the next catch-up, which
// counted the whole history again and wrote as large a one, for good.
//
// The file grows with the history files on disk, a cursor for each (its path
// and where its reading stands, a few hundred bytes: see claudeSeen), and with
// the hourly rows, one an hour for each CLI, model, project and session in
// use. Thirty thousand transcripts, which is more than a year of heavy use of
// Claude Code told to keep its transcripts that long, make some 18 MB, so a
// file far larger is not one rta wrote. Nothing bounds how many there are, so a
// tally that comes to more lets go of the oldest cursors (settleOldest).
//
// A variable so a test can reach it without writing 64 MiB. Nothing else
// writes to it.
var largestTally = 64 << 20

const version = 1

// countFields is how many numbers the counts of one stored row take: the
// eleven of Counts but its Causes, which are kept apart (stored), in the order
// it declares them. A row leads them with its hour, file and key; a day gone
// with its start and key.
const countFields = 11

// ErrUnreadable is what Load wraps when the tally on disk is not one it can
// read: an older version, or damaged. The caller starts again from an empty
// one, which reads again every history file still there, and says so: what
// only the tally still held (pruned transcripts) is lost either way, and a
// tally that cannot be read would otherwise stop every count for good.
var ErrUnreadable = errors.New("the token totals could not be read")

// ErrNewer is what Load wraps when the tally on disk was written by a newer
// rta. It is not this one's to replace: counting again over it would lose
// what only it held, and an older and a newer rta side by side (a CLI and an
// MCP server) would each start the other's tally over at every catch-up.
var ErrNewer = errors.New("the token totals were written by a newer rta")

// tooLarge is a tally Save did not write because Load would not read it back.
type tooLarge struct{ size int }

func (e *tooLarge) Error() string {
	return fmt.Sprintf("the totals come to %d MiB, over the %d MiB rta reads back (a shorter hooks.usage_keep keeps fewer days of them)",
		e.size>>20, largestTally>>20)
}

// Path is where the tally is kept: beside the record, in a directory of its
// own, because the record's pruning ages every file in the state directory
// by its last write and the tally must outlive the record's 30 days.
func Path(dataDir string) string {
	return filepath.Join(activity.Dir(dataDir), "tally", "usage.json")
}

// stored is the tally on disk. Rows are arrays of numbers and keys are
// written once and named by their index, since a year of rows is what the
// file mostly holds and each would otherwise repeat eight strings. Gone holds
// the days Compact let go of, keyed the same way.
//
// A key written with fewer names, by an rta that knew fewer, is read with the rest
// empty, and one with more by an older rta with the rest left out: what an rta does
// not know of a row is not known, and its counts stand.
//
// Causes is the rows' Causes, as the index of a row and then its figures, cut at the last
// that is not 0. It is a list of its own because an rta that knows of none takes a longer row
// for a damaged file, and counts again over it. Such an rta writes the tally back without
// them, and the rows are then as those counted before there were any.
type stored struct {
	V        int                 `json:"v"`
	Keys     [][keyFields]string `json:"keys"`
	Rows     [][]json.Number     `json:"rows"`
	Causes   [][]int64           `json:"causes,omitempty"`
	Gone     [][]json.Number     `json:"gone,omitempty"`
	Files    []*File             `json:"files"`
	Counted  map[string]int64    `json:"counted,omitempty"`
	Refusals []Refusal           `json:"refusals,omitempty"`
	Next     int                 `json:"next"`
}

// loaded is the last tally this process read or wrote, by the size and
// modification time its file had: a view refreshed every few seconds reads
// an unchanged tally again and again, and decoding a year of rows each time
// would be most of what the view costs.
var loaded struct {
	sync.Mutex
	path string
	size int64
	mod  time.Time
	t    *Tally
}

// Load is the tally kept in dataDir: an empty one when there is none yet, an
// empty one with an error wrapping ErrUnreadable when the one there cannot be
// read, and none with an error wrapping ErrNewer when a newer rta wrote it.
// Each call has a tally of its own to change.
func Load(dataDir string) (*Tally, error) {
	path := Path(dataDir)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return New(), nil
	}
	if err != nil {
		return nil, err
	}
	loaded.Lock()
	defer loaded.Unlock()
	if loaded.t != nil && loaded.path == path && loaded.size == info.Size() && loaded.mod.Equal(info.ModTime()) {
		return loaded.t.clone(), nil
	}
	if v, ok := versionOf(path); ok && v > version {
		return nil, fmt.Errorf("%s: %w (version %d, where this one reads %d), and is left as it is until this one is upgraded", path, ErrNewer, v, version)
	}
	if info.Size() > int64(largestTally) {
		return New(), fmt.Errorf("%s is larger than any tally rta writes: %w", path, ErrUnreadable)
	}
	data, err := atomicfile.ReadCapped(path, largestTally)
	if errors.Is(err, fs.ErrNotExist) {
		return New(), nil
	}
	if err != nil {
		return nil, err
	}
	t, err := decode(data)
	if err != nil {
		return New(), fmt.Errorf("%s: %w: %w", path, ErrUnreadable, err)
	}
	loaded.path, loaded.size, loaded.mod, loaded.t = path, info.Size(), info.ModTime(), t
	return t.clone(), nil
}

// versionOf is the version the tally at path says it is, from the start of
// it, where encode puts it: enough to tell a tally a newer rta wrote without
// reading the rest, which may be larger than this one reads or in a shape it
// does not know.
func versionOf(path string) (int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()
	d := json.NewDecoder(io.LimitReader(f, 64))
	d.UseNumber()
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return 0, false
	}
	if tok, err := d.Token(); err != nil || tok != "v" {
		return 0, false
	}
	tok, err := d.Token()
	n, ok := tok.(json.Number)
	if err != nil || !ok {
		return 0, false
	}
	v, err := n.Int64()
	if err != nil {
		return 0, false
	}
	return int(v), true
}

// Save replaces the tally kept in dataDir with t, readable by this account
// only: which projects a person worked on, and when, is theirs. One that Load
// would not read back is a *tooLarge, and the tally there is left as it is.
func Save(dataDir string, t *Tally) error {
	data, err := encode(t)
	if err != nil {
		return err
	}
	if len(data) > largestTally {
		return &tooLarge{size: len(data)}
	}
	path := Path(dataDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return err
	}
	t.dirty = false
	if info, err := os.Stat(path); err == nil {
		loaded.Lock()
		loaded.path, loaded.size, loaded.mod, loaded.t = path, info.Size(), info.ModTime(), t.clone()
		loaded.Unlock()
	}
	return nil
}

// Lock serializes the catch-ups of every rta process on this machine, so
// that two views catching up at once (the TUI's tile and `rta agent usage`)
// do not both count what was appended. wait is how long to queue for it.
func Lock(dataDir string, wait time.Duration) (release func(), err error) {
	return filelock.Acquire(Path(dataDir)+".lock", filelock.DefaultStale, filelock.DefaultRetry, wait)
}

func encode(t *Tally) ([]byte, error) {
	cells := slices.Collect(maps.Keys(t.rows))
	inorder.By(cells, func(a, b cell) int {
		return cmp.Or(cmp.Compare(a.hour, b.hour), cmp.Compare(a.file, b.file), compareKeys(t.keys[a.key], t.keys[b.key]))
	})
	days := slices.Collect(maps.Keys(t.gone))
	inorder.By(days, func(a, b day) int {
		return cmp.Or(cmp.Compare(a.start, b.start), compareKeys(t.keys[a.key], t.keys[b.key]))
	})
	s := stored{V: version, Keys: [][keyFields]string{}, Rows: make([][]json.Number, 0, len(cells)), Files: t.Files, Counted: t.counted, Refusals: t.Refusals, Next: t.next}
	renumbered := map[int]int{}
	keyAt := func(i int) int64 {
		k, ok := renumbered[i]
		if !ok {
			s.Keys = append(s.Keys, t.keys[i].fields())
			k = len(s.Keys) - 1
			renumbered[i] = k
		}
		return int64(k)
	}
	for _, c := range cells {
		n := t.rows[c]
		if n.Causes != (Causes{}) {
			s.Causes = append(s.Causes, causeNumbers(n.Causes, len(s.Rows)))
		}
		s.Rows = append(s.Rows, numbers(n, c.hour, int64(c.file), keyAt(c.key)))
	}
	for _, d := range days {
		s.Gone = append(s.Gone, numbers(t.gone[d], d.start, keyAt(d.key)))
	}
	return json.Marshal(s)
}

// numbers is a stored row: lead, then the counts of n in the order Counts
// declares them, without its Causes (causeNumbers).
func numbers(n Counts, lead ...int64) []json.Number {
	row := make([]json.Number, 0, len(lead)+countFields)
	for _, v := range append(lead, n.Calls, n.Input, n.Write5m, n.Write1h, n.Read, n.Output, n.Reasoning, n.Searches, n.NanoAIU) {
		row = append(row, json.Number(strconv.FormatInt(v, 10)))
	}
	for _, v := range [...]float64{n.Premium, n.OwnUSD} {
		row = append(row, json.Number(strconv.FormatFloat(v, 'g', -1, 64)))
	}
	return row
}

func decode(data []byte) (*Tally, error) {
	var s stored
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.V != version {
		return nil, fmt.Errorf("version %d, where this rta reads %d", s.V, version)
	}
	t := New()
	t.next = max(s.Next, 1)
	maps.Copy(t.counted, s.Counted)
	for _, f := range s.Files {
		if f == nil || f.ID <= settled || f.ID >= t.next || t.byPath[f.Path] != nil {
			return nil, errors.New("a file cursor is missing, out of range or repeated")
		}
		t.byPath[f.Path] = f
	}
	t.Files = s.Files
	known := map[int]bool{settled: true}
	for _, f := range t.Files {
		known[f.ID] = true
	}
	keys := make([]int, len(s.Keys))
	for i, k := range s.Keys {
		keys[i] = t.keyOf(Key{CLI: k[0], Model: k[1], Provider: k[2], Project: k[3], Tier: k[4], Session: k[5], Caller: k[6], Prompt: k[7]})
	}
	causes, err := decodeCauses(s.Causes, len(s.Rows))
	if err != nil {
		return nil, err
	}
	for i, row := range s.Rows {
		c, n, err := decodeRow(row)
		if err != nil {
			return nil, err
		}
		if !known[c.file] || c.key < 0 || c.key >= len(keys) {
			return nil, errors.New("a row names a file or key the tally does not hold")
		}
		c.key = keys[c.key]
		n.Causes = causes[i]
		sum := t.rows[c]
		sum.Add(n)
		t.rows[c] = sum
	}
	for _, row := range s.Gone {
		lead, n, err := decodeNumbers(row, 2)
		if err != nil {
			return nil, err
		}
		if lead[1] < 0 || lead[1] >= int64(len(keys)) {
			return nil, errors.New("a day gone names a key the tally does not hold")
		}
		d := day{start: lead[0], key: keys[lead[1]]}
		sum := t.gone[d]
		sum.Add(n)
		t.gone[d] = sum
	}
	t.Refusals = s.Refusals
	return t, nil
}

// causeNumbers is c as the tally keeps it, for the row at that index of its rows.
func causeNumbers(c Causes, row int) []int64 {
	figures := c.numbers()
	out := make([]int64, 0, 1+len(figures))
	out = append(out, int64(row))
	for _, n := range figures {
		out = append(out, *n)
	}
	for len(out) > 1 && out[len(out)-1] == 0 {
		out = out[:len(out)-1]
	}
	return out
}

// decodeCauses is the causes of the rows by their index, as causeNumbers writes each. A
// figure past those this rta knows is a later one's, and is left out.
func decodeCauses(causes [][]int64, rows int) (map[int]Causes, error) {
	out := make(map[int]Causes, len(causes))
	for _, kept := range causes {
		if len(kept) == 0 || kept[0] < 0 || kept[0] >= int64(rows) {
			return nil, errors.New("a cause names a row the tally does not hold")
		}
		var c Causes
		for i, n := range c.numbers() {
			if i+1 < len(kept) {
				*n = kept[i+1]
			}
		}
		out[int(kept[0])] = c
	}
	return out, nil
}

func decodeRow(row []json.Number) (cell, Counts, error) {
	lead, n, err := decodeNumbers(row, 3)
	if err != nil {
		return cell{}, Counts{}, err
	}
	return cell{hour: lead[0], file: int(lead[1]), key: int(lead[2])}, n, nil
}

// decodeNumbers is a stored row of lead numbers and then the counts, as
// numbers writes it.
func decodeNumbers(row []json.Number, lead int) ([]int64, Counts, error) {
	if want := lead + countFields; len(row) != want {
		return nil, Counts{}, fmt.Errorf("a row of %d numbers, where rows hold %d", len(row), want)
	}
	ints := make([]int64, len(row)-2)
	for i := range ints {
		v, err := row[i].Int64()
		if err != nil {
			return nil, Counts{}, err
		}
		ints[i] = v
	}
	var floats [2]float64
	for i := range floats {
		v, err := row[len(ints)+i].Float64()
		if err != nil {
			return nil, Counts{}, err
		}
		floats[i] = v
	}
	c := ints[lead:]
	n := Counts{
		Calls: c[0], Input: c[1], Write5m: c[2], Write1h: c[3], Read: c[4],
		Output: c[5], Reasoning: c[6], Searches: c[7], NanoAIU: c[8],
		Premium: floats[0], OwnUSD: floats[1],
	}
	return ints[:lead], n, nil
}

func (t *Tally) clone() *Tally {
	c := &Tally{
		Refusals: slices.Clone(t.Refusals),
		keys:     slices.Clone(t.keys),
		index:    maps.Clone(t.index),
		rows:     maps.Clone(t.rows),
		gone:     maps.Clone(t.gone),
		counted:  maps.Clone(t.counted),
		next:     t.next,
		byPath:   make(map[string]*File, len(t.Files)),
		dirty:    t.dirty,
		Files:    make([]*File, len(t.Files)),
	}
	for i, f := range t.Files {
		g := *f
		g.State = slices.Clone(f.State)
		c.Files[i] = &g
		c.byPath[g.Path] = &g
	}
	return c
}
