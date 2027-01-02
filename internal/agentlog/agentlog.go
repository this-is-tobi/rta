// Package agentlog is the record of what agents did with rta: one line per
// call arriving over MCP, chained so that an edited or missing line is
// visible.
//
// Only the network surfaces are recorded: calls arriving over MCP, and the
// remote operator channel's mutations — a revoked or issued grant, an
// answered consent, a lock placed or lifted — because those change the
// authority every other line is read against, and "who changed it" is the
// first question an incident review asks of this file. The operator's own
// CLI and TUI calls are not recorded — this answers "what happened while I
// was away", and mixing in the commands the operator typed themselves
// would double the file and blur the only question it exists to answer.
// The channel's reads stay off the record for the polling reason: a
// watching dashboard asks for status every few seconds, and recording
// polls would churn real history out of retention.
//
// The chain's threat model is internal/seal's: a line written without the
// key cannot be made to verify, and a line removed or a file cut short
// shows, and it stops nothing running at the operator's own uid that
// reads the key and rewrites the whole record. A confined plugin is denied
// this directory outright, reads and writes (pluginhost's deny set), so the
// writes the chain shows are the ones made without the key from outside
// that sandbox: a plugin off macOS, an agent's own shell, a script, all at
// the operator's uid, and an accident. Removing lines is the edit that
// needs no key, and the end mark below is what makes it show. That is
// tamper-evidence, never proof against a determined local attacker — and
// saying so is the point, because a log that claims more than it delivers
// is worse than no log.
//
// # Rotation, and why the chain survives it
//
// The record is a series of files, not one: `agent-log.jsonl` is the one
// being written, and `agent-log.00001.jsonl` upward are the ones already
// full. Sequence numbers never restart and the first entry of a new file
// carries the last entry's seal from the file before it, so the chain runs
// through the whole series exactly as it ran through one file.
//
// Dropping the oldest file is the part that needs care, because a deleted
// segment and a deleted *line* leave the same evidence — a gap — and one of
// those is rta's own retention while the other is what this file exists to
// catch. So a segment is never simply removed: its last entry's sequence
// and seal are written first to `agent-log-retired.jsonl` as a sealed
// anchor, which is what a later verification links the surviving chain
// back to. History rta dropped on purpose verifies; history somebody else
// dropped does not.
//
// # Where the record ends
//
// A chain shows an edited line and a line removed from the middle, and on
// its own it shows nothing at all about lines removed from the *end*: a
// truncated file is a shorter file that still verifies, which would let
// anything that can delete a line erase a trail by deleting rather than by
// writing. So the last entry's sequence and seal are also kept in
// `agent-log-head.json`, sealed under the same key. Rolling the record back
// now means forging that too, and forging it needs the key. And the call
// after a cut does not move the mark back to where the
// cut left the record: it writes the mark it found into its own sealed
// entry (Entry.Cut), so the truncation stays visible after it.
//
// # Which files are the record
//
// Rotation and retention were driven by asking the directory which files
// matched `agent-log.NNNNN.jsonl`, and that made the retention policy
// something anybody who could create a file could drive. Creating a file is
// the cheapest write there is, and the naming scheme is in this source, so a
// writer without the key — the whole threat model above — could plant eight
// files under unused numbers, watch the next rotation count far too many
// segments, and have rta retire the oldest, which are the real ones. Each was
// anchored on the way out, so afterwards the record verified clean and
// reported the loss as rta's own retention: history erased, and the erasure
// laundered through the mechanism built to tell the two apart. The same write
// aimed at a low number instead stopped the record being written at all,
// because a segment whose last entry cannot be read failed retire, and retire
// runs inside Append.
//
// So the answer is sealed rather than observed. The high-water mark carries
// the highest segment number rta has ever rolled, and a file numbered above
// it was not written by rta. Below it, a name rta did once use, the question
// is answered by content instead: a file holding no readable entry is not
// counted toward retention and is never deleted — not counted, so it cannot
// push a real segment out; never deleted, because the anchor that would
// record its retirement is derived from the entry that cannot be read, and a
// segment removed without an anchor is the gap all of this exists to notice.
package agentlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/callargs"
	"github.com/this-is-tobi/rta/internal/clock"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/seal"
	"github.com/this-is-tobi/rta/internal/textclean/glyph"
	"github.com/this-is-tobi/rta/pkg/format"
)

const (
	file        = "agent-log.jsonl"
	keyFile     = "agent-log.key"
	retiredFile = "agent-log-retired.jsonl"
	headFile    = "agent-log-head.json"
	// maxLine bounds one entry, so a capability with enormous arguments
	// cannot write a line nothing will read back.
	maxLine = 16 << 10
	// maxField bounds one string field of an entry that is already over
	// maxLine — enough for any message a person reads, and ten of them
	// still fit the line.
	maxField = 1 << 10
	// tailWindow is how much of a file's end is read to find its last
	// entry. Entries are a few hundred bytes; this is generous.
	tailWindow = 64 << 10
	// The file lock's three durations, named because their order is easy to
	// read wrong: the second version of this call passed 30s expecting it to
	// be the timeout, and it is the staleness threshold — the timeout was
	// the 3s at the end, which is what a burst then blew through.
	lockStale   = 15 * time.Second
	lockRetry   = 5 * time.Millisecond
	lockTimeout = 10 * time.Second
)

// appendMu serializes appends inside this process.
//
// The file lock is for the other `rta mcp serve` processes sharing a data
// directory, and it is a spin with a sleep between tries — fine for the two
// or three waiters it was built for, and hopeless as a queue. The go-sdk
// dispatches every tools/call in its own goroutine, so a pipelined burst
// put hundreds of goroutines on that spin at once: they drained at roughly
// one per retry interval and the rest timed out, which cost 241 of 300
// calls their place in the record while the chain went on reporting itself
// whole. A mutex makes the queue a queue, and leaves exactly one goroutine
// per process contending for the file.
var appendMu sync.Mutex

// missed counts the calls this process could not write down.
//
// A dropped append leaves no gap to find: sequence numbers come from the
// last entry actually written, so the record simply closes over the
// absence. The count rides on the next entry that does get written, which
// is the difference between a log that lost something and a log that says
// so.
var missed atomic.Int64

// The retention policy, as two numbers.
//
// maxSegment is how big the file being written grows before it is rolled
// aside: at roughly 300 bytes a call, some 28,000 calls — small enough that
// reading one segment back is instant, large enough that a busy day does
// not produce a directory listing. keepSegments is how many full files are
// kept beside it, so the record settles at about 64 MB.
//
// Retention is a policy and this is a default, but a default is what almost
// everybody runs: the pair is chosen so that a machine left alone for a
// year holds a bounded amount of somebody's command history rather than an
// unbounded one. What is dropped is said out loud — `rta doctor` and `rta
// agent log --detail` both report how much history has been retired and
// when — because a log that quietly forgets is a log somebody will trust
// for the period it no longer covers.
//
// Variables rather than constants so the tests can drive a rotation without
// writing sixty-four megabytes to do it. Nothing outside this package
// writes to them.
var (
	maxSegment   int64 = 8 << 20
	keepSegments       = 7
)

// Outcome is what happened to a call, from the operator's point of view.
type Outcome string

const (
	// Ran: the handler ran and returned a view.
	Ran Outcome = "ran"
	// Failed: the handler ran and returned an error — the call was allowed,
	// the work did not succeed.
	Failed Outcome = "failed"
	// Refused: a gate would not let the call through. Reason carries which
	// one, and Auth carries where in the stack it stood: blocked means the
	// call never cleared the authority gate, while open or grant on a
	// refused row means authority allowed it and the handler's own policy
	// gate (a localOnly capability probed over MCP, a credential-minting
	// verb refusing agents) still said no.
	Refused Outcome = "refused"
)

// Authorization is how a call came to be allowed, which is the column an
// operator reads down when they want to know what they consented to.
type Authorization string

const (
	// Open: the capability needed no grant (a plain read).
	Open Authorization = "open"
	// Standing: an existing grant covered it.
	Standing Authorization = "grant"
	// Live: the operator answered a parked request.
	Live Authorization = "approved"
	// Denied: the operator answered, and the answer was no.
	Denied Authorization = "declined"
	// Blocked: refused before any question could be asked.
	Blocked Authorization = "blocked"
	// Operator: a roster-enrolled operator's signed call over the remote
	// channel — authorized by enrollment and an ed25519 signature, never by
	// a grant. Rows carrying it are the channel's mutations; Credential
	// names which key, in the same operator:<label> form grants and locks
	// attribute themselves with.
	Operator Authorization = "operator"
)

