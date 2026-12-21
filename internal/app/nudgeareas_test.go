package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/mcp"
	"github.com/this-is-tobi/rta/internal/pluginhost"
)

// The receiver names an area's tools without the registry or the plugin
// host, which it may not load on every call an agent makes: what it holds of
// both is held to them here. An area it calls built in is one rta's own
// server offers, and a plugin it looks for is where discovery finds one.
func TestNudgeAreasAreWhereTheHookSaysTheyAre(t *testing.T) {
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	builtin := mcp.Areas(reg)
	for area, isBuiltin := range hook.NudgeAreas() {
		if slices.Contains(builtin, area) != isBuiltin {
			t.Errorf("the hooks call %s built in: %v, and rta's own server offers it: %v",
				area, isBuiltin, slices.Contains(builtin, area))
		}
	}

	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", t.TempDir())
	path := t.TempDir()
	t.Setenv("PATH", path)
	env := hook.Env{Home: t.TempDir(), Getenv: func(string) string { return "" }, LookPath: exec.LookPath}
	if hook.PluginInstalled(env, "pg") {
		t.Fatal("pg's plugin was found with none installed")
	}
	for _, dir := range []string{path, pluginhost.SystemBin(), pluginhost.ManagedBin()} {
		bin := filepath.Join(dir, pluginhost.BinaryName("pg"))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if !hook.PluginInstalled(env, "pg") {
			t.Errorf("pg's plugin in %s was not found", dir)
		}
		if err := os.Remove(bin); err != nil {
			t.Fatal(err)
		}
	}
}
