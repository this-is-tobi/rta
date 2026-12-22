// Package hook is rta beside the AI CLIs people already use: the table of the
// CLIs rta can hear from, what each one's hook payloads say, the receiver
// each CLI runs on every event (`rta hook <cli> <event>`), and how rta puts
// itself into each without editing a file it did not write.
//
// A hook runs inside the agent's own process and settings. It hardens and
// correlates and never gates: what it reports is what the CLI said, recorded
// for the person to read (internal/activity), and it never refuses or changes
// a call — the receiver exits 0 whatever happens, rta's own bugs included.
// With a rule on (answer.go) it may ask the person before a call, in the
// CLI's own prompt; the person decides, never rta.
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

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/plans"
)

// CLI is one AI CLI rta can hear from.
type CLI struct {
	// Name is the CLI's word on rta's command line (`rta hook claude …`) and in
	// the record; Label is how a page names it, and Short how a table short of
	// room does, when Label is long (ShortLabel).
	Name, Label, Short string
	// Bin is the command a person runs, looked for on PATH to say whether the
	// CLI is on this machine; HomeDir its directory under $HOME, or HomeEnv's
	// value when that is set.
	Bin, HomeEnv, HomeDir string
	// Signs are directories under HomeDir that only this CLI makes, for a
	// HomeDir another CLI keeps too: ~/.gemini is Gemini CLI's as much as
	// Antigravity's. When there are any, one of them present says the CLI is
	// here, and HomeDir alone does not.
	Signs []string
	// Sessions are where the CLI writes its sessions as they run, which say
	// when it was last used (LastUsed).
	Sessions []SessionDir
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
	// CarryOn are the codes of a start, among those of Starts, that carries on
	// what came before it: what the session had read by then is in it still,
	// where a new one, or one after a /clear, begins with nothing.
	CarryOn []string
	// Cancels are the reasons a turn's end gives under Fields.Reason that mean
	// the person stopped it, recorded as an interrupt.
	Cancels []string
	// Reply is what the receiver prints for the CLI to read as "no opinion".
	// Empty for Claude Code, which ignores what a background hook prints, and
	// for Copilot CLI, which reads empty output as its default behaviour;
	// Antigravity reads a JSON object, and an empty one is no opinion.
	Reply string
	// Marks are top-level payload keys only this CLI sends: a payload carrying
	// one arrived at another CLI's hook and is recorded as this CLI's.
	Marks []string
	// Install is how `rta hook install` puts hooks into the CLI; nil for one rta
	// only hears through another's.
	Install *Install
	// Asks is how the CLI's hooks answer before a call when a rule is on; nil
	// for one rta puts no hooks into.
	Asks *Asking
	// Servers are the argument lists of the rta servers the CLI starts for a
	// session in one of dirs, read from its own configuration; nil for a CLI
	// whose configuration rta does not read, which the nudge then never
	// speaks in.
	Servers func(env Env, dirs []string) [][]string
	// StatusLine is how the CLI runs a command as its status line, which rta
	// can be; nil for a CLI with none.
	StatusLine *StatusLine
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
	// Failure is the field of a CLI that says a call or a turn failed only by
	// sending its error: a result or a turn's end holding a non-empty one
	// failed. Its text is never kept.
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
	// a joined or an MCP subject, which is every present one.
	Keys  []string
	Shape string
	// Max is how many characters of the subject are kept, after masking.
	Max int
	// Lines keeps the line a script is known by, and says how many more it had.
	Lines bool
}

// How a subject is drawn from its value.
const (
	asText   = ""
	asPath   = "path"
	asURL    = "url"
	asJoined = "joined"
	// asMCP is server/tool, how an MCP call reads whichever way its CLI
	// spells it.
	asMCP = "mcp"
	// asPatch is the files an apply_patch patch names (shapePatch).
	asPatch = "patch"
)

// CLIs is every entry, in the order pages list them.
func CLIs() []CLI { return table() }