// Entry is one recorded call.
//
// Field order is the order they are written in; the JSON is what an
// operator greps, so it stays readable rather than compact.
type Entry struct {
	Seq  int64     `json:"seq"`
	At   time.Time `json:"at"`
	Cap  string    `json:"capability"`
	Tool string    `json:"tool,omitempty"`
	// Records are the records this call named — its Scope's values and
	// ScopeAlso's, the strings a grant is compared with byte for byte, which
	// the grant gate judges when it judges the call at all — exactly as the
	// call spelled them, and nothing else. "When it judges": a scoped read
	// that needs no grant is let through before any grant is looked at, and
	// its row keeps the records it named all the same, as does an operator's
	// grant issued or revoked on a record, which no gate judges either. Said
	// once as "the records the call was judged on", which those rows' are not.
	//
	// **Their own field, because Args cannot be exact.** Args are cleaned for
	// whoever reads them next, a model included, and cleaning drops the
	// zero-width, direction and tag characters: a kv.get on "prod/db" and a
	// zero-width space, its own record to the gate and parked apart from the
	// bare key, was recorded as key=prod/db, the one record it did not name.
	// Spelling those characters out in Args instead would write the tag
	// alphabet into a field a model is meant to read clean, and make an
	// argument holding the escape as text read the same as one holding the
	// character. A record here is shown the way every other surface shows one
	// (textclean.Record), and is written to the file with every character a
	// reader would not see as a JSON escape (see marshalLine), so the file
	// holds none of them raw.
	//
	// omitempty, which keeps every seal written before the field existed
	// verifying — see Note — and leaves it off a call that named no record.
	Records []string `json:"records,omitempty"`
	// Revealed marks a call that ran a capability whose answer is a stored
	// value (plugin.Capability.Reveals): what the row says is that the value
	// went to the agent, never the value, which is in the answer and nowhere
	// else in this file. Set only on a call that ran, so a refusal of the
	// same capability reads as the refusal it was, and an operator asking
	// "what did my agent actually get to read" filters on it rather than
	// guessing from capability names. omitempty, like Records, so every seal
	// written before the field existed still verifies.
	Revealed bool `json:"revealed,omitempty"`
	// Args are the values the call runs with — what the caller sent, laid
	// over the operator's config and the declared defaults, and the
	// profile's once it is filled — not only what the agent typed, so an
	// entry says what ran. The bridge redacts them (a Secret input whole, the
	// credentials by shape in the rest) and changes nothing else: a cleaned copy
	// is a different document from the one that ran, and the row exists to say
	// what ran. Like the records beside them they are written to the file with
	// every character a reader would not see as itself as a JSON escape
	// (marshalLine), and shown quoted with each one named (textclean.Record),
	// so this file is read by people and by the next agent that greps it
	// without any of them being hidden.
	Args callargs.Args `json:"args,omitempty"`
	// Agent is the name the operator launched this server under (`rta mcp
	// serve --as claude-desktop`), empty when they did not name it. It is the
	// same string a grant compares against, so "what may this agent do" and
	// "what did it do" are answered about the same principal.
	Agent string `json:"agent,omitempty"`
	// Client is the name and version the caller announced for *itself* in the
	// MCP initialize handshake — "claude-ai 0.1.0", "cursor-vscode 1.2".
	//
	// **Recorded beside Agent and never instead of it**, because a name a
	// thing chooses for itself is not an identity: anything that can
	// speak the protocol can say it is Claude. It is provenance, exactly as
	// kv's Origin is — useful for reading the record back, useless for
	// deciding anything, and worth keeping precisely because it is the field
	// that shows an operator they have a second agent before they have got
	// round to naming it.
	//
	// A row where the two disagree is the interesting row: a client asserting
	// one name on a server launched as another is either a reconfigured
	// client or something worth looking at, and the record can only show that
	// if it keeps both.
	Client string `json:"client,omitempty"`
	// Credential names which bearer credential authenticated this call, over
	// the HTTP transport only — the static token's own label, or an OIDC
	// subject. Empty over stdio, where there is nothing on the wire to name:
	// Agent there is the operator's word and nothing else backs it.
	//
	// A third field beside Agent and Client for the reason Client exists
	// beside Agent: a remote instance's token file or OIDC audience can admit
	// more than one holder, and without this every one of them logs as the
	// identical Agent. This is the field that tells them apart after the
	// fact, which Agent alone cannot once more than one credential is valid
	// for it.
	Credential string `json:"credential,omitempty"`
	// Session is the short id of the server process that wrote this entry
	// (internal/session). Three Claude Code windows registered under the
	// same --as name are three servers and one principal; grants and the
	// ceiling apply to the principal, and this is what tells the three
	// apart when reading the record back. Provenance, like Client: nothing
	// decides on it.
	Session string `json:"session,omitempty"`
	// Role names the role the covering grant was issued under, and
	// RoleIssued when that grant was issued, so a role issued at 09:00 and
	// re-issued at 14:00 read apart. Provenance, like Session: written
	// after the gate has answered, and nothing decides on it. RoleIssued is
	// a string for the seal's sake — omitempty does not omit a zero
	// time.Time, and a field that appeared on every old row re-marshalled
	// would read as every old row edited.
	Role       string `json:"role,omitempty"`
	RoleIssued string `json:"roleIssued,omitempty"`
	Profile    string `json:"profile,omitempty"`
	// Pin is the stamp of where a refused call would have gone: of the
	// connection and what the plugin's own section fills in beside it where it
	// named a profile (profile.CallStamp), and otherwise of what that section
	// decided of the call (profile.SectionStamp). Written on a call the grant
	// gate let through no further, and on no other.
	//
	// **So that a person who reads the refusal later can be told whether the
	// call would go to the same place now.** An agent never says where a
	// connection leads and the row keeps no address, so what the operator's
	// file said at the time was nowhere, and the dates of the files are no
	// answer: a file renamed into place keeps its own, and a server goes by
	// what it read when it started. A stamp says that it is the same or that it
	// is not, and nothing of what it was, so this holds no value of the file.
	//
	// Append is given the stamp and writes what the record's key makes of it
	// (pinOf), which Pinned holds another against.
	//
	// omitempty, like Records, so every seal written before the field existed
	// still verifies.
	Pin     string        `json:"pin,omitempty"`
	Outcome Outcome       `json:"outcome"`
	Auth    Authorization `json:"auth"`
	// Code is the machine's half of what went wrong: the dotted, stable
	// code of the refusal or the error ("core.grant.required"), alone. It
	// used to ride Reason as a "code: message" prefix, which made every jq
	// and SIEM rule a piece of string surgery over a sentence rta is free
	// to reword — the code is the contract, the wording never was. Absent
	// on rows where nothing went wrong, and on rows written before the
	// split, whose Reason still carries the glued form.
	Code string `json:"code,omitempty"`
	// Reason is the person's half: the message, without the code.
	Reason string `json:"reason,omitempty"`
	// Note is what the host knew about a refusal and deliberately did not
	// say to the agent.
	//
	// **Because two different failures share one sentence, on purpose.** A
	// call refused for "no active grant" may have nothing granted at all, or
	// it may be covered by a grant whose connection has since been repointed
	// — and the refusal says the same thing either way, because naming the
	// profile would disclose that it exists and that consent was once given
	// for it (see grant.refuseMissing, and the ordering comment in the
	// bridge that makes an unknown profile and an ungranted one
	// indistinguishable). That silence is right for the agent and wrong for
	// everyone else: the operator sees the grant listed healthy, `doctor`
	// agrees, and the only visible fact is a refusal whose remedy is to
	// issue a grant they already have.
	//
	// So the difference is written down here, where only a person reads it.
	// Provenance, like Session and Role: written after the gate has
	// answered, and nothing decides on it.
	//
	// omitempty, and that is load-bearing for the seal rather than
	// decoration — canonical() is json.Marshal over the parsed Entry, so a
	// field absent from every old row re-encodes byte-identically and every
	// seal written before it existed still verifies.
	Note string `json:"note,omitempty"`
	// Millis is how long the handler took, absent for calls that never ran.
	Millis int64 `json:"ms,omitempty"`
	// Calls is how many calls this entry speaks for, where that is more than
	// one: refused calls of one caller that came faster than each is written
	// down. Zero is one call. Sealed with the rest, and what Append adds to the
	// count of the missing where the entry is one of them.
	Calls int `json:"calls,omitempty"`
	// Missed counts the calls immediately before this one that rta could not
	// write down. It is inside the seal like everything else, so a record
	// admitting a gap is a record that admits it verifiably.
	Missed int64 `json:"missed,omitempty"`
	// MarkLost says the mark recording where the record ends was missing or
	// did not verify when this entry was written. The next entry heals the
	// mark — a record must go on being written — and this is the sealed
	// admission that it did, permanent in the chain, so a truncation that
	// took the mark with it is not laundered by the next call. Verify
	// reports it as information: anything removed from the end before
	// this entry cannot be detected, everything after it can.
	MarkLost bool `json:"markLost,omitempty"`
	// Cut says the record was shorter than its end mark when this entry was
	// written: the mark verified, at entry Cut, and the last entry on disk
	// was the one before this. Each entry is written before the mark that
	// counts it, so a mark ahead of the record is never a crash; it is
	// entries removed from the end.
	//
	// The next entry used to close over that. It chained to whatever the cut
	// had left, moved the mark back to itself, and from then on the record
	// verified whole: a truncation, or a deleted active file, was visible
	// only until the next call, which is the moment an agent's own call is
	// written. So the entry carries the mark it found, inside its seal,
	// and Verify reports it as a break. Not as information, as MarkLost is:
	// MarkLost admits a lost marker, and this admits lost evidence, which
	// nothing may re-anchor away. omitempty for the seal's reason above.
	Cut int64 `json:"cut,omitempty"`
	// Prev is the previous entry's MAC, and Seal this entry's. Together they
	// are the chain — across files as well as within one.
	//
	// Seal is last in this struct and omitempty, and both matter: the seal
	// covers the line's own bytes up to it, so it has to be the field the
	// line ends with and has to vanish from the bytes being sealed. See
	// sealedLine.
	Prev string `json:"prev"`
	Seal string `json:"seal,omitempty"`
}

