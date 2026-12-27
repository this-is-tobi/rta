package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/pluginhost"
)

// What a command line reads of the plugins installed: the ones its command can be
// answered by, and every one of them where those did not answer. An untrusted plugin
// is hashed and never run, so what a load recorded is what it read.
func TestACommandReadsThePluginsItCanNeed(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"aaa", "bbb", "kv"} {
		if err := os.WriteFile(filepath.Join(dir, pluginhost.BinaryName(name)), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("RTA_DATA_DIR", t.TempDir())

	every := []string{"aaa", "bbb", "kv"}
	for line, want := range map[string][]string{
		"time at now": nil,
		// The file called rta-plugin-kv is not read for the built-in's sake either: a
		// built-in is registered first, and nothing takes its namespace.
		"kv list": nil,
		// The plugin that the line names does not answer it, and what is said then is
		// about all of them: which wait for a decision, what else there is to type.
		"bbb item list": every,
		"no-such thing": every,
		// A shell asking how to finish the line prints no notice, and offers what is
		// under that word or nothing.
		"__complete bbb item":  {"bbb"},
		"__complete time at":   nil,
		"__complete grant all": every,
		"grant list":           every,
		"plugin list":          every,
	} {
		reg, err := NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		host, problems := LoadPlugins(t.Context(), reg, strings.Fields(line))
		t.Cleanup(host.CloseAll)
		if len(problems) != 0 {
			t.Errorf("rta %s: problems = %v", line, problems)
		}
		var read []string
		for _, u := range host.Untrusted() {
			read = append(read, u.Name)
		}
		slices.Sort(read)
		if !slices.Equal(read, want) {
			t.Errorf("rta %s read %v, want %v", line, read, want)
		}
	}
}
