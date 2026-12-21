package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/internal/atomicfile"
)

// Where rta is already registered, read from the files `audit clients` reads.
//
// **A second question over the same reader**, and not a second reader. `rta
// doctor` and `rta mcp install` need to know whether an MCP client has been
// told about rta, and the audit already knows where each client keeps that and
// how to walk it: a declaration is found by its shape (an object with a
// `command`), wherever it sits, so a client whose file moves its servers one
// level deeper is still read. A copy of that walk in the command layer would
// be wrong the week after a release, in a different way.
//
// It reads and never writes, for the reason the audit does.

// Registration is one declaration in a client's configuration that launches
// `rta mcp serve`, and where it was found.
type Registration struct {
	// Label names the client and, for a file under the working directory,
	// says so: "Cursor", "Cursor (this project)".
	Label string
	// File is the configuration it was found in.
	File string
	// Name is the key it is declared under, which is not always "rta".
	Name    string
	Command string
	Args    []string
}

// As is the agent name the declaration starts the server as, or "" for one
// that names none — a server that records its calls under no name, and that
// no grant can be issued to.
func (r Registration) As() string { return asIn(r.Args) }

func asIn(args []string) string {
	for i, a := range args {
		if a == "--as" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// ServesMCP says whether args are rta's own `mcp serve`, whatever the binary
// that precedes them is called.
func ServesMCP(args []string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "mcp" && args[i+1] == "serve" {
			return true
		}
	}
	return false
}

// launchesRta says whether a declaration starts an rta MCP server. The two
// words after the binary are the test, because the binary's own name is
// whatever the operator's package, build or container made it; `mcp serve` is
// what the server is called wherever it lives.
func launchesRta(d serverDecl) bool {
	return ServesMCP(d.args) || d.name == "rta" || filepath.Base(d.command) == "rta"
}

// Unread is a file that exists and could not be asked: one that might hold a
// registration and cannot say is not the same answer as one that holds none.
type Unread struct {
	Label, File string
}

// Registrations lists every place the clients rta knows keep their MCP
// servers declare an rta server, for this home directory and this working
// directory, and the files that could not be read.
func Registrations(home, wd string) (found []Registration, unread []Unread) {
	for _, f := range agentFiles(home, wd) {
		in, ok := registrationsIn(f)
		if !ok {
			unread = append(unread, Unread{Label: f.label, File: f.path})
		}
		found = append(found, in...)
	}
	return found, unread
}

// CodexRegistered reports whether Codex, whose directory is codexHome, starts
// an rta server: what the hooks ask before they point an agent at rta's tools.
// A file that is not there, or cannot be read, starts none.
func CodexRegistered(codexHome string) bool {
	found, _ := registrationsIn(agentFile{label: codexLabel, path: filepath.Join(codexHome, "config.toml")})
	return len(found) > 0
}

// registrationsIn is the declarations one client file holds that start rta,
// and false for a file that is there and could not be read.
func registrationsIn(f agentFile) ([]Registration, bool) {
	data, err := pathin.ReadFile(f.path, maxAgentConfigBytes)
	if err != nil {
		return nil, os.IsNotExist(err)
	}
	doc, ok := configTree(f.path, data)
	if !ok {
		return nil, false
	}
	var servers []serverDecl
	collectServers(doc, &servers)
	var found []Registration
	for _, s := range servers {
		if s.command != "" && launchesRta(s) {
			found = append(found, Registration{Label: f.label, File: f.path,
				Name: s.name, Command: s.command, Args: s.args})
		}
	}
	return found, true
}

// configTree reads one client file into the tree collectServers walks:
// TOML for Codex, JSON for the rest, and JSON with comments and trailing
// commas when plain JSON will not parse — VS Code's mcp.json
// is the one an operator edits by hand and annotates.
func configTree(path string, data []byte) (any, bool) {
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		doc, err := tomlTree(string(data))
		return doc, err == nil
	}
	var doc any
	if json.Unmarshal(data, &doc) == nil {
		return doc, true
	}
	if json.Unmarshal(stripJSONC(data), &doc) == nil {
		return doc, true
	}
	return nil, false
}

// Claude Code's registrations are read apart from the walk above, by its own
// file's shape, because Claude Code scopes them and the walk does not: it
// keeps three places, the project's .mcp.json (shared, committed), and in
// ~/.claude.json a user-wide `mcpServers` and a per-project entry under
// `projects` (the default of `claude mcp add`, which is "this directory
// only"). A walk that finds a declaration wherever it sits would find rta
// registered for another directory, and the session in this one has no rta.

