package paths

import (
	"os"
	"path/filepath"
	"testing"
)

// The path another program is told to run rta by survives an upgrade: the
// link the operator ran, when it is on PATH and is this very file, and the
// file itself otherwise.
func TestTheExecutableIsTheLinkOnPathWhenItIsTheSameFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "cellar", "0.34.0", "rta")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(bin, "rta")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin)
	if got := stableExecutable("rta", real); got != link {
		t.Errorf("stableExecutable = %q, want the link on PATH, %q", got, link)
	}
	if got := stableExecutable(link, real); got != link {
		t.Errorf("run by its full path, stableExecutable = %q, want %q", got, link)
	}

	// Not on PATH: nothing vouches for the link, so the file it resolves to.
	t.Setenv("PATH", t.TempDir())
	if got := stableExecutable("rta", real); got != real {
		t.Errorf("off PATH, stableExecutable = %q, want the resolved file %q", got, real)
	}

	// A different rta first on PATH is not this one.
	other := filepath.Join(t.TempDir(), "rta")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(other))
	if got := stableExecutable("rta", real); got != real {
		t.Errorf("another rta on PATH was registered: %q", got)
	}
}

// Without an argv[0] there is no name a shell would have found it by.
func TestTheExecutableWithoutAnArgumentZeroIsTheResolvedFile(t *testing.T) {
	if got := stableExecutable("", "/opt/rta/bin/rta"); got != "/opt/rta/bin/rta" {
		t.Errorf("stableExecutable = %q, want the resolved file", got)
	}
}
