package paths

import (
	"os"
	"os/exec"
	"path/filepath"
)

// Executable is the path another program is told to start rta by: an MCP
// client's server entry, the hooks an AI CLI runs on every tool call. Here,
// beside where rta keeps its files, because both are written by packages that
// cannot import each other, and two answers would be a client and a hook that
// start two different builds.
//
// The path the operator ran, when it is on PATH and is the same file as this
// process: a package manager's link (/opt/homebrew/bin/rta) stays true across
// an upgrade, where the versioned directory it points into disappears, and the
// program then fails to start rta with nothing naming the cause. Otherwise the
// file with every symlink resolved — a symlink into a build tree is the kind
// of thing that stops being true quietly, and nothing on PATH vouches for it.
//
// A link on PATH is only as trustworthy as PATH is, which is what a command
// typed by name has always been.
func Executable() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	return stableExecutable(os.Args[0], self), nil
}

// stableExecutable is Executable for a given argv[0] and resolved path.
func stableExecutable(argv0, resolved string) string {
	if argv0 == "" {
		return resolved
	}
	onPath, err := exec.LookPath(filepath.Base(argv0))
	if err != nil {
		return resolved
	}
	if abs, err := filepath.Abs(onPath); err == nil {
		onPath = abs
	}
	a, errA := os.Stat(onPath)
	b, errB := os.Stat(resolved)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		return resolved
	}
	return onPath
}
