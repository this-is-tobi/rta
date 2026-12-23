// Package aicli is what rta knows of each AI client, once: what it is called,
// where it keeps its files, how rta is registered with it as an MCP server,
// what its hooks send, and what a page says of it where it has nothing to
// show. The hooks, the registration, the doctor, the audit of clients'
// configuration, the usage tally and the pages about agents all read it here,
// so that none of them can say something else of the same client.
//
// **A client is an entry, and an entry is data.** Adding one is a file here, a
// reader of its session history (internal/usage), and fixtures. What data
// cannot say — the shape of a hooks file, how an answer is encoded, how a
// history is read — is code, kept by the package that has the reader and
// attached to the entry there by name (internal/hook, internal/usage,
// builtin/audit), since this package is imported by all of them and imports
// none.
//
// Not every client has every part. An AI CLI whose hooks rta hears has Hooks;
// an editor that only speaks MCP has none, and a CLI heard through another's
// hooks has no MCP. A part an entry does not have is nil, never half filled.
//
// **Laid out by the compiler, never built.** The hook receiver is a process
// started for every tool call an agent makes, and it looks one entry up. So an
// entry holds strings, slices, functions and pointers to literals, which cost
// a process nothing to have, and no map, which would be made at every start.
package aicli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Client is one AI client rta knows.
type Client struct {
	// Name is the client's word on rta's command line (`rta hook claude …`,
	// `rta mcp install claude`), in the record and in the configuration; Label
	// is how a page names it, and Short how a table short of room does, when
	// Label is long (ShortLabel).
	Name, Label, Short string
	// Bin is the command a person runs, looked for on PATH to say whether the
	// client is on this machine; "" for one that has none.
	Bin string
	// HomeDir is its directory under the home directory, and MacHomeDir where
	// macOS puts it when that is elsewhere. HomeEnv is the variable that moves
	// it, "" for a client that has none.
	HomeDir, MacHomeDir, HomeEnv string
	// Signs are directories under HomeDir that only this client makes, for a
	// HomeDir another client keeps too: ~/.gemini is Gemini CLI's as much as
	// Antigravity's. When there are any, one of them present says the client is
	// here, and HomeDir alone does not.
	Signs []string
	// Configs are the files that say what the client starts and what its agent
	// may run, the user's before a project's.
	Configs []Config
	// MCP is how rta is registered with the client; nil for one rta only hears
	// through another's hooks.
	MCP *MCP
	// Hooks are how the client reports to rta as it runs; nil for one rta does
	// not hear from.
	Hooks *Hooks
	// Plan is what a page says of the client's plan; nil for one rta does not
	// hear from.
	Plan *Plan
	// NoHistory is why rta reads what the client's calls spent from no history
	// of its own, in a sentence that says where they are read from; "" for one
	// whose history it reads (internal/usage).
	NoHistory string
}

// Config is one file a client keeps its configuration in.
type Config struct {
	Path string // under Place
	Place
	// Deny says the file holds the rules of what the agent may run, which is
	// where a person denies it rta's own commands.
	Deny bool
	// NoServers says the client takes no MCP server from the file: what looks like one
	// there is started by nobody.
	NoServers bool
}

// Place is the directory a Config is under.
type Place uint8

const (
	// InHome is the client's own directory (Client.HomeIn).
	InHome Place = iota
	// BesideHome is the home directory, beside the client's own, and the
	// client's own once HomeEnv moves it.
	BesideHome
	// InProject is the directory the client is run in.
	InProject
)

// Plan is what a page says of a CLI's plan around its figures, which the CLI
// hands to its status line or keeps in its history.
type Plan struct {
	// Windows is what the figures are of, "five hours and week"; "" for a CLI
	// that keeps none on this machine.
	Windows string
	// NoneYet is why a CLI that is here has no figures to show.
	NoneYet string
	// NoneSent is why its status line ran and carried none; "" has a page say
	// only that it did.
	NoneSent string
	// Stated is a plan the person states, a monthly allowance of credits or
	// requests under hooks.plans in the configuration, which the credits the
	// CLI's history counts are read against.
	Stated bool
}

// clients is every entry, in the order pages list them.
var clients = []*Client{&claude, &vscode, &copilot, &codex, &gemini, &antigravity, &cursor, &grok}

// Clients is every client rta knows, in the order pages list them. They are
// the package's own: read, never written.
func Clients() []*Client { return clients }

// Find is the client named name.
func Find(name string) (*Client, bool) {
	for _, c := range clients {
		if c.Name == name {
			return c, true
		}
	}
	return nil, false
}

// ShortLabel is how a table short of room names the client: its Short, or its
// Label when it has none.
func (c *Client) ShortLabel() string {
	if c.Short != "" {
		return c.Short
	}
	return c.Label
}

// Env is the machine a client is looked for on: a home, the environment, and
// PATH. A value, so that a test is a machine of its own.
type Env struct {
	Home     string
	Getenv   func(string) string
	LookPath func(string) (string, error)
}

// HostEnv is this machine.
func HostEnv() Env {
	home, _ := os.UserHomeDir()
	return Env{Home: home, Getenv: os.Getenv, LookPath: exec.LookPath}
}

// Shown is path as a person reads it: from ~ when it is under the home.
func (env Env) Shown(path string) string {
	rel, err := filepath.Rel(env.Home, path)
	switch {
	case !filepath.IsAbs(env.Home) || err != nil || !filepath.IsLocal(rel):
		return path
	case rel == ".":
		return "~"
	}
	return "~/" + rel
}

// HomeIn is the client's directory: its home variable when that is set, as the
// client itself reads it, and its directory under the home otherwise; "" when
// there is neither.
func (c *Client) HomeIn(env Env) string {
	if moved := c.movedTo(env); moved != "" {
		return moved
	}
	dir := c.HomeDir
	if runtime.GOOS == "darwin" && c.MacHomeDir != "" {
		dir = c.MacHomeDir
	}
	if env.Home == "" || dir == "" {
		return ""
	}
	return filepath.Join(env.Home, dir)
}

// movedTo is where the client's variable puts its directory, read from where
// rta runs as the client reads it from where it runs; "" when it is not set.
func (c *Client) movedTo(env Env) string {
	if c.HomeEnv == "" || env.Getenv == nil {
		return ""
	}
	set := env.Getenv(c.HomeEnv)
	if set == "" {
		return ""
	}
	abs, err := filepath.Abs(set)
	if err != nil {
		return ""
	}
	return abs
}

// PathIn is where f is for a client run in the directory dir; "" for a file of
// the user's when there is no home directory for it to be under.
func (c *Client) PathIn(env Env, dir string, f Config) string {
	under := c.HomeIn(env)
	switch {
	case f.Place == InProject:
		under = dir
	case f.Place == BesideHome && c.movedTo(env) == "":
		under = env.Home
	}
	if under == "" {
		return ""
	}
	return filepath.Join(under, f.Path)
}

// OnPath says whether the client's command is on PATH.
func (c *Client) OnPath(env Env) bool {
	if c.Bin == "" || env.LookPath == nil {
		return false
	}
	_, err := env.LookPath(c.Bin)
	return err == nil
}

// Found says whether the client is on this machine: its command on PATH, or its
// directory present, or one of its Signs in it when it has any.
func (c *Client) Found(env Env) bool {
	if c.OnPath(env) {
		return true
	}
	home := c.HomeIn(env)
	if home == "" {
		return false
	}
	if len(c.Signs) == 0 {
		return isDir(home)
	}
	for _, sign := range c.Signs {
		if isDir(filepath.Join(home, sign)) {
			return true
		}
	}
	return false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
