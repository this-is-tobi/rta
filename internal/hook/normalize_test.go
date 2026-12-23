package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/activity"
)

const (
	claudeSession  = "7f3a2b1c-1111-2222-3333-444455556666"
	claudeHistory  = "/home/u/.claude/projects/-w-rta/" + claudeSession + ".jsonl"
	copilotSession = "c0p1-aaaa-bbbb"
)

var now = time.Date(2026, time.December, 20, 10, 0, 0, 0, time.UTC)

func opts() Options { return Options{Now: now, Home: "/home/u", Titles: true} }

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustFind(t *testing.T, name string) CLI {
	t.Helper()
	c, ok := Find(name)
	if !ok {
		t.Fatalf("no table entry %q", name)
	}
	return c
}

func TestClaudeEventsBecomeActivity(t *testing.T) {
	c := mustFind(t, "claude")
	base := activity.Event{V: 1, At: now, CLI: "claude", Session: claudeSession, Cwd: "/w/rta", Mode: "default"}
	with := func(set func(*activity.Event)) activity.Event { e := base; set(&e); return e }
	bash := "PGPASSWORD=*** psql -h db -c 'select 1' (+1 more line)"
	for _, tc := range []struct {
		file, event string
		want        activity.Event
	}{
		{"session-start.json", "SessionStart", with(func(e *activity.Event) {
			e.Event, e.Model, e.History, e.Reason = activity.EventSessionStart, "claude-opus-5-5", claudeHistory, "startup"
		})},
		{"prompt.json", "UserPromptSubmit", with(func(e *activity.Event) {
			e.Event, e.Title = activity.EventPrompt, "fix the failing hook test, the token is ***"
		})},
		{"pre-bash.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "Bash", activity.KindShell, bash, "toolu_01ABC"
		})},
		{"post-bash.json", "PostToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventResult, "Bash", activity.KindShell, bash, "toolu_01ABC"
			e.Outcome, e.Millis = activity.OutcomeOK, 4200
		})},
		{"post-failure.json", "PostToolUseFailure", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventResult, "Bash", activity.KindShell, "go test ./...", "toolu_01ABD"
			e.Outcome = activity.OutcomeFailed
		})},
		{"post-interrupted.json", "PostToolUseFailure", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventResult, "Bash", activity.KindShell, "sleep 600", "toolu_01ABE"
			e.Outcome = activity.OutcomeStopped
		})},
		{"pre-read.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "Read", activity.KindRead, "internal/app/hook.go", "toolu_02"
		})},
		{"pre-edit-home.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "Edit", activity.KindEdit, "~/notes.md", "toolu_03"
		})},
		{"pre-webfetch.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "WebFetch", activity.KindWeb, "https://docs.example.com/a/b", "toolu_04"
		})},
		{"pre-websearch.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "WebSearch", activity.KindWeb, "golang o_append atomic writes", "toolu_05"
		})},
		{"pre-grep.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "Grep", activity.KindSearch, "func Receive", "toolu_06"
		})},
		{"pre-agent.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "Agent", activity.KindAgent, "Explore: find the hook code", "toolu_07"
		})},
		{"pre-mcp.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "mcp__rta__kv_get", activity.KindMCP, "rta/kv_get", "toolu_08"
		})},
		{"pre-other.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Call = activity.EventCall, "TodoWrite", activity.KindOther, "toolu_09"
		})},
		{"stop.json", "Stop", with(func(e *activity.Event) { e.Event, e.History = activity.EventTurnEnd, claudeHistory })},
		{"stop-failure.json", "StopFailure", with(func(e *activity.Event) {
			e.Event, e.History, e.Outcome = activity.EventTurnEnd, claudeHistory, activity.OutcomeFailed
		})},
		{"interrupt.json", "Interrupt", with(func(e *activity.Event) {
			e.Event, e.History, e.Reason = activity.EventTurnEnd, claudeHistory, activity.ReasonInterrupt
		})},
		{"session-end.json", "SessionEnd", with(func(e *activity.Event) { e.Event, e.Reason = activity.EventSessionEnd, "prompt_input_exit" })},
		{"subagent-start.json", "SubagentStart", with(func(e *activity.Event) { e.Event, e.Agent = activity.EventSubagentStart, "Explore" })},
		{"subagent-stop.json", "SubagentStop", with(func(e *activity.Event) { e.Event, e.Agent = activity.EventSubagentEnd, "Explore" })},
		{"bypass.json", "PreToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = activity.EventCall, "Bash", activity.KindShell, "rm -rf build", "toolu_10"
			e.Mode = "bypassPermissions"
		})},
	} {
		got, _, ok := Normalize(c, tc.event, fixture(t, "claude/"+tc.file), opts())
		if !ok {
			t.Errorf("%s: not recorded", tc.file)
			continue
		}
		if got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.file, got, tc.want)
		}
	}
}

