package audit

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Declared is what one of a client's files has under a server's name: read before a
// registration is made under it, to know what that would take the place of.
type Declared struct {
	Scope aicli.Scope
	File  string
	// Server is as much of the entry as a registration can make again.
	Server aicli.Server
	// Lost names the rest, by its settings: the credentials in its env and headers
	// blocks, the headers it sends, a timeout, a list of tools.
	Lost []string
	// Off is an entry the client keeps and does not start.
	Off bool
	// Older is one in the place an older release of the client kept them, which its own
	// command writes beside (aicli.MCP.OlderKey). Over is one in a file of the user's
	// after the one that command writes in, so that what it writes is not what the client
	// goes by.
	Older, Over bool
	// Entries are the variables rta hands it from the store.
	Entries []string
	// holds names the credentials in its command line, its url or the command it asks
	// for headers, and whatever else there a command could not make again. helper is
	// the setting that command is under.
	holds  []string
	helper string
}

// Drops names what is gone once s has taken the entry's place: what no registration
// makes again, and what s has not. given are the variables and the headers a person
// named for s, whose word it is what goes in them.
func (d Declared) Drops(s aicli.Server, given ...string) []string {
	drops := slices.Clone(d.Lost)
	lose := func(name string) {
		if !slices.Contains(given, name) && !slices.Contains(drops, name) {
			drops = append(drops, name)
		}
	}
	for _, line := range d.Server.Env {
		if !slices.Contains(s.Env, line) {
			lose(variableOf(line))
		}
	}
	was, next := behind("", d.Server), behind("", s)
	for i, e := range was.entries {
		if !slices.ContainsFunc(next.entries, func(n handover.Entry) bool { return n == e || e.Variable == "" && n.Key == e.Key }) {
			lose(d.Entries[i])
		}
	}
	for _, line := range d.Server.Sent {
		if !slices.Contains(s.Sent, line) {
			lose("the header " + headerOf(line))
		}
	}
	if d.Server.Headers != s.Headers {
		d.loseHeaders(s.Headers, lose)
	}
	for _, what := range d.holds {
		if !slices.ContainsFunc(drops, func(name string) bool { return strings.HasPrefix(what, name+" in ") }) {
			drops = append(drops, what)
		}
	}
	if d.Server.Transport != "" && s.URL != "" && s.Transport != d.Server.Transport {
		drops = append(drops, "the "+d.Server.Transport+" transport")
	}
	if d.Off {
		drops = append(drops, "that it is off")
	}
	sort.Strings(drops)
	return drops
}

// loseHeaders is Drops for the command the client asks for the headers: rta's own by
// what it sets and asks for, and another, which only whoever wrote it can read, whole.
func (d Declared) loseHeaders(next string, lose func(string)) {
	set, headers, ok := handover.HeadersCall(d.Server.Headers)
	if !ok {
		if d.Server.Headers != "" {
			lose("the command of its " + d.helper)
		}
		return
	}
	nextSet, nextHeaders, _ := handover.HeadersCall(next)
	for _, line := range set {
		if !slices.Contains(nextSet, line) {
			lose(variableOf(line))
		}
	}
	for _, h := range headers {
		name, _, ok := strings.Cut(h, ":")
		if ok && !slices.ContainsFunc(nextHeaders, func(n string) bool { return strings.EqualFold(headerOf(n), name) }) {
			lose("the header " + named(name))
		}
	}
}

func headerOf(line string) string {
	name, _, _ := strings.Cut(line, ":")
	return name
}

// Runs reports whether the entry is s already, whatever else it sets.
func (d Declared) Runs(s aicli.Server) bool {
	return d.startedAs(s) && hasAll(d.Server.Env, s.Env) && hasAll(d.Server.Sent, s.Sent)
}

func hasAll(lines, of []string) bool {
	return !slices.ContainsFunc(of, func(line string) bool { return !slices.Contains(lines, line) })
}

func (d Declared) startedAs(s aicli.Server) bool {
	return d.Server.Command == s.Command && slices.Equal(d.Server.Args, s.Args) &&
		d.Server.URL == s.URL && d.Server.Headers == s.Headers && d.Server.Transport == s.Transport
}

// PutBack is the arguments of c's own command that make the entry again, nil where
// none does: the command has no place for what it is, or would have a credential on
// its line for every program on the machine to read.
func (d Declared) PutBack(c *aicli.Client, name string) []string {
	if len(d.holds) > 0 || d.Server.Command == "" && d.Server.URL == "" {
		return nil
	}
	return c.MCP.Add(d.Scope, name, d.Server)
}

// OwnServer reports whether s is what `rta mcp install` registers: rta's server, started
// here and by itself, whatever this binary is called. One that is reached through
// another program, `docker run … rta mcp serve` or `ssh host rta mcp serve`, is
// somebody's own arrangement.
func OwnServer(s aicli.Server) bool {
	d := behind("", s)
	_, fetches := fetchRunners[filepath.Base(d.command)]
	return !fetches && len(d.args) >= 2 && d.args[0] == "mcp" && d.args[1] == "serve"
}

