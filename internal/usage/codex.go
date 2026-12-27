package usage

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// forkCopy is how long after a forked rollout's own start a token count can
// still be the parent's, copied in: Codex writes the parent's history into a
// fork as it starts it, and no model call of the fork's own comes back that
// soon.
const forkCopy = 2 * time.Second

var (
	codexTokenMark = []byte(`"token_count"`)
	codexMetaMark  = []byte(`"session_meta"`)
	codexTurnMark  = []byte(`"turn_context"`)
)

// codexReader reads Codex's rollouts: the token counts it writes after each
// response, as running totals for the session.
//
// **A call is the difference of two totals.** Codex writes the session's
// total so far and the last response's own usage, sometimes the same total
// twice; the difference of totals is exact where a sum of last responses
// would count a repeated event twice. A total lower than the last is a count
// that started over, and its last response is what is new.
//
// **A rollout on a provider other than OpenAI is the person's own key.**
// Codex writes the provider it was configured with in the rollout's first
// session_meta, and one of the person's own (a corporate gateway, a local
// model server) can serve a model under OpenAI's public name: the table's
// price would be a bill nobody sends. Only hooks.prices prices it. A rollout
// that names none is taken for OpenAI's, which is what Codex calls unless it
// is told otherwise.
//
// The session is the session_id of that session_meta, the id Codex gives its
// hooks, so that the page and the hooks' report name a session alike; a
// rollout with none, from an older Codex, is named by its thread id.
type codexReader struct{}

func (codexReader) cli() string { return "codex" }

