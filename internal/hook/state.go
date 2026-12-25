package hook

// This file keeps, per session, what the rule of two needs before a call:
// whether the session took in untrusted input since the person last let a
// send through, and whether it touched a secret. The hook answering before a
// call is a new process each time, with a second to answer in, so it reads
// this and not the session's whole record; the record is what the state is
// rebuilt from when there is none.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/inorder"
)

// stateVersion is the shape of a state file. One of another shape is read as
// none, and rebuilt from the record.
const stateVersion = 3

// What a state file may hold, and how long its lock waits.
const (
	// maxState is far over what a state holds: two legs and a few open
	// asks. A larger file is nothing the hooks wrote, and is read as none.
	maxState = 64 << 10
	// maxAsked is how many unanswered asks a state keeps, newest first, and
	// askedFor how long: an ask the person refused never has a result to
	// close it.
	maxAsked = 64
	askedFor = 24 * time.Hour
	// maxGiven is how many once-a-session words a state remembers saying:
	// more files and programs than a session touches. Past it the oldest
	// is forgotten, and said again if it comes up again.
	maxGiven = 256
	// stateLease is how long a lock nobody renews holds the state. Its
	// holder renews it while it lives, so this is only how long a hook the
	// CLI killed while it held the lock keeps every later one waiting —
	// each of which answers with no opinion until then.
	stateLease = 2 * time.Second
	stateRetry = 5 * time.Millisecond
)

// Leg is one call that gave a session a leg of the rule of two: what it was,
// and when its result came back.
type Leg struct {
	Kind    string    `json:"kind"`
	Subject string    `json:"subject,omitempty"`
	At      time.Time `json:"at"`
}

// State is what the rule of two knows of a session before its next call.
type State struct {
	V int `json:"v"`
	// Print is the configuration's fingerprint when Rules were read from it
	// (config.Fingerprint): they are read again only when it changes.
	Print string           `json:"print,omitempty"`
	Rules config.HookRules `json:"rules"`
	// Unread is the fingerprint of a configuration found not to read since then,
	// so that a call over the same bytes does not parse them to find it again, or
	// unopened; "" while it reads.
	Unread string `json:"unread,omitempty"`
	// Untrusted is the first untrusted input since Yes, and Secret the first
	// secret the session touched. A yes clears the one and not the other:
	// the person let a send through for what the session had read by then,
	// and the secret is still in the agent's context.
	Untrusted *Leg `json:"untrusted,omitempty"`
	Secret    *Leg `json:"secret,omitempty"`
	// Yes is when an asked call last came back, which is the person having
	// said yes to it.
	Yes time.Time `json:"yes,omitzero"`
	// Asked are the calls asked about whose result has not come back, by
	// askKey.
	Asked map[string]Leg `json:"asked,omitempty"`
	// Given are the words a rule says once a session that this session was
	// told, by givenKey, and when.
	Given map[string]time.Time `json:"given,omitempty"`
	// Servers is what the rta servers the session's CLI starts offer, read
	// the first time a nudge asks (serves); nil until then.
	Servers *Served `json:"servers,omitempty"`
}

// givenKey is the mark of a rule's words on what — a call, a program — in a
// state: a digest, since a call may be long, and none of its text past the line
// the record keeps is written down.
func givenKey(rule, what string) string {
	sum := sha256.Sum256([]byte(what))
	return rule + ":" + hex.EncodeToString(sum[:8])
}

// wasGiven says whether the session was told rule's words on what.
func (s *State) wasGiven(rule, what string) bool {
	_, ok := s.Given[givenKey(rule, what)]
	return ok
}

// give keeps the mark key as said at at, forgetting the oldest past maxGiven.
func (s *State) give(key string, at time.Time) {
	if s.Given == nil {
		s.Given = map[string]time.Time{}
	}
	s.Given[key] = at
	for len(s.Given) > maxGiven {
		oldest := ""
		for k, t := range s.Given {
			if oldest == "" || t.Before(s.Given[oldest]) || (t.Equal(s.Given[oldest]) && k < oldest) {
				oldest = k
			}
		}
		delete(s.Given, oldest)
	}
}

