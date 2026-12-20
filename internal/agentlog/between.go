package agentlog

import (
	"encoding/json"
	"strings"
	"time"
)

// Brief is an entry without its arguments and seal: when the call was
// recorded, what it was and on which records, which server and client it came
// through, and what became of it. It is the part of the record an AI CLI's own
// report of the same call is matched to (builtin/agent), read a window at a
// time.
//
// **Its own type, beside Call and not in it.** Call is what a count splits on,
// decoded for every entry of the record on each scrape of `agent metrics`;
// the fields a match needs — a time, above all, which costs a parse per line
// — would make that walk dearer for a reader that never uses them.
type Brief struct {
	At       time.Time     `json:"at"`
	Cap      string        `json:"capability"`
	Tool     string        `json:"tool,omitempty"`
	Session  string        `json:"session,omitempty"`
	Client   string        `json:"client,omitempty"`
	Outcome  Outcome       `json:"outcome"`
	Auth     Authorization `json:"auth"`
	Code     string        `json:"code,omitempty"`
	Records  []string      `json:"records,omitempty"`
	Revealed bool          `json:"revealed,omitempty"`
}

// Between is every call recorded from from to to, both included, oldest
// first. Corrupt lines are skipped as Read skips them; Verify is what reports
// them.
func Between(from, to time.Time) ([]Brief, error) { return between(from, to, false) }

// RevealedBetween is Between of the calls that handed an agent a stored
// value.
//
// They are found by a byte search before anything is decoded: the dashboard
// asks for a day of them every few seconds, and a reveal is a few lines in
// thousands. The search cannot keep a line that did not reveal: an argument
// named revealed holds the same bytes, and the decoded field decides.
func RevealedBetween(from, to time.Time) ([]Brief, error) { return between(from, to, true) }

// revealedMark is how Revealed reads in a line rta wrote.
const revealedMark = `"revealed":true`

func between(from, to time.Time, revealedOnly bool) ([]Brief, error) {
	files, err := Segments()
	if err != nil {
		return nil, err
	}
	var out []Brief
	for _, p := range files {
		// A segment that ended before the window holds nothing in it, and its
		// end is read without reading it. One whose end does not read is read
		// whole: slower, and nothing lost. So is one whose last line names no
		// time, which says nothing about when the segment ended: taken as the
		// zero time, it read as ended before every window and hid the calls
		// above it.
		if last, err := lastEntryIn(p); err == nil && last.Seq > 0 && !last.At.IsZero() && last.At.Before(from) {
			continue
		}
		err := eachLine(p, func(line string) {
			if at, ok := atOf(line); ok && (at.Before(from) || at.After(to)) {
				return
			}
			if revealedOnly && !strings.Contains(line, revealedMark) {
				return
			}
			var b Brief
			if json.Unmarshal([]byte(line), &b) != nil || b.At.IsZero() ||
				b.At.Before(from) || b.At.After(to) || (revealedOnly && !b.Revealed) {
				return
			}
			out = append(out, b)
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// atOf is when a line was recorded, read from where rta writes it — right
// after the sequence number, in Entry's field order — so that a line outside
// a window is passed over without being decoded. A line that does not begin
// that way is not read here, and its caller decodes it whole.
func atOf(line string) (time.Time, bool) {
	const key = `"at":"`
	// `{"seq":` and nineteen digits and a comma come before it at most.
	head := line[:min(len(line), 40)]
	i := strings.Index(head, key)
	if i < 0 {
		return time.Time{}, false
	}
	rest := line[i+len(key):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, rest[:end])
	return t, err == nil
}
