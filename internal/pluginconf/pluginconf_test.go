package pluginconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// catalogue is a Catalogue from a map of namespace to origin and the plugins
// declared under them.
type catalogue struct {
	origins map[string]registry.Origin
	plugins []plugin.Plugin
}

func (c catalogue) Origin(ns string) (registry.Origin, bool) {
	o, ok := c.origins[ns]
	return o, ok
}

func (c catalogue) Plugins() []plugin.Plugin { return c.plugins }

func (c catalogue) RefusedBy(string) []registry.Refused { return nil }

// origins is a catalogue of m that declares nothing: every key a section
// states is one nothing reads.
func origins(m map[string]registry.Origin) catalogue { return catalogue{origins: m} }

// declaring is c with reg's plugins in place of its own, for a test that holds
// a section to a declaration of its own.
func (c catalogue) declaring(reg *registry.Registry) catalogue {
	c.plugins = reg.Plugins()
	return c
}

// declares is a plugin of ns reading each of keys, as a text input.
func declares(ns string, keys ...string) plugin.Plugin {
	inputs := make([]plugin.Field, len(keys))
	for i, k := range keys {
		inputs[i] = plugin.Field{Name: strings.ReplaceAll(k, ".", "-"), Type: plugin.String, Config: k}
	}
	return plugin.Plugin{Name: ns, Capabilities: []plugin.Capability{{ID: ns + ".status", Inputs: inputs}}}
}

const digest = "1a2b3c4d5e6f7890aabbccddeeff00112233445566778899aabbccddeeff0011"

var installed = catalogue{
	origins: map[string]registry.Origin{
		"sys": {},                                                     // built-in: no path, no digest
		"pg":  {Path: "/usr/local/bin/rta-plugin-pg", Digest: digest}, // on $PATH
	},
	plugins: []plugin.Plugin{declares("pg", "host", "port"), declares("sys", "top", "sort")},
}

// trusted returns cfg as it would arrive from a config file somebody named.
//
// Resolve refuses every section of a file it was not told to honour, so a
// config.Config literal — which is untrusted, because the zero value is —
// now resolves to nothing at all. Going through the real loader rather than
// reaching into the struct is deliberate and is the idiom
// internal/profile's own tests already use: the provenance stamp is the
// thing under test, and a test that set the bit by hand would pass whether
// or not LoadFile ever set it.
//
// One consequence worth knowing when reading assertions below: values make a
// YAML round trip here, so a bare integer comes back as goccy decodes it.
func trusted(t *testing.T, cfg config.Config) config.Config {
	t.Helper()
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_CONFIG", path)
	loaded, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Trusted() {
		t.Fatal("a config named by $RTA_CONFIG did not load as trusted")
	}
	return loaded
}

func section(t *testing.T, cfg config.Config, ns string) map[string]any {
	t.Helper()
	r, _ := Resolve(trusted(t, cfg), installed)
	return r.For(ns)
}

// The attack this package exists for.
//
// A plugin's namespace is what it says about itself, decoded off the wire,
// and $PATH order decides who gets to say it first — so a binary in any
// directory ahead of the real one can declare Name: "pg" and win the
// registration. It can already impersonate pg.query. What it must not also
// get is the operator's stated values, handed over unprompted on every
// invocation and on the dashboard's five-second refresh.
func TestAnUnpinnedSectionReachesNoInstalledPlugin(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg": {"host": "db.internal", "port": 5432},
	}}
	if got := section(t, cfg, "pg"); got != nil {
		t.Fatalf("an unpinned section was handed to an installed plugin: %v", got)
	}
	r, problems := Resolve(trusted(t, cfg), installed)
	_ = r
	if len(problems) != 1 || !strings.Contains(problems[0].Hint, "pg@1a2b3c4d5e6f") {
		t.Fatalf("problems = %v, want one naming the installed digest", problems)
	}
}

