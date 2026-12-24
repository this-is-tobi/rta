package aicli

import "github.com/this-is-tobi/rta/internal/activity"

// The PascalCase event names, which select Copilot CLI's VS Code-compatible
// payload: Claude Code's field names, and Claude Code's names for the tools
// that have one.
//
// **No PreToolUse recorded.** Copilot reports no call id, so a call and its
// result could not be paired: the result alone is the call, with how it ended.
// And in Copilot CLI a call hook that exits non-zero denies the call, so rta
// installs one only when a rule is on, to be answered (Asks) and not recorded;
// the receiver exits 0 whatever happens.
var copilot = Client{
	Name: "copilot", Label: "GitHub Copilot CLI", Short: "Copilot CLI", Bin: "copilot",
	HomeEnv: "COPILOT_HOME", HomeDir: ".copilot",
	Configs: []Config{{Path: "mcp-config.json"}},
	// Its command reference and its page on custom instructions (docs.github.com/copilot),
	// read 2026-12-24.
	Reads: []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", ".claude/CLAUDE.md", ".github/copilot-instructions.md",
		".github/instructions/", ".github/agents/", ".github/skills/", ".agents/skills/",
		".claude/rules/", ".claude/agents/", ".claude/skills/", ".claude/commands/"},
	// The rest ends with the repository. Of these it says that the ones of a parent directory
	// are read, and not of which.
	ReadsAbove: []string{".github/skills/"},
	// Its pages on authentication and on its configuration directory (docs.github.com/copilot),
	// read 2026-12-24: where there is no keychain its token, the servers it signed in to and
	// what they are sent, and with one as well the keys of other providers, in plain text.
	SignIn: []Config{{Path: "config.json"}, {Path: "mcp-oauth-config/"}, {Path: "mcp-secrets/"}, {Path: "providers.json"}},
	MCP: &MCP{
		// Declared from its documentation on MCP and not verified, as codex. A
		// release without the command leaves the block, which its /mcp prompt takes
		// as well.
		Add:        addAfterDashes,
		Remove:     removeNamed,
		Everywhere: "every project — `copilot mcp add` writes your own mcp-config.json",
		Key:        "mcpServers",
		AddTo:      "~/.copilot/mcp-config.json, or mcp-config.json in $COPILOT_HOME when it is set",
		Note:       "Copilot can also do this from its own prompt: run `copilot`, then `/mcp`.",
		// Read in a server's env values, and any other form taken literally;
		// its headers are read the same way, which its documentation does not
		// state.
		Refs: []Ref{RefBracesOnly},
	},
	Hooks: &Hooks{
		// session-state/<session>/events.jsonl from 1.0, and before it
		// session-state/<session>.jsonl, which an older release writes still:
		// the one that ignores rta's file.
		Sessions: []SessionDir{{Path: "session-state", Depth: 1, File: "events.jsonl"}, {Path: "session-state", Depth: 1}},
		Events: []Event{
			{Name: "SessionStart", As: activity.EventSessionStart},
			{Name: "UserPromptSubmit", As: activity.EventPrompt},
			{Name: "PostToolUse", As: activity.EventResult, Outcome: activity.OutcomeOK},
			{Name: "PostToolUseFailure", As: activity.EventResult, Outcome: activity.OutcomeFailed},
			{Name: "Stop", As: activity.EventTurnEnd},
			{Name: "SubagentStop", As: activity.EventSubagentEnd},
			{Name: "SessionEnd", As: activity.EventSessionEnd},
		},
		Fields: Fields{Session: "session_id", Cwd: "cwd", Tool: "tool_name", Input: "tool_input",
			Prompt: "prompt", InitialPrompt: "initial_prompt", History: "transcript_path",
			Source: "source", Reason: "reason", Agent: "agent_type"},
		Tools: tools,
		// "new", "complete" and "error" are words already.
		Starts:  Words{{"startup", "new"}, {"resume", "resumed"}},
		CarryOn: []string{"resume"},
		Ends:    Words{{"user_exit", "exited"}, {"abort", "aborted"}, {"timeout", "timed out"}},
		Install: &Install{
			Kind: "drop-in",
			Into: "a hooks file in ~/.copilot/hooks",
			// config.json held a person's hooks once and settings.json holds
			// them now; neither is written.
			Writes:     "a hooks file rta owns, beside any of yours; config.json and settings.json are not touched",
			Never:      "blocks or changes a call: it hears of each one after it ran",
			NeverRules: "refuses or changes a call itself: an ask is yours to answer, and the hook exits 0 whatever happens",
			Waits:      "before a call and on its result, for rta's answer: about ten milliseconds, nearly all of it rta starting",
			Takes:      "new sessions report from now on",
			// 0.0.414 reads hooks from a repository's .github/hooks, from its
			// session and from its plugins, and from nothing under
			// COPILOT_HOME: installed there, the file is never read. 1.0.115 is
			// the first release whose changelog names the user hooks directory;
			// the one that brought it is not known, and 1.0.115 is a version a
			// person can be told and be right.
			Needs: "Copilot CLI 1.0.115 or later",
			Unheard: Unheard{Next: "copilot version: 1.0.115 or later",
				Hint: "Copilot CLI reads this hooks file from 1.0.115 on, and an older one ignores it without a word: " +
					"`copilot version` says which one runs here"},
		},
		Asks: &Asking{Event: "PreToolUse", CanAsk: true,
			Unattended: "in autopilot nobody is asked, and Copilot CLI refuses the call"},
	},
	Plan: &Plan{
		NoneYet: "Copilot CLI keeps no figure of its plan's allowance on this machine",
		Stated:  true,
	},
}
