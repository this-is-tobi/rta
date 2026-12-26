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
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
	// HomeBase is the XDG variable that moves what HomeDir is in, for a client that
	// follows it: XDG_CONFIG_HOME for one in .config. HomeEnv, which says where the
	// directory itself is, goes before it.
	HomeBase string
	// DataDir and DataBase are HomeDir and HomeBase for what the client writes as it
	// runs, when it keeps that apart from its configuration; "" when it does not.
	DataDir, DataBase string
	// Signs are directories under HomeDir that only this client makes, for a
	// HomeDir another client keeps too: ~/.gemini is Gemini CLI's as much as
	// Antigravity's. When there are any, one of them present says the client is
	// here, and HomeDir alone does not.
	Signs []string
	// Configs are the files that say what the client starts and what its agent
	// may run, the user's before a project's and otherwise in the order the client
	// layers them: where two of them say something else of one thing, the later one is
	// what it goes by. Its own command writes in the first of the user's that is there
	// (MCP.Add).
	Configs []Config
	// Over is what the client goes by over every one of Configs and rta does not read,
	// for a page that grades what is in those to say so; the zero value for a client
	// that has none, or that nobody has looked at for one.
	Over Over
	// Settings are the places in those of Configs that have the client's own settings
	// where a credential can stand beside its servers, for whoever looks for one in a
	// file; none for a client whose page on them nobody has read for it.
	Settings []Setting
	// Reads are the places of a project that the client takes instructions from without
	// being told to, so that the text of a file there goes to the model: the files of its
	// instructions, and the directories it has commands, agents, skills, rules, prompts
	// and workflows from. A path that ends in / is a directory, and everything under it is
	// read. None for a client that nobody has looked them up for, which is not to say that
	// it reads none.
	//
	// Each is a place in any directory of a project, and not in its first one alone: most
	// clients read those of the directory they are started in and of the ones above it,
	// and of another as soon as the agent opens a file there.
	//
	// None of Configs, which the client goes by and sends to no model, and none that a
	// setting has to name before it is read.
	//
	// The files of a skill are the exception to unasked: the client has the names of its
	// skills, and reads one when it is called for (OnCall).
	Reads []string
	// ReadsAbove are the ones of Reads that the client reads in the directories above the
	// repository as well, up to the home directory or to the root of the machine; none for a
	// client that stops at the first directory of the repository. One whose documentation
	// says that it reads above and not where it stops has them here.
	ReadsAbove []string
	// SignIn are the files that hold what the client is signed in with, to its own service, to
	// a server and to another provider, and the directories that hold nothing else (a path
	// that ends in /). As its documentation or its source has them, where there is no
	// keychain or it asks none; none for a client that has them in the keychain and nowhere
	// else, or that nobody has found one of.
	//
	// None of Configs, which can have a credential in them because a person wrote it there:
	// Settings are for finding that one.
	//
	// A * in the last name of one stands for any letters, for a client that has a part of the
	// name from how it was built (SignIns).
	SignIn []Config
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
	// Env is the variable that names the file, for one that is wherever a person says,
	// in place of a Path. What it holds is read from where the client is run, and from
	// where it keeps what it writes for one that is InData.
	Env string
	// Above says of a project's file that the client reads the one in each directory
	// above the one it is run in as well, the nearest last.
	Above bool
	// Deny says the file holds the rules of what the agent may run, which is
	// where a person denies it rta's own commands.
	Deny bool
	// NoServers says the client takes no MCP server from the file: what looks like one
	// there is started by nobody.
	NoServers bool
	// Settings says that the file has the client's own settings (Client.Settings).
	Settings bool
	// Database says that the file is one of SQLite's, which has what was last written to it
	// in another beside it (DatabaseLog) until it takes that over, a token that was just
	// renewed among it.
	Database bool
}

// DatabaseLog is what the name of the file beside a Database ends in, after the whole of the
// database's own.
const DatabaseLog = "-wal"

