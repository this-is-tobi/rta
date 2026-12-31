package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A name and --all say two different things about what to touch, and a bulk
// flag that quietly won an argument with an explicit argument would be the
// worst of the three possible behaviours. `profile repin` settled the grammar;
// these commands follow it rather than inventing a second one.
func TestBulkPluginCommandsRefuseAnAmbiguousScope(t *testing.T) {
	cases := []struct {
		name string
		args []string
		says string
	}{
		{"upgrade with neither", []string{"plugin", "upgrade"}, "name a plugin, or pass --all"},
		{"upgrade with both", []string{"plugin", "upgrade", "pg", "--all"}, "say two different things"},
		{"untrust with neither", []string{"plugin", "untrust"}, "name a plugin, or pass --all"},
		{"untrust with both", []string{"plugin", "untrust", "pg", "--all"}, "say two different things"},
		{"remove with neither", []string{"plugin", "remove"}, "name a plugin, or pass --all"},
		{"remove with both", []string{"plugin", "remove", "pg", "--all"}, "say two different things"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := run(t, registry.New(), tc.args...)
			verr := refusal(t, err)
			if !strings.Contains(verr.Message, tc.says) {
				t.Errorf("message = %q, want it to say %q", verr.Message, tc.says)
			}
			if !strings.HasSuffix(verr.Code, ".scope") {
				t.Errorf("code = %q, want a scope refusal", verr.Code)
			}
		})
	}
}

// --index narrows which supply chain a sweep pulls from, which is a statement
// about a set. Against one named plugin there is no set to narrow — the lock
// already records the index it came from — so accepting the flag there would
// be accepting a filter that either agrees with the record or contradicts it,
// and neither is worth a code path.
func TestTheIndexFilterIsRefusedWithoutASweep(t *testing.T) {
	_, _, err := run(t, registry.New(), "plugin", "upgrade", "pg", "--index", "official")
	verr := refusal(t, err)
	if !strings.Contains(verr.Message, "--index narrows a sweep") {
		t.Errorf("message = %q, want it to say what --index is for", verr.Message)
	}
}

// Sweeping the whole trust store or the whole managed store is a different
// size of act from the single-name form, and `plugin rm` already holds
// that line for one plugin. Neither may proceed on a bare command.
func TestBulkWithdrawalsNeedConfirmation(t *testing.T) {
	for _, args := range [][]string{
		{"plugin", "untrust", "--all"},
		{"plugin", "remove", "--all"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			_, _, err := run(t, registry.New(), args...)
			verr := refusal(t, err)
			if verr.Code != CodeConfirmRequired {
				t.Errorf("code = %q, want %q", verr.Code, CodeConfirmRequired)
			}
			if !strings.Contains(verr.Hint, "--yes") {
				t.Errorf("hint = %q, want it to name --yes", verr.Hint)
			}
		})
	}
}

// With nothing installed there is nothing to sweep, and that is an answer
// rather than a failure — the shape `plugin outdated` already has.
func TestASweepWithNothingInstalledSaysSo(t *testing.T) {
	for _, args := range [][]string{
		{"plugin", "upgrade", "--all"},
		{"plugin", "untrust", "--all", "--yes"},
		{"plugin", "remove", "--all", "--yes"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, errOut, err := run(t, registry.New(), args...)
			if err != nil {
				t.Fatalf("%v failed: %v (%s)", args, err, errOut)
			}
			if !strings.Contains(out, "no plugin") && !strings.Contains(out, "nothing") {
				t.Errorf("out = %q, want it to say there was nothing to do", out)
			}
		})
	}
}

