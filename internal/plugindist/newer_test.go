package plugindist

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// newerBuild builds the host's own fixture of a plugin that speaks a later
// contract, once for all the tests here.
func newerBuild(ldflags string) func() (string, error) {
	return sync.OnceValues(func() (string, error) {
		dir, err := os.MkdirTemp(builtDir, "newer-*")
		if err != nil {
			return "", err
		}
		path := filepath.Join(dir, pluginhost.BinaryName("newer"))
		if out, err := exec.Command("go", "build", "-ldflags="+ldflags, "-o", path, "../pluginhost/testdata/newerplugin").CombinedOutput(); err != nil {
			return "", fmt.Errorf("%w: %s", err, out)
		}
		return path, nil
	})
}

var (
	buildNewer       = newerBuild("")
	buildNewerBefore = newerBuild("-X main.release=before")
	buildNewerAfter  = newerBuild("-X main.release=after")
	buildNewerLooser = newerBuild("-X main.release=looser")
)

// newer is 9.0.0, whose newer.item.wipe declares a restriction this rta does not
// know, newerBefore the 8.0.0 that had no such capability, newerAfter the 10.0.0
// that has it and no longer restricts it, and newerLooser the 10.0.0 that restricts
// it by the same name and to something else.
func newer(t *testing.T) string       { return builtNewer(t, buildNewer) }
func newerBefore(t *testing.T) string { return builtNewer(t, buildNewerBefore) }
func newerAfter(t *testing.T) string  { return builtNewer(t, buildNewerAfter) }
func newerLooser(t *testing.T) string { return builtNewer(t, buildNewerLooser) }

func builtNewer(t *testing.T, build func() (string, error)) string {
	t.Helper()
	path, err := build()
	if err != nil {
		t.Fatalf("building the newer plugin: %v", err)
	}
	return path
}

// newerManifest claims 9.0.0 with the capabilities named, each at its class.
func newerManifest(t *testing.T, claims ...string) string {
	t.Helper()
	return newerManifestOf(t, "9.0.0", newer(t), claims...)
}

func newerManifestOf(t *testing.T, version, artifact string, claims ...string) string {
	t.Helper()
	doc := fmt.Sprintf("name: newer\nversion: %s\nsummary: built on a later SDK\nplatforms:\n"+
		"  - os: %s\n    arch: %s\n    url: %s\n    sha256: %s\ncapabilities:\n",
		version, runtimeGOOS(), runtimeGOARCH(), fileURL(artifact), sha256Of(t, artifact))
	for _, claim := range claims {
		id, safety, _ := strings.Cut(claim, " ")
		doc += "  - id: " + id + "\n    safety: " + safety + "\n"
	}
	return doc
}

// attachNewer makes an index called "lab" carrying one manifest of the plugin.
func attachNewer(t *testing.T, manifest string) {
	t.Helper()
	repo := gitFixture(t, map[string]string{"newer": manifest})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatal(verr)
	}
}

// A plugin this rta runs a part of installs for that part, and what it refuses
// is in the report beside it. The index is held to everything the artifact
// declares: a claim that is true of a capability rta will not run is not a lie,
// and one that leaves it out is, since the next rta runs it.
func TestAPluginPartlyRefusedInstallsAgainstAllItDeclares(t *testing.T) {
	testData(t)
	attachNewer(t, newerManifest(t, "newer.item.list read", "newer.item.map read", "newer.item.page read",
		"newer.item.wipe destructive"))
	rep, verr := Install(context.Background(), "newer")
	if verr != nil {
		t.Fatalf("install: %v (hint: %s)", verr, verr.Hint)
	}
	if len(rep.Refused) != 1 || rep.Refused[0].Capability.ID != "newer.item.wipe" {
		t.Errorf("the report says %+v is refused", rep.Refused)
	}
	if len(rep.Declared.Capabilities) != 3 || slices.ContainsFunc(rep.Declared.Capabilities, func(c plugin.Capability) bool {
		return c.ID == "newer.item.wipe"
	}) {
		t.Errorf("the report declares %+v", rep.Declared.Capabilities)
	}
}

