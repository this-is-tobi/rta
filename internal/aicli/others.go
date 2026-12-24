package aicli

import "strings"

// The clients that have one part and not the other: those rta registers with
// and does not hear from, which have no Hooks, and the one it hears through
// another's hooks and registers with nowhere, which has no MCP.

var vscode = Client{
	Name: "vscode", Label: "VS Code", Bin: "code",
	HomeDir: ".config/Code", MacHomeDir: "Library/Application Support/Code",
	Configs: []Config{{Path: "User/mcp.json"}},
	// Its references on custom instructions, agent skills and custom agents and its settings
	// (code.visualstudio.com/docs), read 2026-12-24: what it looks in when no setting says
	// otherwise.
	Reads: []string{"AGENTS.md", "CLAUDE.md", "CLAUDE.local.md", ".claude/CLAUDE.md", ".github/copilot-instructions.md",
		".github/instructions/", ".github/prompts/", ".github/agents/", ".github/skills/", ".agents/skills/",
		".claude/rules/", ".claude/agents/", ".claude/skills/"},
	MCP: &MCP{
		// Verified against code 2026-08-29 by running it against a throwaway
		// --user-data-dir: it takes {"name","command","args"} and writes
		// servers.<name>, which is VS Code's own key and not the mcpServers
		// everything else uses.
		Add: func(_ Scope, name string, s Server) []string {
			if s.URL != "" {
				return nil
			}
			return []string{"--add-mcp", object(append([]field{{"name", name}}, Form{}.fields(s, "", false)...)...)}
		},
		Overwrites: true,
		// VS Code's own CLI exposes no project-scoped variant: every run
		// already lands in the user config --global would ask for.
		Everywhere: "every project — VS Code keeps one user-level mcp.json",
		Key:        "servers",
		AddTo:      "VS Code's user mcp.json",
		// Its variables are allowed in command, args, env, url and headers:
		// ${input:id}, which it asks for once and keeps out of the file, and
		// the predefined ${env:NAME}. Its page on the MCP configuration shows a
		// credential only as an input, in env and in an Authorization header,
		// and never names ${env:NAME}, which it allows only as one of the
		// "predefined variables" a configuration may use, so the fix names the
		// input first.
		Refs: []Ref{RefEnv, RefInput},
		Refer: func(_, variable string, _ bool) string {
			id := strings.ToLower(strings.ReplaceAll(variable, "_", "-"))
			return "declare an input in the file's inputs, `{ \"type\": \"promptString\", \"id\": \"" + id +
				"\", \"password\": true }`, and reference it as `" + RefInput.Spell(id) + "`, which VS Code asks for " +
				"when the server first starts and keeps in its own secret storage rather than the file, or " +
				"as `" + RefEnv.Spell(variable) + "` with " + variable + " set in the environment that launches VS Code"
		},
	},
}

