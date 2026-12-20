package config

import (
	"testing"
	"time"
)

func TestHooksRetentionReadsWhatTheFileSays(t *testing.T) {
	for _, c := range []struct {
		name string
		h    Hooks
		keep time.Duration
		max  int64
	}{
		{"nothing stated", Hooks{}, 0, 0},
		{"two weeks and 10 MB", Hooks{Keep: "14d", MaxMB: 10}, 14 * 24 * time.Hour, 10 << 20},
		{"a value that is no length of time", Hooks{Keep: "banana"}, 0, 0},
		{"less than a day", Hooks{Keep: "2h"}, 0, 0},
		{"more than ten years", Hooks{Keep: "3651d"}, 0, 0},
		{"a size out of range", Hooks{Keep: "7d", MaxMB: 20000}, 7 * 24 * time.Hour, 0},
	} {
		keep, max := c.h.Retention()
		if keep != c.keep || max != c.max {
			t.Errorf("%s: %+v keeps %s and %d bytes, want %s and %d", c.name, c.h, keep, max, c.keep, c.max)
		}
	}
}

// A working directory's .rta.yaml is a file somebody else filled: one that
// could shorten the record would delete the person's history when an agent
// starts a session in that directory.
func TestTrustedHooksIgnoresAFileNobodyNamed(t *testing.T) {
	c := Config{Hooks: Hooks{Keep: "1d", MaxMB: 1}}
	if got := c.TrustedHooks(); got != (Hooks{}) {
		t.Fatalf("an untrusted file's hooks: block was honoured: %+v", got)
	}
	c.trusted = true
	if got := c.TrustedHooks(); got != c.Hooks {
		t.Fatalf("the operator's own file's hooks: block was not honoured: %+v", got)
	}
}