func TestAnIndexThatLeavesOutARefusedCapabilityIsRefused(t *testing.T) {
	testData(t)
	attachNewer(t, newerManifest(t, "newer.item.list read", "newer.item.map read", "newer.item.page read"))
	_, verr := Install(context.Background(), "newer")
	if verr == nil || verr.Code != "plugin.install.claims" || !strings.Contains(verr.Message, "newer.item.wipe") {
		t.Errorf("install: %v", verr)
	}
	assertNothingInstalled(t, sha256Of(t, newer(t)))
}

// What a sweep holds an upgrade for is in the declaration whether or not this
// rta runs it: a destructive capability that arrives with a restriction rta does
// not know is refused today and runs on the day rta is upgraded, with nobody
// asked in between.
func TestARefusedCapabilityIsWeighedLikeAnyOther(t *testing.T) {
	show := plugin.Capability{ID: "demo.show", Safety: plugin.Read}
	old := declaration{Plugin: plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{show}}}
	next := old
	next.refused = []registry.Refused{{Capability: plugin.Capability{ID: "demo.wipe", Safety: plugin.Destructive},
		Unknown: []string{`the restriction "two_person"`}}}
	if grew := widenings(old, next); len(grew) != 1 || !strings.Contains(grew[0], "+ demo.wipe  destructive") {
		t.Errorf("the sweep weighs %q", grew)
	}
	// And one that ran before and is refused now is not one that went away.
	if diff := declarationDiff(next, next); len(diff) != 0 {
		t.Errorf("a declaration differs from itself: %q", diff)
	}
	if len(old.Capabilities) != 1 {
		t.Errorf("weighing a declaration changed it: %+v", old.Capabilities)
	}
}

// And the sweep that meets one holds the plugin back for it, as it does for a
// destructive capability this rta runs.
func TestASweepHoldsBackARefusedCapabilityThatArrives(t *testing.T) {
	testData(t)
	was := []string{"newer.item.list read", "newer.item.map read", "newer.item.page read"}
	attachNewer(t, newerManifestOf(t, "8.0.0", newerBefore(t), was...))
	first, verr := Install(context.Background(), "newer")
	if verr != nil {
		t.Fatalf("install: %v (hint: %s)", verr, verr.Hint)
	}
	writeManifests(t, labRepo(t), map[string]string{"newer": newerManifest(t, append(was, "newer.item.wipe destructive")...)})
	commitAll(t, labRepo(t), "9.0.0")
	if verr := UpdateIndex(context.Background(), "lab"); verr != nil {
		t.Fatal(verr)
	}

	outcomes := UpgradeAll(context.Background(), "", nil)
	if len(outcomes) != 1 || !outcomes[0].Skipped() || outcomes[0].Problem != nil ||
		len(outcomes[0].Widenings) != 1 || !strings.Contains(outcomes[0].Widenings[0], "newer.item.wipe") {
		t.Errorf("the sweep answered %+v", outcomes)
	}
	if e, held := LockedFor("newer"); !held || e.Digest != first.Digest {
		t.Errorf("a held-back upgrade moved the pin to %+v", e)
	}
	// Both builds say they run the same program, the second behind a setting only the
	// refused capability reads, so that is no news of the program.
	up, verr := Upgrade(context.Background(), "newer")
	if verr != nil || len(up.Diff) != 1 || !strings.Contains(up.Diff[0], "newer.item.wipe") {
		t.Errorf("the upgrade somebody asked for says %q (%v)", up.Diff, verr)
	}
}

