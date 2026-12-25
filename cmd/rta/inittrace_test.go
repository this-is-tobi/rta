//go:build linux || darwin

package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// maxInitAllocs is how many allocations one of rta's own packages may make
// before main runs. Every command pays for all of them: a package-level
// regexp with a {0,127} repetition is 1,400 allocations on its own, and
// plugindist alone was 4,400 of them — 0.6 ms of a start that is 22 ms in all
// — for two checks that `plugin index` and `plugin install` make. The biggest
// legitimate package today is under 1,200; what this refuses is the next
// expensive table or pattern landing in an init nobody reads, and the way out
// is a sync.OnceValue at its use, as with ociTagRe.
const maxInitAllocs = 2000

// maxInitBytes is what any package may put on the heap before main, a dependency too: rta
// links one for what it does and starts it for every command. The BIP39 module built its
// word lists there, every language of them, for the two capabilities that need the English
// one, and the binary carried them all, because an init is not something the linker can
// leave out.
const maxInitBytes = 320 << 10

// laidOut is the package that does nothing before main. The hook receiver is a
// process started for every tool call an agent makes, and it looks one entry of
// this package up: the compiler lays the entries out, which costs a process
// nothing, where a map of them, or a sync.OnceValue around one, is made at every
// start.
const laidOut = "github.com/this-is-tobi/rta/internal/aicli"

var initLine = regexp.MustCompile(`^init (\S+) @[\d.]+ ms, [\d.]+ ms clock, (\d+) bytes, (\d+) allocs$`)

func TestNoPackageDoesHeavyWorkBeforeMain(t *testing.T) {
	t.Setenv("GODEBUG", "inittrace=1")
	r := run(t, "--version")
	if r.code != 0 {
		t.Fatalf("--version exited %d: %s", r.code, r.stderr)
	}
	seen := 0
	for _, line := range strings.Split(r.stderr, "\n") {
		m := initLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if bytes, _ := strconv.Atoi(m[2]); bytes > maxInitBytes {
			t.Errorf("%s allocates %d bytes at load, over %d: every start pays for it, whatever it is asked for",
				m[1], bytes, maxInitBytes)
		}
		if !strings.HasPrefix(m[1], "github.com/this-is-tobi/rta/") {
			continue
		}
		seen++
		if m[1] == laidOut {
			t.Errorf("%s has work to do at load (%s): its entries are laid out by the compiler, so keep maps, "+
				"sync.OnceValue and calls out of its package-level variables", m[1], line)
		}
		if allocs, _ := strconv.Atoi(m[3]); allocs > maxInitAllocs {
			t.Errorf("%s allocates %d times at load, over %d: make what it builds at init lazy (sync.OnceValue)",
				m[1], allocs, maxInitAllocs)
		}
	}
	if seen == 0 {
		t.Fatalf("no init lines from our packages in %q: GODEBUG=inittrace=1 stopped reporting, or its format changed", r.stderr)
	}
}

// A command that answers and exits is done before the garbage collector has looked
// at anything, and so is the hook an AI CLI runs at every tool call: what they
// allocate is thrown away with the process.
func TestAStartIsOverBeforeTheFirstCollection(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e builds the binary")
	}
	dir := t.TempDir()
	payload := `{"session_id":"s1","cwd":"` + dir + `","hook_event_name":"PreToolUse","tool_name":"Bash",` +
		`"tool_input":{"command":"go test ./... | tail -5"},"tool_use_id":"t1"}`
	for _, args := range [][]string{
		{"hook", "claude", "PreToolUse", "--rules"}, {"gen", "uuid"}, {"note", "list"}, {"kv", "--help"}, {"--version"},
	} {
		cmd := exec.Command(binary, args...)
		cmd.Env = append(os.Environ(), "RTA_DATA_DIR="+filepath.Join(dir, "data"), "RTA_CONFIG="+filepath.Join(dir, "config.yaml"),
			"GODEBUG=gctrace=1", "GOGC=")
		cmd.Stdin = strings.NewReader(payload)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if strings.Contains("\n"+string(out), "\ngc 1 @") {
			t.Errorf("rta %s collects while it starts:\n%s", strings.Join(args, " "), out)
		}
	}
	// And the trace is what says so, or the line above looks for nothing.
	cmd := exec.Command(binary, "--version")
	cmd.Env = append(os.Environ(), "GODEBUG=gctrace=1", "GOGC=10")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains("\n"+string(out), "\ngc 1 @") {
		t.Fatalf("GODEBUG=gctrace=1 stopped reporting, or its format changed (%v):\n%s", err, out)
	}
}
