package hook

// This file judges what an AI CLI's call reached for, by the three things an
// agent should not have in one session without a person deciding it: input it
// cannot trust, a secret, and a way to act outward. Meta calls it the agents
// "rule of two", after Simon Willison's "lethal trifecta": an agent that read
// a page somebody else wrote, holds a credential, and can send, has been one
// prompt injection away from sending the credential.
//
// **A heuristic, read from what the call says.** A command, a path, an MCP
// tool's name, as the CLI sent it to the hook (sent.go): what the judgement
// can see. It leans to marking — a `curl` with a body is outbound whatever its
// address — and it says nothing of what it cannot see: what a script's file
// holds, a program it has no rule for, a call whose CLI names no tool. A mark
// on a page, never a gate: nothing is allowed or refused by it.
//
// **rta's own calls are not judged by ReachOf.** Its gates decide them and
// its sealed record says what they did, which JudgeCall is handed instead: a
// call to rta's server named by the tool alone would mark every session that
// used rta.

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/shellquote"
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
	// paths is what may still be spent on the paths of one call, and nil for a
	// place whose calls are short (bounded).
	paths *pathWork
}

// pathBytes is how many bytes of paths are put together for one reading of a
// call: many times what the words of a script of the longest that is read
// (shellBytes) name from a directory of an ordinary depth.
const pathBytes = 8 << 20

// pathWork is what is left of pathBytes, and whether it ran out.
//
// **A word costs the directory it is read from, and not its own length.** A cd
// may go four kilobytes deep, and each of the sixty thousand words a command
// can hold after it is then a path as long, put together and compared with the
// project, the home directory and the temporary ones: seconds of it, in a hook
// that has one to answer in, for a command nobody has to run for real. So the
// bytes are counted, and past them a word is read by its own name alone.
type pathWork struct {
	left  int
	short bool
}

// bounded is p for one reading of a call as long as a call may be.
func (p Place) bounded() Place {
	p.paths = &pathWork{left: pathBytes}
	return p
}

// spend takes n bytes from w, and reports whether it had them.
func (w *pathWork) spend(n int) bool {
	switch {
	case w == nil:
		return true
	case w.short || n > w.left:
		w.short = true
		return false
	}
	w.left -= n
	return true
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

// ReachOf is what a call of kind reached for, judged by its subject alone: the
// line the record keeps, for an event that says nothing of what its call
// touched, or a call a person names (rta hook rules check).
func ReachOf(kind, subject string, p Place) Reach {
	switch kind {
	case activity.KindWeb:
		return Untrusted
	case activity.KindRead:
		return p.readReach([]string{subject})
	case activity.KindEdit:
		// One file, or the files an apply_patch named, as shapePatch joins
		// them.
		return p.editReach(strings.Split(subject, ", "))
	case activity.KindMCP:
		return Untrusted | mcpReach(subject)
	case activity.KindShell:
		return p.shellReach(commands(subject))
	}
	return 0
}

// readReach is what a read of files touches: a secret where one is kept.
func (p Place) readReach(files []string) Reach {
	for _, f := range files {
		if name := p.named(f, p.Cwd); credname.Path(name) || isSignIn(name) {
			return Secret
		}
	}
	return 0
}

// editReach is what an edit of files touches: a secret as a read of one does,
// and the way out for one outside the project.
func (p Place) editReach(files []string) Reach {
	r := p.readReach(files)
	for _, f := range files {
		if p.outside(f, p.Cwd) {
			r |= Outbound
		}
	}
	return r
}

// shellReach is what a command reached for, its simple commands judged in
// order. A credential written in one of them is looked for last, where nothing
// else said the command touched one: finding one costs more than all the rest.
func (p Place) shellReach(cs []shellCommand) Reach {
	r := p.commandsReach(cs)
	if r&Secret == 0 {
		if written, _ := credentialIn(cs); written {
			r |= Secret
		}
	}
	return r
}

// commandsReach is what simple commands reached for, by the rules on their words.
func (p Place) commandsReach(cs []shellCommand) Reach {
	var r Reach
	p.walk(cs, func(c shellCommand, dir *string) { r |= p.judge(c, dir) })
	return r
}

// credentialIn is whether a credential is written in one of commands, and whether
// all of them were looked at for it.
//
// The password of a database that somebody made up for a test, on this machine, is none, nor
// is what a name that only sounds like a credential's holds. The record masks them all the same.
func credentialIn(cs []shellCommand) (written, all bool) {
	text, all := writtenIn(cs)
	return masked(textclean.Secrets(withoutMadeUp(withoutSounding(text)))), all
}

// valued is a name and what gives it a value, up to where that begins.
var valued = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_-]*)["']?[ \t]*[:=][ \t]*["']?`)
})