func TestCopilotEventsBecomeActivity(t *testing.T) {
	c := mustFind(t, "copilot")
	base := activity.Event{V: 1, At: now, CLI: "copilot", Session: copilotSession, Cwd: "/w/homelab"}
	with := func(set func(*activity.Event)) activity.Event { e := base; set(&e); return e }
	for _, tc := range []struct {
		file, event string
		want        activity.Event
	}{
		{"session-start.json", "SessionStart", with(func(e *activity.Event) {
			e.Event, e.Reason, e.Title = activity.EventSessionStart, "new", "deploy the chart"
		})},
		{"prompt.json", "UserPromptSubmit", with(func(e *activity.Event) { e.Event, e.Title = activity.EventPrompt, "list the pods in prod" })},
		{"post-bash.json", "PostToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Outcome = activity.EventResult, "Bash", activity.KindShell, "kubectl get pods", activity.OutcomeOK
		})},
		{"post-view.json", "PostToolUse", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Outcome = activity.EventResult, "Read", activity.KindRead, "values.yaml", activity.OutcomeOK
		})},
		{"post-failure.json", "PostToolUseFailure", with(func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Outcome = activity.EventResult, "Bash", activity.KindShell, "helm upgrade x ./chart", activity.OutcomeFailed
		})},
		{"stop.json", "Stop", with(func(e *activity.Event) {
			e.Event, e.History = activity.EventTurnEnd, "/home/u/.copilot/session-state/c0p1.jsonl"
		})},
		{"subagent-stop.json", "SubagentStop", with(func(e *activity.Event) { e.Event, e.Agent = activity.EventSubagentEnd, "task" })},
		{"session-end.json", "SessionEnd", with(func(e *activity.Event) { e.Event, e.Reason = activity.EventSessionEnd, "complete" })},
	} {
		got, _, ok := Normalize(c, tc.event, fixture(t, "copilot/"+tc.file), opts())
		if !ok {
			t.Errorf("%s: not recorded", tc.file)
			continue
		}
		if got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.file, got, tc.want)
		}
	}
}

const (
	codexSession = "019b2f4e-7c1a-7d33-9e0f-5a8b6c2d1e40"
	codexHistory = "/home/u/.codex/sessions/2026/12/20/rollout-2026-12-20T10-00-00-" + codexSession + ".jsonl"
)

// Codex reports a command that failed as it reports one that worked, so its
// results say only that the call ended.
func TestCodexEventsBecomeActivity(t *testing.T) {
	c := mustFind(t, "codex")
	base := activity.Event{V: 1, At: now, CLI: "codex", Session: codexSession, Cwd: "/workspace/project",
		Model: "gpt-5.5", Mode: "default"}
	with := func(set func(*activity.Event)) activity.Event { e := base; set(&e); return e }
	call := func(event, tool, kind, subject string) func(*activity.Event) {
		return func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = event, tool, kind, subject, "call_01"
		}
	}
	ended := func(tool, kind, subject string) func(*activity.Event) {
		return func(e *activity.Event) {
			call(activity.EventResult, tool, kind, subject)(e)
			e.Outcome = activity.OutcomeEnded
		}
	}
	for _, tc := range []struct {
		file, event string
		want        activity.Event
	}{
		{"session-start.json", "SessionStart", with(func(e *activity.Event) {
			e.Event, e.History, e.Reason = activity.EventSessionStart, codexHistory, "startup"
		})},
		{"session-start-bypass.json", "SessionStart", with(func(e *activity.Event) {
			e.Event, e.History, e.Reason, e.Mode = activity.EventSessionStart, codexHistory, "resume", "bypassPermissions"
		})},
		{"prompt.json", "UserPromptSubmit", with(func(e *activity.Event) { e.Event, e.Title = activity.EventPrompt, "Fix the failing unit test" })},
		{"pre-bash.json", "PreToolUse", with(call(activity.EventCall, "Bash", activity.KindShell, "npm test"))},
		{"post-bash.json", "PostToolUse", with(ended("Bash", activity.KindShell, "npm test"))},
		{"pre-patch.json", "PreToolUse", with(call(activity.EventCall, "apply_patch", activity.KindEdit,
			"docs/notes.md, src/app.ts, ~/old.txt, src/a.ts, src/b.ts"))},
		{"pre-mcp.json", "PreToolUse", with(call(activity.EventCall, "mcp__rta__kv_get", activity.KindMCP, "rta/kv_get"))},
		{"post-mcp.json", "PostToolUse", with(ended("mcp__rta__kv_get", activity.KindMCP, "rta/kv_get"))},
		{"pre-spawn.json", "PreToolUse", with(call(activity.EventCall, "spawn_agent", activity.KindAgent, "reviewer"))},
		{"pre-plan.json", "PreToolUse", with(call(activity.EventCall, "update_plan", activity.KindOther, ""))},
		{"stop.json", "Stop", with(func(e *activity.Event) { e.Event, e.History = activity.EventTurnEnd, codexHistory })},
		{"interrupt.json", "Interrupt", with(func(e *activity.Event) {
			e.Event, e.History, e.Reason = activity.EventTurnEnd, codexHistory, activity.ReasonInterrupt
		})},
		{"session-end.json", "SessionEnd", with(func(e *activity.Event) { e.Event, e.Reason, e.Mode = activity.EventSessionEnd, "other", "" })},
		{"subagent-start.json", "SubagentStart", with(func(e *activity.Event) { e.Event, e.Agent = activity.EventSubagentStart, "reviewer" })},
		{"subagent-stop.json", "SubagentStop", with(func(e *activity.Event) { e.Event, e.Agent = activity.EventSubagentEnd, "reviewer" })},
	} {
		got, _, ok := Normalize(c, tc.event, fixture(t, "codex/"+tc.file), opts())
		if !ok {
			t.Errorf("%s: not recorded", tc.file)
			continue
		}
		if got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.file, got, tc.want)
		}
	}
}

