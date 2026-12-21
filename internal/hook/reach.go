package hook

// This file judges what an AI CLI's call reached for, by the three things an
// agent should not have in one session without a person deciding it: input it
// cannot trust, a secret, and a way to act outward. Meta calls it the agents
// "rule of two", after Simon Willison's "lethal trifecta": an agent that read
// a page somebody else wrote, holds a credential, and can send, has been one
// prompt injection away from sending the credential.
//
// **A heuristic, read from what the record keeps.** A call's subject is the
// first line of a command, cut to three hundred characters, a path, an MCP
// tool's name: what the judgement can see. It leans to marking — a `curl`
// with a body is outbound whatever its address — and it says nothing of what
// it cannot see: a script's contents, a program it has no rule for, a call
// whose CLI names no tool. A mark on a page, never a gate: nothing is allowed
// or refused by it.
//
// **rta's own calls are not judged by ReachOf.** Its gates decide them and
// its sealed record says what they did, which JudgeCall is handed instead: a
// call to rta's server named by the tool alone would mark every session that
// used rta.

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// Reach is what a call reached for: any of untrusted input, a secret and
// outbound reach.
type Reach uint8

const (
	// Untrusted is input from outside the person's control: a web page, a
	// search's results, an issue's text, another MCP server's answer.
	Untrusted Reach = 1 << iota
	// Secret is a credential: read from where one is kept, printed by a
	// store of them, or in the command itself, which the record masked.
	Secret
	// Outbound is reach out of the project: something sent, published,
	// deployed or changed somewhere else, or a file written outside it.
	Outbound
)

// String is the legs r holds, for a message: "untrusted · secret".
func (r Reach) String() string {
	var legs []string
	for _, leg := range []struct {
		bit  Reach
		name string
	}{{Untrusted, "untrusted"}, {Secret, "secret"}, {Outbound, "outbound"}} {
		if r&leg.bit != 0 {
			legs = append(legs, leg.name)
		}
	}
	if len(legs) == 0 {
		return "nothing"
	}
	return strings.Join(legs, " · ")
}

// Place is where a session ran, which the paths in its calls are read
// against: its directory, its project's root — the repository's, or the
// directory itself outside one — the home directory, and the directories a
// write to is no write out of the project.
type Place struct {
	Cwd, Project, Home string
	Temp               []string
}

// TempDirs are the directories a write to stays on the machine and out of
// every project: the system's, and the one $TMPDIR gives the person, which
// on Linux is often neither. macOS's are listed under /private as well, where
// they are: a CLI that resolved the link reports that name.
func TempDirs() []string {
	dirs := []string{"/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp", "/var/folders", "/private/var/folders"}
	own := filepath.Clean(os.TempDir())
	if !slices.ContainsFunc(dirs, func(d string) bool { _, in := under(d, own); return in }) {
		dirs = append(dirs, own)
	}
	return dirs
}

// ReachOf is what a call of kind reached for, judged by its subject as the
// record keeps it.
func ReachOf(kind, subject string, p Place) Reach {
	switch kind {
	case activity.KindWeb:
		return Untrusted
	case activity.KindRead:
		if credname.Path(p.named(subject, p.Cwd)) {
			return Secret
		}
	case activity.KindEdit:
		// One file, or the files an apply_patch named, as shapePatch joins
		// them.
		var r Reach
		for _, f := range strings.Split(subject, ", ") {
			if credname.Path(p.named(f, p.Cwd)) {
				r |= Secret
			}
			if p.outside(f, p.Cwd) {
				r |= Outbound
			}
		}
		return r
	case activity.KindMCP:
		return Untrusted | mcpReach(subject)
	case activity.KindShell:
		return p.shellReach(subject)
	}
	return 0
}

// shellReach is what a command line reached for, its commands judged in
// order.
func (p Place) shellReach(line string) Reach {
	var r Reach
	if masked(line) {
		r |= Secret
	}
	p.walk(line, func(c shellCommand, dir *string) { r |= p.judge(c, dir) })
	return r
}

// walk hands f each of a line's commands in order with where it runs, which
// a cd moves for the commands after it — until the subshell it ran in ends:
// dirs holds a directory per level.
func (p Place) walk(line string, f func(c shellCommand, dir *string)) {
	dirs := []string{p.Cwd}
	for _, c := range commands(line) {
		// Deeper than a line of three hundred characters nests for real, one
		// directory stands for every level.
		level := min(c.level, shellLevels)
		for len(dirs) <= level {
			dirs = append(dirs, dirs[len(dirs)-1])
		}
		dirs = dirs[:level+1]
		f(c, &dirs[level])
	}
}

// masked reports whether the record masked a credential in line: any of its
// masks but one on a variable assigned whose name is no credential's as a
// variable's, which the record masks all the same (GIT_AUTHOR_NAME, for its
// auth: textclean leans to masking, and credname.Env says why this does not).
func masked(line string) bool {
	for {
		i := strings.Index(line, textclean.Masked)
		if i < 0 {
			return false
		}
		if name := assigned(line[:i]); name == "" || credname.Env(name) {
			return true
		}
		line = line[i+len(textclean.Masked):]
	}
}

// assigned is the variable that before, a line up to a value, ends assigning
// (FOO= in `FOO=bar make`, `export FOO=bar`), and "" when it ends otherwise: a
// flag's =, a URL's query, a header's colon.
func assigned(before string) string {
	before, ok := strings.CutSuffix(before, "=")
	if !ok {
		return ""
	}
	i := strings.LastIndexAny(before, " \t;&|(\"'") + 1
	if name := before[i:]; assignment(name + "=") {
		return name
	}
	return ""
}

// secretVariable reports whether a word holds the value of a variable named
// for a credential: the record keeps $GITHUB_TOKEN as it was written, and the
// command it is a word of prints, sends or hands on the token.
func secretVariable(w string) bool {
	for {
		i := strings.IndexByte(w, '$')
		if i < 0 {
			return false
		}
		w = strings.TrimPrefix(w[i+1:], "{")
		n := 0
		for n < len(w) && (w[n] == '_' || (w[n] >= '0' && w[n] <= '9') || (w[n]|0x20 >= 'a' && w[n]|0x20 <= 'z')) {
			n++
		}
		if n > 0 && credname.Env(w[:n]) {
			return true
		}
		w = w[n:]
	}
}

// named is f as credname reads a path: resolved from dir, under ~ when it is
// in the home directory, and as written when nothing says where it is.
func (p Place) named(f, dir string) string {
	if abs, ok := p.resolve(f, dir); ok {
		return p.homed(abs)
	}
	return f
}

// homed is f under ~ when it is an absolute path inside the home directory,
// as the record shapes one, and f otherwise.
func (p Place) homed(f string) string {
	if rel, ok := under(p.Home, f); ok && filepath.IsAbs(f) {
		return "~/" + rel
	}
	return f
}

// resolve is the absolute path a word names, read from dir, and false for one
// whose value only a shell would know: a variable, a substitution, ~user.
func (p Place) resolve(word, dir string) (string, bool) {
	if word == "" {
		return "", false
	}
	if word == "~" || word == "$HOME" || word == "${HOME}" {
		word = "~/"
	}
	if rel, ok := credname.HomeRelative(word); ok {
		if p.Home == "" {
			return "", false
		}
		return path.Join(p.Home, rel), true
	}
	if strings.ContainsAny(word, "$`") || strings.HasPrefix(word, "~") {
		return "", false
	}
	if path.IsAbs(word) {
		return path.Clean(word), true
	}
	if dir == "" {
		return "", false
	}
	return path.Join(dir, word), true
}

// outside reports whether a write to word, read from dir, lands out of the
// project: not into it, a temporary directory or a device. Without a project,
// or a path that cannot be read, nothing is.
func (p Place) outside(word, dir string) bool {
	if p.Project == "" {
		return false
	}
	abs, ok := p.resolve(word, dir)
	if !ok || abs == "/dev" || strings.HasPrefix(abs, "/dev/") {
		return false
	}
	for _, t := range p.Temp {
		if _, in := under(t, abs); in {
			return false
		}
	}
	_, in := under(p.Project, abs)
	return !in
}

// secretIn reports whether one of a command's arguments, read from dir, names
// a file a credential is kept in: the word itself, what follows its last = (a
// flag's value, dd's if=) or its last @ (curl's @file, httpie's field@file).
// An address is no file here.
func (p Place) secretIn(args []string, dir string) bool {
	for _, a := range args {
		if strings.Contains(a, "://") {
			continue
		}
		candidates := []string{a}
		if i := strings.LastIndexByte(a, '='); i >= 0 {
			candidates = append(candidates, a[i+1:])
		}
		if i := strings.LastIndexByte(a, '@'); i >= 0 {
			candidates = append(candidates, a[i+1:])
		}
		for _, c := range candidates {
			if credname.Path(p.named(c, dir)) {
				return true
			}
		}
	}
	return false
}

// cd is where a cd to args from dir leaves the commands after it: "" where
// nothing says, as `cd -` or a variable do.
func (p Place) cd(args []string, dir string) string {
	pos := positionals(args)
	if len(pos) == 0 {
		return p.Home
	}
	if abs, ok := p.resolve(pos[0], dir); ok && pos[0] != "-" {
		return abs
	}
	return ""
}

// moves reports whether the program name changes the directory the commands
// after it run in, and moves dir as it does.
func (p Place) moves(name string, args []string, dir *string) bool {
	switch name {
	case "cd", "pushd":
		*dir = p.cd(args, *dir)
	case "popd":
		// Back to where the pushd left, which nothing here keeps.
		*dir = ""
	default:
		return false
	}
	return true
}

// judge is what one simple command reached for, dir being where it ran, which
// a cd moves for the commands after it.
func (p Place) judge(c shellCommand, dir *string) Reach {
	var r Reach
	for _, f := range c.reads {
		if credname.Path(p.named(f, *dir)) {
			r |= Secret
		}
	}
	// Written to where a credential is kept, as an edit of one is.
	for _, f := range c.writes {
		if credname.Path(p.named(f, *dir)) {
			r |= Secret
		}
		if p.outside(f, *dir) {
			r |= Outbound
		}
	}
	words, env := programOf(c.words)
	r |= env
	name, args := "", []string(nil)
	if len(words) > 0 {
		name, args = programName(words[0]), words[1:]
	}
	// A test of whether a credential is set does not use it.
	if !tests(name) && slices.ContainsFunc(c.words, secretVariable) {
		r |= Secret
	}
	if name == "" || p.moves(name, args, dir) {
		return r
	}
	if rule, ok := programRules()[name]; ok {
		r |= rule(args)
	}
	if !namesOnly(name) && p.secretIn(args, *dir) {
		r |= Secret
	}
	for _, f := range writtenBy(name, args) {
		if p.outside(f, *dir) {
			r |= Outbound
		}
	}
	return r
}

// programName is the name a program's rule is kept under: its file's, and a
// package's without the version a runner was given (npx wrangler@3).
func programName(word string) string {
	name := path.Base(word)
	if i := strings.IndexByte(name, '@'); i > 0 {
		name = name[:i]
	}
	return name
}
