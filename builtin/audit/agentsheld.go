package audit

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Where a declaration holds a credential: in an entry of its env or headers block
// (gradeCredentials), and in the two places here, its arguments and its url.
//
// By its name, and then by what is there. A name alone failed MAX_TOKENS: 4096 and
// GOOGLE_APPLICATION_CREDENTIALS: /home/me/key.json, which hold a count and a path.
// What is there alone would miss a password, which has no shape.

// credentialNamed reports whether a variable, or with header a header, is named for
// a credential. A variable's name is read more narrowly: it can be anything, and one
// that has "key" in it is as likely a cache's prefix.
func credentialNamed(name string, header bool) bool {
	if header {
		return credname.Header(name)
	}
	return credname.Env(name) && (credname.Field(name) || keyNamed.MatchString(name) && !publicKey.MatchString(name))
}

var (
	keyNamed  = regexp.MustCompile(`(?i)(?:^|_)key$`)
	publicKey = regexp.MustCompile(`(?i)(?:public|publishable)_key$`)
)

// credentialIn reports whether value, that of an entry named name for a credential,
// can be one: not a switch, not a count of tokens, and not the path of the file it is
// kept in.
func credentialIn(name, value string) bool {
	if _, err := strconv.ParseBool(value); value == "" || err == nil {
		return false
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil && strings.Contains(strings.ToLower(name), "token") {
		return false
	}
	return !filePath.MatchString(value)
}

// filePath is a path as a configuration writes one: from the home or the working
// directory, or under one of the directories a system has. Not any / at the start,
// which one in sixty-four keys in base64 has.
var filePath = regexp.MustCompile(
	`^(?:~|\.{1,2}|\$HOME|\$\{HOME\}|/(?:Users|app|config|data|etc|home|mnt|opt|private|root|run|secrets?|srv|tmp|usr|var|workspaces?))/`)

// written reports whether value is written there, and not named by a reference to a
// variable. In any client's form: what is graded here is the value in the file, and
// whether this client reads the reference is gradeCredentials' to say.
func written(value string) bool {
	_, named := onlyReferences(value, anyRef)
	return !named
}

// inURL names what holds a credential in raw: the password before its host, the
// parameters of its query that are named for one, or anywhere else a token by its
// shape. nil for what is not a URL.
func inURL(raw string) []string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok || strings.ContainsAny(scheme, " /?#") {
		return nil
	}
	var held []string
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	if at := strings.LastIndexByte(authority, '@'); at > 0 {
		if _, password, _ := strings.Cut(authority[:at], ":"); password != "" && written(password) {
			held = append(held, "a password")
		}
	}
	_, query, _ := strings.Cut(rest, "?")
	query, _, _ = strings.Cut(query, "#")
	for pair := range strings.SplitSeq(query, "&") {
		name, value, _ := strings.Cut(pair, "=")
		if plain, err := url.QueryUnescape(value); err == nil {
			value = plain
		}
		if credname.Param(name) && written(value) && credentialIn(name, value) {
			held = append(held, textclean.Record(name))
		}
	}
	if len(held) == 0 && textclean.HasToken(raw) {
		// In its path, as a webhook has one, or before its host.
		held = append(held, "a token")
	}
	return held
}

// inArgs names what holds a credential in a program's arguments: a flag, a variable
// it is told to set (`docker run -e NAME=value`), a header, a part of a URL, or a
// word in the shape of a token. first is a name for a variable that would hold the
// first of them.
func inArgs(server string, args []string) (held []string, first string) {
	add := func(what, variable string) {
		if first == "" {
			first = variable
		}
		if !slices.Contains(held, what) {
			held = append(held, what)
		}
	}
	token := variableFor(server, "Authorization", true)
	words := shellWords(args)
	for i := 0; i < len(words); i++ {
		word := words[i]
		if strings.HasPrefix(word, "-") {
			flag, value, inline := strings.Cut(word, "=")
			if !inline && i+1 < len(words) && !strings.HasPrefix(words[i+1], "-") {
				value = words[i+1]
			}
			name := strings.ReplaceAll(strings.TrimLeft(flag, "-"), "-", "_")
			if credentialNamed(name, false) && written(value) && credentialIn(name, value) {
				add(textclean.Record(flag), variableFor(server, name, true))
				if !inline {
					i++
				}
				continue
			}
			if !inline {
				continue
			}
			word = value // --env=NAME=value, --header=Name: value
		}
		if name, value, ok := strings.Cut(word, "="); ok && variableName.MatchString(name) {
			if credentialNamed(name, false) && written(value) && credentialIn(name, value) {
				add(name, name)
				continue
			}
			word = value
		}
		if name, value, ok := strings.Cut(word, ":"); ok && variableName.MatchString(strings.ReplaceAll(name, "-", "_")) {
			value = strings.TrimSpace(value)
			if credentialNamed(name, true) && written(value) && credentialIn(name, value) && !authSchemes[strings.ToLower(value)] {
				add("the header "+name, token)
				continue
			}
		}
		if parts := inURL(word); len(parts) > 0 {
			for _, part := range parts {
				add(part+" in a URL", variableFor(server, "url", true))
			}
			continue
		}
		if textclean.HasToken(word) {
			add("a token", token)
		}
	}
	return held, first
}

