package hook

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/shellquote"
)

// Install is how rta puts its hooks into one CLI: the files it writes, and
// what a person is told before and after.
//
// **Only files of rta's own.** A CLI's settings file is the person's: it holds
// their permissions and their own hooks, and the CLI rewrites it. A hook
// merged into it is one a later edit, theirs or the CLI's, can lose or
// duplicate, and one rta could not take out again without editing a file it
// did not write. So each CLI gets files of rta's beside the person's — a
// plugin directory, a drop-in — which the CLI combines with theirs, and rta
// changes or removes one only while it is byte for byte what rta wrote there
// (Record). A CLI that reads its hooks from one file of the person's gets
// that file only where there is none (Shared).
type Install struct {
	// Kind is what the files are to the CLI, as status names them: "plugin",
	// "drop-in", "hooks file".
	Kind string
	// Writes follows the files' path in the plan: what they are, and what is
	// left untouched.
	Writes string
	// Never is what the hooks never do to a call; Takes, when they take effect.
	Never, Takes string
	// NeverRules is Never when a rule is on and the hooks before a call and on
	// its result are waited for; Waits says that wait, which is the rule's
	// cost, so the person deciding sees it under its own name.
	NeverRules, Waits string
	// Needs is the oldest release of the CLI known to read these files, when
	// not every release does. An older one ignores them without a word: the
	// install succeeds and nothing ever reports, so the plan says it where the
	// person decides, and the answer to every install says it again, since an
	// install run with --yes shows no plan, and one run again because nothing
	// reported finds the files already there.
	Needs string
	// Unheard is what to look at when the CLI ran and these hooks did not
	// report it.
	Unheard Unheard
	// Render is the files for p, by path under the CLI's home, in the order they
	// are written. The paths do not depend on p. For a Shared CLI it is one
	// file, the CLI's hooks file.
	Render func(c CLI, p Params) ([]File, error)
	// Shared is set for a CLI whose hooks file is the person's own.
	Shared *Shared
}

// Params are what the hook commands are written with.
type Params struct {
	// Binary is rta's absolute path, and DataDir the data directory resolved at
	// install: both written into every command, so that a CLI started from
	// another environment than the person's shell — another PATH, another
	// RTA_DATA_DIR — runs this rta and records where it reads.
	Binary, DataDir string
	// PromptTitles keeps a prompt's first line; without it the record keeps
	// only that a prompt was sent.
	PromptTitles bool
	// Rules are the rules' settings, as the install plan names them. With any
	// rule on (Answering), every command carries --rules, and the hooks before
	// a call and on its result are waited for, so that rta's answer reaches
	// the CLI and the next call sees the last result. With every rule off,
	// the files are byte for byte those of an rta that has no rules.
	Rules config.HookRules
}

// Answering says whether the hooks are written for rules that answer. Any
// rule on writes the same files, whichever it is: the hooks read which rules
// are on at each call, so turning another one on is a setting and not a
// rewrite.
func (p Params) Answering() bool { return p.Rules.AnyOn() }

// File is one file rta writes into a CLI's home.
type File struct {
	Path    string // relative to the CLI's home
	Content []byte
}

// check refuses what a hook command cannot carry. The CLIs run a hook with sh,
// and an sh older than POSIX's 2024 edition — dash, the sh of Debian and
// Ubuntu — does not read the $'...' quoting shellquote gives a path holding
// a control character or a byte that is not UTF-8; JSON cannot carry the
// second either. A relative path would be read from the directory the agent
// works in.
func (p Params) check() error {
	for _, v := range []struct{ what, path string }{{"rta's own path", p.Binary}, {"the data directory", p.DataDir}} {
		switch {
		case !filepath.IsAbs(v.path):
			return fmt.Errorf("%s, %q, is not an absolute path", v.what, v.path)
		case strings.HasPrefix(shellquote.Arg(v.path), "$'"):
			return fmt.Errorf("%s, %q, holds a character a hook command cannot carry", v.what, v.path)
		}
	}
	return nil
}

