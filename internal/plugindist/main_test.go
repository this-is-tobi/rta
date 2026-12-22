package plugindist

import (
	"os"
	"testing"

	"github.com/this-is-tobi/rta/internal/testenv"
)

// builtDir holds the plugins the helpers build once for the whole package.
// t.TempDir would take one away with the first test that asked for it, so
// TestMain removes them all: each is megabytes, and what one run leaves behind
// the next one adds to.
var builtDir string

// A data directory of this binary's own, for the whole package.
//
// Describe launches the plugin through a host, and every launch records what
// the plugin declared in the describe cache under the data directory
// (pluginhost's cache), sealed with a key it creates there the first time, and
// prunes the directory to its bound. The tests that name a directory of their
// own are the ones that install, and the generator's and the launch refusal's
// call Describe without naming one, so they wrote the example plugin's
// declaration into the developer's own ~/.local/share/rta, made a cache key
// there if they had none, and pruned their real plugins' entries to make
// room; and every run of the package on one machine, two branches tested side
// by side or a stress loop beside the editor's, read and pruned that same
// directory under the others. Set for every test rather than in the helpers,
// as pluginhost's and internal/app's are, because the rule is about the
// package and a helper is something a new test can forget to call; a test that
// wants a directory of its own still sets one.
//
// The configuration is out of reach for the same reason: a test that reached it,
// as one did, read whatever the developer's `~/.config/rta/config.yaml` holds.
// testenv.Isolate points HOME, every XDG directory and RTA_CONFIG at an empty place.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rta-plugindist-tests")
	if err != nil {
		panic(err)
	}
	if err := testenv.Isolate(dir); err != nil {
		panic(err)
	}
	if builtDir, err = os.MkdirTemp("", "rta-plugindist-built"); err != nil {
		panic(err)
	}
	os.Setenv("RTA_DATA_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.RemoveAll(builtDir)
	os.Exit(code)
}
