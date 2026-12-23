package aicli

import "github.com/this-is-tobi/rta/internal/activity"

// Hooks are how a CLI reports to rta as it runs: what its hooks send, and how
// rta puts its own into it (internal/hook). Data wherever data can say it —
// event names, field names, tool names, the permission modes that mean "off".
type Hooks struct {
	// Sessions are where the CLI writes its sessions as they run, which say
	// when it was last used.
	Sessions []SessionDir
	// Events are the CLI's own events and what rta records each as; an event
	// not here is neither installed nor recorded.
	Events []Event
	Fields Fields
	// Tools are the CLI's tools and what rta makes of each. An entry with none
	// reads the receiver's.
	Tools []Tool
	// MCPPrefix and MCPSep spell an MCP tool's name: Claude Code's is
	// mcp__<server>__<tool>.
	MCPPrefix, MCPSep string
	// ModesOff are the permission modes that mean the CLI's own checks are off.
	ModesOff []string
	// Starts and Ends are the words a timeline says for the codes the CLI
	// sends when a session starts and ends ("prompt_input_exit" is "exited").
	// The record keeps the code as it came: this is how a page reads it, not
	// what was reported.
	Starts, Ends Words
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
	// Install is what a person is told when rta's hooks go into the CLI; nil
	// for one rta only hears through another's.
	Install *Install
	// Asks is what the CLI's hooks can answer before a call when a rule is on;
	// nil for one rta puts no hooks into.
	Asks *Asking
	// StatusLine is the settings file, under the CLI's home, whose statusLine
	// object names the command that draws its status line, which rta can be; ""
	// for a CLI with none.
	StatusLine string
}

// Event is one of a CLI's events, and what rta records it as.
type Event struct {
	Name    string // the CLI's own name for it
	As      string // an activity.Event* name
	Outcome string // set for events that say how something ended
	Reason  string
}

// Event is what rta makes of the CLI's event named name; false for one it does
// not record.
func (h *Hooks) Event(name string) (Event, bool) {
	for _, e := range h.Events {
		if e.Name == name {
			return e, true
		}
	}
	return Event{}, false
}

// SessionDir is where a CLI keeps what it writes as a session runs, read for
// when the CLI was last used: the one thing on disk that says it ran, whether
// or not its hooks said so.
type SessionDir struct {
	// Path is the folder under the CLI's home.
	Path string
	// Depth is how many levels below Path a session is: 1 for Path/<session>,
	// 4 for Codex's sessions/<year>/<month>/<day>/<session>.
	Depth int
	// File is, for a session that is a folder, the file in it the CLI writes
	// as the session runs. "" is a session that is one file.
	File string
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
	// Names are every CLI's name for it.
	Names []string
	Kind  string
	// Keys are tried in order and the first present is the subject, except for
	// a joined or an MCP subject, which is every present one.
	Keys  []string
	Shape string
	// Max is how many characters of the subject are kept, after masking.
	Max int
	// Lines keeps the line a script is known by, and says how many more it had.
	Lines bool
}

// How a subject is drawn from its value; as it is, for a Shape of "".
const (
	AsPath   = "path"
	AsURL    = "url"
	AsJoined = "joined"
	// AsMCP is server/tool, how an MCP call reads whichever way its CLI
	// spells it.
	AsMCP = "mcp"
	// AsPatch is the files an apply_patch patch names.
	AsPatch = "patch"
)

// MaxID bounds an identifier a CLI sends: a session's, a call's, a tool's
// name. Real ones are a few dozen characters; a payload that sends more is
// cut rather than allowed to fill a line.
const MaxID = 200

// Tool is what rta makes of the CLI's tool named name; false for one it does
// not know.
func (h *Hooks) Tool(name string) (Tool, bool) {
	for _, t := range h.Tools {
		for _, n := range t.Names {
			if n == name {
				return t, true
			}
		}
	}
	return Tool{}, false
}

// Words are what a page says for the codes a CLI sends.
type Words []Word

// Word is what a page says for one code: "" for one that says nothing (Claude
// Code's "other").
type Word struct{ Code, Said string }

// Say is what a page says for code. A code not there is said as it came, so one
// a later version adds still reaches the reader.
func (ws Words) Say(code string) string {
	for _, w := range ws {
		if w.Code == code {
			return w.Said
		}
	}
	return code
}

