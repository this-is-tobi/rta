package hook

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/aicli"
)

// Options are what normalising a payload needs besides the payload.
type Options struct {
	// Now is the time on rta's clock, which is the event's: the CLIs' own
	// timestamps differ in format and are not all sent.
	Now time.Time
	// Home is the person's home directory, for showing a path as ~/….
	Home string
	// Titles keeps a prompt's first line; `rta hook install
	// --no-prompt-titles` installs hooks that keep only the fact of a prompt.
	Titles bool
	// Head is how much of the payload is the start of one too large to read
	// whole, the rest being its end; 0 for a payload that is whole. Joined, the
	// two can read as JSON — when both cuts fall inside one long string they
	// make a shorter one — so it is said, not guessed.
	Head int
}

// idLength bounds an identifier a CLI sends.
const idLength = aicli.MaxID

// Normalize turns one payload of one of c's events into the event rta keeps.
// It reports false for an event c's entry does not record, and for a payload
// that names no session, which no page could place.
//
// Only the fields the entry names are read, and nothing that carries content
// is kept: a tool's output, an error's text, a reply, an edit's strings, a
// prompt past its first line. A payload that is not JSON is the start of one
// too large for the receiver to read whole, which hands over its start and its
// end: what those name — the session, the tool, the call — is still recorded,
// without a subject, and judged by what came of its input (inputStart).
//
// Beside the event comes the call as it was sent, for the rules to judge:
// whole, where the event keeps a line of it.
func Normalize(c CLI, event string, payload []byte, o Options) (activity.Event, Sent, bool) {
	rule, ok := c.Event(event)
	if !ok {
		return activity.Event{}, Sent{}, false
	}
	var sent Sent
	var top map[string]json.RawMessage
	cut := o.Head > 0 || json.Unmarshal(payload, &top) != nil
	from := c
	if cut {
		top = scanStrings(payload, c.Fields)
	} else if other, ok := markedBy(top, c.Name); ok {
		from = other
	}
	str := func(pick func(aicli.Fields) string) string {
		for _, f := range []aicli.Fields{from.Fields, c.Fields} {
			if key := pick(f); key != "" {
				if v, ok := stringField(top, key); ok {
					return v
				}
			}
		}
		return ""
	}
	e := activity.Event{V: 1, At: o.Now, CLI: from.Name, Event: rule.As, Outcome: rule.Outcome, Reason: rule.Reason}
	if from.Name != c.Name {
		e.Via = c.Name
	}
	e.Session = clip(str(func(f aicli.Fields) string { return f.Session }), idLength, false)
	if e.Session == "" {
		return activity.Event{}, Sent{}, false
	}
	// A subagent's payload, filed under the conversation it belongs to, as
	// Claude Code and Codex file a subagent's calls under the parent session:
	// its calls are that session's, and its own start and stop are a
	// subagent's, not a second start of the session or the end of its turn.
	// Its prompt is what the agent asked of it, and a page that lists what the
	// person asked would list it as theirs.
	if own := clip(str(func(f aicli.Fields) string { return f.Own }), idLength, false); own != "" && own != e.Session {
		switch e.Event {
		case activity.EventSessionStart:
			e.Event = activity.EventSubagentStart
		case activity.EventTurnEnd:
			e.Event = activity.EventSubagentEnd
		case activity.EventPrompt:
			return activity.Event{}, Sent{}, false
		}
	}
	e.Cwd = str(func(f aicli.Fields) string { return f.Cwd })
	e.Mode = clip(str(func(f aicli.Fields) string { return f.Mode }), idLength, false)
	e.Model = clip(str(func(f aicli.Fields) string { return f.Model }), idLength, false)
	switch e.Event {
	case activity.EventSessionStart:
		e.History = str(func(f aicli.Fields) string { return f.History })
		e.Reason = clip(str(func(f aicli.Fields) string { return f.Source }), idLength, false)
		if o.Titles {
			e.Title = shapeText(str(func(f aicli.Fields) string { return f.InitialPrompt }), 80, false)
		}
	case activity.EventPrompt:
		if o.Titles {
			e.Title = shapeText(str(func(f aicli.Fields) string { return f.Prompt }), 80, false)
		}
	case activity.EventCall, activity.EventResult:
		tool := str(func(f aicli.Fields) string { return f.Tool })
		e.Tool = clip(tool, idLength, false)
		e.Call = clip(str(func(f aicli.Fields) string { return f.Call }), idLength, false)
		if rule.As == activity.EventResult {
			switch {
			case boolField(top, c.Fields.Interrupt):
				e.Outcome = activity.OutcomeStopped
			case str(func(f aicli.Fields) string { return f.Failure }) != "":
				e.Outcome = activity.OutcomeFailed
			}
		}
		e.Millis = intField(top, c.Fields.Millis)
		if cut {
			e.Kind, sent = describeStart(from, c, tool, payload[:cmp.Or(o.Head, len(payload))], e.Cwd, o.Home)
		} else {
			e.Kind, e.Subject, sent = describe(from, c, tool, input(top, c.Fields.Input), e.Cwd, o.Home)
		}
	case activity.EventTurnEnd:
		e.History = str(func(f aicli.Fields) string { return f.History })
		if slices.Contains(from.Cancels, str(func(f aicli.Fields) string { return f.Reason })) {
			e.Reason = activity.ReasonInterrupt
		}
		if str(func(f aicli.Fields) string { return f.Failure }) != "" {
			e.Outcome = activity.OutcomeFailed
		}
	case activity.EventSessionEnd:
		if reason := str(func(f aicli.Fields) string { return f.Reason }); reason != "" {
			e.Reason = clip(reason, idLength, false)
		}
	case activity.EventSubagentStart, activity.EventSubagentEnd:
		e.Agent = shapeText(str(func(f aicli.Fields) string { return f.Agent }), 80, false)
	}
	return e, sent, true
}