// SameServer reports whether a and b are one server in the end, whatever rta is asked
// to hand it on the way.
func SameServer(a, b aicli.Server) bool {
	inA, inB := behind("", a), behind("", b)
	return inA.command == inB.command && slices.Equal(inA.args, inB.args) && inA.url == inB.url
}

func behind(name string, s aicli.Server) serverDecl {
	return handedOver(serverDecl{name: name, command: s.Command, args: s.Args, url: s.URL})
}

// Starts is the server s is for, as a page can show it: the command that runs in the
// end, or the address. A file somebody else wrote may have a credential in either,
// and of one that does only the beginning is shown.
func Starts(name string, s aicli.Server) string {
	d := behind(name, s)
	if d.url != "" {
		if len(inURL(d.url)) == 0 {
			return d.url
		}
		if u, err := url.Parse(d.url); err == nil && u.Host != "" && !textclean.HasToken(u.Host) {
			return u.Scheme + "://" + u.Host + "/…"
		}
		return "a remote server"
	}
	if d.command == "" {
		return "an entry with no command and no url"
	}
	inCommand, _ := inArgs(name, strings.Fields(d.command))
	if len(inCommand) > 0 {
		return "a command with " + strings.Join(inCommand, ", ") + " in it"
	}
	words := []string{plugin.ShellWord(d.command)}
	if held, _ := credentialsOf(d); len(held) > 0 {
		return words[0] + " …"
	}
	for _, arg := range d.args {
		words = append(words, plugin.ShellWord(arg))
	}
	return strings.Join(words, " ")
}

// DeclaredAs is what c's files have under name for a session in dir, the entry that
// wins over the others first, and the files of the user's own that are there and could
// not be read: a registration goes into one of those, and into no project's.
func DeclaredAs(c *aicli.Client, env aicli.Env, dir, name string) (found []Declared, unread []string) {
	if env.Home == "" || c.MCP == nil {
		return nil, nil
	}
	writes := WrittenIn(c, env)
	for _, at := range serverMaps(c, env, dir, &unread) {
		entry, ok := at.servers[name].(map[string]any)
		if !ok {
			continue
		}
		d := declaredIn(entry, c.MCP, at.older)
		d.Scope, d.File, d.Older = at.scope, at.file, at.older
		d.Over = at.scope == aicli.ScopeUser && at.file != writes
		found = append(found, d)
	}
	// Of two in one scope the later is what the client goes by (aicli.Client.Configs).
	slices.Reverse(found)
	slices.SortStableFunc(found, func(a, b Declared) int { return rank(a.Scope) - rank(b.Scope) })
	return found, unread
}

// WrittenIn is the file of the user's own that c's command writes a server in: the first
// that is there, and none that a variable names. "" while c has none.
func WrittenIn(c *aicli.Client, env aicli.Env) string {
	for _, f := range c.FilesIn(env, "") {
		if f.NoServers || f.Env != "" || f.Place == aicli.InProject {
			continue
		}
		if _, err := os.Stat(f.At); err == nil {
			return f.At
		}
	}
	return ""
}

// rank orders the scopes as the clients do, the nearest first.
func rank(s aicli.Scope) int {
	return slices.Index([]aicli.Scope{aicli.ScopeLocal, aicli.ScopeProject, aicli.ScopeUser}, s)
}

// serverMap is the servers a client reads from one place, by name.
type serverMap struct {
	scope   aicli.Scope
	file    string
	older   bool
	servers map[string]any
}

// serverMaps are the servers c reads for a session in dir, in the order it layers them.
func serverMaps(c *aicli.Client, env aicli.Env, dir string, unread *[]string) []serverMap {
	var out []serverMap
	for _, f := range c.FilesIn(env, dir) {
		if f.NoServers {
			continue
		}
		file := clientFile(c, f)
		data, err := pathin.ReadFile(file.path, maxAgentConfigBytes)
		if os.IsNotExist(err) {
			continue
		}
		tree, ok := configTree(file.path, data)
		if err != nil || !ok {
			if !file.project {
				*unread = append(*unread, file.path)
			}
			continue
		}
		doc, _ := tree.(map[string]any)
		scope := aicli.ScopeUser
		if file.project {
			scope = aicli.ScopeProject
		}
		if c.MCP.OlderKey != "" {
			out = append(out, serverMap{scope, file.path, true, typed(childAt(doc, c.MCP.OlderKey), c.MCP.Form)})
		}
		out = append(out, serverMap{scope, file.path, false, childAt(doc, c.MCP.Key)})
		if c.MCP.ByScope {
			out = append(out, serverMap{aicli.ScopeLocal, file.path, false, childMap(ownDirectory(childMap(doc, "projects"), dir), c.MCP.Key)})
		}
	}
	return out
}

