package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The install report's last line told the person where the plugin's settings
// go as "plugins.pg@abc123: — `rta explain pg.query` lists its keys": a key
// with a dash after it, which reads as a line of config that stopped.
func TestTheInstallReportSaysWhereTheKeysGoInASentence(t *testing.T) {
	rep := plugindist.Report{
		Name: "hello", Version: "v0.1.0", Index: "local", URL: "file:///x",
		Digest: "6db7eaeebf84" + strings.Repeat("0", 52), Path: "/store/hello",
		Declared: plugin.Plugin{Name: "hello", Capabilities: []plugin.Capability{{ID: "hello.greet", Safety: plugin.Read,
			Inputs: []plugin.Field{{Name: "greeting", Type: plugin.String, Config: "greeting"}}}}},
	}
	kv, ok := installView(rep, false).(view.KeyValue)
	if !ok {
		t.Fatal("the install report is not a key/value page")
	}
	var note string
	for _, p := range kv.Pairs {
		if p.Key == "to configure it" {
			note = p.Value
		}
	}
	if note == "" || strings.Contains(note, ":` —") || strings.Contains(note, ": —") ||
		!strings.Contains(note, "go under `plugins.hello@6db7eaeebf84:`") || !strings.Contains(note, "`rta explain hello.greet`") {
		t.Errorf("to configure it: %q", note)
	}
}

// The capability it names is one that has keys to list. It named the first by ID,
// whose page may have no config key on it.
func TestTheInstallReportNamesACapabilityThatHasKeys(t *testing.T) {
	keyed := []plugin.Field{{Name: "greeting", Type: plugin.String, Config: "greeting"}}
	rep := plugindist.Report{
		Name: "hello", Version: "v0.1.0", Index: "local", URL: "file:///x",
		Digest: "6db7eaeebf84" + strings.Repeat("0", 52), Path: "/store/hello",
		Declared: plugin.Plugin{Name: "hello", Capabilities: []plugin.Capability{
			{ID: "hello.wave", Safety: plugin.Read, Inputs: keyed},
			{ID: "hello.about", Safety: plugin.Read, Inputs: []plugin.Field{{Name: "name", Type: plugin.String}}},
			{ID: "hello.greet", Safety: plugin.Read, Inputs: keyed},
		}},
	}
	for _, p := range installView(rep, false).(view.KeyValue).Pairs {
		if p.Key == "to configure it" {
			if !strings.Contains(p.Value, "`rta explain hello.greet` lists them") {
				t.Errorf("to configure it: %q", p.Value)
			}
			return
		}
	}
	t.Error("the report does not say how to configure it")
}

// A plugin that reads nothing from a config is not told to configure itself: the
// report said where "its keys go" for a plugin with none, a heading over
// nothing, where the next step for it is to see how it is called.
func TestTheInstallReportDoesNotSendAPluginWithNoKeysToTheConfig(t *testing.T) {
	rep := plugindist.Report{
		Name: "hello", Version: "v0.1.0", Index: "local", URL: "file:///x",
		Digest: "6db7eaeebf84" + strings.Repeat("0", 52), Path: "/store/hello",
		Declared: plugin.Plugin{Name: "hello", Capabilities: []plugin.Capability{{ID: "hello.greet", Safety: plugin.Read,
			Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Required: true}}}}},
	}
	kv, ok := installView(rep, false).(view.KeyValue)
	if !ok {
		t.Fatal("the install report is not a key/value page")
	}
	got := map[string]string{}
	for _, p := range kv.Pairs {
		got[p.Key] = p.Value
	}
	if _, configure := got["to configure it"]; configure {
		t.Errorf("a plugin with no config keys was sent to the config: %q", got["to configure it"])
	}
	if !strings.Contains(got["to use it"], "`rta explain hello.greet`") {
		t.Errorf("to use it: %q", got["to use it"])
	}
}

