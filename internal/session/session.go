// Package session is which MCP servers are open right now, and under what
// name.
//
// The agent ledger answers "what did an agent do"; it cannot answer "is an
// agent even attached", and that is the question behind every report of
// "I never see any traffic". A client that is connected and has not chosen
// an rta tool yet, a client that was registered for one directory and
// started in another, and a server writing its record to a different data
// directory than the one the TUI reads all look identical from the ledger:
// nothing. This package makes the first of those visible so the others can
// be told apart from it.
//
// One file per server process, written when a client completes the MCP
// handshake, kept fresh while the server runs, and removed when it exits. It
// is presence, not audit, so it is a plain JSON file and not a link in the hash
// chain. One thing is decided on it, and only towards keeping: a stored plugin
// build a record names is not taken out of the store (plugindist, builds).
//
// # Liveness is a heartbeat, not a pid
//
// A server that dies without cleaning up leaves its file behind, and List
// has to tell that from a server that is simply quiet. Asking the OS whether
// the recorded pid still exists answers instantly and answers wrong often
// enough to matter: pids are reused, so a recycled number makes a dead
// session read as live for as long as the file sits there — which on the one
// screen an operator checks to answer "is anything even attached" is the
// failure that costs the most. It also took two platform-specific files to
// ask, one of which could only really answer "does a handle open".
//
// So an open server touches its own file every Beat, and List disbelieves
// anything older than stale. The cost is bounded and stated: a crashed
// server can linger for up to stale before it disappears. The benefit is
// that a live server is one that said so recently, which is the actual
// question, on every platform, in one file.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
)

// Record is one open server.
type Record struct {
	// ID is the short identifier this server stamps on every ledger entry
	// it writes, which is what lets `rta agent log --session` find the
	// calls of one client among several started under the same --as name.
	ID string `json:"id"`
	// Agent is the --as name, the operator's word; Client is what the client
	// announced about itself in the handshake — the same pair, with the same
	// trust in each, as the ledger keeps.
	Agent  string    `json:"agent,omitempty"`
	Client string    `json:"client,omitempty"`
	Since  time.Time `json:"since"`
	// PID is recorded for a person reading the file or hunting a process.
	// Nothing decides on it — see the package comment on why liveness is a
	// heartbeat instead.
	PID int `json:"pid"`
	// Dir is where the server was started, which for a client that
	// registers rta per project is the project.
	Dir string `json:"dir,omitempty"`
	// Version is the build this server is running, which is not always the
	// build the operator has installed.
	//
	// **A process keeps the code it started with, and these are long-lived.**
	// A Claude Code window holds its server open for days, so `rta upgrade`
	// replaces the binary underneath a server that goes on answering calls
	// by the old rules. Every other surface — `grant list`, `doctor`, the
	// TUI — is a fresh process reading the current build, so the two can
	// disagree about the same file with nothing on screen to say so: a grant
	// the file authorizes, listed as healthy, refused by a server whose
	// notion of the connection predates it, under the same sentence a call
	// with no grant at all gets. Recorded so the surfaces a person reads can
	// name the difference instead of leaving them to re-issue a grant they
	// already had.
	//
	// Empty on a record written before this field existed, which is itself
	// the answer it would have given: that server is running something older
	// than the build that would have recorded it.
	Version string `json:"version,omitempty"`
	// Plugins is the external plugins this server offers a tool of, by
	// namespace, each with the digest of the build it started with, and Guard is
	// the grant guard it started under (guard.Standing).
	//
	// **Both are fixed at the start for the reason Version is, and go stale the
	// same silent way.** A plugin upgraded since is another artifact, and a grant
	// issued now is bound to that one: listed healthy, and refused by a server
	// that still answers with the old one under the words an ungranted call gets.
	// A guard turned off since has such a server refuse every call that needs a
	// grant, whatever is issued (guard.Pin).
	//
	// The digest is whole, because what it is compared with is the one in a
	// grant. The guard is the fingerprint its status shows and not the digest a
	// Pin compares: that one is wide so that nobody finds a second key for it,
	// and nothing is decided here. Anything that runs as the operator can write
	// this file, so it chooses words on a screen, and which old builds keep their
	// place on the disk, and no more.
	//
	// Guard is empty on a record from before the field existed. What that server
	// started with is not known, and nothing is said of it but its build.
	Plugins map[string]string `json:"plugins,omitempty"`
	Guard   string            `json:"guard,omitempty"`
	// Holds says that this server holds the plugin builds it opened, and lets go
	// of them when it ends however it ends (pluginhost, holdStored). A server
	// from before there was a hold does not say it, and then its record is all
	// that speaks for its builds.
	Holds bool `json:"holds,omitempty"`
	// Ledger is the record this server writes to, so a mismatch with the
	// one the TUI reads is visible from the TUI's side.
	Ledger string `json:"ledger,omitempty"`
	// Consent says whether this server parks a call that needs a grant
	// nobody issued, or refuses it; Roots is where its path arguments are
	// confined. Both are the server's own flags, recorded so the screen an
	// operator opens to ask "why did that call not park" can answer without
	// a trip to the client's config file.
	Consent bool     `json:"consent,omitempty"`
	Roots   []string `json:"roots,omitempty"`
}

