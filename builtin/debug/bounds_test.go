package debug

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A row costs a hundred times the byte it explains, so a text of nothing but
// sequences is what the bound is for. The last shape is one character to the
// decoder however many joiners it holds, and a row for each of them here.
func TestATextOfNothingButSequencesIsCut(t *testing.T) {
	joiner := string(rune(0x034f))
	for name, input := range map[string]string{
		"control characters":     strings.Repeat("\x01", maxInput),
		"bytes that are no text": strings.Repeat("\x9c", maxInput),
		"colour changes":         strings.Repeat("\x1b[m", maxInput/3),
		"one long cluster":       "a" + strings.Repeat(joiner, maxInput/len(joiner)-1),
	} {
		var v view.View
		var err error
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		v, err = runAnsi(context.Background(), req(map[string]any{"input": input}).WithSurface(plugin.SurfaceMCP))
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		table := v.(view.Table)
		if len(table.Rows) != maxRows || table.Total != 0 {
			t.Errorf("%s: %d rows of %d, want %d of a number not known", name, len(table.Rows), table.Total, maxRows)
		}
		if len(table.Warnings) != 1 || table.Warnings[0].Code != "debug.ansi.more" ||
			!strings.Contains(table.Warnings[0].Message, "50000") || table.Warnings[0].Hint == "" || table.Warnings[0].Advisory {
			t.Errorf("%s: warnings = %+v, want one that says where it stopped and what to do", name, table.Warnings)
		}
		if got, most := after.TotalAlloc-before.TotalAlloc, uint64(64<<20); got > most {
			t.Errorf("%s: %d MiB allocated, over %d", name, got>>20, most>>20)
		}
	}
}

// The bound is on what is left out: a text of exactly as many rows is whole.
func TestATextOfAsManyRowsAsAreShownIsWhole(t *testing.T) {
	table := explainAnsi(strings.Repeat("\x01", maxRows))
	if len(table.Rows) != maxRows || table.Total != maxRows || len(table.Warnings) != 0 {
		t.Errorf("%d rows of %d, warnings %+v, want all %d and no warning", len(table.Rows), table.Total, table.Warnings, maxRows)
	}
}

// Whoever hands the text over, the bound is one, and only the CLI is told how to
// pipe less of it.
func TestATextLargerThanAnsiExplainsIsRefused(t *testing.T) {
	for s, hint := range map[plugin.Surface]string{
		plugin.SurfaceMCP: "give the part that misbehaves", plugin.SurfaceCLI: "pipe the part that misbehaves",
	} {
		r := req(map[string]any{"input": strings.Repeat("a", maxInput+1)}).WithSurface(s)
		_, err := runAnsi(context.Background(), r)
		if err == nil {
			t.Fatal("explained, want a refusal")
		}
		verr := view.AsError(err, "test")
		if verr.Code != "debug.ansi.toolarge" || !strings.Contains(verr.Message, "1.0 MiB") ||
			!strings.Contains(verr.Hint, hint) || verr.Input != "input" {
			t.Errorf("%s: got %+v, want debug.ansi.toolarge naming the bound and the input", s, verr)
		}
	}
	if _, err := runAnsi(context.Background(), req(map[string]any{"input": strings.Repeat("a", maxInput)})); err != nil {
		t.Errorf("a text of the bound itself: %v", err)
	}
}