// apply_patch's subject is the files its patch names, read from the patch's
// header lines alone: no line of an edit is read.
func TestAPatchNamesItsPaths(t *testing.T) {
	long := strings.Repeat("a", 120)
	full := long + ", " + long + "b, " + long + "c"
	for _, tc := range []struct{ name, patch, want string }{
		{"each file once, in order, whatever the line ends",
			"*** Begin Patch\r\n*** Update File: a.go\r\n+x\r\n*** Update File: a.go\r\n*** Add File: /w/b.go\r\n*** End Patch",
			"a.go, b.go"},
		{"lines of an edit that only look like headers",
			"*** Begin Patch\n*** Add File: c.go\n+*** Add File: SECRET.go\n*** Update File: d.go\n *** Delete File: SECRET.go\n*** End Patch",
			"c.go, d.go"},
		{"a header with no path", "*** Add File: \n*** Delete File:  e.go ", "e.go"},
		{"no patch at all", "echo hi", ""},
		{"more files than the subject holds",
			"*** Add File: " + long + "\n*** Add File: " + long + "b\n*** Add File: " + long + "c\n*** Add File: d.go\n",
			full[:299] + "…"},
	} {
		files, _ := patchFiles(tc.patch)
		if got := shapePatch(files, "/w", "/home/u", 300); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

const (
	agySession = "ec33ebf9-0cba-4100-8142-c61503f6c587"
	agyHistory = "/home/u/.gemini/antigravity-cli/brain/" + agySession + "/.system_generated/logs/transcript.jsonl"
)

func TestAntigravityEventsBecomeActivity(t *testing.T) {
	c := mustFind(t, "antigravity")
	base := activity.Event{V: 1, At: now, CLI: "antigravity", Session: agySession, Cwd: "/workspace/project",
		Model: "gemini-3.6-flash-medium"}
	with := func(set func(*activity.Event)) activity.Event { e := base; set(&e); return e }
	call := func(event, tool, kind, subject string) func(*activity.Event) {
		return func(e *activity.Event) {
			e.Event, e.Tool, e.Kind, e.Subject, e.Call = event, tool, kind, subject, "toolu_01"
		}
	}
	for _, tc := range []struct {
		file, event string
		want        activity.Event
	}{
		{"session-start.json", "SessionStart", with(func(e *activity.Event) { e.Event, e.History = activity.EventSessionStart, agyHistory })},
		{"prompt.json", "PreInvocation", with(func(e *activity.Event) {
			e.Event, e.Title, e.Reason = activity.EventPrompt, "Fix the failing unit test", activity.ReasonEachCall
		})},
		{"pre-run-command.json", "PreToolUse", with(call(activity.EventCall, "run_command", activity.KindShell, "npm test"))},
		{"post-run-command.json", "PostToolUse", with(func(e *activity.Event) {
			call(activity.EventResult, "run_command", activity.KindShell, "npm test")(e)
			e.Outcome = activity.OutcomeOK
		})},
		{"post-failure.json", "PostToolUse", with(func(e *activity.Event) {
			call(activity.EventResult, "run_command", activity.KindShell, "npm run build")(e)
			e.Outcome = activity.OutcomeFailed
		})},
		{"pre-read-file.json", "PreToolUse", with(call(activity.EventCall, "read_file", activity.KindRead, "src/app.ts"))},
		{"pre-edit-file.json", "PreToolUse", with(call(activity.EventCall, "edit_file", activity.KindEdit, "src/app.ts"))},
		{"pre-write-file-home.json", "PreToolUse", with(call(activity.EventCall, "write_file", activity.KindEdit, "~/notes.md"))},
		{"pre-search-web.json", "PreToolUse", with(call(activity.EventCall, "search_web", activity.KindWeb, "golang o_append atomic writes"))},
		{"pre-call-mcp.json", "PreToolUse", with(call(activity.EventCall, "call_mcp_tool", activity.KindMCP, "rta/kv_get"))},
		{"pre-mcp-eager.json", "PreToolUse", with(call(activity.EventCall, "mcp_github_list_issues", activity.KindMCP, "github/list_issues"))},
		{"pre-subagent.json", "PreToolUse", with(call(activity.EventCall, "invoke_subagent", activity.KindAgent, ""))},
		{"pre-other.json", "PreToolUse", with(call(activity.EventCall, "manage_task", activity.KindOther, ""))},
		{"stop.json", "Stop", with(func(e *activity.Event) { e.Event, e.History = activity.EventTurnEnd, agyHistory })},
		{"stop-canceled.json", "Stop", with(func(e *activity.Event) {
			e.Event, e.History, e.Reason = activity.EventTurnEnd, agyHistory, activity.ReasonInterrupt
		})},
		{"stop-error.json", "Stop", with(func(e *activity.Event) {
			e.Event, e.History, e.Outcome = activity.EventTurnEnd, agyHistory, activity.OutcomeFailed
		})},
		// A subagent's payloads, filed under the conversation it belongs to.
		{"subagent-start.json", "SessionStart", with(func(e *activity.Event) { e.Event = activity.EventSubagentStart })},
		{"subagent-call.json", "PreToolUse", with(call(activity.EventCall, "run_command", activity.KindShell, "go vet ./..."))},
		{"subagent-stop.json", "Stop", with(func(e *activity.Event) { e.Event = activity.EventSubagentEnd })},
	} {
		got, _, ok := Normalize(c, tc.event, fixture(t, "antigravity/"+tc.file), opts())
		if !ok {
			t.Errorf("%s: not recorded", tc.file)
			continue
		}
		if got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.file, got, tc.want)
		}
	}
}

// A tool goes by a name of its own in each CLI, and by an older one in a release
// still in use. A name rta does not know is recorded as some other call with
// nothing of what it did, which no page can tell from a call that did nothing.
func TestAToolIsReadByTheNameEachCLIGivesIt(t *testing.T) {
	for _, tc := range []struct{ cli, event, tool, input, kind, subject string }{
		{"claude", "PreToolUse", "MultiEdit", `{"file_path":"/w/a.go","edits":[{"new_string":"SECRET"}]}`, activity.KindEdit, "a.go"},
		{"claude", "PreToolUse", "NotebookEdit", `{"notebook_path":"/w/a.ipynb"}`, activity.KindEdit, "a.ipynb"},
		{"claude", "PreToolUse", "Glob", `{"pattern":"**/*.go"}`, activity.KindSearch, "**/*.go"},
		{"claude", "PreToolUse", "Task", `{"subagent_type":"Explore","description":"find it"}`, activity.KindAgent, "Explore: find it"},
		{"copilot", "PostToolUse", "bash", `{"command":"cd /w\nmake\nls"}`, activity.KindShell, "make (+1 line before, 1 after)"},
		{"copilot", "PostToolUse", "view", `{"path":"/w/a.go"}`, activity.KindRead, "a.go"},
		{"copilot", "PostToolUse", "edit", `{"path":"/w/a.go"}`, activity.KindEdit, "a.go"},
		{"copilot", "PostToolUse", "create", `{"path":"/w/a.go"}`, activity.KindEdit, "a.go"},
		{"copilot", "PostToolUse", "grep", `{"pattern":"func main"}`, activity.KindSearch, "func main"},
		{"copilot", "PostToolUse", "glob", `{"pattern":"**/*.go"}`, activity.KindSearch, "**/*.go"},
		{"copilot", "PostToolUse", "web_fetch", `{"url":"https://example.com/a?key=b"}`, activity.KindWeb, "https://example.com/a"},
		{"copilot", "PostToolUse", "task", `{"agent_type":"explore","description":"find it"}`, activity.KindAgent, "explore: find it"},
		{"antigravity", "PreToolUse", "run_command", `{"CommandLine":"cd /w\nmake\nls"}`, activity.KindShell, "make (+1 line before, 1 after)"},
		{"antigravity", "PreToolUse", "list_resources", `{"ServerName":"github"}`, activity.KindMCP, "github"},
		{"antigravity", "PreToolUse", "read_resource", `{"ServerName":"github","Uri":"repo://a"}`, activity.KindMCP, "github"},
	} {
		payload := `{"session_id":"s","cwd":"/w","tool_name":"` + tc.tool + `","tool_input":` + tc.input + `}`
		if tc.cli == "antigravity" {
			payload = `{"conversationId":"s","cwd":"/w","toolCall":{"name":"` + tc.tool + `","args":` + tc.input + `}}`
		}
		e, ok := normalizeJSON(t, mustFind(t, tc.cli), tc.event, payload, opts())
		if !ok || e.Tool != tc.tool || e.Kind != tc.kind || e.Subject != tc.subject {
			t.Errorf("%s of %s is recorded (%v) as %s %q, want %s %q", tc.tool, tc.cli, ok, e.Kind, e.Subject, tc.kind, tc.subject)
		}
	}
}

func TestAnUnmappedEventIsNotRecorded(t *testing.T) {
	if _, _, ok := Normalize(mustFind(t, "antigravity"), "PostInvocation", fixture(t, "antigravity/post-invocation.json"), opts()); ok {
		t.Error("Antigravity's PostInvocation was recorded")
	}
	if _, _, ok := Normalize(mustFind(t, "codex"), "PreCompact", fixture(t, "codex/pre-compact.json"), opts()); ok {
		t.Error("Codex's PreCompact was recorded")
	}
	if _, _, ok := Normalize(mustFind(t, "claude"), "Notification", fixture(t, "claude/notification.json"), opts()); ok {
		t.Error("Claude Code's Notification was recorded")
	}
	if _, _, ok := Normalize(mustFind(t, "copilot"), "PreCompact", fixture(t, "copilot/pre-compact.json"), opts()); ok {
		t.Error("Copilot CLI's PreCompact was recorded")
	}
	// Copilot CLI's call hook denies the call when it fails, so rta never
	// installs it, and a payload for it is not recorded either.
	if _, _, ok := Normalize(mustFind(t, "copilot"), "PreToolUse", fixture(t, "copilot/post-bash.json"), opts()); ok {
		t.Error("Copilot CLI's PreToolUse was recorded")
	}
}

// What a payload carries that is content — a tool's output, an error's text, a
// reply, a prompt past its first line, an edit's strings — is in no field.
func TestNothingThatCarriesContentIsKept(t *testing.T) {
	for _, dir := range []string{"claude", "copilot", "grok", "antigravity", "codex"} {
		entries, err := os.ReadDir(filepath.Join("testdata", dir))
		if err != nil {
			t.Fatal(err)
		}
		// Grok Build's payloads arrive at Claude Code's hook.
		name := dir
		if dir == "grok" {
			name = "claude"
		}
		receiver := mustFind(t, name)
		for _, entry := range entries {
			data := fixture(t, dir+"/"+entry.Name())
			var top struct {
				Event string `json:"hook_event_name"`
				Camel string `json:"hookEventName"`
			}
			if err := json.Unmarshal(data, &top); err != nil {
				t.Fatal(err)
			}
			e, _, ok := Normalize(receiver, top.Event+top.Camel, data, opts())
			if !ok {
				continue
			}
			line, _ := json.Marshal(e)
			if strings.Contains(string(line), "SECRET") || strings.Contains(string(line), "s3cret") {
				t.Errorf("%s/%s keeps content: %s", dir, entry.Name(), line)
			}
		}
	}
}

func TestASubjectIsMaskedThenOneLineThenCut(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2", 9)
	command := strings.Repeat("a", 290) + " " + token + " tail\nsecond line\nthird"
	got := shapeText(command, 300, true)
	if strings.Contains(got, "ghp_") || strings.Contains(got, "a1B2") {
		t.Fatalf("part of a token straddling the cut is kept: %q", got)
	}
	if !strings.HasSuffix(got, " (+2 more lines)") || strings.Contains(got, "\n") {
		t.Fatalf("not one line saying how many more: %q", got)
	}
}