// A sweep reads each index as it was last updated, as `upgrade <name>` does, and
// its table says "up to date" beside a plugin whose index has since moved on. The
// one-plugin receipt names the command that would change the answer and the sweep
// named none — on a screen, since a program reads the table and nothing beside it.
func TestASweepNamesTheIndexUpdateThatCouldChangeIt(t *testing.T) {
	outcome := func(name string, still bool) plugindist.UpgradeOutcome {
		return plugindist.UpgradeOutcome{Upgraded: plugindist.Upgraded{
			Report:     plugindist.Report{Name: name, Version: "1.2.0", Digest: strings.Repeat("e", 64)},
			FromDigest: strings.Repeat("a", 64), FromVersion: "1.1.0", UpToDate: still}}
	}
	still, moved := outcome("pg", true), outcome("kube", false)
	for name, tc := range map[string]struct {
		outcomes []plugindist.UpgradeOutcome
		args     []string
		said     bool
	}{
		"nothing moved":        {[]plugindist.UpgradeOutcome{still}, nil, true},
		"a dry run":            {[]plugindist.UpgradeOutcome{still}, []string{"--dry-run"}, true},
		"one stayed":           {[]plugindist.UpgradeOutcome{moved, still}, nil, true},
		"every one of them":    {[]plugindist.UpgradeOutcome{moved}, nil, false},
		"no plugin installed":  {nil, nil, false},
		"read by a program":    {[]plugindist.UpgradeOutcome{still}, []string{"-o", "json"}, false},
		"a preview for a file": {[]plugindist.UpgradeOutcome{still}, []string{"--dry-run", "-o", "csv"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			sweep := func(context.Context, string, func(done, of int)) []plugindist.UpgradeOutcome { return tc.outcomes }
			was, wasPreview := upgradeEveryPlugin, previewUpgradeEveryPlugin
			t.Cleanup(func() { upgradeEveryPlugin, previewUpgradeEveryPlugin = was, wasPreview })
			upgradeEveryPlugin, previewUpgradeEveryPlugin = sweep, sweep

			out, errOut, err := run(t, registry.New(), append([]string{"plugin", "upgrade", "--all"}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(errOut, "as last updated") && strings.Contains(errOut, "`rta plugin index update`"); got != tc.said {
				t.Errorf("stderr = %q, want the index update named: %v", errOut, tc.said)
			}
			if strings.Contains(out, "index update") {
				t.Errorf("the answer itself holds the note: %q", out)
			}
		})
	}
}

// `outdated` answers from the same copy of the index, and with nothing to list its
// sentence read as a verdict on the repository.
func TestNothingOutdatedNamesTheIndexUpdateThatCouldChangeIt(t *testing.T) {
	for _, index := range []string{"", "official"} {
		if got := nothingOutdated(index); !strings.Contains(got, "as last updated") ||
			!strings.Contains(got, "`rta plugin index update`") || !strings.Contains(got, index) {
			t.Errorf("nothing outdated in %q = %q", index, got)
		}
	}
	// With no plugin installed there is no index to be behind.
	out, _, err := run(t, registry.New(), "plugin", "outdated", "-o", "md")
	if err != nil || strings.Contains(out, "index update") {
		t.Errorf("out = %q, %v", out, err)
	}
}

// A record that does not parse lists nothing, and a sweep took that for
// nothing to do: `remove --all` and `upgrade --all` answered "no plugin is
// installed" over every plugin the record holds. Each refuses as the
// single-name form does, the preview included.
func TestASweepOverALockThatDoesNotParseRefuses(t *testing.T) {
	run := session(t, registry.New())
	if err := os.MkdirAll(filepath.Dir(plugindist.LockPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugindist.LockPath(), []byte(`{"plugins":[{"name":"pg","digest":"cc"},]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"plugin", "upgrade", "--all"},
		{"plugin", "upgrade", "--all", "--dry-run"},
		{"plugin", "remove", "--all", "--yes"},
		{"plugin", "remove", "--all", "--dry-run"},
	} {
		_, _, err := run(args...)
		if verr := refusal(t, err); verr.Code != "plugin.lock.unreadable" {
			t.Errorf("%v = %s (%s), want plugin.lock.unreadable", args, verr.Code, verr.Message)
		}
	}
}

// `outdated --index` answers the same question against one supply chain. It
// reads nothing and fetches nothing, so the only thing to hold it to is that
// the flag exists and narrows rather than being ignored.
func TestOutdatedAcceptsAnIndexFilter(t *testing.T) {
	// md, which draws an empty listing's sentence wherever it is written.
	out, errOut, err := run(t, registry.New(), "plugin", "outdated", "--index", "official", "-o", "md")
	if err != nil {
		t.Fatalf("outdated --index failed: %v (%s)", err, errOut)
	}
	if !strings.Contains(out, "no plugin is installed") {
		t.Errorf("out = %q", out)
	}
}

// An empty plugin listing is a sentence on a screen and a table to a parser.
// The sentence in place of the table was what every format got: `-o json |
// jq '.rows[]'` met a text view, and -o csv refused one and exited 2. Pretty
// output into a pipe is a parser's too, so it gets the headings.
//
// `plugin trust` with nothing waiting answered with key/value pairs, so its
// shape changed on the machine with nothing to approve. Discovery reads $PATH
// and the system root, so both are emptied: a developer's own installed
// plugins are not this test's to find.
func TestAnEmptyPluginListingIsATableToAParser(t *testing.T) {
	saved := isTTY
	t.Cleanup(func() { isTTY = saved })
	t.Setenv("PATH", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", t.TempDir())
	for _, c := range []struct {
		args        []string
		say, header string
	}{
		{[]string{"plugin", "outdated"}, "no plugin is installed", "Plugin,Installed,Available,Index"},
		{[]string{"plugin", "index", "list"}, "no index is attached", "Index,Origin,Pinned,Plugins,Problems"},
		{[]string{"plugin", "access"}, "No installed plugin asks", "Plugin,Asks For,Status,Next"},
		{[]string{"plugin", "trust"}, "Nothing is waiting", "Plugin,Digest,Artifact,To Load It"},
	} {
		name := strings.Join(c.args, " ")
		isTTY = func() bool { return true }
		out, errOut, err := run(t, registry.New(), append(c.args, "-o", "pretty")...)
		if err != nil || !strings.Contains(out, c.say) {
			t.Errorf("%s: pretty on a terminal = %q (%v, %s), want the sentence", name, out, err, errOut)
		}
		isTTY = func() bool { return false }
		out, errOut, err = run(t, registry.New(), append(c.args, "-o", "pretty")...)
		if err != nil || strings.Contains(out, c.say) || !strings.Contains(out, strings.ToUpper(strings.Split(c.header, ",")[0])) {
			t.Errorf("%s: pretty into a pipe = %q (%v, %s), want the headings and no sentence", name, out, err, errOut)
		}
		out, errOut, err = run(t, registry.New(), append(c.args, "-o", "md")...)
		if err != nil || !strings.Contains(out, c.say) {
			t.Errorf("%s: md = %q (%v, %s), want the sentence", name, out, err, errOut)
		}
		out, errOut, err = run(t, registry.New(), append(c.args, "-o", "csv")...)
		if err != nil || strings.TrimSpace(out) != c.header {
			t.Errorf("%s: csv = %q (%v, %s), want the header row alone", name, out, err, errOut)
		}
	}
}

// The sweep's report is where an operator finds out what happened, and the two
// things it must never blur are "moved" and "held back". A skipped plugin that
// rendered like an upgraded one would be a silent failure of the guard; a
// skipped plugin that rendered like a crash would send somebody debugging an
// index that is fine.
func TestTheSweepReportSeparatesMovedHeldBackAndFailed(t *testing.T) {
	outcomes := []plugindist.UpgradeOutcome{
		{Upgraded: plugindist.Upgraded{
			Report:     plugindist.Report{Name: "cnpg", Version: "0.4.0", Digest: "bbbbbbbbbbbbbbbb"},
			FromDigest: "aaaaaaaaaaaaaaaa", FromVersion: "0.3.0",
			Diff: []string{"+ cnpg.backup.list  read"}}},
		{Upgraded: plugindist.Upgraded{
			Report:     plugindist.Report{Name: "kube", Version: "0.9.0", Digest: "dddddddddddddddd"},
			FromDigest: "cccccccccccccccc", FromVersion: "0.9.0",
			Widenings: []string{"+ kube.node.drain  destructive, needs a grant"}}},
		{Upgraded: plugindist.Upgraded{
			Report: plugindist.Report{Name: "pg", Version: "1.2.0", Digest: "eeeeeeeeeeeeeeee"},
			// An index that has not moved: the pin stands and nothing was fetched.
			FromDigest: "eeeeeeeeeeeeeeee", FromVersion: "1.2.0", UpToDate: true}},
		{Upgraded: plugindist.Upgraded{Report: plugindist.Report{Name: "ghost", Index: "gone"}},
			Problem: view.Errorf("plugin.install.index", "no index called gone is attached")},
	}

	// A dry run held nothing back and upgraded nothing, and its refusal said
	// both as done.
	if _, preview := upgradeAllView(outcomes, nil, true); preview == nil ||
		preview.Message != "1 plugin would be held back (kube), 1 plugin failed (ghost)" ||
		!strings.Contains(preview.Hint, "would be upgraded") || strings.Contains(preview.Hint, "was upgraded") {
		t.Errorf("dry-run refusal = %v (%s), want it in the tense of a dry run", preview, preview.Hint)
	}

	v, verr := upgradeAllView(outcomes, nil, false)
	if verr == nil {
		t.Fatal("a sweep that held one back and failed another returned no error; nothing would exit non-zero")
	}
	if !strings.Contains(verr.Message, "kube") {
		t.Errorf("message = %q, want it to name the plugin held back", verr.Message)
	}

	sections, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("view = %T, want Sections so the held-back detail travels with the table", v)
	}
	table, ok := sections.Items[0].View.(view.Table)
	if !ok {
		t.Fatalf("section = %T, want a Table", sections.Items[0].View)
	}
	if len(table.Rows) != 4 {
		t.Fatalf("rows = %v, want one per plugin", table.Rows)
	}

	result := map[string]string{}
	row := map[string][]string{}
	for _, r := range table.Rows {
		result[r[0]] = r[len(r)-1]
		row[r[0]] = r
	}

	// A held-back row has to name the pin that still stands and the version it
	// declined to move to, or it tells somebody their plugin was not upgraded
	// without telling them what they have.
	if got := row["kube"][1]; got != "0.9.0 → 0.9.0" {
		t.Errorf("held-back version cell = %q, want both versions", got)
	}
	if !strings.Contains(row["kube"][2], "kept") {
		t.Errorf("held-back digest cell = %q, want the digest still in force", row["kube"][2])
	}
	for name, want := range map[string]string{
		"cnpg":  "upgraded",
		"kube":  "held back",
		"pg":    "up to date",
		"ghost": "failed",
	} {
		if !strings.Contains(result[name], want) {
			t.Errorf("%s result = %q, want it to say %q", name, result[name], want)
		}
	}

	// The reasons are the whole point of holding it back, so they travel in
	// the report rather than behind another command the operator has to run.
	joined := ""
	for _, w := range sections.Warnings {
		joined += w.Message + " " + w.Hint + " "
	}
	if !strings.Contains(joined, "kube.node.drain") {
		t.Errorf("warnings = %q, want the widening that caused the skip", joined)
	}
	if !strings.Contains(joined, "no index called gone") {
		t.Errorf("warnings = %q, want the failure's own message", joined)
	}
}

// What stops several plugins of a sweep is said once, and of whom. With an index that was not
// updated since rta was, one sentence came as many times as there were plugins too old for it,
// and named none of them.
func TestASweepSaysOnceWhatStoppedSeveral(t *testing.T) {
	failed := func(name string, problem *view.Error) plugindist.UpgradeOutcome {
		return plugindist.UpgradeOutcome{Upgraded: plugindist.Upgraded{Report: plugindist.Report{Name: name}}, Problem: problem}
	}
	tooOld := func() *view.Error { return view.Errorf("plugin.older", "too old").WithHint("update the index") }
	v, _ := upgradeAllView([]plugindist.UpgradeOutcome{
		failed("archive", tooOld()), failed("ghost", view.Errorf("plugin.install.index", "no such index")), failed("pg", tooOld()),
	}, nil, false)
	want := []view.Error{
		{Code: "plugin.older", Message: "plugins archive, pg: too old", Hint: "update the index"},
		{Code: "plugin.install.index", Message: "plugin ghost: no such index"},
	}
	if got := v.(view.Sections).Warnings; !reflect.DeepEqual(got, want) {
		t.Errorf("warnings = %+v, want %+v", got, want)
	}
}

// A sweep says what each plugin it moved left behind, under the plugin's name,
// in the words the one-plugin receipt uses — and nothing for a plugin it held
// back, which still runs the build everything is bound to. Its page was the
// table alone, so the command that moves every plugin at once was the one that
// never said what they left. A sweep with nothing to say is the table it was.
func TestTheSweepSaysWhatEachMovedPluginLeftBehind(t *testing.T) {
	_, configDir := isolate(t)
	body := "profiles:\n  lab:\n    plugins:\n" +
		"      cnpg@aaaaaaaaaaaa:\n        set:\n          namespace: db\n" +
		"      pg@eeeeeeeeeeee:\n        set:\n          host: db.lab\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	kubeOld := strings.Repeat("c", 64)
	if verr := plugintrust.Add(kubeOld, "kube", "/store/kube/old"); verr != nil {
		t.Fatal(verr)
	}
	if verr := plugintrust.Allow(kubeOld, []string{string(plugin.NeedKubeconfig)}); verr != nil {
		t.Fatal(verr)
	}
	moved := func(name, from, to string, needs ...plugin.Need) plugindist.UpgradeOutcome {
		return plugindist.UpgradeOutcome{Upgraded: plugindist.Upgraded{
			Report:     plugindist.Report{Name: name, Digest: to, Declared: plugin.Plugin{Name: name, Needs: needs}},
			FromDigest: from,
		}}
	}
	held := moved("pg", strings.Repeat("e", 64), strings.Repeat("f", 64))
	held.Widenings = []string{"+ pg.drop  destructive, needs a grant"}
	outcomes := []plugindist.UpgradeOutcome{
		moved("cnpg", strings.Repeat("a", 64), strings.Repeat("b", 64)),
		moved("kube", kubeOld, strings.Repeat("d", 64), plugin.NeedKubeconfig),
		held,
	}

	left := sweepLeftBehind(outcomes, false)
	said := map[string]string{}
	for _, p := range left {
		said[p.Key] += p.Value + "\n"
	}
	if v := said["cnpg"]; !strings.Contains(v, "1 profile (lab) pins cnpg@aaaaaaaaaaaa and now refuses") ||
		!strings.Contains(v, "`rta profile repin --all --plugin cnpg`") {
		t.Errorf("cnpg's lines = %q", v)
	}
	if v := said["kube"]; !strings.Contains(v, "kube@cccccccccccc could read kubeconfig") ||
		!strings.Contains(v, "until `rta plugin access add kube`") {
		t.Errorf("kube's lines = %q", v)
	}
	if v, ok := said["pg"]; ok {
		t.Errorf("a plugin held back was said to have left something behind: %q", v)
	}

	v, _ := upgradeAllView(outcomes, left, false)
	sections, ok := v.(view.Sections)
	if !ok || len(sections.Items) != 2 || sections.Items[1].Title != "Left behind" {
		t.Fatalf("view = %#v, want the upgrades and then what they left behind", v)
	}
	if kv, ok := sections.Items[1].View.(view.KeyValue); !ok || len(kv.Pairs) != len(left) {
		t.Errorf("left behind = %#v, want every line", sections.Items[1].View)
	}
	quiet, _ := upgradeAllView(outcomes[:1], nil, false)
	if _, ok := quiet.(view.Table); !ok {
		t.Errorf("a sweep with nothing left behind = %T, want the table alone", quiet)
	}
}

// A sweep where everything moved is not a failure, and must not exit non-zero
// — nor does what it left behind make it one: every upgrade happened, and the
// lines are the operator's next steps, not something that went wrong.
func TestACleanSweepReturnsNoError(t *testing.T) {
	_, verr := upgradeAllView([]plugindist.UpgradeOutcome{
		{Upgraded: plugindist.Upgraded{
			Report:     plugindist.Report{Name: "pg", Version: "1.2.0", Digest: "bbbbbbbbbbbbbbbb"},
			FromDigest: "aaaaaaaaaaaaaaaa", FromVersion: "1.1.0"}},
	}, []view.Pair{{Key: "pg", Value: "1 profile (lab) pins pg@aaaaaaaaaaaa"}}, false)
	if verr != nil {
		t.Fatalf("a clean sweep returned %v", verr)
	}
}

// refusal is the *view.Error a command returned, through whatever the exit-code
// contract wraps it in.
func refusal(t *testing.T, err error) *view.Error {
	t.Helper()
	if err == nil {
		t.Fatal("the command was accepted")
	}
	var verr *view.Error
	if !asViewError(err, &verr) {
		t.Fatalf("err = %v (%T), want a *view.Error", err, err)
	}
	return verr
}
