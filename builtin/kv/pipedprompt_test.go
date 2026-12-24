package kv

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pipedAtATerminal is a person who typed the command behind a pipe: standard input is not
// the terminal, and the terminal is still theirs.
func pipedAtATerminal(t *testing.T) {
	t.Helper()
	can, behind := canPrompt, behindPipe
	canPrompt = func(plugin.Request) bool { return false }
	behindPipe = func() bool { return true }
	t.Cleanup(func() { canPrompt, behindPipe = can, behind })
}

// through is value on a descriptor of this process, by the name it is given as --file.
func through(t *testing.T, value string) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if _, err := w.WriteString(value); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return "/dev/fd/" + strconv.Itoa(int(r.Fd()))
}

// The pipeline the docs give for storing what another command prints is typed at a
// terminal, and the store's passphrase is asked for there.
func TestAPipedValueLeavesThePassphraseToAsk(t *testing.T) {
	setup(t)
	text(t, runSet, map[string]any{"key": "first", "value": "v", "passphrase": "typed-at-the-prompt"}, false)
	asked := stubPrompt(t, "typed-at-the-prompt")
	pipedAtATerminal(t)

	if _, err := runSet(context.Background(), cliReq(map[string]any{
		"key": "db-password", "file": through(t, "hunter2"),
	})); err != nil {
		t.Fatal(err)
	}
	if *asked != 1 {
		t.Errorf("asked for the passphrase %d times, want 1", *asked)
	}
	if got := text(t, runGet, map[string]any{"key": "db-password", "passphrase": "typed-at-the-prompt"}, false); got != "hunter2" {
		t.Errorf("stored %q, want what was piped", got)
	}
}

// The same for a store made by that call, which is asked how it is to be locked as one
// made by a typed value is.
func TestAPipedValueMakesTheStoreThePersonChose(t *testing.T) {
	setup(t)
	pipedAtATerminal(t)
	was := promptWhoReads
	promptWhoReads = func() (bool, error) { return true, nil }
	t.Cleanup(func() { promptWhoReads = was })

	if _, err := runSet(context.Background(), cliReq(map[string]any{
		"key": "db-password", "file": through(t, "hunter2"),
	})); err != nil {
		t.Fatal(err)
	}
	if !fileExists(defaultIdentity()) {
		t.Error("the store was not locked to the key file that was asked for")
	}
}

// And for a key file with a passphrase of its own.
func TestAPipedValueLeavesTheKeysPassphraseToAsk(t *testing.T) {
	setupWithConfig(t)
	path := writeLockedSSHKey(t, t.TempDir(), "id_locked", "correct horse")
	asked := stubKeyPrompt(t, "correct horse")
	set := func(key, value string) error {
		_, err := runSet(context.Background(), cliReq(map[string]any{
			"key": key, "file": through(t, value), "identity": path,
		}))
		return err
	}
	pipedAtATerminal(t)
	if err := set("a", "1"); err != nil {
		t.Fatal(err)
	}
	if err := set("b", "2"); err != nil {
		t.Fatal(err)
	}
	if *asked != 1 {
		t.Errorf("asked for the key's passphrase %d times, want 1", *asked)
	}
}

// A pipe on standard input is the person's own only where the call says it reads its
// value there. Anywhere else it may belong to whatever started rta, and so may what is
// drawn on the terminal.
func TestNobodyIsAskedBehindAPipeThatIsNotTheValue(t *testing.T) {
	setup(t)
	text(t, runSet, map[string]any{"key": "first", "value": "v", "passphrase": "typed-at-the-prompt"}, false)
	asked := stubPrompt(t, "typed-at-the-prompt")
	pipedAtATerminal(t)
	onDisk := filepath.Join(t.TempDir(), "value.txt")
	if err := os.WriteFile(onDisk, []byte("hunter2"), 0o600); err != nil {
		t.Fatal(err)
	}
	piped := map[string]any{"key": "k", "file": through(t, "hunter2")}

	for name, call := range map[string]struct {
		run plugin.Handler
		req plugin.Request
	}{
		"a read":              {runGet, cliReq(map[string]any{"key": "first"})},
		"a value on disk":     {runSet, cliReq(map[string]any{"key": "k", "file": onDisk})},
		"a value typed after": {runSet, cliReq(map[string]any{"key": "k", "value": "v"})},
		"an agent":            {runSet, plugin.NewRequest(piped, false, false).WithSurface(plugin.SurfaceMCP)},
	} {
		_, err := call.run(context.Background(), call.req)
		if ve := view.AsError(err, "z"); ve.Code != "kv.passphrase.missing" {
			t.Errorf("%s: %+v, want kv.passphrase.missing", name, ve)
		}
	}
	if *asked != 0 {
		t.Errorf("asked %d times behind a pipe that is not the value", *asked)
	}
}

// A piped value says where standard input went, not that somebody is there: a job of cron's
// pipes one too.
func TestAPipedValueIsNotAskedAboutWithNoTerminal(t *testing.T) {
	setup(t)
	text(t, runSet, map[string]any{"key": "first", "value": "v", "passphrase": "typed-at-the-prompt"}, false)
	asked := stubPrompt(t, "typed-at-the-prompt")
	pipedAtATerminal(t)
	behindPipe = func() bool { return false }

	_, err := runSet(context.Background(), cliReq(map[string]any{"key": "k", "file": through(t, "hunter2")}))
	if ve := view.AsError(err, "z"); ve.Code != "kv.passphrase.missing" {
		t.Errorf("%+v, want kv.passphrase.missing", ve)
	}
	if *asked != 0 {
		t.Errorf("asked %d times with nobody there", *asked)
	}
}

// Somebody at a terminal is not told to go to one: what kept them from being asked is
// what is on standard input.
func TestTheMissingPassphraseNamesThePipe(t *testing.T) {
	setup(t)
	text(t, runSet, map[string]any{"key": "first", "value": "v"}, false)
	pipedAtATerminal(t)
	_, err := runList(context.Background(), cliReq(nil))
	ve := view.AsError(err, "z")
	if ve.Code != "kv.passphrase.missing" || !strings.Contains(ve.Hint, "standard input is not the terminal") {
		t.Errorf("%+v, want a hint that names standard input", ve)
	}
}