// The line kept is the first that says anything: a script that opens with a line
// of blanks is not kept as those, and a last one that is empty is no line more.
func TestASubjectIsTheFirstLineThatSaysAnything(t *testing.T) {
	for script, want := range map[string]string{
		"\n  \n\t\ngo test ./...":       "go test ./...",
		"  \r\n  go vet\r\ngo test\r\n": "  go vet (+1 more line)",
		"go vet\n  \n":                  "go vet",
		"go vet\n\ngo test":             "go vet (+2 more lines)",
		" \n\t\n":                       "",
		"":                              "",
	} {
		if got := shapeText(script, 300, true); got != want {
			t.Errorf("%q is kept as %q, want %q", script, got, want)
		}
	}
}

// Of a script the line kept is the first that does something: what only sets the
// stage for it, a directory gone to, an option of the shell, a variable, a comment,
// says nothing of what ran. It is passed over only where that is sure, and the count
// says how many lines stood before the one kept.
func TestASubjectIsTheFirstLineThatDoesSomething(t *testing.T) {
	for script, want := range map[string]string{
		"set -e\ngo test ./...":                                     "go test ./... (+1 line before)",
		"cd /w/app\ngo vet ./...\ngo test ./...":                    "go vet ./... (+1 line before, 1 after)",
		"#!/bin/sh\n# Build it.\nset -euo pipefail\n\nmake\nls\nls": "make (+4 lines before, 2 after)",
		"\n\nS=/tmp/x\ncd $S && set -x;\nmake":                      "make (+2 lines before)",
		"cd /w && \\\n  go test ./...":                              "go test ./... (+1 line before)",
		"cd /w &&\r\ngo test ./...\r\n":                             "go test ./... (+1 line before)",
		"export GOFLAGS=-count=1 X=\"a b\"\ngo test ./...":          "go test ./... (+1 line before)",
		"# PATH=/x is set by make\nmake":                            "make (+1 line before)",
		"PATH=/w/bin:$PATH\nexport GIT_SSH=/w/x\ngit push":          "git push (+2 lines before)",
		"cd /w # the project\nmake":                                 "make (+1 line before)",

		// Nothing in it does more, so it is known by its first line.
		"cd /w\nS=/tmp/x\n# done": "cd /w (+2 more lines)",
		"# only a note":           "# only a note",

		// Each does more than set the stage, or may, or the next line is not a
		// command: a quote left open, a here-document, a line that goes on.
		"cd /w && make\nls":      "cd /w && make (+1 more line)",
		"X=$(cat .env)\nls":      "X=$(cat .env) (+1 more line)",
		"X='a\nrm -rf b'\nls":    "X='a (+2 more lines)",
		"X=\"a\nrm -rf b\"\nls":  "X=\"a (+2 more lines)",
		"cd /w <<A\nrm -rf b\nA": "cd /w <<A (+2 more lines)",
		"cd /w \\\n  x":          "cd /w \\ (+1 more line)",
		"cd /w ||\nexit 1":       "cd /w || (+1 more line)",
		"cd /w && # \\\nmake":    "make (+1 line before)",
		"cd `cat x`\nls":         "cd `cat x` (+1 more line)",
	} {
		if got := shapeText(script, 300, true); got != want {
			t.Errorf("%q is kept as %q, want %q", script, got, want)
		}
	}
	if got := shapeText("set -e\nfix the test", 80, false); got != "set -e" {
		t.Errorf("a prompt's title is %q, want its first line whatever it says", got)
	}
}

// Finding the line that does something reads no more of a script than the start
// of one: the hook runs on every call, and Copilot CLI waits for it.
func TestTheLineThatDoesSomethingIsLookedForInAScriptsStart(t *testing.T) {
	far := strings.Repeat("A=1\n", setupLines) + "make"
	if got, want := shapeText(far, 300, true), fmt.Sprintf("A=1 (+%d more lines)", setupLines); got != want {
		t.Errorf("kept %q, want %q: nothing past the lines looked at", got, want)
	}
	if got := shapeText(far[len("A=1\n"):], 300, true); !strings.HasPrefix(got, "make (") {
		t.Errorf("kept %q, want the last line looked at", got)
	}
	long := "A=" + strings.Repeat("a", setupLength)
	if got := shapeText(long+"\nmake", 300, true); !strings.HasPrefix(got, "A=aaa") {
		t.Errorf("kept %q, want a line too long to look through", got[:min(len(got), 40)])
	}
}

// What the count says is no part of the line for whoever reads it again, whichever
// way it is worded.
func TestTheCountOfLinesIsReadBack(t *testing.T) {
	for _, script := range []string{"make", "make\nls", "make\nls\nls", "cd /w\nmake", "cd /w\ncd /x\nmake", "cd /w\nmake\nls", "cd /w\n#\nmake\nls\nls"} {
		subject := shapeText(script, 300, true)
		if kept, count := cutCount(subject); kept != "make" || kept+count != subject {
			t.Errorf("%q read back as %q and %q", subject, kept, count)
		}
		if KeptInPart(subject) != strings.Contains(script, "\n") || Program(subject) != "make" || Doing(subject) != subject {
			t.Errorf("%q: in part %v, program %q, doing %q", subject, KeptInPart(subject), Program(subject), Doing(subject))
		}
	}
}

