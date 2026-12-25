package usage

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/plans"
)

// statusLineSeen is how many sessions' last totals a file's cursor keeps: a
// month of one person's sessions, and a session older than that left in a
// month's file is one that ended.
const statusLineSeen = 256

var statusLineMark = []byte(`"session"`)

// statusLineReader reads the totals rta's status line kept for a CLI whose
// history it has no other way to count (plans.RecordTotals): Antigravity's,
// in a database of its own. Each line is a session's totals so far, so what
// it adds is the difference from the session's line before it.
//
// Each counter is its own: one lower than the session's line before is that
// count started over, and its whole figure is what is new, whatever the
// others did. A line with no cost, which the status line can leave out, is
// one at the cost the session had, and not a cost that started over: the
// next line's would otherwise be counted whole.
//
// What a call is, is a guess here: the line is written when the totals move,
// and a response that only took tokens in is not one. A call is counted when
// the tokens out grew.
type statusLineReader struct{}

func (statusLineReader) cli() string { return "statusline" }

func (statusLineReader) files(root string, l *listing) ([]string, error) {
	if l.over() {
		return nil, nil
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), plans.TotalsPrefix) && strings.HasSuffix(e.Name(), ".jsonl") {
			out = append(out, filepath.Join(root, e.Name()))
		}
	}
	return out, nil
}

type statusLineLast struct {
	CLI     string    `json:"cli"`
	Session string    `json:"session"`
	At      time.Time `json:"at"`
	plans.Totals
}

func (statusLineReader) read(f *os.File, st *File, s sink, deadline time.Time) (int64, int, json.RawMessage, error) {
	var last []statusLineLast
	_ = json.Unmarshal(st.State, &last) // a cursor that does not read is one with nothing remembered
	next, long, err := scanLines(f, st.Offset, lineBound, statusLineMark, deadline, func(line []byte) {
		var l plans.TotalsLine
		if json.Unmarshal(line, &l) != nil || l.CLI == "" || l.Session == "" {
			return
		}
		from := plans.Totals{}
		if l.Was != nil {
			from = *l.Was
		}
		i := slices.IndexFunc(last, func(x statusLineLast) bool { return x.CLI == l.CLI && x.Session == l.Session })
		if i >= 0 {
			from = last[i].Totals
			last = slices.Delete(last, i, i+1)
		}
		if l.USD == 0 {
			l.USD = from.USD
		}
		last = append(last, statusLineLast{CLI: l.CLI, Session: l.Session, At: l.At, Totals: l.Totals})
		grew := plans.Totals{In: grown(l.In, from.In), Out: grown(l.Out, from.Out), USD: grown(l.USD, from.USD)}
		if grew == (plans.Totals{}) {
			return
		}
		c := Counts{Input: grew.In, Output: grew.Out, OwnUSD: grew.USD}
		if grew.Out > 0 {
			c.Calls = 1
		}
		s.add(l.At, Key{CLI: l.CLI, Model: l.Model, Project: s.project(l.Cwd), Session: l.Session}, c)
	})
	if err != nil {
		return st.Offset, 0, st.State, err
	}
	inorder.By(last, func(a, b statusLineLast) int { return a.At.Compare(b.At) })
	if n := len(last) - statusLineSeen; n > 0 {
		last = last[n:]
	}
	data, err := json.Marshal(last)
	if err != nil {
		return st.Offset, 0, st.State, err
	}
	return next, long, data, nil
}

// grown is what a running total added since it was from: all of it when it
// is lower, a count that started over.
func grown[N int64 | float64](now, from N) N {
	if now < from {
		return now
	}
	return now - from
}

// letGoOfMonths removes the status line totals of every month that ended
// before since: what they added is dropped from the tally at the same age
// (Tally.Compact), so the file is nothing a view can show.
func letGoOfMonths(dataDir string, since time.Time) {
	entries, err := os.ReadDir(plans.TotalsDir(dataDir))
	if err != nil {
		return
	}
	for _, e := range entries {
		month, ok := strings.CutPrefix(e.Name(), plans.TotalsPrefix)
		if !ok || !e.Type().IsRegular() {
			continue
		}
		month, ok = strings.CutSuffix(month, ".jsonl")
		start, err := time.Parse("2006-01", month)
		if !ok || err != nil {
			continue
		}
		if start.AddDate(0, 1, 0).Before(since) {
			_ = os.Remove(filepath.Join(plans.TotalsDir(dataDir), e.Name()))
		}
	}
}
