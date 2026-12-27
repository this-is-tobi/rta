package usage

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// copilotSeen is how many calls a session's cursor remembers. Copilot CLI
// writes a call's record again when it settles its accounting, close to the
// first: the last few dozen are all a repeat can be.
const copilotSeen = 64

var (
	copilotMarker = []byte(`"session.`)
	copilotRecord = []byte(`"session.usage_record"`)
)

// copilotReader reads Copilot CLI's session events: each call's tokens, and
// the session's credits and premium requests as Copilot totals them.
//
// **Credits come from the session's totals, not from its calls.** A call's
// own record carries what it cost in credits, but the session's checkpoints
// and its shutdown say more than the calls add up to (2,794 credits against
// 2,620 in one session measured here): they are what Copilot charged. So a
// call adds tokens, and the credits and premium requests are the difference
// of the session's running totals, at the hour each total was written.
type copilotReader struct{}

func (copilotReader) cli() string { return "copilot" }

// files are session-state/<session>/events.jsonl, one per session.
func (copilotReader) files(root string, l *listing) ([]string, error) {
	dir := filepath.Join(root, "session-state")
	if l.over() {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if l.over() {
			return out, nil
		}
		path := filepath.Join(dir, e.Name(), "events.jsonl")
		info, err := os.Lstat(path)
		if err != nil {
			l.failed(path, err)
			continue
		}
		if info.Mode().IsRegular() {
			out = append(out, path)
		}
	}
	return out, nil
}

type copilotLine struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

type copilotUsage struct {
	Usage struct {
		Model      string `json:"model"`
		Input      int64  `json:"inputTokens"`
		CacheRead  int64  `json:"cacheReadTokens"`
		CacheWrite int64  `json:"cacheWriteTokens"`
		Output     int64  `json:"outputTokens"`
		Reasoning  int64  `json:"reasoningTokens"`
		IsByok     bool   `json:"isByok"`
		ByokKind   string `json:"byokKind"`
		Initiator  string `json:"initiator"`
		Accounting struct {
			UsageID string `json:"usageId"`
		} `json:"accounting"`
	} `json:"usage"`
}

type copilotTotals struct {
	NanoAIU *float64 `json:"totalNanoAiu"`
	Premium *float64 `json:"totalPremiumRequests"`
}

type copilotStartData struct {
	Context struct {
		Cwd     string `json:"cwd"`
		GitRoot string `json:"gitRoot"`
	} `json:"context"`
}

type copilotError struct {
	ErrorType string `json:"errorType"`
}

type copilotState struct {
	Project string   `json:"project,omitempty"`
	Seen    []string `json:"seen,omitempty"`
	NanoAIU float64  `json:"aiu,omitempty"`
	Premium float64  `json:"premium,omitempty"`
	conversation
}

func (copilotReader) read(f *os.File, st *File, s sink, deadline time.Time) (int64, int, json.RawMessage, error) {
	var state copilotState
	_ = json.Unmarshal(st.State, &state) // a cursor that does not read is one with nothing remembered
	state.readFrom(st.Offset)
	seen := make(map[string]bool, len(state.Seen))
	for _, id := range state.Seen {
		seen[id] = true
	}
	// The directory is the session: Copilot names it by the session's id.
	session := filepath.Base(filepath.Dir(f.Name()))
	key := func(model, provider string) Key {
		return Key{CLI: "copilot", Model: model, Provider: provider, Project: state.Project, Session: session}
	}
	next, long, err := scanLines(f, st.Offset, lineBound, copilotRecord, deadline, func(line []byte) {
		if !bytes.Contains(line, copilotMarker) {
			return
		}
		var l copilotLine
		if json.Unmarshal(line, &l) != nil {
			return
		}
		at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			return
		}
		switch l.Type {
		case "session.start":
			var d copilotStartData
			if json.Unmarshal(l.Data, &d) == nil {
				state.Project = d.Context.GitRoot
				if state.Project == "" {
					state.Project = s.project(d.Context.Cwd)
				}
			}
		case "session.usage_record":
			var d copilotUsage
			if json.Unmarshal(l.Data, &d) != nil || d.Usage.Model == "" {
				return
			}
			u := d.Usage
			if id := u.Accounting.UsageID; id != "" {
				if seen[id] {
					return
				}
				seen[id] = true
				state.Seen = append(state.Seen, id)
				if len(state.Seen) > copilotSeen {
					delete(seen, state.Seen[0])
					state.Seen = state.Seen[1:]
				}
			}
			provider := ProviderPlan
			if u.IsByok || u.ByokKind != "" {
				provider = ProviderOwnKey
			}
			read, write := max(0, u.CacheRead), max(0, u.CacheWrite)
			// Copilot's input counts its cache reads and writes; Counts'
			// does not.
			c := Counts{Calls: 1, Input: max(0, u.Input-read-write), Read: read, Write5m: write, Output: max(0, u.Output), Reasoning: max(0, u.Reasoning)}
			k := key(u.Model, provider)
			k.Prompt = PromptOf(u.Input)
			// What started the call: the person's message, the agent going on
			// with its tools, or an agent it handed work to.
			switch u.Initiator {
			case "user", "agent":
				k.Caller = CallerSession
				// An agent's calls stand among the session's with nothing to
				// say which agent made one, so only the session's start is known.
				c.Causes = state.called(u.Input, read)
			case "sub-agent":
				k.Caller = CallerSubagent
			}
			// The prompt the long-context price is for is all the model
			// was sent, which Copilot's input is, cache and all.
			if limit := s.longAbove(u.Model); limit > 0 && u.Input > limit {
				k.Tier = TierLong
			}
			s.add(at, k, c)
		case "session.usage_checkpoint", "session.shutdown":
			var d copilotTotals
			if json.Unmarshal(l.Data, &d) != nil {
				return
			}
			var c Counts
			if d.NanoAIU != nil {
				c.NanoAIU = int64(sinceLast(&state.NanoAIU, *d.NanoAIU))
			}
			if d.Premium != nil {
				c.Premium = sinceLast(&state.Premium, *d.Premium)
			}
			s.add(at, key("", ProviderPlan), c)
		case "session.error":
			var d copilotError
			// A quota error is Copilot's monthly allowance spent: it comes
			// back on the 1st at 00:00 UTC, when every Copilot allowance
			// resets.
			if json.Unmarshal(l.Data, &d) == nil && d.ErrorType == "quota" {
				month := at.UTC()
				resets := time.Date(month.Year(), month.Month()+1, 1, 0, 0, 0, 0, time.UTC)
				s.refuse(Refusal{CLI: "copilot", Root: s.root, Window: "quota", At: at, Resets: resets})
			}
		}
	})
	if err != nil {
		return st.Offset, 0, st.State, err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return st.Offset, 0, st.State, err
	}
	return next, long, data, nil
}

// sinceLast is what a running total grew by since *last, which it then
// becomes. A total lower than the last started over, so all of it is new.
func sinceLast(last *float64, total float64) float64 {
	grew := total - *last
	if total < *last {
		grew = total
	}
	*last = total
	return max(0, grew)
}
