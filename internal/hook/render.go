package hook

import (
	"bytes"
	"encoding/json"
	"path"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
)

// pluginDir is the Claude Code plugin rta owns, under Claude Code's directory:
// a skills-directory plugin, which Claude Code loads as rta-hooks@skills-dir,
// enabled, with no marketplace and no SKILL.md (checked on 2.1.345 with
// `claude plugin list` and `claude plugin validate --strict`). Named for what
// it is, so that it cannot be taken for a skill of the person's called rta.
const pluginDir = "skills/rta-hooks"

// pluginVersion is the version in that plugin's manifest, and not rta's.
// Claude Code reads a skills-directory plugin from its directory on every load
// and caches nothing by its version, so the version tracks nothing there; rta's
// own would make every upgrade of rta read as an outdated plugin, and status
// and the doctor ask for a reinstall that changes nothing a hook does. It
// changes when what the hooks do changes.
const pluginVersion = "1.0.0"

// foreground says which Claude Code events have their hook run before Claude
// Code goes on. Every other one runs in the background, which is what lets the
// plan say a hook never delays a call. The session's end runs in the
// foreground because Claude Code is exiting: a hook still running in the
// background then is not waited for, and the end is the one event a session
// list cannot infer.
//
// **No timeout of its own.** Claude Code gives the hooks of a session's end 1.5
// seconds in all, and a timeout a plugin's hooks file names does not raise
// that, so one written here would say a time the hook does not get. The
// receiver answers within its deadline, under it.
func foreground(event string) bool { return event == "SessionEnd" }

// BackgroundTimeout is how long Claude Code lets a background hook run: a
// backstop, since the receiver answers within its own deadline, and so the latest
// a hook can bring what it was run for.
const BackgroundTimeout = 10 * time.Second

// copilotTimeout is the same backstop for Copilot CLI, which waits for every
// hook.
const copilotTimeout = 5

// rulesTimeout is the backstop of a hook that is waited for because a rule is
// on: the one before a call, whose answer the CLI reads, and the one on its
// result, which the next call's answer reads. The receiver answers within its
// own deadline.
const rulesTimeout = 5

// waited says whether a rule on makes the CLI wait for its hook on event: the
// one before a call, and the ones on a call's result.
func waited(c CLI, p Params, event string) bool {
	if !p.Answering() || c.Asks == nil {
		return false
	}
	e, _ := c.Event(event)
	return event == c.Asks.Event || e.As == activity.EventResult
}

// withRules is c with the events its hooks are written for: Copilot CLI's
// pre-call joins them when a rule is on (Asks says why it is not otherwise).
func withRules(c CLI, p Params) CLI {
	if !p.Answering() || c.Asks == nil {
		return c
	}
	return withCallRule(c)
}

// recordsAndAsks is how a file's description ends: what the hooks never do,
// and with a rule on, what they may.
func recordsAndAsks(p Params) string {
	if p.Answering() {
		return "before a send that would complete the rule of two, rta may ask you or tell you; it never refuses or changes a call itself."
	}
	return "no call is blocked, changed or delayed."
}

func renderClaude(c CLI, p Params) ([]File, error) {
	c = withRules(c, p)
	records := "sessions, prompt titles, tool calls and how they ended"
	if !p.PromptTitles {
		records = "sessions, that a prompt was sent, tool calls and how they ended"
	}
	manifest := struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
		Author      struct {
			Name string `json:"name"`
		} `json:"author"`
		Homepage string `json:"homepage"`
	}{
		Name:    "rta-hooks",
		Version: pluginVersion,
		Description: "Records what " + c.Label + " reports through its hooks — " + records +
			", secrets masked — in rta's record on this machine. " + claudeNever(p) +
			" Written by `rta hook install`; `rta hook uninstall claude` removes it.",
		Homepage: "https://github.com/this-is-tobi/rta",
	}
	manifest.Author.Name = "rta"

	type handler struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Async   bool   `json:"async,omitempty"`
		Timeout int    `json:"timeout,omitempty"`
	}
	type group struct {
		Hooks []handler `json:"hooks"`
	}
	hooks := map[string][]group{}
	for _, e := range c.Events {
		event := e.Name
		h := handler{Type: "command", Command: command(p, c.Name, event), Async: true, Timeout: int(BackgroundTimeout / time.Second)}
		switch {
		case foreground(event):
			h.Async, h.Timeout = false, 0
		case waited(c, p, event):
			h.Async, h.Timeout = false, rulesTimeout
		}
		hooks[event] = []group{{Hooks: []handler{h}}}
	}
	description := "rta's hooks: each event is recorded on this machine, and no call is blocked, changed or delayed."
	if p.Answering() {
		description = "rta's hooks: each event is recorded on this machine; " + recordsAndAsks(p)
	}
	doc := struct {
		Description string             `json:"description"`
		Hooks       map[string][]group `json:"hooks"`
	}{
		Description: description,
		Hooks:       hooks,
	}
	manifestFile, err := encodeFile(path.Join(pluginDir, ".claude-plugin", "plugin.json"), manifest)
	if err != nil {
		return nil, err
	}
	hooksFile, err := encodeFile(path.Join(pluginDir, "hooks", "hooks.json"), doc)
	if err != nil {
		return nil, err
	}
	return []File{manifestFile, hooksFile}, nil
}

