//go:build linux || darwin

package main_test

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// What a password with a / in it leaves of the proxy's address is the name somebody
// signs in with as its host, and the start of the password as its port. A client that
// reads the variable as Go does calls that host, and says both when it does not answer.
// Which of them do was a matter of who had written the client, so this asks all of rta:
// here the host left over is this machine, where a call that goes out is counted.
//
// What a bare % leaves does not parse, and Go drops it: the call went to its own host, with
// no word of the proxy that was asked for. git takes such a password as it is, and has
// nothing to be refused for.
func TestNoCallGoesToWhatIsLeftOfAProxyThatDoesNotRead(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e builds the binary")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var called atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			called.Add(1)
			_ = conn.Close()
		}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "go.mod"),
		[]byte("module x\n\ngo 1.25\n\nrequire example.com/fine v1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cut, dropped := "http://127.0.0.1:"+port+"/ter2@proxy.corp:3128", "http://proxy.corp:ter2%@127.0.0.1:"+port
	// Restored by t.Setenv, and gone rather than empty, which to git is a proxy too.
	unset := func(names ...string) {
		for _, name := range names {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
	unset("HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy")
	// An index attached before, whose origin the update fetches from.
	attached := filepath.Join(dataDir(t), "indexes", "before")
	for _, line := range [][]string{
		{"init", "--quiet", attached}, {"-C", attached, "remote", "add", "origin", "https://a.example/org/index"},
	} {
		if out, err := exec.Command("git", line...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", line, err, out)
		}
	}
	for _, variable := range []string{"HTTPS_PROXY", "https_proxy"} {
		unset("HTTPS_PROXY", "https_proxy")
		own := [][]string{
			{"http", "get", "https://203.0.113.7/"},
			{"audit", "web", "https://a.example/"},
			{"audit", "deps", project},
			{"eol", "check", "go"},
			{"gitignore", "list"},
			{"git", "log", "https://a.example/org/repo"},
		}
		gits := [][]string{
			{"plugin", "index", "add", "other", "https://a.example/org/index"},
			{"plugin", "index", "update", "before"},
		}
		for i, line := range slices.Concat(own, gits, own) {
			value := cut
			if i >= len(own)+len(gits) {
				value = dropped
			}
			t.Setenv(variable, value)
			got := run(t, line...)
			said := got.stdout + got.stderr
			if !strings.Contains(said, variable+" does not read as the address of a proxy") {
				t.Errorf("rta %s, exit %d, does not say what is wrong with %s:\n%s", strings.Join(line, " "), got.code, variable, said)
			}
			if !strings.Contains(said, "http://proxy.example.com:3128") {
				t.Errorf("rta %s says nothing of how %s is written:\n%s", strings.Join(line, " "), variable, said)
			}
			for _, part := range []string{port, "ter2", "proxy.corp"} {
				if strings.Contains(said, part) {
					t.Errorf("rta %s says %q, a part of the value:\n%s", strings.Join(line, " "), part, said)
				}
			}
			if n := called.Swap(0); n != 0 {
				t.Errorf("rta %s made %d calls to the host that was left", strings.Join(line, " "), n)
			}
		}
	}

	// The variable is not what git goes by where it has a proxy of its own.
	t.Setenv("https_proxy", cut)
	for name, value := range map[string]string{"COUNT": "1", "KEY_0": "http.proxy", "VALUE_0": "http://127.0.0.1:1"} {
		t.Setenv("GIT_CONFIG_"+name, value)
	}
	got := run(t, "plugin", "index", "add", "other", "https://a.example/org/index")
	if got.code == 0 || strings.Contains(got.stderr, "does not read") || !strings.Contains(got.stderr, "cloning https://a.example/org/index") {
		t.Errorf("with a proxy git has of its own, exit %d:\n%s", got.code, got.stderr)
	}
}
