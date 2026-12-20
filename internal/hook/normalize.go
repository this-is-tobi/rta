package hook

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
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
	// Cut says the payload is the start and the end of one too large to read
	// whole. Joined, the two can read as JSON — when both cuts fall inside one
	// long string they make a shorter one — so it is said, not guessed.
	Cut bool
}

// idLength bounds an identifier a CLI sends: a session's, a call's, a tool's
// name. Real ones are a few dozen characters; a payload that sends more is
// cut rather than allowed to fill a line.
const idLength = 200

// Normalize turns one payload of one of c's events into the event rta keeps.
// It reports false for an event c's entry does not record, and for a payload
// that names no session, which no page could place.
//
// Only the fields the entry names are read, and nothing that carries content
// is kept: a tool's output, an error's text, a reply, an edit's strings, a
// prompt past its first line. A payload that is not JSON is the start of one
// too large for the receiver to read whole, which hands over its start and its
// end: what those name — the session, the tool, the call — is still recorded,
// without a subject.
func Normalize(c CLI, event string, payload []byte, o Options) (activity.Event, bool) {
	rule, ok := c.Events[event]
	if !ok {
		return activity.Event{}, false
	}
	var top map[string]json.RawMessage
	cut := o.Cut || json.Unmarshal(payload, &top) != nil
	from := c
	if cut {
		top = scanStrings(payload, c.Fields)
	} else if other, ok := markedBy(top, c.Name); ok {
		from = other
	}
	str := func(pick func(Fields) string) string {
		for _, f := range []Fields{from.Fields, c.Fields} {
			if key := pick(f); key != "" {
				if v, ok := stringField(top, key); ok {
					return v
				}
			}
		}
		return ""
	}
	e := activity.Event{V: 1, At: o.Now, CLI: from.Name, Event: rule.Event, Outcome: rule.Outcome, Reason: rule.Reason}
	if from.Name != c.Name {
		e.Via = c.Name
	}
	e.Session = clip(str(func(f Fields) string { return f.Session }), idLength, false)
	if e.Session == "" {
		return activity.Event{}, false
	}
	e.Cwd = str(func(f Fields) string { return f.Cwd })
	e.Mode = clip(str(func(f Fields) string { return f.Mode }), idLength, false)
	e.Model = clip(str(func(f Fields) string { return f.Model }), idLength, false)
	switch rule.Event {
	case activity.EventSessionStart:
		e.History = str(func(f Fields) string { return f.History })
		e.Reason = clip(str(func(f Fields) string { return f.Source }), idLength, false)
		if o.Titles {
			e.Title = shapeText(str(func(f Fields) string { return f.InitialPrompt }), 80, false)
		}
	case activity.EventPrompt:
		if o.Titles {
			e.Title = shapeText(str(func(f Fields) string { return f.Prompt }), 80, false)
		}
	case activity.EventCall, activity.EventResult:
		e.Tool = clip(str(func(f Fields) string { return f.Tool }), idLength, false)
		e.Call = clip(str(func(f Fields) string { return f.Call }), idLength, false)
		if rule.Event == activity.EventResult && boolField(top, c.Fields.Interrupt) {
			e.Outcome = activity.OutcomeStopped
		}
		e.Millis = intField(top, c.Fields.Millis)
		e.Kind, e.Subject = describe(from, c, e.Tool, input(top, c.Fields.Input), e.Cwd, o.Home)
		if cut {
			e.Subject = ""
		}
	case activity.EventTurnEnd:
		e.History = str(func(f Fields) string { return f.History })
	case activity.EventSessionEnd:
		if reason := str(func(f Fields) string { return f.Reason }); reason != "" {
			e.Reason = clip(reason, idLength, false)
		}
	case activity.EventSubagentStart, activity.EventSubagentEnd:
		e.Agent = shapeText(str(func(f Fields) string { return f.Agent }), 80, false)
	}
	return e, true
}

// markedBy is the entry, other than the receiver's, whose mark the payload
// carries.
func markedBy(top map[string]json.RawMessage, receiver string) (CLI, bool) {
	for _, c := range CLIs() {
		if c.Name == receiver {
			continue
		}
		for _, mark := range c.Marks {
			if _, ok := top[mark]; ok {
				return c, true
			}
		}
	}
	return CLI{}, false
}

// describe is a call's kind and subject: the tool's entry in the CLI whose
// payload it is, else in the receiver's.
func describe(from, receiver CLI, tool string, in map[string]json.RawMessage, cwd, home string) (kind, subject string) {
	for _, c := range []CLI{from, receiver} {
		if c.MCPPrefix != "" && strings.HasPrefix(tool, c.MCPPrefix) {
			server, name, _ := strings.Cut(strings.TrimPrefix(tool, c.MCPPrefix), c.MCPSep)
			if name != "" {
				server += "/" + name
			}
			return activity.KindMCP, clip(server, idLength, false)
		}
	}
	spec, ok := from.Tools[tool]
	if !ok {
		spec, ok = receiver.Tools[tool]
	}
	if !ok {
		return activity.KindOther, ""
	}
	if spec.Shape == asJoined {
		var parts []string
		for _, key := range spec.Keys {
			if v, ok := stringField(in, key); ok && strings.TrimSpace(v) != "" {
				parts = append(parts, v)
			}
		}
		return spec.Kind, shapeText(strings.Join(parts, ": "), spec.Max, false)
	}
	for _, key := range spec.Keys {
		v, ok := stringField(in, key)
		if !ok {
			continue
		}
		switch spec.Shape {
		case asPath:
			return spec.Kind, shapePath(v, cwd, home, spec.Max)
		case asURL:
			return spec.Kind, shapeURL(v, spec.Max)
		}
		return spec.Kind, shapeText(v, spec.Max, spec.Lines)
	}
	return spec.Kind, ""
}

// input is a tool's arguments. Copilot CLI sends them parsed "when possible",
// and as the JSON string they arrived in when not.
func input(top map[string]json.RawMessage, key string) map[string]json.RawMessage {
	raw := top[key]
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

func stringField(m map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := m[key]
	if !ok {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func boolField(m map[string]json.RawMessage, key string) bool {
	var b bool
	return key != "" && json.Unmarshal(m[key], &b) == nil && b
}

func intField(m map[string]json.RawMessage, key string) int64 {
	var f float64
	if key == "" || json.Unmarshal(m[key], &f) != nil || f < 0 || f > 1e15 {
		return 0
	}
	return int64(f)
}

// scanStrings reads the string fields an entry names out of the start of a
// payload that was cut, which no JSON decoder takes. A field nested deeper
// with the same name could be read first; for the session, the tool and the
// call, which every CLI sends before the tool's input, that is no worse than
// losing the event.
func scanStrings(payload []byte, f Fields) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for _, key := range []string{f.Session, f.Tool, f.Call, f.Cwd, f.Mode} {
		if key == "" {
			continue
		}
		re := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `"\s*:\s*("(?:[^"\\]|\\.)*")`)
		if m := re.FindSubmatch(payload); m != nil {
			out[key] = json.RawMessage(m[1])
		}
	}
	return out
}