// askKey is how an ask is paired with the result of its call: the call's id,
// and what the call is like for a CLI that names none (Copilot CLI), whose
// result is the next one of the same tool on the same subject that touched
// the same. The subject is a line of the call: a script that sends and one
// that does not may start alike, and the second having run is no yes to the
// first.
func askKey(e activity.Event) string {
	if e.Call != "" {
		return e.Call
	}
	return e.Tool + "\x00" + e.Subject + "\x00" + e.Touched
}

// Observe takes a result into the state, r being what its call reached for
// (JudgeCall). The result of an asked call is the person's yes: it ran. What
// the call brought back counts after that yes, so a send that also read a
// page leaves the session holding untrusted input again.
func (s *State) Observe(e activity.Event, r Reach) {
	if _, asked := s.Asked[askKey(e)]; asked {
		delete(s.Asked, askKey(e))
		s.Yes = e.At
		s.Untrusted = nil
	}
	leg := &Leg{Kind: e.Kind, Subject: e.Subject, At: e.At}
	if r&Untrusted != 0 && s.Untrusted == nil {
		s.Untrusted = leg
	}
	if r&Secret != 0 && s.Secret == nil {
		s.Secret = leg
	}
}

// statePath is where a session's state is kept. The session's id is the
// CLI's to choose and may hold anything, so the name is a digest of it.
func statePath(dataDir, cli, session string) string {
	sum := sha256.Sum256([]byte(session))
	return filepath.Join(activity.StateDir(dataDir), cli+"-"+hex.EncodeToString(sum[:8])+".json")
}

// updateState is f applied to a session's state under its lock, and the
// state written back whole. found is false for a state never written, or one
// that does not read as this version's: f then builds it. wait bounds how long
// the lock is waited for, and an error from f writes nothing.
func updateState(dataDir, cli, session string, wait time.Duration, f func(s *State, found bool) error) error {
	path := statePath(dataDir, cli, session)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	release, err := filelock.Acquire(path+".lock", stateLease, stateRetry, wait)
	if err != nil {
		return err
	}
	defer release()
	s, found := readState(path)
	if !found {
		s = State{}
	}
	if err := f(&s, found); err != nil {
		return err
	}
	s.V = stateVersion
	s.forgetOldAsks(time.Now())
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}

// forgetOldAsks drops the asks older than askedFor, and the oldest past
// maxAsked.
func (s *State) forgetOldAsks(now time.Time) {
	maps.DeleteFunc(s.Asked, func(_ string, l Leg) bool { return now.Sub(l.At) > askedFor })
	if len(s.Asked) <= maxAsked {
		return
	}
	keys := slices.Collect(maps.Keys(s.Asked))
	inorder.By(keys, func(a, b string) int { return s.Asked[b].At.Compare(s.Asked[a].At) })
	for _, k := range keys[maxAsked:] {
		delete(s.Asked, k)
	}
}

// readState is the state at path, and false for anything that is not one the
// hooks wrote: no file, a link — never followed, since the directory is one
// an agent's tools can write to — something that is not a regular file, one
// larger than maxState, or one that does not decode as this version.
func readState(path string) (State, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return State{}, false
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return State{}, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxState+1))
	if err != nil || len(data) > maxState {
		return State{}, false
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil || s.V != stateVersion {
		return State{}, false
	}
	return s, true
}

// The window a reveal's row may be stamped in, around the result of the call
// that revealed: rta stamps it as it answers, before the result reaches the
// CLI, and a row's time is cut to the second.
const (
	revealLead = 10 * time.Second
	revealLag  = 2 * time.Second
)

// revealFor is whether rta's record holds a reveal by tool for a result at
// at: the nearest row of that tool in the window that no earlier result took,
// which it then marks as taken.
func revealFor(rows []agentlog.Brief, used map[int]bool, tool string, at time.Time) bool {
	best := -1
	var gap time.Duration
	for i, row := range rows {
		if used[i] || !row.Revealed || row.Tool != tool || row.At.Before(at.Add(-revealLead)) || row.At.After(at.Add(revealLag)) {
			continue
		}
		d := row.At.Sub(at)
		if d < 0 {
			d = -d
		}
		if best < 0 || d < gap {
			best, gap = i, d
		}
	}
	if best < 0 {
		return false
	}
	used[best] = true
	return true
}
