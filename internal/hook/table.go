// Package hook is rta beside the AI CLIs people already use: the table of the
// CLIs rta can hear from, what each one's hook payloads say, the receiver
// each CLI runs on every event (`rta hook <cli> <event>`), and how rta puts
// itself into each without editing a file it did not write.
//
// A hook runs inside the agent's own process and settings. It hardens and
// correlates and never gates: what it reports is what the CLI said, recorded
// for the person to read (internal/activity), and it never blocks, changes or
// delays a call — the receiver exits 0 whatever happens, rta's own bugs
// included.
//
// A CLI is an entry in a table and not a package, so the next one is cheap:
// an entry is data wherever data can say it — event names, field names, tool
// names, the permission modes that mean "off" — and code only where it
// cannot (Copilot CLI's arguments when they arrive as a JSON string). Loading
// entries from files, the registry shape the rest of rta takes, is what the
// table is kept ready for.
package hook

import (
	"sync"

	"github.com/this-is-tobi/rta/internal/activity"
)

// CLI is one AI CLI rta can hear from.
type CLI struct {
	// Name is the CLI's word on rta's command line (`rta hook claude …`) and in
	// the record; Label is how a page names it.
	Name, Label string
	// Bin is the command a person runs, looked for on PATH to say whether the
	// CLI is on this machine; HomeDir its directory under $HOME, or HomeEnv's
	// value when that is set.
	Bin, HomeEnv, HomeDir string
	// Events maps the CLI's own event names to what rta records; an event not
	// here is neither installed nor recorded.
	Events map[string]Rule
	Fields Fields
	// Tools maps the CLI's tool names to what rta makes of them. An entry with
	// none reads the receiver's.
	Tools map[string]Tool
	// MCPPrefix and MCPSep spell an MCP tool's name: Claude Code's is
	// mcp__<server>__<tool>.
	MCPPrefix, MCPSep string
	// ModesOff are the permission modes that mean the CLI's own checks are off.
	ModesOff []string
	// Starts and Ends are the words a timeline says for the codes the CLI
	// sends when a session starts and ends ("prompt_input_exit" is "exited").
	// The record keeps the code as it came: this is how a page reads it, not
	// what was reported. A code not here is shown as it came, so one a later
	// version adds still reaches the reader, and one given "" is shown as
	// nothing, since it says nothing (Claude Code's "other").
	Starts, Ends map[string]string
	// Reply is what the receiver prints for the CLI to read as "no opinion".
	// Empty for every CLI so far: Claude Code ignores what a background hook
	// prints, and Copilot CLI reads empty output as its default behaviour.
	Reply string
	// Marks are top-level payload keys only this CLI sends: a payload carrying
	// one arrived at another CLI's hook and is recorded as this CLI's.
	Marks []string
	// Install is how `rta hook install` puts hooks into the CLI; nil for one rta
	// only hears through another's.
	Install *Install
}

// Rule is what one of a CLI's events becomes.
type Rule struct {
	Event   string // an activity.Event* name
	Outcome string // set for events that say how something ended
	Reason  string
}

// Fields are the keys a CLI's payload holds each thing under; "" when it has
// none. A key is a dotted path when the payload nests the thing in an object of
// its own (Antigravity's `toolCall.name`), and names alternatives as `a|b` when
// the payload may hold it under either, the first that holds a value winning:
// a field a later release added, before the one every release sends.
type Fields struct {
	Session, Cwd, Tool, Input, Call   string
	Prompt, InitialPrompt             string
	Model, Mode, History              string
	Millis, Interrupt, Source, Reason string
	Agent                             string
	// Failure is the field of a CLI that says a call failed only by sending its
	// error: a result holding a non-empty one failed. Its text is never kept.
	Failure string
	// Own is the payload's own conversation, for a CLI whose Session names the
	// conversation a payload belongs to: one whose Own is not its Session is a
	// subagent's.
	Own string
}

// Tool is what rta makes of one tool: its kind, and where in its input the
// subject is.
type Tool struct {
	Kind string
	// Keys are tried in order and the first present is the subject, except for
	// a joined subject, which is every present one.
	Keys  []string
	Shape string
	// Max is how many characters of the subject are kept, after masking.
	Max int
	// Lines says how many more lines a multi-line subject had.
	Lines bool
}

// How a subject is drawn from its value.
const (
	asText   = ""
	asPath   = "path"
	asURL    = "url"
	asJoined = "joined"
)

// CLIs is every entry, in the order pages list them.
func CLIs() []CLI { return table() }

// Find is the entry named name.
func Find(name string) (CLI, bool) {
	for _, c := range table() {
		if c.Name == name {
			return c, true
		}
	}
	return CLI{}, false
}

