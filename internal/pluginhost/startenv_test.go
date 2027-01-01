package pluginhost

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// startedRole makes this test binary the rta of these tests, and startedChild,
// as the only argument, a program that one starts.
const (
	startedRole  = "RTA_TEST_STARTED_ROLE"
	startedChild = "print-what-it-was-given"
)

// started is what the rta of these tests says of itself.
type started struct {
	Found   bool
	Environ []string
	Child   []string
	Args    []string
}

// startedMain blanks as rta does, says what it and a program it starts have for
// an environment after that, and stays until its input ends, to be looked at.
func startedMain() {
	if slices.Equal(os.Args[1:], []string{startedChild}) {
		_ = json.NewEncoder(os.Stdout).Encode(os.Environ())
		os.Exit(0)
	}
	args := slices.Clone(os.Args)
	for i := range args {
		args[i] = strings.Clone(args[i])
	}
	switch os.Getenv(startedRole) {
	case "replaced":
		os.Args = args
	case "changed":
		_ = os.Setenv("A_TOKEN", "another")
	}
	said := started{Found: blankStart(os.Args, os.Environ(), startEnd()), Environ: os.Environ(), Args: os.Args}
	self, err := os.Executable()
	if err != nil {
		panic(err)
	}
	out, err := exec.Command(self, startedChild).Output()
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(out, &said.Child); err != nil {
		panic(err)
	}
	_ = json.NewEncoder(os.Stdout).Encode(said)
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// startedWith runs the rta of these tests with exactly these arguments and this
// environment, which os/exec would tidy, and returns what it said and what the
// kernel shows of it, with a zero on both sides of every string.
func startedWith(t *testing.T, args, env []string) (said started, shown string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stdin, hold, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out, stdout, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	p, err := os.StartProcess(self, append([]string{self}, args...), &os.ProcAttr{
		Env: env, Files: []*os.File{stdin, stdout, os.Stderr},
	})
	_, _ = stdin.Close(), stdout.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = hold.Close()
		if state, err := p.Wait(); err != nil || !state.Success() {
			t.Errorf("the process ended %v, %v", state, err)
		}
		_ = out.Close()
	}()
	if err := json.NewDecoder(out).Decode(&said); err != nil {
		t.Fatal(err)
	}
	raw, err := shownOf(p.Pid)
	if err != nil {
		t.Fatal(err)
	}
	return said, "\x00" + string(raw)
}

// A program of the same user asks the kernel what rta was started with, and finds
// the names without their values. rta and what it starts have them all.
func TestWhatRtaWasStartedWithIsNotShown(t *testing.T) {
	many := make([]string, 300)
	for i := range many {
		many[i] = strings.Repeat("x", i)
	}
	for name, args := range map[string][]string{
		"no arguments": nil, "many": many, "an empty one last": {"kv", ""}, "one that reads as a variable": {"A_TOKEN=x"},
	} {
		t.Run(name, func(t *testing.T) {
			env := []string{
				startedRole + "=1", "A_TOKEN=canary-one", "AN_EMPTY_ONE=", "TZ=Europe/Paris", "LC_TIME=fr_FR.UTF-8",
				"RTA_KV_PASSPHRASE=canary=two", "TMPDIR=" + os.TempDir(), "HTTPS_PROXY=http://proxy.example:3128", "PATH=/usr/bin:/bin",
				"LOCALDOMAIN=lab.example", "RES_OPTIONS=ndots:2", "HOSTALIASES=/etc/aliases", "THE_LAST=canary-three",
			}
			said, shown := startedWith(t, args, env)
			if !said.Found {
				t.Fatal("it did not find what it was started with")
			}
			if strings.Contains(shown, "canary") {
				t.Errorf("the kernel still shows a value:\n%q", shown)
			}
			for _, kept := range []string{env[3], env[4], env[6], env[7], env[8], env[9], env[10], env[11], "AN_EMPTY_ONE="} {
				if !strings.Contains(shown, "\x00"+kept+"\x00") {
					t.Errorf("%s is no longer there for the system to read:\n%q", kept, shown)
				}
			}
			if !slices.Equal(said.Environ, env) || !slices.Equal(said.Child, env) {
				t.Errorf("rta has %q\nand what it starts %q\nwant %q", said.Environ, said.Child, env)
			}
			if !slices.Equal(said.Args[1:], args) {
				t.Errorf("its arguments became %q", said.Args[1:])
			}
		})
	}
}

