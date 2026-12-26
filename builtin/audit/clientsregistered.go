package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/jsonc"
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
	// Client is the name of the client whose configuration it is in
	// (aicli.Client.Name).
	Client string
	// Label names the client and, for a file under the working directory,
	// says so: "Cursor", "Cursor (this project)".
	Label string
	// Project is one in a file under the working directory, and not the user's
	// own.
	Project bool
	// File is the configuration it was found in.
	File string
	// Name is the key it is declared under, which is not always "rta".
	Name    string
	Command string
	Args    []string
	// Off is one the client keeps and does not start.
	Off bool
}

// As is the agent name the declaration starts the server as, or "" for one
// that names none — a server that records its calls under no name, and that
// no grant can be issued to.
func (r Registration) As() string { return ServedAs(r.Args) }

// ServedAs is the agent name a server of rta's is started as with args, "" for none.
func ServedAs(args []string) string {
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
	Client, Label, File string
}

// Registrations lists every place the clients rta knows keep their MCP
// servers declare an rta server, for this home directory and this working
// directory, and the files that could not be read.
//
// A Codex project's are those Codex loads, from every layer down to wd and
// for a trusted project alone, rather than the file the audit grades in wd:
// one in a project Codex ignores registers nothing, and `rta doctor` said it
// did.
func Registrations(home, wd string) (found []Registration, unread []Unread) {
	for _, f := range agentFiles(home, wd) {
		if f.client.Name == "codex" && f.project {
			continue
		}
		in, ok := registrationsIn(f)
		if !ok {
			unread = append(unread, Unread{Client: f.client.Name, Label: f.label, File: f.path})
		}
		found = append(found, in...)
	}
	return append(found, CodexProjectRegistrations(machine(home), wd)...), unread
}

// fileOf is the file the entry of the client named name lists as path, for a
// session in dir: this file reads two clients' by their own rules, and each is
// where its entry says.
func fileOf(name, path string, env aicli.Env, dir string) agentFile {
	c, _ := aicli.Find(name)
	i := slices.IndexFunc(c.Configs, func(f aicli.Config) bool { return f.Path == path })
	return clientFile(c, aicli.File{Config: c.Configs[i], At: c.PathIn(env, dir, c.Configs[i])})
}

// CodexRegistrations are the rta servers Codex starts on env's machine: what the
// hooks ask before they point an agent at rta's tools. A file that is not
// there, or cannot be read, starts none.
func CodexRegistrations(env aicli.Env) []Registration {
	found, _ := registrationsIn(fileOf("codex", "config.toml", env, ""))
	return found
}

// CodexProjectRegistrations are the rta servers a project's own config has
// Codex start in cwd, on env's machine: those of the .codex/config.toml in
// every directory from the project's root down to cwd.
// Codex reads them only for a project the user's config.toml trusts, and
// ignores all of them otherwise.
func CodexProjectRegistrations(env aicli.Env, cwd string) []Registration {
	if cwd == "" {
		return nil
	}
	user := tomlFile(fileOf("codex", "config.toml", env, "").path)
	if !codexTrusts(user, cwd) {
		return nil
	}
	var found []Registration
	for _, dir := range dirsDown(codexProjectRoot(user, cwd), cwd) {
		in, _ := registrationsIn(fileOf("codex", ".codex/config.toml", env, dir))
		found = append(found, in...)
	}
	return found
}

// tomlFile is the tree of a TOML file, nil when it is not there or not read.
func tomlFile(path string) map[string]any {
	data, err := readAnew.read(path, maxAgentConfigBytes)
	if err != nil {
		return nil
	}
	doc, err := tomlTree(string(data))
	if err != nil {
		return nil
	}
	return doc
}