// withoutSounding is text without the names that hold a word for a credential and are no
// name of one. What they hold is left, and is looked at for what it is itself.
func withoutSounding(text string) string {
	var b strings.Builder
	last := 0
	for _, m := range valued().FindAllStringSubmatchIndex(text, -1) {
		if sounding(text[m[2]:m[3]], text[m[1]:]) {
			b.WriteString(text[last:m[2]])
			last = m[1]
		}
	}
	return b.String() + text[last:]
}

// sounding is whether name, whose value rest begins with, says how many tokens there are, which
// variable has a key, or who needs no password.
func sounding(name, rest string) bool {
	lower := strings.ToLower(name)
	value := rest[:len(rest)-len(strings.TrimLeft(rest, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"))]
	switch {
	case lower == "nopasswd":
		return true
	case lower == "id-token":
		return oneOf(value, "write read")
	case lower == "persist-credentials":
		return oneOf(value, "true false")
	case strings.HasSuffix(lower, "env"):
		return value != "" && strings.Trim(value, "ABCDEFGHIJKLMNOPQRSTUVWXYZ_") == ""
	}
	return credname.Counted(name) && slices.ContainsFunc([]string{"max", "context", "input", "output", "prompt", "reply", "total", "count", "limit", "budget"},
		func(what string) bool { return strings.Contains(lower, what) })
}

// atHome is an address on this machine that somebody signs in to, up to where its host
// ends: past a port, and with no @ behind that, which would make all of it a password.
var atHome = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`://([^\s:/@'"]+):([^\s:/@'"]+)@(?:localhost|127\.0\.0\.1|\[::1\]|host\.docker\.internal)(?::[^\s/@?#'"]*)?(?:[\s/?#'"]|$)`)
})

// withoutMadeUp is text without who signs in to what is on this machine, where the password
// says itself that it is none.
func withoutMadeUp(text string) string {
	if !strings.Contains(text, "@localhost") && !strings.Contains(text, "@127.") && !strings.Contains(text, "@[::1]") && !strings.Contains(text, "@host.docker") {
		return text
	}
	var b strings.Builder
	last := 0
	for _, m := range atHome().FindAllStringSubmatchIndex(text, -1) {
		if user, password := text[m[2]:m[3]], text[m[4]:m[5]]; user == password || madeUp(password) {
			b.WriteString(text[last:m[2]])
			last = m[5] + 1
		}
	}
	return b.String() + text[last:]
}

// madeUp is whether password is one that anybody would guess, or words that say what it is
// for: local-dev, made-up-test. One with a digit in it may have been drawn.
func madeUp(password string) bool {
	password = strings.ToLower(password)
	if strings.Trim(password, "abcdefghijklmnopqrstuvwxyz-_") != "" {
		return false
	}
	return oneOf(password, "password postgres root admin secret changeme guest") ||
		slices.ContainsFunc(strings.FieldsFunc(password, func(r rune) bool { return r == '-' || r == '_' }), func(w string) bool {
			return oneOf(w, "test tests testing dev development local localhost example dummy fake sample placeholder")
		})
}

// writtenBytes is how much of what commands hold a credential is looked for in:
// more than there is in any but one that makes its words many times over
// (shellMade), and what those hold the line held once.
const writtenBytes = 2 * shellBytes

