package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// breakTheRecord writes one entry and then a line that cannot verify.
func breakTheRecord(t *testing.T) {
	t.Helper()
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	appendRaw(t, `{"seq":2,"at":"2026-08-28T00:00:00Z","capability":"kv.get","outcome":"ran","auth":"open","prev":"","seal":"beef"}`)
}

func sectionOf(t *testing.T, v view.View, id string) []view.Pair {
	t.Helper()
	for _, sec := range v.(view.Sections).Items {
		if sec.ID == id {
			return pairsOf(t, sec.View)
		}
	}
	t.Fatalf("no %q section", id)
	return nil
}

// The page opened on "ok" over a record somebody had edited, and said so in words of
// no colour three sections down: every figure under that ok was read from the record.
func TestABrokenRecordIsWhatEveryOverviewOpensWith(t *testing.T) {
	for name, tc := range map[string]struct {
		surface plugin.Surface
		detail  bool
		status  string
	}{
		"the tile":    {plugin.SurfaceTUI, false, "fail — record broken at 2"},
		"the page":    {plugin.SurfaceTUI, true, "fail — the record of agent calls breaks at entry 2"},
		"the command": {plugin.SurfaceCLI, false, "fail — the record of agent calls breaks at entry 2"},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			breakTheRecord(t)
			park(t, "kv.get", "db-password")
			v := overviewOn(t, tc.surface, map[string]any{"detail": tc.detail})
			pairs := []view.Pair(nil)
			if tc.detail {
				pairs = sectionOf(t, v, "activity")
				chain := sectionOf(t, v, "record")
				if got := chain[len(chain)-1]; got.Key != "chain" || got.Status != "fail" {
					t.Errorf("the chain's own line is %+v, want it declared a failure", got)
				}
			} else {
				pairs = pairsOf(t, v)
			}
			if pairs[0].Key != "status" || pairs[0].Value != tc.status || pairs[0].Status != "fail" {
				t.Errorf("the verdict is %+v, want %q ahead of a call waiting", pairs[0], tc.status)
			}
			if got := valueOf(t, pairs, "record"); !strings.HasPrefix(got, "fail — broken at entry 2") {
				t.Errorf("record = %q", got)
			}
		})
	}
}

// A record that verifies has no line of its own on a tile: nothing is the matter, and
// the page says it whole.
func TestARecordThatVerifiesTakesNoRow(t *testing.T) {
	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	tile := pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))
	for _, p := range tile {
		if p.Key == "record" {
			t.Errorf("a whole record has a row: %+v", p)
		}
	}
	if got := valueOf(t, tile, "status"); got != "ok" {
		t.Errorf("status = %q", got)
	}
	chain := sectionOf(t, overviewOn(t, plugin.SurfaceTUI, map[string]any{"detail": true}), "record")
	if got := chain[len(chain)-1]; got.Key != "chain" || got.Status != "ok" {
		t.Errorf("the chain's line is %+v, want ok declared", got)
	}
}

// A file named like a segment of the record that rta did not write takes nothing from
// it, and says that something can write where the record is kept.
func TestAFilePosingAsTheRecordIsAWarning(t *testing.T) {
	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	posing := filepath.Join(filepath.Dir(agentlog.Path()), strings.TrimSuffix(filepath.Base(agentlog.Path()), ".jsonl")+".7.jsonl")
	if err := os.WriteFile(posing, []byte(`{"seq":7}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := agentlog.Verify()
	if err != nil || len(rep.Foreign) != 1 {
		t.Fatalf("the file is not taken for one posing as the record: %+v, %v", rep, err)
	}
	pairs := pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil))
	if got := valueOf(t, pairs, "status"); got != "warn — 1 file posing as the record" {
		t.Errorf("status = %q", got)
	}
}

// The tile may repeat a verdict a few minutes old. The page is where somebody goes to
// ask, and walks the record then.
func TestThePageWalksTheRecordWhateverTheTileLastSaid(t *testing.T) {
	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	if got := valueOf(t, pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil)), "status"); got != "ok" {
		t.Fatalf("status = %q", got)
	}
	appendRaw(t, `{"seq":2,"at":"2026-08-28T00:00:00Z","capability":"kv.get","outcome":"ran","auth":"open","prev":"","seal":"beef"}`)
	page := sectionOf(t, overviewOn(t, plugin.SurfaceTUI, map[string]any{"detail": true}), "activity")
	if got := page[0]; got.Status != "fail" {
		t.Errorf("the page opens with %+v, a verdict from before the break", got)
	}
}
