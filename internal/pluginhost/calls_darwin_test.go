package pluginhost

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// The three calls that a script here makes through this test binary, since no command of macOS
// makes them: mv puts what it moves in a folder that is there, and cp -c clones each file. By
// perl two of them need its syscall, which is not in every build of it.
const (
	renames = `"$CALLS" 'rename(2)' `
	swaps   = `"$CALLS" 'renamex_np(2)' `
	clones  = `"$CALLS" 'clonefile(2)' `
)

// callsFromScripts has the scripts of t find this binary, which init makes the call for.
func callsFromScripts(t *testing.T) {
	t.Helper()
	t.Setenv("CALLS", os.Args[0])
}

func init() {
	if len(os.Args) != 4 {
		return
	}
	from, to := os.Args[2], os.Args[3]
	var err error
	switch os.Args[1] {
	case "rename(2)":
		err = unix.Rename(from, to)
	case "renamex_np(2)":
		err = unix.RenamexNp(from, to, unix.RENAME_SWAP)
	case "clonefile(2)":
		err = unix.Clonefile(from, to, 0)
	default:
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