// namesShown and longestName bound what Named takes from a record: enough to
// act on, on a line of a page. A name rta takes for an agent is at most as long
// as that (grant.MaxAgentName), so only a record rta did not write is cut.
const (
	namesShown  = 3
	longestName = 64
)

// Named is a server as a line about it names it: "claude (pid 17188)", and with
// what else the line is about inside the parentheses, the first few of them and
// how many more there are.
//
// Every surface that points at a server names it with this, so that the pid an
// operator reads in one is found in the other. Each name is shown as one read
// off a disk is (textclean.Name): a record is a file any program can write, and
// a line break in it would start a line of the page that reads as rta's own.
func (r Record) Named(about ...string) string {
	who := "unnamed"
	if r.Agent != "" {
		who = shown(r.Agent)
	}
	parts := make([]string, 0, namesShown+1)
	for _, name := range about[:min(len(about), namesShown)] {
		parts = append(parts, shown(name))
	}
	if more := len(about) - namesShown; more > 0 {
		parts = append(parts, fmt.Sprintf("%d more", more))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s (pid %d)", who, r.PID)
	}
	return fmt.Sprintf("%s (pid %d, %s)", who, r.PID, format.And(parts))
}

func shown(name string) string { return textclean.Name(format.Clip(name, longestName)) }

func Dir() string { return filepath.Join(paths.Data(), "sessions") }

// self is the build this process is running, recorded once when the command
// tree is built.
//
// Package state, for the reason internal/app's own `installed` documents: it
// is fixed at startup, and the surfaces that need it — the doctor
// capability, `grant allow` — are reached through the registry with a
// request and nothing else, so threading a version to them would be a wide
// change for a narrow need. Empty is the right zero: OtherBuilds says
// nothing at all, which is what a comparison with no second operand should
// do.
var self string

// SetSelf records the build this process is running.
func SetSelf(v string) { self = v }

// Self is that build, empty when nobody recorded one.
func Self() string { return self }

// OtherBuilds is every open server running something other than version,
// and nothing when version is empty.
//
// **Because a process keeps the code it started with.** A client holds an
// rta server open for days, so `rta upgrade` — or a `go install` while
// developing — replaces the binary underneath servers that go on answering
// calls by the old rules, while every surface a person reads is a fresh
// process on the new build. The two then disagree about the same files with
// nothing saying so, and the disagreement that costs the most is silent by
// design: a grant issued against a connection an old server never knew is
// listed healthy everywhere a person looks and refused by that server under
// the sentence an ungranted call gets.
//
// The comparison is the build string itself, so it is exact — no version
// arithmetic, nothing inferred from file times, and nothing said on the
// ordinary case where every server is current. A record with no version
// predates the field, which makes it older still.
func OtherBuilds(version string) []Record {
	if version == "" {
		return nil
	}
	open, err := List()
	if err != nil {
		return nil
	}
	var out []Record
	for _, r := range open {
		if r.Version != version {
			out = append(out, r)
		}
	}
	return out
}

