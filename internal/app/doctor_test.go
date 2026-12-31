package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// writeStore creates a real kv store in the isolated data dir, locked with
// whatever RTA_KV_PASSPHRASE currently says.
func writeStore(t *testing.T) {
	t.Helper()
	for _, c := range kv.Plugin().Capabilities {
		if c.ID != "kv.set" {
			continue
		}
		_, err := c.Run(context.Background(), plugin.NewRequest(
			map[string]any{"key": "token", "value": "s3cr3t"}, false, true))
		if err != nil {
			t.Fatalf("writing the test store: %v", err)
		}
		return
	}
	t.Fatal("kv.set is not registered")
}

// expose lets programs read entries with no passphrase, and lockAgain takes that
// back, as `rta kv expose` and `rta kv unexpose --all` do.
func expose(t *testing.T, keys ...string) {
	t.Helper()
	runKV(t, "kv.expose", map[string]any{"key": keys})
}

func lockAgain(t *testing.T) {
	t.Helper()
	runKV(t, "kv.unexpose", map[string]any{"all": true})
}

func runKV(t *testing.T, id string, values map[string]any) {
	t.Helper()
	i := slices.IndexFunc(kv.Plugin().Capabilities, func(c plugin.Capability) bool { return c.ID == id })
	if i < 0 {
		t.Fatalf("%s is not registered", id)
	}
	if _, err := kv.Plugin().Capabilities[i].Run(context.Background(), plugin.NewRequest(values, false, true)); err != nil {
		t.Fatalf("%s: %v", id, err)
	}
}

// allow issues a grant the way a person would, without going through the
// capability — this is about what doctor reports, not how it was issued.
func allow(t *testing.T, target, scope string) {
	t.Helper()
	now := time.Now()
	if verr := grant.Save([]grant.Grant{{
		Target: target, Scope: scope, Issued: now, Expires: now.Add(15 * time.Minute),
	}}); verr != nil {
		t.Fatalf("issuing a grant: %v", verr)
	}
}

// `rta doctor` is the one command whose job is to tell you the truth about
// this machine — including the line that says whether an AI agent started
// from this shell could read your secrets. It had no test at all, which is
// the wrong place to be relying on nobody making a mistake.
//
// Every test here isolates the data and config directories: doctor reads real
// user state by design, and a test that reads the developer's own store would
// pass or fail on what that laptop happens to own.

func isolate(t *testing.T) (dataDir, configDir string) {
	t.Helper()
	dataDir, configDir = t.TempDir(), t.TempDir()
	t.Setenv("RTA_DATA_DIR", dataDir)
	t.Setenv("RTA_CONFIG", filepath.Join(configDir, "config.yaml"))
	t.Setenv("RTA_KV_IDENTITY", "")
	t.Setenv("RTA_KV_PASSPHRASE", "")
	noHostCLIs(t)
	return dataDir, configDir
}

// noHostCLIs gives a test a home of its own, with none of the AI CLIs' home
// variables set: the doctor reads every CLI rta puts hooks into, and a report
// built from the developer's own ~/.claude or ~/.codex would pass or fail on
// what that laptop has installed. A test that wants a CLI there puts one in.
func noHostCLIs(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, c := range aicli.Clients() {
		moves := []string{c.HomeEnv, c.HomeBase, c.DataBase}
		for _, f := range c.Configs {
			moves = append(moves, f.Env)
		}
		for _, name := range moves {
			if name != "" {
				t.Setenv(name, "")
			}
		}
	}
}

// report returns doctor's rows keyed by check name.
func report(t *testing.T) map[string][2]string { return reportFor(t, false) }

// reportFor is report for the rows as --detail gives them, or as they are
// without it.
func reportFor(t *testing.T, detail bool) map[string][2]string {
	t.Helper()
	tbl := doctorTable(t.Context(), testRegistry(t), detail)
	rows := map[string][2]string{}
	for _, r := range tbl.Rows {
		if len(r) != 3 {
			t.Fatalf("row %v: want check, status, detail", r)
		}
		// The worst row of a check, which is the first now that the report is
		// in the order of what needs reading: a check with two rows keeps the
		// one that says the most.
		if _, seen := rows[r[0]]; !seen {
			rows[r[0]] = [2]string{r[1], r[2]}
		}
	}
	if tbl.Total != len(tbl.Rows) {
		t.Errorf("Total = %d, rows = %d", tbl.Total, len(tbl.Rows))
	}
	return rows
}

