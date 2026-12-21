package sys

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Each line that moves names the number it is the sentence of, which is what
// a dashboard tile draws a trend of: the share of a disk, of memory, of the CPU
// and of swap against their full ends, and the load the line prints, against
// the cores it is shared by, since the bare load of a laptop and of a build
// server do not compare.
func TestEachLineThatMovesNamesItsFigure(t *testing.T) {
	kv, _ := calm().page(false)
	want := map[string]string{
		"disk": "disk_percent", "mem": "mem_percent", "load": "load5_per_core_percent",
		"cpu": "cpu_percent", "swap": "swap_percent", "status": "", "host": "",
	}
	for _, p := range kv.Pairs {
		if p.Figure != want[p.Key] {
			t.Errorf("%s names figure %q, want %q", p.Key, p.Figure, want[p.Key])
		}
		if _, ok := kv.Numbers[p.Figure]; p.Figure != "" && !ok {
			t.Errorf("%s names %q, which is not one of the page's numbers", p.Key, p.Figure)
		}
	}
}

// A line that could not be read has no number, so it names none: a figure
// naming a number the page leaves out is a trend drawn from nothing.
func TestALineWithoutItsNumberNamesNoFigure(t *testing.T) {
	f := calm()
	f.disk = diskFact{err: errors.New("denied")}
	f.cores = 0
	kv, _ := f.page(false)
	for _, p := range kv.Pairs {
		switch p.Key {
		case "disk":
			if p.Figure != "" {
				t.Errorf("the unread disk line names %q", p.Figure)
			}
		case "load":
			if p.Figure != "load1" {
				t.Errorf("load without a core count names %q, want load1", p.Figure)
			}
		}
	}
}

// The load line prints the five-minute load per core, so that is its number:
// the one-minute one it carried drew a trend, and handed -o json a figure, the
// line never said.
func TestTheLoadLinesNumberIsTheOneItPrints(t *testing.T) {
	kv, _ := calm().page(false)
	got, ok := kv.Numbers["load5_per_core_percent"]
	if !ok || fmt.Sprintf("%.0f%%/core", got) != "32%/core" {
		t.Errorf("load5_per_core_percent = %v (present: %v), want the 32%% the line prints", got, ok)
	}
	for _, p := range kv.Pairs {
		if p.Key == "load" && !strings.Contains(p.Value, "32%/core") {
			t.Errorf("the load line says %q", p.Value)
		}
	}
	if _, stale := kv.Numbers["load_per_core"]; stale {
		t.Error("the one-minute load per core, which no line prints, is still a number")
	}
}
