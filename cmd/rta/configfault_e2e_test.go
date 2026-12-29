//go:build linux || darwin

package main_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// brokenConfig states a config in this test's directory that does not parse.
func brokenConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(dataDir(t), "config.yaml")
	if err := os.WriteFile(path, []byte("profiles: [unclosed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The binary over a config that does not parse says so once: as a warning over what runs
// without it, as an error over what cannot.
func TestAConfigThatDoesNotParseIsSaidOnceByTheBinary(t *testing.T) {
	brokenConfig(t)
	for _, tc := range []struct {
		line  string
		code  int
		badge string
	}{
		{"codec b64 hi", 0, "WARN "},
		{"--version", 0, "WARN "},
		{"profile list", 1, "ERROR "},
		{"note list --profile prod", 1, "ERROR "},
	} {
		r := run(t, strings.Fields(tc.line)...)
		if r.code != tc.code {
			t.Errorf("`rta %s` exits %d, want %d\n%s", tc.line, r.code, tc.code, r.stderr)
		}
		if n := strings.Count(r.stdout+r.stderr, "is not closed with ]"); n != 1 {
			t.Errorf("`rta %s` says it %d times:\n%s\n%s", tc.line, n, r.stdout, r.stderr)
		}
		if !strings.HasPrefix(r.stderr, tc.badge) {
			t.Errorf("`rta %s` does not open on %q:\n%s", tc.line, tc.badge, r.stderr)
		}
	}
}

// A command that becomes another program says it while it is still rta.
func TestAConfigThatDoesNotParseIsSaidBeforeRtaBecomesAnotherProgram(t *testing.T) {
	const passphrase = "RTA_KV_PASSPHRASE=correct horse battery staple"
	for _, args := range [][]string{{"kv", "set", "api-token", "tok-1"}, {"kv", "expose", "api-token"}} {
		if _, stderr, code := rtaWith(t, passphrase, "", args...); code != 0 {
			t.Fatalf("rta %s: exit %d, %s", strings.Join(args, " "), code, stderr)
		}
	}
	brokenConfig(t)
	stdout, stderr, code := rtaWith(t, passphrase, "", "kv", "exec", "api-token", "--", "/bin/sh", "-c", "echo $API_TOKEN; echo ran >&2")
	if code != 0 || stdout != "tok-1\n" || !strings.HasPrefix(stderr, "WARN ") || !strings.HasSuffix(stderr, "\nran\n") ||
		strings.Count(stderr, "is not closed with ]") != 1 {
		t.Errorf("exit %d, stdout %q, stderr:\n%s", code, stdout, stderr)
	}
}

// A server started over a config that does not parse refuses what a profile could govern and
// serves the rest, and says on its standard error which and why, once.
func TestAServerOverAConfigThatDoesNotParseRefusesWhatProfilesGovern(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e builds the binary")
	}
	cmd := exec.Command(binary, "mcp", "serve", "--as", "probe")
	cmd.Env = append(os.Environ(), "RTA_DATA_DIR="+dataDir(t), "RTA_CONFIG="+brokenConfig(t), "NO_COLOR=1", "COLUMNS=")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errBuf lockedBuffer
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	answers := make(chan string, 8)
	go func() {
		defer close(answers)
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			answers <- scanner.Text()
		}
	}()
	id := 0
	ask := func(method string, params any) string {
		t.Helper()
		id++
		message, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(stdin, "%s\n", message); err != nil {
			t.Fatalf("%v (stderr %q)", err, errBuf.String())
		}
		select {
		case answer := <-answers:
			return answer
		case <-time.After(startsWithin):
			t.Fatalf("no answer to %s in %s (stderr %q)", method, startsWithin, errBuf.String())
		}
		return ""
	}
	ask("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "e2e", "version": "1"}})
	if _, err := stdin.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	call := func(tool string, arguments map[string]any) string {
		t.Helper()
		return ask("tools/call", map[string]any{"name": tool, "arguments": arguments})
	}
	if got := call("http_get", map[string]any{"url": "http://127.0.0.1:9"}); !strings.Contains(got, "core.profile.unreadable") {
		t.Errorf("a call that a profile could govern was not refused for the config: %s", got)
	}
	if got := call("codec_b64", map[string]any{"value": "hi"}); !strings.Contains(got, "aGk") {
		t.Errorf("a call that no profile governs was not answered: %s", got)
	}
	// Closed, so the server ends of its own accord and everything it wrote is here.
	_ = stdin.Close()
	for range answers {
	}
	_ = cmd.Wait()
	said := strings.Join(strings.Fields(errBuf.String()), " ")
	if !strings.HasPrefix(said, "WARN ") || strings.Count(said, "is not closed with ]") != 1 ||
		!strings.Contains(said, "a call to a plugin that profiles govern is refused until the config reads") {
		t.Errorf("the server said of its config: %s", said)
	}
}
