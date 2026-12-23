package sdktest

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A line's status that is no word is dropped by the host without a word, and the
// line is graded by its text as if nothing had been declared, so the author is told.
func TestALinesStatusThatIsNoWordIsAFinding(t *testing.T) {
	check := func(status string) *recorder {
		kv := view.KeyValue{Pairs: []view.Pair{{Key: "replicas", Value: "0 of 3 ready", Status: status}}}
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) { return kv, nil }
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		return rec
	}
	if rec := check("Not A Word"); !strings.Contains(rec.errText(), `"Not A Word"`) || !strings.Contains(rec.errText(), `"replicas"`) {
		t.Errorf("a status that is no word was accepted: %q", rec.errText())
	}
	for _, status := range []string{"", "fail", view.StatusPlain, "did not answer"} {
		if rec := check(status); len(rec.errs) > 0 {
			t.Errorf("the status %q was refused: %s", status, rec.errText())
		}
	}
}