// claudeNever is the plugin's own sentence on what it never does.
func claudeNever(p Params) string {
	if p.Answering() {
		return "Before a send that would complete the rule of two it may ask you; it never refuses or changes a call itself."
	}
	return "It never blocks, changes or delays a call."
}

func renderCopilot(c CLI, p Params) ([]File, error) {
	c = withRules(c, p)
	type entry struct {
		Type       string `json:"type"`
		Bash       string `json:"bash"`
		TimeoutSec int    `json:"timeoutSec"`
	}
	hooks := map[string][]entry{}
	for _, e := range c.Events {
		event := e.Name
		hooks[event] = []entry{{Type: "command", Bash: command(p, c.Name, event), TimeoutSec: copilotTimeout}}
	}
	doc := struct {
		Version int                `json:"version"`
		Hooks   map[string][]entry `json:"hooks"`
	}{Version: 1, Hooks: hooks}
	f, err := encodeFile("hooks/rta.json", doc)
	if err != nil {
		return nil, err
	}
	return []File{f}, nil
}

// Codex runs a hook with "async" set in the background, and waits for the
// session's end whatever its hook says. codexTimeout is the backstop of the
// rest; codexEndTimeout that of the session's end and an interrupt, which
// Codex gives a second unless told more and three at most, in the background
// or not: two leaves the receiver its own second and the process start.
const (
	codexTimeout    = 10
	codexEndTimeout = 2
)

func renderCodex(c CLI, p Params) ([]File, error) {
	c = withRules(c, p)
	type handler struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Async   bool   `json:"async,omitempty"`
		Timeout int    `json:"timeout"`
	}
	type group struct {
		Hooks []handler `json:"hooks"`
	}
	hooks := map[string][]group{}
	for _, e := range c.Events {
		event := e.Name
		h := handler{Type: "command", Command: command(p, c.Name, event), Async: true, Timeout: codexTimeout}
		switch {
		case event == "SessionEnd":
			h.Async, h.Timeout = false, codexEndTimeout
		case event == "Interrupt":
			h.Timeout = codexEndTimeout
		case waited(c, p, event):
			h.Async, h.Timeout = false, rulesTimeout
		}
		hooks[event] = []group{{Hooks: []handler{h}}}
	}
	description := "rta's hooks, from `rta hook install codex`: each event is recorded on this machine, " +
		"and no call is blocked, changed or delayed."
	if p.Answering() {
		description = "rta's hooks, from `rta hook install codex`: each event is recorded on this machine; " +
			recordsAndAsks(p)
	}
	f, err := encodeFile("hooks.json", struct {
		Description string             `json:"description"`
		Hooks       map[string][]group `json:"hooks"`
	}{
		Description: description,
		Hooks:       hooks,
	})
	if err != nil {
		return nil, err
	}
	return []File{f}, nil
}

// antigravityTimeout is the backstop for Antigravity, which waits for every
// hook.
const antigravityTimeout = 5

// renderAntigravity is one hook named rta. A tool's events list matcher
// groups, and "*" matches every tool; the others list handlers.
func renderAntigravity(c CLI, p Params) ([]File, error) {
	c = withRules(c, p)
	type handler struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	type group struct {
		Matcher string    `json:"matcher"`
		Hooks   []handler `json:"hooks"`
	}
	events := map[string]any{}
	for _, e := range c.Events {
		event := e.Name
		h := handler{Type: "command", Command: command(p, c.Name, event), Timeout: antigravityTimeout}
		if event == "PreToolUse" || event == "PostToolUse" {
			events[event] = []group{{Matcher: "*", Hooks: []handler{h}}}
		} else {
			events[event] = []handler{h}
		}
	}
	f, err := encodeFile(path.Join("config", "hooks.json"), map[string]any{"rta": events})
	if err != nil {
		return nil, err
	}
	return []File{f}, nil
}

// encodeFile is v as the file at path: indented, with a final newline, and
// with < > & as themselves. The same value gives the same bytes — maps are
// written in key order — which is what lets a file on disk be compared with
// what rta would write.
func encodeFile(path string, v any) (File, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return File{}, err
	}
	return File{Path: path, Content: b.Bytes()}, nil
}
