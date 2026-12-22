package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/plans"
)

// lockWait is how long a catch-up queues behind another one before it shows
// the tally as that one last left it: a view drawn now with yesterday's last
// hour missing beats a view that waits for somebody else's reading.
const lockWait = 50 * time.Millisecond

// lockTally takes the tally's lock: Lock, but for a test that has to give a
// lock back at a moment no real wait can be timed to.
var lockTally = Lock

// Roots are the configuration directories of the CLIs whose history is read,
// as each resolves its own (CLAUDE_CONFIG_DIR, CODEX_HOME, COPILOT_HOME): ""
// is a CLI that is not read.
type Roots struct {
	Claude, Codex, Copilot string
}

// Options are how a catch-up spends its time, and what it keeps.
//
// Budget bounds the reading: a view drawn every second cannot wait for the
// first reading of a year of transcripts, so it reads the newest files first
// and leaves the rest for its next refresh; 0 is no bound. Every is how long
// a complete catch-up stands for the next ones in this process, so that a
// refresh every few seconds does not list every history file again each
// time; 0 is never. Keep and UsageKeep are the record's retention and
// hooks.usage_keep, their defaults when 0. Now is the time the tally is
// compacted at.
type Options struct {
	Budget    time.Duration
	Every     time.Duration
	Keep      time.Duration
	UsageKeep time.Duration
	Now       time.Time
}

// Progress is how much of the history the tally has read.
type Progress struct {
	Read, Total int64
	// Long is how many lines were skipped for their length that could have
	// held a call's usage.
	Long int
	// Busy is another catch-up holding the tally: what it shows is what that
	// one last saved.
	Busy bool
	// Unreadable is how many history files, and roots or directories of
	// them, this catch-up could not list or read for a reason other than
	// their not being there (a mode this account may not read, a volume
	// that failed): what they hold is not in the figures.
	Unreadable int
	// cut is a listing the deadline stopped: there are files it did not
	// find yet, whatever the ones it found say.
	cut bool
}

// Done says the tally holds everything the history had.
func (p Progress) Done() bool { return !p.Busy && !p.cut && p.Read >= p.Total }

// Note is what a view says of a tally not yet complete, "" when it is.
func (p Progress) Note() string {
	switch {
	case p.Busy:
		return "another view is counting your history"
	case p.Done():
		return ""
	}
	var share int64
	if p.Total > 0 {
		share = min(p.Read*100/p.Total, 99)
	}
	return fmt.Sprintf("counting your history — %d%% read", share)
}

// caught is when this process last finished a catch-up of each data
// directory: what Options.Every is measured from.
var caught struct {
	sync.Mutex
	at map[string]time.Time
}

func caughtWithin(dataDir string, every time.Duration) bool {
	caught.Lock()
	defer caught.Unlock()
	at, ok := caught.at[dataDir]
	return ok && time.Since(at) < every
}

func markCaught(dataDir string) {
	caught.Lock()
	defer caught.Unlock()
	if caught.at == nil {
		caught.at = map[string]time.Time{}
	}
	caught.at[dataDir] = time.Now()
}

// found is a history file this catch-up resolved, to be read. mod and size are
// what it was when it was resolved: it can be written to before it is read.
type found struct {
	rd   reader
	root string
	file *File
	mod  time.Time
	size int64
}

// pending is what a reader gave from one file, kept until the read of that
// file succeeded: a read that fails half-way leaves the cursor where it was,
// and what it gave would be given again by the next one.
type pending struct {
	at time.Time
	k  Key
	c  Counts
}

