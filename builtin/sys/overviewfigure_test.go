package sys

import (
	"errors"
	"testing"
)

// Each line that moves names the number it is the sentence of, which is what
// a dashboard tile draws a trend of: the share of a disk, of memory, of the CPU
// and of swap against their full ends, and load against the cores it is shared
// by, since the bare load of a laptop and of a build server do not compare.
func TestEachLineThatMovesNamesItsFigure(t *testing.T) {
	kv, _ := calm().page()
	want := map[string]string{
		"disk": "disk_percent", "mem": "mem_percent", "load": "load_per_core",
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
	kv, _ := f.page()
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
