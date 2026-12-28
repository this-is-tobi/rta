package toolcall

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// InputSchema builds the JSON Schema for a capability's declared inputs, as
// the MCP server publishes it in tools/list. profiles is the connections the
// operator configured for its namespace, and config is the operator's
// section for its plugin — the one the server's calls are filled from.
//
// Local fields are omitted: they are credentials the host resolves from its
// own environment, and putting one in a tool schema invites a model to
// supply or echo it (plugin.Field.Local).
func InputSchema(c plugin.Capability, profiles []string, config map[string]any) map[string]any {
	props := map[string]any{}
	var required []string
	// What a call sending nothing and naming no profile is refused for: the
	// operator's config and the declared defaults laid by the call's own
	// Resolve, and read by the call's own Missing, which is the question
	// Require asks. Resolve lays each input on its own, so this is, input by
	// input, what any call leaving that input out is refused for — see the
	// "required" list below for why the list has to be exactly that.
	unfilled := map[string]bool{}
	for _, f := range plugin.Missing(c, plugin.Resolve(c, plugin.Inputs{Config: config}), plugin.SurfaceMCP) {
		unfilled[f.Name] = true
	}
	for _, f := range c.Inputs {
		if f.Local {
			continue
		}
		prop := map[string]any{"description": f.Help}
		switch f.Type {
		case plugin.Path:
			// A string like any other here. Whose filesystem it names was said
			// in each path's description, a line repeated on every tool that
			// takes one; the handshake says it once for all of them
			// (internal/mcp's instructions).
			prop["type"] = "string"
		case plugin.Duration:
			prop["type"] = "string"
			// A string with a grammar, and a range that no schema keyword can
			// hold for text, so it is said in the description: a model
			// reading "timeout: string" sends 30, which is refused for its
			// missing unit, and a client enforcing the pattern catches that
			// before the round trip. The pattern stays whatever the prose
			// costs: it is the one half of this a client can enforce.
			prop["pattern"] = format.DurationPattern
			prop["description"] = strings.TrimSpace(f.Help + " (" + durationText(f) + ")")
		case plugin.Int:
			prop["type"] = "integer"
		case plugin.Bool:
			prop["type"] = "boolean"
		case plugin.Float:
			prop["type"] = "number"
		case plugin.StringSlice, plugin.SecretSlice:
			prop["type"] = "array"
			prop["items"] = map[string]any{"type": "string"}
		default:
			prop["type"] = "string"
		}
		// An agent asked to look at "the issues" from inside a project should
		// know it need not work out which repository that is. Said only where
		// this server has a checkout with remotes in it — never over HTTP, where
		// it has none (remotes.Set) — so the sentence is not a promise
		// the call then breaks. Which remote, and whether it is on the server
		// this tool reads, is the call's to find out, as Resolve does.
		if plugin.CheckoutFills(c, f) && len(remotes.Known()) > 0 {
			prop["description"] = strings.TrimSpace(f.Help + "; left out, the checkout this server runs in")
		}
		// Not an empty one: it is what a call leaving the input out gets, and
		// "" or an empty list gets it nothing — the handler reads either as it
		// reads an input nobody gave. "default": "" told an agent a value was
		// there, and, before Validate refused the pair, sat beside "required".
		// A false or a zero is a value, and is published.
		if f.Default != nil && !emptyDefault(f.Default) {
			prop["default"] = f.Default
		}
		// A closed set belongs in the schema, where a client can enforce it
		// and a model can read it: guessing "PTR" at a field that wants "ptr"
		// should not cost a round trip to find out.
		if len(f.Options) > 0 {
			if f.Type.Repeatable() {
				prop["items"] = map[string]any{"type": "string", "enum": f.Options}
			} else {
				prop["enum"] = f.Options
			}
		}
		// A declared bound belongs in the schema for the same reason a closed
		// set does. The host refuses a value outside it regardless
		// (plugin.CheckInputs), so this is not the enforcement — it is telling
		// a model the range instead of letting it find the edge by sending a
		// zero.
		if f.Type == plugin.Int || f.Type == plugin.Float {
			if f.Min != nil {
				prop["minimum"] = f.Min
			}
			if f.Max != nil {
				prop["maximum"] = f.Max
			}
		}
		props[f.Name] = prop
		// A Piped input is optional only on the CLI, which reads a pipe when
		// it is left out. There is none here, and a schema leaving it out of
		// "required" told an agent that a call without it was one the tool
		// answers — beside a description saying the value is read from
		// standard input when not given. Asked by the rule the host refuses a
		// call with, so the list published and the list held are one list.
		//
		// Which is also why an input the operator's config gives a value is
		// left out. The call is held to the list after the config has filled
		// what the agent left out (Require), so a call without it runs — and
		// the schema listed it anyway, so a client validating arguments against
		// the schema refused to send db_query {} to a server whose config names
		// the database, a call rta would have run. An input a declared default
		// fills is left out for the same reason, and both are read off what
		// Resolve lays (unfilled) rather than off each layer on its own:
		// `database: ""` in the config lays an empty text over whatever default
		// the input declares, and the call is refused for it, where a test of
		// the config key and one of the default, each alone, would have taken
		// the input off the list. What a profile fills stays required: which
		// profile a call names is the call's to say, and this is one list for
		// every call, whichever profile it names and whether that profile sets
		// the input at all. The list is sent once and still agrees with every
		// call after it because the config is resolved once, when rta starts
		// (pluginconf.Resolve in cmd/rta), and each call reads that same
		// resolution; a config read per call would need the list resent.
		if unfilled[f.Name] {
			required = append(required, f.Name)
		}
	}
	// Capability.Detailed is a real input everywhere except the schema: the
	// host injects a "detail" value, the CLI exposes --detail, and the tool
	// description copied from Capability.Description tells the model what it
	// does — while the schema published alongside offered no way to ask for
	// it. An agent could only reach the richest views in the catalogue by
	// sending an undeclared argument, which a schema-enforcing client strips.
	//
	// No "default": a boolean left out is false to a model and to the host, and
	// the key was bytes on every tool that offers the input, which is as many as
	// have a detailed view.
	if c.Detailed {
		props["detail"] = map[string]any{"type": "boolean", "description": DetailHelp}
	}
	// The one thing an agent may say about where a call goes: the *name* of a
	// connection the operator wrote in their own file. Never an address, a
	// port, a user or a credential — every one of those stays Local, absent
	// from this schema and deleted from the arguments whatever arrives.
	// An index into somebody else's list is a different kind of thing from a
	// destination, and it is the difference the whole feature rests on.
	//
	// Published only where the operator has actually configured a profile for
	// this namespace. Otherwise the schema is byte-identical to what it was
	// before profiles existed and additionalProperties:false refuses the name
	// outright — so nothing changes for anybody who has not opted in.
	//
	// **No enum**, deliberately, though the names are right here. Listing an
	// operator's whole connection inventory to an agent that has been granted
	// none of it is disclosure, and the argument for an enum — that a model
	// would otherwise guess and fail — assumes a self-service retry loop that
	// does not exist here: only a person can issue a grant, so every wrong
	// guess terminates at that person anyway, and the refusal names the exact
	// command including the string the agent supplied.
	//
	// **Required wherever it is published**, because the host refuses a call
	// that leaves it out (core.profile.required: the base connection is not
	// reachable once a namespace has profiles, so an unprofiled call cannot be
	// the one the operator's grant covered). A list that left it off told a
	// client validating against the schema that the first call on every
	// connection-backed tool, the one with no argument to send, was one the tool
	// answers, and it was refused on all of them. The property is published
	// under the condition the refusal holds under, because both ask
	// TakesProfile; the one difference is a profile written after the server
	// started, which the refusal sees at once and the schema when the tool is
	// next listed or called (internal/mcp's profileTools), which is also what
	// sends tools/list_changed.
	if TakesProfile(c, profiles) {
		props["profile"] = map[string]any{"type": "string", "description": profileHelp}
		required = append(required, "profile")
	}
	schema := map[string]any{
		"type":       "object",
		"properties": props,
		// The bridge refuses an argument it does not recognise
		// (ValidateArgs), and a schema that stayed silent about that let
		// a client discover the rule by being refused. Saying it here lets a
		// schema-enforcing client catch sys_ps {"limt": 3} before it becomes
		// a round trip, and tells every other client which half of a rejected
		// call was wrong.
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// DetailHelp is what the "detail" input says of itself, on the schema a model
// reads and in `rta explain`: one wording, so the two cannot disagree.
const DetailHelp = "full detailed view"

// profileHelp is what the "profile" input says of itself. It has to stand on
// its own: the handshake sentence about profiles is written when the server
// starts and a client that connected before the first profile was configured
// holds this tool, with the argument, and not that sentence.
const profileHelp = "the operator's connection to use: required, and a grant must name it"

// TakesProfile reports whether a call to c names a connection, and has to:
// the capability can run against one (plugin.Profilable) and the operator has
// configured at least one for its namespace, profiles being the names written
// for it.
//
// **One answer, asked by everything that depends on it.** Whether the schema
// publishes `profile`, whether it lists it as required, whether the tool's
// text and the handshake say a grant names a connection, and whether a call
// that names none is refused (core.profile.required) are one fact about a tool
// and an install, and each of them used to be a copy of this condition written
// where it was needed. Copies agree until the day somebody edits one, and then
// a client validating against the schema sends a call the host refuses, or
// the host accepts an argument the schema never offered. What differs between
// the askers is only which names they hold: the schema and the tool's text
// are written once, from what the operator had configured when the server
// started, and a call is judged against the file as it is now.
func TakesProfile(c plugin.Capability, profiles []string) bool {
	return plugin.Profilable(c) && len(profiles) > 0
}

// emptyDefault reports whether a declared default gives a call nothing: empty
// text or a list with nothing in it, typed nil included — what
// plugin.Missing counts as no value.
func emptyDefault(v any) bool {
	switch v := v.(type) {
	case string:
		return v == ""
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// durationText is how a Duration input says what it takes: the unit every
// value carries and the range it is held to, when it declares one.
func durationText(f plugin.Field) string {
	text := "with its unit, e.g. 30s, 5m"
	if bounds := f.Bounds(); bounds != "" {
		text += "; " + bounds
	}
	return text
}

// SchemaTypeName names a Field.Type the way InputSchema described it, so the
// hint matches what the schema actually says.
func SchemaTypeName(t plugin.FieldType) string {
	switch t {
	case plugin.Int:
		return "an integer"
	case plugin.Float:
		return "a number"
	case plugin.Bool:
		return "a boolean"
	case plugin.StringSlice, plugin.SecretSlice:
		return "an array of strings"
	case plugin.Duration:
		return "a string with its unit, such as 30s, 5m or 2h"
	default:
		return "a string"
	}
}