// What Go drops of an environment is there for the kernel to show all the same: an empty
// string, and a name that was given before, whose second value is nobody's, a plugin's
// neither. None of them keeps the others from being blanked, wherever they are.
func TestWhatGoDropsOfAnEnvironmentIsBlankedToo(t *testing.T) {
	env := []string{
		"", startedRole + "=1", "A_TOKEN=canary-one", "", "", "A_TOKEN=canary-two", "TZ=Europe/Paris", "TZ=canary-three",
		"A_NAME", "B=canary-four", "=canary-five", "=canary-six", "B=canary-seven", "", "A_TOKEN=canary-eight", "",
	}
	kept := []string{env[1], env[2], env[6], env[8], env[9], env[10]}
	said, shown := startedWith(t, []string{"doctor"}, env)
	if !said.Found {
		t.Fatal("it did not find what it was started with")
	}
	if strings.Contains(shown, "canary") {
		t.Errorf("the kernel still shows a value:\n%q", shown)
	}
	if !strings.Contains(shown, "\x00"+env[6]+"\x00") {
		t.Errorf("%s is no longer there for the system to read:\n%q", env[6], shown)
	}
	if !slices.Equal(said.Environ, kept) {
		t.Errorf("rta has %q, want %q", said.Environ, kept)
	}
}

// Memory that is not what Go says it is stays as it was: what is there instead is
// not rta's to write to.
func TestAnUnexpectedStartIsLeftAlone(t *testing.T) {
	for name, env := range map[string][]string{
		"a variable changed": {startedRole + "=changed", "A_TOKEN=canary-one", "B=canary-two"},
		"arguments replaced": {startedRole + "=replaced", "A_TOKEN=canary-one"},
	} {
		t.Run(name, func(t *testing.T) {
			said, shown := startedWith(t, []string{"doctor"}, env)
			if said.Found {
				t.Error("it took something else for what it was started with")
			}
			for _, entry := range env {
				if !strings.Contains(shown, "\x00"+entry+"\x00") {
					t.Errorf("%s was written over:\n%q", entry, shown)
				}
			}
		})
	}
	for name, args := range map[string][]string{"none": nil, "an empty literal": {""}} {
		if blankStart(args, []string{"A_TOKEN=canary"}, startEnd()) {
			t.Errorf("arguments (%s) that are not this process's were taken for them", name)
		}
	}
}

// The walk ends with the memory it is given: the page after it is one that no program
// may touch. What is found there is exactly what Go has and what it drops.
func TestTheWalkEndsWithWhatIsThere(t *testing.T) {
	page := os.Getpagesize()
	memory, err := unix.Mmap(-1, 0, 2*page, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Munmap(memory) })
	if err := unix.Mprotect(memory[page:], unix.PROT_NONE); err != nil {
		t.Fatal(err)
	}
	end := uintptr(unsafe.Pointer(&memory[0])) + uintptr(page)
	// With a dot for a zero.
	for _, c := range []struct{ block, want string }{
		{"rta.A=one.", "rta.A=...."},
		{"rta.A=one.A=two.", "rta.A=....A=...."},
		{"rta..A=one..A=two....", "rta..A=.....A=......."},
		// One that goes on to the end.
		{"rta.A=one.A=two", "rta.A=....A=..."},
		// What the system puts behind them.
		{"rta.A=one./bin/rta.A=two.", "rta.A=..../bin/rta.A=two."},
		// Strings that only begin alike, and some that are not there.
		{"rta.A=one+.", ""}, {"rta.A=on.", ""}, {"rta.B=one.A=one.", ""}, {"rta....", ""}, {"rta.", ""}, {"rta", ""}, {"rta/A=one.", ""},
	} {
		given := strings.ReplaceAll(c.block, ".", "\x00")
		want := strings.ReplaceAll(cmp.Or(c.want, c.block), ".", "\x00")
		block := memory[page-len(given) : page]
		copy(block, given)
		args, env := []string{unsafe.String(&block[0], len("rta"))}, []string{"A=one"}
		if blankStart(args, env, 0) || string(block) != given {
			t.Errorf("%s: with no end known, it is found, or now %q", c.block, block)
		}
		if found := blankStart(args, env, end); found != (c.want != "") || string(block) != want {
			t.Errorf("%s: found %v, and it is now %q", c.block, found, block)
		}
	}
}
