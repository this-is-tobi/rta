package pluginhost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	olderOnce sync.Once
	olderPath string
	olderErr  error
)

// olderHello builds the plugin from before internal/frames. It declares hello.greet,
// as the example does.
func olderHello(t *testing.T) string {
	t.Helper()
	olderOnce.Do(func() {
		dir, err := os.MkdirTemp(builtDir, "older-*")
		if err != nil {
			olderErr = err
			return
		}
		olderPath = filepath.Join(dir, BinaryName("hello"))
		if out, err := exec.Command("go", "build", "-o", olderPath, "./testdata/olderplugin").CombinedOutput(); err != nil {
			olderErr = err
			t.Logf("building the older plugin: %s", out)
		}
	})
	if olderErr != nil {
		t.Fatalf("building the older plugin: %v", olderErr)
	}
	return olderPath
}

// A plugin somebody built before the connection rta makes now goes on working, all
// four calls of it, with its failures told as any other's.
func TestAPluginBuiltBeforeStillRuns(t *testing.T) {
	h := New()
	t.Cleanup(h.CloseAll)
	c, err := h.Open(context.Background(), olderHello(t))
	if err != nil {
		t.Fatal(err)
	}
	greet := c.Declared.Capabilities[0]
	run := func(name string, bytes, limit int) (view.View, *view.Error) {
		t.Helper()
		v, err := greet.Run(context.Background(),
			plugin.NewRequest(map[string]any{"name": name, "bytes": bytes}, false, false).WithResultLimit(limit))
		var verr *view.Error
		if err != nil && !errors.As(err, &verr) {
			t.Fatalf("%q ended in %v, which is no coded error", name, err)
		}
		return v, verr
	}

	if v, verr := run("world", 0, 0); verr != nil || v.(view.Text).Body != "Hello, world!" {
		t.Errorf("a call answered %v, %v", v, verr)
	}
	if _, old := c.proc.(*older); !old {
		t.Fatalf("it was started as %T, so this test proves nothing", c.proc)
	}
	if _, verr := run("nobody", 0, 0); verr == nil || verr.Code != "hello.nobody" || verr.Hint != "name somebody" {
		t.Errorf("its own refusal came back as %+v", verr)
	}
	// gRPC takes 4 MiB of an answer unless it is told otherwise.
	if v, verr := run("world", 6<<20, 0); verr != nil || len(v.(view.Text).Body) < 6<<20 {
		t.Errorf("a long answer to a call with no limit: %v", verr)
	}
	if _, verr := run("world", 6<<20, 1<<20); verr == nil || verr.Code != "core.result.toolarge" || !strings.Contains(verr.Message, "6.0 MiB") {
		t.Errorf("a long answer to a call with one: %+v", verr)
	}
	values, err := greet.Prefill(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil || values["name"] != "somebody" {
		t.Errorf("a form was filled with %v, %v", values, err)
	}
	if got := greet.Inputs[1].Suggest(context.Background(), plugin.NewRequest(nil, false, false)); len(got) != 1 {
		t.Errorf("a completion offered %q", got)
	}

	_, verr := run("the end", 0, 0)
	if verr == nil || verr.Code != "plugin.gone" ||
		!strings.Contains(verr.Message, "\nthe plugin exited: exit status 3\nthe plugin wrote: [ERROR] dying words") {
		t.Errorf("a call it ended under came back as %+v", verr)
	}
	if v, verr := run("again", 0, 0); verr != nil || v.(view.Text).Body != "Hello, again!" {
		t.Errorf("the call after it: %v, %v", v, verr)
	}
}

// Only go-plugin's own words start a program a second time. Any other that ends at
// once is started once, and what it does is done once.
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
