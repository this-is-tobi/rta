package plans

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/atomicfile"
)

// TotalsPrefix starts the name of every file RecordTotals writes.
const TotalsPrefix = "statusline-"

// rememberedTotals is how many sessions' last totals RecordTotals keeps to
// tell a reading that moved from one that did not. A status line runs every
// few seconds for each open session; one forgotten only costs a line written
// again with the same totals, which the reading of the files counts as
// nothing.
const rememberedTotals = 256

// largestLast is the most of the remembered totals that is read: 256 entries
// of a few hundred bytes.
const largestLast = 256 << 10

// Totals is what a session took and gave so far, and what its CLI says that
// cost, by its status line.
type Totals struct {
	In  int64   `json:"in"`
	Out int64   `json:"out"`
	USD float64 `json:"usd,omitempty"`
}

// TotalsLine is one line of the files RecordTotals writes.
//
// Was is the totals the line before it for the same session had, wherever
// that line was: the files are split by month, and the reading of a file
// counts each line as the difference from the one before it, so a session
// that runs past midnight on the last of the month would otherwise have its
// whole spend so far counted again by the next month's first line.
type TotalsLine struct {
	At      time.Time `json:"at"`
	CLI     string    `json:"cli"`
	Session string    `json:"session"`
	Model   string    `json:"model,omitempty"`
	Cwd     string    `json:"cwd,omitempty"`
	Totals
	Was *Totals `json:"was,omitempty"`
}

// TotalsDir is where the status lines' totals are kept: beside the token
// tally (internal/usage), which reads them, and outside the state directory
// the record's pruning ages.
func TotalsDir(dataDir string) string { return filepath.Join(activity.Dir(dataDir), "tally") }

// TotalsFile is the file the totals read at at go to, one a month: whole
// months are what the tally keeps or lets go of (hooks.usage_keep).
func TotalsFile(dataDir string, at time.Time) string {
	return filepath.Join(TotalsDir(dataDir), TotalsPrefix+at.UTC().Format("2006-01")+".jsonl")
}

type lastTotals struct {
	CLI     string    `json:"cli"`
	Session string    `json:"session"`
	At      time.Time `json:"at"`
	Totals
}

func lastTotalsPath(dataDir string) string {
	return filepath.Join(TotalsDir(dataDir), TotalsPrefix+"last.json")
}

// readLastTotals is what RecordTotals last wrote for each session it
// remembers. One that cannot be read is none: the next line then carries no
// Was, which costs only a session crossing a month on that line.
func readLastTotals(dataDir string) []lastTotals {
	data, err := atomicfile.ReadCapped(lastTotalsPath(dataDir), largestLast)
	if err != nil {
		return nil
	}
	var doc struct {
		V    int          `json:"v"`
		Last []lastTotals `json:"last"`
	}
	if json.Unmarshal(data, &doc) != nil || doc.V != 1 {
		return nil
	}
	return doc.Last
}

// RecordTotals keeps the token totals r carries for cli's session, when they
// differ from the last ones kept for it: they are the only count rta has of a
// CLI whose history it cannot read. A reading with no totals or no session
// is nothing to keep, and one with totals and no cost keeps the cost the
// session last had: a status line can leave the figure out, and a cost that
// went to nothing would read as a session that started over.
//
// Two status lines writing at once can both write the same totals; the
// reading of the files counts the second as nothing, which is why the files
// hold totals and not what each line added.
func RecordTotals(dataDir, cli string, at time.Time, r Reading) error {
	if r.Session == "" || r.In == nil || r.Out == nil {
		return nil
	}
	now := Totals{In: *r.In, Out: *r.Out}
	last := readLastTotals(dataDir)
	i := slices.IndexFunc(last, func(l lastTotals) bool { return l.CLI == cli && l.Session == r.Session })
	switch {
	case r.Cost != nil:
		now.USD = *r.Cost
	case i >= 0:
		now.USD = last[i].USD
	}
	line := TotalsLine{At: at.UTC(), CLI: cli, Session: r.Session, Model: r.Model, Cwd: r.Cwd, Totals: now}
	if i >= 0 {
		if last[i].Totals == now {
			return nil
		}
		was := last[i].Totals
		line.Was = &was
		last = slices.Delete(last, i, i+1)
	}
	data, err := json.Marshal(line)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(TotalsDir(dataDir), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(TotalsFile(dataDir, at), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(data, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	last = append(last, lastTotals{CLI: cli, Session: r.Session, At: at.UTC(), Totals: now})
	slices.SortStableFunc(last, func(a, b lastTotals) int { return a.At.Compare(b.At) })
	if n := len(last) - rememberedTotals; n > 0 {
		last = last[n:]
	}
	state, err := json.Marshal(struct {
		V    int          `json:"v"`
		Last []lastTotals `json:"last"`
	}{1, last})
	if err != nil {
		return err
	}
	return atomicfile.Write(lastTotalsPath(dataDir), state, 0o600)
}
