package pluginhost

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// What a plugin starts is confined as it is, being its child. What it has macOS start is
// nobody's child, and would run with none of the rules. The kernel is asked what a program
// under the profile may do, so nothing is started to find out.
func TestNoPluginHasAnotherProgramStarted(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	refused := func(profile, operation string) bool {
		t.Helper()
		out, err := exec.Command("/usr/bin/sandbox-exec", "-p", profile, "/usr/bin/osascript", "-l", "JavaScript", "-e",
			`ObjC.import("unistd"); ObjC.bindFunction("sandbox_check", ["int", ["int", "char *", "int"]]); `+
				`$.sandbox_check($.getpid(), "`+operation+`", 0)`).CombinedOutput()
		if err != nil {
			t.Fatalf("the kernel could not be asked about %s: %v (%s)", operation, err, out)
		}
		return strings.TrimSpace(string(out)) == "1"
	}
	const open = "(version 1)\n(allow default)\n"
	for _, tc := range []struct{ name, operation, without string }{
		{"an app", "lsopen", open},
		{"an app that runs already", "appleevent-send", open},
		// Refused without a rule of rta's, so what would let it is asked about instead.
		{"a job of launchd", "job-creation", open + "(allow job-creation)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if refused(tc.without, tc.operation) {
				t.Fatalf("%s is refused with nothing against it, so the test cannot prove anything", tc.operation)
			}
			if !refused(profile(DenySet{}), tc.operation) {
				t.Errorf("a plugin may: %s", tc.operation)
			}
		})
	}
}

// And the part of macOS that opens apps does ask: told of one that is not there, it refuses
// a plugin (-54, a permission) before it looks for it.
func TestNoPluginOpensAnApp(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "None.app")
	said := func(profile string) string {
		t.Helper()
		out, err := exec.Command("/usr/bin/sandbox-exec", "-p", profile, "/usr/bin/open", "-g", "-a", missing).CombinedOutput()
		if err == nil {
			t.Fatalf("an app that is not there was opened: %s", out)
		}
		return string(out)
	}
	if out := said("(version 1)\n(allow default)\n"); strings.Contains(out, "error -54") {
		t.Fatalf("it is refused with nothing against it, so the test cannot prove anything: %s", out)
	}
	if out := said(profile(DenySet{})); !strings.Contains(out, "error -54") {
		t.Errorf("the plugin was not refused: %s", out)
	}
}
