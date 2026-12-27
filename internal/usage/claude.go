package usage

import (
	"bytes"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// claudeSeen is how many replies a transcript's cursor remembers. Claude Code
// writes a reply once per content block while it streams, with the same
// counts each time, and the copies follow one another: a later copy can only
// repeat one of the last few replies, and the cursor keeps the last eight.
//
// **Few, because the tally keeps a cursor for every transcript on disk.**
// Claude Code keeps thousands a month (most of them subagents') and a person
// can tell it to keep them for a year. At 64 remembered replies the cursors
// were most of the tally, and a year of such history made it larger than
// Load reads. Each reply is kept as a hash for the same reason (replyKey).
const claudeSeen = 8

var (
	claudeUsage  = []byte(`"usage"`)
	claudeLimits = []byte(`"quotaLimits"`)
	// claudeRole marks a line too long to read as a reply not counted. A
	// reply's usage comes after its content, past where a skipped line is
	// looked at when the content is what made it long, and its role comes
	// before; a tool's output handed back in a user's line can be as long,
	// carry a "usage" of its own (a subagent's) and hold no call.
	claudeRole = []byte(`"role":"assistant"`)
)

// claudeReader reads Claude Code's transcripts: a reply's usage, and the
// refusals of its plan's limits, which Claude Code says only there.
type claudeReader struct{}

func (claudeReader) cli() string { return "claude" }

// files are the sessions' transcripts, projects/<project>/<session>.jsonl,
// and their subagents', projects/<project>/<session>/subagents/*.jsonl. A
// subagent's replies carry the session they ran in, so they count to it.
func (claudeReader) files(root string, l *listing) ([]string, error) {
	projects := filepath.Join(root, "projects")
	if l.over() {
		return nil, nil
	}
	dirs, err := os.ReadDir(projects)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		if l.over() {
			return out, nil
		}
		dir := filepath.Join(projects, d.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			l.failed(dir, err)
			continue
		}
		for _, e := range entries {
			switch {
			case e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".jsonl"):
				out = append(out, filepath.Join(dir, e.Name()))
			case e.IsDir():
				if l.over() {
					return out, nil
				}
				out = append(out, jsonlIn(filepath.Join(dir, e.Name(), "subagents"), l)...)
			}
		}
	}
	return out, nil
}

// jsonlIn is the regular .jsonl files in dir, none when it cannot be read,
// which l counts unless dir is not there: most sessions have no subagents.
func jsonlIn(dir string, l *listing) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		l.failed(dir, err)
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".jsonl") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

type claudeLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	RequestID string `json:"requestId"`
	// Sidechain says a subagent wrote the line.
	Sidechain *bool `json:"isSidechain"`
	Message   *struct {
		ID    string       `json:"id"`
		Model string       `json:"model"`
		Usage *claudeCount `json:"usage"`
	} `json:"message"`
	QuotaLimits *struct {
		Status        string      `json:"status"`
		RateLimitType string      `json:"rateLimitType"`
		ResetsAt      json.Number `json:"resetsAt"`
	} `json:"quotaLimits"`
}