// writtenIn is the words of commands, a line for each: what a credential
// written in one is looked for in, up to a bound, and whether that is all of them.
// It is what a shell would run and not the text it came from, whose comments,
// messages and here-documents hold tokens that are examples as often as not.
//
// A word with a blank in it is quoted again, as it was in the line. Without that, what
// follows a name there runs on into the words after it: in `rg 'session: \w+' src`
// the pattern was a value and the directory the rest of it.
//
// Of the code an interpreter is given it is the strings: `sorted(a, key=b)`
// assigns nothing.
//
// What a search looks for is not written there but asked for, and names what a file calls a
// credential more often than one: it is left out unless something in it may be one itself.
func writtenIn(cs []shellCommand) (text string, all bool) {
	var b strings.Builder
	write := func(w string) {
		if strings.ContainsAny(w, " \t\r\n") {
			option := optionOf(w)
			b.WriteString(option)
			w = shellquote.Arg(w[len(option):])
		}
		b.WriteString(w)
		b.WriteByte(' ')
	}
	for _, c := range cs {
		if b.Len() > writtenBytes {
			break
		}
		c.codeStrings(func(text, name string) {
			b.WriteString(credentialText(text, name))
			b.WriteByte('\n')
		})
		searched := searchedFor(c.words)
		for i, w := range c.words {
			if slices.Contains(searched, i) && !mayHoldOne(w) {
				b.WriteString("'' ")
				continue
			}
			if slices.ContainsFunc(c.scripts, func(s span) bool { return s.from == i }) {
				// What stands before it is not the flag of what stands after.
				b.WriteString("'' ")
			}
			if !slices.ContainsFunc(c.scripts, func(s span) bool { return s.from <= i && i < s.to }) {
				write(w)
			}
		}
		for _, more := range [][]string{c.fed, c.reads, c.writes} {
			for _, w := range more {
				write(w)
			}
		}
		b.WriteByte('\n')
	}
	text = b.String()
	return text[:min(len(text), writtenBytes)], len(text) <= writtenBytes
}

// searchedFor is which of words, those of a command, a grep is told to look for.
func searchedFor(words []string) (at []int) {
	run, _ := programOf(words)
	if len(run) == 0 {
		return nil
	}
	name, args := gitCommand(programName(run[0]), run[1:])
	if !oneOf(name, "grep egrep fgrep zgrep ag ack rg") && name != "git grep" {
		return nil
	}
	for _, i := range wordings()[name].texts(args) {
		at = append(at, len(words)-len(args)+i)
	}
	return at
}

// mayHoldOne is whether text may hold a credential itself, beside a word for one: a token,
// an address, or letters and digits that make no word.
func mayHoldOne(text string) bool {
	return textclean.HasToken(text) || strings.Contains(text, "://") ||
		slices.ContainsFunc(strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r\n'\"`:=,;[](){}*+?|\\^$", r) }), func(w string) bool {
			return len(w) >= 8 && strings.ContainsAny(w, "0123456789") && strings.ContainsAny(strings.ToLower(w), "abcdefghijklmnopqrstuvwxyz")
		})
}

// optionOf is the option that w, a word of a command, begins with where its value is in
// the same word: the --header= of --header='X-Api-Key: x', the -p of -p'a b'.
func optionOf(w string) string {
	if !strings.HasPrefix(w, "-") {
		return ""
	}
	end := min(len(w), 2)
	if strings.HasPrefix(w, "--") {
		end = strings.IndexByte(w, '=') + 1
	}
	if strings.ContainsAny(w[:end], " \t\r\n") {
		return ""
	}
	return w[:end]
}

// own is the directory that c itself runs in, where dir is the shell's: another one
// for a command that is told to go there first, and none of it is the next command's.
func (p Place) own(c shellCommand, dir *string) *string {
	if len(c.goes) == 0 {
		return dir
	}
	there := p.gone(c.goes, *dir)
	return &there
}

// walk hands f each of a command's simple commands in order with where it
// runs, which a cd moves for the commands after it — until the subshell it
// ran in ends: dirs holds a directory per level.
//
// What runs in a container or on another machine starts from a directory that
// nothing here names.
func (p Place) walk(cs []shellCommand, f func(c shellCommand, dir *string)) {
	type directory struct {
		path string
		away bool
	}
	dirs := []directory{{path: p.Cwd}}
	for _, c := range cs {
		// Deeper than a script nests for real, one directory stands for every
		// level.
		level := min(c.level, shellLevels)
		if c.begins > 0 {
			// Where the subshell before it at that level went is nothing to it.
			dirs = dirs[:min(len(dirs), c.begins, shellLevels)]
		}
		for len(dirs) <= level {
			dirs = append(dirs, dirs[len(dirs)-1])
		}
		dirs = dirs[:level+1]
		if c.away && !dirs[level].away {
			dirs[level] = directory{away: true}
		}
		// What the line runs itself again, after that, is back where it was.
		for from := level; !c.away && dirs[level].away; from-- {
			dirs[level] = dirs[from]
		}
		f(c, &dirs[level].path)
	}
}