// command is the line a CLI runs for one of its events.
func command(p Params, cli, event string) string {
	cmd := shellquote.Arg(p.Binary) + " hook " + cli + " " + event + " --data " + shellquote.Arg(p.DataDir)
	if !p.PromptTitles {
		cmd += " --no-prompt-titles"
	}
	if p.Answering() {
		cmd += " --rules"
	}
	return cmd
}

// StatusLineCommand is the command a person sets as c's status line: rta's,
// spelled like its hooks, and with --also the command they had there before,
// which rta runs first and prints ahead of its own.
func (c CLI) StatusLineCommand(p Params, also string) string {
	cmd := shellquote.Arg(p.Binary) + " hook " + c.Name + " " + statusLineEvent + " --data " + shellquote.Arg(p.DataDir)
	if also != "" {
		cmd += " --also " + shellquote.Arg(also)
	}
	return cmd
}

// Env is the machine a CLI is looked for on: a home, the environment, and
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
	rel, ok := under(env.Home, path)
	switch {
	case !ok:
		return path
	case rel == ".":
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}

// HomeIn is the CLI's directory: its home variable when that is set, as the CLI
// itself reads it, and its directory under the home otherwise; "" when there is
// neither.
func (c CLI) HomeIn(env Env) string {
	if c.HomeEnv != "" && env.Getenv != nil {
		if v := env.Getenv(c.HomeEnv); v != "" {
			if abs, err := filepath.Abs(v); err == nil {
				return abs
			}
		}
	}
	if env.Home == "" || c.HomeDir == "" {
		return ""
	}
	return filepath.Join(env.Home, c.HomeDir)
}

// Found says whether the CLI is on this machine: its command on PATH, or its
// directory present, or one of its Signs in it when it has any.
func (c CLI) Found(env Env) bool {
	if c.Bin != "" && env.LookPath != nil {
		if _, err := env.LookPath(c.Bin); err == nil {
			return true
		}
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

// RecordFile is the record of what rta wrote into the CLIs' homes, in the data
// directory.
const RecordFile = "hook-files.json"

// maxRecord and maxHookFile bound what is read back: the record of two CLIs'
// files is a few hundred bytes, and a hooks file rta writes is a few
// kilobytes.
const (
	maxRecord   = 1 << 20
	maxHookFile = 1 << 20
)

// Record is what rta wrote into the CLIs' homes: each file by absolute path,
// with the SHA-256 of the bytes written, and each directory it had to make. It
// is how rta tells a file of its own from one somebody edited since, and the
// only thing that lets it change or remove one.
type Record struct {
	Files map[string]string `json:"files"`
	Dirs  []string          `json:"dirs,omitempty"`
}

// LoadRecord reads the record in dataDir: an empty one when there is none. A
// record that does not read is an error, not an empty record: read as empty,
// every file rta wrote would read as somebody's edit, to be kept for good.
func LoadRecord(dataDir string) (Record, error) {
	path := filepath.Join(dataDir, RecordFile)
	data, err := atomicfile.ReadCapped(path, maxRecord)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{Files: map[string]string{}}, nil
	}
	if err != nil {
		return Record{}, err
	}
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return Record{}, fmt.Errorf("%s does not read: %w", path, err)
	}
	if r.Files == nil {
		r.Files = map[string]string{}
	}
	return r, nil
}

// Save writes the record into dataDir, readable by its owner alone: it maps
// where this person's CLIs keep their files.
func (r Record) Save(dataDir string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dataDir, RecordFile), append(data, '\n'), 0o600)
}

func (r *Record) addDir(dir string) {
	if i, found := slices.BinarySearch(r.Dirs, dir); !found {
		r.Dirs = slices.Insert(r.Dirs, i, dir)
	}
}

func (r *Record) dropDir(dir string) {
	if i, found := slices.BinarySearch(r.Dirs, dir); found {
		r.Dirs = slices.Delete(r.Dirs, i, i+1)
	}
}

// FileState is where one of rta's files stands on disk.
type FileState string

