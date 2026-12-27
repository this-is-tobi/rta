// Package usage counts the tokens the AI CLIs on this machine spent, from
// their own history, and keeps the totals.
//
// **The CLIs' history is read, never rta's record.** The hooks see a turn
// start and end but never what a model call cost: Claude Code, Codex and
// Copilot CLI write each call's token counts to their own transcripts, and
// only those hold them. So the totals are read from there, after the fact,
// by a catch-up that reads only what was appended since it last looked.
//
// **The totals outlive the files they were read from.** Claude Code deletes
// a transcript after 30 days by default, and a person can delete any of
// them; a month's spend that vanished with its files would make every
// longer view wrong. So the tally keeps its own rows, by hour, and a file
// that goes keeps what it contributed (Tally.Retire).
//
// **It holds numbers and names a person chose, never what was said.** A
// row's key is a CLI, a model id, whether the call was on the plan or an
// own key, the project's root, a price tier, a session id, whether the session
// or an agent it started made the call, and which of four sizes its prompt was.
// Nothing from a message, a tool's input or its output is read into it: the
// readers decode the count fields and the ids beside them, and nothing else.
package usage

import (
	"slices"
	"strings"
	"time"
)

// Counts is what a set of model calls spent.
//
// Input is fresh input only: the tokens neither read from a cache nor
// written to one. The CLIs disagree here — Claude Code reports input without
// its cache, Codex and Copilot with it — and each reader brings its own to
// this one meaning, so that a price applies to each part once. Output
// includes reasoning; Reasoning is the part of it that was, shown and never
// added again.
type Counts struct {
	Calls     int64 `json:"n,omitempty"`
	Input     int64 `json:"in,omitempty"`
	Write5m   int64 `json:"w5,omitempty"`
	Write1h   int64 `json:"w1,omitempty"`
	Read      int64 `json:"rd,omitempty"`
	Output    int64 `json:"out,omitempty"`
	Reasoning int64 `json:"rs,omitempty"`
	Searches  int64 `json:"ws,omitempty"`
	// NanoAIU is Copilot's AI credits times 1e9, as Copilot counts them.
	NanoAIU int64 `json:"aiu,omitempty"`
	// Premium is Copilot's premium requests, which come in fractions.
	Premium float64 `json:"pr,omitempty"`
	// OwnUSD is a CLI's own figure at list price, for a CLI that gives one
	// and no split rta could price (Antigravity).
	OwnUSD float64 `json:"usd,omitempty"`
	Causes Causes  `json:"causes,omitzero"`
}

// Add adds o to c.
func (c *Counts) Add(o Counts) {
	c.Calls += o.Calls
	c.Input += o.Input
	c.Write5m += o.Write5m
	c.Write1h += o.Write1h
	c.Read += o.Read
	c.Output += o.Output
	c.Reasoning += o.Reasoning
	c.Searches += o.Searches
	c.NanoAIU += o.NanoAIU
	c.Premium += o.Premium
	c.OwnUSD += o.OwnUSD
	c.Causes.add(o.Causes)
}

// Zero says c counts nothing.
func (c Counts) Zero() bool { return c == Counts{} }

// Tokens is every token c counts, each once: reasoning is a part of output.
func (c Counts) Tokens() int64 { return c.Input + c.Write5m + c.Write1h + c.Read + c.Output }

// The providers a call can be told to have gone to. A CLI that does not say
// leaves it empty.
const (
	ProviderPlan   = "plan"
	ProviderOwnKey = "own key"
)

// The price tiers a call can fall in, besides the standard one. A call can
// fall in several (fast and in the US), joined by JoinTier.
const (
	TierFast = "fast"
	TierLong = "long"
	TierUS   = "us"
)

// JoinTier is the tier of a call that falls in each of flags: sorted, each
// once, joined by "+", so that one set of flags is always one key.
func JoinTier(flags ...string) string {
	out := make([]string, 0, len(flags))
	for _, f := range flags {
		if f != "" {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), "+")
}

// Who made a call: the session itself, or an agent it started (a task the CLI
// runs on its own beside a session is one too). A call whose CLI does not say, or
// that was counted before rta kept this, has neither.
const (
	CallerSession  = "session"
	CallerSubagent = "subagent"
)

// The sizes a call's prompt is told apart by, in tokens. A call pays again for all
// of its conversation, from the cache or not, so how long the conversation had grown
// is most of what the call costs. 200K is a line of its own because it is what many
// models hold, and where a long-context price begins for some that hold more.
//
// They are kept in the tally as they are written here and shown so.
const (
	PromptTo100K   = "up to 100K"
	PromptTo200K   = "100K to 200K"
	PromptTo500K   = "200K to 500K"
	PromptOver500K = "over 500K"
)

// PromptOf is the size a prompt of that many tokens is counted under, "" for one
// whose CLI gave none.
//
// It is decided as a call is read and never afterwards: a row holds the calls of an
// hour, whose sum says nothing of any one of them.
func PromptOf(tokens int64) string {
	switch {
	case tokens <= 0:
		return ""
	case tokens <= 100_000:
		return PromptTo100K
	case tokens <= 200_000:
		return PromptTo200K
	case tokens <= 500_000:
		return PromptTo500K
	}
	return PromptOver500K
}

// Key is what a row's calls share. Project is the root of the repository the
// CLI ran in (or its directory, outside one), Session the CLI's own id for
// the session; both are what rta's record already names a session by. Caller
// is who made the calls (CallerSession), Prompt the size of theirs (PromptOf).
type Key struct {
	CLI      string
	Model    string
	Provider string
	Project  string
	Tier     string
	Session  string
	Caller   string
	Prompt   string
}

// keyFields is how many names a Key holds.
const keyFields = 8

// fields are k's names in the order it declares them, which is how a stored key is
// written and how two keys compare.
func (k Key) fields() [keyFields]string {
	return [keyFields]string{k.CLI, k.Model, k.Provider, k.Project, k.Tier, k.Session, k.Caller, k.Prompt}
}

func compareKeys(a, b Key) int {
	x, y := a.fields(), b.fields()
	return slices.Compare(x[:], y[:])
}

// Row is what the calls of one key spent in one hour, UTC.
type Row struct {
	Hour time.Time
	Key
	Counts
}

// Refusal is a CLI's plan limit refusing a call: which window (as the CLI
// names it, "five_hour" for Claude Code), when, and when it resets. Claude
// Code says so only in its history, so this is the one place it can be told.
type Refusal struct {
	CLI    string    `json:"cli"`
	Root   string    `json:"root"`
	Window string    `json:"window"`
	At     time.Time `json:"at"`
	Resets time.Time `json:"resets"`
}
