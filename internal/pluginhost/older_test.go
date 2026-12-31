package pluginhost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
)

// olderSays is what a plugin that serves through go-plugin does when it does not find the
// word it looks for, to the letter: the program itself is not here, since nothing in rta
// could build it any more.
const olderSays = `echo 'This binary is a plugin. These are not meant to be executed directly.
Please execute the program that consumes these plugins, which will
load any plugins automatically' >&2
exit 1`

// A plugin built before the connection rta makes now is refused for that and with what
// replaces it, not as a program that stopped, and is started once to find out.
func TestAPluginTooOldForThisRtaIsRefusedForThat(t *testing.T) {
	dir := t.TempDir()
	marks, p := filepath.Join(dir, "marks"), filepath.Join(dir, BinaryName("older"))
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho x >> "+marks+"\n"+olderSays+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	_, err := h.Open(context.Background(), p)
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != CodeOlder {
		t.Fatalf("got %v, want the %s refusal", err, CodeOlder)
	}
	if !strings.Contains(verr.Message, "0.98.0") || strings.Contains(verr.Message, dir) {
		t.Errorf("the refusal names no version, or the one plugin where a load says it for all: %s", verr.Message)
	}
	for _, want := range []string{"`rta plugin index update`", "`rta plugin upgrade --all`", "go.mod"} {
		if !strings.Contains(verr.Hint, want) {
			t.Errorf("the hint does not say %q: %s", want, verr.Hint)
		}
	}
	if raw, err := os.ReadFile(marks); err != nil || string(raw) != "x\n" {
		t.Errorf("one launch ran it %d times (%v)", strings.Count(string(raw), "x"), err)
	}
}

// A plugin of today may have a program of the older kind under it, and what it says of one
// that would not start has the same sentence in it.
func TestWhatAPluginSaysOfAnotherIsNotTakenForItself(t *testing.T) {
	const sentence = "This binary is a plugin. These are not meant to be executed directly."
	for _, line := range []string{
		"panic: starting the provider: " + sentence, sentence + " (terraform-provider-x)",
		`{"@level":"error","@message":"cannot start helper: ` + sentence + `"}`,
	} {
		w := &lastWords{}
		if _, err := w.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		if verr := older("/bin/rta-plugin-x", w); verr != nil {
			t.Errorf("a plugin that wrote %q is taken for one that is too old", line)
		}
	}
}

// One in the system root came with the image or the package that rta is from. No upgrade
// looks there and the operator may not write there, so no command is offered for it.
func TestAnOlderPluginOfTheSystemRootIsNoCommandsToReplace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", root)
	w := &lastWords{}
	if _, err := w.Write([]byte("This binary is a plugin. These are not meant to be executed directly.\n")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(SystemStore(), "pg", strings.Repeat("a", 64), BinaryName("pg")), filepath.Join(SystemBin(), BinaryName("pg")),
	} {
		c := &Client{Identity: Identity{Path: path}}
		refused := older(path, w)
		if refused == nil {
			t.Fatal("not known for what it is")
		}
		for who, hint := range map[string]string{
			"a load": refused.Hint, "a call": c.liveError("pg.status", plugin.SurfaceCLI, refused).Hint,
			"an agent's call": c.liveError("pg.status", plugin.SurfaceMCP, refused).Hint,
		} {
			if !strings.Contains(hint, "image or the package") || strings.Contains(hint, "`") {
				t.Errorf("%s of %s says %q, want who brings a newer build and no command", who, path, hint)
			}
		}
	}
}

// What such a plugin declared is remembered from when it ran, so it is offered as any
// other until it is called. The call says which one it is about, and what replaces it to
// whoever made the call: an agent has no terminal to run a command in.
func TestACallToAPluginTooOldSaysWhatReplacesIt(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	p := filepath.Join(t.TempDir(), BinaryName("hello"))
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+olderSays+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := Identify(p)
	if err != nil {
		t.Fatal(err)
	}
	nothing := func(context.Context, plugin.Request) (map[string]any, error) { return nil, nil }
	writeCache(id.Digest, wire.PluginToProto(plugin.Plugin{
		Name: "hello", Summary: "from before", Version: "0.1.0",
		Capabilities: []plugin.Capability{{
			ID: "hello.greet", Summary: "greet somebody", Safety: plugin.Read, Idempotent: true, Prefill: nothing,
		}},
	}))
	h := New()
	t.Cleanup(h.CloseAll)
	c, err := h.Open(context.Background(), p)
	if err != nil {
		t.Fatalf("what it declared is known, so nothing had to be started: %v", err)
	}
	greet := c.Declared.Capabilities[0]
	refused := func(t *testing.T, err error, hint string) {
		t.Helper()
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != CodeOlder || !strings.HasPrefix(verr.Message, "hello.greet: ") {
			t.Fatalf("got %v, want the %s refusal of hello.greet", err, CodeOlder)
		}
		if !strings.HasPrefix(verr.Hint, hint) || !strings.Contains(verr.Hint, "rta plugin upgrade --all") {
			t.Errorf("the hint is %q, want one that starts %q", verr.Hint, hint)
		}
	}
	for sf, hint := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "`rta plugin index update`",
		plugin.SurfaceTUI: "`rta plugin index update`",
		plugin.SurfaceMCP: "ask the operator to run `rta plugin index update`",
	} {
		req := plugin.NewRequest(nil, false, false).WithSurface(sf)
		_, err := greet.Run(context.Background(), req)
		refused(t, err, hint)
		_, err = greet.Prefill(context.Background(), req)
		refused(t, err, hint)
	}
}

// Only go-plugin's own words are taken for it. Any other program that ends at once is
// told as one that did, in its own.
func TestAProgramThatIsNoPluginIsStartedOnce(t *testing.T) {
	marks := filepath.Join(t.TempDir(), "marks")
	launchedBothWays(t, "echo x >> "+marks+"\necho 'this is a plugin of something else' >&2\nexit 1",
		func(t *testing.T, said string) {
			if !strings.HasPrefix(said, " exited before it answered: exit status 1") {
				t.Errorf("the launch said %s", said)
			}
		})
	if raw, err := os.ReadFile(marks); err != nil || string(raw) != "x\nx\n" {
		t.Errorf("two launches ran it %d times (%v)", strings.Count(string(raw), "x"), err)
	}
}
