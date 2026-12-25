package audit

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A server started through `rta kv exec`, which hands it entries of the secret
// store, is declared as an rta: `rta kv exec API_TOKEN=api-token -- npx server`.
// Everything here asks what a declaration starts, and read as written the answer
// was wrong both ways. The unpinned npx behind the `--` was not seen, and a server
// that has nothing to do with rta counted as an rta registered with the client.

// handedOver is d as the server it starts once rta has handed that its entries:
// command and args are the server's own, and before is what the file has in front
// of them, for a fix that has to write the whole line. Wrapped more than once, it
// is the innermost.
//
// Not behind a program that fetches what it runs. `npx kv exec key -- server` is the
// package kv, whatever its words say, and taken off it would be the one thing in the
// file that nobody grades.
func handedOver(d serverDecl) serverDecl {
	for {
		entries, command, ok := handover.Exec(d.args)
		if _, fetches := fetchRunners[filepath.Base(d.command)]; !ok || fetches {
			return d
		}
		d.through = orElse(d.through, d.command)
		d.before = append(d.before, d.args[:len(d.args)-len(command)+1]...)
		d.entries = append(d.entries, entries...)
		d.command, d.args = command[0], command[1:]
	}
}

// launchArgs are the arguments the file starts d with, rta's own words among them,
// but for the entries it is handed: in API_TOKEN=api-token stands a name.
func launchArgs(d serverDecl) []string {
	args := slices.DeleteFunc(slices.Clone(d.before), func(word string) bool {
		e, ok := handover.ParseEntry(word)
		return ok && slices.Contains(d.entries, e)
	})
	return append(args, d.args...)
}

// quotable reports whether the arguments the file starts d with can be shown: none
// of them holds a credential.
func quotable(d serverDecl) bool {
	held, _ := credentialsOf(d)
	return len(held) == 0 && !slices.ContainsFunc(d.entries, func(e handover.Entry) bool { return handover.IsValue(e.Key) })
}

// EntryUse is an entry of the secret store that a client has rta hand to one of
// its MCP servers, in the server's environment or in the headers it is called with.
type EntryUse struct {
	Key string
	// Server is the name the server is declared under, and Label names the client
	// as a Registration's does: "Claude Code", "Cursor (this project)".
	Server, Label string
	// Header is one for a header of a remote server, which starts without it.
	Header bool
	// Project is one a file under the working directory declares. Such a file can
	// be somebody else's, and what it names nobody here may have chosen.
	Project bool
}

// EntryUses are the entries the clients' servers are handed, for this home
// directory and this working directory, by key and then by server. A file that
// cannot be read names none: whether it can be is what `rta audit clients` says. So
// does a word that is a secret and not the name of one, which would end up on every
// page that lists these.
func EntryUses(home, wd string) []EntryUse {
	var uses []EntryUse
	for _, f := range agentFiles(home, wd) {
		servers, _ := serversIn(f)
		for _, d := range servers {
			for _, e := range d.entries {
				if !handover.IsValue(e.Key) {
					uses = append(uses, EntryUse{Key: e.Key, Server: d.name, Label: f.label, Header: d.url != "", Project: f.project})
				}
			}
		}
	}
	inorder.By(uses, func(a, b EntryUse) int {
		return cmp.Or(cmp.Compare(a.Key, b.Key), cmp.Compare(a.Server, b.Server), cmp.Compare(a.Label, b.Label))
	})
	return slices.Compact(uses)
}

// gradeEntries reports a value that a declaration has where rta takes the name of
// an entry: API_TOKEN=api-token reads like an assignment, and this is what somebody
// writes who takes it for one. The server does not start, and the value is in the
// file.
func gradeEntries(r *agentReport, f agentFile, name string, d serverDecl) {
	var values, variables []string
	for _, e := range d.entries {
		if handover.IsValue(e.Key) {
			values = append(values, orElse(e.Variable, "an entry"))
			variables = append(variables, orElse(e.Variable, variableFor(d.name, "Authorization", true)))
		}
	}
	if len(values) == 0 {
		return
	}
	list, keys := strings.Join(values, ", "), entriesFor(d.name, variables)
	r.Add(grpAgentServers, name, findings.Fail,
		"has rta hand it a value for "+list+", where rta takes the name of an entry, in plain text in "+shortPath(f.path)+
			" — a file every process you run can read", refCredExposed)
	r.addFix("credential", name+" — name the entry in "+shortPath(f.path)+" and not its value",
		"rta takes the name an entry has in the store. "+settingThem(keys, true)+" for the value, and "+
			format.And(keys)+" is what goes in the file where the value stands. Then rotate the value that sat there: "+
			"it has been readable by every process you ran since it was written.")
}

