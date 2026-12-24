package audit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/this-is-tobi/rta/internal/testenv"
)

// The files of the AI clients on the machine that runs the tests are out of reach of
// every test in the package.
//
// The audit of the clients reads each one's where that client does, and one of them
// follows XDG_CONFIG_HOME: a test that gives itself a HOME and nothing else read what
// that variable named, or wrote its fixture there. testenv.Isolate points HOME and
// every XDG directory at an empty place of this binary's own, and drops what moves a
// client's files; fakeHome has the rest follow the HOME it makes. What an administrator
// sets for a client is under no HOME, so machineRoot is a place of this binary's as well.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rta-audit-tests")
	if err != nil {
		panic(err)
	}
	if err := testenv.Isolate(dir); err != nil {
		panic(err)
	}
	machineRoot = filepath.Join(dir, "root")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
