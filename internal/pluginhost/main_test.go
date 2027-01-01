package pluginhost

import (
	"os"
	"testing"
)

// builtDir holds the plugins the helpers build once for the whole package.
// t.TempDir would take one away with the first test that asked for it, so
// TestMain removes them all: each is megabytes, and what one run leaves behind
// the next one adds to.
var builtDir string

// A data directory of this binary's own, for the whole package.
//
// Every launch records what the plugin declared in the describe cache under
// the data directory (cache.go), sealed with a key it creates there the first
// time, and prunes the directory to its bound. Most tests here open the
// example plugin through New and Open without naming a directory, so the
// package wrote its fixture's declarations into the developer's own
// ~/.local/share/rta, made a cache key there if they had none, and pruned
// their real plugins' entries to make room — and every run of the package on
// one machine, two branches tested side by side or a stress loop beside the
// editor's, read and pruned that same directory under the others. Set for
// every test rather than in the helpers, as internal/app does, because the
// rule is about the package and a helper is something a new test can forget
// to call; a test that wants a directory of its own still sets one.
func TestMain(m *testing.M) {
	// The test binary is the shim for the tests that start one (ConfineMain),
	// as rta is for a real launch: handed over before anything else.
	if len(os.Args) > 1 && os.Args[1] == ConfineCommand {
		ConfineMain(os.Args[2:])
	}
	// And the rta of the tests of what one shows of how it was started.
	if os.Getenv(startedRole) != "" {
		startedMain()
	}
	dir, err := os.MkdirTemp("", "rta-pluginhost-tests")
	if err != nil {
		panic(err)
	}
	if builtDir, err = os.MkdirTemp("", "rta-pluginhost-built"); err != nil {
		panic(err)
	}
	os.Setenv("RTA_DATA_DIR", dir)
	// Resolve reads whether plugins are confined strictly, so the tests read
	// a configuration of their own and not the machine's.
	os.Setenv("RTA_CONFIG", dir+"/config.yaml")
	// And the kubeconfig the need names beside ~/.kube is the shell's
	// KUBECONFIG when the file names none: a runner or a terminal that
	// exports one would otherwise move the locations every test counts.
	os.Unsetenv("KUBECONFIG")
	code := m.Run()
	os.RemoveAll(dir)
	os.RemoveAll(builtDir)
	os.Exit(code)
}