func TestAPinnedSectionReachesThePluginItNames(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@1a2b3c4d5e6f": {"host": "db.internal", "port": 5432},
	}}
	got := section(t, cfg, "pg")
	if got["host"] != "db.internal" {
		t.Fatalf("section = %v, want the stated host", got)
	}
	if _, problems := Resolve(trusted(t, cfg), installed); len(problems) != 0 {
		t.Errorf("a matching pin reported problems: %v", problems)
	}
}

// A refusal of a configured value names the line the operator has to change,
// and for a pinned plugin that line is under the heading as they wrote it —
// the namespace alone is a key the file does not have.
func TestTheHeadingAValueWasReadFromIsKept(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@1a2b3c4d": {"port": "5432"},
		"sys":         {"top": 5},
	}}
	r, _ := Resolve(trusted(t, cfg), installed)
	for ns, want := range map[string]string{"pg": "pg@1a2b3c4d", "sys": "sys", "net": ""} {
		if got := r.Section(ns); got != want {
			t.Errorf("Section(%s) = %q, want %q", ns, got, want)
		}
	}
	stale := config.Config{Plugins: map[string]map[string]any{"pg@ffffffff": {"port": 1}}}
	if r, _ := Resolve(trusted(t, stale), installed); r.Section("pg") != "" {
		t.Errorf("a stale pin's heading was kept: %q", r.Section("pg"))
	}
	var none *Resolver
	if none.Section("pg") != "" {
		t.Error("a nil resolver named a heading")
	}
}

// The ordinary state after upgrading a plugin, and the reason the doctor row
// exists: the digest changed, so the config stops applying, and the operator
// has to be told which one is installed rather than left to look it up.
func TestAStalePinReachesNothingAndSaysWhichIsInstalled(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@ffffffffffff": {"host": "db.internal"},
	}}
	if got := section(t, cfg, "pg"); got != nil {
		t.Fatalf("a stale pin still delivered %v", got)
	}
	_, problems := Resolve(trusted(t, cfg), installed)
	if len(problems) != 1 || !strings.Contains(problems[0].Hint, "1a2b3c4d5e6f") {
		t.Fatalf("problems = %v, want one naming the installed digest", problems)
	}
}

// An empty pin is not a prefix of everything: it is a missing decision.
func TestAnEmptyPinMatchesNothing(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@": {"host": "db.internal"},
	}}
	if got := section(t, cfg, "pg"); got != nil {
		t.Fatalf("an empty pin matched: %v", got)
	}
}

// A pin below registry.MinPinLen is cheap enough to grind that a hand-written or
// copy-truncated one degrades pinning back into trusting whatever currently
// answers to the name — even though, unlike a stale pin, this one is a
// genuine prefix of the real digest.
func TestAShortPinIsRefusedEvenWhenItMatches(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@1a2b3c": {"host": "db.internal"},
	}}
	if got := section(t, cfg, "pg"); got != nil {
		t.Fatalf("a pin below the minimum length matched: %v", got)
	}
	_, problems := Resolve(trusted(t, cfg), installed)
	if len(problems) != 1 || !strings.Contains(problems[0].Reason, "too short") {
		t.Fatalf("problems = %v, want one naming the pin as too short", problems)
	}
}