type claudeCount struct {
	Input         int64 `json:"input_tokens"`
	CacheCreation int64 `json:"cache_creation_input_tokens"`
	CacheRead     int64 `json:"cache_read_input_tokens"`
	Creation      *struct {
		Minutes5 int64 `json:"ephemeral_5m_input_tokens"`
		Hour1    int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
	Output        int64 `json:"output_tokens"`
	OutputDetails struct {
		Thinking int64 `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
	ServerToolUse struct {
		WebSearch int64 `json:"web_search_requests"`
	} `json:"server_tool_use"`
	Speed string `json:"speed"`
	Geo   string `json:"inference_geo"`
}

type claudeState struct {
	Seen []string `json:"seen,omitempty"`
	conversation
	// Side says the conversation is an agent's. An older Claude Code wrote its agents'
	// calls into the session's transcript, among the session's own: those are other
	// conversations, and only the one the transcript began with is followed.
	Side bool        `json:"side,omitempty"`
	Last claudeCache `json:"last,omitzero"`
}

func (claudeReader) read(f *os.File, st *File, s sink, deadline time.Time) (int64, int, json.RawMessage, error) {
	var state claudeState
	// A cursor that does not read is one with nothing remembered: at worst a
	// reply straddling this read and the last counts twice.
	_ = json.Unmarshal(st.State, &state)
	state.readFrom(st.Offset)
	seen := make(map[string]bool, len(state.Seen))
	for _, k := range state.Seen {
		seen[k] = true
	}
	next, long, err := scanLines(f, st.Offset, lineBound, claudeRole, deadline, func(line []byte) {
		if !bytes.Contains(line, claudeUsage) && !bytes.Contains(line, claudeLimits) {
			return
		}
		var l claudeLine
		if json.Unmarshal(line, &l) != nil {
			return
		}
		at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			return
		}
		if q := l.QuotaLimits; q != nil && q.Status == "rejected" && q.RateLimitType != "" {
			if resets, ok := unixTime(q.ResetsAt); ok {
				s.refuse(Refusal{CLI: "claude", Root: s.root, Window: q.RateLimitType, At: at, Resets: resets})
			}
		}
		m := l.Message
		if l.Type != "assistant" || m == nil || m.Usage == nil || m.Model == "" || m.Model == "<synthetic>" {
			return
		}
		if m.ID != "" {
			key := replyKey(m.ID, l.RequestID)
			if seen[key] {
				return
			}
			seen[key] = true
			state.Seen = append(state.Seen, key)
			if len(state.Seen) > claudeSeen {
				delete(seen, state.Seen[0])
				state.Seen = state.Seen[1:]
			}
		}
		c, prompt := m.Usage.counts()
		var tier []string
		if m.Usage.Speed == TierFast {
			tier = append(tier, TierFast)
		}
		if m.Usage.Geo == TierUS {
			tier = append(tier, TierUS)
		}
		if limit := s.longAbove(m.Model); limit > 0 && prompt > limit {
			tier = append(tier, TierLong)
		}
		var caller string
		side := l.Sidechain != nil && *l.Sidechain
		switch {
		case side:
			caller = CallerSubagent
		case l.Sidechain != nil:
			caller = CallerSession
		}
		if state.New {
			state.Side = side
		}
		if side == state.Side {
			c.Causes = state.called(prompt, c.Read)
			if state.First > 0 {
				c.Causes.Resent = state.Last.sentAgain(at, m.Model, c, state.First)
			}
		}
		s.add(at, Key{CLI: "claude", Model: m.Model, Project: s.project(l.Cwd), Tier: JoinTier(tier...), Session: l.SessionID,
			Caller: caller, Prompt: PromptOf(prompt)}, c)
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

// replyKey is how a cursor remembers a reply: a 64-bit hash of its message
// and request ids, a dozen bytes where the two ids are sixty. Two of the
// last few replies of one transcript sharing one is a chance in 2^64.
func replyKey(message, request string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(message))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(request))
	return strconv.FormatUint(h.Sum64(), 36)
}

// counts is the reply's usage in Counts' terms, and its prompt: every input
// token, cached or not, which is what a long-context price is decided by.
// Claude Code's input_tokens already leaves the cache out.
func (u *claudeCount) counts() (Counts, int64) {
	c := Counts{
		Calls:     1,
		Input:     max(0, u.Input),
		Read:      max(0, u.CacheRead),
		Output:    max(0, u.Output),
		Reasoning: max(0, u.OutputDetails.Thinking),
		Searches:  max(0, u.ServerToolUse.WebSearch),
	}
	if u.Creation != nil && u.Creation.Minutes5+u.Creation.Hour1 > 0 {
		c.Write5m, c.Write1h = max(0, u.Creation.Minutes5), max(0, u.Creation.Hour1)
	} else {
		c.Write5m = max(0, u.CacheCreation)
	}
	return c, c.Input + c.Read + c.Write5m + c.Write1h
}

// unixTime reads a time given in Unix seconds, or milliseconds when it is far
// too large to be seconds.
func unixTime(n json.Number) (time.Time, bool) {
	v, err := n.Int64()
	if err != nil || v <= 0 {
		return time.Time{}, false
	}
	if v > 1e12 {
		return time.UnixMilli(v).UTC(), true
	}
	return time.Unix(v, 0).UTC(), true
}