// markedBy is the entry, other than the receiver's, whose mark the payload
// carries.
func markedBy(top map[string]json.RawMessage, receiver string) (CLI, bool) {
	for _, c := range aicli.Clients() {
		if c.Hooks == nil || c.Name == receiver {
			continue
		}
		for _, mark := range c.Hooks.Marks {
			if _, ok := top[mark]; ok {
				return withCode(c), true
			}
		}
	}
	return CLI{}, false
}

// describe is a call's kind, its subject, and the call whole: the tool's entry
// in the CLI whose payload it is, else in the receiver's.
func describe(from, receiver CLI, tool string, in map[string]json.RawMessage, cwd, home string) (kind, subject string, sent Sent) {
	for _, c := range []CLI{from, receiver} {
		if c.MCPPrefix != "" && strings.HasPrefix(tool, c.MCPPrefix) {
			server, name, _ := strings.Cut(strings.TrimPrefix(tool, c.MCPPrefix), c.MCPSep)
			if name != "" {
				server += "/" + name
			}
			return activity.KindMCP, clip(server, idLength, false), sentOf(activity.KindMCP, server)
		}
	}
	spec := toolOf(from, receiver, tool)
	if spec.Kind == "" {
		return activity.KindOther, "", Sent{}
	}
	if spec.Shape == aicli.AsJoined || spec.Shape == aicli.AsMCP {
		var parts []string
		for _, key := range spec.Keys {
			if v, ok := stringField(in, key); ok && strings.TrimSpace(v) != "" {
				parts = append(parts, v)
			}
		}
		sep := ": "
		if spec.Shape == aicli.AsMCP {
			sep = "/"
		}
		whole := strings.Join(parts, sep)
		return spec.Kind, shapeText(whole, spec.Max, false), sentOf(spec.Kind, whole)
	}
	for _, key := range spec.Keys {
		v, ok := stringField(in, key)
		if !ok {
			continue
		}
		switch spec.Shape {
		case aicli.AsPath:
			return spec.Kind, shapePath(v, cwd, home, spec.Max), sentOf(spec.Kind, v)
		case aicli.AsPatch:
			files, more := patchFiles(v)
			return spec.Kind, shapePatch(files, cwd, home, spec.Max), Sent{kind: spec.Kind, files: files, short: more}
		case aicli.AsURL:
			return spec.Kind, shapeURL(v, spec.Max), sentOf(spec.Kind, v)
		}
		return spec.Kind, shapeText(v, spec.Max, spec.Lines), sentOf(spec.Kind, v)
	}
	return spec.Kind, "", Sent{kind: spec.Kind}
}

// describeStart is describe for the start of a payload too large to read
// whole: no subject, and a call that says it is short when what names it did
// not come, or not whole. Of a file written, that is its path, whatever became
// of its text.
func describeStart(from, receiver CLI, tool string, head []byte, cwd, home string) (kind string, sent Sent) {
	in, last, _ := inputStart(head, receiver.Fields.Input)
	kind, _, sent = describe(from, receiver, tool, in, cwd, home)
	spec := toolOf(from, receiver, tool)
	sent.short = sent.short || (sent.text == "" && len(sent.files) == 0) || slices.Contains(spec.Keys, last) ||
		spec.Shape == aicli.AsMCP && slices.ContainsFunc(spec.Keys, func(key string) bool { return in[key] == nil })
	return kind, sent
}