// A one-line command of a megabyte is masked in a window of its start, not
// whole: the hook runs on every call, and Copilot CLI waits for it.
func TestALargeOneLineCommandIsMaskedInAWindow(t *testing.T) {
	command := "PGPASSWORD=x psql " + strings.Repeat("word ", 200_000) + "ghp_" + strings.Repeat("a1B2", 9)
	got := shapeText(command, 300, true)
	if !strings.HasPrefix(got, "PGPASSWORD=*** psql word") || !strings.HasSuffix(got, "…") {
		t.Fatalf("got %q", got[:min(len(got), 80)])
	}
	if n := len([]rune(got)); n > 300 {
		t.Fatalf("%d runes kept, the most is 300", n)
	}
}

// A path and an address are of any length too, and are masked and cut as a
// command is: each ends its window where one of its own parts does, so that a
// credential the window would split leaves no stub of itself.
func TestALargePathOrAddressIsMaskedInAWindow(t *testing.T) {
	const most = 32 << 20
	token := "gh" + "p_" + strings.Repeat("a1B2", 9)
	long := strings.Repeat("a/", 2<<20)
	for name, shape := range map[string]func() string{
		"a path":     func() string { return shapePath("/srv/"+token+"/"+long, "/w", "/home/u", 300) },
		"an address": func() string { return shapeURL("https://example.com/"+token+"/"+long, 300) },
		"a patch":    func() string { return shapePatch([]string{"/srv/" + token + "/" + long}, "/w", "/home/u", 300) },
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got := shape()
		runtime.ReadMemStats(&after)
		if strings.Contains(got, token[:8]) || !strings.HasSuffix(got, "…") || len([]rune(got)) > 300 {
			t.Errorf("%s: kept as %q", name, got[:min(len(got), 80)])
		}
		if n := after.TotalAlloc - before.TotalAlloc; n > most {
			t.Errorf("%s: %d bytes allocated, want at most %d", name, n, most)
		}
	}
	// A long credential is masked to a few characters, which brings the end of
	// the window, and the start of the one it splits, into what is kept.
	for end := range len(token) {
		first := "gh" + "p_" + strings.Repeat("a1B2", 2000)[:300*utf8.UTFMax+window-len("/srv/ghp_/")-end]
		if got := shapePath("/srv/"+first+"/"+token+"/x", "/w", "/home/u", 300); got != "/srv/***/…" {
			t.Fatalf("cut %d characters into a credential, a path is kept as %q", end, got[:min(len(got), 80)])
		}
	}
}

func TestASubjectWithAnEscapeOrBadUTF8StaysOneLine(t *testing.T) {
	for _, s := range []string{"echo \x1b[31mred\x1b[0m \xff\xfe\nrm -rf /", "a\r\nb", "\n\nlast"} {
		got := shapeText(s, 300, true)
		if strings.ContainsAny(got, "\n") {
			t.Errorf("%q became %q, more than one line", s, got)
		}
	}
	e, _, ok := Normalize(mustFind(t, "claude"), "PreToolUse",
		[]byte(`{"session_id":"s","cwd":"/w","tool_name":"Read","tool_input":{"file_path":"/w/a\nb.go"}}`), opts())
	if !ok || strings.Contains(e.Subject, "\n") {
		t.Fatalf("a path with a newline: %+v", e)
	}
}

func TestAPathIsShownRelativeToTheSession(t *testing.T) {
	for _, tc := range []struct{ path, cwd, want string }{
		{"/w/rta/a.go", "/w/rta", "a.go"},
		{"/w/rta", "/w/rta", "."},
		{"/w/rtax/a.go", "/w/rta", "/w/rtax/a.go"},
		{"/home/u/.zshrc", "/w/rta", "~/.zshrc"},
		{"/etc/hosts", "/w/rta", "/etc/hosts"},
		{"relative/a.go", "/w/rta", "relative/a.go"},
	} {
		if got := shapePath(tc.path, tc.cwd, "/home/u", 300); got != tc.want {
			t.Errorf("%s from %s is %q, want %q", tc.path, tc.cwd, got, tc.want)
		}
	}
}

