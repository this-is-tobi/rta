// Package hook is rta beside the AI CLIs people already use: what each one's
// hook payloads say, the receiver each CLI runs on every event (`rta hook
// <cli> <event>`), and how rta puts itself into each without editing a file it
// did not write.
//
// A hook runs inside the agent's own process and settings. It hardens and
// correlates and never gates: what it reports is what the CLI said, recorded
// for the person to read (internal/activity), and it never refuses or changes
// a call — the receiver exits 0 whatever happens, rta's own bugs included.
// With a rule on (answer.go) it may ask the person before a call, in the
// CLI's own prompt; the person decides, never rta.
//
// A CLI is an entry of internal/aicli and not a package, so the next one is
// cheap: the entry is data wherever data can say it, and what is here is the
// code it cannot — how a CLI's hooks file is laid out, how it reads an answer,
// how its configuration names the servers it starts.
package hook

import (
	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/plans"
)

// CLI is one AI CLI rta can hear from: its entry, what it reports, and the code
// that goes with it.
type CLI struct {
	aicli.Client
	aicli.Hooks
	Code
}

// Code is what data cannot say of a CLI.
type Code struct {
	// Render is the files for p, by path under the CLI's home, in the order they
	// are written; nil for a CLI rta puts no hooks into. The paths do not depend
	// on p. For a CLI whose hooks file is the person's own (Commands) it is one
	// file, that one.
	Render func(c CLI, p Params) ([]File, error)
	// Commands is the commands a hooks file, read as JSON, runs on event: what
	// the CLI would run, so that a hook turned off or filed under another event
	// is not counted. Set for a CLI whose hooks file is the person's own
	// (shared.go).
	Commands func(doc any, event string) []string
	// Encode is the reply that carries an answer before a call, in the CLI's
	// shape.
	Encode func(Answer) string
	// Servers are the argument lists of the rta servers the CLI starts for a
	// session in one of dirs, read from its own configuration; nil for a CLI
	// whose configuration rta does not read, which the nudge then never
	// speaks in.
	Servers func(env Env, dirs []string) [][]string
	// ReadLine reads the payload the CLI hands the command that draws its
	// status line, the one place it gives its plan's figures to anything else;
	// nil for a CLI with none.
	ReadLine func(payload []byte) (plans.Reading, bool)
	// PlanInHistory reads the plan's figures out of the CLI's own history,
	// under its home; nil for a CLI that keeps none there.
	PlanInHistory func(home string) (plans.Snapshot, bool, error)
}

// codes is each CLI's code, by its entry's name.
var codes = []struct {
	cli string
	Code
}{
	{"claude", Code{Render: renderClaude, Encode: encodeClaude, Servers: claudeServers, ReadLine: plans.FromClaude}},
	{"copilot", Code{Render: renderCopilot, Encode: encodeCopilot}},
	{"codex", Code{Render: renderCodex, Commands: codexCommands, Encode: encodeClaude, Servers: codexServers,
		PlanInHistory: plans.Codex}},
	{"antigravity", Code{Render: renderAntigravity, Commands: antigravityCommands, Encode: encodeAntigravity,
		ReadLine: plans.FromAntigravity}},
}

// Env is the machine a CLI is looked for on.
type Env = aicli.Env

// HostEnv is this machine.
func HostEnv() Env { return aicli.HostEnv() }

// CLIs is every CLI rta can hear from, in the order pages list them.
func CLIs() []CLI {
	var out []CLI
	for _, c := range aicli.Clients() {
		if c.Hooks != nil {
			out = append(out, withCode(c))
		}
	}
	return out
}

// Find is the CLI named name. It builds nothing but the one it finds: the
// receiver asks at every tool call an agent makes.
func Find(name string) (CLI, bool) {
	c, ok := aicli.Find(name)
	if !ok || c.Hooks == nil {
		return CLI{}, false
	}
	return withCode(c), true
}

// withCode is the client with what is code of its hooks (codes).
//
// Never inlined: a CLI is a large struct, and what looks one up is short enough to be
// written out where it is called.
//
//go:noinline
func withCode(c *aicli.Client) CLI {
	out := CLI{Client: *c, Hooks: *c.Hooks}
	for i := range codes {
		if codes[i].cli == c.Name {
			out.Code = codes[i].Code
		}
	}
	return out
}

// claudeServers are the rta servers Claude Code starts for a session in one
// of dirs: the user's, the project's .mcp.json, and the directory's own.
func claudeServers(env Env, dirs []string) [][]string {
	out := make([][]string, 0, len(dirs))
	for _, dir := range dirs {
		for _, r := range audit.ClaudeRegistrations(env, dir) {
			out = append(out, r.Args)
		}
	}
	return out
}

// codexServers are the rta servers Codex starts for a session in dirs, the
// first of which is where it runs: its config.toml's, and those of the
// project's own .codex/config.toml layers when the project is trusted.
func codexServers(env Env, dirs []string) [][]string {
	found := audit.CodexRegistrations(env)
	if len(dirs) > 0 {
		found = append(found, audit.CodexProjectRegistrations(env, dirs[0])...)
	}
	out := make([][]string, 0, len(found))
	for _, r := range found {
		out = append(out, r.Args)
	}
	return out
}