// What rta does not know of a capability is what keeps it from running, so a build
// that stops saying it opens the capability: to its operator, and to an agent that
// was refused it on every call. Nothing else about the two declarations need
// differ. A build that starts saying it closes it, which is news the receipt owes
// whoever ran it yesterday, and nothing to weigh.
func TestAnUnknownRestrictionThatGoesAwayIsGrowth(t *testing.T) {
	watch := plugin.Capability{ID: "demo.watch", Safety: plugin.Read}
	runs := declaration{Plugin: plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{watch}}}
	refusedFor := func(c plugin.Capability, unknown ...string) declaration {
		return declaration{Plugin: plugin.Plugin{Name: "demo"},
			refused: []registry.Refused{{Capability: c, Unknown: unknown}}}
	}
	const person, night = `the restriction "two_person"`, `the restriction "not_at_night"`
	classless := watch
	classless.Safety = ""
	for _, tc := range []struct {
		name      string
		old, next declaration
		diff      []string
		widens    int
	}{
		{"it runs now", refusedFor(watch, person), runs,
			[]string{`! demo.watch  no longer declares the restriction "two_person", which this rta does not know; ` +
				"runs, where it was refused"}, 1},
		{"it is refused for less", refusedFor(watch, person, night), refusedFor(watch, night),
			[]string{`! demo.watch  no longer declares the restriction "two_person", which this rta does not know`}, 1},
		{"it is refused now", runs, refusedFor(watch, person),
			[]string{`! demo.watch  now declares the restriction "two_person", which this rta does not know; ` +
				"refused, where it ran"}, 0},
		{"it is refused for more", refusedFor(watch, night), refusedFor(watch, night, person),
			[]string{`! demo.watch  now declares the restriction "two_person", which this rta does not know`}, 0},
		{"one is exchanged for another", refusedFor(watch, night), refusedFor(watch, person),
			[]string{`! demo.watch  no longer declares the restriction "not_at_night", which this rta does not know`,
				`! demo.watch  now declares the restriction "two_person", which this rta does not know`}, 1},
		{"its class is one rta knows now", refusedFor(classless, "a safety class"), runs,
			[]string{"! demo.watch  a class this rta does not know → read",
				"! demo.watch  no longer declares a safety class, which this rta does not know; runs, where it was refused",
				"! demo.watch  no longer needs a grant"}, 3},
		{"nothing changed", refusedFor(watch, night, person), refusedFor(watch, person, night), nil, 0},
	} {
		if diff := declarationDiff(tc.old, tc.next); !slices.Equal(diff, tc.diff) {
			t.Errorf("%s: the diff is %q, want %q", tc.name, diff, tc.diff)
		}
		if grew := widenings(tc.old, tc.next); len(grew) != tc.widens {
			t.Errorf("%s: a sweep is held by %q, want %d lines", tc.name, grew, tc.widens)
		}
	}
}

// A restriction keeps its name and changes what it asks: three people, then one. This
// rta refuses the capability in both builds and cannot read either value, so it cannot
// say which is the looser, and on the day it is upgraded it runs the one it was given.
// What it can say is that the two are not the same, and that is a decision.
func TestAnUnknownRestrictionThatSaysSomethingElseIsGrowth(t *testing.T) {
	const approvers, night = `the restriction "approvers"`, `the restriction "not_at_night"`
	asking := func(said map[string][]string, unknown ...string) declaration {
		return declaration{Plugin: plugin.Plugin{Name: "demo"},
			refused: []registry.Refused{{Capability: plugin.Capability{ID: "demo.wipe", Safety: plugin.Read}, Unknown: unknown}},
			later:   map[string]map[string][]string{"demo.wipe": said}}
	}
	three, one := map[string][]string{"#29": {"3"}}, map[string][]string{"#29": {"1"}}
	const changed = `! demo.wipe  still declares the restriction "approvers", which this rta does not know; ` +
		"what this rta cannot read of it has changed, so it may restrict less"
	for _, tc := range []struct {
		name      string
		old, next declaration
		diff      []string
		widens    int
	}{
		{"it says something else", asking(three, approvers), asking(one, approvers), []string{changed}, 1},
		{"it says the same", asking(three, approvers), asking(three, approvers), nil, 0},
		// One of two inputs loses it, and the name stays for the other.
		{"it is gone from one of the places it was in",
			asking(map[string][]string{".inputs[a]#29": {"3"}, ".inputs[b]#29": {"3"}}, approvers),
			asking(map[string][]string{".inputs[b]#29": {"3"}}, approvers), []string{changed}, 1},
		// What only the new build says is what the new name is for, or restricts
		// nothing, since a restriction is named.
		{"another is added", asking(three, approvers), asking(map[string][]string{"#29": {"3"}, "#30": {"22:00"}}, approvers, night),
			[]string{`! demo.wipe  now declares the restriction "not_at_night", which this rta does not know`}, 0},
		// And what only the old one said is what the lost name was for.
		{"another is dropped", asking(map[string][]string{"#29": {"3"}, "#30": {"22:00"}}, approvers, night), asking(three, approvers),
			[]string{`! demo.wipe  no longer declares the restriction "not_at_night", which this rta does not know`}, 1},
		{"another is added and it says something else", asking(three, approvers),
			asking(map[string][]string{"#29": {"1"}, "#30": {"22:00"}}, approvers, night),
			[]string{`! demo.wipe  now declares the restriction "not_at_night", which this rta does not know`, changed}, 1},
	} {
		if diff := declarationDiff(tc.old, tc.next); !slices.Equal(diff, tc.diff) {
			t.Errorf("%s: the diff is %q, want %q", tc.name, diff, tc.diff)
		}
		if grew := widenings(tc.old, tc.next); len(grew) != tc.widens {
			t.Errorf("%s: a sweep is held by %q, want %d lines", tc.name, grew, tc.widens)
		}
	}
}