// Installing is the trust decision, and the report that makes it says so: it
// ended with where the plugin landed and how to configure it, and nothing about
// the artifact having been approved to run, while `rta plugin --help` says a
// plugin runs once approved. A dry run says what installing would do, and its
// `to install it` row is a step to take rather than a condition — for a plugin
// that reads a credential too, whose report goes on to name the variable after
// it, so the row is the step and not the end of the page.
func TestTheInstallReportSaysTheArtifactIsApprovedToRun(t *testing.T) {
	plain := plugin.Plugin{Name: "hello", Capabilities: []plugin.Capability{{ID: "hello.greet", Safety: plugin.Read}}}
	credentialed := plugin.Plugin{Name: "hello", Capabilities: []plugin.Capability{{
		ID: "hello.greet", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true}},
	}}}
	for name, declared := range map[string]plugin.Plugin{"reads no credential": plain, "reads a credential": credentialed} {
		t.Run(name, func(t *testing.T) {
			rep := plugindist.Report{
				Name: "hello", Version: "v0.1.0", Index: "local", URL: "file:///x",
				Digest: "6db7eaeebf84" + strings.Repeat("0", 52), Path: "/store/hello",
				Declared: declared,
			}
			rows := func(dryRun bool) map[string]string {
				kv, ok := installView(rep, dryRun).(view.KeyValue)
				if !ok {
					t.Fatal("the install report is not a key/value page")
				}
				got := map[string]string{}
				for _, p := range kv.Pairs {
					got[p.Key] = p.Value
				}
				return got
			}

			done := rows(false)["trust"]
			for _, want := range []string{"approved to run at digest 6db7eaeebf84", "installing is that decision", "`rta plugin untrust hello` takes it back"} {
				if !strings.Contains(done, want) {
					t.Errorf("trust row = %q, want it to say %q", done, want)
				}
			}

			preview := rows(true)
			if want := "installing would approve it to run at digest 6db7eaeebf84"; !strings.Contains(preview["trust"], want) {
				t.Errorf("dry run trust row = %q, want it to say %q", preview["trust"], want)
			}
			if strings.Contains(preview["trust"], "approved to run at") {
				t.Errorf("a dry run says the artifact was approved: %q", preview["trust"])
			}
			if _, stale := preview["once installed"]; stale || !strings.Contains(preview["to install it"], "run without --dry-run") {
				t.Errorf("the dry run has no step to take: %v", preview)
			}
		})
	}
}

// "Up to date" is a verdict on the index as it was last updated, and an upgrade
// never fetches the index: it said so with no mention of the one command that
// would change the answer.
func TestUpToDateNamesTheIndexUpdateThatCouldChangeIt(t *testing.T) {
	got := upToDateValue(plugindist.Upgraded{
		Report:     plugindist.Report{Name: "hello", Version: "v0.1.0"},
		FromDigest: "6db7eaeebf84" + strings.Repeat("0", 52),
	})
	for _, want := range []string{"hello v0.1.0 (6db7eaeebf84)", "as last updated", "`rta plugin index update`"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q does not contain %q", got, want)
		}
	}
}

