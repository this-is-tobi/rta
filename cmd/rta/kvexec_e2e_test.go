//go:build linux || darwin

package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rtaWith runs the binary as a program with nobody at a terminal starts it, with
// one more variable for the calls a person makes.
func rtaWith(t *testing.T, variable, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e builds the binary")
	}
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), "RTA_DATA_DIR="+dataDir(t), "RTA_CONFIG="+filepath.Join(dataDir(t), "config.yaml"),
		"RTA_KV_PASSPHRASE=", "RTA_KV_IDENTITY=", "NO_COLOR=1", variable)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errBuf strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	_ = cmd.Run()
	return out.String(), errBuf.String(), cmd.ProcessState.ExitCode()
}

// What rta becomes has everything the caller gave it: its standard input, which
// is where a server is spoken to, its output, its exit code and its process.
func TestExecBecomesTheProgram(t *testing.T) {
	const passphrase = "RTA_KV_PASSPHRASE=correct horse battery staple"
	for _, args := range [][]string{
		{"kv", "set", "api-token", "tok-1"}, {"kv", "set", "vault", "root"}, {"kv", "expose", "api-token"},
	} {
		if _, stderr, code := rtaWith(t, passphrase, "", args...); code != 0 {
			t.Fatalf("rta %s: exit %d, %s", strings.Join(args, " "), code, stderr)
		}
	}
	const script = `read -r line; echo "$line $API_TOKEN ${RTA_KV_PASSPHRASE-unset} $(ps -o comm= -p $$)"; echo oops >&2; exit 7`
	stdout, stderr, code := rtaWith(t, passphrase, "hello\n", "kv", "exec", "api-token", "--", "/bin/sh", "-c", script)
	if !strings.HasPrefix(stdout, "hello tok-1 unset ") || !strings.Contains(stdout, "sh") || stderr != "oops\n" || code != 7 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	stdout, stderr, code = rtaWith(t, passphrase, "", "kv", "exec", "vault", "--", "/bin/sh", "-c", "echo ran")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "kv.notexposed") {
		t.Errorf("an entry nobody exposed: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