// The sweep is where nobody is reading, so it is where both have to stop.
func TestASweepHoldsBackABuildThatLoosensAnUnknownRestriction(t *testing.T) {
	claims := []string{"newer.item.list read", "newer.item.map read", "newer.item.page read", "newer.item.wipe destructive"}
	for name, tc := range map[string]struct {
		next              func(*testing.T) string
		held, onceUpgrade string
	}{
		"dropped": {newerAfter, `newer.item.wipe  no longer declares the restriction "two_person"`, "runs, where it was refused"},
		"changed": {newerLooser, `newer.item.wipe  still declares the restriction "two_person"`, "it may restrict less"},
	} {
		t.Run(name, func(t *testing.T) {
			testData(t)
			attachNewer(t, newerManifest(t, claims...))
			first, verr := Install(context.Background(), "newer")
			if verr != nil {
				t.Fatalf("install: %v (hint: %s)", verr, verr.Hint)
			}
			writeManifests(t, labRepo(t), map[string]string{"newer": newerManifestOf(t, "10.0.0", tc.next(t), claims...)})
			commitAll(t, labRepo(t), "10.0.0")
			if verr := UpdateIndex(context.Background(), "lab"); verr != nil {
				t.Fatal(verr)
			}

			outcomes := UpgradeAll(context.Background(), "", nil)
			if len(outcomes) != 1 || !outcomes[0].Skipped() || outcomes[0].Problem != nil || len(outcomes[0].Widenings) != 1 ||
				!strings.Contains(outcomes[0].Widenings[0], tc.held) {
				t.Errorf("the sweep answered %+v", outcomes)
			}
			if e, held := LockedFor("newer"); !held || e.Digest != first.Digest {
				t.Errorf("a held-back upgrade moved the pin to %+v", e)
			}
			// Named, it is upgraded, and the receipt says what changed.
			up, verr := Upgrade(context.Background(), "newer")
			if verr != nil || len(up.Diff) != 1 || !strings.Contains(up.Diff[0], tc.onceUpgrade) {
				t.Errorf("the upgrade somebody asked for says %q (%v)", up.Diff, verr)
			}
		})
	}
}

// A class rta has never heard of cannot be compared with what an index claims,
// and is this rta's shortcoming and not the index's lie.
func TestAClassThisRtaDoesNotKnowIsNotAnIndexsLie(t *testing.T) {
	listed := Listed{Index: "lab", Manifest: Manifest{Name: "demo", Capabilities: []CapabilityClaim{{ID: "demo.wipe", Safety: "read"}}}}
	verr := verifyClaims(listed, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{{ID: "demo.wipe"}}})
	if verr == nil || verr.Code != registry.CodeRefused || !strings.Contains(verr.Hint, "upgrade rta") {
		t.Errorf("it is refused with %v", verr)
	}
}

// A manifest and a reference page are read by people deciding what to install,
// so neither is written from half a declaration.
func TestADeclarationThisRtaReadsPartOfIsNotWrittenDown(t *testing.T) {
	testData(t)
	_, verr := Describe(context.Background(), newer(t))
	if verr == nil || verr.Code != registry.CodeRefused || !strings.Contains(verr.Message, "newer.item.wipe") ||
		!strings.Contains(verr.Hint, "upgrade rta") {
		t.Errorf("it is described with %v", verr)
	}
}
