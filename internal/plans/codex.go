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
)

// codexFiles is how many of the most recently written rollouts are read, and
// codexTail how much of the end of each. The figures ride on every
// token_count event, so the newest file's last few events hold them; a few
// files cover a session that ended without one, and the tail keeps a long
// session from being read whole on every look.
const (
	codexFiles = 3
	codexTail  = 4 << 20
)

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
	root := filepath.Join(codexHome, "sessions")
	type candidate struct {
		path     string
		modified time.Time
	}
	var files []candidate
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			return nil // one unreadable day hides no other
		}
		name := d.Name()
		if d.IsDir() || !d.Type().IsRegular() || !strings.HasPrefix(name, "rollout-") || filepath.Ext(name) != ".jsonl" {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files = append(files, candidate{path, info.ModTime()})
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	slices.SortFunc(files, func(a, b candidate) int { return b.modified.Compare(a.modified) })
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

// codexLatest is the figures of the last token_count in the tail of one
// rollout that carries any. A line that does not read — the one Codex is
// writing as this reads, or the first of a tail cut mid-line — is passed
// over for the one before it.
func codexLatest(path string) (Snapshot, bool) {
	tail, err := readTail(path, codexTail)
	if err != nil {
		return Snapshot{}, false
	}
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

// readTail is the last n bytes of the file at path, or all of it when it is
// shorter.
func readTail(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > n {
		if _, err := f.Seek(info.Size()-n, io.SeekStart); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(io.LimitReader(f, n))
}
