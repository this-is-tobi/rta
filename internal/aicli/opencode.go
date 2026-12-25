package aicli

import "strings"

// Read in OpenCode 2's source and documentation, and not verified against the CLI, as
// codex. OpenCode 1 is not supported: its file is read as far as OpenCode 2 reads it,
// which is a server under `mcp` itself, and its `mcp add` has no --global and refuses
// one that is given, with nothing written and no question asked. So what rta runs
// fails there, and the block and its note are what a person gets.
//
// rta hears nothing from it: it has no command hook, only a plugin in JavaScript. So
// it has no Hooks and no Plan, and no page lists it among what is reported or counted.
var opencode = Client{
	Name: "opencode", Label: "OpenCode", Bin: "opencode",
	// The same two on macOS, where it follows the XDG variables as well.
	HomeDir: ".config/opencode", HomeEnv: "OPENCODE_CONFIG_DIR", HomeBase: "XDG_CONFIG_HOME",
	DataDir: ".local/share/opencode", DataBase: "XDG_DATA_HOME",
	// A server is taken whole from the last of them that has its name.
	Configs: []Config{
		// What denies there is a policy, which no later file undoes, so the first will do.
		{Path: "opencode.json", Deny: true}, {Path: "opencode.jsonc"},
		{Env: "OPENCODE_CONFIG"},
		{Path: "opencode.json", Place: InProject, Above: true}, {Path: "opencode.jsonc", Place: InProject, Above: true},
		{Path: ".opencode/opencode.json", Place: InProject, Above: true}, {Path: ".opencode/opencode.jsonc", Place: InProject, Above: true},
		// Its terminal's own, which is one file and has none of a project's over it.
		{Path: "cli.json", NoServers: true},
	},
	// Its source (packages/core/src/config), which follows a link in every one of them. Not
	// its plugins, which are code.
	Reads: openCodeReads,
	// The files up to the home directory, and what is in a directory up to the root.
	ReadsAbove: openCodeReads,
	// Its source (packages/cli/src/database-path.ts): OpenCode 1's two files, which OpenCode 2
	// takes into its database and leaves where they were, and the database, which is the one its
	// variable names, else opencode.db, else for a build of another channel one with the name of
	// that channel in it. What an older one of the next channel had is in opencode-next.db, and
	// is taken from there and left as well.
	SignIn: []Config{{Path: "auth.json", Place: InData}, {Path: "mcp-auth.json", Place: InData},
		{Env: "OPENCODE_DB", Place: InData, Database: true},
		{Path: "opencode.db", Place: InData, Database: true}, {Path: "opencode-*.db", Place: InData, Database: true}},
	// The variable is that of its background server, which keeps the one it was started
	// with, so what a shell holds is a guess at what OpenCode goes by. What an
	// administrator set is nothing the person can change.
	Over: Over{Env: "OPENCODE_CONFIG_CONTENT", Dir: "/etc/opencode", MacDir: "/Library/Application Support/opencode",
		MacProfile: "ai.opencode.managed.plist"},
	MCP: &MCP{
		// Left alone it writes in the directory it is run in. A header can name a variable
		// as a value in the environment can, so a remote server that takes a credential is
		// one it has a place for.
		//
		// It takes no variable and no header that is empty, and repeats the value it was
		// given when it refuses one.
		Add: func(_ Scope, name string, s Server) []string {
			if s.Headers != "" {
				return nil
			}
			args := []string{"mcp", "add", name, "--global"}
			given, flag, between := s.Env, "--env", "="
			if s.URL != "" {
				args = append(args, "--url", s.URL)
				given, flag, between = s.Sent, "--header", ": "
			}
			for _, line := range given {
				key, value, _ := strings.Cut(line, between)
				if value == "" {
					return nil
				}
				args = append(args, flag, key+"="+value)
			}
			if s.URL != "" {
				return args
			}
			return append(append(args, "--", s.Command), s.Args...)
		},
		// And has no command that takes one out.
		Overwrites: true,
		Everywhere: "every project — rta has `opencode mcp add` write your own configuration",
		Key:        "mcp.servers",
		OlderKey:   "mcp",
		// The older place is read by the older release's rules, which know no disabled, and
		// today's by ones that know no enabled.
		Form: Form{Local: "local", Remote: "remote", OneList: true, Env: "environment",
			Off: "disabled", OlderOff: "enabled"},
		AddTo:     "~/.config/opencode/opencode.json (or opencode.json for one project)",
		AddToUser: "~/.config/opencode/opencode.json",
		Note: "an opencode.jsonc beside the file is read too, and goes before it. The block is for OpenCode 2: OpenCode 1, " +
			"whose command is `opencode` as well, takes no --global and reads no server under mcp.servers. " +
			"`opencode --version` says which is here",
		// Replaced as text before the file is parsed, so in command, environment, headers
		// and url alike. ${env:NAME} is that with a $ in front of the value.
		Refs: []Ref{RefPlainEnv, RefPlainFile},
		// Not from the environment that launches it, which is what most clients read.
		Refer: func(_, variable string, _ bool) string {
			return "reference it from the file as `" + RefPlainEnv.Spell(variable) + "`, and set " + variable + " for OpenCode"
		},
		Restart: []string{"service", "restart"},
		Environment: "OpenCode reads it in the environment of its background server, which keeps the one it was started " +
			"with: `opencode service restart` gives it that of the shell it is run in. A variable that is not set " +
			"there is an empty value, and OpenCode does not say so. The commands its agent runs have the variable as well",
	},
}

var openCodeReads = []string{"AGENTS.md", "CLAUDE.md", ".opencode/agent/", ".opencode/agents/", ".opencode/mode/", ".opencode/modes/",
	".opencode/command/", ".opencode/commands/", ".opencode/skill/", ".opencode/skills/", ".claude/skills/", ".agents/skills/"}