func check(t *testing.T, rows map[string][2]string, name, wantStatus string, wantIn string) {
	t.Helper()
	got, ok := rows[name]
	if !ok {
		t.Fatalf("no %q row; got %v", name, rows)
	}
	if got[0] != wantStatus {
		t.Errorf("%s status = %q, want %q (detail %q)", name, got[0], wantStatus, got[1])
	}
	if wantIn != "" && !strings.Contains(got[1], wantIn) {
		t.Errorf("%s detail = %q, want it to mention %q", name, got[1], wantIn)
	}
}

func TestDoctorReportsAHealthyEmptyMachine(t *testing.T) {
	isolate(t)
	rows := report(t)
	check(t, rows, "capabilities", "ok", "capabilities")
	check(t, rows, "config", "ok", "no config file")
	check(t, rows, "agent grants", "ok", "none active")
	check(t, rows, "kv store", "ok", "none yet")
}

// What opens with no passphrase is a fact about what an agent started here could
// reach, so it has a row of its own, near the top, and none where there is nothing
// to weigh. One that is out of date is a program that stopped working, which is
// for its owner to put right.
func TestDoctorNamesTheEntriesThatOpenWithNoPassphrase(t *testing.T) {
	dataDir, _ := isolate(t)
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	writeStore(t)
	if row, ok := report(t)["exposed secrets"]; ok {
		t.Errorf("a row about exposed entries where there is none: %v", row)
	}

	expose(t, "token")
	t.Setenv("RTA_KV_PASSPHRASE", "")
	rows := report(t)
	check(t, rows, "exposed secrets", "info", "1 entry opens (token) with no passphrase")
	check(t, rows, "exposed secrets", "info", "`rta kv unexpose` locks it again")
	check(t, rows, "kv store", "ok", "could not open it")

	store := filepath.Join(dataDir, "kv.age")
	older, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	if _, verr := kv.Store("another", "value", "", ""); verr != nil {
		t.Fatal(verr)
	}
	if err := os.WriteFile(store, older, 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, report(t), "exposed secrets", "warn", "`rta kv expose` brings it up to date")

	lockAgain(t)
	if row, ok := report(t)["exposed secrets"]; ok {
		t.Errorf("a row about exposed entries once all are locked again: %v", row)
	}
}