// table is built on first use, not at init: the receiver is a process started
// for every tool call an agent makes, and cmd/rta's init trace holds every
// package's work before main to a budget.
var table = sync.OnceValue(func() []CLI {
	tools := toolTable()
	claudeFields := Fields{Session: "session_id", Cwd: "cwd", Tool: "tool_name", Input: "tool_input",
		Call: "tool_use_id", Prompt: "prompt", Model: "model", Mode: "permission_mode",
		History: "transcript_path", Millis: "duration_ms", Interrupt: "is_interrupt", Source: "source",
		Reason: "reason", Agent: "agent_type"}
	return []CLI{
		{
			Name: "claude", Label: "Claude Code", Bin: "claude", HomeEnv: "CLAUDE_CONFIG_DIR", HomeDir: ".claude",
			Events: map[string]Rule{
				"SessionStart":       {Event: activity.EventSessionStart},
				"UserPromptSubmit":   {Event: activity.EventPrompt},
				"PreToolUse":         {Event: activity.EventCall},
				"PostToolUse":        {Event: activity.EventResult, Outcome: activity.OutcomeOK},
				"PostToolUseFailure": {Event: activity.EventResult, Outcome: activity.OutcomeFailed},
				"Stop":               {Event: activity.EventTurnEnd},
				"StopFailure":        {Event: activity.EventTurnEnd, Outcome: activity.OutcomeFailed},
				"Interrupt":          {Event: activity.EventTurnEnd, Reason: "interrupt"},
				"SessionEnd":         {Event: activity.EventSessionEnd},
				"SubagentStart":      {Event: activity.EventSubagentStart},
				"SubagentStop":       {Event: activity.EventSubagentEnd},
			},
			Fields: claudeFields, Tools: tools, MCPPrefix: "mcp__", MCPSep: "__",
			ModesOff: []string{"bypassPermissions"},
			Starts: map[string]string{"startup": "new", "resume": "resumed", "clear": "after /clear",
				"compact": "compacted", "fork": "forked"},
			Ends: map[string]string{"prompt_input_exit": "exited", "clear": "/clear", "resume": "/resume",
				"logout": "logged out", "other": ""},
			Install: &Install{
				Kind:   "plugin",
				Writes: "a Claude Code plugin that rta owns; settings.json is not touched",
				Never:  "blocks, changes or delays a call: every hook but the session's end runs in the background",
				Takes:  "new sessions report from now on, and a running one after /reload-plugins",
				Render: renderClaude,
			},
		},
		{
			// The PascalCase event names, which select Copilot CLI's
			// VS Code-compatible payload: Claude Code's field names, and Claude
			// Code's names for the tools that have one.
			//
			// **No PreToolUse.** In Copilot CLI a call hook that exits non-zero
			// denies the call, and one rta never installs is one whose failure
			// cannot cost an agent anything. Copilot reports no call id either,
			// so a call and its result could not be paired: the result alone is
			// the call, with how it ended.
			Name: "copilot", Label: "GitHub Copilot CLI", Bin: "copilot", HomeEnv: "COPILOT_HOME", HomeDir: ".copilot",
			Events: map[string]Rule{
				"SessionStart":       {Event: activity.EventSessionStart},
				"UserPromptSubmit":   {Event: activity.EventPrompt},
				"PostToolUse":        {Event: activity.EventResult, Outcome: activity.OutcomeOK},
				"PostToolUseFailure": {Event: activity.EventResult, Outcome: activity.OutcomeFailed},
				"Stop":               {Event: activity.EventTurnEnd},
				"SubagentStop":       {Event: activity.EventSubagentEnd},
				"SessionEnd":         {Event: activity.EventSessionEnd},
			},
			Fields: Fields{Session: "session_id", Cwd: "cwd", Tool: "tool_name", Input: "tool_input",
				Prompt: "prompt", InitialPrompt: "initial_prompt", History: "transcript_path",
				Source: "source", Reason: "reason", Agent: "agent_type"},
			Tools: tools,
			// "new", "complete" and "error" are words already.
			Starts: map[string]string{"startup": "new", "resume": "resumed"},
			Ends:   map[string]string{"user_exit": "exited", "abort": "aborted", "timeout": "timed out"},
			Install: &Install{
				Kind: "drop-in",
				// config.json held a person's hooks once and settings.json holds
				// them now; neither is written.
				Writes: "a hooks file rta owns, beside any of yours; config.json and settings.json are not touched",
				Never:  "blocks or changes a call: it hears of each one after it ran",
				Takes:  "new sessions report from now on",
				// 0.0.414 reads hooks from a repository's .github/hooks, from its
				// session and from its plugins, and from nothing under
				// COPILOT_HOME: installed there, the file is never read. 1.0.115
				// is the first release whose changelog names the user hooks
				// directory; the one that brought it is not known, and 1.0.115 is
				// a version a person can be told and be right.
				Needs:  "Copilot CLI 1.0.115 or later",
				Render: renderCopilot,
			},
		},
		{
			// Not installed: Grok Build (formerly Cursor) runs Claude Code's hooks
			// with payloads of its own, which are recorded as its.
			Name: "grok", Label: "Grok Build",
			Fields: Fields{Session: "conversation_id", Model: "model"},
			Marks:  []string{"cursor_version"},
		},
	}
})

func toolTable() map[string]Tool {
	read := Tool{Kind: activity.KindRead, Keys: []string{"file_path", "notebook_path", "path"}, Shape: asPath, Max: 300}
	edit := read
	edit.Kind = activity.KindEdit
	shell := Tool{Kind: activity.KindShell, Keys: []string{"command"}, Max: 300, Lines: true}
	search := Tool{Kind: activity.KindSearch, Keys: []string{"pattern"}, Max: 100}
	fetch := Tool{Kind: activity.KindWeb, Keys: []string{"url"}, Shape: asURL, Max: 100}
	query := Tool{Kind: activity.KindWeb, Keys: []string{"query"}, Max: 100}
	agent := Tool{Kind: activity.KindAgent, Keys: []string{"subagent_type", "agent_type", "description"}, Shape: asJoined, Max: 80}
	return map[string]Tool{
		// Claude Code's names, which Copilot CLI's PascalCase payloads use too.
		"Bash": shell, "Read": read, "Write": edit, "Edit": edit, "MultiEdit": edit, "NotebookEdit": edit,
		"Grep": search, "Glob": search, "WebFetch": fetch, "WebSearch": query, "Agent": agent, "Task": agent,
		// Copilot CLI's own, for a tool with no Claude Code name.
		"bash": shell, "view": read, "edit": edit, "create": edit, "grep": search, "glob": search,
		"web_fetch": fetch, "task": agent,
		// Grok Build's shell, when it runs Claude Code's hooks.
		"Shell": shell,
	}
}