func path(id string) string { return filepath.Join(Dir(), id+".json") }

// recordName is what path makes of an ID of NewID's. List removes what is forgotten, and
// only what has such a name is a record of rta's.
var recordName = regexp.MustCompile(`^[0-9a-f]{8}\.json$`)

// NewID is eight hex characters from the system's randomness: short enough
// to type after --session, and not derived from the pid, which the OS reuses.
func NewID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(b[:])
}

// Beat is how often an open server refreshes its record, and stale is how
// long List keeps believing one that has not. Three beats of slack, so an
// ordinary scheduling hiccup on a loaded machine never evicts a live server.
//
// forgotten is how old a record is before List removes its file. **Not stale: a
// machine that slept wakes with every record as old as the sleep was long, and
// each server beats again within thirty seconds.** A list that came first, and a
// screen that is open lists every few seconds, removed the records of servers
// that were still there, and since a beat does not make a record again (Touch)
// they were on no page until their clients started them anew.
const (
	Beat      = 30 * time.Second
	stale     = 3 * Beat
	forgotten = 7 * 24 * time.Hour
)

// Touch refreshes this server's record so List keeps counting it. A record
// that is gone is not recreated: End removed it, or an operator cleared the
// directory, and either way this server is on its way out.
func Touch(id string) error {
	if id == "" {
		return nil
	}
	now := time.Now()
	err := os.Chtimes(path(id), now, now)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Start records this server as open.
func Start(r Record) error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path(r.ID), body, 0o600)
}

// End removes the record. A missing file is not an error: End runs on every
// exit path and the file may never have been written.
func End(id string) error {
	if id == "" {
		return nil
	}
	err := os.Remove(path(id))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// maxRecord is larger than any record rta writes, which is a kilobyte or two
// and under a hundred bytes more for each plugin installed. Several screens read
// every record, some of them every few seconds, so one that something else wrote
// is not to cost what it likes.
const maxRecord = 256 << 10

// List is every server open right now, oldest first. A record nobody has
// touched within stale is not one, so a crash never leaves a ghost agent on the
// dashboard, and its file goes once it is forgotten.
func List() ([]Record, error) {
	open, _, err := Records()
	return open, err
}

// Records is List and, apart from it, the records that are silent and not yet
// forgotten: of servers that were killed, and for the first seconds after the
// machine woke of every server that is open.
func Records() (open, silent []Record, err error) {
	entries, err := os.ReadDir(Dir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := filepath.Join(Dir(), e.Name())
		// The heartbeat is the file's own modification time, so keeping a
		// record fresh costs one Chtimes rather than a rewrite of the JSON
		// every half minute — and a reader that cannot stat it is a reader
		// that cannot read it either.
		info, err := e.Info()
		if err != nil {
			continue
		}
		age := time.Since(info.ModTime())
		if age > forgotten {
			if recordName.MatchString(e.Name()) {
				_ = os.Remove(p)
			}
			continue
		}
		body, err := atomicfile.ReadCapped(p, maxRecord)
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(body, &r) != nil || r.ID == "" {
			if recordName.MatchString(e.Name()) {
				_ = os.Remove(p)
			}
			continue
		}
		if age > stale {
			silent = append(silent, r)
			continue
		}
		open = append(open, r)
	}
	sort.Slice(open, func(i, j int) bool { return open[i].Since.Before(open[j].Since) })
	return open, silent, nil
}
