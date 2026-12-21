package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var lineParams = Params{Binary: "/opt/rta/rta", DataDir: "/data/rta"}

// lineMachine is a home of the test's own, with vars as its environment.
func lineMachine(t *testing.T, vars ...string) Env {
	t.Helper()
	env := map[string]string{}
	for i := 0; i+1 < len(vars); i += 2 {
		env[vars[i]] = vars[i+1]
	}
	return Env{Home: t.TempDir(), Getenv: func(k string) string { return env[k] }}
}

// settingsWith writes a Claude Code settings.json whose status line runs
// command, beside a setting of the person's.
func settingsWith(t *testing.T, env Env, command string) string {
	t.Helper()
	path := filepath.Join(env.Home, ".claude", "settings.json")
	data, err := json.Marshal(map[string]any{"theme": "dark", "statusLine": map[string]any{"type": "command", "command": command}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// wanted is the command Want sets, read back as the CLI would read it once
// pasted into its settings.
func wanted(t *testing.T, want string) string {
	t.Helper()
	var doc struct {
		StatusLine struct{ Type, Command string } `json:"statusLine"`
	}
	if err := json.Unmarshal([]byte("{"+want+"}"), &doc); err != nil {
		t.Fatalf("Want %q does not read as a settings member: %v", want, err)
	}
	if doc.StatusLine.Type != "command" {
		t.Errorf("Want %q is not a command", want)
	}
	return doc.StatusLine.Command
}

// Antigravity's settings, like the Gemini CLI's they come from, may carry
// comments and trailing commas; a file the person keeps that way is read.
func TestStatusLineSettingReadsAFileWithComments(t *testing.T) {
	agy, _ := Find("antigravity")
	env := lineMachine(t)
	empty, _ := agy.StatusLineIn(env, lineParams)
	doc := "{\n  // mine\n  \"theme\": \"dark\",\n  /* the line */\n  \"statusLine\": {\"type\": \"command\", \"command\": " +
		jsonString(agy.StatusLineCommand(lineParams, "")) + ",},\n}\n"
	if err := os.MkdirAll(filepath.Dir(empty.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(empty.Path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, _ := agy.StatusLineIn(env, lineParams); s.State != LineRTA {
		t.Errorf("state = %q, want %q", s.State, LineRTA)
	}
}

func TestStatusLineSettingFindsRTAs(t *testing.T) {
	claude, _ := Find("claude")
	env := lineMachine(t)
	for _, also := range []string{"", "~/bin/mine.sh"} {
		path := settingsWith(t, env, claude.StatusLineCommand(lineParams, also))
		s, ok := claude.StatusLineIn(env, lineParams)
		if !ok || s.State != LineRTA || s.Path != path {
			t.Errorf("also %q: %+v, %v; want rta's in %s", also, s, ok, path)
		}
	}
}

func TestStatusLineSettingSeesAnOlderRTA(t *testing.T) {
	claude, _ := Find("claude")
	env := lineMachine(t)
	older := Params{Binary: lineParams.Binary, DataDir: "/elsewhere"}
	settingsWith(t, env, claude.StatusLineCommand(older, "~/bin/mine.sh"))
	s, _ := claude.StatusLineIn(env, lineParams)
	if s.State != LineOutdated {
		t.Fatalf("state = %q, want %q", s.State, LineOutdated)
	}
	if got := wanted(t, s.Want); got != claude.StatusLineCommand(lineParams, "~/bin/mine.sh") {
		t.Errorf("Want runs %q: the person's own line is lost", got)
	}
}

func TestStatusLineSettingWrapsSomeoneElses(t *testing.T) {
	claude, _ := Find("claude")
	env := lineMachine(t)
	theirs := "~/bin/mine.sh && echo done"
	settingsWith(t, env, theirs)
	s, _ := claude.StatusLineIn(env, lineParams)
	if s.State != LineTheirs || s.Theirs != theirs {
		t.Fatalf("%+v, want theirs %q", s, theirs)
	}
	if got := wanted(t, s.Want); got != claude.StatusLineCommand(lineParams, theirs) {
		t.Errorf("Want runs %q", got)
	}
	if strings.Contains(s.Want, `\u0026`) || !strings.HasSuffix(wanted(t, s.Want), "--also '"+theirs+"'") {
		t.Errorf("Want is not written as a person would read it: %s", s.Want)
	}
}

func TestStatusLineSettingWithNoFileIsUnset(t *testing.T) {
	claude, _ := Find("claude")
	env := lineMachine(t)
	s, ok := claude.StatusLineIn(env, lineParams)
	if !ok || s.State != LineUnset || s.Path != filepath.Join(env.Home, ".claude", "settings.json") {
		t.Errorf("%+v, %v", s, ok)
	}
	if got := wanted(t, s.Want); got != claude.StatusLineCommand(lineParams, "") {
		t.Errorf("Want runs %q", got)
	}
	settingsWith(t, env, "")
	if s, _ := claude.StatusLineIn(env, lineParams); s.State != LineUnset {
		t.Errorf("an empty command: %q", s.State)
	}
	if s, _ := claude.StatusLineIn(lineMachine(t, "CLAUDE_CONFIG_DIR", "/x"), lineParams); s.Path != "/x/settings.json" {
		t.Errorf("CLAUDE_CONFIG_DIR: %q", s.Path)
	}
	antigravity, _ := Find("antigravity")
	if s, _ := antigravity.StatusLineIn(env, lineParams); s.Path != filepath.Join(env.Home, ".gemini", "antigravity-cli", "settings.json") {
		t.Errorf("Antigravity: %q", s.Path)
	}
}

func TestAStatusLineInAnUnreadableSettingsFileIsUnknown(t *testing.T) {
	claude, _ := Find("claude")
	env := lineMachine(t)
	path := settingsWith(t, env, "")
	if err := os.WriteFile(path, []byte("{ // a comment\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := claude.StatusLineIn(env, lineParams)
	if s.State != LineUnreadable || wanted(t, s.Want) != claude.StatusLineCommand(lineParams, "") {
		t.Errorf("%+v", s)
	}
}

func TestCopilotHasNoStatusLine(t *testing.T) {
	copilot, _ := Find("copilot")
	if _, ok := copilot.StatusLineIn(lineMachine(t), lineParams); ok {
		t.Error("Copilot CLI has a status line")
	}
}