// codexTrusts reports whether Codex, configured by user, trusts the project
// it runs in at cwd, read as Codex reads projects.<path>.trust_level: the
// entry for cwd first, which decides even with no trust level in it, then
// the entry for the repository cwd is in, each key spelled with its links
// resolved first and as given second.
func codexTrusts(user map[string]any, cwd string) bool {
	projects, _ := user["projects"].(map[string]any)
	for _, dir := range []string{cwd, repositoryForTrust(cwd)} {
		if dir == "" {
			continue
		}
		for _, key := range readAnew.spellings(dir) {
			if entry, ok := projects[key].(map[string]any); ok {
				level, _ := entry["trust_level"].(string)
				return level == "trusted"
			}
		}
	}
	return false
}

// repositoryForTrust is the repository Codex checks a project's trust
// against: the nearest directory at or above cwd holding a .git, and for a
// linked worktree the checkout it belongs to, which is where trust is
// recorded once for all its worktrees; "" outside a repository, or for a
// .git file that does not name a worktree that names it back.
//
// .git, and never project_root_markers: Codex's trust lookup reads that
// marker alone, whatever the markers its config layers start from.
func repositoryForTrust(cwd string) string {
	dir := readAnew.dirHolding(cwd, ".git")
	if dir == "" {
		return ""
	}
	dot := filepath.Join(dir, ".git")
	if info, err := readAnew.stat(dot); err == nil && info.IsDir() {
		return dir
	}
	if common := readAnew.worktreeOf(dot); filepath.Base(common) == ".git" {
		return filepath.Dir(common)
	}
	return ""
}

