package app

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/pkg/view"
)

func digestOf(letter string) string { return strings.Repeat(letter, 64) }

func movedOver(name string, c plugindist.Cleared) plugindist.Upgraded {
	return plugindist.Upgraded{Report: plugindist.Report{Name: name, Version: "2.0.0", Digest: digestOf("f")},
		FromVersion: "1.0.0", FromDigest: digestOf("e"), Cleared: c}
}

// An approval is never withdrawn without a word, so the receipt says how many
// went with which bytes, which stay and until when, and what could not go.
func TestTheReceiptSaysWhatBecameOfTheOldBuilds(t *testing.T) {
	two := plugindist.Cleared{Removed: []string{digestOf("a"), digestOf("b")}, Bytes: 28 << 20}
	one := plugindist.Cleared{Removed: []string{digestOf("a")}, Bytes: 14 << 20}
	for name, tc := range map[string]struct {
		cleared plugindist.Cleared
		dryRun  bool
		want    []string
	}{
		"nothing older": {plugindist.Cleared{}, false, nil},
		"several":       {two, false, []string{"removed the 2 from before eeeeeeeeeeee and your approval of each, 28.0 MiB"}},
		"one":           {one, false, []string{"removed the one from before eeeeeeeeeeee and your approval of it, 14.0 MiB"}},
		"one approval stays": {plugindist.Cleared{Removed: two.Removed, Bytes: two.Bytes, Approved: two.Removed[:1]}, false,
			[]string{"removed the 2 from before eeeeeeeeeeee and your approval of 1 of them, 28.0 MiB"}},
		"every approval stays": {plugindist.Cleared{Removed: one.Removed, Bytes: one.Bytes, Approved: one.Removed}, false,
			[]string{"removed the one from before eeeeeeeeeeee, 14.0 MiB"}},
		"a preview": {two, true, []string{"would remove the 2 from before eeeeeeeeeeee and your approval of each, 28.0 MiB"}},
		"in use": {plugindist.Cleared{InUse: []string{digestOf("c")}}, false,
			[]string{"cccccccccccc stays while an open rta runs it; `rta plugin prune` removes it once that is closed"}},
		"a failure": {plugindist.Cleared{Removed: one.Removed, Bytes: one.Bytes, Problem: view.Errorf("plugin.prune.store", "not today")}, false,
			[]string{"removed the one from before eeeeeeeeeeee and your approval of it, 14.0 MiB",
				"not all removed: not today — `rta plugin prune` removes the rest"}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, p := range upgradeAnswer(movedOver("pg", tc.cleared), tc.dryRun).Pairs {
				if p.Key == "old builds" {
					got = append(got, p.Value)
				}
			}
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("old builds =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// A sweep adds it up in a section of its own, and what one plugin could not give
// up is a warning beside a row that still says it was upgraded.
func TestASweepAddsUpTheOldBuilds(t *testing.T) {
	outcomes := []plugindist.UpgradeOutcome{
		{Upgraded: movedOver("kube", plugindist.Cleared{Removed: []string{digestOf("a"), digestOf("b")}, Bytes: 20 << 20, InUse: []string{digestOf("c")}})},
		{Upgraded: movedOver("pg", plugindist.Cleared{Removed: []string{digestOf("d")}, Bytes: 10 << 20, Problem: view.Errorf("plugin.prune.store", "not today")})},
		{Upgraded: movedOver("s3", plugindist.Cleared{})},
	}
	v, verr := upgradeAllView(outcomes, nil, false)
	if verr != nil {
		t.Fatalf("a build that stayed failed the sweep: %v", verr)
	}
	s, ok := v.(view.Sections)
	if !ok || len(s.Items) != 2 || s.Items[1].ID != "old-builds" {
		t.Fatalf("view = %#v, want the upgrades and the old builds", v)
	}
	if got, want := pairText(s.Items[1].View.(view.KeyValue).Pairs),
		"3 builds of 2 plugins and your approval of each, 30.0 MiB"; !strings.Contains(got, want) ||
		!strings.Contains(got, "an open rta runs an old build of kube") {
		t.Errorf("old builds = %q, want %q and kube's still in use", got, want)
	}
	outcomes[1].Cleared.Approved = outcomes[1].Cleared.Removed
	v, _ = upgradeAllView(outcomes, nil, false)
	if got, want := pairText(v.(view.Sections).Items[1].View.(view.KeyValue).Pairs), "and your approval of 2 of them"; !strings.Contains(got, want) {
		t.Errorf("old builds = %q, want %q: one approval stays", got, want)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0].Message, "pg were not all removed: not today") {
		t.Errorf("warnings = %+v, want pg's", s.Warnings)
	}
	for _, row := range s.Items[0].View.(view.Table).Rows {
		if row[3] != "upgraded" {
			t.Errorf("%s = %q, want upgraded", row[0], row[3])
		}
	}
	if v, _ := upgradeAllView(outcomes[2:], nil, false); len(v.(view.Table).Rows) != 1 {
		t.Error("a sweep that cleared nothing has no table")
	}
	preview, _ := upgradeAllView(outcomes[:1], nil, true)
	if p := preview.(view.Sections).Items[1].View.(view.KeyValue).Pairs[0]; p.Key != "would be removed" {
		t.Errorf("a preview says %q", p.Key)
	}
}

// A build that cannot go is a warning beside what went, and an exit that is not 0.
func TestAPruneThatCouldNotFinishSaysWhatWentAndWhatDidNot(t *testing.T) {
	pruned := []plugindist.Pruned{
		{Name: "kube", Kept: []string{digestOf("f")}, Removed: []string{digestOf("a")}, Bytes: 14 << 20},
		{Name: "pg", Kept: []string{digestOf("e")}, Problem: view.Errorf("plugin.prune.store", "not today")},
	}
	v, some := pruneView(pruned, 0, 0, false)
	s, ok := v.(view.Sections)
	if !ok || !some || len(s.Items[0].View.(view.Table).Rows) != 3 || len(s.Warnings) != 1 ||
		!strings.Contains(s.Warnings[0].Message, "pg were not all removed: not today") {
		t.Fatalf("page = %#v, want both plugins and a warning about pg", v)
	}
	if verr := pruneIncomplete(pruned); verr == nil || !strings.Contains(verr.Message, "old build of pg") {
		t.Errorf("ends with %v, want a refusal that names pg", verr)
	}
	if verr := pruneIncomplete(pruned[:1]); verr != nil {
		t.Errorf("a prune that finished ends with %v", verr)
	}
}

// A prune names the build an open rta still runs, and asks nothing when there is
// nothing it would remove.
func TestAPruneSaysWhatStaysUntilAnRtaIsClosed(t *testing.T) {
	inUse := plugindist.Pruned{Name: "pg", Kept: []string{digestOf("f")}, InUse: []string{digestOf("a")}}
	v, some := pruneView([]plugindist.Pruned{inUse}, 0, 0, true)
	if some {
		t.Error("a page that removes nothing says it does")
	}
	row := v.(view.Table).Rows[0]
	if want := "ffffffffffff, and until the rta that runs it is closed aaaaaaaaaaaa"; row[1] != want || row[2] != "none" {
		t.Errorf("row = %q, want %q kept and none removed", row, want)
	}

	gone := inUse
	gone.Removed, gone.Bytes = []string{digestOf("b")}, 14<<20
	if v, some = pruneView([]plugindist.Pruned{gone}, 0, 0, false); !some || v.(view.Table).Rows[0][2] != "bbbbbbbbbbbb" {
		t.Errorf("page = %#v, some = %v; want the build it removed", v, some)
	}
	if _, some = pruneView(nil, 2, 20, false); !some {
		t.Error("private copies that went are something")
	}
	if v, some = pruneView(nil, 0, 0, false); some || !strings.Contains(v.(view.Text).Body, "nothing to prune") {
		t.Errorf("page = %#v, some = %v; want nothing", v, some)
	}
}