// inMemory is what a variable holds in place of the name of a Database for one that is kept in
// no file.
const inMemory = ":memory:"

// Over is configuration that goes over every file of a client's Configs: what a variable
// holds, and what an administrator sets for the whole machine.
type Over struct {
	// Env is the variable that holds it, and not the name of a file.
	Env string
	// Dir is the administrator's directory, and MacDir where macOS has it.
	Dir, MacDir string
	// MacProfile is the file that a profile installed on a Mac leaves among its managed
	// preferences, for one account or for all of them.
	MacProfile string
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
	// InData is where the client keeps what it writes as it runs (Client.DataIn).
	InData
	// UnderHome is the home directory, whatever moves the client's own.
	UnderHome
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
var clients = []*Client{&claude, &vscode, &copilot, &codex, &gemini, &antigravity, &opencode, &cursor, &grok}

// Clients is every client rta knows, in the order pages list them. They are
// the package's own: read, never written.
func Clients() []*Client { return clients }

// OnCall reports whether read, one of a client's Reads, is a directory of skills.
func OnCall(read string) bool {
	return strings.HasSuffix(read, "/skills/") || strings.HasSuffix(read, "/skill/")
}

// Launch is the command that has the client read the environment it is run in, for
// whoever hands it a variable (MCP.Restart).
func (c *Client) Launch() string {
	if c.MCP == nil {
		return c.Bin
	}
	return strings.Join(append([]string{c.Bin}, c.MCP.Restart...), " ")
}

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
	// User is the name of the account, and Root what a path of the whole machine is
	// under: "" on every machine but a test's.
	User, Root string

	// opens is that a variable's path is where the system opens it, and not where it
	// is once cleaned (Env.cleaned).
	opens bool
}

// HostEnv is this machine.
func HostEnv() Env {
	home, _ := os.UserHomeDir()
	return Env{Home: home, Getenv: os.Getenv, LookPath: exec.LookPath}
}

