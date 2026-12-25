package plans

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/inorder"
)

// refresh is how long an unchanged snapshot goes before it is written again.
// A status line runs on every message, and the figures mostly hold between
// two of them, so most runs write nothing; but a snapshot never rewritten
// would read as an hour old while its CLI confirmed it a minute ago, and its
// age is what tells a person whether to trust it.
const refresh = time.Minute

// largestSnapshot is the most of a snapshot file that is read: a few windows
// take a few hundred bytes, and a file far larger is not one rta wrote.
const largestSnapshot = 64 << 10

// samePeriod is how far apart two reset times of one window may be and still
// name the same period: a CLI works its reset out afresh on each answer, and
// rounds it.
const samePeriod = time.Minute

// Save keeps s as its CLI's latest snapshot, and says whether it wrote.
//
// Every session of an account saves into the one snapshot, and a session's
// figures are as of its own last answer: one left open an hour still draws
// its line, with the figures it had an hour ago. So a window's figure is
// taken from s only when it is not older than the one kept — from a later
// period, or from the same period and as much used or more, since within a
// period a share used only grows — and a reading that brings nothing newer
// writes nothing, so that the snapshot's age stays that of the figures. A
// window counted by what is left takes the new figure: a balance can be
// topped up.
//
// A window s lacks is kept when it has reset since: Claude Code drops a
// window from its payload once it resets, and forgetting it there would leave
// the views nothing to say about it, where "reset since 16:40" is the truth.
// One that disappears before its reset is dropped only when the session that
// reported it stops sending it: the CLI stopped metering it (an API key
// instead of a subscription), and an old figure for it would be a guess. Any
// other session's payload lacking it is only older.
//
// The file is replaced whole, so two status lines saving at once leave one
// of the two snapshots and never a mix.
func Save(dataDir string, s Snapshot, now time.Time) (bool, error) {
	s.V = 1
	s.Windows = slices.Clone(s.Windows) // merged and sorted below, and the caller's own
	for i := range s.Windows {
		s.Windows[i].Session = s.Session
	}
	path := snapshotPath(dataDir, s.CLI, s.Root)
	old, found := readSnapshot(path)
	if found {
		merged, newer := merge(old.Windows, s.Windows, s.Session, now)
		if !newer {
			return false, nil
		}
		s.Windows = merged
		if sameWindows(old.Windows, s.Windows) && old.Plan == s.Plan && now.Sub(old.At) < refresh {
			return false, nil
		}
	}
	inorder.By(s.Windows, func(a, b Window) int { return rank(a.Name) - rank(b.Name) })
	data, err := json.Marshal(s)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(activity.StateDir(dataDir), 0o700); err != nil {
		return false, err
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// Load is every CLI's latest snapshot, by CLI and then configuration root. A
// file that does not read is skipped: one bad snapshot must not hide the
// others.
func Load(dataDir string) ([]Snapshot, error) {
	entries, err := os.ReadDir(activity.StateDir(dataDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Snapshot
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(n, "plan-") || filepath.Ext(n) != ".json" {
			continue
		}
		if s, ok := readSnapshot(filepath.Join(activity.StateDir(dataDir), n)); ok {
			out = append(out, s)
		}
	}
	inorder.By(out, func(a, b Snapshot) int {
		if c := strings.Compare(a.CLI, b.CLI); c != 0 {
			return c
		}
		return strings.Compare(a.Root, b.Root)
	})
	return out, nil
}

// snapshotPath is where a CLI's snapshot for one configuration root is kept,
// in the state directory the record's pruning already ages: the root is a
// path of the person's and may hold anything, so the name is a digest of it.
func snapshotPath(dataDir, cli, root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(activity.StateDir(dataDir), "plan-"+cli+"-"+hex.EncodeToString(sum[:8])+".json")
}

func readSnapshot(path string) (Snapshot, bool) {
	data, err := atomicfile.ReadCapped(path, largestSnapshot)
	if err != nil {
		return Snapshot{}, false
	}
	var s Snapshot
	if json.Unmarshal(data, &s) != nil || s.V != 1 {
		return Snapshot{}, false
	}
	return s, true
}

// merge is the windows kept when session's reading (got) meets the kept ones
// (old), by the rules Save gives, and whether the reading brought anything
// not older than what was kept: a figure taken, or a window dropped.
func merge(old, got []Window, session string, now time.Time) ([]Window, bool) {
	var out []Window
	newer := false
	for _, n := range got {
		i := slices.IndexFunc(old, func(o Window) bool { return o.Name == n.Name })
		if i < 0 || !older(n, old[i]) {
			out = append(out, n)
			newer = true
			continue
		}
		out = append(out, old[i])
	}
	for _, o := range old {
		if slices.ContainsFunc(got, func(n Window) bool { return n.Name == o.Name }) {
			continue
		}
		if o.StateAt(now) == StateResetSince || o.Session != session {
			out = append(out, o)
			continue
		}
		newer = true
	}
	return out, newer
}

// older says whether n is an older figure of the window o was kept for. A
// window either has no reset time to tell its periods apart by is taken as
// it comes.
func older(n, o Window) bool {
	if n.Resets.IsZero() || o.Resets.IsZero() {
		return false
	}
	switch d := n.Resets.Sub(o.Resets); {
	case d < -samePeriod:
		return true
	case d > samePeriod:
		return false
	}
	return n.Used != nil && o.Used != nil && *n.Used < *o.Used
}

// sameWindows says whether two sets of windows say the same thing to a
// person: a tenth of a percent is the finest a view prints.
func sameWindows(a, b []Window) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		i := slices.IndexFunc(b, func(y Window) bool { return y.Name == x.Name })
		if i < 0 {
			return false
		}
		y := b[i]
		if x.Label != y.Label || !x.Resets.Equal(y.Resets) || x.Minutes != y.Minutes ||
			!sameFigure(x.Used, y.Used) || !sameFigure(x.Left, y.Left) {
			return false
		}
	}
	return true
}

func sameFigure(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return math.Round(*a*10) == math.Round(*b*10)
}

// rank orders the windows a person reads shortest first, the way each CLI
// lists them; a window rta does not know goes after, in the order it came.
func rank(name string) int {
	if i := slices.Index([]string{"five_hour", "primary", "seven_day", "secondary", "spend_limit"}, name); i >= 0 {
		return i
	}
	return 100
}