// entryFor is a name in the store for the value of variable, one of server's: the
// variable's as kv writes one, after the server's own where it does not begin with
// it, since API_TOKEN is what half of them call theirs.
func entryFor(server, variable string) string {
	key, of := strings.Trim(plainName(variable), "-"), strings.Trim(plainName(server), "-")
	if of == "" || strings.HasPrefix(key, of+"-") {
		return key
	}
	return of + "-" + key
}

// entriesFor is entryFor for each of variables, no two alike: TOKEN and SVC_TOKEN of
// svc would both be svc-token, and the second value be kept in place of the first.
func entriesFor(server string, variables []string) []string {
	keys := make([]string, 0, len(variables))
	for _, v := range variables {
		key := entryFor(server, v)
		for n := 2; slices.Contains(keys, key); n++ {
			key = entryFor(server, v) + "-" + strconv.Itoa(n)
		}
		keys = append(keys, key)
	}
	return keys
}

// keepInStore is the other way out of a value in a file, which works with every
// client: the store holds it, and rta hands it to the server as it starts.
//
// For an rta among the clients' servers it is another: what that one reads is named
// in its profiles, and the passphrase of the store cannot come out of the store.
//
// The declaration is written out whole, but for a command line that holds a
// credential of its own, which is not repeated.
func keepInStore(f agentFile, d serverDecl, variables []string) string {
	if launchesRta(d) {
		return " What a connection of its own needs can stay in the store: a profile names it as `kv:<name>`. "
	}
	keys, words := entriesFor(d.name, variables), make([]string, len(variables))
	for i, v := range variables {
		words[i] = v + "=" + keys[i]
		if _, ok := handover.ParseEntry(words[i]); !ok {
			return ""
		}
	}
	how := storeFirst(keys, true) + "with this in the file rta starts the server with it:\n\n  "
	if !quotable(d) {
		return how + plugin.ShellWord(rtaPath()) + " kv exec " + strings.Join(words, " ") + " -- <its command, without the value>\n\n"
	}
	// One that is started so already is handed one more entry by the same rta.
	program, before := d.program(), d.before
	if len(before) == 0 {
		program, before = rtaPath(), []string{"kv", "exec", "--", d.command}
		if !f.client.MCP.Form.OneList {
			how += f.setting("command", program) + f.between() + "\n  "
		}
	}
	at := slices.Index(before, "--")
	how += f.arguments(program, slices.Concat(before[:at], words, before[at:], d.args)) + "\n\n"
	if moved := paths.Moved(); len(moved) > 0 {
		how += "Its " + f.client.MCP.Form.EnvKey() + " block then says where rta keeps its files here, `" + strings.Join(moved, "` and `") +
			"`: a client may not pass on what your shell sets. "
	}
	return how
}