// where is p for the command c: one that runs somewhere else reads and writes the
// files there, of which none is the project's, nor out of it.
func (p Place) where(c shellCommand) Place {
	if c.away {
		p.Project = ""
	}
	return p
}

// masked reports whether a credential was masked in line, by textclean.Secrets
// or by the record before it: any mask but one on a variable assigned whose
// name is no credential's as a variable's, which is masked all the same
// (GIT_AUTHOR_NAME, for its auth: textclean leans to masking, and credname.Env
// says why this does not), nor on an option of ssh's that says how a key or a
// password is asked for.
func masked(line string) bool {
	for {
		i := strings.Index(line, textclean.Masked)
		if i < 0 {
			return false
		}
		if name := assigned(line[:i]); name == "" || credname.Env(name) && !oneOf(name, sshOptions) {
			return true
		}
		line = line[i+len(textclean.Masked):]
	}
}

// sshOptions are the options of `ssh -o` with a credential's word in their name
// and none in their value.
const sshOptions = "AddKeysToAgent GSSAPIAuthentication HostbasedAuthentication HostKeyAlgorithms HostKeyAlias " +
	"KbdInteractiveAuthentication NoHostAuthenticationForLocalhost NumberOfPasswordPrompts PasswordAuthentication " +
	"PreferredAuthentications PubkeyAcceptedAlgorithms PubkeyAcceptedKeyTypes PubkeyAuthentication SessionType " +
	"StrictHostKeyChecking UpdateHostKeys VerifyHostKeyDNS VisualHostKey"

// assigned is the variable that before, a line up to a value, ends assigning
// (FOO= in `FOO=bar make`, `export FOO=bar`), and "" when it ends otherwise: a
// flag's =, a URL's query, a header's colon.
func assigned(before string) string {
	before, ok := strings.CutSuffix(before, "=")
	if !ok {
		return ""
	}
	i := strings.LastIndexAny(before, " \t\n;&|(\"'") + 1
	if name := before[i:]; assignment(name + "=") {
		return name
	}
	return ""
}

// secretVariable reports whether a word holds the value of a variable named
// for a credential: the command that $GITHUB_TOKEN is a word of prints, sends
// or hands on the token.
func secretVariable(w string) bool {
	for {
		i := strings.IndexByte(w, '$')
		if i < 0 {
			return false
		}
		w = strings.TrimPrefix(w[i+1:], "{")
		name := variableName(w)
		if name != "" && credname.Env(name) {
			return true
		}
		w = w[len(name):]
	}
}

// variableName is the name of the variable w, what follows a $ or a ${, begins
// with, and "" when it begins with none.
func variableName(w string) string {
	n := 0
	for n < len(w) && (w[n] == '_' || (w[n] >= '0' && w[n] <= '9') || (w[n]|0x20 >= 'a' && w[n]|0x20 <= 'z')) {
		n++
	}
	return w[:n]
}

// named is f as credname reads a path: resolved from dir, under ~ when it is
// in the home directory, and as written when nothing says where it is.
func (p Place) named(f, dir string) string {
	if abs, ok := p.resolve(f, dir); ok {
		return p.homed(abs)
	}
	return f
}

// homed is f, absolute and clean, under ~ when it is inside the home directory,
// as the record shapes one, and as it is otherwise. The directory is itself in
// whatever case it is spelled, as credname has the names in it.
func (p Place) homed(f string) string {
	if n := len(p.Home); len(f) >= n && f[:n] != p.Home && strings.EqualFold(f[:n], p.Home) {
		f = p.Home + f[n:]
	}
	if rel, ok := inside(p.Home, f); ok {
		return "~/" + rel
	}
	return f
}

// inside is the rest of p, absolute and clean, past base, and whether p is base
// or in it. No directory, or one nothing says the root of, holds nothing.
//
// under without its two passes over p, which is read against each of a place's
// directories for every word that names a file.
func inside(base, p string) (string, bool) {
	if base = path.Clean(base); !path.IsAbs(base) {
		return "", false
	}
	rest, ok := strings.CutPrefix(p, base)
	switch {
	case !ok:
		return "", false
	case rest == "":
		return ".", true
	case base == "/":
		return rest, true
	}
	return strings.CutPrefix(rest, "/")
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
	if dir == "" || !p.paths.spend(len(dir)+len(word)) {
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
		if _, in := inside(t, abs); in {
			return false
		}
	}
	_, in := inside(p.Project, abs)
	return !in
}

// connection is whether a redirection to file, or from it, is one to another machine: a
// bash opens /dev/tcp/<host>/<port> itself, and there is no such file. By what it is
// called and not by where it is, since the host is as often a variable, whose value
// nothing here says.
func connection(file string) bool {
	return strings.HasPrefix(file, "/dev/tcp/") || strings.HasPrefix(file, "/dev/udp/")
}

// keepsCredential reports whether word, read from dir, names a file a credential is
// kept in, or has a wildcard for some of the name of one.
func (p Place) keepsCredential(word, dir string) bool {
	name := p.named(word, dir)
	if strings.ContainsAny(word, "*?[") {
		return credname.Sought(name, true) || isSignIn(name)
	}
	return credname.Path(name) || isSignIn(name)
}

// signIns is a function, not a table built at start, as credname's places are: most calls
// name no file at all.
var signIns = sync.OnceValue(func() []string { return aicli.SignIns(aicli.Env{Home: "~"}) })

// isSignIn reports whether name, as named gives it, is a file that an AI CLI keeps what it is
// signed in with in, or is in a directory of them. By where it is and never by what it is
// called, as credname has a credential's name: auth.json and config.json are half the
// projects'.
//
// A wildcard may stand for some of the name. Not for all of it, nor for all but its extension:
// `~/.codex/*.json` finds the file and says no more of it than of the others there.
func isSignIn(name string) bool {
	rel, ok := credname.HomeRelative(name)
	if !ok {
		return false
	}
	rel = credname.AnyCase(rel)
	return slices.ContainsFunc(signIns(), func(file string) bool {
		file, _ = credname.HomeRelative(credname.AnyCase(file))
		at := firstNames(rel, 1+strings.Count(file, "/"))
		return finds(at, file) && !strings.HasPrefix(path.Ext(file), credname.Letters(path.Base(at)))
	})
}

// finds reports whether word finds file, one of signIns: by its name, or with a wildcard for
// some of it.
//
// Where file is every one that is called so (aicli.Several), both can have a wildcard, and one
// name is both when what each begins with, and what each ends in, are the same as far as the
// two of them say. That holds for a * in each; with more in the word it says yes to a name or
// two that is not there.
func finds(word, file string) bool {
	if !aicli.Several(file) {
		found, _ := path.Match(word, file)
		return found
	}
	if in, _ := path.Match(path.Dir(word), path.Dir(file)); !in {
		return false
	}
	word, file = path.Base(word), path.Base(file)
	begins, ends := word, word
	if i := strings.IndexAny(word, "*?["); i >= 0 {
		begins, ends = word[:i], word[strings.LastIndexAny(word, "*?]")+1:]
	}
	from, to, _ := strings.Cut(file, "*")
	return (strings.HasPrefix(begins, from) || strings.HasPrefix(from, begins)) &&
		(strings.HasSuffix(ends, to) || strings.HasSuffix(to, ends))
}

// firstNames is the first n names of the path p, or all of them where it has no more.
func firstNames(p string, n int) string {
	for i := range len(p) {
		if p[i] == '/' {
			if n--; n == 0 {
				return p[:i]
			}
		}
	}
	return p
}

// cd is where a cd to args from dir leaves the commands after it: "" where
// nothing says, as `cd -` or a variable do.
func (p Place) cd(args []string, dir string) string {
	pos := positionals(args)
	if len(pos) == 0 {
		return p.Home
	}
	if abs, ok := p.resolve(pos[0], dir); ok && pos[0] != "-" && len(abs) <= longestPath {
		return abs
	}
	return ""
}

