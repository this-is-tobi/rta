package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/notify"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/view"
)

// aDesktop puts a notifier of that body in place of the one this machine has, alone on PATH,
// beside a terminal-notifier of the other, and returns the file they can write to as $shown.
// No body is a machine without that one.
func aDesktop(t *testing.T, body, clickable string) string {
	t.Helper()
	bodies := map[string]string{}
	for name, body := range map[string]string{theirs(): body, notify.TerminalNotifier: clickable} {
		if body != "" {
			bodies[name] = "shown=\"$dir/shown\"\n" + body
		}
	}
	return filepath.Join(testenv.Programs(t, bodies), "shown")
}

// theirs is the notifier that a desktop comes with.
func theirs() string {
	if runtime.GOOS == "darwin" {
		return notify.Osascript
	}
	return notify.NotifySend
}

func TestRingSendsOneNotificationAndSaysWhereToLookForIt(t *testing.T) {
	shown := aDesktop(t, `printf '%s\n' "$@" >> "$shown"`, "")
	out, errOut, err := hookRun(t, "mcp", "ring", "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	raw, err := os.ReadFile(shown)
	if err != nil {
		t.Fatalf("nothing was shown: %v", err)
	}
	// A person with a server running takes "is waiting" for an agent that waits.
	if text := string(raw); strings.Count(text, "this is a test") != 1 || strings.Contains(text, "is waiting") {
		t.Errorf("the notification reads %q", text)
	}
	by := theirs()
	said := answerPairs(t, out)
	if said["rang"] != "this desktop, once, through "+by {
		t.Errorf("it rang %q", said["rang"])
	}
	for _, p := range aboutNotificationsOf(by, "", "") {
		if said[p.Key] != p.Value {
			t.Errorf("%s: %q, want %q", p.Key, said[p.Key], p.Value)
		}
	}
}

func TestRingRehearsedRingsNothing(t *testing.T) {
	shown := aDesktop(t, `: > "$shown"`, "")
	out, _, err := hookRun(t, "mcp", "ring", "--dry-run")
	if err != nil || !strings.Contains(out, "would ring") {
		t.Errorf("a rehearsal answered %q, %v", out, err)
	}
	if _, err := os.Stat(shown); err == nil {
		t.Error("a rehearsal rang")
	}
}

func TestRingSaysWhyNothingRang(t *testing.T) {
	for name, tc := range map[string]struct{ body, code string }{
		"no notifier":    {"", "mcp.ring.none"},
		"one that fails": {"exit 1", "mcp.ring.failed"},
	} {
		t.Run(name, func(t *testing.T) {
			aDesktop(t, tc.body, "")
			_, _, err := hookRun(t, "mcp", "ring")
			var verr *view.Error
			if !errors.As(err, &verr) || verr.Code != tc.code || verr.Hint == "" {
				t.Errorf("answered %v, want %s with a hint", err, tc.code)
			}
		})
	}
}

// The first notification of terminal-notifier makes macOS ask about it, and this command is
// where somebody is there to answer. Its answer is waited for, and the other notifier rings
// where it is a no or does not come.
func TestRingAsksWhetherTerminalNotifierMay(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("no notifier on Linux asks")
	}
	was := answerWithin
	t.Cleanup(func() { answerWithin = was })
	for name, tc := range map[string]struct {
		answer string
		within time.Duration
		by     string
		click  string
	}{
		"yes":       {`echo rang >> "$dir/clickable"; /bin/sleep 0.3; echo authorized > "$dir/word"`, 20 * time.Second, notify.TerminalNotifier, "brings back com.example.Editor"},
		"no":        {`echo denied > "$dir/word"; exit 3`, 20 * time.Second, notify.Osascript, "macOS does not let it"},
		"no answer": {`while [ ! -e "$dir/over" ]; do /bin/sleep 0.05; done`, 200 * time.Millisecond, notify.Osascript, "macOS still asks"},
	} {
		t.Run(name, func(t *testing.T) {
			shown := aDesktop(t, `: > "$shown"`,
				`if [ "$1" = -diagnose ]; then echo "  authorization       $(/bin/cat "$dir/word")"; exit; fi`+"\n"+tc.answer)
			dir := filepath.Dir(shown)
			if err := os.WriteFile(filepath.Join(dir, "word"), []byte("not requested yet\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "over"), nil, 0o600) })
			t.Setenv("__CFBundleIdentifier", "com.example.Editor")
			answerWithin = tc.within
			out, errOut, err := hookRun(t, "mcp", "ring", "-o", "json")
			if err != nil {
				t.Fatalf("%v\n%s", err, errOut)
			}
			said := answerPairs(t, out)
			if said["rang"] != "this desktop, once, through "+tc.by || !strings.Contains(said["a click on it"], tc.click) {
				t.Errorf("it says %q", said)
			}
			if !strings.Contains(errOut, "macOS asks") {
				t.Errorf("nobody is told where the question is: %q", errOut)
			}
			if _, err := os.Stat(shown); (err == nil) != (tc.by == notify.Osascript) {
				t.Errorf("rang by osascript: %v, want by %s alone", err == nil, tc.by)
			}
			// The question is the notification: allowed, it has rung, and once is what it said.
			if rang, _ := os.ReadFile(filepath.Join(dir, "clickable")); strings.Count(string(rang), "rang") > 1 {
				t.Error("it rang again after the yes")
			}
		})
	}
}

// macOS shows a notification of osascript's as Script Editor's, a name that nothing else in
// rta says, and a click on it opens that app over what the person was doing.
func TestARingSaysWhatCannotBeSeenFromIt(t *testing.T) {
	about := func(by, app string, clickable notify.Permission) map[string]string {
		said := map[string]string{}
		for _, p := range aboutNotificationsOf(by, app, clickable) {
			said[p.Key] = p.Value
		}
		return said
	}
	for name, tc := range map[string]struct {
		by, app     string
		clickable   notify.Permission
		none, click string
	}{
		"osascript": {notify.Osascript, "com.example.Editor", "", "Script Editor's, the app behind osascript, by the name it has in your language",
			"opens Script Editor, where there is nothing to do: the answer goes in a terminal, with `rta agent approve` or in the TUI. With terminal-notifier installed (`brew"},
		"osascript, the other refused":   {notify.Osascript, "", notify.Refused, "Script Editor's", "in the TUI. terminal-notifier is installed and macOS does not let it"},
		"osascript, the other unasked":   {notify.Osascript, "", notify.Unasked, "Script Editor's", "in the TUI. macOS still asks whether terminal-notifier may"},
		"terminal-notifier":              {notify.TerminalNotifier, "com.example.Editor", notify.Allowed, "as terminal-notifier's", "brings back com.example.Editor"},
		"terminal-notifier, over no app": {notify.TerminalNotifier, "", notify.Allowed, "as terminal-notifier's", "nothing, since macOS does not say"},
		"notify-send":                    {notify.NotifySend, "", "", "the notification service of this desktop", ""},
	} {
		said := about(tc.by, tc.app, tc.clickable)
		if !strings.Contains(said["if none showed"], tc.none) || !strings.Contains(said["a click on it"], tc.click) || (said["a click on it"] == "") != (tc.click == "") {
			t.Errorf("%s: %q", name, said)
		}
	}
}