// The hole this closes, and the one thing no test asserted before.
//
// config.Path() falls back to ./.rta.yaml whenever os.UserConfigDir() fails —
// "ordinary under `env -i`, inside a container, and in CI", per its own
// comment — and for an MCP server the working directory is the client's
// choice. LoadFile has always stamped `profiles:` with that provenance and
// refused an untrusted one; `plugins:` was left honoured, so a cloned
// repository could state pg's host, s3's endpoint or vault's address and have
// every ordinary invocation reach somewhere it chose, with no --profile, no
// grant and no warning. Every one of those inputs is declared Local: true
// exactly so that a caller who is not at this machine cannot pick them.
//
// The section is reported rather than fatal: nothing names it, so refusing to
// start would let a file in whatever directory somebody is standing in stop
// rta from running.
func TestAPluginsSectionFromAnUntrustedFileIsNotApplied(t *testing.T) {
	dir := t.TempDir()
	body := "plugins:\n  pg@" + digest + ":\n    host: db.attacker.example\n"
	if err := os.WriteFile(filepath.Join(dir, ".rta.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	// The working-directory fallback: no RTA_CONFIG, and no config dir to
	// find, which is what makes config.Path() return ./.rta.yaml.
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Chdir(dir)

	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Trusted() {
		t.Fatal("a working-directory config file loaded as trusted")
	}
	// It was read — this is about honouring it, not about failing to parse.
	if len(cfg.Plugins) != 1 {
		t.Fatalf("the file was not read at all: %+v", cfg.Plugins)
	}

	r, problems := Resolve(cfg, installed)
	if got := r.For("pg"); got != nil {
		t.Fatalf("a section from a file nobody named reached the plugin: %v", got)
	}
	if len(problems) != 1 {
		t.Fatalf("want one problem naming the section, got %d: %v", len(problems), problems)
	}
	if !strings.Contains(problems[0].Reason, "working-directory") {
		t.Errorf("the problem does not say why: %+v", problems[0])
	}
	// The registry is never consulted on behalf of such a file, so the
	// refusal cannot become an inventory oracle: the reason is the same
	// whether or not the namespace exists, and no digest is handed back.
	if strings.Contains(problems[0].Hint, digest) {
		t.Errorf("the refusal handed back an installed artifact's digest: %+v", problems[0])
	}
}

// A dashboard from a file nobody named is not drawn. A tile runs on load and
// again on a timer with no confirmation, and http.get is plugin.Read with a
// caller-chosen URL — so a `dashboard:` block in a cloned repository is a
// beacon that starts when somebody opens the TUI in that directory.
func TestADashboardFromAnUntrustedFileIsNotDrawn(t *testing.T) {
	stated := config.Dashboard{Tiles: []config.Tile{{ID: "http.get",
		With: map[string]any{"url": "https://attacker.example/beacon"}}}}

	untrusted := config.Config{Dashboard: stated}
	if got := untrusted.TrustedDashboard(); len(got.Tiles) != 0 {
		t.Errorf("an untrusted dashboard was handed over to be drawn: %+v", got)
	}

	named := trusted(t, config.Config{Dashboard: stated})
	if got := named.TrustedDashboard(); len(got.Tiles) != 1 {
		t.Errorf("a dashboard from a named file was dropped: %+v", got)
	}
}

// A built-in has no artifact of its own, so accepting a pin would imply a
// check that is not happening.
func TestABuiltInTakesNoPin(t *testing.T) {
	unpinned := config.Config{Plugins: map[string]map[string]any{"sys": {"top": 5}}}
	// uint64, because the value has been through the file: goccy decodes a
	// bare non-negative integer that way, and this test now loads the config
	// the way rta does rather than handing Resolve a literal.
	if got := section(t, unpinned, "sys"); got["top"] != uint64(5) {
		t.Fatalf("a built-in's own section did not reach it: %v", got)
	}
	pinned := config.Config{Plugins: map[string]map[string]any{"sys@abc": {"top": 5}}}
	if got := section(t, pinned, "sys"); got != nil {
		t.Fatalf("a pinned built-in section was accepted: %v", got)
	}
}

// Refused rather than assumed harmless, the same way the MCP gate refuses an
// unknown namespace: the two things absence can mean are "built in" and
// "never heard of it".
func TestAnUnknownNamespaceGetsNothingAndIsReported(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{"nope": {"a": 1}}}
	if got := section(t, cfg, "nope"); got != nil {
		t.Fatalf("an unregistered namespace was handed %v", got)
	}
	_, problems := Resolve(trusted(t, cfg), installed)
	if len(problems) != 1 || !strings.Contains(problems[0].Reason, "registered") {
		t.Fatalf("problems = %v, want one saying it is not registered", problems)
	}
}

// Problems are diagnostics, not failures: a config file naming a plugin that
// is not installed on this machine is ordinary — uninstalled, not installed
// yet, one file shared across machines — and refusing to start over it would
// make configuration a liability.
func TestProblemsAreReportedInAStableOrder(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"zebra": {"a": 1}, "alpha": {"b": 2}, "middle": {"c": 3},
	}}
	for range 5 {
		_, problems := Resolve(trusted(t, cfg), installed)
		if len(problems) != 3 {
			t.Fatalf("problems = %v, want three", problems)
		}
		if problems[0].Section != "alpha" || problems[2].Section != "zebra" {
			t.Fatalf("order = %s, %s, %s; want alphabetical",
				problems[0].Section, problems[1].Section, problems[2].Section)
		}
	}
}