// Shown is file as a person reads it: from ~ when it is under the home.
func (env Env) Shown(file string) string {
	rel, err := filepath.Rel(env.Home, file)
	switch {
	case !filepath.IsAbs(env.Home) || err != nil || !filepath.IsLocal(rel):
		return file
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
	return env.under(dir)
}

// movedTo is where the client's variables put its directory; "" when none is set.
func (c *Client) movedTo(env Env) string {
	if moved := env.path(c.HomeEnv); moved != "" {
		return moved
	}
	return env.in(c.HomeBase, c.HomeDir)
}

// DataIn is where the client keeps what it writes as it runs, for one that keeps it
// apart from its configuration; "" for one that does not.
func (c *Client) DataIn(env Env) string {
	if moved := env.in(c.DataBase, c.DataDir); moved != "" {
		return moved
	}
	return env.under(c.DataDir)
}

// under is dir under the home directory; "" when there is neither.
func (env Env) under(dir string) string {
	if env.Home == "" || dir == "" {
		return ""
	}
	return filepath.Join(env.Home, dir)
}

// in is the last part of dir under what the variable base names, "" when it is not set.
func (env Env) in(base, dir string) string {
	if moved := env.path(base); moved != "" {
		return filepath.Join(moved, filepath.Base(dir))
	}
	return ""
}

// path is what the variable name holds, read from where rta runs as a client reads it
// from where it runs; "" when it is not set.
func (env Env) path(name string) string { return env.cleaned(env.said(name)) }

// said is path as the variable has it.
func (env Env) said(name string) string {
	if name == "" || env.Getenv == nil {
		return ""
	}
	set := env.Getenv(name)
	if set == "" {
		return ""
	}
	if !filepath.IsAbs(set) {
		here, err := os.Getwd()
		if err != nil {
			return ""
		}
		set = here + "/" + set
	}
	return set
}

// cleaned is the path p of a variable, without the `..` that is in it; "" for none.
//
// The two ways of that differ after a link: with ~/now a link to ~/disk/now, the
// system opens ~/now/../codex at ~/disk/codex, and one that cleans the path first at
// ~/codex. Which of them a client does is its own matter, so SignIns has both.
func (env Env) cleaned(p string) string {
	if p == "" {
		return ""
	}
	up := strings.LastIndex(p+"/", "/../")
	if !env.opens || up < 0 {
		return filepath.Clean(p)
	}
	up += len("/..")
	at, err := filepath.EvalSymlinks(p[:up])
	if err != nil {
		return filepath.Clean(p)
	}
	return filepath.Join(at, p[up:])
}

// PathIn is where f is for a client run in the directory dir; "" for a file of
// the user's when there is no home directory for it to be under, and for one a
// variable names when that is not set.
func (c *Client) PathIn(env Env, dir string, f Config) string {
	switch {
	case f.Env != "" && f.Place == InData:
		return env.cleaned(c.named(env, f.Env))
	case f.Env != "":
		return env.path(f.Env)
	}
	under := c.HomeIn(env)
	switch {
	case f.Place == InProject:
		under = dir
	case f.Place == InData:
		under = c.DataIn(env)
	case f.Place == UnderHome, f.Place == BesideHome && c.movedTo(env) == "":
		under = env.Home
	}
	if under == "" {
		return ""
	}
	return filepath.Join(under, f.Path)
}

// named is the file that the variable name says, as it is written there, from where the client
// keeps what it writes; "" when it is not set, and for one that says no file.
func (c *Client) named(env Env, name string) string {
	if env.Getenv == nil {
		return ""
	}
	set := env.Getenv(name)
	switch {
	case set == "" || set == inMemory:
		return ""
	case filepath.IsAbs(set):
		return set
	}
	data := c.DataIn(env)
	if data == "" {
		return ""
	}
	return data + "/" + set
}

// SignIns are the files and the directories that the clients keep what they signed in with
// in (Client.SignIn): where the variables of env put them, and where they are without, since
// a client whose directory is moved leaves the one it had. A variable that goes back up
// after a link puts them in two places (Env.cleaned).
//
// Under a home directory of ~ they are as a person writes them. One whose last name has a *
// in it is every file of that directory that is called so, there now or later (Several);
// whether a path is one of them, or in one, is for Within to say.
func SignIns(env Env) []string {
	var files []string
	add := func(at string) {
		if !slices.Contains(files, at) {
			files = append(files, at)
		}
	}
	opened := env
	opened.opens = true
	for _, c := range clients {
		for _, f := range c.SignIn {
			for _, env := range []Env{env, opened, {Home: env.Home}} {
				at := c.PathIn(env, "", f)
				// A variable that says a directory is a mistake and no database: the client does
				// not start with it, and what is kept from a plugin would be all of that
				// directory, the home of the person as well as another.
				if at == "" || f.Env != "" && isDir(at) {
					continue
				}
				add(at)
				if f.Database {
					add(at + DatabaseLog)
				}
			}
		}
	}
	return files
}

// GoingBackUp is what the variables of env say of where the clients sign in, as it is written,
// for one with a `..` in it: what is before that is on the way to one of SignIns, and the path
// of none has it.
func GoingBackUp(env Env) []string {
	env.opens = true
	var out []string
	for _, c := range clients {
		said := []string{env.said(c.HomeEnv), env.said(c.HomeBase), env.said(c.DataBase)}
		for _, f := range c.SignIn {
			said = append(said, c.named(env, f.Env))
		}
		for _, p := range said {
			if strings.Contains(p+"/", "/../") && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// Several reports whether file, one of SignIns, is every file of its directory that is called
// so. What is in the names of the directories above it is what they are called, a * as well.
func Several(file string) bool { return strings.Contains(filepath.Base(file), "*") }

// Within reports whether at is file, one of SignIns, or is in it.
func Within(file, at string) bool {
	if at == file {
		return true
	}
	if !Several(file) {
		return strings.HasPrefix(at, strings.TrimSuffix(file, "/")+"/")
	}
	name, in := strings.CutPrefix(at, strings.TrimSuffix(filepath.Dir(file), "/")+"/")
	name, _, _ = strings.Cut(name, "/")
	letterForLetter := strings.NewReplacer(`\`, `\\`, "[", `\[`, "?", `\?`)
	called, _ := path.Match(letterForLetter.Replace(filepath.Base(file)), name)
	return in && called
}

// File is one of a client's files where it is for one directory.
type File struct {
	Config
	At string
}

// FilesIn are the files of c for a session in dir, in the order of Configs, and with
// those of Above in every directory from the root down to dir: all of one directory's
// before the next, as a client that looks for two names in each reads them. One that is
// there twice, dir being the client's own directory, is there as the user's.
func (c *Client) FilesIn(env Env, dir string) []File {
	var files []File
	add := func(f Config, dir string) {
		at := c.PathIn(env, dir, f)
		if at != "" && !slices.ContainsFunc(files, func(had File) bool { return had.At == at }) {
			files = append(files, File{f, at})
		}
	}
	for i := 0; i < len(c.Configs); i++ {
		if !c.Configs[i].Above {
			add(c.Configs[i], dir)
			continue
		}
		first := i
		for i+1 < len(c.Configs) && c.Configs[i+1].Above && path.Dir(c.Configs[i+1].Path) == path.Dir(c.Configs[first].Path) {
			i++
		}
		for _, d := range downTo(dir) {
			for _, f := range c.Configs[first : i+1] {
				add(f, d)
			}
		}
	}
	return files
}

// UnreadIn is what c goes by on env's machine that is no file of FilesIn: the variable
// that holds a configuration, "" when it is not set, and where an administrator has put
// one. A directory with nothing in it says nothing, and one that cannot be looked in may.
func (c *Client) UnreadIn(env Env) (variable string, files []string) {
	if c.Over.Env != "" && env.Getenv != nil && env.Getenv(c.Over.Env) != "" {
		variable = c.Over.Env
	}
	dir := c.Over.Dir
	if runtime.GOOS == "darwin" {
		dir = c.Over.MacDir
	}
	if dir != "" {
		dir = filepath.Join(env.Root, dir)
		if entries, err := os.ReadDir(dir); len(entries) > 0 || err != nil && !os.IsNotExist(err) {
			files = append(files, dir)
		}
	}
	if runtime.GOOS != "darwin" || c.Over.MacProfile == "" {
		return variable, files
	}
	// The account's own goes before the one for all, which is not looked at then.
	for _, whose := range []string{env.User, ""} {
		profile := filepath.Join(env.Root, "/Library/Managed Preferences", whose, c.Over.MacProfile)
		if _, err := os.Stat(profile); err == nil {
			return variable, append(files, profile)
		}
	}
	return variable, files
}

// downTo are the directories from the root down to dir, none for "".
func downTo(dir string) []string {
	if dir == "" {
		return nil
	}
	dirs := []string{dir}
	for up := filepath.Dir(dir); up != dir; dir, up = up, filepath.Dir(up) {
		dirs = append(dirs, up)
	}
	slices.Reverse(dirs)
	return dirs
}

// OnPath says whether the client's command is on PATH.
func (c *Client) OnPath(env Env) bool {
	if c.Bin == "" || env.LookPath == nil {
		return false
	}
	_, err := env.LookPath(c.Bin)
	return err == nil
}

// Found says whether the client is on this machine: its command on PATH, or the
// directory of what it writes present, or its own, or one of its Signs in that when it
// has any.
func (c *Client) Found(env Env) bool {
	if c.OnPath(env) || isDir(c.DataIn(env)) {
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

func isDir(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}
