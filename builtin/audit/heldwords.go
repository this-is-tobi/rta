package audit

import (
	"bytes"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// What holds a credential among the words of a command: those a server is started with,
// and those of one line for a shell, which is what a hook and a permission rule are and
// what `sh -c "…"` has in it.
//
// Not the masking of a line the agent record keeps (textclean.Secrets), which sees more of
// them. That one leans to masking, and a word masked for nothing costs the record nothing:
// `sort --key 2,2n` loses its columns there. Here it would be a credential in plain text in
// somebody's report, that is none.

// heldArg is one credential in a command: what a row says of it, which is where it stands
// and never the value, and a name for a variable that would hold it.
type heldArg struct {
	what, variable string
	// sets says that the command sets variable, by that name, for a program that reads it,
	// and line that it stands in a line for a shell.
	sets, line bool
}

// given is how a command gives a value to a name.
type given int

const (
	asFlag      given = iota // --name value, --name=value
	asVariable               // NAME=value
	asHeader                 // -H "Name: value"
	asText                   // "Name: value", with nothing in front that says it is a header
	asParameter              // name=value in a URL or a form
	asField                  // "name": "value" in JSON
)

// reading says whether value, given to name, is the credential that name is called for.
type reading func(name, value string, as given) bool

// ofServer reads the command of a server, a line somebody wrote for that one program: what
// it calls a credential is taken for one.
var ofServer reading = func(name, value string, as given) bool {
	if !written(value) {
		return false
	}
	switch as {
	case asHeader, asText:
		return credentialNamed(name, true) && credentialIn(name, value) && !authSchemes[strings.ToLower(value)]
	case asParameter:
		return credname.Param(name) && credentialIn(name, value)
	case asField:
		key := snake(name)
		return (secretSetting().MatchString(key) || headerAlone().MatchString(key) && credname.Header(name)) && settingIn(name, value)
	}
	return credentialNamed(name, false) && credentialIn(name, value)
}

// words names what holds a credential among words: a flag, a variable the command sets or
// is told to (`docker run -e NAME=value`), a header, a part of a URL or of what is sent to
// one, or a word in the shape of a token. server begins the names of the variables.
func (holds reading) words(server string, words []word) []heldArg {
	r := commandReader{holds: holds, server: server, seen: map[string]bool{}}
	var runs passwordFlags
	entries, began := false, 0
	for i := 0; i < len(words); i++ {
		r.line = words[i].line
		text, next := words[i].text, ""
		if i+1 < len(words) && !words[i+1].first && !strings.HasPrefix(words[i+1].text, "-") {
			next = words[i+1].text
		}
		if words[i].first {
			if words[i].piped {
				r.pipes = printed(words[began:i])
			} else {
				r.pipes = ""
			}
			began, runs, entries = i, passwordFlags{}, false
		}
		// The words of rta's own `kv exec` up to its -- name entries of the store.
		entries = text != "--" && (entries || text == "exec" && i > 0 && words[i-1].text == "kv")
		if entries {
			r.token(text)
			continue
		}
		if flag, value, inline := runs.password(text, next); flag != "" && holds("password", value, asFlag) {
			r.add("the password after "+flag, variableFor(server, "password", true))
			if !inline {
				i++
			}
			continue
		}
		if fromInput().MatchString(text) && (text != "-S" || runs.sudo) && holds("password", r.pipes, asFlag) {
			r.add("the password it pipes", variableFor(server, "password", true))
			continue
		}
		if name := valueAfter().FindString(text); name != "" && next != "" {
			name = name[strings.LastIndexAny(name, ":.")+1:]
			if holds(strings.TrimLeft(name, "_"), next, asFlag) {
				r.add(name, variableFor(server, strings.TrimLeft(name, "_"), true))
				i++
				continue
			}
		}
		runs.see(text)
		if strings.HasPrefix(text, "-") {
			rest, took := r.flag(text, next)
			if took {
				i++
			}
			text = rest
		}
		if text != "" {
			r.plain(text)
		}
	}
	return r.found
}

// commandReader is words on its way through a command.
type commandReader struct {
	holds  reading
	server string
	found  []heldArg
	seen   map[string]bool
	pipes  string // what the command before this one prints into it
	line   bool   // the word being read stands in a line for a shell
}

func (r *commandReader) add(what, variable string) {
	if textclean.HasToken(what) {
		// It is where a name goes.
		what, variable = "a token", variableFor(r.server, "Authorization", true)
	}
	if !r.seen[what] {
		r.seen[what] = true
		r.found = append(r.found, heldArg{what: what, variable: variable, sets: what == variable && inCapitals().MatchString(what), line: r.line})
	}
}

func (r *commandReader) token(text string) {
	if textclean.HasToken(text) {
		r.add("a token", variableFor(r.server, "Authorization", true))
	}
}

// flag reads a word that begins with a dash: whether the next one is its value and was read
// with it, and what is left to read of this one, which is NAME=value in --env=NAME=value.
func (r *commandReader) flag(text, next string) (rest string, took bool) {
	flag, value, inline := strings.Cut(text, "=")
	if !inline {
		value = next
	}
	name := strings.ReplaceAll(strings.TrimLeft(flag, "-"), "-", "_")
	switch {
	case strings.HasPrefix(text, "-H") && r.header(text[2:], asHeader):
		return "", false
	case !flagName().MatchString(flag):
		// Not a name, so nothing to say it by: the value may be in it.
		r.token(text)
		return "", false
	case r.holds(name, value, asFlag):
		r.add(textclean.Record(pathKey(flag)), variableFor(r.server, pathKey(name), true))
		return "", !inline
	case headerFlag().MatchString(flag) && r.header(value, asHeader):
		return "", !inline
	case !inline:
		return "", false
	}
	return value, false
}

func (r *commandReader) header(text string, as given) bool {
	name, value, ok := strings.Cut(text, ":")
	value = strings.TrimSpace(value)
	if !ok || !variableName.MatchString(strings.ReplaceAll(name, "-", "_")) || !r.holds(name, value, as) {
		return false
	}
	r.add("the header "+pathKey(name), variableFor(r.server, "Authorization", true))
	return true
}

func (r *commandReader) plain(text string) {
	if r.form(text) {
		return
	}
	if r.holds.inConnection(text) {
		r.add("a password in a connection string", variableFor(r.server, "password", true))
		return
	}
	if npm := npmSetting().FindStringSubmatch(text); npm != nil && r.holds(npm[1], npm[2], asFlag) {
		r.add("_"+npm[1], variableFor(r.server, npm[1], true))
		return
	}
	if name, value, ok := withDefault(text); ok && r.holds(name, value, asVariable) {
		r.add(textclean.Record(pathKey(name)), name)
		return
	}
	if name, value, ok := strings.Cut(text, "="); ok && settingName().MatchString(name) {
		if _, otherwise, ok := withDefault(value); ok {
			value = otherwise
		}
		// The last part of auth.password, as a chart and a property have it.
		last := name[strings.LastIndexByte(name, '.')+1:]
		if r.holds(last, value, asVariable) {
			variable := name
			if !variableName.MatchString(name) || len(name) > longName {
				variable = variableFor(r.server, pathKey(last), true)
			}
			r.add(textclean.Record(pathKey(name)), variable)
			return
		}
		text = value
	}
	if r.header(text, asText) {
		return
	}
	if parts := r.holds.inURL(text); len(parts) > 0 {
		for _, part := range parts {
			r.add(part+" in a URL", variableFor(r.server, "url", true))
		}
		return
	}
	if !r.fields(text) {
		r.token(text)
	}
}

// withDefault is the variable and the value of ${NAME:-value}, where the whole of text is one.
func withDefault(text string) (name, value string, ok bool) {
	m := refBraces.FindStringSubmatch(text)
	if m == nil || m[0] != text || m[2] == "" {
		return "", "", false
	}
	return m[1], m[2], true
}

// inConnection reports whether text is a connection string with a password in it: name=value
// several times with a blank or a semicolon between, or a user with a password and no scheme.
func (holds reading) inConnection(text string) bool {
	if dsn := userAndPassword().FindStringSubmatch(text); dsn != nil {
		return holds("password", dsn[1], asVariable)
	}
	if strings.Count(text, "=") < 2 {
		return false
	}
	found := passwordPair().FindStringSubmatch(text)
	return found != nil && somePairs().MatchString(text) && holds("password", strings.Trim(found[1], `'"`), asVariable)
}

// printed is what the command words prints where that is written in it, "" for one that
// prints something else.
func printed(words []word) string {
	if len(words) < 2 {
		return ""
	}
	program, words := filepath.Base(words[0].text), words[1:]
	for len(words) > 1 && (strings.HasPrefix(words[0].text, "-") || program == "printf" && strings.HasPrefix(words[0].text, "%")) {
		words = words[1:]
	}
	if program != "echo" && program != "printf" || len(words) != 1 {
		return ""
	}
	return strings.TrimSuffix(words[0].text, `\n`)
}

// longName is past any name of a variable that a person would copy out of a command.
const longName = 64

// form reads name=value&name=value, as it is sent to a server.
func (r *commandReader) form(text string) (found bool) {
	if strings.Contains(text, "://") || !formData().MatchString(text) {
		return false
	}
	for pair := range strings.SplitSeq(text, "&") {
		if name, value, _ := strings.Cut(pair, "="); r.holds(name, value, asParameter) {
			r.add(textclean.Record(pathKey(name))+" in a form", variableFor(r.server, pathKey(name), true))
			found = true
		}
	}
	return found
}

const ofJSON = " in JSON"

// fields reads the strings of a text in JSON, by the name each is under.
func (r *commandReader) fields(text string) (found bool) {
	if !strings.Contains(text, `"`) {
		return false
	}
	for _, field := range jsonField().FindAllStringSubmatch(text, -1) {
		if r.holds(field[1], field[2], asField) {
			r.add(textclean.Record(pathKey(field[1]))+ofJSON, variableFor(r.server, pathKey(snake(field[1])), true))
			found = true
		}
	}
	return found
}

var (
	flagName    = lazily(`^--?[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	headerFlag  = lazily(`^(?:-H|--?(?:[a-z]+-)*headers?)$`)
	settingName = lazily(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	formData    = lazily(`^[^=&\s:/?"{]+=[^&\s"]*(?:&[^=&\s"]+=[^&\s"]*)+$`)
	// headerAlone is a name that says by itself that it is a header's.
	headerAlone = lazily(`^(?:authorization|proxy_authorization|cookie|x_.+|.+_token|.*api_key)$`)
	// inCapitals is a name as the variables of the environment have it.
	inCapitals = lazily(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*$`)
	// fromInput are the flags of programs that read a password from their input.
	fromInput = lazily(`^(?:--password-stdin|--with-token|-S)$`)
	// valueAfter is a name that a program takes the value of as its next word, as `aws
	// configure set` and `npm config set` do, and npmSetting one of npm's with both.
	valueAfter = lazily(`^(?:(?://\S+:)?_(?:authToken|auth|password)|(?:\S+\.)?(?:aws_secret_access_key|aws_session_token))$`)
	npmSetting = lazily(`(?:^|:)_(authToken|auth|password)=(.*)$`)
	// passwordPair is the password of a connection string, and somePairs two of its parts.
	passwordPair = lazily(`(?i)(?:^|[;\s])(?:password|passwd|pwd|accountkey|sharedaccesskey)\s*=\s*('[^']*'|"[^"]*"|[^;\s'"]+)`)
	somePairs    = lazily(`(?:^|[;\s])[A-Za-z][\w.-]*(?: [\w.-]+)?\s*=[^;=\s]*(?:;|\s)\s*[A-Za-z][\w.-]*(?: [\w.-]+)?\s*=`)
	// userAndPassword begins user:password@tcp(host:3306)/name, and is a proxy's
	// user:password@host:3128.
	userAndPassword = lazily(`^[^\s:@/]+:([^\s@]+)@(?:(?:tcp|unix)\(|[A-Za-z0-9.-]+:[0-9]+$)`)
	jsonField       = lazily(`"([A-Za-z0-9_.-]+)"\s*:\s*"((?:[^"\\]|\\.)*)"`)
)

// passwordFlags are the flags of the programs a command has named so far that a password
// comes after, for those that do not say so by their name: -p is a port to most.
type passwordFlags struct {
	pair     bool   // curl's -u user:password
	auth     bool   // httpie's -a user:password
	attached bool   // mysql's -ppassword, with nothing between
	next     string // the flag it is the next word after
	once     bool   // no longer so once another program is named
	registry bool
	sudo     bool // whose -S reads a password from its input
}

// see takes in a word that may be the name of a program: behind sudo, timeout or
// `docker exec db`, it is not the first.
func (p *passwordFlags) see(word string) {
	if p.once && !strings.HasPrefix(word, "-") {
		// The -p of `sshpass -e ssh -p 22` is a port.
		p.next, p.once = "", false
	}
	switch filepath.Base(word) {
	case "curl":
		p.pair = true
	case "sudo":
		p.sudo = true
	case "http", "https", "xh", "xhs":
		p.auth = true
	case "mongosh", "mongo", "mongodump", "mongorestore", "mongoexport", "mongoimport":
		p.next = "-p"
	case "sqlcmd", "bcp":
		p.next = "-P"
	case "mysql", "mariadb", "mysqldump", "mariadb-dump", "mysqladmin", "mariadb-admin", "mysqlimport", "mysqlcheck":
		p.attached = true
	case "sshpass":
		p.next, p.once = "-p", true
	case "redis-cli":
		p.next = "-a"
	case "docker", "podman", "nerdctl", "helm", "skopeo", "oras":
		p.registry = true
	case "login":
		if p.registry {
			p.next = "-p"
		}
	}
}

// password is what word says a password is after, or next does, "" for flag where neither
// is one; and whether word has all of it.
func (p *passwordFlags) password(word, next string) (flag, value string, inline bool) {
	if !strings.HasPrefix(word, "-") {
		return "", "", false
	}
	if p.pair {
		flag, value, inline = strings.Cut(word, "=")
		if !inline {
			value = next
		}
		switch {
		case userFlag().MatchString(flag):
		case strings.HasPrefix(word, "-u"):
			flag, value, inline = word[:2], word[2:], true
		default:
			return "", "", false
		}
		if user, password, _ := strings.Cut(value, ":"); password == "" && givenOut(user) {
			// A service that gives out one key takes it for the user, with no password.
			return flag, user, inline
		}
		return flag, afterUser(value), inline
	}
	if p.auth && (word == "-a" || word == "--auth") {
		return word, afterUser(next), false
	}
	if value, ok := strings.CutPrefix(word, "-p"); ok && value != "" && p.attached && !aPort().MatchString(value) {
		return "-p", value, true
	}
	if value, ok := strings.CutPrefix(word, p.next); ok && p.next != "" {
		flag, p.next = p.next, ""
		if value != "" {
			return flag, value, true
		}
		return flag, next, false
	}
	return "", "", false
}

// afterUser is the password of user:password, whose user may be a reference with a colon.
func afterUser(pair string) string {
	depth := 0
	for i := range len(pair) {
		switch pair[i] {
		case '{':
			depth++
		case '}':
			depth--
		case ':':
			if depth <= 0 {
				return pair[i+1:]
			}
		}
	}
	return ""
}

var (
	userFlag = lazily(`^(?:-[a-zA-Z]*[uU]|--user|--proxy-user)$`)
	aPort    = lazily(`^[0-9.]*:?[0-9]+:[0-9]+`)
)

// word is one word of a command, and first that a command begins with it, which with piped
// reads what the one before it prints. line says that it is of a line for a shell.
type word struct {
	text               string
	first, piped, line bool
}

// commandWords is args with the lines a shell is given among them (`sh -c "…"`) taken
// apart, and those in such a line.
func commandWords(args []string) []word { return apart(asWords(args), linesInLines) }

func asWords(args []string) []word {
	words := make([]word, len(args))
	for i, arg := range args {
		words[i] = word{text: arg, first: i == 0}
	}
	return words
}

// linesInLines is how often a line may hold another before it is read as it stands.
const linesInLines = 3

func apart(words []word, within int) []word {
	if within == 0 {
		return words
	}
	var out []word
	remote := false // ssh takes a line for the shell at the other end
	for i, w := range words {
		if w.first {
			remote = false
		}
		line := i > 0 && !w.first && !gitSetting().MatchString(w.text) &&
			(shellCommand().MatchString(words[i-1].text) || remote && strings.Contains(w.text, " "))
		remote = remote || filepath.Base(w.text) == "ssh"
		if !line {
			out = append(out, w)
			continue
		}
		out = append(out, apart(splitLine(w.text), within-1)...)
	}
	return out
}

var (
	shellCommand = lazily(`^-[a-z]*c$`)
	// gitSetting is what git's -c has after it, whose keys have a dot, as no variable's
	// name does.
	gitSetting = lazily(`^[A-Za-z][A-Za-z0-9-]*\.[^\s=]+=`)
)

// fromShell stands in a word for what a shell puts there: a variable, or what a command
// answers. In the form of a reference, which is what it is to whoever asks if the value is
// written there (written).
const fromShell = "${_}"

// maxLine is as much of a line as is read: no program on Linux takes a longer argument.
const maxLine = 128 << 10

// shellLevel is a command in a line as far as it has been read, the line itself or one in it.
type shellLevel struct {
	words  []word
	text   []byte
	open   bool // a word has begun, with nothing in it yet or something
	first  bool // the next one begins a command
	piped  bool // and that one reads what the last prints
	quoted bool // in double quotes
	until  byte // what ends it, ) or `, and 0 for the line
	group  bool // no part of a word, as $(…) is: (…)
}

func (l *shellLevel) put(text ...byte) { l.text, l.open = append(l.text, text...), true }

func (l *shellLevel) end() {
	if l.open {
		l.words = append(l.words, word{text: string(l.text), first: l.first, piped: l.first && l.piped, line: true})
		l.first, l.piped = false, false
	}
	l.text, l.open = l.text[:0], false
}

// splitLine is a line for a shell as its words: the quotes and the escapes taken out, and
// fromShell where the shell puts something. The words of a command in it come after its own,
// so that a flag still has its value next to it, and so do those of what is no command: a
// comment, and the lines that a program is given to read.
func splitLine(line string) []word { return splitText(line[:min(len(line), maxLine)], true) }

// splitText is splitLine, and without commands for a line that is of none, in which a # and
// a << are as any other: one in the text of another has no end to how often.
func splitText(line string, commands bool) []word {
	levels := []*shellLevel{{first: true}}
	var inner []word
	put := 0 // how much of what the line prints stands in it a second time
	leave := func() {
		last := levels[len(levels)-1]
		last.end()
		inner = append(inner, last.words...)
		levels = levels[:len(levels)-1]
		into := levels[len(levels)-1]
		if last.group {
			into.first = true
		} else if text := printed(last.words); text != "" && put+len(text) <= mostPrinted {
			// $(echo x) is x.
			put += len(text)
			into.text = append(bytes.TrimSuffix(into.text, []byte(fromShell)), text...)
		}
	}
	documents, behind := 0, 0 // how many a program was given, and where the last one ends
	for i := 0; i < len(line); i++ {
		at, c := levels[len(levels)-1], line[i]
		enter := func(until byte, group bool) {
			levels = append(levels, &shellLevel{first: true, until: until, group: group})
		}
		switch {
		case c == '\\':
			if i++; i < len(line) && line[i] != '\n' {
				if at.quoted && strings.IndexByte("\"\\$`", line[i]) < 0 {
					at.put('\\')
				}
				at.put(line[i])
			}
		case c == '\'' && !at.quoted:
			text, _, _ := strings.Cut(line[i+1:], "'")
			at.put([]byte(text)...)
			i += len(text) + 1
		case c == '"':
			at.quoted, at.open = !at.quoted, true
		case len(levels) > 1 && c == at.until && (c == '`' || !at.quoted):
			leave()
		case c == '`':
			at.put([]byte(fromShell)...)
			enter('`', false)
		case c == '$' && strings.HasPrefix(line[i+1:], "("):
			at.put([]byte(fromShell)...)
			enter(')', false)
			i++
		case c == '$' && !at.quoted && i+1 < len(line) && (line[i+1] == '\'' || line[i+1] == '"'):
			// $'…' and $"…", whose quotes are read as any.
		case c == '$':
			length, text := variableAt(line[i:])
			at.put([]byte(text)...)
			i += length - 1
		case at.quoted:
			at.put(c)
		case c == '#' && commands && !at.open && (i == 0 || strings.IndexByte(" \t\r\n;|&()", line[i-1]) >= 0):
			comment, _, _ := strings.Cut(line[i+1:], "\n")
			inner = append(inner, linesOf(comment)...)
			i += len(comment)
		case c == '<' && commands && documents < mostDocuments && strings.HasPrefix(line[i:], "<<"):
			at.end()
			documents++
			length, from, to, end := documentAt(line, i, behind)
			if end > 0 {
				inner = append(inner, linesOf(line[from:to])...)
				behind = end
			}
			i += length - 1
		case c == ' ' || c == '\t' || c == '\r' || c == '<' || c == '>':
			at.end()
		case c == ';' || c == '|' || c == '&' || c == '\n' || c == ')':
			at.end()
			if c == '|' {
				// || is no pipe.
				at.piped = line[max(0, i-1)] != '|' && !strings.HasPrefix(line[i+1:], "|")
			}
			at.first = true
			if c == '\n' && behind > i {
				i, behind = behind-1, 0
			}
		case c == '(':
			at.end()
			// <(…) is a word of the command it stands in, and begins none.
			enter(')', i == 0 || line[i-1] != '<' && line[i-1] != '>')
		default:
			at.put(c)
		}
	}
	for len(levels) > 1 {
		leave()
	}
	levels[0].end()
	return append(levels[0].words, inner...)
}

// mostPrinted is as much of a line as is put where the command that prints it stands: one in
// another, and that in a third, would each be written out and read again.
const mostPrinted = 4 << 10

// mostDocuments is how many a line can give to programs before the next is read as the rest
// of it: the end of each is looked for in all that is left.
const mostDocuments = 64

// documentAt is the document that the << at i of line gives to a program: how much of line
// says so, where its text stands, and where what is behind it begins, which is 0 for one
// with no end. behind is where the one before it ends, which stands first.
func documentAt(line string, i, behind int) (length, from, to, end int) {
	name := documentName().FindStringSubmatch(line[i:])
	if name == nil {
		return len("<<"), 0, 0, 0
	}
	from = behind
	if from <= i {
		newline := strings.IndexByte(line[i:], '\n')
		if newline < 0 {
			return len(name[0]), 0, 0, 0
		}
		from = i + newline + 1
	}
	for at := from; at < len(line); {
		text, _, more := strings.Cut(line[at:], "\n")
		if strings.TrimLeft(text, "\t") == name[1]+name[2]+name[3] {
			return len(name[0]), from, at, at + len(text)
		}
		if !more {
			break
		}
		at += len(text) + 1
	}
	return len(name[0]), 0, 0, 0
}

// linesOf is a text of several lines as words, each line by itself: a quote that opens in
// one is often an apostrophe. One in JSON is a word as well, for its fields.
func linesOf(text string) []word {
	var out []word
	for line := range strings.SplitSeq(text, "\n") {
		if strings.Contains(line, `"`) && jsonField().MatchString(line) {
			out = append(out, word{text: line, first: true, line: true})
		}
		out = append(out, splitText(line, false)...)
	}
	return out
}

// variableAt is how much of s, which begins with a $, names a variable of the shell's, and
// what stands for it. One with a value for where it is not set, or is, stands with that,
// which is in the file; and one in a form only a client reads, ${env:NAME}, as written.
func variableAt(s string) (length int, text string) {
	if strings.HasPrefix(s, "${") {
		depth := 0
		for i := 1; i < len(s); i++ {
			switch s[i] {
			case '{':
				depth++
			case '}':
				if depth--; depth == 0 {
					ref := s[:i+1]
					if other := otherwise().FindStringSubmatch(ref); other != nil {
						return len(ref), "${" + other[1] + ":-" + other[2] + "}"
					}
					whole := func(form *regexp.Regexp) bool { return form.FindString(ref) == ref }
					if strings.Count(ref, "$") == 1 && slices.ContainsFunc([]*regexp.Regexp{refBraces, refEnvColon, refInput}, whole) {
						return len(ref), ref
					}
					return len(ref), fromShell
				}
			}
		}
		return len(s), fromShell
	}
	name := shellVariable().FindString(s)
	if name == "" {
		return 1, "$"
	}
	return len(name), fromShell
}

var (
	documentName = lazily(`^<<-?[ \t]*(?:'([^'\n]+)'|"([^"\n]+)"|\\?([A-Za-z0-9_.-]+))`)
	otherwise    = lazily(`^\$\{([A-Za-z_][A-Za-z0-9_]*):?[-=+]([^${}]+)\}$`)
)

var shellVariable = lazily(`^\$(?:[A-Za-z_][A-Za-z0-9_]*|[0-9@*#?$!-])`)

// givenOut reports whether value looks like what a service gives out, and like no word,
// path or list.
func givenOut(value string) bool {
	return issued().MatchString(value) && strings.ContainsAny(value, "0123456789") && strings.IndexFunc(value, letter) >= 0
}

var issued = lazily(`^[A-Za-z0-9_+=~-]{16,}$`)

func letter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }
