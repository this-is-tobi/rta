package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The record of a row as it is drawn, beside its list and over it: what the
// tests of its parts cannot say is that they add up to a page somebody reads.
// Without colour, where the heavy border is what says which side has the keys.
//
// A golden like the dashboard's (TestAnUnsectionedDashboardIsDrawnAsItAlwaysWas),
// read and accepted the same way when a change to it is meant:
//
//	go test ./internal/render/tui -run TestTheRecordIsDrawnAsItWas -update-frames
const inspectFramesFile = "testdata/inspect-frames.txt"

func TestTheRecordIsDrawnAsItWas(t *testing.T) {
	var out strings.Builder
	for _, frame := range []struct {
		name string
		w, h int
		keys []string
	}{
		{"beside the list, which has the keys", 160, 40, []string{"down", "down", "space"}},
		{"beside the list, with the keys", 160, 40, []string{"down", "down", "space", "tab"}},
		{"over the list", 80, 24, []string{"down", "down", "space"}},
		{"over the list, at its end", 80, 24, []string{"down", "down", "space", "end"}},
	} {
		m := deploysOn(t, 30, frame.w, frame.h)
		m.noColor = true
		m = keysOn(t, m, frame.keys...)
		fmt.Fprintf(&out, "=== %dx%d %s ===\n%s\n", frame.w, frame.h, frame.name, plain(m.View().Content))
	}
	got := out.String()
	if *updateFrames {
		if err := os.WriteFile(inspectFramesFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(inspectFramesFile)
	if err != nil {
		t.Fatalf("no golden frames: %v — run the test with -update-frames to take them", err)
	}
	if got != string(want) {
		t.Fatalf("the record is not drawn as it was:\n--- drawn\n%s\n--- golden\n%s", got, want)
	}
}
