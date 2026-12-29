package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// thingsMoved is a move of the plugin demo off a build that had demo.old.list to one that has
// demo.thing.list in its place.
func thingsMoved() plugindist.Upgraded {
	declares := func(ids ...string) plugin.Plugin {
		p := plugin.Plugin{Name: "demo"}
		for _, id := range ids {
			p.Capabilities = append(p.Capabilities, plugin.Capability{ID: id})
		}
		return p
	}
	return plugindist.Upgraded{
		Report: plugindist.Report{Name: "demo", Version: "2.0.0", Digest: strings.Repeat("d", 64),
			Declared: declares("demo.thing.list", "demo.thing.rm")},
		FromVersion: "1.0.0", FromDigest: strings.Repeat("a", 64), FromDeclared: declares("demo.old.list", "demo.thing.rm"),
	}
}

// A capability the new build no longer has is still named by what the operator wrote for the
// old one. A role with one line of it is refused whole, which was met at the next issue, and a
// tile of one is left off the screen without a word: the receipt of the move names both, and
// what else is written of the plugin is left out of it.
func TestAMoveNamesTheRolesAndTilesOfWhatTheNewBuildDropped(t *testing.T) {
	isolate(t)
	writeConfig(t, `roles:
  look:
    grants:
      - demo.old.list one
      - demo.old.list two --profile lab
      - demo.thing.rm
  other:
    grants:
      - demo.old.list
  fine:
    grants:
      - demo.thing.rm
      - demo
dashboard:
  add:
    - id: demo.old.list
    - id: demo.thing.list
  views:
    ops:
      tiles:
        - id: demo.old.list
          with: {name: one}
`)
	const roles, tiles = "2 roles (look, other) name demo.old.list, which demo@dddddddddddd does not have, and ",
		"2 dashboard tiles name demo.old.list, which demo@dddddddddddd does not have, and "
	const way = " — `rta config check` names each line, and what may take its place"
	for dryRun, want := range map[bool][]string{
		false: {roles + "`rta grant issue` refuses them" + way, tiles + "draw nothing" + way},
		true:  {roles + "`rta grant issue` will refuse them after the upgrade" + way, tiles + "will draw nothing after the upgrade" + way},
	} {
		got := pairsKeyed(leftBehind(thingsMoved(), dryRun), "your roles", "your dashboard")
		if !slices.Equal(got, want) {
			t.Errorf("dry run %v: the receipt says\n%s\nwant\n%s", dryRun, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	swept := sweepLeftBehind([]plugindist.UpgradeOutcome{{Upgraded: thingsMoved()}}, false)
	if got := pairsKeyed(swept, "demo"); len(got) != 2 {
		t.Errorf("a sweep says %q", got)
	}

	writeConfig(t, "roles:\n  fine:\n    grants:\n      - demo.thing.rm\n")
	if got := leftBehind(thingsMoved(), false); len(got) != 0 {
		t.Errorf("with nothing that names what was dropped, the receipt says %q", pairText(got))
	}
}

// pairsKeyed is the values of the pairs under keys, in their order.
func pairsKeyed(pairs []view.Pair, keys ...string) []string {
	var out []string
	for _, p := range pairs {
		if slices.Contains(keys, p.Key) {
			out = append(out, p.Value)
		}
	}
	return out
}

// A grant on what was dropped is not issued again for the new build, which has nothing for it
// to be on, and `rta grant allow` was named for it all the same.
func TestAGrantOnWhatWasDroppedIsNotSaidToBeIssuedAgain(t *testing.T) {
	isolate(t)
	up, now := thingsMoved(), time.Now()
	stand := func(targets ...string) {
		t.Helper()
		var grants []grant.Grant
		for _, target := range targets {
			grants = append(grants, grant.Grant{Target: target, Agent: "claude", Digest: up.FromDigest, Issued: now, Expires: now.Add(time.Hour)})
		}
		if verr := grant.Save(grants); verr != nil {
			t.Fatal(verr)
		}
	}
	stand("demo.old.list", "demo.thing.rm")
	got := pairsKeyed(leftBehind(up, false), "your grants")
	want := []string{
		"1 grant issued against demo@aaaaaaaaaaaa authorizes nothing now: demo.thing.rm — `rta grant allow` issues it again for demo@dddddddddddd",
		"1 grant issued against demo@aaaaaaaaaaaa authorizes nothing now: demo.old.list — demo@dddddddddddd does not have it, so there is none to issue again",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the receipt says\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// And doctor, which names each until it is over, says the same of it.
	reg, _ := partly(t)
	stand("demo.thing.show", "demo.old.list")
	var rows []string
	doctorGrants(reg, func(_, status, detail string) {
		if status == "warn" {
			rows = append(rows, detail)
		}
	})
	if len(rows) != 2 || !strings.Contains(rows[0], "nothing: demo.thing.show — ") ||
		rows[1] != "1 grant names a capability its plugin does not have in the build installed now, so it authorizes nothing: demo.old.list — `rta grant revoke` takes it off the list" {
		t.Errorf("doctor says %q", rows)
	}
}
