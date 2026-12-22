package hook

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
)

// A payload is too large to read whole for what a tool printed or what a file
// holds, and what the call does is in the part that is read: a script with a
// long answer, a file written with its text beside its path. Only a call whose
// own command or path did not come whole says so.
func TestACallInACutPayloadIsJudgedByWhatCame(t *testing.T) {
	huge := strings.Repeat("a", MaxPayload+tailSize)
	const claude = `{"session_id":"s","cwd":"/w/app","tool_name":`
	for _, c := range []struct {
		name, cli, event, payload, want string
	}{
		{"a long answer", "claude", "PostToolUse",
			claude + `"Bash","tool_input":{"command":"set -e\ncat .env"},"tool_response":{"stdout":"` + huge + `"},"tool_use_id":"c1"}`, "secret"},
		{"a file written after its path", "claude", "PreToolUse",
			claude + `"Write","tool_input":{"file_path":"/w/app/.env","content":"` + huge + `"},"tool_use_id":"c1"}`, "secret"},
		{"a file written before its path", "claude", "PreToolUse",
			claude + `"Write","tool_input":{"content":"` + huge + `","file_path":"/w/app/.env"},"tool_use_id":"c1"}`, "partial"},
		{"a command of its own", "claude", "PreToolUse",
			claude + `"Bash","tool_input":{"command":"cat .env\n: ` + huge + `"},"tool_use_id":"c1"}`, "secret partial"},
		{"a patch", "codex", "PreToolUse",
			claude + `"apply_patch","tool_input":{"command":"*** Update File: .env\n+` + huge + `\n*** Add File: x\n"},"tool_use_id":"c1"}`, "secret partial"},
		{"another server's tool", "claude", "PreToolUse",
			claude + `"mcp__github__create_issue","tool_input":{"body":"` + huge + `"},"tool_use_id":"c1"}`, "untrusted outbound"},
		{"a page", "claude", "PostToolUse",
			claude + `"WebFetch","tool_input":{"url":"https://example.com"},"tool_response":"` + huge + `","tool_use_id":"c1"}`, "untrusted"},
		{"arguments sent as text", "copilot", "PostToolUse",
			claude + `"create","tool_input":"{\"path\":\".env\",\"file_text\":\"` + huge + `\"}"}`, "secret"},
		{"arguments of an object in an object", "antigravity", "PreToolUse",
			`{"conversationId":"s","cwd":"/w/app","toolCall":{"id":"c1","name":"run_command","args":{"CommandLine":"cat .env","Why":"` + huge + `"}}}`, "secret"},
		{"a server named before the tool that was cut off", "antigravity", "PreToolUse",
			`{"conversationId":"s","cwd":"/w/app","toolCall":{"id":"c1","name":"call_mcp_tool","args":{"ServerName":"chat","Arguments":"` +
				huge + `","ToolName":"send_message"}}}`, "untrusted partial"},
	} {
		dir, _ := isolated(t)
		receive(t, strings.NewReader(c.payload), c.cli, c.event, "--data", dir)
		events := recorded(t, dir)
		if len(events) != 1 {
			t.Errorf("%s: recorded %d events, want 1", c.name, len(events))
			continue
		}
		if e := events[0]; e.Touched != c.want || e.Subject != "" || e.Tool == "" {
			t.Errorf("%s: %s touched %q, its subject %q; want %q and no subject", c.name, e.Tool, e.Touched, e.Subject, c.want)
		}
	}
}

// Wherever a payload is cut, what is read of the input is a start of what was
// sent, an escape the cut fell inside left out of it.
func TestAnInputCutAnywhereIsAStartOfItself(t *testing.T) {
	const command = "printf \"\\t\" \\\\ é😀\n# end"
	const escaped = `printf \"\\t\" \\\\ \u00e9\ud83d\ude00\n# end`
	payload := `{"a":{"command":"no"},"tool_input":{"n":1,"command":"` + escaped + `","last":true},"b":2}`
	from := strings.Index(payload, `"command":"printf`) + len(`"command":"`)
	to := from + len(escaped)
	longest := ""
	for end := range len(payload) + 1 {
		in, cut, ok := inputStart([]byte(payload[:end]), "other|tool_input")
		got, found := stringField(in, "command")
		got = strings.TrimSuffix(got, "\ufffd")
		if !strings.HasPrefix(command, got) || len(got) < len(longest) {
			t.Fatalf("cut at %d, the command reads %q after %q", end, got, longest)
		}
		longest = got
		if whole := end > to; (whole && got != command) || (end >= from && !found) || (found && !ok) {
			t.Errorf("cut at %d (whole %v), the command reads %q, found %v", end, whole, got, found)
		}
		if inside := end >= from && end <= to; inside != (cut == "command") {
			t.Errorf("cut at %d, the field said to be cut is %q", end, cut)
		}
	}
}

// A call the record keeps no line of is still named in a rule's words.
func TestARuleNamesACallItsPayloadWasTooLargeToQuote(t *testing.T) {
	s := tellSession(t, "claude", config.HookRules{Secret: config.RuleTell})
	said := person(t, s.pre("Write", map[string]any{"file_path": ".env", "zcontent": strings.Repeat("a", MaxPayload+tailSize)}, true))
	if !strings.Contains(said, "(edit · too large to quote)") {
		t.Errorf("the person was told %q", said)
	}
	if e := s.events(activity.EventTell); len(e) != 1 || e[0].Subject != "" {
		t.Errorf("recorded %+v, want the tell with no subject", e)
	}
}
