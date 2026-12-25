package app

import (
	"strings"
	"testing"
)

// Bare `rta` on a terminal that says TERM=dumb prints help, as it does in a
// pipe, instead of opening a TUI that needs to move the cursor. Without the
// check this test would open the real program and hang, so a regression shows
// as a timeout rather than a message.
func TestBareRtaOnADumbTerminalPrintsHelpNotTheTUI(t *testing.T) {
	onATerminal(t)
	t.Setenv("TERM", "dumb")
	out, errOut, err := run(t, testRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "single extendable binary") {
		t.Errorf("no help was printed:\n%s", out)
	}
	if !strings.Contains(errOut, "TERM=dumb") {
		t.Errorf("nothing said why help came instead of the TUI: %q", errOut)
	}
}

// Bare `rta` over a config file that does not parse refuses to open the TUI in one
// block: what did not open, what is wrong with the file, and the way to put it right. It was
// two, the second pointing at the first, with one hint under both.
func TestBareRtaOverABrokenConfigIsOneRefusal(t *testing.T) {
	onATerminal(t)
	t.Setenv("TERM", "xterm-256color")
	brokenHome(t, false)
	stdout, stderr, err := answered(t)
	if err == nil {
		t.Fatal("the TUI was opened over a config that does not parse")
	}
	if refusedUnder(err) != "config.invalid" || ExitCode(err) != 1 || stdout != "" {
		t.Fatalf("err = %#v, exit %d, want config.invalid and 1:\n%s", err, ExitCode(err), stdout)
	}
	if strings.Count(stderr, "ERROR") != 1 || strings.Count(stderr, "HINT") != 1 || strings.Contains(stderr, "WARN") {
		t.Errorf("one thing wrong is said as more than one:\n%s", stderr)
	}
	said := strings.Join(strings.Fields(stderr), " ")
	if !strings.Contains(said, "the dashboard does not open") || strings.Count(said, theFault) != 1 {
		t.Errorf("the refusal does not say what does not open, or what is wrong with the file, once:\n%s", stderr)
	}
}