// ShortLabel is how a table short of room names the CLI: its Short, or its
// Label when it has none.
func (c CLI) ShortLabel() string {
	if c.Short != "" {
		return c.Short
	}
	return c.Label
}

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
			// projects/<the folder it ran in, spelled as a name>/<session>.jsonl
			Sessions: []SessionDir{{Path: "projects", Depth: 2}},
			Events: map[string]Rule{
				"SessionStart":       {Event: activity.EventSessionStart},
				"UserPromptSubmit":   {Event: activity.EventPrompt},
				"PreToolUse":         {Event: activity.EventCall},
				"PostToolUse":        {Event: activity.EventResult, Outcome: activity.OutcomeOK},
				"PostToolUseFailure": {Event: activity.EventResult, Outcome: activity.OutcomeFailed},
				"Stop":               {Event: activity.EventTurnEnd},
				"StopFailure":        {Event: activity.EventTurnEnd, Outcome: activity.OutcomeFailed},
				"Interrupt":          {Event: activity.EventTurnEnd, Reason: activity.ReasonInterrupt},
				"SessionEnd":         {Event: activity.EventSessionEnd},
				"SubagentStart":      {Event: activity.EventSubagentStart},
				"SubagentStop":       {Event: activity.EventSubagentEnd},
			},
			Fields: claudeFields, Tools: tools, MCPPrefix: "mcp__", MCPSep: "__",
			ModesOff: []string{"bypassPermissions"},
			Starts: map[string]string{"startup": "new", "resume": "resumed", "clear": "after /clear",
				"compact": "compacted", "fork": "forked"},
			CarryOn: []string{"resume", "compact", "fork"},
			Ends: map[string]string{"prompt_input_exit": "exited", "clear": "/clear", "resume": "/resume",
				"logout": "logged out", "other": ""},
			Install: &Install{
				Kind:       "plugin",
				Writes:     "a Claude Code plugin that rta owns; settings.json is not touched",
				Never:      "blocks, changes or delays a call: every hook but the session's end runs in the background",
				NeverRules: "refuses or changes a call itself: an ask is yours to answer",
				Waits:      "before a call and on its result, for rta's answer: about ten milliseconds, nearly all of it rta starting",
				Takes:      "new sessions report from now on, and a running one after /reload-plugins",
				Unheard: Unheard{Next: "/reload-plugins in the session",
					Hint: "a session started before the install reports once /reload-plugins runs in it, " +
						"and `claude plugin list` shows rta-hooks@skills-dir, which has to be enabled"},
				Render: renderClaude,
			},
			Servers:    claudeServers,
			StatusLine: &StatusLine{Settings: "settings.json", Read: plans.FromClaude},
			Asks: &Asking{Event: "PreToolUse", Records: true, CanAsk: true, CanTell: true, Encode: encodeClaude,
				Unattended: "a print-mode run (claude -p) has nobody to answer, and refuses the call"},
		},
		{
			// The PascalCase event names, which select Copilot CLI's
			// VS Code-compatible payload: Claude Code's field names, and Claude
			// Code's names for the tools that have one.
			//
			// **No PreToolUse recorded.** Copilot reports no call id, so a call
			// and its result could not be paired: the result alone is the call,
			// with how it ended. And in Copilot CLI a call hook that exits
			// non-zero denies the call, so rta installs one only when a rule is
			// on, to be answered (Asks) and not recorded; the receiver exits 0
			// whatever happens.
			Name: "copilot", Label: "GitHub Copilot CLI", Short: "Copilot CLI", Bin: "copilot", HomeEnv: "COPILOT_HOME", HomeDir: ".copilot",
			// session-state/<session>/events.jsonl from 1.0, and before it
			// session-state/<session>.jsonl, which an older release writes
			// still: the one that ignores rta's file.
			Sessions: []SessionDir{{Path: "session-state", Depth: 1, File: "events.jsonl"}, {Path: "session-state", Depth: 1}},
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
			Starts:  map[string]string{"startup": "new", "resume": "resumed"},
			CarryOn: []string{"resume"},
			Ends:    map[string]string{"user_exit": "exited", "abort": "aborted", "timeout": "timed out"},
			Install: &Install{
				Kind: "drop-in",
				// config.json held a person's hooks once and settings.json holds
				// them now; neither is written.
				Writes:     "a hooks file rta owns, beside any of yours; config.json and settings.json are not touched",
				Never:      "blocks or changes a call: it hears of each one after it ran",
				NeverRules: "refuses or changes a call itself: an ask is yours to answer, and the hook exits 0 whatever happens",
				Waits:      "before a call and on its result, for rta's answer: about ten milliseconds, nearly all of it rta starting",
				Takes:      "new sessions report from now on",
				// 0.0.414 reads hooks from a repository's .github/hooks, from its
				// session and from its plugins, and from nothing under
				// COPILOT_HOME: installed there, the file is never read. 1.0.115
				// is the first release whose changelog names the user hooks
				// directory; the one that brought it is not known, and 1.0.115 is
				// a version a person can be told and be right.
				Needs: "Copilot CLI 1.0.115 or later",
				Unheard: Unheard{Next: "copilot version: 1.0.115 or later",
					Hint: "Copilot CLI reads this hooks file from 1.0.115 on, and an older one ignores it without a word: " +
						"`copilot version` says which one runs here"},
				Render: renderCopilot,
			},
			Asks: &Asking{Event: "PreToolUse", CanAsk: true, Encode: encodeCopilot,
				Unattended: "in autopilot nobody is asked, and Copilot CLI refuses the call"},
		},
		{
			// Claude Code's field names and event names, from Codex's own hooks
			// file. Every payload names the session and the model, and a
			// subagent's names its parent's session, under which its calls are
			// filed, as Claude Code's are.
			//
			// **A result says only that the call ended.** PostToolUse comes
			// after a command that failed as after one that worked, and what
			// tells them apart is the tool's output, which is content: a
			// result is OutcomeEnded, never ok.
			Name: "codex", Label: "Codex", Bin: "codex", HomeEnv: "CODEX_HOME", HomeDir: ".codex",
			// sessions/<year>/<month>/<day>/rollout-<time>-<session>.jsonl
			Sessions: []SessionDir{{Path: "sessions", Depth: 4}},
			Events: map[string]Rule{
				"SessionStart":     {Event: activity.EventSessionStart},
				"UserPromptSubmit": {Event: activity.EventPrompt},
				"PreToolUse":       {Event: activity.EventCall},
				"PostToolUse":      {Event: activity.EventResult, Outcome: activity.OutcomeEnded},
				"Stop":             {Event: activity.EventTurnEnd},
				"Interrupt":        {Event: activity.EventTurnEnd, Reason: activity.ReasonInterrupt},
				"SessionEnd":       {Event: activity.EventSessionEnd},
				"SubagentStart":    {Event: activity.EventSubagentStart},
				"SubagentStop":     {Event: activity.EventSubagentEnd},
			},
			Fields: claudeFields, Tools: tools, MCPPrefix: "mcp__", MCPSep: "__",
			ModesOff: []string{"bypassPermissions"},
			Starts: map[string]string{"startup": "new", "resume": "resumed", "clear": "after /clear",
				"compact": "compacted", "fork": "forked"},
			CarryOn: []string{"resume", "compact", "fork"},
			// The only reason Codex gives so far, which says nothing.
			Ends: map[string]string{"other": ""},
			Install: &Install{
				Kind: "hooks file",
				// config.toml can declare hooks too, and holds the person's
				// settings besides; it is not read, and not written.
				Writes: "Codex's hooks file, which is not there yet: rta's until you add hooks of your own to it; " +
					"config.toml is not touched",
				Never:      "blocks, changes or delays a call: every hook but the session's end runs in the background",
				NeverRules: "blocks or changes a call: Codex cannot put a hook's question in its prompt, so rta only tells",
				Waits:      "before a call and on its result, for rta's answer: about ten milliseconds, nearly all of it rta starting",
				Takes:      "trust them in /hooks (Settings > Hooks in the app): Codex runs a new or changed hook once it is trusted",
				Unheard: Unheard{Next: "trust rta's hooks in /hooks",
					Hint: "Codex runs a new or changed hook only once it is trusted: " +
						"open /hooks (Settings > Hooks in the app) and trust rta's"},
				Render: renderCodex,
				Shared: &Shared{
					Merge:    `add each event's group under "hooks" to the same event in yours, then trust them in /hooks`,
					Commands: codexCommands,
				},
			},
			// Codex parses a hook's ask and runs the call, marking the hook
			// failed: its asks are told.
			Servers: codexServers,
			Asks:    &Asking{Event: "PreToolUse", Records: true, CanTell: true, Encode: encodeClaude},
		},
		{
			// One hooks file, ~/.gemini/config/hooks.json, serves Antigravity's
			// CLI, app and IDE, which is why the entry is named for the
			// product.
			//
			// PreInvocation is the prompt: it comes before each model call
			// with the turn's words, and the session builder counts the calls
			// of one turn once (activity.ReasonEachCall). A subagent is a
			// conversation of its own whose payloads name the one it belongs
			// to, under which they are filed. An eager MCP tool is named
			// mcp_<server>_<tool>, and a server whose name holds a "_" is
			// read only up to it.
			Name: "antigravity", Label: "Antigravity", Bin: "agy", HomeDir: ".gemini",
			Signs: []string{"antigravity-cli", "antigravity", "antigravity-ide"},
			// <app>/brain/<conversation>/ holds what the agent made as well as
			// its transcript, which is the one file it writes as it runs.
			Sessions: []SessionDir{
				{Path: "antigravity-cli/brain", Depth: 1, File: ".system_generated/logs/transcript.jsonl"},
				{Path: "antigravity/brain", Depth: 1, File: ".system_generated/logs/transcript.jsonl"},
				{Path: "antigravity-ide/brain", Depth: 1, File: ".system_generated/logs/transcript.jsonl"},
			},
			Events: map[string]Rule{
				"SessionStart":  {Event: activity.EventSessionStart},
				"PreInvocation": {Event: activity.EventPrompt, Reason: activity.ReasonEachCall},
				"PreToolUse":    {Event: activity.EventCall},
				"PostToolUse":   {Event: activity.EventResult, Outcome: activity.OutcomeOK},
				"Stop":          {Event: activity.EventTurnEnd},
			},
			Fields: Fields{Session: "rootConversationId|conversationId", Own: "conversationId", Cwd: "cwd",
				Tool: "toolCall.name", Input: "toolCall.args", Call: "toolCall.id", Prompt: "lastUserInput",
				Model: "modelName", History: "transcriptPath", Reason: "terminationReason", Failure: "error"},
			Tools: tools, MCPPrefix: "mcp_", MCPSep: "_",
			Cancels: []string{"USER_CANCELED"},
			Reply:   "{}",
			Install: &Install{
				Kind: "hooks file",
				Writes: "the hooks file Antigravity's CLI, app and IDE read, which is not there yet: " +
					"rta's until you add hooks of your own to it",
				// Antigravity waits for every hook, so a call waits the few
				// milliseconds the receiver takes: never "delays" here.
				Never:      "blocks or changes a call: each hook answers that it has no opinion, within a second at most",
				NeverRules: "refuses or changes a call itself: an ask is yours to answer",
				Waits:      "on each hook, as it did without the rule: a second at most",
				Takes:      "new conversations report from now on; /hooks in the CLI lists the hooks it loaded",
				Unheard: Unheard{Next: "/hooks in agy",
					Hint: "/hooks in Antigravity's CLI, or … > Customizations > Hooks in its IDE, lists the hooks it loaded: " +
						"rta's should be among them, and on"},
				Render: renderAntigravity,
				Shared: &Shared{
					Merge:    `add its "rta" hook to yours, beside your own`,
					Commands: antigravityCommands,
				},
			},
			Asks:       &Asking{Event: "PreToolUse", Records: true, CanAsk: true, Encode: encodeAntigravity},
			StatusLine: &StatusLine{Settings: "antigravity-cli/settings.json", Read: plans.FromAntigravity},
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
		// Codex's, beside the Bash it shares with Claude Code: a patch names
		// its files in its own headers.
		"apply_patch": {Kind: activity.KindEdit, Keys: []string{"command"}, Shape: asPatch, Max: 300},
		"spawn_agent": agent,
		// Antigravity's, whose arguments are capitalised.
		"run_command":     {Kind: activity.KindShell, Keys: []string{"CommandLine"}, Max: 300, Lines: true},
		"read_file":       {Kind: activity.KindRead, Keys: []string{"Path"}, Shape: asPath, Max: 300},
		"write_file":      {Kind: activity.KindEdit, Keys: []string{"Path"}, Shape: asPath, Max: 300},
		"edit_file":       {Kind: activity.KindEdit, Keys: []string{"Path"}, Shape: asPath, Max: 300},
		"search_web":      query,
		"call_mcp_tool":   {Kind: activity.KindMCP, Keys: []string{"ServerName", "ToolName"}, Shape: asMCP, Max: idLength},
		"list_resources":  {Kind: activity.KindMCP, Keys: []string{"ServerName"}, Shape: asMCP, Max: idLength},
		"read_resource":   {Kind: activity.KindMCP, Keys: []string{"ServerName"}, Shape: asMCP, Max: idLength},
		"invoke_subagent": {Kind: activity.KindAgent},
	}
}

// claudeServers are the rta servers Claude Code starts for a session in one
// of dirs: the user's, the project's .mcp.json, and the directory's own.
func claudeServers(env Env, dirs []string) [][]string {
	out := make([][]string, 0, len(dirs))
	for _, dir := range dirs {
		for _, r := range audit.ClaudeRegistrations(audit.ClaudeJSONDir(env.Home, env.Getenv), dir) {
			out = append(out, r.Args)
		}
	}
	return out
}

// codexServers are the rta servers Codex starts for a session in dirs, the
// first of which is where it runs: its config.toml's, and those of the
// project's own .codex/config.toml layers when the project is trusted.
func codexServers(env Env, dirs []string) [][]string {
	home := audit.CodexHome(env.Home, env.Getenv)
	found := audit.CodexRegistrations(home)
	if len(dirs) > 0 {
		found = append(found, audit.CodexProjectRegistrations(home, dirs[0])...)
	}
	out := make([][]string, 0, len(found))
	for _, r := range found {
		out = append(out, r.Args)
	}
	return out
}