// files are every rollout, live and archived: this is the history, so the
// days are not limited as the plan headroom's reading is, and a rollout
// Codex moves to archived_sessions keeps its cursor (Tally.Resolve).
func (codexReader) files(root string, l *listing) ([]string, error) {
	var out []string
	for _, dir := range []string{"sessions", "archived_sessions"} {
		base := filepath.Join(root, dir)
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				l.failed(path, err)
				if path == base {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() && l.over() {
				return fs.SkipAll
			}
			if d.Type().IsRegular() && strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(d.Name(), ".jsonl") {
				out = append(out, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

type codexLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexPayload struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	SessionID  string `json:"session_id"`
	Provider   string `json:"model_provider"`
	Cwd        string `json:"cwd"`
	Model      string `json:"model"`
	ForkedFrom string `json:"forked_from_id"`
	// Source is where the thread came from (codexCaller).
	Source json.RawMessage `json:"source"`
	Info   *struct {
		Total codexUsage `json:"total_token_usage"`
		Last  codexUsage `json:"last_token_usage"`
	} `json:"info"`
}

type codexUsage struct {
	Input     int64 `json:"input_tokens"`
	Cached    int64 `json:"cached_input_tokens"`
	Write     int64 `json:"cache_write_input_tokens"`
	Output    int64 `json:"output_tokens"`
	Reasoning int64 `json:"reasoning_output_tokens"`
}

func (u codexUsage) minus(o codexUsage) (codexUsage, bool) {
	d := codexUsage{u.Input - o.Input, u.Cached - o.Cached, u.Write - o.Write, u.Output - o.Output, u.Reasoning - o.Reasoning}
	return d, d.Input >= 0 && d.Cached >= 0 && d.Write >= 0 && d.Output >= 0 && d.Reasoning >= 0
}

// codexCaller is who makes a thread's calls, from the source its session_meta names: a
// word for a thread a person or a program opened, through one of Codex's own ways in or
// ("custom") another client's, and an object for one Codex started, as an agent of a session
// ("subagent") or for a task of its own ("internal"). One this rta does not know is not
// guessed at.
func codexCaller(source json.RawMessage) string {
	var word string
	if json.Unmarshal(source, &word) == nil {
		switch word {
		case "cli", "vscode", "exec", "mcp":
			return CallerSession
		}
		return ""
	}
	var from struct {
		Custom   json.RawMessage `json:"custom"`
		Subagent json.RawMessage `json:"subagent"`
		Internal json.RawMessage `json:"internal"`
	}
	switch err := json.Unmarshal(source, &from); {
	case err != nil:
		return ""
	case from.Subagent != nil || from.Internal != nil:
		return CallerSubagent
	case from.Custom != nil:
		return CallerSession
	}
	return ""
}

type codexState struct {
	Session  string     `json:"session,omitempty"`
	Caller   string     `json:"caller,omitempty"`
	Provider string     `json:"provider,omitempty"`
	Project  string     `json:"project,omitempty"`
	Model    string     `json:"model,omitempty"`
	Total    codexUsage `json:"total"`
	conversation
	// Copied is until when a forked rollout's token counts are its parent's.
	Copied time.Time `json:"copied,omitzero"`
}

func (codexReader) read(f *os.File, st *File, s sink, deadline time.Time) (int64, int, json.RawMessage, error) {
	var state codexState
	_ = json.Unmarshal(st.State, &state) // a cursor that does not read is one with nothing remembered
	state.readFrom(st.Offset)
	next, long, err := scanLines(f, st.Offset, lineBound, codexTokenMark, deadline, func(line []byte) {
		if !bytes.Contains(line, codexTokenMark) && !bytes.Contains(line, codexMetaMark) && !bytes.Contains(line, codexTurnMark) {
			return
		}
		var l codexLine
		var p codexPayload
		if json.Unmarshal(line, &l) != nil || json.Unmarshal(l.Payload, &p) != nil {
			return
		}
		at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			return
		}
		switch {
		case l.Type == "session_meta":
			// The first is the rollout's own; a fork carries its parent's
			// after it, copied with the parent's history.
			if state.Session != "" {
				return
			}
			state.Session, state.Project = cmp.Or(p.SessionID, p.ID), s.project(p.Cwd)
			state.Caller = codexCaller(p.Source)
			if p.Provider != "" && p.Provider != "openai" {
				state.Provider = ProviderOwnKey
			}
			if p.ForkedFrom != "" {
				state.Copied = at.Add(forkCopy)
			}
		case l.Type == "turn_context":
			if p.Model != "" {
				state.Model = p.Model
			}
			if p.Cwd != "" {
				state.Project = s.project(p.Cwd)
			}
		case l.Type == "event_msg" && p.Type == "token_count" && p.Info != nil:
			grew, ok := p.Info.Total.minus(state.Total)
			// A fork whose first count has no total before it in the file
			// copied none of its parent's (a paginated history starts the
			// fork at its own first turn) and can still go on from the
			// parent's total, as a resumed thread does: its last response
			// is what is its own.
			if !ok || (!state.Copied.IsZero() && state.Total == (codexUsage{})) {
				grew = p.Info.Last
			}
			// A thread that goes on from another has that one's conversation as its
			// first prompt, and not what a conversation starts with.
			if !state.Copied.IsZero() || state.Total == (codexUsage{}) && p.Info.Total != p.Info.Last {
				state.New = false
			}
			state.Total = p.Info.Total
			if !at.After(state.Copied) || grew == (codexUsage{}) {
				return
			}
			read, write := max(0, grew.Cached), max(0, grew.Write)
			c := Counts{
				Calls:     1,
				Input:     max(0, grew.Input-read-write),
				Read:      read,
				Write5m:   write,
				Output:    max(0, grew.Output),
				Reasoning: max(0, grew.Reasoning),
			}
			c.Causes = state.called(p.Info.Last.Input, read)
			var tier string
			if limit := s.longAbove(state.Model); limit > 0 && p.Info.Last.Input > limit {
				tier = TierLong
			}
			s.add(at, Key{CLI: "codex", Model: state.Model, Provider: state.Provider, Project: state.Project, Tier: tier, Session: state.Session,
				Caller: state.Caller, Prompt: PromptOf(p.Info.Last.Input)}, c)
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