// headersFromStore is keepInStore for the headers of a remote server, "" for a
// client that asks no command for them and that nobody can hand one (startedWith). One
// that asks a command already goes on asking it for the headers it has now.
func headersFromStore(f agentFile, d serverDecl, names []string) string {
	helper := f.client.MCP.HeadersHelper
	variables, headers := make([]string, len(names)), make([]string, len(names))
	for i, name := range names {
		variables[i] = variableFor(d.name, name, true)
	}
	keys := entriesFor(d.name, variables)
	if helper == "" {
		return startedWith(f.client, keys, variables)
	}
	for i, name := range names {
		value := "{" + keys[i] + "}"
		if scheme, _, ok := strings.Cut(strings.TrimSpace(d.headers[name]), " "); ok && authSchemes[strings.ToLower(scheme)] {
			value = scheme + " " + value
		}
		headers[i] = plugin.ShellWord(name + ": " + value)
	}
	how, also := storeFirst(keys, true)+"with this in the file "+f.client.Label+" asks rta for the header:\n\n  ", ""
	line, more := handover.AddHeaders(d.helper, headers...)
	if held, _ := inHelper(d); !more || len(held) > 0 || !quotable(d) {
		line = HeadersLine(rtaPath(), headers)
		if d.helper != "" {
			also = inPlaceOfOne
		}
	}
	return how + f.setting(helper, line) + "\n\n" + also
}

// inPlaceOfOne is said of a command for headers where there is one already.
const inPlaceOfOne = "It takes the place of the command that is there now: the headers that one prints have to be in it as well. "

// startedWith is headersFromStore for a client that reads what a header names in the
// environment of a server of its own, which a person can start again with the entries in
// it. The store asks that person for its passphrase, so no other program has to be able
// to read them.
func startedWith(c *aicli.Client, keys, variables []string) string {
	if len(c.MCP.Restart) == 0 {
		return ""
	}
	return launchedWith(c, keys, variables, "with that reference in the file this starts ")
}

// launchedWith is the command that starts c with the entries in keys as variables, and
// this what a fix says of it; "" for no variable, or one twice.
func launchedWith(c *aicli.Client, keys, variables []string, this string) string {
	words := make([]string, len(keys))
	for i, key := range keys {
		if slices.Contains(variables[:i], variables[i]) {
			return ""
		}
		words[i] = variables[i] + "=" + key
	}
	if len(keys) == 0 {
		return ""
	}
	return storeFirst(keys, false) + this + c.Label + " with it:\n\n  rta kv exec " + strings.Join(words, " ") + " -- " + c.Launch() + "\n\n"
}

// HeadersLine is the command a client asks for the headers of a remote server, rta
// being the path of this binary and headers each a word for a shell.
func HeadersLine(rta string, headers []string) string {
	return strings.Join(slices.Concat(movedWords(), []string{plugin.ShellWord(rta), "kv headers"}, headers), " ")
}

// movedWords are what goes before a command for a shell so that rta finds its files.
func movedWords() []string {
	words := paths.Moved()
	for i, moved := range words {
		name, value, _ := strings.Cut(moved, "=")
		words[i] = name + "=" + plugin.ShellWord(value)
	}
	return words
}

// asProgram is the program and the arguments that have rta do what words say, where there is
// no shell to set a variable in front of them.
func asProgram(words ...string) []string {
	program := []string{rtaPath()}
	if moved := paths.Moved(); len(moved) > 0 {
		program = slices.Concat([]string{"/usr/bin/env"}, moved, program)
	}
	return append(program, words...)
}

// rtaPath is rta as a client's file names it: by its path, since a client started
// from a dock or a menu has a PATH that is not the shell's.
func rtaPath() string {
	path, err := paths.Executable()
	if err != nil {
		return "rta"
	}
	return path
}

// storeFirst begins the advice of all three: the commands that put the values in the
// store, each of which asks for its own, exposed for what a program reads by itself.
func storeFirst(keys []string, exposed bool) string {
	return "\n\nOr keep it in the store, and in no file and no shell. " + settingThem(keys, exposed) + " for the value, and "
}

func settingThem(keys []string, exposed bool) string {
	sets := make([]string, len(keys))
	for i, key := range keys {
		sets[i] = "`" + storeCall(key, exposed) + "`"
	}
	return strings.Join(sets, " and ") + format.Plural(len(keys), " asks", " ask")
}

// storeCall is the command that puts a value in the store, and with exposed where
// programs can read it.
func storeCall(key string, exposed bool) string {
	args := []plugin.Arg{{Name: "key", Value: key, Positional: true}}
	if exposed {
		args = append(args, plugin.Arg{Name: "expose", Value: true})
	}
	return plugin.SurfaceCLI.Call("kv.set", args...)
}