const (
	// StateAbsent is no file there.
	StateAbsent FileState = "absent"
	// StateInstalled is the file this rta would write.
	StateInstalled FileState = "installed"
	// StateOutdated is the file rta last wrote there, unedited, and not the one
	// this rta would write: an older rta's, or one written for another binary.
	StateOutdated FileState = "outdated"
	// StateChanged is anything else: a file somebody edited since, one rta never
	// wrote, a link, a directory. rta neither changes nor removes it. A shared
	// hooks file is never changed: one that is not rta's is the person's, in
	// one of the three states below.
	StateChanged FileState = "changed"
	// StateMerged is a hooks file of the person's that runs every command this
	// rta's would: rta's entries, added by hand.
	StateMerged FileState = "merged"
	// StatePartial is a hooks file of the person's holding some of rta's
	// entries, or rta's as another rta or data directory wrote them.
	StatePartial FileState = "partial"
	// StateTheirs is a hooks file of the person's with none of rta's entries,
	// or one that does not read as a JSON object.
	StateTheirs FileState = "theirs"
)

// Installed says whether a file holds the hooks this rta would write: its own
// file, or the person's with rta's entries added.
func (s FileState) Installed() bool { return s == StateInstalled || s == StateMerged }

// Yours says whether a file is a hooks file of the person's, which rta reads
// and never writes.
func (s FileState) Yours() bool { return s == StateMerged || s == StatePartial || s == StateTheirs }

// Check renders the CLI's files for p and says where each stands on disk.
func Check(c CLI, env Env, p Params, rec Record) ([]File, []FileState, error) {
	files, home, err := render(c, env, p)
	if err != nil {
		return nil, nil, err
	}
	states := make([]FileState, len(files))
	for i, f := range files {
		states[i] = stateOf(c, p, filepath.Join(home, f.Path), f.Content, rec)
	}
	return files, states, nil
}

// Inspect is Check for a reader that does not know how the hooks were
// installed, with prompt titles or without: the states for whichever of the
// two the files on disk are. Status and the doctor ask it; an install asks
// Check, since a person who runs it without --no-prompt-titles asks for
// titles.
func Inspect(c CLI, env Env, p Params, rec Record) ([]File, []FileState, error) {
	files, states, err := Check(c, env, p, rec)
	if err != nil || AllInstalled(states) {
		return files, states, err
	}
	p.PromptTitles = !p.PromptTitles
	if other, otherStates, err := Check(c, env, p, rec); err == nil && AllInstalled(otherStates) {
		return other, otherStates, nil
	}
	return files, states, nil
}

// AllInstalled says whether every file holds the hooks this rta would write.
func AllInstalled(states []FileState) bool {
	for _, s := range states {
		if !s.Installed() {
			return false
		}
	}
	return len(states) > 0
}

func render(c CLI, env Env, p Params) ([]File, string, error) {
	if c.Install == nil {
		return nil, "", fmt.Errorf("rta puts no hooks into %s", c.Label)
	}
	if err := p.check(); err != nil {
		return nil, "", err
	}
	home := c.HomeIn(env)
	if home == "" {
		return nil, "", fmt.Errorf("%s has no directory here: this account has no home directory", c.Label)
	}
	files, err := c.Install.Render(c, p)
	return files, home, err
}

