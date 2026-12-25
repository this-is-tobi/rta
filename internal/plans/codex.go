package plans

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/inorder"
)

// codexFiles is how many of the most recently written rollouts are read, and
// codexTails how much of the end of each, in turn, until one holds figures.
// The figures ride on every token_count event, which each answer writes, so
// the newest file's last few kilobytes nearly always hold them: the
// dashboard reads them on every refresh, and a session runs to tens of
// megabytes. A longer tail is read only when an answer was followed by that
// much output, and none past 4 MiB, so that a long session is never read
// whole. A few files cover a session that ended without figures.
const codexFiles = 3

var codexTails = [...]int64{64 << 10, 1 << 20, 4 << 20}

// Codex is the plan's latest figures as Codex recorded them in its session
// history: the rate_limits of the newest token_count event, which carries
// the primary (five-hour) and secondary (weekly) windows the server
// reported, each as the share used — which can pass 100 — and when it
// resets.
//
// A rollout is `<codexHome>/sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl`,
// one JSON object a line: {"timestamp", "type", "payload"}, where a
// token_count is an event_msg whose payload's own type says so. Archived
// sessions are older by definition and are not read. No history at all is
// no plan, not an error.
func Codex(codexHome string) (Snapshot, bool, error) {
	// An empty home is none: joined, it would read the working directory's
	// sessions, which are nobody's plan.
	if codexHome == "" {
		return Snapshot{}, false, nil
	}
	files, err := codexRecent(filepath.Join(codexHome, "sessions"))
	if errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	inorder.By(files, func(a, b codexFile) int { return b.modified.Compare(a.modified) })
	var best Snapshot
	found := false
	for _, f := range files[:min(len(files), codexFiles)] {
		s, ok := codexLatest(f.path)
		if ok && (!found || s.At.After(best.At)) {
			best, found = s, true
		}
	}
	return best, found, nil
}

// codexDays is how many days back from the newest day of history every
// rollout is looked at. A rollout stays under the day its session began, and
// `codex resume` appends to it there, so the most recently written is not
// always under the newest day. But a heavy user's year is thousands of
// rollouts, each one a stat, and the dashboard reads the figures on every
// refresh: past the span, days are read only until codexFiles rollouts are
// found. A session resumed more than a month after it began shows the
// figures before it, with their age, until another writes newer ones.
const codexDays = 31

type codexFile struct {
	path     string
	modified time.Time
}

// codexRecent is the rollouts under root's YYYY/MM/DD directories, newest day
// first, within codexDays of the newest and then until there are
// codexFiles of them. A directory that does not read hides no other, but a
// root that does not read is an error.
func codexRecent(root string) ([]codexFile, error) {
	years, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var files []codexFile
	var newest time.Time
	for _, y := range newestFirst(years) {
		months, _ := os.ReadDir(filepath.Join(root, y))
		for _, m := range newestFirst(months) {
			days, _ := os.ReadDir(filepath.Join(root, y, m))
			for _, d := range newestFirst(days) {
				day, err := time.Parse("2006/01/02", y+"/"+m+"/"+d)
				if err != nil {
					continue
				}
				if newest.IsZero() {
					newest = day
				}
				if len(files) >= codexFiles && newest.Sub(day) >= codexDays*24*time.Hour {
					return files, nil
				}
				files = append(files, rollouts(filepath.Join(root, y, m, d))...)
			}
		}
	}
	return files, nil
}

// newestFirst is the names of the directories among entries, in reverse
// order: Codex pads its years, months and days, so that is newest first.
func newestFirst(entries []os.DirEntry) []string {
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	slices.Reverse(names)
	return names
}

// rollouts is the rollout files of one day's directory, with when each was
// last written.
func rollouts(dir string) []codexFile {
	entries, _ := os.ReadDir(dir)
	var out []codexFile
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(name, "rollout-") || filepath.Ext(name) != ".jsonl" {
			continue
		}
		if info, err := e.Info(); err == nil {
			out = append(out, codexFile{filepath.Join(dir, name), info.ModTime()})
		}
	}
	return out
}

// codexLatest is the figures of the last token_count in the tail of one
// rollout that carries any. A line that does not read — the one Codex is
// writing as this reads, or the first of a tail cut mid-line — is passed
// over for the one before it.
func codexLatest(path string) (Snapshot, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Snapshot{}, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return Snapshot{}, false
	}
	for _, n := range codexTails {
		n = min(n, info.Size())
		tail := make([]byte, n)
		if _, err := f.ReadAt(tail, info.Size()-n); err != nil && !errors.Is(err, io.EOF) {
			return Snapshot{}, false
		}
		if s, ok := latestIn(tail); ok {
			return s, true
		}
		if n == info.Size() {
			break
		}
	}
	return Snapshot{}, false
}

// latestIn is the figures of the last token_count in tail that carries any.
func latestIn(tail []byte) (Snapshot, bool) {
	lines := bytes.Split(tail, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if !bytes.Contains(line, []byte(`"token_count"`)) || !bytes.Contains(line, []byte(`"rate_limits"`)) {
			continue
		}
		var doc struct {
			Timestamp string `json:"timestamp"`
			Type      string `json:"type"`
			Payload   struct {
				Type   string `json:"type"`
				Limits *struct {
					Primary   *codexWindow `json:"primary"`
					Secondary *codexWindow `json:"secondary"`
					Plan      any          `json:"plan_type"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &doc) != nil || doc.Type != "event_msg" || doc.Payload.Type != "token_count" ||
			doc.Payload.Limits == nil {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, doc.Timestamp)
		if err != nil {
			continue
		}
		s := Snapshot{CLI: "codex", Source: SourceHistory, At: at}
		if plan, ok := doc.Payload.Limits.Plan.(string); ok {
			s.Plan = name(plan)
		}
		for _, w := range []struct {
			name string
			got  *codexWindow
		}{{"primary", doc.Payload.Limits.Primary}, {"secondary", doc.Payload.Limits.Secondary}} {
			if w.got == nil || w.got.Used == nil {
				continue
			}
			window := Window{Name: w.name, Used: w.got.Used}
			if w.got.Minutes != nil {
				window.Minutes = int(*w.got.Minutes)
			}
			window.Label = codexLabel(w.name, window.Minutes)
			if w.got.Resets != nil && *w.got.Resets > 0 {
				window.Resets = time.Unix(*w.got.Resets, 0)
			}
			s.Windows = append(s.Windows, window)
		}
		if len(s.Windows) > 0 {
			return s, true
		}
	}
	return Snapshot{}, false
}

type codexWindow struct {
	Used    *float64 `json:"used_percent"`
	Minutes *int64   `json:"window_minutes"`
	Resets  *int64   `json:"resets_at"` // epoch seconds
}

// codexLabel names a window by its length, which is what Codex says of it:
// "primary" and "secondary" mean nothing to a person, five hours and a week
// do.
func codexLabel(name string, minutes int) string {
	switch {
	case minutes <= 0:
		return name
	case minutes == 7*24*60:
		return "week"
	case minutes == 24*60:
		return "day"
	case minutes%(24*60) == 0:
		return strconv.Itoa(minutes/(24*60)) + "d"
	case minutes%60 == 0:
		return strconv.Itoa(minutes/60) + "h"
	}
	return strconv.Itoa(minutes) + "m"
}
