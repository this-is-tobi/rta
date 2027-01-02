package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// inherited is a descriptor of this process at from or above, as one that started it
// leaves it there: open on a file that holds text, and handed on to what it starts.
func inherited(t *testing.T, from int, text string) int {
	t.Helper()
	path := filepath.Join(t.TempDir(), "given")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD, from)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	return fd
}

// What rta was started with is open in no plugin, whatever its number, and a program
// that is the operator's own has it after that as before.
func TestAPluginInheritsNoOpenFile(t *testing.T) {
	low, high := inherited(t, 40, "a key"), inherited(t, mostShut+500, "another")
	out := filepath.Join(t.TempDir(), "out")
	p := shell(t, fmt.Sprintf("for fd in 3 %d %d; do test -e /dev/fd/$fd && echo has $fd >> %s; done; exit 0", low, high, out))
	if !p.gone(10 * time.Second) {
		t.Fatal("the script went on")
	}
	if raw, err := os.ReadFile(out); err != nil || string(raw) != "has 3\n" {
		t.Errorf("the plugin was started with more than its connection, or without it: %q (%v)", raw, err)
	}
	got, err := exec.Command("/bin/sh", "-c", fmt.Sprintf("cat /dev/fd/%d", low)).CombinedOutput()
	if err != nil || string(got) != "a key" {
		t.Errorf("a program of the operator's has lost what rta was given for it: %q (%v)", got, err)
	}
}

// builtHanded is the plugin that says what it was started with, built once.
var builtHanded = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp(builtDir, "handed-*")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, BinaryName("handed"))
	if out, err := exec.Command("go", "build", "-o", path, "./testdata/handedplugin").CombinedOutput(); err != nil {
		return "", errors.New(string(out))
	}
	return path, nil
})

// A file that the command line names by its descriptor, which is how a shell passes
// `<(command)`, is the plugin's to open in the process that does the call, and nothing else
// that is open is. The one that only said what it declares had none.
func TestAPluginIsHandedWhatTheCommandLineNames(t *testing.T) {
	bin, err := builtHanded()
	if err != nil {
		t.Fatalf("building the plugin: %v", err)
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("RTA_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	named := inherited(t, 40, "a dump")
	other := inherited(t, named+1, "a key")
	line := os.Args
	t.Cleanup(func() { os.Args = line })
	path := fmt.Sprintf("/dev/fd/%d", named)
	os.Args = []string{"rta", "handed", "read", "--file=" + path, fmt.Sprintf("--note=of %d", other)}

	h := New()
	t.Cleanup(h.CloseAll)
	c, err := h.Open(context.Background(), bin)
	if err != nil {
		t.Fatal(err)
	}
	want := ";"
	started := func() {
		t.Helper()
		if starts, err := os.ReadFile(filepath.Join(tmp, "starts")); err != nil || string(starts) != want {
			t.Errorf("its processes were started with %q, want %q (%v)", starts, want, err)
		}
	}
	started()
	read := func() {
		t.Helper()
		v, err := c.Declared.Capabilities[0].Run(context.Background(), plugin.NewRequest(map[string]any{"file": path}, false, false))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.(view.Text).Body, fmt.Sprintf("read %q, started with %q", "a dump", fmt.Sprint(named)); got != want {
			t.Errorf("the plugin %s, want %s", got, want)
		}
		want += fmt.Sprintf("%d;", named)
		started()
	}
	read()

	// One that is started again for a later call has it as well. rta's own is open still.
	c.Close()
	if _, err := unix.Seek(named, 0, 0); err != nil {
		t.Fatalf("rta has lost the file with the plugin that read it: %v", err)
	}
	read()
}

// The names are those a shell writes, and a file that is rta's own is not for a plugin by
// this name either.
func TestTheDescriptorsACommandLineNames(t *testing.T) {
	// Numbers that no test has open, since one that is a folder is no file of rta's own.
	t.Setenv(paths.KVIdentityEnv, "/dev/fd/921")
	for _, c := range []struct {
		args []string
		want []int
	}{
		{[]string{"s3", "object", "set", "--file", "/dev/fd/63"}, []int{63}},
		{[]string{"--file=/dev/fd/63", "--set=ca=/dev/fd/9", "/proc/self/fd/12"}, []int{63, 9, 12}},
		{[]string{"mcp", "serve", "--http", "--token-file", "/dev/fd/921", "--operators=/dev/fd/922"}, []int{922}},
		{[]string{"/dev/fd/", "/dev/fd/9x", "/dev/fd/+9", "/dev/fd/-9", "/dev/fd/09", "/dev/fd/9/x", "/dev/fd/9=x",
			"see /dev/fd/9", "./dev/fd/9", "/proc/1/fd/9", "/dev/fd", "9", ""}, nil},
	} {
		if got := named(c.args); !slices.Equal(got, c.want) {
			t.Errorf("%q names %v, want %v", c.args, got, c.want)
		}
	}
}

// Where nothing lists the descriptors, all the numbers a shell hands on are taken for
// some.
func TestDescriptorsAreAssumedWhereNothingListsThem(t *testing.T) {
	fd := inherited(t, 40, "")
	for _, dir := range []string{"/dev/fd", filepath.Join(t.TempDir(), "none"), t.TempDir()} {
		found := descriptors(dir)
		if !slices.Contains(found, fd) || slices.Contains(found, 2) {
			t.Errorf("%s lists %v, with %d open", dir, found, fd)
		}
	}
}
