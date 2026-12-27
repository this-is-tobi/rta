package pluginhost

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
)

// LoadNamed reads the plugins installed under one name and no other file on
// $PATH, and holds them to trust as the full sweep does: an untrusted one is
// hashed, recorded and never run, whichever load found it.
func TestLoadNamedReadsOnlyThePluginsOfThatName(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"aaa", "bbb"} {
		if err := os.WriteFile(filepath.Join(dir, BinaryName(name)), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("RTA_DATA_DIR", t.TempDir())

	untrusted := func(load func(*Host) []error) []string {
		h := New()
		t.Cleanup(h.CloseAll)
		if problems := load(h); len(problems) != 0 {
			t.Fatalf("problems = %v", problems)
		}
		var names []string
		for _, u := range h.Untrusted() {
			if u.Digest == "" {
				t.Errorf("%s was recorded with no digest", u.Name)
			}
			names = append(names, u.Name)
		}
		return names
	}
	if got := untrusted(func(h *Host) []error { return h.LoadNamed(context.Background(), registry.New(), "aaa") }); len(got) != 1 || got[0] != "aaa" {
		t.Errorf("LoadNamed(aaa) read %v, want aaa alone", got)
	}
	if got := untrusted(func(h *Host) []error { return h.LoadInto(context.Background(), registry.New()) }); len(got) != 2 {
		t.Errorf("LoadInto read %v, want both", got)
	}
	if got := untrusted(func(h *Host) []error { return h.LoadNamed(context.Background(), registry.New(), "ccc") }); len(got) != 0 {
		t.Errorf("LoadNamed(ccc) read %v, want nothing", got)
	}
}

// LoadFirst reads the plugins of one name, and the others only where whoever asked has
// not got what they need from those: each file once, and never one before it is needed.
func TestLoadFirstReadsTheOthersOnlyWhereTheNamedAreNotEnough(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"aaa", "bbb", "ccc"} {
		if err := os.WriteFile(filepath.Join(dir, BinaryName(name)), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("RTA_DATA_DIR", t.TempDir())

	for _, enough := range []bool{true, false} {
		h := New()
		t.Cleanup(h.CloseAll)
		read := func() (names []string) {
			for _, u := range h.Untrusted() {
				names = append(names, u.Name)
			}
			return names
		}
		asked := 0
		problems := h.LoadFirst(t.Context(), registry.New(), "bbb", func() bool {
			asked++
			if got := read(); !slices.Equal(got, []string{"bbb"}) {
				t.Errorf("asked after %v was read, want bbb alone", got)
			}
			return enough
		})
		if len(problems) != 0 {
			t.Fatalf("problems = %v", problems)
		}
		want := []string{"bbb"}
		if !enough {
			want = []string{"bbb", "aaa", "ccc"}
		}
		if got := read(); !slices.Equal(got, want) || asked != 1 {
			t.Errorf("enough %t: read %v after asking %d times, want %v after one", enough, got, asked, want)
		}
	}
}

// A second name for a binary that loaded first is the duplicate it is in one sweep
// (TestASecondNameForOneBinaryDoesNotUnregisterTheFirst), and takes nothing from the
// plugin that is registered, though the two are read in different parts of the load.
func TestASecondNameReadAfterThePluginThatWasAskedForTakesNothingFromIt(t *testing.T) {
	if testing.Short() {
		t.Skip("copies and launches a binary")
	}
	src, err := os.ReadFile(hello(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{BinaryName("hello"), BinaryName("ahello")} {
		if err := os.WriteFile(filepath.Join(dir, name), src, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	trustHello(t)

	h := New()
	t.Cleanup(h.CloseAll)
	reg := registry.New()
	problems := h.LoadFirst(t.Context(), reg, "hello", func() bool {
		_, ok := reg.Capability("hello.greet")
		if !ok {
			t.Error("asked before the plugin of that name was registered")
		}
		return false
	})
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), "same binary") {
		t.Fatalf("problems = %v, want the duplicate said as one", problems)
	}
	if got := h.Loaded(); len(got) != 1 || got[0].Declared.Name != "hello" {
		t.Errorf("Loaded() = %v, want hello: a registered plugin is untracked", got)
	}
}