// An upgrade says what it did to the config that pinned the old build, and only
// that. It said "your pin plugins.pg@abc no longer applies" on every upgrade,
// whether or not the config named the old build — and never named `rta profile
// repin`, which moves every profile entry in one command and is the thing the
// person with forty of them needs.
func TestAnUpgradeNamesWhatTheConfigPinnedAndHowToMoveIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	old, fresh := "6db7eaeebf84"+strings.Repeat("0", 52), "099d72c38cfc"+strings.Repeat("1", 52)

	pairs := func(dryRun bool) map[string]string {
		out := map[string]string{}
		for _, p := range stalePinPairs("hello", old, fresh, dryRun, "upgrade") {
			out[p.Key] = p.Value
		}
		return out
	}

	// Nothing in the config names the build: nothing to say.
	if got := pairs(false); len(got) != 0 {
		t.Errorf("a config that pins nothing was told about pins: %v", got)
	}

	body := "profiles:\n  staging:\n    plugins:\n      hello@6db7eaeebf84:\n        set:\n          url: https://a.example\n" +
		"  other:\n    plugins:\n      hello@ffffffffffff:\n        set:\n          url: https://b.example\n" +
		"plugins:\n  hello@6db7eaeebf84:\n    url: https://c.example\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got := pairs(false)
	// One profile is said as one: it read "1 profile (staging) pin … and now
	// refuse — … points them at".
	if v := got["your profiles"]; !strings.Contains(v, "1 profile (staging) pins hello@6db7eaeebf84 and now refuses") ||
		strings.Contains(v, "other") || !strings.Contains(v, "`rta profile repin --all --plugin hello` points it at hello@099d72c38cfc") {
		t.Errorf("profiles row = %q", v)
	}
	// The section's line says what happens to the next call, now refused, and
	// names the command that moves the section, as the profiles' line does.
	if v := got["your pin"]; !strings.Contains(v, "plugins.hello@6db7eaeebf84 no longer applies") ||
		!strings.Contains(v, "calls are refused") || !strings.Contains(v, "`rta config repin --plugin hello`") ||
		!strings.Contains(v, "hello@099d72c38cfc") {
		t.Errorf("pin row = %q", v)
	}
	if v := pairs(true)["your profiles"]; !strings.Contains(v, "will refuse after the upgrade") {
		t.Errorf("a dry run speaks of what has already happened: %q", v)
	}
	if v := pairs(true)["your pin"]; !strings.Contains(v, "still applies") || !strings.Contains(v, "rta config repin") {
		t.Errorf("a dry run's pin row = %q", v)
	}
}