// Path is where the record being written lives. The full record is this
// file plus whatever Segments returns.
func Path() string { return filepath.Join(paths.Data(), file) }

// retiredPath is the sealed list of segments rta dropped.
func retiredPath() string { return filepath.Join(paths.Data(), retiredFile) }

func segmentPath(n int) string {
	return filepath.Join(paths.Data(), fmt.Sprintf("agent-log.%05d.jsonl", n))
}

// segmentNumber reads the index out of a rolled file's name, and refuses
// everything else in the data directory — including `agent-log-retired.jsonl`,
// which is why that one is spelled with a hyphen.
func segmentNumber(name string) (int, bool) {
	if !strings.HasPrefix(name, "agent-log.") || !strings.HasSuffix(name, ".jsonl") {
		return 0, false
	}
	mid := strings.TrimSuffix(strings.TrimPrefix(name, "agent-log."), ".jsonl")
	if mid == "" {
		return 0, false
	}
	for _, r := range mid {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(mid)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// rolled sorts the numbered files in the data directory into the ones that
// are part of this record and the ones that are not, and reads each own
// segment's last entry on the way — which is the same read that decides.
//
// # Why this is not simply "what is in the directory"
//
// It was, and that made the retention policy something anybody who could
// create a file could drive. The threat model this package states is a
// writer without the key, and creating a file is the cheapest write there
// is: the naming scheme is in this source, so `agent-log.90000.jsonl` is a
// name anybody can produce, and eight of them made rta count far too many
// segments at the next rotation and retire the oldest — which are the real
// ones. It anchored each on the way out, so afterwards the record verified
// clean and reported the loss as rta's own retention. The same write aimed
// low instead of high stopped the record being written at all.
//
// # Why the answer is the file's own tail
//
// A segment rta wrote ends in an entry rta sealed, and sealing needs the key
// that the writer in the threat model cannot read. So the file answers the
// question itself: verify its last line and the file has said whether it is
// part of this record.
//
// This replaced a sealed high-water mark on segment numbers — one more
// number in the head file, a settle() upgrade path for records written
// before it, and an invariant that the mark had to be raised *before* the
// rename that used it, on pain of rta disowning its own newest segment
// after a crash in between. All of that existed to answer a question the
// bytes on disk could answer. It also closes what the mark could not: a
// planted file numbered *below* the mark was "rta's own", so a parseable
// one under a retired number made rta report its own record as broken at
// entry 1.
func rolled(key []byte) (own []int, ends map[int]Entry, foreign []int, err error) {
	entries, err := os.ReadDir(paths.Data())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	ends = map[int]Entry{}
	for _, e := range entries {
		n, ok := segmentNumber(e.Name())
		if !ok {
			continue
		}
		last, verified := tailOf(key, segmentPath(n))
		if !verified {
			foreign = append(foreign, n)
			continue
		}
		own = append(own, n)
		ends[n] = last
	}
	sort.Ints(own)
	sort.Ints(foreign)
	return own, ends, foreign, nil
}

// tailOf reads a file's last entry and says whether it verifies — the one
// question that decides whether the file is part of this record.
//
// An unreadable file is not ours, and that is the safe direction on both
// counts: it is not counted toward retention, so a file rta cannot read
// never costs a real segment of history, and it is not walked as part of the
// chain, so it cannot make rta accuse itself.
func tailOf(key []byte, path string) (Entry, bool) {
	line, e, err := lastLineIn(path)
	if err != nil || e.Seq <= 0 || len(key) == 0 {
		return Entry{}, false
	}
	return e, verifies(key, line, e)
}

// segments is every file the record is spread over, oldest first, with the
// one being written last — and the numbered files that are not part of it.
func segments(key []byte) (files []string, ends map[int]Entry, foreign []int, err error) {
	nums, ends, foreign, err := rolled(key)
	if err != nil {
		return nil, nil, nil, err
	}
	files = make([]string, 0, len(nums)+1)
	for _, n := range nums {
		files = append(files, segmentPath(n))
	}
	if _, err := os.Stat(Path()); err == nil {
		files = append(files, Path())
	}
	return files, ends, foreign, nil
}

// Segments returns every file the record is spread over, oldest first, with
// the one being written last. Only files that exist are named.
func Segments() ([]string, error) {
	key, err := seal.Key(keyFile, false)
	if errors.Is(err, seal.ErrMissing) {
		// No key means no record rta wrote, so no numbered file is one of
		// its segments. The active file is still named if it is there, so a
		// caller sees exactly what it can honestly be shown.
		if _, statErr := os.Stat(Path()); statErr == nil {
			return []string{Path()}, nil
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files, _, _, err := segments(key)
	return files, err
}

// anchor records the end of a segment rta retired: what the surviving chain
// links back to, and the only thing standing between "rta dropped this on
// purpose" and "somebody deleted it".
//
// Sealed under the ledger's own key, so forging one needs the key and
// reading the key needs the read a confined plugin is denied — the same
// bound the entries themselves have, which is the point: an anchor that was
// easier to forge than an entry would be the way to launder a deletion.
//
// Not chained to each other, deliberately. An anchor only ever matters
// relative to the entries that remain: dropping a middle segment leaves a
// sequence gap with no anchor for it, and dropping the oldest leaves the
// new earliest entry with no anchor to link to. Both are already visible,
// so a chain here would guard nothing and would need its own repair story.
type anchor struct {
	Seq  int64     `json:"seq"`
	Seal string    `json:"seal"`
	At   time.Time `json:"at"`
	File string    `json:"file"`
	MAC  string    `json:"mac"`
}

func anchorMAC(key []byte, a anchor) (string, error) {
	a.MAC = ""
	body, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	return seal.MAC(key, body), nil
}

// readAnchors returns the anchors that verify, and how many did not.
//
// An anchor that does not verify is dropped rather than trusted, which
// leaves the chain it would have linked reported as broken. That is the
// fail-closed direction: a forged anchor's whole purpose is to make a
// deletion look like retention.
// maxRetired and maxHead bound the two fixed-name files this package reads
// whole, for the reason internal/atomicfile.ReadCapped states.
//
// The head is one record: 4 KiB is orders past it. The retired list is the
// one file here that legitimately grows — one anchor per rotation, forever,
// which is the point of it — so its cap is sized as a lifetime rather than a
// working set: at a few hundred bytes per anchor, 8 MiB is tens of thousands
// of rotations, far beyond any real install, while still refusing the single
// enormous write this exists to stop. A cap that only has to be *reachable in
// principle* is still a cap.
const (
	maxRetired = 8 << 20
	maxHead    = 4 << 10
)

func readAnchors(key []byte) (map[int64]anchor, int, error) {
	raw, err := atomicfile.ReadCapped(retiredPath(), maxRetired)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	out := map[int64]anchor{}
	bad := 0
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var a anchor
		if err := json.Unmarshal([]byte(line), &a); err != nil {
			bad++
			continue
		}
		want, err := anchorMAC(key, a)
		if err != nil || !seal.Equal(a.MAC, want) {
			bad++
			continue
		}
		out[a.Seq] = a
	}
	return out, bad, nil
}

func writeAnchor(key []byte, a anchor) error {
	mac, err := anchorMAC(key, a)
	if err != nil {
		return err
	}
	a.MAC = mac
	line, err := json.Marshal(a)
	if err != nil {
		return err
	}
	// On a line of its own whatever the one before it came to, and with the
	// error of its close read, as Append writes an entry. An anchor is the
	// whole difference between a segment rta retired and a segment somebody
	// deleted, so one that was lost while reporting success turns the next
	// verification into the accusation this record exists to prevent.
	return atomicfile.AppendLine(retiredPath(), line, 0o600)
}

// head marks where the record is supposed to end.
//
// The chain alone cannot say. Editing a line breaks the seal and removing
// one from the middle breaks the sequence, but truncating the file leaves a
// shorter record whose every remaining line still verifies — which is the
// cheapest possible way for a confined plugin to erase its own trail, and
// it needs no read at all. This is the high-water mark that makes the
// deletion visible, sealed with the same key for the same reason the
// entries are.
type head struct {
	Seq  int64     `json:"seq"`
	Seal string    `json:"seal"`
	At   time.Time `json:"at"`
	MAC  string    `json:"mac"`
}

func headPath() string { return filepath.Join(paths.Data(), headFile) }

func headMAC(key []byte, h head) (string, error) {
	h.MAC = ""
	body, err := json.Marshal(h)
	if err != nil {
		return "", err
	}
	return seal.MAC(key, body), nil
}

// writeHead records the new end of the record, atomically so that a crash
// leaves the old mark rather than half of a new one.
func writeHead(key []byte, e Entry) error {
	h := head{Seq: e.Seq, Seal: e.Seal, At: time.Now().UTC().Truncate(time.Second)}
	mac, err := headMAC(key, h)
	if err != nil {
		return err
	}
	h.MAC = mac
	body, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return atomicfile.Write(headPath(), body, 0o600)
}

// headPresent reports whether a mark file is there, verified or not.
func headPresent() bool {
	_, err := os.Lstat(headPath())
	return err == nil
}

// readHead returns the high-water mark, or ok=false when there is none or
// it does not verify. An unverifiable mark is treated as absent, and absent
// is itself reported: both mean nothing trustworthy says where the record
// ends.
func readHead(key []byte) (head, bool) {
	raw, err := atomicfile.ReadCapped(headPath(), maxHead)
	if err != nil {
		return head{}, false
	}
	var h head
	if err := json.Unmarshal(raw, &h); err != nil {
		return head{}, false
	}
	want, err := headMAC(key, h)
	if err != nil || !seal.Equal(h.MAC, want) {
		return head{}, false
	}
	return h, true
}

// Append records one call.
//
// Errors are returned rather than raised, and every caller drops them onto
// stderr rather than failing the call: a call that succeeded and was not
// recorded is a gap in the log, while a call refused because the log could
// not be written is rta breaking the operator's tooling to protect its own
// bookkeeping.
//
// What it must not be is silent. Sequence numbers come from the last entry
// actually written, so a dropped record leaves the chain closed over the
// absence with nothing to find — the count therefore rides on the next
// entry that does get written (Entry.Missed), inside its seal.
func Append(e Entry) (err error) {
	// Counted here so that every path out of this function is covered,
	// including the ones that fail before the lock is even taken.
	defer func() {
		if err != nil {
			missed.Add(int64(max(1, e.Calls)))
		}
	}()
	appendMu.Lock()
	defer appendMu.Unlock()
	key, release, err := begin()
	if err != nil {
		return err
	}
	defer release()

	// The sealed bound on which files are the record, read once and carried
	// through: rotate may raise it, and the mark written at the end has to
	// record whatever it ends up being.
	//
	// Rotation first, then the read: a roll renames the active file to a
	// numbered one, and the entry this call is about to write has to chain
	// to whatever ended up last — which after a roll is the tail of the file
	// that was just renamed.
	if err := rotate(key); err != nil {
		return err
	}
	last, err := lastEntry(key)
	if err != nil {
		return err
	}
	e.Seq = last.Seq + 1
	e.Prev = last.Seal
	e.Pin = pinOf(key, e.Pin)
	// The mark is read once and compared with what is on disk. Ahead of it,
	// entries were removed from the end (Entry.Cut). Missing or unverifiable
	// beside a record, nothing vouched for the end (Entry.MarkLost); and a
	// mark file that is there and does not verify is that too when nothing
	// else is left, since a record that never had a mark has no mark file. So
	// is a file that holds something and no entry (lastEntry): a record whose
	// first line was cut short, or one emptied of its entries and its mark,
	// and the first entry says that nothing tells which.
	h, marked := readHead(key)
	switch {
	case marked && h.Seq > last.Seq:
		e.Cut = h.Seq
	case !marked && (last.Seq > 0 || headPresent() || activeHoldsBytes()):
		e.MarkLost = true
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.At = e.At.UTC().Truncate(time.Second)
	// Taken, not read: whatever was lost is now this entry's to report, and
	// leaving it in place would repeat the claim on every entry after.
	e.Missed = missed.Swap(0)
	e.Seal = ""
	e, body, err := fitted(e)
	if err != nil {
		return err
	}
	line, mac := sealedLine(key, e, body)
	if line == nil {
		return fmt.Errorf("sealing the entry")
	}
	e.Seal = mac
	// On a line of its own, whatever a full disk or a killed process left of
	// the one before. The lock is held, so the end AppendLine looks at is the
	// end it writes to.
	//
	// Written on the end of a cut line, this entry was lost with it while the
	// mark below moved on to it, and the call after that found the mark ahead
	// of the record and sealed the difference into the chain (Entry.Cut): a
	// full disk, reported for good as entries somebody removed. Nothing is
	// passed over by keeping the cut line on its own instead: an entry that
	// was sealed and then cut is still one the mark counted, and Cut is read
	// from that before anything is written here.
	if err := atomicfile.AppendLine(Path(), line, 0o600); err != nil {
		return err
	}
	// After the entry, not before. A mark written first and never followed
	// by its entry would report a record that had been rolled back, which is
	// the alarm this exists to raise — so the crash window is one entry of
	// *under*-reporting rather than a false accusation.
	return writeHead(key, e)
}

// fitted is the line of e, its seal aside, and e as that line has it: cut to what one entry may
// take where it is over.
func fitted(e Entry) (Entry, []byte, error) {
	body, err := marshalLine(e)
	if err != nil {
		return e, nil, err
	}
	if len(body) > maxLine {
		// Rather than drop the entry: the call happened, and a truncated
		// record of it beats none. Args are the unbounded part that is
		// expected; every string field is bounded after them, because one
		// was not, once. A refusal that echoed a 3 MB argument in its
		// message became a 3 MB row, the tail reader could not find a line
		// end inside its window, and every append on the machine failed
		// from then on — silently, to a stderr the client swallows. The
		// row is now bounded whatever a handler puts in it, and lastEntryIn
		// widens its window besides, so an old oversized row is read past
		// rather than fatal.
		//
		// The records stay while they fit a field's bound, since they are
		// the records the call named and usually a key beside a value that
		// is the unbounded part. A record is never clipped: a clipped one is
		// a record nobody named. Past the bound they go with the arguments,
		// and the note says so.
		omitted := "arguments"
		if recordBytes(e.Records) > maxField {
			e.Records, omitted = nil, "arguments"+andRecords
		}
		e.Args = map[string]any{omittedArg: fmt.Sprintf("%d bytes of %s, omitted", len(body), omitted)}
		e.Reason = Clip(e.Reason, maxField)
		e.Code = Clip(e.Code, maxField)
		e.Client = Clip(e.Client, maxField)
		e.Credential = Clip(e.Credential, maxField)
		e.Agent = Clip(e.Agent, maxField)
		e.Profile = Clip(e.Profile, maxField)
		e.Tool = Clip(e.Tool, maxField)
		e.Cap = Clip(e.Cap, maxField)
		if body, err = marshalLine(e); err != nil {
			return e, nil, err
		}
	}
	return e, body, nil
}

// Size is how many bytes e takes in the record, as Append would write it now.
func Size(e Entry) int {
	e.Seq, e.At, e.Prev, e.Seal = 1<<32, time.Now().UTC().Truncate(time.Second), seal.MAC(nil, nil), ""
	_, body, err := fitted(e)
	if err != nil {
		return maxLine
	}
	line, _ := sealedLine(nil, e, body)
	return len(line) + len("\n")
}

// activeHoldsBytes reports whether the active file is there with anything in
// it, an entry or not.
func activeHoldsBytes() bool {
	info, err := os.Stat(Path())
	return err == nil && info.Size() > 0
}

// recordOnDisk reports whether any part of a record is in the data directory:
// the active file with anything in it, the end mark, the retirement anchors,
// or a file named like a rolled segment. A directory that cannot be listed
// counts as holding one, so that not being able to look is never the reason
// a key is minted.
func recordOnDisk() bool {
	if activeHoldsBytes() {
		return true
	}
	for _, p := range []string{headPath(), retiredPath()} {
		if _, err := os.Lstat(p); err == nil {
			return true
		}
	}
	entries, err := os.ReadDir(paths.Data())
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	for _, de := range entries {
		if _, ok := segmentNumber(de.Name()); ok {
			return true
		}
	}
	return false
}

// Started reports whether a record exists to be written to, so a diagnosis can
// ask Writable of one that is there without creating one that is not.
func Started() bool {
	_, err := os.Lstat(Path())
	return err == nil
}

// probeFile is the name of the scratch file Writable writes and removes.
const probeFile = "agent-log.probe"

// Writable reports whether a call made now could be written to the record,
// and why not when it could not.
//
// **Asked before a call that spends authority, because after it the answer is
// no use.** Append's failures are returned and dropped onto stderr (the
// comment above it says why they are never allowed to fail a read), so a
// granted write ran unrecorded for as long as the record could not be written
// — a disk that was full, a directory that went read-only, a record that
// something had replaced with a file nothing could append to — and the one
// trace was a count riding on the next row that did get written. The mcp
// bridge asks before it spends a grant or runs anything that changes
// something, and refuses with the reason instead.
//
// It takes the steps Append takes up to the write — the key, the directory,
// the lock, a read of the record's last entry, the open for appending — and
// then writes the largest row Append would write to a file of its own and
// removes it, because a full disk is the likeliest reason and only a write
// finds that out. What it cannot do is promise the write that follows: space
// can run out between the two, and that gap is what the count on the next
// row is still for.
func Writable() error {
	appendMu.Lock()
	defer appendMu.Unlock()
	key, release, err := begin()
	if err != nil {
		return err
	}
	defer release()
	if _, err := lastEntry(key); err != nil {
		return err
	}
	f, err := atomicfile.OpenAppend(Path(), 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	probe := filepath.Join(paths.Data(), probeFile)
	defer func() { _ = os.Remove(probe) }()
	return atomicfile.Write(probe, make([]byte, maxLine), 0o600)
}

// begin is what writing to the record needs before anything is written: the
// key, the data directory and the file lock. Append and Writable both go
// through it, so a record Writable calls writable is one Append gets as far as
// writing to, by the same steps. The caller holds appendMu and calls release
// when it is done.
func begin() (key []byte, release func(), err error) {
	// The key is minted for a record that has none, never over one that
	// exists: a fresh key beside six hundred entries made every one of
	// them read as edited, and named entry 1 as the culprit. And a key
	// that is present but too short is named by its path with the next
	// step, because the server's stderr is the only place this is seen.
	//
	// A record is any of its files, not the active one alone. Asking only
	// that one let a key go missing beside the active file's removal after a
	// roll: a new key was minted, every rolled segment failed its tail check
	// and was listed as not rta's, the old end mark failed its seal and was
	// overwritten, and the record verified whole from a new entry 1, with
	// rta's own history reported as a stranger's.
	keyPath := seal.Path(keyFile)
	if _, statErr := os.Stat(keyPath); os.IsNotExist(statErr) {
		if recordOnDisk() {
			return nil, nil, fmt.Errorf("%s is missing beside an existing record; rta will not mint a new key over it — restore the key, or move every agent-log* file in %s aside to start a new record", keyPath, paths.Data())
		}
	}
	key, err = seal.Key(keyFile, true)
	if err != nil {
		// "the agent log", never the two words bare: they are the agent.log
		// capability's command line, `rta agent log`, without its first
		// word, and a message opening on them read as a command to whoever
		// was handed it — Verify's errors among them, which agent.log
		// prints in its own "chain" row.
		return nil, nil, fmt.Errorf("the agent log's key %s: %w — restore it, or move the record aside to start a new one", keyPath, err)
	}
	if _, err := paths.EnsureData(); err != nil {
		return nil, nil, err
	}
	// One writer at a time: the chain is read-then-append, and two servers
	// interleaving would produce two entries claiming the same predecessor.
	// The same lock covers rolling and retiring, so a second server cannot
	// append to a file the first one is in the middle of renaming.
	release, err = filelock.Acquire(Path()+".lock", lockStale, lockRetry, lockTimeout)
	if err != nil {
		if verr := filelock.Unwritable(err); verr != nil {
			return nil, nil, verr
		}
		return nil, nil, fmt.Errorf("the agent log is busy: %w", err)
	}
	return key, release, nil
}

// rotate rolls the active file aside once it is full and retires the oldest
// segments past the retention count. Called with the append lock held.
//
// limit is the sealed segment high-water on the way in; the returned value is
// it on the way out, raised by one if this call rolled. Threaded through
// rather than re-read because the mark is written at the end of Append, and a
// roll whose number never reaches the mark is a segment rta would refuse to
// recognise on the next call — the record would appear to lose its most
// recent file.
func rotate(key []byte) error {
	info, err := os.Stat(Path())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() < maxSegment {
		return nil
	}
	// One past the highest number on disk, ours or not. Skipping over a file
	// rta does not recognise costs nothing — the record has never needed its
	// segment numbers to be contiguous — and reusing one would overwrite
	// whatever is there, which for a segment that fails to verify is the
	// evidence that it does.
	next := 1
	entries, err := os.ReadDir(paths.Data())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if n, ok := segmentNumber(e.Name()); ok && n >= next {
			next = n + 1
		}
	}
	if err := os.Rename(Path(), segmentPath(next)); err != nil {
		return err
	}
	return retire(key)
}

// retire drops the oldest segments past keepSegments, anchoring each before
// it goes.
//
// The anchor is written *before* the file is removed, and the order is the
// safe one. A crash in between leaves an anchor for a segment that is still
// there, which costs nothing — verification starts from the earliest entry
// it can actually see and never consults an anchor it does not need. The
// other order would leave a gap with nothing recording it, which is exactly
// what this mechanism exists to distinguish from tampering.
func retire(key []byte) error {
	nums, ends, _, err := rolled(key)
	if err != nil {
		return err
	}
	for len(nums) > keepSegments {
		p, last := segmentPath(nums[0]), ends[nums[0]]
		nums = nums[1:]
		if last.Seq > 0 {
			if err := writeAnchor(key, anchor{
				Seq:  last.Seq,
				Seal: last.Seal,
				At:   time.Now().UTC().Truncate(time.Second),
				File: filepath.Base(p),
			}); err != nil {
				return err
			}
		}
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	return nil
}

// sealOf recomputes an entry's MAC: the entry as it was marshalled with an
// empty Seal, prefixed by its predecessor's.
//
// The MAC covers the entry without its own seal field, because a document
// containing its own MAC needs a rule for what that field held while the
// MAC was computed, and every such rule is a place for the writer and the
// reader to disagree. It covers Prev too, which is what makes the file a
// chain rather than a pile of individually valid lines: without it, entries
// could be reordered or deleted wholesale and every remaining line would
// still verify.
func sealOf(key []byte, e Entry) (string, error) {
	prev := e.Prev
	e.Seal = ""
	body, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	// The writer this reproduces marshalled Seal unconditionally, so the
	// bytes it sealed ended in an empty seal field. Rebuilt here rather than
	// held in place by a struct tag, so the shape rta writes today is free
	// to change without dragging the old one along with it.
	legacy := make([]byte, 0, len(body)+11)
	legacy = append(legacy, body[:len(body)-1]...)
	legacy = append(legacy, `,"seal":""}`...)
	return seal.MAC(key, append([]byte(prev), legacy...)), nil
}

// sealedLine renders one entry as the bytes that go on disk: its own JSON,
// with the seal spliced in as the last field, computed over everything
// before it.
//
// **The seal covers the line, not the struct it was parsed from**, and that
// is the difference between a record that survives this program changing and
// one that does not. sealOf re-marshals a *parsed* Entry, so verification
// only agrees with the writer while marshal(parse(line)) reproduces the
// original bytes — which makes every field's json tag, omitempty and
// position load-bearing forever, and any change to Entry read as every
// existing record having been tampered with. One such change already needed
// a dedicated test to prove it had not broken anything (legacy_test.go), and
// that test is a warning rather than a solution: the next change would need
// another, and the one after that would have to be refused.
//
// Sealing the bytes also covers fields this binary does not know about. A
// record written by a newer rta keeps verifying here rather than silently
// losing whatever the parse dropped.
func sealedLine(key []byte, e Entry, body []byte) ([]byte, string) {
	mac := seal.MAC(key, append([]byte(e.Prev), body...))
	quoted, err := json.Marshal(mac)
	if err != nil {
		return nil, ""
	}
	line := make([]byte, 0, len(body)+len(quoted)+9)
	line = append(line, body[:len(body)-1]...)
	line = append(line, `,"seal":`...)
	line = append(line, quoted...)
	return append(line, '}'), mac
}

// unsealed splits a stored line back into the bytes its seal covers and the
// seal itself. ok is false for a line that does not end in a seal field,
// which is every line rta did not write.
func unsealed(line []byte, sealed string) ([]byte, bool) {
	quoted, err := json.Marshal(sealed)
	if err != nil {
		return nil, false
	}
	suffix := append([]byte(`,"seal":`), quoted...)
	suffix = append(suffix, '}')
	if !bytes.HasSuffix(line, suffix) {
		return nil, false
	}
	body := make([]byte, 0, len(line)-len(suffix)+1)
	body = append(body, line[:len(line)-len(suffix)]...)
	return append(body, '}'), true
}

// verifies reports whether one stored line carries the seal rta would have
// written for it.
//
// Two forms are accepted, and the second is a bridge rather than a policy. A
// line rta writes today is sealed over its own bytes (sealedLine). A line
// written before that was sealed over the re-marshalled struct, and the only
// alternative to still accepting those is telling every operator who
// upgrades that their audit record has been tampered with — which is a false
// alarm, and a false alarm on this particular screen is worse than the
// duplication here. Both forms need the key, so neither weakens anything.
func verifies(key []byte, line []byte, e Entry) bool {
	if body, ok := unsealed(line, e.Seal); ok {
		if seal.Equal(e.Seal, seal.MAC(key, append([]byte(e.Prev), body...))) {
			return true
		}
	}
	want, err := sealOf(key, e)
	return err == nil && seal.Equal(e.Seal, want)
}

// lastEntry reads the final entry of the record: the active file's last
// line, or — in the moment after a roll, when the active file does not yet
// exist — the last line of the newest segment. Getting that fallback wrong
// would start a second chain at every rotation.
//
// An active file that holds something and no entry is one of two things. Its
// first line was cut short, and then the record ends where the newest segment
// does, or has not begun: refused, that file took no entry ever again, and
// every call that spends authority was refused with it (Writable) until a
// person moved it. Or its entries were there and cannot be read any more, and
// going on would close over them. The mark tells the two apart: it counts
// every entry written whole, but for the last when rta was stopped before it
// moved.
func lastEntry(key []byte) (Entry, error) {
	e, unreadable := lastEntryIn(Path())
	if unreadable != nil && !errors.Is(unreadable, errNoEntry) {
		return Entry{}, unreadable
	}
	if e.Seq > 0 {
		return e, nil
	}
	nums, ends, _, err := rolled(key)
	if err != nil {
		return Entry{}, err
	}
	var last Entry
	if len(nums) > 0 {
		last = ends[nums[len(nums)-1]]
	}
	if unreadable != nil && !endsAt(key, last) {
		return Entry{}, unreadable
	}
	return last, nil
}

// endsAt reports whether the mark has the record end at last and no further:
// at no entry, where there has never been a mark.
func endsAt(key []byte, last Entry) bool {
	if h, ok := readHead(key); ok {
		return h.Seq <= last.Seq
	}
	return last.Seq == 0 && !headPresent()
}

// errNoEntry is a file that holds something and no entry that can be read.
var errNoEntry = errors.New("holds no readable entry")

// lastEntryIn reads one file's final entry without reading the whole file.
func lastEntryIn(path string) (Entry, error) {
	_, e, err := lastLineIn(path)
	return e, err
}

// lastLineIn reads one file's final entry and the bytes it was stored as,
// which is what verifying its seal needs.
func lastLineIn(path string) ([]byte, Entry, error) {
	f, err := atomicfile.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, Entry{}, nil
	}
	if err != nil {
		return nil, Entry{}, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, Entry{}, err
	}
	size := info.Size()
	if size == 0 {
		return nil, Entry{}, nil
	}
	// The window grows until a line parses or the whole file has been
	// read: a row larger than the window — written before rows were
	// bounded — must be read past, not reported as the end of the record.
	for chunk := int64(tailWindow); ; chunk *= 4 {
		start := size - chunk
		if start < 0 {
			start = 0
		}
		buf := make([]byte, size-start)
		if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return nil, Entry{}, err
		}
		lines := bytes.Split(bytes.TrimRight(buf, "\n"), []byte("\n"))
		for i := len(lines) - 1; i >= 0; i-- {
			var e Entry
			if json.Unmarshal(lines[i], &e) == nil && e.Seq > 0 {
				return bytes.TrimSpace(lines[i]), e, nil
			}
		}
		if start == 0 {
			break
		}
	}
	// A file that holds no parseable entry at all: appending with a zero
	// predecessor could silently start a second chain, so say so instead and
	// let lastEntry decide.
	return nil, Entry{}, fmt.Errorf("%s %w", path, errNoEntry)
}

// Read returns the most recent entries, newest last, at most limit of them.
//
// It reads backwards from the newest segment and stops as soon as it has
// enough, so showing thirty rows costs thirty rows and not the whole
// record. limit <= 0 means everything there is, which is what a
// verification-adjacent caller wants and what nothing on a display path
// should ask for.
func Read(limit int) ([]Entry, error) {
	files, err := Segments()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		var out []Entry
		for _, p := range files {
			es, err := entriesIn(p)
			if err != nil {
				return nil, err
			}
			out = append(out, es...)
		}
		return out, nil
	}
	var out []Entry
	for i := len(files) - 1; i >= 0 && len(out) < limit; i-- {
		seg, err := tailEntries(files[i], limit-len(out))
		if err != nil {
			return nil, err
		}
		out = append(seg, out...)
	}
	return out, nil
}

// tailEntries returns at most want of a file's final entries, in order,
// reading from the end and widening until it has them.
//
// Entries and not lines: a line cut short holds none, and counted as one it
// left the newest rows a row short, which Read then made up from the segment
// before, past the rows of this one it had not returned.
func tailEntries(path string, want int) ([]Entry, error) {
	f, err := atomicfile.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		return nil, nil
	}
	for chunk := int64(tailWindow); ; chunk *= 4 {
		start := size - chunk
		if start < 0 {
			start = 0
		}
		buf := make([]byte, size-start)
		if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		lines := bytes.Split(buf, []byte("\n"))
		if start > 0 {
			// The first line of a window that does not begin at the file's
			// start is half a line.
			lines = lines[1:]
		}
		var out []Entry
		for i := len(lines) - 1; i >= 0 && len(out) < want; i-- {
			var e Entry
			if json.Unmarshal(lines[i], &e) == nil {
				out = append(out, e)
			}
		}
		if len(out) == want || start == 0 {
			slices.Reverse(out)
			return out, nil
		}
	}
}

// eachLine hands f every non-blank line of one file, trimmed, and is the one
// place a whole segment is walked line by line. A file that is not there has
// no lines.
func eachLine(path string, f func(line string)) error {
	file, err := atomicfile.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	sc := newLineReader(file)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			f(line)
		}
	}
	return sc.Err()
}

