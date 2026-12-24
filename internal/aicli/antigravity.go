package aicli

import "github.com/this-is-tobi/rta/internal/activity"

// One hooks file, ~/.gemini/config/hooks.json, serves Antigravity's CLI, app
// and IDE, and so does one file of MCP servers beside it, which is why the
// entry is named for the product.
//
// PreInvocation is the prompt: it comes before each model call with the turn's
// words, and the session builder counts the calls of one turn once
// (activity.ReasonEachCall). A subagent is a conversation of its own whose
// payloads name the one it belongs to, under which they are filed. An eager MCP
// tool is named mcp_<server>_<tool>, and a server whose name holds a "_" is
// read only up to it.
var antigravity = Client{
	Name: "antigravity", Label: "Antigravity", Bin: "agy", HomeDir: ".gemini",
	Signs: []string{"antigravity-cli", "antigravity", "antigravity-ide"},
	Configs: []Config{
		{Path: "config/mcp_config.json"},
		// A workspace can carry its own, which Antigravity reads once the
		// workspace is trusted.
		{Path: ".agents/mcp_config.json", Place: InProject},
	},
	// Its pages on rules, on skills, on subagents and on the workflows that skills took the
	// place of (antigravity.google/docs), read 2026-12-24. .agent is where an older release
	// kept its own.
	Reads: []string{"AGENTS.md", "GEMINI.md", ".agents/AGENTS.md", ".agents/GEMINI.md",
		".agents/rules/", ".agents/skills/", ".agents/agents/", ".agents/workflows/", ".agent/rules/", ".agent/skills/"},
	MCP: &MCP{
		// Declared from Antigravity's documentation on MCP, and not verified
		// against agy, as codex is not. Its command has no scope: it writes the
		// one user-level file, so --global runs the same command and guesses no
		// flag.
		Add: func(scope Scope, name string, s Server) []string {
			if len(s.Env) > 0 {
				// The documentation shows no flag for one.
				return nil
			}
			return addAfterDashes(scope, name, s)
		},
		Everywhere: "every project — Antigravity keeps one user-level mcp_config.json for its CLI, app and IDE",
		Key:        "mcpServers",
		AddTo:      "~/.gemini/config/mcp_config.json (or .agents/mcp_config.json for one workspace)",
		AddToUser:  "~/.gemini/config/mcp_config.json",
		// It shows env and headers only as literal values, names no form that
		// reads a variable and no key that names one, and says nothing of
		// whether a server it starts inherits its environment. It signs in to a
		// remote server itself, through OAuth, and keeps that token out of the
		// file, so that is the fix for a header; for env there is none of its
		// own to name.
		Refer: func(_, _ string, header bool) string {
			if header {
				return "drop it from headers, which Antigravity sends as written, and let Antigravity sign in " +
					"to the server where it supports OAuth — `/mcp`, then Authenticate — which keeps the token " +
					"out of this file"
			}
			return "drop it from env, which Antigravity passes as written and reads no variable into, " +
				"and give the server its credential through its own configuration instead"
		},
	},
	Hooks: &Hooks{
		// <app>/brain/<conversation>/ holds what the agent made as well as its
		// transcript, which is the one file it writes as it runs.
		Sessions: []SessionDir{
			{Path: "antigravity-cli/brain", Depth: 1, File: ".system_generated/logs/transcript.jsonl"},
			{Path: "antigravity/brain", Depth: 1, File: ".system_generated/logs/transcript.jsonl"},
			{Path: "antigravity-ide/brain", Depth: 1, File: ".system_generated/logs/transcript.jsonl"},
		},
		Events: []Event{
			{Name: "SessionStart", As: activity.EventSessionStart},
			{Name: "PreInvocation", As: activity.EventPrompt, Reason: activity.ReasonEachCall},
			{Name: "PreToolUse", As: activity.EventCall},
			{Name: "PostToolUse", As: activity.EventResult, Outcome: activity.OutcomeOK},
			{Name: "Stop", As: activity.EventTurnEnd},
		},
		Fields: Fields{Session: "rootConversationId|conversationId", Own: "conversationId", Cwd: "cwd",
			Tool: "toolCall.name", Input: "toolCall.args", Call: "toolCall.id", Prompt: "lastUserInput",
			Model: "modelName", History: "transcriptPath", Reason: "terminationReason", Failure: "error"},
		Tools: tools, MCPPrefix: "mcp_", MCPSep: "_",
		Cancels: []string{"USER_CANCELED"},
		Reply:   "{}",
		Install: &Install{
			Kind: "hooks file",
			Into: "~/.gemini/config/hooks.json",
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
			Merge: `add its "rta" hook to yours, beside your own`,
		},
		Asks:       &Asking{Event: "PreToolUse", Records: true, CanAsk: true},
		StatusLine: "antigravity-cli/settings.json",
	},
	Plan: &Plan{
		Windows: "quota buckets",
		NoneYet: "none yet — Antigravity hands its quota to its status line, which `rta hook install antigravity` says how to make rta's",
	},
	NoHistory: "Antigravity reports through its status line: `rta hook install antigravity` prints it.",
}