// dirHolding is the nearest directory at or above dir that has something of one of names
// in it; "" when there is none.
func (l *linkReads) dirHolding(dir string, names ...string) string {
	for {
		for _, name := range names {
			if _, err := l.stat(filepath.Join(dir, name)); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// kinDirs are what a program for version control keeps its own things in, in the first
// directory of what it has: git, Mercurial, Jujutsu and Sapling.
var kinDirs = []string{".git", ".hg", ".jj", ".sl"}

// repositoryOf is the first directory of the repository that path is in, the nearest one; ""
// for none. What marks it is not gone through, since it can be a link: lstat is os.Lstat.
func repositoryOf(lstat func(string) (fs.FileInfo, error), path string) string {
	return markedBy(lstat, path, kinDirs)
}

// markedBy is the nearest directory at or above path with one of names in it, "" for none.
func markedBy(lstat func(string) (fs.FileInfo, error), path string, names []string) string {
	for {
		for _, name := range names {
			if namesHosts(path) {
				break
			}
			// git alone has a file in the place of the directory.
			if info, err := lstat(filepath.Join(path, name)); err == nil && (info.IsDir() || name == kinDirs[0]) {
				return path
			}
		}
		up := filepath.Dir(path)
		if up == path {
			return ""
		}
		path = up
	}
}

// worktreeOf is the directory git keeps the repository in that the linked worktree with the
// .git file dot is one of, "" for a file of anything else: it names
// `<repository>/worktrees/<name>`, and that directory's own gitdir file names dot back.
// Without the second half, any directory could claim a trusted repository's worktree with a
// line of text, which is why Codex checks it too.
func (l *linkReads) worktreeOf(dot string) string {
	gitdir := l.gitDirNamed(dot)
	if filepath.Base(filepath.Dir(gitdir)) != "worktrees" {
		return ""
	}
	back, err := l.read(filepath.Join(gitdir, "gitdir"), 4096)
	if err != nil || !l.sameFile(strings.TrimSpace(string(back)), dot) {
		return ""
	}
	return filepath.Dir(filepath.Dir(gitdir))
}

// gitDirNamed is the directory that the .git file dot says git keeps this checkout's own
// things in, as a linked worktree and a submodule have one: `gitdir: <directory>`. "" when
// it says none.
func (l *linkReads) gitDirNamed(dot string) string {
	data, err := l.read(dot, 4096)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(data), "\n")
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir: ")
	if !ok {
		return ""
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(filepath.Dir(dot), gitdir)
	}
	if gitdir = filepath.Clean(gitdir); l.asksAHost(gitdir) != nil {
		return ""
	}
	return gitdir
}

// sameFile reports whether a and b name one file, however each is spelled.
func (l *linkReads) sameFile(a, b string) bool {
	ia, err := l.stat(a)
	if err != nil {
		return false
	}
	ib, err := l.stat(b)
	return err == nil && os.SameFile(ia, ib)
}

// spellings are the keys a directory may be recorded under: with its links
// resolved, as Codex writes the path it trusts, and as given.
func (l *linkReads) spellings(dir string) []string {
	if real, err := l.resolved(dir); err == nil && real != dir {
		return []string{real, dir}
	}
	return []string{dir}
}

// codexProjectRoot is where Codex's project layers start for cwd: the
// nearest directory at or above it holding one of the user config's
// project_root_markers, .git when it names none, and cwd itself when it sets
// an empty list or no directory holds one.
func codexProjectRoot(user map[string]any, cwd string) string {
	markers := []string{".git"}
	if set, ok := user["project_root_markers"].([]any); ok {
		markers = nil
		for _, m := range set {
			if name, ok := m.(string); ok && name != "" {
				markers = append(markers, name)
			}
		}
	}
	if len(markers) == 0 {
		return cwd
	}
	if root := readAnew.dirHolding(cwd, markers...); root != "" {
		return root
	}
	return cwd
}

// dirsDown are the directories from root down to dir, which is at or under
// root.
func dirsDown(root, dir string) []string {
	var up []string
	for {
		up = append(up, dir)
		parent := filepath.Dir(dir)
		if dir == root || parent == dir {
			break
		}
		dir = parent
	}
	slices.Reverse(up)
	return up
}

// serversIn is the servers one client file declares, and false for a file that is
// there and could not be read.
func serversIn(f agentFile) ([]serverDecl, bool) {
	data, err := readAnew.read(f.path, maxAgentConfigBytes)
	if err != nil {
		return nil, os.IsNotExist(err)
	}
	doc, ok := configTree(f, data)
	if !ok {
		return nil, false
	}
	var servers []serverDecl
	collectServers(doc, f.client.MCP.Form, &servers)
	return servers, true
}

// registrationsIn is the declarations one client file holds that start rta,
// and false for a file that is there and could not be read.
func registrationsIn(f agentFile) ([]Registration, bool) {
	servers, ok := serversIn(f)
	if !ok {
		return nil, false
	}
	var found []Registration
	for _, s := range servers {
		if s.command != "" && launchesRta(s) {
			found = append(found, Registration{Client: f.client.Name, Label: f.label, Project: f.project, File: f.path,
				Name: s.name, Command: s.command, Args: s.args, Off: s.off})
		}
	}
	return found, true
}

// configTree reads one client file into the tree collectServers walks:
// TOML for Codex, JSON for the rest, and JSON with comments and trailing
// commas when plain JSON will not parse — VS Code's mcp.json
// is the one an operator edits by hand and annotates.
//
// An editor may put a byte order mark before the first character, which neither parser
// takes. An empty file declares nothing.
//
// OpenCode puts the values of variables and of files into the text before it reads that as
// JSON, so what a file of its own declares is told from what it is then.
func configTree(f agentFile, data []byte) (any, bool) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, true
	}
	if strings.EqualFold(filepath.Ext(f.path), ".toml") {
		doc, err := tomlTree(string(data))
		return doc, err == nil
	}
	if f.client.Name == "opencode" && openCodePut.Match(data) {
		read, _ := f.putIn(data, newPutFiles())
		return jsonTree(read.written)
	}
	if doc, ok := jsonTree(data); ok {
		return doc, true
	}
	return jsonTree(jsonc.Strip(data))
}

// jsonTree is what data holds as JSON. A number larger than a float has room for is one the
// clients read, as infinity, and it stands for nothing here: a file with one in it says all
// the rest of what it says.
func jsonTree(data []byte) (any, bool) {
	var doc any
	err := json.Unmarshal(data, &doc)
	var tooLarge *json.UnmarshalTypeError
	return doc, err == nil || errors.As(err, &tooLarge)
}