// toolOf is a tool's entry in the CLI whose payload it is, else in the
// receiver's; the zero one when neither has one.
func toolOf(from, receiver CLI, tool string) aicli.Tool {
	if spec, ok := from.Tool(tool); ok {
		return spec
	}
	spec, _ := receiver.Tool(tool)
	return spec
}

// input is a tool's arguments. Copilot CLI sends them parsed "when possible",
// and as the JSON string they arrived in when not.
func input(top map[string]json.RawMessage, key string) map[string]json.RawMessage {
	raw, _ := rawField(top, key)
	var in map[string]json.RawMessage
	if json.Unmarshal(raw, &in) == nil {
		return in
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && json.Unmarshal([]byte(text), &in) == nil {
		return in
	}
	return nil
}

// stringField is the string at key (aicli.Fields): of its alternatives, the first
// that holds a non-empty string, else the first that holds an empty one. A
// value of another type is no value: an id a CLI sends as a number is not one
// rta can place.
func stringField(m map[string]json.RawMessage, key string) (string, bool) {
	found := false
	for rest := key; rest != ""; {
		var alt string
		alt, rest, _ = strings.Cut(rest, "|")
		raw, ok := field(m, alt)
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) != nil {
			continue
		}
		if s != "" {
			return s, true
		}
		found = true
	}
	return "", found
}

// rawField is the value at key (aicli.Fields): the first of its alternatives the
// payload holds.
func rawField(m map[string]json.RawMessage, key string) (json.RawMessage, bool) {
	for rest := key; rest != ""; {
		var alt string
		alt, rest, _ = strings.Cut(rest, "|")
		if raw, ok := field(m, alt); ok {
			return raw, true
		}
	}
	return nil, false
}

// field is the value at one dotted path: a step into a value that is not an
// object is a path the payload does not hold.
func field(m map[string]json.RawMessage, path string) (json.RawMessage, bool) {
	head, rest, nested := strings.Cut(path, ".")
	raw, ok := m[head]
	if !ok || !nested {
		return raw, ok
	}
	var inner map[string]json.RawMessage
	if json.Unmarshal(raw, &inner) != nil {
		return nil, false
	}
	return field(inner, rest)
}

func boolField(m map[string]json.RawMessage, key string) bool {
	var b bool
	raw, ok := rawField(m, key)
	return ok && json.Unmarshal(raw, &b) == nil && b
}

func intField(m map[string]json.RawMessage, key string) int64 {
	var f float64
	raw, ok := rawField(m, key)
	if !ok || json.Unmarshal(raw, &f) != nil || f < 0 || f > 1e15 {
		return 0
	}
	return int64(f)
}

// scanStrings reads the string fields an entry names out of the start of a
// payload that was cut, which no JSON decoder takes. A field nested deeper
// with the same name could be read first; for the session, the tool and the
// call, which every CLI sends before the tool's input, that is no worse than
// losing the event. A dotted key is looked for after its object opens, and
// handed back nested the way the payload held it; a path deeper than one
// object is not looked for.
func scanStrings(payload []byte, f aicli.Fields) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	objects := map[string]map[string]json.RawMessage{}
	for _, key := range []string{f.Session, f.Own, f.Tool, f.Call, f.Cwd, f.Mode} {
		for rest := key; rest != ""; {
			var alt string
			alt, rest, _ = strings.Cut(rest, "|")
			head, name, dotted := strings.Cut(alt, ".")
			if strings.Contains(name, ".") {
				continue
			}
			from := payload
			if dotted {
				open := regexp.MustCompile(`"` + regexp.QuoteMeta(head) + `"\s*:\s*\{`).FindIndex(payload)
				if open == nil {
					continue
				}
				from = payload[open[1]:]
			} else {
				name = alt
			}
			m := regexp.MustCompile(`"` + regexp.QuoteMeta(name) + `"\s*:\s*("(?:[^"\\]|\\.)*")`).FindSubmatch(from)
			switch {
			case m == nil:
			case dotted:
				if objects[head] == nil {
					objects[head] = map[string]json.RawMessage{}
				}
				objects[head][name] = m[1]
			default:
				out[alt] = m[1]
			}
		}
	}
	for head, fields := range objects {
		if b, err := json.Marshal(fields); err == nil {
			out[head] = b
		}
	}
	return out
}
