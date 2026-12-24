package aicli

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/activity"
)

// claudeFields are Claude Code's, which Codex names its own as.
var claudeFields = Fields{Session: "session_id", Cwd: "cwd", Tool: "tool_name", Input: "tool_input",
	Call: "tool_use_id", Prompt: "prompt", Model: "model", Mode: "permission_mode",
	History: "transcript_path", Millis: "duration_ms", Interrupt: "is_interrupt", Source: "source",
	Reason: "reason", Agent: "agent_type"}

// savedRules is its page on permissions (code.claude.com/docs/en/permissions).
const savedRules = "Claude Code writes a rule there when a command is approved with \"Yes, and don't ask again\", with what was typed in it"

var claude = Client{
	Name: "claude", Label: "Claude Code", Bin: "claude", HomeEnv: "CLAUDE_CONFIG_DIR", HomeDir: ".claude",
	Configs: []Config{
		{Path: "settings.json", Deny: true, NoServers: true, Settings: true},
		{Path: "settings.local.json", NoServers: true, Settings: true},
		// Its registrations for the user and for each directory.
		{Path: ".claude.json", Place: BesideHome},
		{Path: ".mcp.json", Place: InProject},
		{Path: ".claude/settings.json", Place: InProject, NoServers: true, Settings: true},
		{Path: ".claude/settings.local.json", Place: InProject, NoServers: true, Settings: true},
	},
	// Its settings reference, hooks and permissions pages (code.claude.com/docs), read
	// 2026-12-24. What it says of env is that a value there is plain text in the file and
	// reaches every subprocess, and that apiKeyHelper is for an API credential; it says
	// nothing of a reference in one, so nothing is said of it here.
	//
	// Not here: primaryApiKey, oauthAccount and customApiKeyResponses of ~/.claude.json,
	// which are its own store of what a person signed in with.
	Settings: []Setting{
		{At: "env", Holds: Variables, Helper: "apiKeyHelper", HelperFor: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"}},
		{At: "apiKeyHelper", Holds: Command, Prompts: true, Prints: PrintsKey},
		{At: "awsAuthRefresh", Holds: Command, Prompts: true},
		{At: "awsCredentialExport", Holds: Command, Prompts: true},
		{At: "gcpAuthRefresh", Holds: Command, Prompts: true},
		{At: "customHeadersHelper", Holds: Command, Prompts: true, Prints: PrintsHeaders, OwnOnly: true},
		{At: "otelHeadersHelper", Holds: Command, Prompts: true, Prints: PrintsHeaders},
		{At: "statusLine", Holds: Command},
		{At: "fileSuggestion", Holds: Command},
		{At: "hooks.*.*.hooks.*", Holds: Command},
		{At: "hooks.*.*.hooks.*.headers", Holds: Headers, Refs: []Ref{RefBracesOnly, RefBare}, Refer: func(_, scheme, variable string) string {
			return "write `" + strings.TrimSpace(scheme+" "+RefBare.Spell(variable)) + "` for the value and list it in the hook's `\"allowedEnvVars\": [\"" + variable +
				"\"]`, which has Claude Code fill it in from the environment that launches it"
		}},
		{At: "hooks.*.*.hooks.*.url", Holds: Address, Refer: func(_, _, variable string) string {
			return "send it in a header where the service takes it there: `\"Authorization\": \"Bearer " + RefBare.Spell(variable) +
				"\"` with `\"allowedEnvVars\": [\"" + variable + "\"]` in the hook is filled in from the environment that launches Claude Code"
		}},
		{At: "permissions.allow", Holds: Rules, Note: savedRules},
		{At: "permissions.ask", Holds: Rules, Note: savedRules},
		{At: "permissions.deny", Holds: Rules, Note: savedRules},
	},
	// Its pages on memory, on skills and on the .claude directory (code.claude.com/docs),
	// read 2026-12-24. It asks before it follows a CLAUDE.md or a rule that is a link out of
	// the directory it is run in, and says so of nothing else here: of a skill it says that
	// the link is followed.
	Reads: []string{"CLAUDE.md", "CLAUDE.local.md", "AGENTS.md", ".claude/CLAUDE.md", ".claude/AGENTS.md", ".claude/loop.md",
		".claude/rules/", ".claude/commands/", ".claude/agents/", ".claude/skills/", ".claude/output-styles/", ".claude/workflows/",
		".claude/agent-memory/", ".claude/agent-memory-local/"},
	// The first five up to the root of the machine; of the rules it shows how to leave the
	// ones above out, and not where it stops. Skills and agents end with the repository.
	ReadsAbove: []string{"CLAUDE.md", "CLAUDE.local.md", "AGENTS.md", ".claude/CLAUDE.md", ".claude/AGENTS.md", ".claude/rules/"},
	// Its page on authentication, read 2026-12-24, with macOS's keychain before the first. A
	// Console account it is signed in to without an API key is a profile that Anthropic's other
	// tools have as well, wherever its own directory is; what is beside it in configs has no
	// secret in it (platform.claude.com/docs).
	SignIn: []Config{{Path: ".credentials.json"}, {Path: ".config/anthropic/credentials/", Place: UnderHome}},
	MCP: &MCP{
		// Verified against claude 2026-08-29: `claude mcp add <name>
		// <command> [args...]`, with `--` before rta's own flags. --scope user
		// is claude's own flag, documented in docs/30-boundary/60-ai-clients.md
		// and confirmed there against the real CLI; without it the entry is
		// the directory's (its local scope), which rta leaves to the default.
		//
		// A remote server that asks a command for its headers takes `mcp add-json
		// <name> <json>`, the one of its commands that has a place for one.
		Add: func(scope Scope, name string, s Server) []string {
			var flags []string
			if scope != "" && scope != ScopeLocal {
				flags = []string{"--scope", string(scope)}
			}
			if s.URL != "" {
				return append([]string{"mcp", "add-json", name, object(Form{}.fields(s, "headersHelper", false)...)}, flags...)
			}
			return addLocal(name, s, flags...)
		},
		// Verified against claude's own `mcp remove --help`: <name> and
		// --scope local|user|project, which without it takes the entry out of
		// whichever scope holds it and refuses when two do.
		Remove: func(scope Scope, name string) []string {
			return []string{"mcp", "remove", name, "--scope", string(scope)}
		},
		ByScope: true,
		Key:     "mcpServers",
		AddTo:   ".mcp.json (or ~/.claude.json)",
		// Expanded in command, args, env, url and headers, in a project's
		// .mcp.json and in the user and local servers of ~/.claude.json.
		Refs:          []Ref{RefBraces},
		HeadersHelper: "headersHelper",
		// Set or not, and whatever :-default follows one, a remote server
		// receives nothing where the reference stands. It does so, its
		// documentation on MCP says, so that a project's .mcp.json or a plugin
		// cannot send Claude Code's own credentials, or a cloud provider's, to
		// a server the file names.
		//
		// **These are the names that documentation gives, and it gives them as
		// examples**: "such as" ANTHROPIC_API_KEY and ANTHROPIC_AUTH_TOKEN for
		// Claude Code's own, AWS_BEARER_TOKEN_BEDROCK for a cloud provider's,
		// HTTPS_PROXY and NPM_TOKEN for others the environment carries. The
		// whole set is not published, and it is not the pattern Claude Code
		// strips from a headers helper's environment — its page says API_KEY
		// expands as written — so a name is recognised here only where the
		// documentation names it, and one it does not is left ungraded rather
		// than guessed at.
		Emptied: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "AWS_BEARER_TOKEN_BEDROCK", "HTTPS_PROXY", "NPM_TOKEN"},
	},
	Hooks: &Hooks{
		// projects/<the folder it ran in, spelled as a name>/<session>.jsonl
		Sessions: []SessionDir{{Path: "projects", Depth: 2}},
		Events: []Event{
			{Name: "SessionStart", As: activity.EventSessionStart},
			{Name: "UserPromptSubmit", As: activity.EventPrompt},
			{Name: "PreToolUse", As: activity.EventCall},
			{Name: "PostToolUse", As: activity.EventResult, Outcome: activity.OutcomeOK},
			{Name: "PostToolUseFailure", As: activity.EventResult, Outcome: activity.OutcomeFailed},
			{Name: "Stop", As: activity.EventTurnEnd},
			{Name: "StopFailure", As: activity.EventTurnEnd, Outcome: activity.OutcomeFailed},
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
		Ends: Words{{"prompt_input_exit", "exited"}, {"clear", "/clear"}, {"resume", "/resume"},
			{"logout", "logged out"}, {"other", ""}},
		Install: &Install{
			Kind:       "plugin",
			Into:       "a Claude Code plugin under ~/.claude/skills/rta-hooks",
			Writes:     "a Claude Code plugin that rta owns; settings.json is not touched",
			Never:      "blocks, changes or delays a call: every hook but the session's end runs in the background",
			NeverRules: "refuses or changes a call itself: an ask is yours to answer",
			Waits:      "before a call and on its result, for rta's answer: about ten milliseconds, nearly all of it rta starting",
			Takes:      "new sessions report from now on, and a running one after /reload-plugins",
			Unheard: Unheard{Next: "/reload-plugins in the session",
				Hint: "a session started before the install reports once /reload-plugins runs in it, " +
					"and `claude plugin list` shows rta-hooks@skills-dir, which has to be enabled"},
		},
		Asks: &Asking{Event: "PreToolUse", Records: true, CanAsk: true, CanTell: true,
			Unattended: "a print-mode run (claude -p) has nobody to answer, and refuses the call"},
		StatusLine: "settings.json",
	},
	Plan: &Plan{
		Windows: "five hours and week",
		NoneYet: "none yet — Claude Code hands its plan's figures to its status line, which `rta hook install claude` " +
			"says how to make rta's; it sends them to Pro, Max and Ultra subscribers only, once a session's first answer is in",
		NoneSent: "Claude Code sent no plan figures — it sends them to Pro, Max and Ultra subscribers only, and not for an API key",
	},
}
