package pluginhost

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
)

// The locations a plugin is denied are resolved while its file is hashed: the hash waits
// here until they are, which a load that does one after the other never gets past. Only
// where something installed may be launched: with nothing trusted they are not resolved.
func TestTheDenySetIsResolvedWhileThePluginsAreHashed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", t.TempDir())
	path := filepath.Join(dir, BinaryName("boom"))
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { identify, resolve = Identify, Resolve })

	resolved := make(chan struct{})
	resolve = func() (DenySet, error) { close(resolved); return Resolve() }
	load := func() *Host {
		h := New()
		t.Cleanup(h.CloseAll)
		h.LoadInto(context.Background(), registry.New())
		return h
	}
	if h := load(); len(h.Untrusted()) != 1 {
		t.Fatalf("%d untrusted plugins, want the one there is", len(h.Untrusted()))
	}
	select {
	case <-resolved:
		t.Fatal("the deny set was resolved with nothing to launch")
	default:
	}

	id, err := Identify(path)
	if err != nil {
		t.Fatal(err)
	}
	if verr := plugintrust.Add(id.Digest, "boom", id.Path); verr != nil {
		t.Fatal(verr)
	}
	identify = func(name string) (Identity, error) {
		select {
		case <-resolved:
		case <-time.After(20 * time.Second):
			t.Error("the deny set waits for the hash")
		}
		return Identify(name)
	}
	if h := load(); len(h.Failed()) != 1 {
		t.Errorf("%d plugins failed to start, want the one that is trusted and cannot", len(h.Failed()))
	}
}
