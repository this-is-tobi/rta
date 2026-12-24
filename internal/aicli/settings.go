package aicli

import (
	"path"
	"slices"
)

// Setting is a place of a client's own settings, beside its MCP servers, where a person
// can put a credential. What its page on them says is there, and no more: a place left out
// is one nobody has read about, and a finding would only be a guess.
type Setting struct {
	// At is the keys down to it, dotted, with * for what a person names there and for
	// each of a list: "model_providers.*.http_headers".
	At    string
	Holds Holds
	// Each is what a page calls one of those that the first * is for, before its name:
	// "provider". "" for a setting there is one of, which is called by its keys.
	Each string
	// Prompts says that what a person types goes where this points, or a part of it.
	Prompts bool
	// Refs are the forms of a reference that the client expands there, as MCP.Refs has
	// them; none for one that goes by what is written, or whose page does not say.
	Refs []Ref
	// Refer is MCP.Refer for this place, nil where spelling the first of Refs is the
	// whole of it. scheme is the word that a header has before its credential, "Basic",
	// "" for none.
	Refer func(key, scheme, variable string) string
	// Stuck is what is said in its place where the client takes the value from the file
	// and from nowhere else.
	Stuck string
	// Helper is the setting whose command prints what would stand here, for a client that
	// asks one, and HelperFor the keys it does so for, none for all.
	Helper    string
	HelperFor []string
	// Prints is what a Command or a Program is run for.
	Prints Prints
	// OwnOnly says that the client goes by it in the person's file, and passes over it in
	// a project's.
	OwnOnly bool
	// Inherits reports, for Variables, whether by the settings in a file what the agent
	// runs has the environment the client was started in as well. nil for one whose does.
	Inherits func(settings any) bool
	// Note is what a person has to know of how a value gets there, "" for nothing.
	Note string
}

// Holds is what stands at a Setting.
type Holds uint8

const (
	// Variables are handed to every command the client's agent runs, by their names.
	Variables Holds = iota
	Headers
	Parameters // of the query of a URL
	Secret     // a credential by where it stands
	Address
	// Command is a line for a shell, or an object that has one as command; with args in it
	// as well, command is a program.
	Command
	// Program is a program and its arguments, in one list or as command and args.
	Program
	// Rules are what the agent may run, a list of `Tool(<command>)`.
	Rules
)

// Prints is what the output of a command is to the client.
type Prints uint8

const (
	PrintsText    Prints = iota // to be shown, or to nobody
	PrintsKey                   // a credential
	PrintsHeaders               // names of headers and their values, in JSON
)

// RunsAt reports whether a command stands at the keys in at, dotted, by the client's
// Settings.
func (c *Client) RunsAt(at string) bool {
	return slices.ContainsFunc(c.Settings, func(s Setting) bool {
		ok, _ := path.Match(s.At, at)
		return ok && (s.Holds == Command || s.Holds == Program)
	})
}