// An upgrade also says what the operator let the old build read and which
// grants were issued against it, since neither comes along: both are bound to
// the old bytes. The access line names the locations when the build declares
// more than the old one was given, because `access add hello` alone would hand
// over the rest in the operator's name, and it says nothing when these bytes
// were given it before.
func TestAnUpgradeNamesTheAccessAndTheGrantsTheOldBuildHad(t *testing.T) {
	isolate(t)
	old, fresh := "6db7eaeebf84"+strings.Repeat("0", 52), "099d72c38cfc"+strings.Repeat("1", 52)
	for digest, at := range map[string]string{old: "/store/hello/old", fresh: "/store/hello/new"} {
		if verr := plugintrust.Add(digest, "hello", at); verr != nil {
			t.Fatal(verr)
		}
	}
	if verr := plugintrust.Allow(old, []string{string(plugin.NeedKubeconfig)}); verr != nil {
		t.Fatal(verr)
	}
	if verr := plugintrust.AllowPaths(old, []string{"/srv/lab certs"}); verr != nil {
		t.Fatal(verr)
	}
	now := time.Now()
	soon := now.Add(15 * time.Minute)
	if verr := grant.Save([]grant.Grant{
		{Target: "hello.item.rm", Agent: "claude", Digest: old, Issued: now, Expires: soon},
		{Target: "hello.item.rm", Agent: "codex", Digest: old, Issued: now, Expires: soon},
		{Target: "hello.item.list", Agent: "claude", Digest: fresh, Issued: now, Expires: soon},
		{Target: "other.item.rm", Agent: "claude", Digest: old, Issued: now, Expires: soon},
	}); verr != nil {
		t.Fatal(verr)
	}
	up := plugindist.Upgraded{
		Report: plugindist.Report{Name: "hello", Digest: fresh, Declared: plugin.Plugin{
			Name: "hello", Needs: []plugin.Need{plugin.NeedKubeconfig, plugin.NeedSSH}}},
		FromDigest: old,
	}
	pairs := func(dryRun bool) map[string]string {
		out := map[string]string{}
		for _, p := range leftBehind(up, dryRun) {
			out[p.Key] = p.Value
		}
		return out
	}

	got := pairs(false)
	// ssh is declared and was never given, so it is not the upgrade's to
	// mention, and the command gives kubeconfig rather than everything declared.
	if v := got["your access"]; !strings.Contains(v, "hello@6db7eaeebf84 could read kubeconfig") ||
		!strings.Contains(v, "hello@099d72c38cfc cannot until `rta plugin access add hello kubeconfig`") ||
		strings.Contains(v, "ssh") {
		t.Errorf("access row = %q", v)
	}
	if v := got["your paths"]; !strings.Contains(v, "could read /srv/lab certs under confine: strict") ||
		!strings.Contains(v, "`rta plugin access add hello --path '/srv/lab certs'`") {
		t.Errorf("paths row = %q", v)
	}
	// Two grants on the one target are named once and counted twice; the grant
	// on the new build and the one on another plugin are not this upgrade's.
	if v := got["your grants"]; !strings.Contains(v, "2 grants issued against hello@6db7eaeebf84 authorize nothing now: hello.item.rm —") ||
		!strings.Contains(v, "`rta grant allow` issues each again for hello@099d72c38cfc") ||
		strings.Contains(v, "hello.item.list") || strings.Contains(v, "other") {
		t.Errorf("grants row = %q", v)
	}

	preview := pairs(true)
	if v := preview["your access"]; !strings.Contains(v, "hello@6db7eaeebf84 can read kubeconfig") ||
		!strings.Contains(v, "after the upgrade hello@099d72c38cfc cannot") {
		t.Errorf("a dry run's access row = %q", v)
	}
	if v := preview["your grants"]; !strings.Contains(v, "will authorize nothing after the upgrade") {
		t.Errorf("a dry run's grants row = %q", v)
	}

	// Given everything it declares, it is given it back with the plain command.
	up.Declared.Needs = []plugin.Need{plugin.NeedKubeconfig}
	if v := pairs(false)["your access"]; !strings.Contains(v, "until `rta plugin access add hello`") {
		t.Errorf("access row for a build declaring only what it had = %q", v)
	}
	// These bytes were given kubeconfig before, as a rollback finds them, so
	// the upgrade took nothing away.
	if verr := plugintrust.Allow(fresh, []string{string(plugin.NeedKubeconfig)}); verr != nil {
		t.Fatal(verr)
	}
	if v, said := pairs(false)["your access"]; said {
		t.Errorf("a build already given its access was said to have lost it: %q", v)
	}
}