// credentialsOf is inArgs for the whole line the file starts d with. The command is of
// it: some write their server there in one string.
func credentialsOf(d serverDecl) (held []string, first string) {
	return inArgs(d.name, slices.Concat(strings.Fields(d.command), launchArgs(d)))
}

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// shellWords is args with the command line a shell is given (`sh -c "…"`) taken
// apart. By its blanks and without its quotes, which is enough to see a name and
// what comes after it, but for a header in its quotes: that is one word, or its name
// and its value come apart.
func shellWords(args []string) []string {
	var words []string
	for i, a := range args {
		if i == 0 || !shellCommand.MatchString(args[i-1]) {
			words = append(words, a)
			continue
		}
		for _, w := range shellWord.FindAllString(a, -1) {
			words = append(words, strings.Trim(w, `"';`))
		}
	}
	return words
}

var shellWord = regexp.MustCompile(`["'][A-Za-z][A-Za-z0-9-]*:\s[^"']*["']|\S+`)

var shellCommand = regexp.MustCompile(`^-[a-z]*c$`)

// gradeArguments reports a credential written in a server's arguments, by where it
// stands and never by its value, as gradeHeld does.
func gradeArguments(r *agentReport, f agentFile, name string, d serverDecl) {
	held, variable := credentialsOf(d)
	if len(held) == 0 {
		return
	}
	list := strings.Join(held, ", ")
	r.Add(grpAgentServers, name, findings.Fail,
		"launched with "+list+" in its arguments, in plain text in "+shortPath(f.path)+
			" — a file every process you run can read, and `ps` shows it to everyone on the machine", refCredExposed)
	r.addFix("credential", name+" — move "+list+" out of "+shortPath(f.path),
		"Take it out of the arguments. Most servers read the same value from a variable, which their own page "+
			"names. With "+variable+" for that name, "+refer(f.client, variable, variable, false)+
			"."+whereRead(f.client)+orElse(keepInStore(f, d, []string{variable}), " ")+"Then rotate the value that sat in the file: it has been readable by every process you ran since it was written.")
}

// inHelper is inArgs for the command a client asks for the headers of d, but for the
// entries of the store that rta puts in them.
func inHelper(d serverDecl) (held []string, first string) {
	line := d.helper
	for _, e := range d.entries {
		line = strings.ReplaceAll(line, "{"+e.Key+"}", "")
	}
	return inArgs(d.name, []string{"-c", line})
}

// gradeHelper reports a credential written in the command a client asks for a remote
// server's headers.
func gradeHelper(r *agentReport, f agentFile, name string, d serverDecl) {
	held, variable := inHelper(d)
	if len(held) == 0 {
		return
	}
	list, key := strings.Join(held, ", "), entryFor(d.name, variable)
	r.Add(grpAgentServers, name, findings.Fail,
		"called with the headers of a command that holds "+list+", in plain text in "+shortPath(f.path)+
			" — a file every process you run can read, and `ps` shows it to everyone on the machine", refCredExposed)
	r.addFix("credential", name+" — move "+list+" out of the command in "+shortPath(f.path),
		"The command can read the value where no file has it. "+settingThem([]string{key}, true)+" for it, and `rta kv headers "+
			plugin.ShellWord("Authorization: Bearer {"+key+"}")+"` prints a header with it. Then rotate the value that sat "+
			"in the file: a remote server accepts it, and it has been readable since it was written.")
}

// gradeAddress reports a credential written in the url of a remote server.
func gradeAddress(r *agentReport, f agentFile, name string, d serverDecl) {
	held := inURL(d.url)
	if len(held) == 0 {
		return
	}
	list := strings.Join(held, ", ")
	r.Add(grpAgentServers, name, findings.Fail,
		"called with "+list+" in its url, in plain text in "+shortPath(f.path)+
			" — a file every process you run can read, and a url is what proxies and servers write in their logs", refCredExposed)
	r.addFix("credential", name+" — move "+list+" out of its url in "+shortPath(f.path),
		"Where the server takes the same value in a header, send it there, and keep it out of the file: for Authorization, "+
			refer(f.client, "Authorization", variableFor(d.name, "Authorization", true), true)+
			"."+whereRead(f.client)+" Then rotate the value that sat in the url: a remote server accepts it, and it may be in the logs of "+
			"everything the url went through.")
}