// longestPath is the longest path either system takes. A cd to a longer one
// fails, and every path after it would be read against it.
const longestPath = 4096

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
	p = p.where(c)
	for _, f := range c.reads {
		if p.keepsCredential(f, *dir) {
			r |= Secret
		}
		if connection(f) {
			r |= Untrusted
		}
	}
	// Written to where a credential is kept, as an edit of one is.
	for _, f := range c.writes {
		if p.keepsCredential(f, *dir) {
			r |= Secret
		}
		if p.outside(f, *dir) || connection(f) {
			r |= Outbound
		}
	}
	words, env := programOf(c.words)
	r |= env
	dir = p.own(c, dir)
	name, args := "", []string(nil)
	if len(words) > 0 {
		name, args = programName(words[0]), words[1:]
	}
	// A test of whether a credential is set does not use it.
	if !tests(name) && (slices.ContainsFunc(c.words, secretVariable) || slices.ContainsFunc(c.fed, secretVariable)) {
		r |= Secret
	}
	// What only runs the command is given files of its own (uv run --env-file).
	runs := c.words[:len(c.words)-len(words)]
	for i, w := range runs {
		if !assignment(w) && p.secretIn(runs[i:i+1], *dir) {
			r |= Secret
		}
	}
	if name == "" || p.moves(name, args, dir) {
		return r
	}
	if rule, ok := programRules()[name]; ok {
		r |= rule(args)
	}
	if !namesOnly(name, args) {
		// A script among them is read for what it does with a file it names.
		before := len(c.words) - len(args)
		files := opened(name, args)
		if len(c.scripts) > 0 {
			files = slices.Clone(files)
		}
		for _, s := range c.scripts {
			from := min(max(s.from-before, 0), len(files))
			clear(files[from:min(max(s.to-before, from), len(files))])
		}
		if p.secretIn(files, *dir) || p.secretThere(name, files, *dir) {
			r |= Secret
		}
	}
	c.codeStrings(func(text, _ string) {
		if spelledAsPath(text) && p.secretIn([]string{text}, *dir) {
			r |= Secret
		}
	})
	for _, f := range writtenBy(name, args) {
		if p.outside(f, *dir) {
			r |= Outbound
		}
	}
	return r
}

// programName is the name a program's rule is kept under: its file's, in whatever
// case a file system finds it by (credname.AnyCase), a package's without the
// version a runner was given (npx wrangler@3), and GNU's without the g that sets it
// beside a macOS's own (gcat).
func programName(word string) string {
	name := credname.AnyCase(writtenName(standsFor(word)))
	if plain, ok := strings.CutPrefix(name, "g"); ok && oneOf(plain, gnuPrograms) {
		return plain
	}
	return name
}

// gnuPrograms are the programs of GNU's that Homebrew installs with a g before their
// name.
const gnuPrograms = "base32 base64 cat chmod chown chroot cp csplit cut dd echo env find fold grep egrep fgrep head install join ln make mv nice nl nohup od " +
	"paste pr printf readlink realpath rm sed shred shuf sort split stdbuf tac tail tar tee test time timeout touch truncate uniq xargs"

// standsFor is the program that word is where a variable names it: a shell, for the one
// that says which the person has ($SHELL), and otherwise the one it is where it is not set
// (${PYTHON:-python3}). A variable that says neither is a program nobody named.
func standsFor(word string) string {
	name, ok := strings.CutPrefix(word, "$")
	if !ok {
		return word
	}
	name, braced := strings.CutPrefix(name, "{")
	variable := variableName(name)
	if variable == "SHELL" || variable == "BASH" {
		return "sh"
	}
	if variable == "" {
		return word // ${=x} is x, split as zsh splits it, and not a variable that x stands for
	}
	if rest := strings.TrimPrefix(name[len(variable):], ":"); braced && len(rest) > 1 && (rest[0] == '-' || rest[0] == '=') {
		if other := strings.Trim(strings.TrimSuffix(rest[1:], "}"), `"'`); !strings.ContainsAny(other, "$` ") {
			return other
		}
	}
	return word
}

// writtenName is a program's name as the line has it, for a page, and not with the = that has
// zsh look for where it is.
func writtenName(word string) string {
	if len(word) > 1 {
		word = strings.TrimPrefix(word, "=")
	}
	name := path.Base(word)
	if i := strings.IndexByte(name, '@'); i > 0 {
		name = name[:i]
	}
	return name
}