// ClaudeScope is where Claude Code keeps one registration, named as its own
// `--scope` flag names it.
type ClaudeScope string

const (
	ScopeLocal   ClaudeScope = "local"
	ScopeUser    ClaudeScope = "user"
	ScopeProject ClaudeScope = "project"
)

// ClaudeRegistration is one place Claude Code was told about rta: the scope it
// sits in and the entry itself, whole, so that a second install can tell the
// registration it would make from the one that is there.
type ClaudeRegistration struct {
	Scope   ClaudeScope
	Name    string
	Command string
	Args    []string
	// Env is the names of the variables the entry sets, and never their
	// values: rta registers none, so any that are there are the operator's,
	// and a value is as likely to be a credential as a data directory.
	Env []string
}

// As is the agent name the entry starts the server as, as Registration's is.
func (r ClaudeRegistration) As() string { return asIn(r.Args) }

// Managed says whether the entry is the one `rta mcp install` makes and may
// therefore replace or take out: registered under the name rta gives it, and
// starting rta's server. An entry that launches rta under another name is the
// operator's own and is only ever reported, and so is a server that is not
// rta's at all in the name rta would have used: it is theirs, and taking it out
// to put rta there would delete what rta did not write. The client refuses the
// add, as it always did, and the answer says which line takes it out.
func (r ClaudeRegistration) Managed() bool { return r.Name == "rta" && ServesMCP(r.Args) }

// ClaudeRegistrations reads where Claude Code starts rta from, for the
// working directory dir, with jsonDir the directory .claude.json is in
// (ClaudeJSONDir).
//
// The directory entry is looked up under the path as given and, when that
// differs, under the same path with its links resolved: Claude Code keys a
// directory by the path it was started in, and a shell's $PWD that goes
// through a link (/tmp on macOS) is a different string for the same place.
func ClaudeRegistrations(jsonDir, dir string) []ClaudeRegistration {
	var out []ClaudeRegistration
	add := func(scope ClaudeScope, servers any) {
		if r, ok := claudeEntry(servers); ok {
			r.Scope = scope
			out = append(out, r)
		}
	}
	if body, err := atomicfile.ReadFile(filepath.Join(dir, ".mcp.json")); err == nil {
		var doc struct {
			Servers any `json:"mcpServers"`
		}
		if json.Unmarshal(body, &doc) == nil {
			add(ScopeProject, doc.Servers)
		}
	}
	body, err := atomicfile.ReadFile(filepath.Join(jsonDir, ".claude.json"))
	if err != nil {
		return out
	}
	var doc struct {
		Servers  any `json:"mcpServers"`
		Projects map[string]struct {
			Servers any `json:"mcpServers"`
		} `json:"projects"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return out
	}
	add(ScopeUser, doc.Servers)
	keys := []string{dir}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved != dir {
		keys = append(keys, resolved)
	}
	for _, key := range keys {
		if p, ok := doc.Projects[key]; ok {
			add(ScopeLocal, p.Servers)
			break
		}
	}
	return out
}

// claudeEntry finds the declaration in a `mcpServers` object that launches
// rta: the one named "rta" when there is one, else the first by name. By name,
// not by map order: two declarations that both launch rta used to be told
// apart by whichever the iteration reached first, and a report that changes
// between two runs on one file is not one to act on.
func claudeEntry(servers any) (ClaudeRegistration, bool) {
	m, ok := servers.(map[string]any)
	if !ok {
		return ClaudeRegistration{}, false
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	var other *ClaudeRegistration
	for _, name := range names {
		entry, ok := m[name].(map[string]any)
		if !ok {
			continue
		}
		cmd, _ := entry["command"].(string)
		raw, _ := entry["args"].([]any)
		args := stringsOf(raw)
		if name != "rta" && !strings.HasSuffix(cmd, "/rta") && cmd != "rta" && !ServesMCP(args) {
			continue
		}
		found := ClaudeRegistration{Name: name, Command: cmd, Args: args, Env: envNames(entry["env"])}
		if name == "rta" {
			return found, true
		}
		if other == nil {
			other = &found
		}
	}
	if other != nil {
		return *other, true
	}
	return ClaudeRegistration{}, false
}

func stringsOf(raw []any) []string {
	out := make([]string, 0, len(raw))
	for _, a := range raw {
		if s, ok := a.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// envNames is the sorted names of the variables an entry's env object sets.
func envNames(raw any) []string {
	set, _ := raw.(map[string]any)
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