// stateOf reads what is at path against what this rta would write there and
// what it recorded writing. Anything but a regular file is changed: rta never
// writes through a link, or over something that is not a file of its own. A
// shared hooks file that is not rta's is the person's, read for rta's entries
// instead (Shared).
func stateOf(c CLI, p Params, path string, want []byte, rec Record) FileState {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return StateAbsent
	}
	if err == nil && info.Mode().IsRegular() {
		got, err := atomicfile.ReadCapped(path, maxHookFile)
		switch {
		case err != nil:
		case bytes.Equal(got, want):
			return StateInstalled
		case rec.Files[path] != "" && rec.Files[path] == digest(got):
			return StateOutdated
		}
	}
	if shared := c.Install.Shared; shared != nil {
		return shared.state(c, p, path)
	}
	return StateChanged
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Apply writes the CLI's files that are absent or outdated, and records each
// one it wrote; a file already installed is recorded as it is. A changed file,
// and a hooks file of the person's that wants rta's entries, is left as it is
// and named in kept; one that holds them is neither written nor recorded.
// written and kept are absolute paths.
func Apply(c CLI, env Env, p Params, rec *Record) (written, kept []string, err error) {
	files, home, err := render(c, env, p)
	if err != nil {
		return nil, nil, err
	}
	if rec.Files == nil {
		rec.Files = map[string]string{}
	}
	for _, f := range files {
		path := filepath.Join(home, f.Path)
		switch stateOf(c, p, path, f.Content, *rec) {
		case StateChanged, StatePartial, StateTheirs:
			kept = append(kept, path)
			continue
		case StateMerged:
			continue
		case StateInstalled:
			rec.Files[path] = digest(f.Content)
			continue
		}
		if err := makeDirs(filepath.Dir(path), rec); err != nil {
			return written, kept, err
		}
		// 0644 and never wider: the CLI runs what this file says, so nobody but
		// its owner may write it.
		if err := atomicfile.Write(path, f.Content, 0o644); err != nil {
			return written, kept, err
		}
		rec.Files[path] = digest(f.Content)
		written = append(written, path)
	}
	return written, kept, nil
}