var gemini = Client{
	Name: "gemini", Label: "Gemini CLI", Bin: "gemini", HomeDir: ".gemini",
	Configs: []Config{{Path: "settings.json", Settings: true}, {Path: ".gemini/settings.json", Place: InProject, Settings: true}},
	// Its configuration reference (geminicli.com/docs), read 2026-12-24: every string of
	// settings.json has its references resolved, as the ones under MCP have.
	Settings: []Setting{
		{At: "telemetry.otlpHeaders", Holds: Headers, Prompts: true, Refs: []Ref{RefBraces, RefBare}},
		{At: "telemetry.otlpEndpoint", Holds: Address, Prompts: true, Refs: []Ref{RefBraces, RefBare}},
		{At: "tools.discoveryCommand", Holds: Command},
		{At: "tools.callCommand", Holds: Command},
		{At: "mcp.serverCommand", Holds: Command},
		{At: "hooks.*.*.hooks.*", Holds: Command},
	},
	// Its pages on GEMINI.md, custom commands, skills and subagents (geminicli.com/docs), read
	// 2026-12-24. context.fileName has it read files of another name.
	Reads: []string{"GEMINI.md", ".gemini/commands/", ".gemini/skills/", ".gemini/agents/", ".agents/skills/"},
	// Its source, read 2026-12-24 (packages/core/src/config/storage.ts and services/fileKeychain.ts).
	SignIn: []Config{{Path: "oauth_creds.json"}, {Path: "gemini-credentials.json"}, {Path: "mcp-oauth-tokens.json"}, {Path: "a2a-oauth-tokens.json"}},
	MCP: &MCP{
		// Read in its source (packages/cli/src/commands/mcp/add.ts) and not
		// verified, as codex. Left alone it writes the settings of the project it is
		// run in, over a server of that name.
		//
		// Its -- goes after the command, and is dropped: what follows it is taken as
		// it is, where a flag before it that Gemini CLI has too would be its own, and
		// a -- of the server's arguments would be the one that is dropped.
		Add: func(_ Scope, name string, s Server) []string {
			if s.URL != "" {
				return nil
			}
			args := []string{"mcp", "add", "--scope", "user"}
			for _, line := range s.Env {
				if _, value, _ := strings.Cut(line, "="); value == "" || strings.Contains(value, "=") {
					// It drops the first and cuts the second at its =.
					return nil
				}
				args = append(args, "-e", line)
			}
			return append(append(args, name, s.Command, "--"), s.Args...)
		},
		Remove: func(_ Scope, name string) []string {
			return []string{"mcp", "remove", "--scope", "user", name}
		},
		Overwrites: true,
		Everywhere: "every project — rta has `gemini mcp add` write your own settings.json",
		Key:        "mcpServers",
		AddTo:      "~/.gemini/settings.json (or .gemini/settings.json for one project)",
		AddToUser:  "~/.gemini/settings.json",
		// Its policy rules take a server's name and a tool's apart at the first _
		// between them.
		NameWithout: "_",
		// $VAR, ${VAR} and ${VAR:-default}, resolved in every string of
		// settings.json as it loads it.
		Refs: []Ref{RefBraces, RefBare},
	},
}

var cursor = Client{
	Name: "cursor", Label: "Cursor", HomeDir: ".cursor",
	Configs: []Config{{Path: "mcp.json"}, {Path: ".cursor/mcp.json", Place: InProject}},
	// Its pages on rules, skills and subagents and its help on them (docs.grok.com/build, where
	// cursor.com/docs leads now), read 2026-12-24. The commands are the ones it offers to make
	// skills of.
	Reads: []string{"AGENTS.md", "CLAUDE.md", ".cursorrules", ".cursor/rules/", ".cursor/commands/", ".cursor/skills/", ".cursor/agents/",
		".agents/skills/", ".claude/skills/", ".codex/skills/", ".claude/agents/", ".grok/agents/"},
	// It puts these together with the ones of the parent directories, and does not say up to
	// which.
	ReadsAbove: []string{"AGENTS.md", "CLAUDE.md"},
	MCP: &MCP{
		// No command: Cursor is configured by editing the file.
		Key:   "mcpServers",
		AddTo: "~/.cursor/mcp.json (or .cursor/mcp.json for one project)",
		// --global picks the one path rather than naming both. The project
		// file is rta's own default recommendation, not this one: grants an
		// agent holds then scope to the repository
		// (docs/30-boundary/60-ai-clients.md).
		AddToUser: "~/.cursor/mcp.json",
		// Expanded in command, args, env, url and headers.
		Refs: []Ref{RefEnv},
	},
}

// Not installed: Grok Build (formerly Cursor) runs Claude Code's hooks with
// payloads of its own, which are recorded as its.
var grok = Client{
	Name: "grok", Label: "Grok Build",
	// Its pages on AGENTS.md, skills, subagents and workflows (docs.grok.com/build), read
	// 2026-12-24.
	Reads: []string{"AGENTS.md", "AGENT.md", "CLAUDE.md", "CLAUDE.local.md", ".grok/rules/", ".grok/skills/", ".grok/agents/",
		".grok/personas/", ".grok/workflows/", ".claude/rules/", ".claude/skills/", ".claude/agents/", ".cursor/rules/"},
	// Its pages on MCP servers and for an enterprise (docs.grok.com/build), read 2026-12-24. The
	// second names auth.json and not its directory, which is taken to be the one all the rest of
	// its files are in.
	SignIn: []Config{{Path: ".grok/auth.json", Place: UnderHome}, {Path: ".grok/mcp_credentials.json", Place: UnderHome}},
	Hooks: &Hooks{
		Fields: Fields{Session: "conversation_id", Model: "model"},
		Marks:  []string{"cursor_version"},
	},
}
