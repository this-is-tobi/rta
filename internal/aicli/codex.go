package aicli

import "github.com/this-is-tobi/rta/internal/activity"

// Claude Code's field names and event names, from Codex's own hooks file. Every
// payload names the session and the model, and a subagent's names its parent's
// session, under which its calls are filed, as Claude Code's are.
//
// **A result says only that the call ended.** PostToolUse comes after a command
// that failed as after one that worked, and what tells them apart is the tool's
// output, which is content: a result is OutcomeEnded, never ok.
var codex = Client{
	Name: "codex", Label: "Codex", Bin: "codex", HomeEnv: "CODEX_HOME", HomeDir: ".codex",
	Configs: []Config{
		{Path: "config.toml"},
		// A project's own scopes Codex's servers to it, and Codex reads it once
		// the project is trusted. The audit grades it whether or not it is,
		// since it is made to be committed and a credential in it travels with
		// the repository.
		{Path: ".codex/config.toml", Place: InProject},
	},
	MCP: &MCP{
		// Read in codex's source (codex-rs/cli/src/mcp_cmd.rs) and not verified
		// against codex, which is not installed on the machine this was written on.
		// If the command is missing or fails, a person gets the block below instead,
		// which is the whole reason the fallback exists rather than an error. It
		// writes the user's config.toml alone, over a server of that name.
		Add:        addAfterDashes,
		Remove:     removeNamed,
		Overwrites: true,
		Everywhere: "every project — `codex mcp add` writes your own config.toml",
		Key:        "mcp_servers",
		TOML:       true,
		AddTo:      "~/.codex/config.toml, or config.toml in $CODEX_HOME when it is set",
		// It takes env and http_headers as static values, and reads a
		// credential from the environment through keys that name the variable:
		// env_vars, env_http_headers and bearer_token_env_var. It also asks a
		// command for the headers of a server it reaches itself: run by sh, in
		// an environment of HOME, PATH and little else, and given ten seconds
		// (codex-rs/http-headers-helper).
		HeadersHelper: "http_headers_helper",
		Refer: func(key, variable string, header bool) string {
			if header {
				return "drop it from http_headers, which Codex sends as written, and name the variable " +
					"instead: `env_http_headers = { \"" + key + "\" = \"" + variable + "\" }` reads the header from " +
					variable + " in the environment that launches Codex, and `bearer_token_env_var = \"" +
					variable + "\"` does the same for a bearer token in Authorization"
			}
			return "drop it from env, which Codex passes as written, and list it in `env_vars = [\"" +
				variable + "\"]`, which forwards " + variable + " from the environment that launches Codex"
		},
	},
	Hooks: &Hooks{
		// sessions/<year>/<month>/<day>/rollout-<time>-<session>.jsonl
		Sessions: []SessionDir{{Path: "sessions", Depth: 4}},
		Events: []Event{
			{Name: "SessionStart", As: activity.EventSessionStart},
			{Name: "UserPromptSubmit", As: activity.EventPrompt},
			{Name: "PreToolUse", As: activity.EventCall},
			{Name: "PostToolUse", As: activity.EventResult, Outcome: activity.OutcomeEnded},
			{Name: "Stop", As: activity.EventTurnEnd},
			{Name: "Interrupt", As: activity.EventTurnEnd, Reason: activity.ReasonInterrupt},
			{Name: "SessionEnd", As: activity.EventSessionEnd},
			{Name: "SubagentStart", As: activity.EventSubagentStart},
			{Name: "SubagentStop", As: activity.EventSubagentEnd},
		},
		Fields: claudeFields,
		Tools:  tools, MCPPrefix: "mcp__", MCPSep: "__",
		ModesOff: []string{"bypassPermissions"},
		Starts: Words{{"startup", "new"}, {"resume", "resumed"}, {"clear", "after /clear"},
			{"compact", "compacted"}, {"fork", "forked"}},
		CarryOn: []string{"resume", "compact", "fork"},
		// The only reason Codex gives so far, which says nothing.
		Ends: Words{{"other", ""}},
		Install: &Install{
			Kind: "hooks file",
			Into: "~/.codex/hooks.json",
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
			Merge: `add each event's group under "hooks" to the same event in yours, then trust them in /hooks`,
		},
		// Codex parses a hook's ask and runs the call, marking the hook failed:
		// its asks are told.
		Asks: &Asking{Event: "PreToolUse", Records: true, CanTell: true},
	},
	Plan: &Plan{
		Windows: "five hours and week",
		NoneYet: "none in its history — Codex writes them with each answer when it is signed in with a ChatGPT plan",
	},
}