// CatchUp brings the tally kept in dataDir up to what the CLIs' history holds
// now, and returns it with how much of the history it has read.
//
// **Every file is resolved before any is retired**, so that a file moved since
// the last catch-up keeps its cursor (Tally.Resolve) instead of being settled
// under its old path and read again as new under the new one: Codex moves a
// rollout when it archives it. Then the files are read newest first, under
// one deadline: what a view shows first is today's.
//
// **A file is retired only when it is gone from a root that listed.** A home
// that is not there for one catch-up (moved aside, on a volume not mounted,
// outside the container a view runs in) is not one whose transcripts were all
// deleted: settling every cursor under it would read each file again as new
// when it came back, on top of what it had counted, and the two could never
// be told apart again. Its cursors wait for it. A file pruned and later put
// back from a copy is read as new, which is rare.
//
// The tally comes back with an error wrapping ErrUnreadable when the one kept
// could not be read and was counted again from the history still there; the
// one that could not be read is kept aside (setAside). None comes back, with
// an error wrapping ErrNewer, when a newer rta wrote the one kept: it is left
// as it is, and nothing is counted.
func CatchUp(dataDir string, r Roots, o Options) (*Tally, Progress, error) {
	if o.Keep <= 0 {
		o.Keep = activity.DefaultRetention().Keep
	}
	if o.UsageKeep <= 0 {
		o.UsageKeep = config.DefaultUsageKeep
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.Every > 0 && caughtWithin(dataDir, o.Every) {
		t, err := Load(dataDir)
		if t == nil {
			return nil, Progress{}, err
		}
		return t, progressOf(t, true), err
	}
	release, err := lockTally(dataDir, lockWait)
	if err != nil {
		// A directory rta cannot write is the caller's to show: no catch-up
		// will ever finish there. Anything else is another catch-up's lock,
		// and is told by the error and not by a look at the lock file, which
		// the other one may have given back between the end of the wait and
		// the look.
		if verr := filelock.Unwritable(err); verr != nil {
			return nil, Progress{}, verr
		}
		t, err := Load(dataDir)
		if t == nil {
			return nil, Progress{}, err
		}
		p := progressOf(t, false)
		p.Busy = true
		return t, p, err
	}
	defer release()

	t, loadErr := Load(dataDir)
	if t == nil {
		return nil, Progress{}, loadErr
	}
	letGoOfMonths(dataDir, o.Now.Add(-o.UsageKeep))
	var deadline time.Time
	if o.Budget > 0 {
		deadline = time.Now().Add(o.Budget)
	}
	l := &listing{deadline: deadline}
	todo, unlisted := resolveAll(t, []source{
		{claudeReader{}, r.Claude},
		{codexReader{}, r.Codex},
		{copilotReader{}, r.Copilot},
		{statusLineReader{}, plans.TotalsDir(dataDir)},
	}, l)
	resolved := make(map[string]bool, len(todo))
	for _, f := range todo {
		resolved[f.file.Path] = true
	}
	t.Retire(func(path string) bool { return resolved[path] || under(path, unlisted) || !gone(path) })

	read := map[*File]bool{}
	names := projectNames{}
	unreadable := len(l.unseen)
	for _, f := range todo {
		if f.file.Offset >= f.file.Size {
			read[f.file] = true
			continue
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			continue
		}
		ok, err := readOne(t, f, names.of, deadline)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			unreadable++
		}
		read[f.file] = ok && (deadline.IsZero() || time.Now().Before(deadline))
	}
	t.Compact(o.Now, o.Keep, o.UsageKeep)
	// How far the reading stands is asked of the files found now, and only of
	// them: a cursor left partway in a home this catch-up was not given
	// (another CLAUDE_CONFIG_DIR) is not its to finish, and would hold the
	// count under 100% for good. Long stays every cursor's: what was skipped
	// there is still not counted.
	p := Progress{Unreadable: unreadable, cut: l.cut}
	for _, f := range t.Files {
		p.Long += f.Long
	}
	for _, f := range todo {
		p.Total += f.file.Size
		if read[f.file] {
			p.Read += f.file.Size
		} else {
			p.Read += min(f.file.Offset, f.file.Size)
		}
	}
	if t.Changed() {
		if errors.Is(loadErr, ErrUnreadable) {
			if err := setAside(dataDir); err != nil {
				return t, p, err
			}
		}
		err := Save(dataDir, t)
		var over *tooLarge
		if errors.As(err, &over) && settleOldest(t, todo, unlisted, l.unseen, over.size-largestTally/4*3, o.Now) {
			err = Save(dataDir, t)
		}
		if err != nil {
			return t, p, err
		}
	}
	if p.Done() {
		markCaught(dataDir)
	}
	if errors.Is(loadErr, ErrUnreadable) {
		return t, p, loadErr
	}
	return t, p, nil
}

// source is a reader and the root it lists the history files under.
type source struct {
	rd   reader
	root string
}

// openFor is how long after its last write a transcript is taken for one of a
// session that may be open, whose cursor is never let go of: a line its CLI
// writes next can be of a call made before that.
const openFor = 24 * time.Hour

// settleOldest makes t some bytes smaller by letting go of the cursors of the
// transcripts not written to for longest (Tally.LetGo), and says it let go of
// any.
//
// **The cursors go and not the oldest days.** They are what a tally grows with,
// one for every transcript on disk, and all one holds is where to go on
// reading: the totals a person sees are the same without it, where a day let go
// of is missing from every view that reaches back to it. A transcript written
// to again costs a reading from its start.
//
// Down to three quarters of what fits, so that this is not the work of every
// catch-up from here on. Only among the files this catch-up found, in the roots
// it listed whole, and read to the end they had when they were listed and no
// further: what is not known to be counted keeps its cursor, and so does one
// written to since, whose last calls are later than the time it would be let go
// of at. What it could not look at, unseen, has no cursor to keep, and LetGo is
// told of it.
func settleOldest(t *Tally, todo []found, unlisted, unseen []string, bytes int, now time.Time) bool {
	var read []found
	roots := map[string]bool{}
	for _, f := range todo {
		if slices.Contains(unlisted, f.root) {
			continue
		}
		roots[f.root] = true
		if f.file.Offset == f.size && f.mod.Before(now.Add(-openFor)) {
			read = append(read, f)
		}
	}
	slices.SortStableFunc(read, func(a, b found) int { return a.mod.Compare(b.mod) })
	var files []*File
	var before time.Time
	for _, f := range read {
		// Those written in the same second go together: before is kept in
		// seconds, and one left behind would be taken for counted by it.
		if bytes <= 0 && f.mod.Unix() >= before.Unix() {
			break
		}
		cursor, err := json.Marshal(f.file)
		if err != nil {
			break
		}
		bytes -= len(cursor) + 1
		before = time.Unix(f.mod.Unix()+1, 0)
		files = append(files, f.file)
	}
	if len(files) == 0 {
		return false
	}
	t.LetGo(files, before, slices.Collect(maps.Keys(roots)), unseen)
	return true
}