// makeDirs makes dir and every directory missing above it, and records each one
// it made: an uninstall takes back the directories rta made, and only those.
func makeDirs(dir string, rec *Record) error {
	var missing []string
	for d := dir; ; {
		_, err := os.Lstat(d)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		missing = append(missing, d)
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	for i := len(missing) - 1; i >= 0; i-- {
		err := os.Mkdir(missing[i], 0o755)
		if err == nil {
			rec.addDir(missing[i])
		} else if !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// Removable is what Remove would do in the CLI's home, and changes nothing:
// the recorded files that are still byte for byte what rta wrote, which it
// would remove, and the ones somebody edited since or put a link in place of,
// which it would leave. A recorded file that is gone is in neither, and so is
// a shared hooks file somebody edited until none of rta's entries is left in
// it: the person's, with nothing of rta's to name. It is what an uninstall's
// --dry-run shows, and what Remove acts on.
func Removable(c CLI, env Env, rec Record) (remove, kept []string, err error) {
	if c.Install == nil {
		return nil, nil, fmt.Errorf("rta puts no hooks into %s", c.Label)
	}
	home := c.HomeIn(env)
	if home == "" {
		return nil, nil, nil
	}
	for _, path := range rec.filesWithin(home) {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return remove, kept, err
		}
		if info.Mode().IsRegular() {
			if got, err := atomicfile.ReadCapped(path, maxHookFile); err == nil && digest(got) == rec.Files[path] {
				remove = append(remove, path)
				continue
			}
		}
		if c.Install.Shared != nil && !holdsRta(c, path) {
			continue
		}
		kept = append(kept, path)
	}
	return remove, kept, nil
}

// filesWithin is the recorded files under dir, in order.
func (r Record) filesWithin(dir string) []string {
	var paths []string
	for path := range r.Files {
		if within(path, dir) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}

// Remove takes out what rta wrote into the CLI's home: each recorded file that
// is still byte for byte what rta wrote, then each directory rta made there,
// the deepest first, once it is empty. A recorded file somebody edited since is
// left, and named in kept; a file rta never recorded is never touched, and one
// that is gone already leaves the record.
func Remove(c CLI, env Env, rec *Record) (removed, kept []string, err error) {
	remove, kept, err := Removable(c, env, *rec)
	if err != nil {
		return nil, kept, err
	}
	home := c.HomeIn(env)
	if home == "" {
		return nil, nil, nil
	}
	for _, path := range rec.filesWithin(home) {
		if !slices.Contains(remove, path) && !slices.Contains(kept, path) {
			delete(rec.Files, path)
		}
	}
	for _, path := range remove {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, kept, err
		}
		delete(rec.Files, path)
		removed = append(removed, path)
	}
	var dirs []string
	for _, d := range rec.Dirs {
		if within(d, home) {
			dirs = append(dirs, d)
		}
	}
	// Longest first: a directory's path is longer than its parent's.
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	for _, d := range dirs {
		if err := os.Remove(d); err == nil || errors.Is(err, fs.ErrNotExist) {
			rec.dropDir(d)
		}
	}
	return removed, kept, nil
}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// hookPaths is where the CLI's hook files go, by absolute path, in the order
// an install writes them; none when rta puts no hooks into it or it has no
// directory here. The paths do not depend on Params.
func hookPaths(c CLI, env Env) []string {
	if c.Install == nil {
		return nil
	}
	home := c.HomeIn(env)
	if home == "" {
		return nil
	}
	files, err := c.Install.Render(c, Params{})
	if err != nil {
		return nil
	}
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = filepath.Join(home, f.Path)
	}
	return out
}

// Present is the CLI's hook files that are on disk, whoever wrote them, in the
// order an install writes them. The record holds only what rta wrote from this
// data directory, so an uninstall reads here what it leaves besides: rta's
// hooks for another data directory, or files rta has no record of writing. A
// shared hooks file is one of them only while it holds rta's entries: without
// them it is the person's, and none of rta's business.
func Present(c CLI, env Env) []string {
	var out []string
	for _, path := range hookPaths(c, env) {
		if _, err := os.Lstat(path); err != nil {
			continue
		}
		if c.Install.Shared != nil && !holdsRta(c, path) {
			continue
		}
		out = append(out, path)
	}
	return out
}

// RecordsTo is the data directory the CLI's hooks on disk record to, as their
// commands name it: "" when no file of rta's is there, or none of its commands
// reads as one rta wrote. It is how status tells hooks that record where this
// rta does not read from hooks somebody edited: a person who installed from a
// shell with another RTA_DATA_DIR sees nothing here, and is told why.
func RecordsTo(c CLI, env Env) string {
	for _, path := range hookPaths(c, env) {
		data, err := atomicfile.ReadCapped(path, maxHookFile)
		if err != nil {
			continue
		}
		var doc any
		if json.Unmarshal(data, &doc) != nil {
			continue
		}
		if dir := dataDirIn(doc, c.Name); dir != "" {
			return dir
		}
	}
	return ""
}

// dataDirIn finds the first string in doc that is a command rta wrote for the
// CLI's hook, and answers the data directory it names.
func dataDirIn(doc any, cli string) string {
	switch v := doc.(type) {
	case string:
		_, rest, ok := strings.Cut(v, " hook "+cli+" ")
		if !ok {
			return ""
		}
		_, word, ok := strings.Cut(rest, " --data ")
		if !ok {
			return ""
		}
		// The flags after the directory, in the order command writes them.
		dir, _ := unquote(strings.TrimSuffix(strings.TrimSuffix(word, " --rules"), " --no-prompt-titles"))
		return dir
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if dir := dataDirIn(v[k], cli); dir != "" {
				return dir
			}
		}
	case []any:
		for _, item := range v {
			if dir := dataDirIn(item, cli); dir != "" {
				return dir
			}
		}
	}
	return ""
}

// unquote reads back a word shellquote.Arg wrote: bare, or in single quotes
// with a single quote spliced in as '"'"'. Only a word Arg would spell that
// way reads: anything else is not a command rta wrote.
func unquote(word string) (string, bool) {
	if word == "" {
		return "", false
	}
	var b strings.Builder
	for rest := word; rest != ""; {
		switch {
		case strings.HasPrefix(rest, `"'"`):
			b.WriteByte('\'')
			rest = rest[3:]
		case rest[0] == '\'':
			end := strings.IndexByte(rest[1:], '\'')
			if end < 0 {
				return "", false
			}
			b.WriteString(rest[1 : 1+end])
			rest = rest[2+end:]
		default:
			b.WriteString(rest)
			rest = ""
		}
	}
	s := b.String()
	return s, shellquote.Arg(s) == word
}