// `--platform` is where an author says the one thing a binary cannot say
// about itself, so its grammar is the one place a typo turns into a manifest
// nobody can install from. Every refusal here is one caught before the file
// exists.
func TestAPlatformSpecIsReadOrRefused(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "rta-plugin-lab.tar.gz")
	if err := os.WriteFile(artifact, []byte("bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	src, verr := parsePlatformSpec("linux/amd64=https://example.com/lab.tar.gz", "")
	if verr != nil {
		t.Fatalf("a published artifact was refused: %v", verr)
	}
	if src.OS != "linux" || src.Arch != "amd64" || src.URL != "https://example.com/lab.tar.gz" {
		t.Fatalf("src = %+v", src)
	}

	// A value with no scheme is a file here, and it becomes the absolute
	// file:// URL a manifest requires — a relative one is refused by the
	// manifest grammar, so leaving it alone would push the failure one step
	// further from the person who can fix it.
	src, verr = parsePlatformSpec("darwin/arm64="+artifact, "inner/rta-plugin-lab")
	if verr != nil {
		t.Fatalf("a local artifact was refused: %v", verr)
	}
	if !strings.HasPrefix(src.URL, "file:///") || !strings.HasSuffix(src.URL, "rta-plugin-lab.tar.gz") {
		t.Fatalf("URL = %q, want an absolute file URL", src.URL)
	}
	if src.Bin != "inner/rta-plugin-lab" {
		t.Fatalf("bin = %q", src.Bin)
	}

	for _, bad := range []struct{ spec, says string }{
		{"linux/amd64", "states no artifact"},
		{"linux/amd64=", "states no artifact"},
		{"=https://example.com/lab", "does not start with <os>/<arch>"},
		{"amd64=https://example.com/lab", "does not start with <os>/<arch>"},
		{"/amd64=https://example.com/lab", "does not start with <os>/<arch>"},
		{"linux/=https://example.com/lab", "does not start with <os>/<arch>"},
	} {
		if _, verr := parsePlatformSpec(bad.spec, ""); verr == nil {
			t.Errorf("%q was accepted", bad.spec)
		} else if !strings.Contains(verr.Message, bad.says) {
			t.Errorf("%q: %q, want it to say %q", bad.spec, verr.Message, bad.says)
		}
	}

	// A path that is not there is the likeliest mistake of all — a typo, or a
	// build that did not run — and it must not become a manifest claiming an
	// artifact nobody can fetch.
	_, verr = parsePlatformSpec("linux/amd64="+filepath.Join(dir, "never-built"), "")
	if verr == nil {
		t.Fatal("a platform pointing at nothing was accepted")
	}
	if !strings.Contains(verr.Hint, "https:// URL") {
		t.Fatalf("hint = %q, want it to name the published case", verr.Hint)
	}
}

// --checksums is read no further than a checksums file may be. It was read
// whole before its size was looked at, so a path naming something else, a
// release archive given in the wrong flag or a device, cost its whole size in
// memory to be refused, and one that never ends was read until memory ran
// out: /dev/zero took seven gigabytes in eight seconds and never finished.
func TestAChecksumsFileIsRefusedPastTheCapWithoutBeingRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checksums.txt")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(32 << 20); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, verr := readChecksumsFile(path)
	runtime.ReadMemStats(&after)
	if verr == nil || verr.Code != "plugin.manifest.checksums" {
		t.Fatalf("a checksums file of 32 MiB = %v, want plugin.manifest.checksums", verr)
	}
	if taken := after.TotalAlloc - before.TotalAlloc; taken > 8<<20 {
		t.Errorf("refusing a 32 MiB checksums file took %d bytes", taken)
	}
	if _, verr := readChecksumsFile(filepath.Join(t.TempDir(), "missing")); verr == nil ||
		verr.Code != "plugin.manifest.checksums" {
		t.Errorf("a missing checksums file = %v, want plugin.manifest.checksums", verr)
	}
}

// indexRepo is a repository of index/<name>.yaml files, committed.
func indexRepo(t *testing.T, manifests map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on this machine")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "index"), 0o755); err != nil {
		t.Fatal(err)
	}
	commitIndexRepo(t, dir, manifests)
	return dir
}