// Install is what a person is told, before and after, of the hooks rta puts
// into a CLI. How the files are written is internal/hook's.
type Install struct {
	// Kind is what the files are to the CLI, as status names them: "plugin",
	// "drop-in", "hooks file".
	Kind string
	// Into is what they are and where, as a help text lists them; for a CLI
	// with a Merge, the path of its hooks file alone.
	Into string
	// Writes follows the files' path in the plan: what they are, and what is
	// left untouched.
	Writes string
	// Never is what the hooks never do to a call; Takes, when they take effect.
	Never, Takes string
	// NeverRules is Never when a rule is on and the hooks before a call and on
	// its result are waited for; Waits says that wait, which is the rule's
	// cost, so the person deciding sees it under its own name.
	NeverRules, Waits string
	// Needs is the oldest release of the CLI known to read these files, when
	// not every release does. An older one ignores them without a word: the
	// install succeeds and nothing ever reports, so the plan says it where the
	// person decides, and the answer to every install says it again, since an
	// install run with --yes shows no plan, and one run again because nothing
	// reported finds the files already there.
	Needs string
	// Unheard is what to look at when the CLI ran and these hooks did not
	// report it.
	Unheard Unheard
	// Merge is set for a CLI whose hooks file is the person's own, and says how
	// the file rta would write goes into theirs, following "`rta hook install
	// <cli> --show` prints rta's entries;".
	Merge string
}

// Unheard is what to look at when a CLI ran and its hooks did not report it,
// which is never rta's to fix: the CLI did not run them.
type Unheard struct {
	// Next is where, in a few words, for status's column.
	Next string
	// Hint is the sentence that says why there.
	Hint string
}

// Asking is what a CLI's hooks can answer before a call.
type Asking struct {
	// Event is the CLI's pre-call event.
	Event string
	// Records says the pre-call is recorded as the call. Copilot CLI's is
	// not: its payloads carry no call id, so the result is the call (its
	// entry's comment says why), and the pre-call is there only to be
	// answered.
	Records bool
	// CanAsk is false for a CLI that cannot put a hook's question in its
	// prompt (Codex parses an ask and runs the call): its asks are told.
	CanAsk bool
	// CanTell is a CLI that shows the person and the agent what a hook says
	// before a call; elsewhere a tell is in rta's views alone.
	CanTell bool
	// Unattended is what becomes of an ask where nobody can answer it, when
	// the CLI says.
	Unattended string
}

// tools are every CLI's: they share names enough that a table each would repeat
// most of it, and no two give one name to two different tools.
var tools = []Tool{
	// First Claude Code's names, which Copilot CLI's PascalCase payloads use
	// too, then Copilot CLI's own, in lower case, for a tool with no Claude
	// Code name. Shell is Grok Build's, when it runs Claude Code's hooks, and
	// spawn_agent Codex's.
	{Names: []string{"Bash", "bash", "Shell"}, Kind: activity.KindShell, Keys: []string{"command"}, Max: 300, Lines: true},
	{Names: []string{"Read", "view"}, Kind: activity.KindRead,
		Keys: []string{"file_path", "notebook_path", "path"}, Shape: AsPath, Max: 300},
	{Names: []string{"Write", "Edit", "MultiEdit", "NotebookEdit", "edit", "create"}, Kind: activity.KindEdit,
		Keys: []string{"file_path", "notebook_path", "path"}, Shape: AsPath, Max: 300},
	{Names: []string{"Grep", "Glob", "grep", "glob"}, Kind: activity.KindSearch, Keys: []string{"pattern"}, Max: 100},
	{Names: []string{"WebFetch", "web_fetch"}, Kind: activity.KindWeb, Keys: []string{"url"}, Shape: AsURL, Max: 100},
	{Names: []string{"WebSearch", "search_web"}, Kind: activity.KindWeb, Keys: []string{"query"}, Max: 100},
	{Names: []string{"Agent", "Task", "task", "spawn_agent"}, Kind: activity.KindAgent,
		Keys: []string{"subagent_type", "agent_type", "description"}, Shape: AsJoined, Max: 80},
	// Codex's, beside the Bash it shares with Claude Code: a patch names its
	// files in its own headers.
	{Names: []string{"apply_patch"}, Kind: activity.KindEdit, Keys: []string{"command"}, Shape: AsPatch, Max: 300},
	// Antigravity's, whose arguments are capitalised.
	{Names: []string{"run_command"}, Kind: activity.KindShell, Keys: []string{"CommandLine"}, Max: 300, Lines: true},
	{Names: []string{"read_file"}, Kind: activity.KindRead, Keys: []string{"Path"}, Shape: AsPath, Max: 300},
	{Names: []string{"write_file", "edit_file"}, Kind: activity.KindEdit, Keys: []string{"Path"}, Shape: AsPath, Max: 300},
	{Names: []string{"call_mcp_tool"}, Kind: activity.KindMCP, Keys: []string{"ServerName", "ToolName"}, Shape: AsMCP, Max: MaxID},
	{Names: []string{"list_resources", "read_resource"}, Kind: activity.KindMCP, Keys: []string{"ServerName"}, Shape: AsMCP, Max: MaxID},
	{Names: []string{"invoke_subagent"}, Kind: activity.KindAgent},
}