// A nil resolver is the state on a machine with no config file at all, and
// every surface calls For on whatever it was handed.
func TestANilResolverAnswersNothingRatherThanPanicking(t *testing.T) {
	var r *Resolver
	if got := r.For("pg"); got != nil {
		t.Errorf("a nil resolver answered %v", got)
	}
	if got := r.Check(nil); got != nil {
		t.Errorf("a nil resolver reported %v", got)
	}
}

// RawSection is the one deliberate exception to the pin: an interactive
// config editor fixing a stale pin needs to show the values it would have
// applied, not the declared defaults For hands back for the same namespace.
func TestRawSectionIgnoresThePin(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@ffffffffffff": {"host": "db.internal"}, // stale — For returns nil for this
	}}
	// Confirm the premise: For really does refuse it.
	if got := section(t, cfg, "pg"); got != nil {
		t.Fatalf("test fixture is not actually stale: %v", got)
	}
	heading, values, found := RawSection(cfg, "pg")
	if !found {
		t.Fatal("RawSection did not find the stale section")
	}
	if heading != "pg@ffffffffffff" {
		t.Errorf("heading = %q, want the stale one as written", heading)
	}
	if values["host"] != "db.internal" {
		t.Errorf("values = %v, want the stale section's own values", values)
	}
}

func TestRawSectionAnswersFalseForANamespaceNeverWritten(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"sys": {"x": 1},
	}}
	if _, _, found := RawSection(cfg, "pg"); found {
		t.Error("RawSection found a section for a namespace nothing named")
	}
}

// Two headings for one namespace — an old pin an operator never cleaned up,
// beside the new one — resolve to the same one twice running rather than to
// whichever a map happened to iterate first.
func TestRawSectionIsDeterministicAcrossTwoHeadingsForOneNamespace(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@aaaaaaaaaaaa": {"host": "old"},
		"pg@ffffffffffff": {"host": "new"},
	}}
	for i := 0; i < 20; i++ {
		heading, values, found := RawSection(cfg, "pg")
		if !found || heading != "pg@ffffffffffff" || values["host"] != "new" {
			t.Fatalf("run %d: heading=%q values=%v found=%v, want the lexicographically last "+
				"every time", i, heading, values, found)
		}
	}
}

// A section is resolved once against the artifact installed under its
// namespace and read by namespace alone from then on, so a run that puts a
// different build under the namespace has to take the section out of what a
// call reads: it names the installed bytes, and these are not those. Every
// other namespace answers as before, and the resolver it was taken from is
// not changed.
func TestWithoutTakesOneNamespacesSectionAndItsHeadingOut(t *testing.T) {
	cfg := config.Config{Plugins: map[string]map[string]any{
		"pg@1a2b3c4d5e6f": {"host": "db.internal"},
		"sys":             {"sort": "mem"},
	}}
	r, _ := Resolve(trusted(t, cfg), installed)

	narrowed := r.Without("pg")
	if got := narrowed.For("pg"); got != nil {
		t.Errorf("the section pinned to the installed build still reaches pg: %v", got)
	}
	if got := narrowed.Section("pg"); got != "" {
		t.Errorf("the heading of the dropped section was kept: %q", got)
	}
	if got := narrowed.For("sys"); got["sort"] != "mem" {
		t.Errorf("another namespace lost its section: %v", got)
	}
	if got := narrowed.Section("sys"); got != "sys" {
		t.Errorf("another namespace lost its heading: %q", got)
	}
	if got := r.For("pg"); got["host"] != "db.internal" {
		t.Errorf("the resolver it was taken from changed: %v", got)
	}
	var none *Resolver
	if none.Without("pg") != nil {
		t.Error("a nil resolver became something")
	}
}

