package kv

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	windowsLines = "PEM\r\nline\r\n"
	notText      = "k\xe9y\xff"
)

// Everything rta prints is cleaned of what a terminal acts on, so a value holding any of
// it is another value once printed: a key file lost its carriage returns on exit 0.
func TestAValueIsNeverHandedToAProgramChanged(t *testing.T) {
	setup(t)
	store := map[string]string{"crlf": windowsLines, "bytes": notText, "plain": "one\n\ttwo\n"}
	for key, value := range store {
		text(t, runSet, map[string]any{"key": key, "value": value}, false)
	}
	for _, tc := range []struct {
		key     string
		exact   bool
		refused string
	}{
		{"plain", false, ""}, {"plain", true, ""},
		{"crlf", false, "carriage returns"}, {"crlf", true, ""},
		{"bytes", false, "bytes that are not text"}, {"bytes", true, "bytes that are not text"},
	} {
		asked := req(map[string]any{"key": tc.key}, false).WithSurface(plugin.SurfaceCLI).WithProgramReading(tc.exact)
		v, err := runGet(context.Background(), asked)
		if tc.refused == "" {
			if got, ok := v.(view.Text); err != nil || !ok || got.Body != store[tc.key] || len(got.Warnings) != 0 {
				t.Errorf("%s, exact %v: %#v (%v), want the value alone", tc.key, tc.exact, v, err)
			}
			continue
		}
		verr := view.AsError(err, "")
		if v != nil || verr == nil || verr.Code != "kv.get.inexact" || !strings.Contains(verr.Message, tc.refused) {
			t.Fatalf("%s, exact %v: %#v (%v), want it refused for its %s", tc.key, tc.exact, v, err, tc.refused)
		}
		if !strings.Contains(verr.Hint, "rta kv get "+tc.key+" --out") {
			t.Errorf("the hint of %s is %q, want the call that is exact", tc.key, verr.Hint)
		}
	}
	// What the hint names is exact.
	out := t.TempDir() + "/value"
	for key, value := range store {
		if _, err := runGet(context.Background(), req(map[string]any{"key": key, "out": out}, false).WithProgramReading(false)); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(out); err != nil || string(got) != value {
			t.Errorf("--out wrote %q (%v) of %s, want %q", got, err, key, value)
		}
	}
}

func TestAReaderIsToldAValueIsNotShownAsItIsStored(t *testing.T) {
	setup(t)
	const hidden = "pass\u200bword"
	for key, value := range map[string]string{"crlf": windowsLines, "bytes": notText, "hidden": hidden, "plain": "s3cr3t"} {
		text(t, runSet, map[string]any{"key": key, "value": value}, false)
	}
	for _, tc := range []struct {
		surface plugin.Surface
		key     string
		warned  bool
	}{
		{plugin.SurfaceCLI, "crlf", true}, {plugin.SurfaceTUI, "crlf", true}, {plugin.SurfaceMCP, "crlf", true},
		{plugin.SurfaceCLI, "bytes", true}, {plugin.SurfaceTUI, "bytes", true}, {plugin.SurfaceMCP, "bytes", true},
		{plugin.SurfaceCLI, "plain", false}, {plugin.SurfaceTUI, "plain", false}, {plugin.SurfaceMCP, "plain", false},
		// An agent is not sent the characters a person cannot see; a terminal is.
		{plugin.SurfaceCLI, "hidden", false}, {plugin.SurfaceMCP, "hidden", true},
	} {
		v, err := runGet(context.Background(), req(map[string]any{"key": tc.key}, false).WithSurface(tc.surface))
		if err != nil {
			t.Fatal(err)
		}
		warnings := v.(view.Text).Warnings
		if len(warnings) > 0 != tc.warned {
			t.Errorf("%s on %s carries the warnings %v", tc.key, tc.surface, warnings)
		}
		for _, w := range warnings {
			if w.Code != "kv.get.inexact" || !strings.Contains(w.Hint, "out") {
				t.Errorf("%s on %s is told %+v, want the way to have it exactly", tc.key, tc.surface, w)
			}
		}
	}
}

// What it prints is evaluated or written to a file, where nobody reads a warning.
func TestEnvPrintsNoValueInPart(t *testing.T) {
	setup(t)
	for key, value := range map[string]string{"a-token": "s3cr3t", "crlf": windowsLines, "bytes": notText, "nul": "a\x00b"} {
		text(t, runSet, map[string]any{"key": key, "value": value}, false)
	}
	for _, tc := range []struct {
		key            string
		program, exact bool
		refused        bool
	}{
		{"crlf", true, false, true}, {"crlf", false, false, true}, {"crlf", true, true, false},
		{"bytes", true, true, true}, {"nul", true, true, true}, {"a-token", true, false, false},
	} {
		asked := req(map[string]any{"key": []string{"a-token", tc.key}}, false).WithSurface(plugin.SurfaceCLI)
		if tc.program {
			asked = asked.WithProgramReading(tc.exact)
		}
		v, err := runEnv(context.Background(), asked)
		if !tc.refused {
			if err != nil {
				t.Errorf("%+v: %v, want it printed", tc, err)
			}
			continue
		}
		verr := view.AsError(err, "")
		if v != nil || verr == nil || verr.Code != "kv.env.inexact" || !strings.Contains(verr.Message, tc.key) ||
			!strings.Contains(verr.Hint, "rta kv get "+tc.key+" --out") {
			t.Errorf("%+v: %#v (%v), want the entry refused by its name", tc, v, err)
		}
	}
}

// A clipboard holds text, and what a program makes of other bytes is its own affair.
func TestCopyRefusesBytesThatAreNotText(t *testing.T) {
	setup(t)
	stdin, _ := fakeClipboard(t)
	text(t, runSet, map[string]any{"key": "bytes", "value": notText}, false)
	for _, dryRun := range []bool{true, false} {
		_, err := runCopy(context.Background(), req(map[string]any{"key": "bytes"}, dryRun).WithSurface(plugin.SurfaceCLI))
		if verr := view.AsError(err, ""); verr == nil || verr.Code != "kv.copy.binary" || !strings.Contains(verr.Hint, "--out") {
			t.Errorf("dry run %v: %v, want it refused with the call that is exact", dryRun, err)
		}
	}
	if got, err := os.ReadFile(stdin); err == nil {
		t.Errorf("a clipboard program was handed %q", got)
	}
}