// entriesIn parses one whole file.
func entriesIn(path string) ([]Entry, error) {
	var out []Entry
	err := eachLine(path, func(line string) {
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			// A corrupt line is not a reason to lose the rest of the file;
			// Verify is what reports it.
			return
		}
		out = append(out, e)
	})
	return out, err
}

// Call is the part of an entry a count splits on: what ran, for whom, how it
// ended and how it was authorized.
type Call struct {
	Cap     string        `json:"capability"`
	Agent   string        `json:"agent,omitempty"`
	Outcome Outcome       `json:"outcome"`
	Auth    Authorization `json:"auth"`
}

// Calls hands each the labels of every entry of the retained record, oldest
// first, and returns how many there were. Corrupt lines are skipped as Read
// skips them; Verify is what reports them.
//
// For a caller that counts, which Read(0) served by holding the whole record
// in memory at once: sixty thousand entries are about 300 MiB of structs
// and argument maps, in a process that idles at 40, for every scrape of
// `mcp serve --observe` and every run of `agent metrics`. Here each line is
// decoded into the four fields and let go, so memory does not grow with the
// record, and the arguments, which are most of an entry, are skipped rather
// than built.
func Calls(each func(Call)) (int, error) {
	files, err := Segments()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range files {
		if err := eachLine(p, func(line string) {
			var c Call
			if json.Unmarshal([]byte(line), &c) != nil {
				return
			}
			n++
			each(c)
		}); err != nil {
			return n, err
		}
	}
	return n, nil
}