// A server whose entry is not exposed shows in its client as one that failed, and
// nothing there says why. What a repository's file names is left out: following
// this row must not be how a stranger has an entry exposed.
func TestDoctorSaysWhichServerWaitsForAnEntry(t *testing.T) {
	isolate(t)
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	writeStore(t)
	home, wd := os.Getenv("HOME"), t.TempDir()
	t.Chdir(wd)
	handed := func(dir, name, key string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, ".cursor"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".cursor", "mcp.json"), []byte(
			`{"mcpServers": {"`+name+`": {"command": "rta", "args": ["kv", "exec", "T=`+key+`", "--", "x"]}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	handed(wd, "theirs", "token")
	if row, ok := report(t)["exposed secrets"]; ok {
		t.Errorf("a row for what a project's file names: %v", row)
	}

	// Nor a secret somebody wrote where its name goes, on a page that is pasted.
	handed(home, "typed", "ghp_"+strings.Repeat("aB3d", 9))
	if row, ok := report(t)["exposed secrets"]; ok {
		t.Errorf("a row for a value: %v", row)
	}

	handed(home, "argocd", "token")
	rows := report(t)
	check(t, rows, "exposed secrets", "warn", "token for argocd in Cursor")
	check(t, rows, "exposed secrets", "warn", "`rta kv expose token`")

	expose(t, "token")
	check(t, report(t), "exposed secrets", "info", "1 entry opens (token) with no passphrase")
}

// The first step toward a store is the one every kv hint gives: set a value
// and choose the passphrase then. A doctor row that sent a person to `kv init`
// first made two ways in out of one.
func TestDoctorSendsAnEmptyKVStoreTheSameWayEveryKVHintDoes(t *testing.T) {
	isolate(t)
	want := "none yet — " + kv.NoStoreNext(plugin.SurfaceCLI, plugin.Placeholder("key"))
	if got := report(t)["kv store"][1]; got != want {
		t.Errorf("kv store detail = %q, want %q", got, want)
	}
}

// The three kv answers are the point of the check, and they are genuinely
// different: no store, a store this shell can open, and a store whose key is
// here but locked. Saying "no key material" for the third would be a
// comforting lie.
func TestDoctorDistinguishesTheThreeKvPostures(t *testing.T) {
	t.Run("passphrase in the environment", func(t *testing.T) {
		isolate(t)
		t.Setenv("RTA_KV_PASSPHRASE", "correct horse")
		writeStore(t)
		check(t, report(t), "kv store", "info", "unlocks from this environment")
	})

	t.Run("no key material here", func(t *testing.T) {
		isolate(t)
		t.Setenv("RTA_KV_PASSPHRASE", "correct horse")
		writeStore(t)
		t.Setenv("RTA_KV_PASSPHRASE", "")
		check(t, report(t), "kv store", "ok", "could not open it")
	})
}

// A grant issued and forgotten is exactly what a health check is for. On a
// capability the test registry answers for, so the grant is one its build
// still covers.
func TestDoctorNamesActiveGrants(t *testing.T) {
	isolate(t)
	allow(t, "demo.item.rm", "db-password")
	rows := report(t)
	check(t, rows, "agent grants", "info", "demo.item.rm db-password")
	if !strings.Contains(rows["agent grants"][1], "1 active") {
		t.Errorf("detail = %q, want the count", rows["agent grants"][1])
	}
}

// Both sides of a credential grant, because a report that only names what was
// withheld is not a report of what this machine permits.
//
// The ungranted row is the one that saves a debugging session: a plugin whose
// every call needs a kubeconfig fails with its own tool's "operation not
// permitted", which reads as a broken install. The granted row is the one that
// makes the permission auditable — rta's whole argument is that an
// authorisation should be something you can point at, and one that shows up
// only in the subcommand that issued it is not.
func TestDoctorNamesACredentialLocationGrantedAndWithheld(t *testing.T) {
	asks := func(digest string) *pluginhost.Client {
		return &pluginhost.Client{
			Identity: pluginhost.Identity{Path: "/somewhere/rta-plugin-" + digest[:4], Digest: digest},
			Declared: plugin.Plugin{
				Name: "lab" + digest[:4], Summary: "a lab plugin",
				Capabilities: []plugin.Capability{{ID: "lab" + digest[:4] + ".get", Safety: plugin.Read}},
				Needs:        []plugin.Need{plugin.NeedKubeconfig},
			},
		}
	}
	withheld, granted := strings.Repeat("a", 64), strings.Repeat("b", 64)

	isolate(t)
	for _, d := range []string{withheld, granted} {
		if verr := plugintrust.Add(d, "lab"+d[:4], "/somewhere/rta-plugin-"+d[:4]); verr != nil {
			t.Fatal(verr)
		}
	}
	if verr := plugintrust.Allow(granted, []string{string(plugin.NeedKubeconfig)}); verr != nil {
		t.Fatal(verr)
	}
	SetLoadedPlugins([]*pluginhost.Client{asks(withheld), asks(granted)})
	t.Cleanup(func() { SetLoadedPlugins(nil) })

	rows := report(t)
	check(t, rows, "plugin lab"+withheld[:4], "warn", "has no access to it")
	check(t, rows, "plugin lab"+granted[:4], "ok", "may read kubeconfig")
	if !strings.Contains(rows["plugin lab"+granted[:4]][1], "access rm") {
		t.Errorf("the granted row does not say how to take it back: %q",
			rows["plugin lab"+granted[:4]][1])
	}
}

// A profile that maps a credential onto an entry of the store is valid, and on
// a machine with no store at all it cannot resolve: a config copied from
// another machine reads ok in every row and fails on the first call. Doctor
// says so while only the store's absence is knowable, which is without a
// passphrase; once a store is there the row goes, because whether an entry is
// in it is a question only its owner's passphrase answers.
func TestDoctorSaysWhenAProfileReadsTheStoreAndThereIsNone(t *testing.T) {
	_, configDir := isolate(t)
	const cfg = `profiles:
  staging:
    plugins:
      db:
        set: {host: db.internal}
        secrets:
          password: kv:staging-db-password
`
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := func() []string {
		var found []string
		for _, r := range doctorReport(t.Context(), connRegistry(t)).(view.Table).Rows {
			if r[0] == "profile" && strings.Contains(r[2], "no store on this machine yet") {
				found = append(found, r[1]+" "+r[2])
			}
		}
		return found
	}
	got := rows()
	if len(got) != 1 || !strings.HasPrefix(got[0], "warn ") || !strings.Contains(got[0], "staging-db-password") ||
		!strings.Contains(got[0], "`rta kv set staging-db-password` creates it") {
		t.Fatalf("no store: rows = %q", got)
	}

	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	writeStore(t)
	if got := rows(); len(got) != 0 {
		t.Errorf("a store exists and doctor still says there is none: %q", got)
	}
}

// Doctor says a thing once.
//
// A config naming plugins this build does not have is an ordinary state —
// one file carried between machines, or plugins not installed yet — and the
// check emitted a row per profile entry. Six missing plugins across two
// profiles filled the table with thirty-four rows of the same sentence,
// which pushed every other check off the top of the screen: the row warning
// that the data directory was mode 0755 scrolled past behind them.
//
// Problem.Plugin exists so a screen can group these without parsing a
// sentence back apart, and the ambiguous-name check a few lines below in
// doctorProfiles already says the rule out loud — reported once, "because
// saying it twice does not make it two problems".
func TestDoctorSaysARepeatedProfileProblemOnce(t *testing.T) {
	_, configDir := isolate(t)
	const cfg = `profiles:
  one:
    plugins:
      nosuch:
        set: {a: b}
      nosuch/second:
        set: {a: b}
  two:
    plugins:
      nosuch/third:
        set: {a: b}
`
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	tbl := doctorReport(t.Context(), testRegistry(t)).(view.Table)
	var profileRows []string
	for _, r := range tbl.Rows {
		if r[0] == "profile" {
			profileRows = append(profileRows, r[2])
		}
	}
	if len(profileRows) != 1 {
		t.Fatalf("one missing plugin, three entries naming it, %d rows:\n%s",
			len(profileRows), strings.Join(profileRows, "\n"))
	}
	// Naming the entries, as `rta profile show` names them: "3 entries in 2
	// profiles (one, two)" said how many and not which.
	row := profileRows[0]
	for _, want := range []string{`"nosuch"`, "3 entries in 2 profiles (one: nosuch, nosuch/second; two: nosuch/third): "} {
		if !strings.Contains(row, want) {
			t.Errorf("the row does not carry %q: %s", want, row)
		}
	}
}

// Doctor's rows and a profile's page group problems by the same words, one
// grouper serving both: said once each, naming every profile and entry.
func TestDoctorAndAProfilesPageGroupProblemsAlike(t *testing.T) {
	problems := []profile.Problem{
		{Name: "staging", Plugin: "ghost/a", Reason: "names ghost", Hint: "install it"},
		{Name: "staging", Plugin: "ghost/b", Reason: "names ghost", Hint: "install it"},
		{Name: "prod", Plugin: "ghost", Reason: "names ghost", Hint: "install it"},
		{Name: "old", Reason: "is empty"},
		{Name: "older", Reason: "is empty"},
		{Name: "solo", Plugin: "x", Reason: "names x", Hint: "trust it"},
		{Name: "solo", Plugin: "x", Reason: "names x", Hint: "trust it"},
	}
	want := []string{
		"3 entries in 2 profiles (staging: ghost/a, ghost/b; prod: ghost): names ghost (install it)",
		"2 profiles (old, older): is empty",
		"profiles.solo.x: names x (trust it)",
	}
	if got := groupedProblems(problems); !slices.Equal(got, want) {
		t.Errorf("doctor said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	page := saidOnce("problem", problems[:3])
	if len(page) != 1 || page[0].Value != "under ghost/a, ghost/b, ghost: names ghost — install it" {
		t.Errorf("the page said %v", page)
	}
}

// A rebuilt plugin is on the disk and unregistered until somebody approves the
// new bytes, so a profile naming it is refused — and doctor has to give the
// same reason `rta profile list` and the TUI give, not send the operator
// looking for an install that is already there.
func TestDoctorSaysAProfilePluginIsInstalledButUnapproved(t *testing.T) {
	_, configDir := isolate(t)
	SetUntrustedPlugins([]pluginhost.Untrusted{{Name: "dummy", Path: "/usr/local/bin/rta-plugin-dummy"}})
	t.Cleanup(func() { SetUntrustedPlugins(nil) })
	const cfg = `profiles:
  staging:
    plugins:
      dummy@299001868fb8:
        set: {a: b}
`
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	reg := testRegistry(t)
	cfgLoaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	listed := profileTable(cfgLoaded, reg).Rows[0][4]

	var profileRows []string
	for _, r := range doctorReport(t.Context(), reg).(view.Table).Rows {
		if r[0] == "profile" {
			profileRows = append(profileRows, r[2])
		}
	}
	if len(profileRows) != 1 {
		t.Fatalf("one profile naming one unapproved plugin, %d rows:\n%s",
			len(profileRows), strings.Join(profileRows, "\n"))
	}
	row := profileRows[0]
	if !strings.Contains(row, listed) {
		t.Errorf("doctor and `rta profile list` disagree:\ndoctor: %s\nlist:   %s", row, listed)
	}
	if !strings.Contains(row, "rta plugin trust dummy") {
		t.Errorf("the row does not name the command that fixes this: %s", row)
	}
	if strings.Contains(row, "not a registered plugin") {
		t.Errorf("an installed plugin is reported as missing: %s", row)
	}
}

// An unreadable config is the actionable case: zero-config is fine, a broken
// file is not, and doctor must not present the second as the first.
func TestDoctorFlagsABrokenConfig(t *testing.T) {
	_, configDir := isolate(t)
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte("output: [not a string\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, report(t), "config", "error", "")
}

// Corrupt state must be reported, not panicked over: the grants file is
// plaintext JSON a person can edit, so a person can break it.
func TestDoctorSurvivesACorruptGrantsFile(t *testing.T) {
	dataDir, _ := isolate(t)
	if err := os.WriteFile(filepath.Join(dataDir, "grants.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, report(t), "agent grants", "error", "")
}

// The theme row is SetThemeProblems' own reason to exist: theme.Apply
// already fell back to the built-in for a bad field before this is ever
// reached, so the row is not "did the color apply" — it always does — it is
// "why is the color on screen not the one written down", which nothing else
// says.
func TestDoctorReportsAThemeProblem(t *testing.T) {
	isolate(t)
	t.Cleanup(func() { SetThemeProblems(nil) })
	SetThemeProblems([]theme.Problem{{
		Field: "primary", Reason: `"not-a-color" is not a color`, Hint: "the form is #rrggbb",
	}})
	check(t, report(t), "theme", "warn", "primary")
}

// And nothing configured earns no row at all — the same quiet default every
// other doctor check gives a healthy machine.
func TestDoctorSaysNothingAboutThemeWhenNothingWasOverridden(t *testing.T) {
	isolate(t)
	t.Cleanup(func() { SetThemeProblems(nil) })
	SetThemeProblems(nil)
	if rows := report(t); rows["theme"] != [2]string{} {
		t.Errorf("theme row = %v, want none", rows["theme"])
	}
}

// A key rta does not read is a setting that quietly does nothing, and the
// config row beside it said ok.
func TestDoctorNamesEachKeyTheConfigHasThatRtaDoesNotRead(t *testing.T) {
	_, configDir := isolate(t)
	cfg := "output: json\ndashbord:\n  width: 2\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var warns []string
	for _, r := range doctorTable(t.Context(), testRegistry(t), false).Rows {
		if r[0] == "config" && r[1] == "warn" {
			warns = append(warns, r[2])
		}
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "dashbord") || !strings.Contains(warns[0], "line 2") {
		t.Errorf("config warnings = %q, want one naming dashbord and its line", warns)
	}
}

// A tile whose capability is gone is drawn as nothing; the config row said the
// tile was there. It names the tile and what it may have meant.
func TestDoctorNamesADashboardTileWhoseCapabilityIsGone(t *testing.T) {
	_, configDir := isolate(t)
	cfg := "dashboard:\n  tiles:\n    - id: demo.item.list\n    - id: demo.item.lst\n  add:\n    - id: net.info\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var warns []string
	for _, r := range doctorTable(t.Context(), testRegistry(t), false).Rows {
		if r[0] == "dashboard" && r[1] == "warn" {
			warns = append(warns, r[2])
		}
	}
	if len(warns) != 2 {
		t.Fatalf("dashboard warnings = %q, want one for demo.item.lst and one for net.info", warns)
	}
	if !strings.Contains(warns[0], "demo.item.lst") || !strings.Contains(warns[0], "did you mean demo.item.list") {
		t.Errorf("first warning = %q, want the typo and the id it nearly is", warns[0])
	}
	if !strings.Contains(warns[1], "net.info") {
		t.Errorf("second warning = %q, want net.info", warns[1])
	}
}

// A managed plugin runs from the real path of its store, and a data directory
// that is reached through a link — /tmp or /var on a Mac, a ~/.local a dotfiles
// manager keeps elsewhere — never matched it as written. The doctor then warned
// that the managed copy was shadowed, naming the managed copy itself as what ran
// instead, on the first command a person runs after an install.
func TestTheDoctorDoesNotCallAManagedCopyShadowedForTheSpellingOfItsDirectory(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", filepath.Join(link, "data"))
	t.Setenv("RTA_SYSTEM_DIR", "")
	digest := strings.Repeat("c", 64)
	binary := filepath.Join(real, "data", "plugins", "store", "pg", digest, "rta-plugin-pg")

	if err := os.MkdirAll(filepath.Dir(plugindist.LockPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	lock := `{"plugins":[{"name":"pg","digest":"` + digest + `","version":"v1","index":"local"}]}`
	if err := os.WriteFile(plugindist.LockPath(), []byte(lock), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(plugindist.BinDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "store", "pg", digest, "rta-plugin-pg"),
		filepath.Join(plugindist.BinDir(), "rta-plugin-pg")); err != nil {
		t.Fatal(err)
	}
	prev := loadedPlugins
	t.Cleanup(func() { SetLoadedPlugins(prev) })
	SetLoadedPlugins([]*pluginhost.Client{{
		Identity: pluginhost.Identity{Path: binary, Digest: digest},
		Declared: plugin.Plugin{Name: "pg"},
	}})

	rows := 0
	doctorManagedPlugins(func(check, status, detail string) {
		rows++
		if check != "managed pg" || status == "warn" || strings.Contains(detail, "shadowed") {
			t.Errorf("%s is %s: %s", check, status, detail)
		}
	})
	if rows != 1 {
		t.Errorf("doctor made %d managed rows, want the one", rows)
	}
}

// A record that does not parse is shown as empty everywhere it is read for
// display, which reads as "nothing managed" when it is the opposite: every
// managed plugin is in it, and the next install or removal refuses over it.
func TestTheDoctorSaysWhenTheLockDoesNotParse(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", "")
	if err := os.MkdirAll(filepath.Dir(plugindist.LockPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugindist.LockPath(), []byte(`{"plugins":[{"name":"pg","digest":"cc"},]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var rows []string
	doctorManagedPlugins(func(check, status, detail string) { rows = append(rows, check+" "+status+" "+detail) })
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "managed plugins warn") ||
		!strings.Contains(rows[0], plugindist.LockPath()) {
		t.Fatalf("doctor over a lock that does not parse: %q, want one warning naming the file", rows)
	}
}

// A `confine:` rta does not read is an error of the row about confinement, which names
// it: read as strict, a misspelt one would be a setting a person takes to be on.
func TestTheDoctorSaysAConfineThatIsNotStrictIsNotRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RTA_DATA_DIR", filepath.Join(home, "data"))
	t.Setenv("RTA_CONFIG", filepath.Join(home, "config.yaml"))
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("confine: Strict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var rows []string
	doctorConfinement(func(check, status, detail string) { rows = append(rows, check+" "+status+" "+detail) }, false)
	for _, r := range rows {
		if strings.HasPrefix(r, "plugin confinement error") && strings.Contains(r, `"Strict"`) {
			return
		}
	}
	t.Errorf("doctor = %q, want an error naming the confine: it does not read", rows)
}

// On Linux no plugin starts over a config that does not read, and the row that says so
// repeated what is wrong with it, under the row that is about it. Anything else that
// keeps plugins from starting is said by this row alone.
func TestTheConfinementRowLeavesTheConfigFaultToItsOwnRow(t *testing.T) {
	brokenHome(t, false)
	_, fault := config.Load()
	if fault == nil {
		t.Fatal("the config reads, so there is no fault to repeat")
	}
	got := confinementRefusal(fmt.Errorf("the configuration does not load, and none starts: %w", fault))
	if want := "the configuration does not load, and none starts — the config row says why"; got != want {
		t.Errorf("over a config that does not parse the row says %q, want %q", got, want)
	}
	if got := confinementRefusal(errors.New("no Landlock here")); got != "no Landlock here" {
		t.Errorf("another reason is said as %q", got)
	}
}

// A file of rta's own at a path the sandbox profile cannot spell is left out
// of what a plugin is denied, so that its spelling does not stop every plugin
// loading. The confinement row counts what is denied, and read alone it lets
// the operator take the key for one of them: the file gets a warning of its
// own, where there is a sandbox to be left out of. `confine: strict` changes
// nothing where the deny list confines, so the warning stands with it set.
//
// And so is what a client signs in with, where a variable of the client's puts it at such
// a path: one warning for the folder, however many files the client has in it. And a
// kubeconfig, which is nothing of rta's own.
func TestTheDoctorNamesAFileOfRtasOwnThePluginSandboxLeavesOut(t *testing.T) {
	for _, conf := range []string{"", "confine: strict\n"} {
		home := t.TempDir()
		t.Setenv("RTA_DATA_DIR", filepath.Join(home, "data"))
		t.Setenv("RTA_CONFIG", filepath.Join(home, "config", "config.yaml"))
		if conf != "" {
			if err := os.MkdirAll(filepath.Join(home, "config"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte(conf), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		key := filepath.Join(home, `the "work" box`, "rta.txt")
		client := filepath.Join(home, `the "work" client`)
		cluster := filepath.Join(home, strings.Repeat("deeper/", 1000), "clusters.yaml")
		t.Setenv("RTA_KV_IDENTITY", key)
		noHostCLIs(t)
		t.Setenv("CODEX_HOME", client)
		t.Setenv("KUBECONFIG", cluster)
		var rows []string
		doctorConfinement(func(check, status, detail string) { rows = append(rows, check+" "+status+" "+detail) }, false)
		var warned []string
		for _, r := range rows {
			if strings.Contains(r, key) || strings.Contains(r, client) || strings.Contains(r, cluster) {
				warned = append(warned, r)
			}
		}
		if !pluginhost.Confined() {
			if len(warned) != 0 {
				t.Errorf("config %q: no deny list confines here, yet a row names what it leaves out: %q", conf, warned)
			}
			continue
		}
		if len(warned) != 3 || !strings.HasPrefix(warned[0], "plugin confinement warn "+key+" is rta's own and is not denied") ||
			!strings.HasPrefix(warned[1], "plugin confinement warn the kubeconfig "+cluster+" is not denied") ||
			!strings.HasPrefix(warned[2], "plugin confinement warn what an AI client signs in with in "+client+" is not denied") {
			t.Fatalf("config %q: doctor = %q, want one warning naming %s, one naming the kubeconfig and one naming %s", conf, rows, key, client)
		}
		if !strings.HasPrefix(rows[0], "plugin confinement ok") {
			t.Errorf("config %q: the confinement row itself = %q, want it to stand: every other entry is denied",
				conf, rows[0])
		}
	}
}

// A copy in the system root that is the one running shadows the managed copy
// like any other, and is not a stray to go and remove: discovery ranks the root
// above the operator's store by design, which `rta plugin rm` cannot undo.
// The row says which it is, and says nothing of the root for a copy that sits
// anywhere else.
func TestTheDoctorSaysWhenTheCopyShadowingAManagedPluginIsTheSystemRoots(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", t.TempDir())
	digest := strings.Repeat("d", 64)
	if err := os.MkdirAll(filepath.Dir(plugindist.LockPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	lock := `{"plugins":[{"name":"pg","digest":"` + digest + `","version":"v1","index":"local"}]}`
	if err := os.WriteFile(plugindist.LockPath(), []byte(lock), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(plugindist.BinDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "store", "pg", digest, "rta-plugin-pg"),
		filepath.Join(plugindist.BinDir(), "rta-plugin-pg")); err != nil {
		t.Fatal(err)
	}
	prev := loadedPlugins
	t.Cleanup(func() { SetLoadedPlugins(prev) })

	for name, c := range map[string]struct {
		path       string
		wantInRoot bool
	}{
		"the system root's": {filepath.Join(pluginhost.SystemBin(), "rta-plugin-pg"), true},
		"one on $PATH":      {filepath.Join(t.TempDir(), "rta-plugin-pg"), false},
	} {
		SetLoadedPlugins([]*pluginhost.Client{{
			Identity: pluginhost.Identity{Path: c.path, Digest: strings.Repeat("e", 64)},
			Declared: plugin.Plugin{Name: "pg"},
		}})
		var status, detail string
		doctorManagedPlugins(func(_, s, d string) { status, detail = s, d })
		if status != "warn" || !strings.Contains(detail, "shadowed: calls run "+c.path) {
			t.Errorf("%s: %s: %s", name, status, detail)
		}
		if got := strings.Contains(detail, "system root"); got != c.wantInRoot {
			t.Errorf("%s: the row names the system root = %v, want %v: %s", name, got, c.wantInRoot, detail)
		}
	}
}

// A profile that maps a credential onto the store is graded against the store
// that exists, because the refusal an agent meets on it is the operator's to
// find and the commonest cause lies in what a server started from this shell
// can open. Doctor used to say ok for the profile and, two rows away, that a
// server started here could not open the store: both true, never put together.
//
// Only an environment that opens the store by itself is asked for the entries —
// no passphrase is ever prompted for here — and a credential an exported
// variable supplies is never looked for in it at all.
func TestAProfileThatReadsAStoreIsGradedAgainstWhatThisShellCanOpen(t *testing.T) {
	const passphrase = "correct horse battery staple"
	run := session(t, setRegistry(t))
	if _, errOut, err := run("profile", "set", "staging", "--plugin", "db", "--set", "host=db.internal",
		"--secret", "password=kv:staging-db-password"); err != nil {
		t.Fatalf("profile set: %v\n%s", err, errOut)
	}
	t.Setenv("RTA_KV_PASSPHRASE", passphrase)
	writeStore(t)

	rows := func(status string) []string {
		t.Helper()
		var out []string
		for _, row := range doctorReport(t.Context(), setRegistry(t)).(view.Table).Rows {
			if row[0] == "profile" && row[1] == status {
				out = append(out, row[2])
			}
		}
		return out
	}
	warns := func() []string { return rows("warn") }
	saying := func(status string, want ...string) bool {
		for _, w := range rows(status) {
			ok := true
			for _, part := range want {
				ok = ok && strings.Contains(w, part)
			}
			if ok {
				return true
			}
		}
		return false
	}

	t.Run("a store this shell cannot open", func(t *testing.T) {
		t.Setenv("RTA_KV_PASSPHRASE", "")
		if !saying("info", "staging-db-password", "could not open", "RTA_KV_PASSPHRASE") || saying("warn", "staging-db-password") {
			t.Errorf("a store this shell cannot open is not said, as a note, to be unreadable to a server:\n%v\n%v",
				rows("info"), warns())
		}
	})
	t.Run("an entry nobody made", func(t *testing.T) {
		if !saying("warn", "staging-db-password", "holds no such entry", "`rta kv set staging-db-password`") {
			t.Errorf("a store that opens and lacks the entry is not said to:\n%v", warns())
		}
	})
	t.Run("a passphrase that does not fit", func(t *testing.T) {
		t.Setenv("RTA_KV_PASSPHRASE", "not the one")
		if !saying("warn", "staging-db-password", "does not open from this environment") || saying("warn", "holds no such entry") {
			t.Errorf("a wrong passphrase must not read as an entry that is not there:\n%v", warns())
		}
		// The store's own words for it: a row that says only that the store
		// could not be decrypted leaves a reader to find which input was wrong.
		if !saying("warn", "staging-db-password", "wrong passphrase, or the store file is corrupt") {
			t.Errorf("the row does not say it is the passphrase that does not fit:\n%v", warns())
		}
	})
	t.Run("an entry that is there", func(t *testing.T) {
		if _, verr := kv.Store("staging-db-password", "hunter2", "", ""); verr != nil {
			t.Fatal(verr)
		}
		for _, w := range warns() {
			if strings.Contains(w, "staging-db-password") {
				t.Errorf("a credential that can be read is warned about: %s", w)
			}
		}
	})
	t.Run("the entry is exposed", func(t *testing.T) {
		expose(t, "staging-db-password")
		t.Cleanup(func() { lockAgain(t) })
		t.Setenv("RTA_KV_PASSPHRASE", "")
		if saying("info", "staging-db-password", "could not open") {
			t.Errorf("a credential that opens with no passphrase is said to be out of reach:\n%v", rows("info"))
		}
		if !saying("info", "1 profile credential comes from an exposed entry") {
			t.Errorf("nothing says the credential opens although the store does not:\n%v", rows("info"))
		}
	})
	t.Run("a variable supplies the credential", func(t *testing.T) {
		t.Setenv("RTA_KV_PASSPHRASE", "")
		t.Setenv("RTA_PROFILE_STAGING_PASSWORD", "from-the-environment")
		for _, w := range append(warns(), rows("info")...) {
			if strings.Contains(w, "staging-db-password") {
				t.Errorf("an entry the call never reads is mentioned: %s", w)
			}
		}
	})
}