// ownDirectory is what projects, the part of ~/.claude.json with an entry to a
// directory, has for dir. Claude Code keys one by the path it was started in, and a
// shell's $PWD that goes through a link (/tmp on macOS) is a different string for the
// same place.
func ownDirectory(projects map[string]any, dir string) map[string]any {
	if own, ok := projects[dir].(map[string]any); ok {
		return own
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil
	}
	return childMap(projects, resolved)
}

func childMap(m map[string]any, key string) map[string]any {
	child, _ := m[key].(map[string]any)
	return child
}

// childAt is childMap down a dotted path.
func childAt(m map[string]any, path string) map[string]any {
	for key := range strings.SplitSeq(path, ".") {
		m = childMap(m, key)
	}
	return m
}

// typed are the entries that say which form of a server they are, out of an object
// that has the client's settings beside them (aicli.MCP.OlderKey).
func typed(entries map[string]any, form aicli.Form) map[string]any {
	servers := map[string]any{}
	for name, entry := range entries {
		obj, _ := entry.(map[string]any)
		if kind := obj["type"]; kind == form.Local || kind == form.Remote {
			servers[name] = entry
		}
	}
	return servers
}

// declaredIn reads one entry, sorted into what a registration makes again and what it
// does not; older is one where an older release kept them.
func declaredIn(entry map[string]any, m *aicli.MCP, older bool) Declared {
	d := Declared{helper: m.HeadersHelper}
	d.Off, _ = m.Form.TurnedOff(entry, older)
	d.Server.URL, _ = remoteServer(entry, m.Form, true)
	d.Server.Command, d.Server.Args, _ = startedBy(entry, m.Form, true)
	for key, value := range entry {
		text, _ := value.(string)
		switch key {
		case "command", "args":
			if raw, _ := value.([]any); len(stringsOf(raw)) != len(raw) {
				d.holds = append(d.holds, "an argument that is no text")
			}
		case m.Form.EnvKey():
			d.readEnv(value)
		case m.HeadersHelper:
			d.Server.Headers = text
		case "type":
			if kind := strings.ToLower(strings.TrimSpace(text)); d.Server.URL != "" && kind != m.Form.Remote && !strings.HasSuffix(kind, "http") {
				d.Server.Transport = named(kind)
			}
		default:
			if !slices.Contains(addressKeys, key) {
				d.readOther(key, value)
			}
		}
	}
	server := behind("", d.Server)
	d.Entries = handedNames(server)
	d.readHeld(server)
	sort.Strings(d.Server.Env)
	sort.Strings(d.Server.Sent)
	return d
}

func (d *Declared) readHeld(server serverDecl) {
	inLine, _ := credentialsOf(server)
	for _, what := range inLine {
		d.holds = append(d.holds, what+" in its command line")
	}
	for _, what := range inURL(server.url) {
		d.holds = append(d.holds, what+" in its url")
	}
	server.helper, server.entries = d.Server.Headers, handover.Headers(d.Server.Headers)
	inCommand, _ := inHelper(server)
	for _, what := range inCommand {
		d.holds = append(d.holds, what+" in the command of its "+d.helper)
	}
}

// named is name as a page can show it. A file somebody else wrote may have a secret
// where a name goes, and that is not said again.
func named(name string) string {
	if handover.IsValue(name) {
		return "a token written for a name"
	}
	return name
}

func (d *Declared) readEnv(value any) {
	set, _ := value.(map[string]any)
	for name, v := range set {
		text, isText := v.(string)
		if !isText || handover.IsValue(name) || handover.IsValue(text) ||
			credentialNamed(name, false) && credentialIn(name, text) && written(text) {
			d.Lost = append(d.Lost, named(name))
			continue
		}
		d.Server.Env = append(d.Server.Env, name+"="+text)
	}
}

// readHeaders is readEnv for the headers a remote server is called with, which a client
// that asks a command for them has another place for in a registration.
func (d *Declared) readHeaders(set map[string]any) {
	for name, v := range set {
		text, isText := v.(string)
		if d.helper != "" || !isText || handover.IsValue(name) || handover.IsValue(text) ||
			credentialNamed(name, true) && credentialIn(name, text) && written(text) {
			d.Lost = append(d.Lost, "the header "+named(name))
			continue
		}
		d.Server.Sent = append(d.Server.Sent, name+": "+text)
	}
}

func (d *Declared) readOther(key string, value any) {
	set, isMap := value.(map[string]any)
	list, isList := value.([]any)
	_, isSwitch := value.(bool)
	switch {
	case slices.Contains(headerKeys, key):
		d.readHeaders(set)
	case value == nil, isMap && len(set) == 0, isList && len(list) == 0,
		// Whether it is on is Off, and all its tools is what a client writes itself.
		isSwitch && (key == "enabled" || key == "disabled"),
		key == "tools" && isList && len(list) == 1 && list[0] == "*":
	default:
		d.Lost = append(d.Lost, named(key))
	}
}

func variableOf(line string) string {
	for i := range line {
		if line[i] == '=' {
			return line[:i]
		}
	}
	return line
}