// Count is how many entries the retained record holds, counted a line at a
// time and decoding none: the total `rta agent log` puts under rows that are
// fewer than the record.
//
// Calls answers the same number for a record whose lines all parse, and it
// unmarshals every line to do it: about 200 ms on a record at its retention
// ceiling (162,887 entries, 61 MB), against 6 ms here. The sequence numbers
// at both ends of the record would answer in two small reads, and they are
// the one thing not to count by: a record with a gap in it, the case an
// operator most needs the true total for, would be counted as whole. A
// corrupt line is counted as the line it is; Verify is what reports it.
func Count() (int, error) {
	files, err := Segments()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range files {
		c, err := countLines(p)
		n += c
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// countLines counts the lines of the file at path that hold anything, the
// lines eachLine hands on, without making a string of any.
func countLines(path string) (int, error) {
	file, err := atomicfile.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer func() { _ = file.Close() }()
	r := bufio.NewReaderSize(file, 64<<10)
	n, held := 0, false
	for {
		chunk, err := r.ReadSlice('\n')
		held = held || len(bytes.TrimSpace(chunk)) > 0
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			// A line longer than the buffer: the rest of it comes next.
		case err == nil || errors.Is(err, io.EOF):
			if held {
				n++
			}
			if err != nil {
				return n, nil
			}
			held = false
		default:
			return n, err
		}
	}
}

// Report is what Verify found.
type Report struct {
	Entries int
	// Broken is the sequence number of the first entry whose seal or
	// predecessor does not check out, 0 when the chain is whole.
	Broken int64
	// Why names what was wrong at that entry, for the operator to read.
	Why string
	// Size is the record's total size in bytes, across every segment.
	Size int64
	// Files is how many segments the record is spread over.
	Files int
	// Retired is how many entries rta dropped by its own retention, and
	// RetiredAt when the most recent of those went. Zero when the record
	// still holds everything it ever recorded.
	Retired   int64
	RetiredAt time.Time
	// Last is the highest sequence number still on disk.
	Last int64
	// Missed is how many calls the entries themselves admit could not be
	// written down. Counted from the record rather than from memory, so it
	// survives the process that lost them.
	Missed int64
	// Foreign names files in the data directory that carry a segment's name
	// and a number rta has never rolled. They are excluded from the record —
	// see rolled() — and reported rather than quietly skipped: something
	// wrote a file pretending to be part of the ledger, and whatever can do
	// that is the thing to go and look at.
	Foreign []string
	// MarkLost lists the entries written while the end mark was missing
	// or unverifiable (Entry.MarkLost). The mark was healed by each of
	// them; what is permanent is the admission that, before each, the end
	// of the record was not vouched for.
	MarkLost []int64
}

// Verify walks the chain from the beginning of what is still on disk.
//
// It reports the first break rather than every one, because the first is
// the only one that means anything: after a line has been changed, every
// entry that followed it has the wrong predecessor and would be reported
// too, which turns one edit into a screen of noise.
//
// Streaming, and that is not an optimisation. A record at its retention
// ceiling is tens of megabytes, and a verification that had to hold all of
// it in memory would be a verification an operator learns not to run.
func Verify() (Report, error) { return verify(nil) }

// lastVerdict is the verdict VerifyWithin last reached, on the record at path.
var lastVerdict struct {
	sync.Mutex
	path string
	at   time.Time
	rep  Report
}

// brokenKept is the longest VerifyWithin repeats that a record is broken without
// looking again: a repair is looked for sooner than a break.
const brokenKept = time.Minute

// VerifyWithin is Verify, or the verdict this process reached no longer than age ago.
//
// For a screen that is drawn again every few seconds and shows the verdict each time.
// A walk is half a second of one core on a record at its retention ceiling, and a break
// is as worth knowing a few minutes after it as at once. A verdict the walk could not
// reach is not kept: the next call asks again.
func VerifyWithin(age time.Duration) (Report, error) {
	lastVerdict.Lock()
	defer lastVerdict.Unlock()
	if lastVerdict.rep.Broken != 0 {
		age = min(age, brokenKept)
	}
	if lastVerdict.path == Path() && clock.Since(lastVerdict.at, time.Now()) < age {
		return lastVerdict.rep, nil
	}
	rep, err := Verify()
	if err != nil {
		return rep, err
	}
	lastVerdict.path, lastVerdict.at, lastVerdict.rep = Path(), time.Now(), rep
	return rep, nil
}

// VerifyCalls is Verify and Calls in one walk: the verdict on the record, and
// each handed the labels of every entry the verdict was reached over, with how
// many there were.
//
// For the scrape, which wants both and publishes them side by side. Asked for
// one after the other, each decoded the whole record, and they read it at two
// moments: a call written between them was counted and not verified. The
// counts go on past a break, where the verdict stops, since what a broken
// record still holds is worth counting. With an error there is no verdict,
// and the counts handed over by then are of part of the record.
func VerifyCalls(each func(Call)) (rep Report, n int, err error) {
	rep, err = verify(func(e Entry) {
		n++
		each(Call{Cap: e.Cap, Agent: e.Agent, Outcome: e.Outcome, Auth: e.Auth})
	})
	return rep, n, err
}

// verify is Verify, handing each every entry of the record when it is not nil,
// the ones after a break too.
func verify(each func(Entry)) (Report, error) {
	rep := Report{}
	snap, err := snapshot(&rep)
	if err != nil || snap == nil {
		return rep, err
	}
	defer snap.close()
	verifyWalk()

	prev := ""
	var seq int64
	started := false
	for _, seg := range snap.files {
		for c, err := range checkedLines(seg, snap.key, func() bool { return rep.Broken == 0 }) {
			if err != nil {
				return rep, err
			}
			e := c.Entry
			if each != nil {
				each(e)
			}
			if rep.Broken != 0 {
				continue
			}
			rep.Entries++
			rep.Missed += e.Missed
			if e.MarkLost {
				rep.MarkLost = append(rep.MarkLost, e.Seq)
			}
			if !started {
				started = true
				// Where the surviving record begins. Entry 1 needs no
				// explanation; anything else needs an anchor saying rta
				// retired what came before, or it is a deletion.
				if e.Seq != 1 {
					a, ok := snap.anchors[e.Seq-1]
					if !ok {
						rep.Broken = e.Seq
						rep.Why = fmt.Sprintf(
							"the record starts at entry %d and nothing records entries 1-%d as retired",
							e.Seq, e.Seq-1)
						if snap.badAnchors > 0 {
							rep.Why += fmt.Sprintf(" (%d retirement records do not verify)", snap.badAnchors)
						}
						if each == nil {
							return rep, nil
						}
						continue
					}
					prev, seq = a.Seal, a.Seq
					rep.Retired, rep.RetiredAt = a.Seq, a.At
				}
			}
			seq++
			switch {
			case e.Seq != seq:
				rep.Broken, rep.Why = e.Seq, fmt.Sprintf("expected entry %d and found %d, so entries are missing or reordered", seq, e.Seq)
			case e.Prev != prev:
				rep.Broken, rep.Why = e.Seq, "it does not follow the entry before it"
			default:
				if !c.sealed {
					rep.Broken, rep.Why = e.Seq, "its contents do not match its seal"
				} else if e.Cut > 0 {
					rep.Broken, rep.Why = e.Seq, cutWhy(e)
				}
			}
			if rep.Broken != 0 {
				if each == nil {
					return rep, nil
				}
				continue
			}
			prev = e.Seal
			seq = e.Seq
		}
	}
	if rep.Broken != 0 {
		return rep, nil
	}
	rep.Last = seq

	// And finally: does the record end where rta last said it did? Every
	// check above walks forward from the beginning and none of them can see
	// entries that are no longer there, so without this a truncated file is
	// simply a shorter one that verifies.
	h, ok := snap.head, snap.headOK
	switch {
	case !ok && rep.Entries > 0:
		rep.Broken = seq
		rep.Why = "nothing records where this record is supposed to end, so entries could have been removed from it without trace"
	case ok && h.Seq > seq:
		rep.Broken = seq + 1
		rep.Why = fmt.Sprintf("the record stops at entry %d and rta last wrote entry %d, so %s been removed from the end",
			seq, h.Seq, format.Count(int(h.Seq-seq), "entry has", "entries have")) //nolint:gosec // a gap in the ledger, counted in entries, never past an int
	}
	// Deliberately not also comparing the mark's seal against the last
	// entry's. A probe removed that comparison and broke no test, which was
	// the right answer rather than a missing one: an attacker without the
	// key cannot produce an entry at sequence N that verifies and differs,
	// so every case the comparison could catch is already caught by the
	// entry's own seal — and one with the key can rewrite the mark too. A
	// check that guards nothing is a check somebody eventually trusts.
	return rep, nil
}

// snapshot is the record as Verify walks it, taken under the lock Append
// holds for its own read-then-write, and for the same reason: Append can
// rotate mid-call, renaming the active file to a numbered one and recreating
// it empty, and Verify has to see one state or the other, never a file list
// taken before a rotation and read back by name after it. Every segment is
// opened here, its size and the marks the walk is checked against are read
// here, and the lock goes: a descriptor keeps its file through a later
// rotation's rename and a retirement's unlink, and a read that stops at the
// size taken here never meets a line written since. Held for the whole walk,
// as it was, it made every MCP call wait on a verification, half a second on
// a record at its retention ceiling, and agent metrics, a /metrics scrape and
// the doctor all verify. The end mark is read here and not after the walk,
// or the entries appended since would read as the record stopping short of
// it.
//
// No snapshot and no error is a record with nothing on disk, and rep says
// what that means.
func snapshot(rep *Report) (*ledgerSnapshot, error) {
	appendMu.Lock()
	defer appendMu.Unlock()
	release, err := filelock.Acquire(Path()+".lock", lockStale, lockRetry, lockTimeout)
	if err != nil {
		if verr := filelock.Unwritable(err); verr != nil {
			return nil, verr
		}
		return nil, fmt.Errorf("the agent log is busy: %w", err)
	}
	defer release()

	// Read before the file list, because the file list is decided by it: a
	// numbered file is part of this record when its last entry verifies
	// under this key. Missing is handled below, where "there is no key" and
	// "there is no record" are told apart.
	key, keyErr := seal.Key(keyFile, false)
	if keyErr != nil && !errors.Is(keyErr, seal.ErrMissing) {
		return nil, keyErr
	}
	files, _, foreign, err := segments(key)
	if err != nil {
		return nil, err
	}
	for _, n := range foreign {
		rep.Foreign = append(rep.Foreign, filepath.Base(segmentPath(n)))
	}
	if len(files) == 0 {
		// Nothing on disk at all. That is either a machine no agent has ever
		// called, or one whose record was removed wholesale — and with no
		// chain left to break, the high-water mark is the only thing that can
		// tell them apart.
		if keyErr != nil {
			return nil, nil
		}
		if h, ok := readHead(key); ok && h.Seq > 0 {
			rep.Broken = 1
			rep.Why = fmt.Sprintf(
				"nothing is on disk and rta last wrote entry %d, so the whole record has been removed", h.Seq)
		}
		return nil, nil
	}
	rep.Files = len(files)
	for _, p := range files {
		if info, err := os.Stat(p); err == nil {
			rep.Size += info.Size()
		}
	}
	if keyErr != nil {
		return nil, fmt.Errorf("%s exists with no seal key beside it, so it was not written by rta", Path())
	}
	anchors, badAnchors, err := readAnchors(key)
	if err != nil {
		return nil, err
	}
	snap := &ledgerSnapshot{key: key, anchors: anchors, badAnchors: badAnchors}
	snap.head, snap.headOK = readHead(key)
	for _, p := range files {
		f, err := atomicfile.Open(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			snap.close()
			return nil, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			snap.close()
			return nil, err
		}
		snap.files = append(snap.files, openSegment{f: f, size: info.Size()})
	}
	return snap, nil
}

// ledgerSnapshot is what snapshot took under the lock: every segment open with
// its size, and the marks a walk of them is checked against.
type ledgerSnapshot struct {
	key        []byte
	files      []openSegment
	anchors    map[int64]anchor
	badAnchors int
	head       head
	headOK     bool
}

type openSegment struct {
	f    *os.File
	size int64
}

func (s *ledgerSnapshot) close() {
	for _, seg := range s.files {
		_ = seg.f.Close()
	}
}

// verifyWalk runs between Verify's snapshot and its walk, with the lock let
// go: a test's way to write to the record while it is being walked.
var verifyWalk = func() {}

// cutWhy is Verify's reason for an entry written over a cut (Entry.Cut). The
// entry's number is the first one the cut took, written again: entries are
// numbered from what is on disk, so the old ones it names are gone.
func cutWhy(e Entry) string {
	if e.Seq == 1 {
		return fmt.Sprintf("when entry 1 was written nothing was left of a record rta had written to entry %d, so the whole record had been removed", e.Cut)
	}
	return fmt.Sprintf("when entry %d was written the record stopped at entry %d and rta had last written entry %d, so %s been removed from the end",
		e.Seq, e.Seq-1, e.Cut, format.Count(int(e.Cut-e.Seq+1), "entry had", "entries had")) //nolint:gosec // a gap in the ledger, counted in entries, never past an int
}

// lineReader walks a file line by line with no ceiling on a line's length.
// bufio.Scanner stops at its buffer with "token too long", and a record
// holding one oversized row — written before rows were bounded — would
// then be unreadable from that row on, in every command that reads it.
type lineReader struct {
	r    *bufio.Reader
	line string
	err  error
}

func newLineReader(r io.Reader) *lineReader { return &lineReader{r: bufio.NewReaderSize(r, 64<<10)} }

func (l *lineReader) Scan() bool {
	if l.err != nil {
		return false
	}
	line, err := l.r.ReadString('\n')
	if err != nil {
		if !errors.Is(err, io.EOF) {
			l.err = err
		}
		if line == "" {
			return false
		}
	}
	l.line = line
	return true
}

func (l *lineReader) Text() string { return l.line }
func (l *lineReader) Err() error   { return l.err }

// Clip cuts s to at most n bytes on a rune boundary, marking the cut: a
// byte-slice through a multi-byte character would put invalid UTF-8 into a
// sealed file, where it stays forever. Exported for the MCP bridge, which
// bounds what it puts in an entry before handing it over and kept a copy of
// this beside it. format.Head is the cut, from the front: walking back from
// the end one character at a time took a millisecond on a field of a
// mebibyte.
func Clip(s string, n int) string {
	head, rest := format.Head(s, n)
	if rest == 0 {
		return s
	}
	return head + "…"
}

// omittedArg is the one argument left on an entry whose arguments were too long
// for its line, and andRecords is what its note adds when the records went too.
const (
	omittedArg = "…"
	andRecords = " and records"
)

// RecordsOmitted reports whether the call named records too long for its line,
// which are not in it. An entry holding none is otherwise a call that named none,
// and a grant for that one covers every record there is.
func (e Entry) RecordsOmitted() bool {
	note, _ := e.Args[omittedArg].(string)
	return len(e.Records) == 0 && strings.Contains(note, andRecords)
}

// recordBytes is how much of a line an entry's records take.
func recordBytes(records []string) int {
	n := 0
	for _, r := range records {
		n += len(r)
	}
	return n
}

// marshalLine is an entry as the bytes that are sealed and written: its
// JSON, with every character a reader would not see as itself written as
// its escape.
//
// encoding/json escapes the C0 controls and writes everything else as it
// is, and Records hold what the call spelled, exactly: a zero-width space,
// a direction override, the tag alphabet. Written raw, a record reads as
// the bare one to whoever runs cat or tail -f on the file — and an override
// reorders the line around it — and those are the readers this file is
// kept for, people and the next agent that greps it. As an escape it reads
// as what it is, and anything that parses the line decodes the same string:
// only how the bytes are written changes, never the value. Which characters
// is textclean's rule (glyph.Seen), the one a record is shown by, so the
// file and the screen never disagree about what is in one.
//
// The line is what the seal covers (sealedLine), so the escapes are sealed
// as written, and a line written before this, with nothing to escape or
// with a character raw, verifies as it always did.
func marshalLine(e Entry) ([]byte, error) {
	body, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	return escapeUnseen(body), nil
}

// escapeUnseen writes each character in encoded JSON that a reader would not
// see as itself as its JSON escape, a pair of them past the Basic
// Multilingual Plane. Safe on the bytes after encoding for the reason
// view.EscapeActedOn gives: such a character can only stand inside a string,
// since everything outside one is printable ASCII.
func escapeUnseen(body []byte) []byte {
	var out []byte
	last := 0
	for i := 0; i < len(body); {
		if body[i] < utf8.RuneSelf && body[i] != 0x7f {
			i++
			continue
		}
		r, size := utf8.DecodeRune(body[i:])
		if glyph.Seen(r) {
			i += size
			continue
		}
		out = append(out, body[last:i]...)
		if hi, lo := utf16.EncodeRune(r); hi != utf8.RuneError {
			out = fmt.Appendf(out, `\u%04x\u%04x`, hi, lo)
		} else {
			out = fmt.Appendf(out, `\u%04x`, r)
		}
		i += size
		last = i
	}
	if out == nil {
		return body
	}
	return append(out, body[last:]...)
}

// ReadAfter is the record from just past seq onwards, oldest first, at most
// limit entries. It walks the segments forward and skips whole files whose
// last entry is at or before the cursor, so shipping from a cursor costs
// what is new and not the whole record.
//
// This is the read the shipping recipe needs and Read is not: Read keeps
// the newest entries, so `--after 0 --limit 500` on a 600-entry record
// answered 101–600 and the archive never saw the first hundred.
func ReadAfter(seq int64, limit int) ([]Entry, error) {
	files, err := Segments()
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, p := range files {
		last, err := lastEntryIn(p)
		if err != nil || last.Seq <= seq {
			continue
		}
		es, err := entriesIn(p)
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if e.Seq <= seq {
				continue
			}
			out = append(out, e)
			if limit > 0 && len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

// Recent is every entry written at or after since, oldest first, bounded by
// time rather than by count: a tile that says "calls in the last hour" must
// not stop counting at the last five hundred rows.
//
// It reads each segment from its end and stops at the first block that
// reaches back past since, because the dashboard asks this every few seconds
// for the last hour and the newest segment is up to eight megabytes of days:
// parsing all of it to count a few hundred rows was 22 ms and 48 MiB of
// garbage per ask on a segment that had nearly filled. The record is written
// in time order, which is the assumption the older segments were already
// skipped on, here applied a block at a time.
func Recent(since time.Time) ([]Entry, error) {
	files, err := Segments()
	if err != nil {
		return nil, err
	}
	var out []Entry
	for i := len(files) - 1; i >= 0; i-- {
		es, reachedBack, err := entriesSince(files[i], since)
		if err != nil {
			return nil, err
		}
		out = append(es, out...)
		if reachedBack {
			break
		}
	}
	return out, nil
}

// recentBlock is how much of a segment's end entriesSince reads at a time:
// a few hundred entries, so the last hour of a busy one is a block or two and
// the block that reaches back past it costs little more than the rest. A
// variable so a test can make lines straddle blocks without writing a
// quarter of a megabyte to do it.
var recentBlock int64 = 256 << 10

// entriesSince is the entries of one segment written at or after since,
// oldest first, read backwards a block at a time. reachedBack says a block
// began with an entry from before since, so nothing earlier in this file or
// in an earlier one can be wanted.
//
// A line that straddles two blocks is joined from its halves before it is
// parsed, and one longer than a block — a row written before rows were
// bounded — simply keeps growing the carried half until its start is found.
func entriesSince(path string, since time.Time) (kept []Entry, reachedBack bool, err error) {
	f, err := atomicfile.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	var blocks [][]Entry
	var carry []byte
	for end := info.Size(); end > 0 && !reachedBack; {
		start := max(end-recentBlock, 0)
		data := make([]byte, int(end-start)+len(carry))
		if _, err := f.ReadAt(data[:end-start], start); err != nil && !errors.Is(err, io.EOF) {
			return nil, false, err
		}
		copy(data[end-start:], carry)
		end = start
		if start > 0 {
			// Up to the first newline is the tail of a line that began in the
			// block before this one; it waits for its start.
			cut := bytes.IndexByte(data, '\n')
			if cut < 0 {
				carry = data
				continue
			}
			carry = data[:cut]
			data = data[cut+1:]
		}
		var block []Entry
		for _, line := range bytes.Split(data, []byte{'\n'}) {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			var e Entry
			// A corrupt line is skipped here as entriesIn skips it; Verify is
			// what reports it.
			if json.Unmarshal(line, &e) != nil {
				continue
			}
			block = append(block, e)
		}
		if len(block) > 0 && block[0].At.Before(since) {
			reachedBack = true
		}
		blocks = append(blocks, block)
	}
	for i := len(blocks) - 1; i >= 0; i-- {
		for _, e := range blocks[i] {
			if !e.At.Before(since) {
				kept = append(kept, e)
			}
		}
	}
	return kept, reachedBack, nil
}