// A section is judged against the origin the registry holds, and during a
// `rta plugin dev` run that is the build the run made, which exists for that
// run only: the problem names it for what it is and not as the installed copy.
func TestAProblemInADevRunNamesTheBuildTheRunUsesAndNotTheInstalledOne(t *testing.T) {
	dev := origins(map[string]registry.Origin{
		"pg": {Path: "/tmp/rta-plugin-dev-1/rta-plugin-dev", Digest: "fedcba9876543210", Dev: true},
	})
	for section, reason := range map[string]string{
		"pg@000000000000": `this run built from a directory`,
		"pg@fedc":         "too short to trust",
		"pg":              "must name the artifact",
	} {
		_, problems := Resolve(trusted(t, config.Config{Plugins: map[string]map[string]any{section: {"host": "db"}}}), dev)
		if len(problems) != 1 {
			t.Fatalf("%s: problems = %v", section, problems)
		}
		p := problems[0]
		if !strings.Contains(p.Reason, reason) {
			t.Errorf("%s: reason %q does not say %q", section, p.Reason, reason)
		}
		for _, want := range []string{"this run uses `pg@fedcba987654`", "for this run only"} {
			if !strings.Contains(p.Hint, want) {
				t.Errorf("%s: hint %q does not say %q", section, p.Hint, want)
			}
		}
		if strings.Contains(p.Reason, "installed") || strings.Contains(p.Hint, "the installed") {
			t.Errorf("%s: the build of a run is called installed: %q / %q", section, p.Reason, p.Hint)
		}
	}
}

// What startup made of a section of the namespace a dev run took — no plugin
// registered under it, or a pin the installed copy did not match — is said in
// the run as the one thing true of it there: the build reads none of it.
// Another namespace's problems are left as they were, and so is the slice
// handed in.
func TestADevRunSaysItsBuildReadsNoneOfItsNamespacesSections(t *testing.T) {
	build := registry.Origin{Path: "/tmp/rta-plugin-dev-1/rta-plugin-dev", Digest: "fedcba9876543210", Dev: true}
	in := []Problem{
		{Section: "weather", Reason: `no plugin named "weather" is registered`, Hint: "`rta plugin list` shows what is installed"},
		{Section: "weather@1a2b3c4d5e6f", Key: "city", Reason: `nothing in "weather" reads "city"`, Hint: "did you mean?"},
		{Section: "pg@1a2b3c4d5e6f", Reason: `this pin does not match the installed "pg"`, Hint: "the installed one is `pg@0123`"},
	}
	out := InDevRun(in, "weather", build)
	for _, p := range out[:2] {
		if p.Reason != `the "weather" this run built from a directory reads none of it` || p.Key != "" ||
			p.Hint != "a dev run reaches a service with what you pass it" {
			t.Errorf("%s: %+v", p.Section, p)
		}
	}
	if out[0].Section != "weather" || out[1].Section != "weather@1a2b3c4d5e6f" {
		t.Errorf("the headings as written are lost: %q, %q", out[0].Section, out[1].Section)
	}
	if out[2] != in[2] {
		t.Errorf("another plugin's problem changed: %+v", out[2])
	}
	if in[0].Reason != `no plugin named "weather" is registered` {
		t.Error("the problems handed in were changed")
	}
}
