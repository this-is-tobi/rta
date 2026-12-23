package kv

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `echo token > file` ends the file with a line break, and what a program is
// then handed is not the token: a header with it is refused, a login does not
// match, and neither says why.
func TestSetSaysWhenAOneLineValueFromAFileEndsWithALineBreak(t *testing.T) {
	setup(t)
	path := filepath.Join(t.TempDir(), "my token")
	set := func(sf plugin.Surface, value string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		req := plugin.NewRequest(map[string]any{"key": "tok", "file": path, "passphrase": storePass}, false, false).WithSurface(sf)
		return run(t, runSet, req).(view.Text).Body
	}
	for name, value := range map[string]string{"a line feed": "s3cr3t\n", "a Windows one": "s3cr3t\r\n"} {
		got := set(plugin.SurfaceCLI, value)
		want := "`rta kv set tok --file <(tr -d '\\r\\n' < '" + path + "')`"
		if !strings.Contains(got, "ends with a line break") || !strings.Contains(got, want) {
			t.Errorf("%s: the receipt says %q, want the line break named and %s", name, got, want)
		}
		if kept := body(t, runGet, person(map[string]any{"key": "tok"})); kept != value {
			t.Errorf("%s: stored %q, want the file as it is, %q", name, kept, value)
		}
	}
	for name, value := range map[string]string{
		"none":                "s3cr3t",
		"several lines":       "one\ntwo\n",
		"a blank second line": "one\n\n",
		"a line break alone":  "\n",
		"a JSON document":     `{"user":"a"}` + "\n",
		"an SSH public key":   "ssh-ed25519 AAAA me@laptop\n",
		"bytes, not text":     "\xff\xfe\n",
	} {
		if got := set(plugin.SurfaceCLI, value); strings.Contains(got, "line break") {
			t.Errorf("%s: the receipt says %q, and there is nothing to say", name, got)
		}
	}
	got := set(plugin.SurfaceTUI, "s3cr3t\n")
	if !strings.Contains(got, "ends with a line break") || strings.Contains(got, "\n") {
		t.Errorf("in the TUI: %q, want it said on the one line the footer has", got)
	}
}

// What came through a pipe has no file to read again.
func TestSetSaysWhenAPipedValueEndsWithALineBreak(t *testing.T) {
	setup(t)
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("s3cr3t\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	got := body(t, runSet, person(map[string]any{"key": "tok", "file": "/dev/fd/" + strconv.Itoa(int(f.Fd()))}).
		WithSurface(plugin.SurfaceCLI))
	if !strings.Contains(got, "ends with a line break") || !strings.Contains(got, "through `tr -d '\\r\\n'`") || strings.Contains(got, "< ") {
		t.Errorf("the receipt says %q", got)
	}
}
