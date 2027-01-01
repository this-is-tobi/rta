//go:build linux || darwin

package main_test

import (
	"errors"
	"io/fs"
	"runtime"
	"strings"
	"testing"
)

// The server itself, which has an agent's plugins for children: nothing that runs
// before main may have moved what it has to find to blank it.
func TestTheServerShowsNoValueItWasStartedWith(t *testing.T) {
	t.Setenv("RTA_KV_PASSPHRASE", "canary-passphrase")
	t.Setenv("SOME_CLOUD_TOKEN", "canary-token")
	cmd, _, _ := serving(t, nil)
	shown, err := shownOf(cmd.Process.Pid)
	if runtime.GOOS == "linux" && errors.Is(err, fs.ErrPermission) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(shown), "SOME_CLOUD_TOKEN=\x00") {
		t.Errorf("this is not what the server was started with:\n%q", shown)
	}
	if strings.Contains(string(shown), "canary") {
		t.Errorf("the kernel shows a value the server was started with:\n%q", shown)
	}
}