// asidePath is where setAside keeps the last tally Load could not read.
func asidePath(dataDir string) string {
	return filepath.Join(filepath.Dir(Path(dataDir)), "usage.json.unreadable")
}

// setAside moves a tally Load could not read to usage.json.unreadable, in
// place of any it had moved there before, so that the one counted again from
// the history is not written over it: what only it held, from transcripts
// deleted since, is lost to the views either way, and may still be got out of
// it by hand. The latest is what is kept; a tally that cannot be read at every
// catch-up is not the case this is for, since the one written in its place
// reads.
func setAside(dataDir string) error {
	err := os.Rename(Path(dataDir), asidePath(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// resolveAll resolves every history file the readers list, newest first, and
// says which roots it could not list whole: one that is not there, that failed
// to list, or whose listing l stopped. A file that cannot be looked at is left
// for the next catch-up, and is not retired either, since Retire asks the file
// system and not this list.
func resolveAll(t *Tally, sources []source, l *listing) (todo []found, unlisted []string) {
	for _, x := range sources {
		if x.root == "" {
			continue
		}
		if l.over() {
			unlisted = append(unlisted, x.root)
			continue
		}
		if _, err := os.Stat(x.root); err != nil {
			l.failed(x.root, err)
			unlisted = append(unlisted, x.root)
			continue
		}
		paths, err := x.rd.files(x.root, l)
		l.failed(x.root, err)
		if err != nil || l.over() {
			unlisted = append(unlisted, x.root)
			continue
		}
		for _, path := range paths {
			if l.over() {
				unlisted = append(unlisted, x.root)
				break
			}
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				l.failed(path, err)
				continue
			}
			f, _, err := t.Resolve(x.rd.cli(), path, info, headOfPath(path))
			if err != nil {
				l.failed(path, err)
				continue
			}
			if f == nil {
				continue
			}
			todo = append(todo, found{rd: x.rd, root: x.root, file: f, mod: info.ModTime(), size: info.Size()})
		}
	}
	slices.SortStableFunc(todo, func(a, b found) int { return b.mod.Compare(a.mod) })
	return todo, unlisted
}

// under says path is in one of the directories dirs.
func under(path string, dirs []string) bool {
	for _, d := range dirs {
		if strings.HasPrefix(path, filepath.Clean(d)+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// readOne reads f from its cursor into t, and says the read succeeded, with
// the error that stopped one that did not. What it read is kept only then,
// and only when the file is still the one the cursor is for: a file replaced
// since it was resolved is no error, and is resolved again by the next
// catch-up.
func readOne(t *Tally, f found, project func(string) string, deadline time.Time) (bool, error) {
	h, err := os.Open(f.file.Path)
	if err != nil {
		return false, err
	}
	defer func() { _ = h.Close() }()
	info, err := h.Stat()
	if err != nil {
		return false, err
	}
	if dev, ino := identity(info); dev != f.file.Dev || ino != f.file.Ino || info.Size() < f.file.Offset {
		return false, nil
	}
	var adds []pending
	var refusals []Refusal
	s := sink{
		add:       func(at time.Time, k Key, c Counts) { adds = append(adds, pending{at, k, c}) },
		refuse:    func(r Refusal) { refusals = append(refusals, r) },
		root:      f.root,
		project:   project,
		longAbove: LongAbove,
	}
	next, long, state, err := f.rd.read(h, f.file, s, deadline)
	if err != nil {
		return false, err
	}
	for _, a := range adds {
		if a.at.Unix() < f.file.From {
			continue
		}
		t.Add(f.file.ID, a.at, a.k, a.c)
	}
	for _, r := range refusals {
		t.Refuse(r)
	}
	t.Advance(f.file, next, long, state)
	return true, nil
}

func headOfPath(path string) Head {
	return func(n int) (uint32, error) {
		f, err := os.Open(path)
		if err != nil {
			return 0, err
		}
		defer func() { _ = f.Close() }()
		return HeadOf(f)(n)
	}
}

// progressOf is how much of what t knows of was read: all of it, or as far
// as each cursor stands.
func progressOf(t *Tally, all bool) Progress {
	var p Progress
	for _, f := range t.Files {
		p.Total += f.Size
		p.Long += f.Long
		if all {
			p.Read += f.Size
		} else {
			p.Read += min(f.Offset, f.Size)
		}
	}
	return p
}

// projectNames is the project of each working directory a catch-up meets,
// named as rta's record names a session's (hook.ProjectRoot): the repository
// it is in, or the directory itself. A transcript names its directory on
// every line, and looking for a .git above it once is enough.
type projectNames map[string]string

func (p projectNames) of(cwd string) string {
	if cwd == "" {
		return ""
	}
	if root, ok := p[cwd]; ok {
		return root
	}
	root := hook.ProjectRoot(cwd)
	p[cwd] = root
	return root
}
