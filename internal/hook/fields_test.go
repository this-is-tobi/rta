package hook

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/aicli"
)

// nested is an entry shaped like a CLI whose payload nests the tool call in an
// object of its own and names its session two ways, as Antigravity's does.
func nested() CLI {
	return CLI{Client: aicli.Client{Name: "nested", Label: "Nested"}, Hooks: aicli.Hooks{
		Events: []aicli.Event{
			{Name: "Start", As: activity.EventSessionStart},
			{Name: "Prompt", As: activity.EventPrompt},
			{Name: "Pre", As: activity.EventCall},
			{Name: "Post", As: activity.EventResult, Outcome: activity.OutcomeOK},
			{Name: "Stop", As: activity.EventTurnEnd},
		},
		Fields: aicli.Fields{Session: "root|own", Own: "own", Tool: "call.name", Input: "call.args", Call: "call.id",
			Prompt: "last", Failure: "error"},
		Tools: []aicli.Tool{{Names: []string{"run"}, Kind: activity.KindShell, Keys: []string{"cmd"}, Max: 300, Lines: true}},
	}}
}

func normalizeJSON(t *testing.T, c CLI, event, payload string, o Options) (activity.Event, bool) {
	t.Helper()
	if o.Head == 0 && !json.Valid([]byte(payload)) {
		t.Fatalf("not JSON: %s", payload)
	}
	e, _, ok := Normalize(c, event, []byte(payload), o)
	return e, ok
}

func TestADottedKeyReadsANestedField(t *testing.T) {
	e, ok := normalizeJSON(t, nested(), "Pre",
		`{"own":"S1","call":{"id":"c1","name":"run","args":{"cmd":"ls -la"}}}`, opts())
	if !ok {
		t.Fatal("not recorded")
	}
	if e.Session != "S1" || e.Tool != "run" || e.Call != "c1" || e.Kind != activity.KindShell || e.Subject != "ls -la" {
		t.Errorf("got %+v", e)
	}
}

// A nested field of the wrong type is a field the payload does not have: the
// event is still recorded, without what the field would have said.
func TestANestedFieldOfTheWrongTypeIsAbsent(t *testing.T) {
	for _, payload := range []string{
		`{"own":"S1","call":"run"}`,
		`{"own":"S1","call":["run"]}`,
		`{"own":"S1","call":{"name":"run","args":["ls"]}}`,
		`{"own":"S1","call":{"name":7,"args":"ls"}}`,
	} {
		e, ok := normalizeJSON(t, nested(), "Pre", payload, opts())
		if !ok || e.Session != "S1" || e.Subject != "" {
			t.Errorf("%s: got %+v, %v", payload, e, ok)
		}
	}
}

func TestAlternativeKeysTakeTheFirstPresent(t *testing.T) {
	for _, tc := range []struct{ payload, want string }{
		{`{"root":"R","own":"S"}`, "R"},
		{`{"own":"S"}`, "S"},
		{`{"root":"","own":"S"}`, "S"},
		{`{"root":7,"own":"S"}`, "S"},
	} {
		e, ok := normalizeJSON(t, nested(), "Pre", tc.payload, opts())
		if !ok || e.Session != tc.want {
			t.Errorf("%s: session %q, %v; want %q", tc.payload, e.Session, ok, tc.want)
		}
	}
}

// A CLI that says a call failed only by sending its error decides the
// outcome by whether it sent one, and the error's text is never kept.
func TestAFailureFieldDecidesTheOutcome(t *testing.T) {
	for _, tc := range []struct{ payload, want string }{
		{`{"own":"S","call":{"id":"c","name":"run"},"error":""}`, activity.OutcomeOK},
		{`{"own":"S","call":{"id":"c","name":"run"}}`, activity.OutcomeOK},
		{`{"own":"S","call":{"id":"c","name":"run"},"error":"exit 1: SECRET"}`, activity.OutcomeFailed},
	} {
		e, ok := normalizeJSON(t, nested(), "Post", tc.payload, opts())
		if !ok || e.Outcome != tc.want {
			t.Errorf("%s: outcome %q, %v; want %q", tc.payload, e.Outcome, ok, tc.want)
		}
		line, _ := json.Marshal(e)
		if strings.Contains(string(line), "SECRET") {
			t.Errorf("the error's text was kept: %s", line)
		}
	}
}

// A subagent's payload names the conversation it belongs to as its session,
// as Codex and Claude Code report a subagent's calls under the parent's
// session. Its calls are the session's; its own start and stop are a
// subagent's; its prompt is what the agent asked of it, not what the person
// asked, and is not recorded.
func TestASubagentPayloadIsRecordedUnderItsRoot(t *testing.T) {
	c := nested()
	sub := func(rest string) string { return `{"root":"R","own":"S"` + rest + `}` }
	for _, tc := range []struct {
		event, payload, want string
	}{
		{"Pre", sub(`,"call":{"id":"c","name":"run","args":{"cmd":"go test"}}`), activity.EventCall},
		{"Start", sub(""), activity.EventSubagentStart},
		{"Stop", sub(""), activity.EventSubagentEnd},
	} {
		e, ok := normalizeJSON(t, c, tc.event, tc.payload, opts())
		if !ok || e.Session != "R" || e.Event != tc.want {
			t.Errorf("%s: got %+v, %v; want %s under R", tc.event, e, ok, tc.want)
		}
	}
	if e, ok := normalizeJSON(t, c, "Prompt", sub(`,"last":"look in the cache"`), opts()); ok {
		t.Errorf("a subagent's prompt was recorded: %+v", e)
	}
	// At the top, the conversation is its own root.
	top := `{"root":"R","own":"R","last":"fix the build"}`
	if e, ok := normalizeJSON(t, c, "Start", top, opts()); !ok || e.Event != activity.EventSessionStart {
		t.Errorf("a top-level start: %+v, %v", e, ok)
	}
	if e, ok := normalizeJSON(t, c, "Prompt", top, opts()); !ok || e.Event != activity.EventPrompt || e.Title != "fix the build" {
		t.Errorf("a top-level prompt: %+v, %v", e, ok)
	}
}

// A payload too large to read whole still names its session, its tool and its
// call when they sit in a nested object before the part that was cut.
func TestACutPayloadReadsADottedKey(t *testing.T) {
	head := `{"root":"R","own":"S","call":{"id":"c9","name":"run","args":{"cmd":"` + strings.Repeat("x", 64)
	o := opts()
	o.Head = len(head)
	e, ok := normalizeJSON(t, nested(), "Pre", head, o)
	if !ok || e.Session != "R" || e.Tool != "run" || e.Call != "c9" || e.Subject != "" {
		t.Errorf("got %+v, %v", e, ok)
	}
}