func commitIndexRepo(t *testing.T, dir string, manifests map[string]string) {
	t.Helper()
	for name, doc := range manifests {
		if err := os.WriteFile(filepath.Join(dir, "index", name+".yaml"), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "--quiet", "-b", "main"}, {"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "index"},
	} {
		if args[0] == "init" {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				continue
			}
		}
		if out, err := gitIn(dir, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
}

// The pin every command shows is the commit the index is at, and not the tag that was typed,
// which its keeper can move.
func TestAPinnedIndexIsShownAtItsWholeCommit(t *testing.T) {
	run := session(t, registry.New())
	repo := indexRepo(t, map[string]string{"pg": noBuildHerePG})
	if out, err := gitIn(repo, "tag", "v1").CombinedOutput(); err != nil {
		t.Fatalf("git tag: %v: %s", err, out)
	}
	head, err := gitIn(repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(string(head))
	for _, args := range [][]string{
		{"plugin", "index", "add", "lab", repo, "--ref", "v1", "-o", "json"},
		{"plugin", "index", "list", "-o", "json"},
		{"plugin", "index", "update", "-o", "json"},
	} {
		out, errOut, err := run(args...)
		if err != nil || !strings.Contains(out, commit) {
			t.Errorf("%v printed %q %q, %v, want the commit %s in it", args, out, errOut, err, commit)
		}
	}
}

// `index update` said "updated" when it had pulled an index of which only some
// manifests could be read: it refused the pull when none could, and was silent
// when one could not, so a plugin the upstream had just moved past this rta
// disappeared from search with no word from the command that fetched it. It
// names each manifest it cannot read, and a clean update is as quiet as ever.
func TestIndexUpdateNamesTheManifestsItCannotRead(t *testing.T) {
	run := session(t, registry.New())
	repo := indexRepo(t, map[string]string{"pg": noBuildHerePG})
	if _, errOut, err := run("plugin", "index", "add", "lab", repo); err != nil {
		t.Fatalf("attach: %v %q", err, errOut)
	}

	out, errOut, err := run("plugin", "index", "update", "-o", "json")
	if err != nil {
		t.Fatalf("update: %v %q", err, errOut)
	}
	if strings.Contains(out, "warnings") || strings.Contains(out, "cannot") || !strings.Contains(out, "updated") {
		t.Fatalf("a clean update printed %q, want only that it updated", out)
	}

	commitIndexRepo(t, repo, map[string]string{
		"redis": "apiVersion: rta/v2\n" + strings.ReplaceAll(noBuildHerePG, "pg", "redis"),
		"mongo": "name: [",
	})
	out, errOut, err = run("plugin", "index", "update", "-o", "json")
	if err != nil {
		t.Fatalf("an update that left some of the index readable failed: %v %q", err, errOut)
	}
	for _, want := range []string{"updated", "plugin.index.apiversion", "lab/redis.yaml", "is newer than rta/v1", "upgrade rta", "lab/mongo.yaml"} {
		if !strings.Contains(out, want) {
			t.Errorf("update printed %q, want it to say %q", out, want)
		}
	}

	pretty, _, err := run("plugin", "index", "update", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pretty, "lab/redis.yaml") || !strings.Contains(pretty, "upgrade rta") {
		t.Errorf("pretty update printed %q, want the manifest named on a screen too", pretty)
	}

	dry, _, err := run("plugin", "index", "update", "--dry-run", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dry, "lab/redis.yaml") || !strings.Contains(dry, "would update") {
		t.Errorf("a dry run printed %q, want it to read nothing it did not pull", dry)
	}
}

// The receipt is read by whoever has just chosen the plugin, and gh is signed in on most
// machines that install this one: a variable alone sends them to make a token.
func TestTheInstallReceiptNamesTheLoginAPluginCanActWith(t *testing.T) {
	receipt := func(name string, inputs ...plugin.Field) string {
		var out strings.Builder
		for _, p := range installView(plugindist.Report{Name: name, Digest: "0123456789abcdef", Declared: plugin.Plugin{
			Name: name, Capabilities: []plugin.Capability{{ID: name + ".overview", Safety: plugin.Read, Inputs: inputs}},
		}}, false).(view.KeyValue).Pairs {
			out.WriteString(p.Key + ": " + p.Value + "\n")
		}
		return out.String()
	}
	token := plugin.Field{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true}
	got := receipt("github", token)
	if !strings.Contains(got, "$RTA_GITHUB_TOKEN") || !strings.Contains(got, "`rta login github`") || !strings.Contains(got, "the login gh holds") {
		t.Errorf("the receipt does not name the login:\n%s", got)
	}
	for name, got := range map[string]string{"another plugin": receipt("pg", token), "one with no such input": receipt("github")} {
		if strings.Contains(got, "rta login") {
			t.Errorf("%s is told of a login:\n%s", name, got)
		}
	}
}
