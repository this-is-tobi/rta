package audit

import (
	"cmp"
	"path/filepath"
	"slices"

	"github.com/this-is-tobi/rta/internal/handover"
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
	held, _ := inArgs(d.name, launchArgs(d))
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
	slices.SortFunc(uses, func(a, b EntryUse) int {
		return cmp.Or(cmp.Compare(a.Key, b.Key), cmp.Compare(a.Server, b.Server), cmp.Compare(a.Label, b.Label))
	})
	return slices.Compact(uses)
}