func TestAURLKeepsOnlySchemeHostAndPath(t *testing.T) {
	for in, want := range map[string]string{
		"https://user:pw@docs.example.com/a/b?token=abc#frag": "https://docs.example.com/a/b",
		"http://example.com": "http://example.com",
		"https://h.example/hooks/ghp_" + strings.Repeat("a1B2", 9): "https://h.example/hooks/***",
		"not a url, really": "not a url, really",
	} {
		if got := shapeURL(in, 100); got != want {
			t.Errorf("%q is %q, want %q", in, got, want)
		}
	}
}

func TestPromptTitlesCanBeLeftOut(t *testing.T) {
	o := opts()
	o.Titles = false
	e, _, ok := Normalize(mustFind(t, "claude"), "UserPromptSubmit", fixture(t, "claude/prompt.json"), o)
	if !ok || e.Event != activity.EventPrompt || e.Title != "" {
		t.Fatalf("got %+v, want the prompt recorded without its title", e)
	}
	e, _, _ = Normalize(mustFind(t, "copilot"), "SessionStart", fixture(t, "copilot/session-start.json"), o)
	if e.Title != "" {
		t.Fatalf("Copilot's initial prompt was kept: %+v", e)
	}
}

func TestAGrokPayloadAtClaudesHookIsGrokBuild(t *testing.T) {
	e, _, ok := Normalize(mustFind(t, "claude"), "PreToolUse", fixture(t, "grok/pre-shell.json"), opts())
	want := activity.Event{V: 1, At: now, CLI: "grok", Via: "claude", Session: "g1", Event: activity.EventCall,
		Tool: "Shell", Kind: activity.KindShell, Subject: "ls", Cwd: "/w/x", Model: "grok-4"}
	if !ok || e != want {
		t.Fatalf("\n got %+v\nwant %+v", e, want)
	}
}

// A payload larger than the receiver reads arrives as its start and its end:
// no JSON, and the call is still recorded with what the two name. The end is
// where Claude Code puts the call's id, after the tool's output.
func TestACutPayloadStillNamesItsSessionAndTool(t *testing.T) {
	full := fixture(t, "claude/post-bash.json")
	var m map[string]any
	if err := json.Unmarshal(full, &m); err != nil {
		t.Fatal(err)
	}
	m["tool_response"] = map[string]any{"stdout": strings.Repeat("SECRET ", 1000)}
	big, _ := json.Marshal(m)
	cut := append(append([]byte{}, big[:len(big)/3]...), big[len(big)-200:]...)
	o := opts()
	o.Head = len(big) / 3
	e, _, ok := Normalize(mustFind(t, "claude"), "PostToolUse", cut, o)
	if !ok || e.Session != claudeSession || e.Tool != "Bash" || e.Call != "toolu_01ABC" || e.Event != activity.EventResult {
		t.Fatalf("got %+v (%v)", e, ok)
	}
	if e.Subject != "" {
		t.Errorf("a subject was read out of a cut payload: %q", e.Subject)
	}
	if _, _, ok := Normalize(mustFind(t, "claude"), "PostToolUse", []byte("not json at all"), opts()); ok {
		t.Error("a payload naming no session was recorded")
	}
}

func TestFindKnowsEachCLI(t *testing.T) {
	for _, name := range []string{"claude", "copilot", "grok", "antigravity", "codex"} {
		if _, ok := Find(name); !ok {
			t.Errorf("no entry %q", name)
		}
	}
	if _, ok := Find("gemini"); ok {
		t.Error("an entry for a CLI rta does not support")
	}
	for _, c := range CLIs() {
		if c.Name == "" || c.Label == "" {
			t.Errorf("an entry without a name or a label: %+v", c)
		}
	}
}

// shortLabelMax is the longest a CLI's name in a table may be: Claude Code's
// and Antigravity's.
const shortLabelMax = 11

// The session list names a CLI in a column of a table short of room, where
// "GitHub Copilot CLI" alone took seven more cells than any other name and
// pushed the column that warns of a session off a hundred columns.
func TestEveryCLIHasANameThatFitsATable(t *testing.T) {
	for _, c := range CLIs() {
		if n := utf8.RuneCountInString(c.ShortLabel()); n > shortLabelMax {
			t.Errorf("%s's short label %q is %d characters, more than %d", c.Name, c.ShortLabel(), n, shortLabelMax)
		}
	}
	if c := mustFind(t, "copilot"); c.ShortLabel() != "Copilot CLI" || c.Label != "GitHub Copilot CLI" {
		t.Errorf("copilot is %q in a table and %q on a page, want Copilot CLI and GitHub Copilot CLI", c.ShortLabel(), c.Label)
	}
	if c := mustFind(t, "claude"); c.ShortLabel() != c.Label {
		t.Errorf("claude is %q in a table, want its label %q", c.ShortLabel(), c.Label)
	}
}
