package testenv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/this-is-tobi/rta/internal/atomicfile"
)

// Programs puts a program under each of those names alone on PATH, which runs its body in sh
// with $dir as the directory they are in, and answers that directory. None is a machine that
// has none of them. A body waits for a file with `awaits`, never with a loop of its own.
//
// **One script under every name, reading its body from a file beside it.** macOS looks at an
// executable it has not seen before it runs it, up to seconds on a busy machine, and a test
// that writes one for each of its cases waits for that each time.
func Programs(t testing.TB, bodies map[string]string) (dir string) {
	t.Helper()
	dir = programs(t, bodies)
	t.Setenv("PATH", dir)
	return dir
}

// ProgramsFirst is Programs with the rest of PATH still behind them, for a body that runs a
// program of the machine's, or a test that needs one.
func ProgramsFirst(t testing.TB, bodies map[string]string) (dir string) {
	t.Helper()
	dir = programs(t, bodies)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func programs(t testing.TB, bodies map[string]string) (dir string) {
	t.Helper()
	dir, script := t.TempDir(), programScript(t)
	for name, body := range bodies {
		if err := atomicfile.Write(filepath.Join(dir, name+".body"), []byte(body+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(script, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// startedIn is where the test binary was started, which is its package's directory. Read
// before any test runs, since one may go to a directory of its own (t.Chdir).
var startedIn, errStartedIn = os.Getwd()

// programScript is the script in the checkout, which a test is started in somewhere below
// its root.
func programScript(t testing.TB) string {
	t.Helper()
	if errStartedIn != nil {
		t.Fatal(errStartedIn)
	}
	for at := startedIn; at != filepath.Dir(at); at = filepath.Dir(at) {
		script := filepath.Join(at, "internal", "testenv", "testdata", "program.sh")
		if _, err := os.Stat(script); err == nil {
			return script
		}
	}
	t.Fatal("this test does not run in a checkout of rta")
	return ""
}
