package aicli

import (
	"encoding/json"
	"strings"
)

// The clients that have one part and not the other: those rta registers with
// and does not hear from, which have no Hooks, and the one it hears through
// another's hooks and registers with nowhere, which has no MCP.

var vscode = Client{
	Name: "vscode", Label: "VS Code", Bin: "code",
	HomeDir: ".config/Code", MacHomeDir: "Library/Application Support/Code",
	Configs: []Config{{Path: "User/mcp.json"}},
	MCP: &MCP{
		// Verified against code 2026-08-29 by running it against a throwaway
		// --user-data-dir: it takes {"name","command","args"} and writes
		// servers.<name>, which is VS Code's own key and not the mcpServers
		// everything else uses.
		Add: func(_ Scope, s Server) []string {
			spec, _ := json.Marshal(struct {
				Name string `json:"name"`
				Server
			}{Name: "rta", Server: s})
			return []string{"--add-mcp", string(spec)}
		},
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
	Configs: []Config{{Path: "settings.json"}},
	MCP: &MCP{
		// Declared but not verified, as codex.
		Add: func(_ Scope, s Server) []string {
			return append([]string{"mcp", "add", "rta", s.Command}, s.Args...)
		},
		Key:   "mcpServers",
		AddTo: "~/.gemini/settings.json",
		// $VAR, ${VAR} and ${VAR:-default}, resolved in every string of
		// settings.json as it loads it.
		Refs: []Ref{RefBraces, RefBare},
	},
}

var cursor = Client{
	Name: "cursor", Label: "Cursor", HomeDir: ".cursor",
	Configs: []Config{{Path: "mcp.json"}, {Path: ".cursor/mcp.json", Place: InProject}},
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
	Hooks: &Hooks{
		Fields: Fields{Session: "conversation_id", Model: "model"},
		Marks:  []string{"cursor_version"},
	},
}