// Claude Code's registrations are read apart from the walk above, by its own
// file's shape, because Claude Code scopes them and the walk does not: it
// keeps three places, the project's .mcp.json (shared, committed), and in
// ~/.claude.json a user-wide `mcpServers` and a per-project entry under
// `projects` (the default of `claude mcp add`, which is "this directory
// only"). A walk that finds a declaration wherever it sits would find rta
// registered for another directory, and the session in this one has no rta.

// RegistrationsByScope are the rta servers c starts on env's machine for a
// session in dir, by the scope each sits in, for a client whose entry has
// scopes (aicli.MCP.ByScope).
func RegistrationsByScope(c *aicli.Client, env aicli.Env, dir string) []ScopedRegistration {
	if c.Name == "claude" {
		return ClaudeRegistrations(env, dir)
	}
	return nil
}

// ScopedRegistration is one place Claude Code was told about rta: the scope it
// sits in and what it starts. What else the entry sets is DeclaredAs' to read, for
// whoever would put another in its place.
type ScopedRegistration struct {
	Scope   aicli.Scope
	Name    string
	Command string
	Args    []string
}

// As is the agent name the entry starts the server as, as Registration's is.
func (r ScopedRegistration) As() string { return ServedAs(r.Args) }

// ClaudeRegistrations reads where Claude Code starts rta from on env's machine,
// for the working directory dir.
//
// The directory entry is looked up under the path as given and, when that
// differs, under the same path with its links resolved: Claude Code keys a
// directory by the path it was started in, and a shell's $PWD that goes
// through a link (/tmp on macOS) is a different string for the same place.
func ClaudeRegistrations(env aicli.Env, dir string) []ScopedRegistration {
	var out []ScopedRegistration
	add := func(scope aicli.Scope, servers any) {
		if r, ok := claudeEntry(servers); ok {
			r.Scope = scope
			out = append(out, r)
		}
	}
	if body, err := readAnew.read(fileOf("claude", ".mcp.json", env, dir).path, maxAgentConfigBytes); err == nil {
		var doc struct {
			Servers any `json:"mcpServers"`
		}
		if json.Unmarshal(body, &doc) == nil {
			add(aicli.ScopeProject, doc.Servers)
		}
	}
	body, err := readAnew.read(fileOf("claude", ".claude.json", env, dir).path, maxAgentConfigBytes)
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
	add(aicli.ScopeUser, doc.Servers)
	keys := []string{dir}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved != dir {
		keys = append(keys, resolved)
	}
	for _, key := range keys {
		if p, ok := doc.Projects[key]; ok {
			add(aicli.ScopeLocal, p.Servers)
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
func claudeEntry(servers any) (ScopedRegistration, bool) {
	m, ok := servers.(map[string]any)
	if !ok {
		return ScopedRegistration{}, false
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	var other *ScopedRegistration
	for _, name := range names {
		entry, ok := m[name].(map[string]any)
		if !ok {
			continue
		}
		cmd, _ := entry["command"].(string)
		raw, _ := entry["args"].([]any)
		args := stringsOf(raw)
		if !launchesRta(handedOver(serverDecl{name: name, command: cmd, args: args})) {
			continue
		}
		found := ScopedRegistration{Name: name, Command: cmd, Args: args}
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
	return ScopedRegistration{}, false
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

// handedNames names the variables rta sets for a server it starts, by the entry for
// one that only the store names.
func handedNames(d serverDecl) []string {
	names := make([]string, len(d.entries))
	for i, e := range d.entries {
		switch names[i] = named(e.Variable); {
		case e.Variable != "":
		case handover.IsValue(e.Key):
			names[i] = "a variable"
		default:
			names[i] = "the variable of " + e.Key
		}
	}
	return names
}
