package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/registry"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// laterForm is a view of a kind added to the plugin contract after this rta was
// built, as the host reads it off the wire.
func laterForm() view.View { return wire.ViewFromProto(&rtav1.View{}) }

// answering is a registry with one capability, demo.thing.show, answering v.
func answering(t *testing.T, v view.View) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
		ID: "demo.thing.show", Summary: "show it", Safety: plugin.Read, Idempotent: true,
		Run: func(context.Context, plugin.Request) (view.View, error) { return v, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// The command line printed nothing and exited 0 for an answer it could not
// read, which is what it does for a command with nothing to say.
func TestAnAnswerInAFormThisRtaDoesNotKnowFailsTheCommand(t *testing.T) {
	stdout, stderr, err := run(t, answering(t, laterForm()), "demo", "thing", "show")
	if ExitCode(err) != 1 {
		t.Errorf("the command exited %d, want 1", ExitCode(err))
	}
	if said := stdout + stderr + errText(err); !strings.Contains(said, "a form this rta does not know") {
		t.Errorf("the command says %q", said)
	}
}

// One section that cannot be read says so where it stands, and the page around
// it is drawn as it would have been.
func TestASectionInAFormThisRtaDoesNotKnowLeavesThePage(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "head", View: view.Text{Body: "before it"}},
		{Title: "map", View: laterForm()},
		{Title: "tail", View: view.Text{Body: "after it"}},
	}}
	for _, format := range []string{"pretty", "json", "md"} {
		stdout, _, err := run(t, answering(t, page), "demo", "thing", "show", "-o", format)
		if err != nil {
			t.Errorf("-o %s: the page failed: %v", format, err)
		}
		for _, want := range []string{"before it", "a form this rta does not know", "after it"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("-o %s: the page does not say %q:\n%s", format, want, stdout)
			}
		}
	}
}

// partly is a registry holding demo as it is loaded when it declares more than
// this rta knows: demo.thing.show runs, and demo.thing.wipe, which declares a
// restriction added since, and demo.burn, whose class was, are refused.
func partly(t *testing.T) (*registry.Registry, *pluginhost.Client) {
	t.Helper()
	c := &pluginhost.Client{
		Identity: pluginhost.Identity{Path: "/bin/rta-plugin-demo", Digest: strings.Repeat("d", 64)},
		Declared: plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
			ID: "demo.thing.show", Summary: "show it", Safety: plugin.Read, Idempotent: true,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "shown"}, nil },
		}}},
		Refused: []registry.Refused{
			{Capability: plugin.Capability{ID: "demo.thing.wipe", Summary: "wipe it", Safety: plugin.Destructive},
				Unknown: []string{`the restriction "two_person"`}},
			{Capability: plugin.Capability{ID: "demo.burn", Summary: "burn it"}, Unknown: []string{"a safety class"}},
		},
	}
	reg := registry.New()
	if err := reg.RegisterFrom(c.Declared, c.Origin(), c.Refused...); err != nil {
		t.Fatal(err)
	}
	return reg, c
}

const wipeRefused = `demo.thing.wipe is refused: it declares the restriction "two_person", which this rta does not know`

// A command somebody types for a refused capability is answered with why, and
// not as a word rta has never heard: whatever they typed after it, since this
// rta may not know its inputs either. Nothing beside it changes.
func TestTheCommandOfARefusedCapabilitySaysWhy(t *testing.T) {
	for _, args := range [][]string{
		{"demo", "thing", "wipe"},
		{"demo", "thing", "wipe", "a-key", "--force", "--yes", "--with=two"},
		{"explain", "demo.thing.wipe"},
	} {
		reg, _ := partly(t)
		stdout, stderr, err := run(t, reg, args...)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != registry.CodeRefused || ExitCode(err) != 1 {
			t.Errorf("%v exited %d with %v", args, ExitCode(err), err)
			continue
		}
		if !strings.Contains(verr.Message, wipeRefused) || !strings.Contains(verr.Hint, "upgrade rta") {
			t.Errorf("%v says %+v (%s%s)", args, *verr, stdout, stderr)
		}
	}
	reg, _ := partly(t)
	if stdout, _, err := run(t, reg, "demo", "thing", "show"); err != nil || !strings.Contains(stdout, "shown") {
		t.Errorf("the capability beside it answered %q, %v", stdout, err)
	}
	if stdout, _, _ := run(t, reg, "demo", "--help"); !strings.Contains(stdout, "burn") || !strings.Contains(stdout, "needs a newer rta") {
		t.Errorf("the plugin's help does not list what is refused:\n%s", stdout)
	}
	if stdout, _, err := run(t, reg, "demo", "burn", "--help"); err != nil || !strings.Contains(stdout, "a safety class") {
		t.Errorf("the refused command's help says %q, %v", stdout, err)
	}
}

// An ID is asked for by whoever read it in the plugin's own README. That there is
// another capability under it is no answer to them: the list of that one alone, and
// exit 0, read as a plugin that has never had the one they named.
func TestExplainingARefusedCapabilityWithAnotherUnderItSaysWhy(t *testing.T) {
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
		ID: "demo.show.all", Summary: "show them all", Safety: plugin.Read, Idempotent: true,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
	}}}, registry.Origin{}, registry.Refused{Capability: plugin.Capability{ID: "demo.show", Summary: "show it"},
		Unknown: []string{`the restriction "two_person"`}}); err != nil {
		t.Fatal(err)
	}
	stdout, _, err := run(t, reg, "explain", "demo.show")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != registry.CodeRefused || ExitCode(err) != 1 || stdout != "" {
		t.Errorf("explain demo.show exited %d with %v and printed:\n%s", ExitCode(err), err, stdout)
	}
	if stdout, _, err := run(t, reg, "explain", "demo.show.all"); err != nil || !strings.Contains(stdout, "show them all") {
		t.Errorf("explain demo.show.all: %v\n%s", err, stdout)
	}
}

// Every listing of what is installed names what is refused, with the reason and
// the way out: a capability left out in silence reads as one the plugin does not
// have.
func TestWhatIsRefusedIsListedWhereverThePluginIs(t *testing.T) {
	reg, c := partly(t)
	for _, args := range [][]string{
		{"plugin", "list", "-o", "json"}, {"explain", "-o", "json"}, {"explain", "demo", "-o", "json"},
		{"explain", "demo.thing", "-o", "json"},
	} {
		stdout, _, err := run(t, reg, args...)
		var got struct {
			Warnings []view.Error `json:"warnings"`
		}
		if uerr := json.Unmarshal([]byte(stdout), &got); err != nil || uerr != nil {
			t.Errorf("%v: %v, %v: %s", args, err, uerr, stdout)
			continue
		}
		if !slices.ContainsFunc(got.Warnings, func(w view.Error) bool {
			return w.Code == registry.CodeRefused && w.Message == wipeRefused && strings.Contains(w.Hint, "upgrade rta")
		}) {
			t.Errorf("%v does not say what is refused: %+v", args, got.Warnings)
		}
	}
	// A list of something else says nothing about it.
	if stdout, _, _ := run(t, reg, "explain", "demo.thing.show", "-o", "json"); strings.Contains(stdout, "two_person") {
		t.Errorf("the card of another capability speaks of the refused one: %s", stdout)
	}

	prev := loadedPlugins
	t.Cleanup(func() { SetLoadedPlugins(prev) })
	SetLoadedPlugins([]*pluginhost.Client{c})
	var rows []string
	doctorLoadedPlugins(t.Context(), func(check, status, detail string) { rows = append(rows, check+" "+status+" "+detail) })
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "plugin demo warn ") || !strings.Contains(rows[0], wipeRefused) ||
		!strings.Contains(rows[0], "demo.burn is refused") || !strings.Contains(rows[0], "upgrade rta") {
		t.Errorf("doctor says %q", rows)
	}

	report := view.WarningsOf(devReport(reg, c))
	if !slices.ContainsFunc(report, func(w view.Error) bool { return w.Message == wipeRefused }) {
		t.Errorf("the plugin's author is told %+v", report)
	}
}

// The plugin is who says how many of its capabilities are refused, and one new
// restriction on each of them is all of them. A page about more than that names a few
// and counts the rest, with the command that names every one.
func TestAPageNamesAFewOfWhatAPluginHasRefusedAndCountsTheRest(t *testing.T) {
	_, c := partly(t)
	c.Refused = nil
	for i := range 40 {
		c.Refused = append(c.Refused, registry.Refused{Capability: plugin.Capability{
			ID: fmt.Sprintf("demo.thing.n%02d", i), Summary: "one of them"}, Unknown: []string{`the restriction "two_person"`}})
	}
	reg := registry.New()
	if err := reg.RegisterFrom(c.Declared, c.Origin(), c.Refused...); err != nil {
		t.Fatal(err)
	}
	prev := loadedPlugins
	t.Cleanup(func() { SetLoadedPlugins(prev) })
	SetLoadedPlugins([]*pluginhost.Client{c})
	var row string
	doctorLoadedPlugins(t.Context(), func(_, _, detail string) { row += detail })

	list, _, err := run(t, reg, "plugin", "list", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	rep := plugindist.Report{Name: "demo", Version: "2.0.0", Index: "lab", URL: "file:///x",
		Digest: c.Identity.Digest, Path: "/store/demo", Declared: c.Declared, Refused: c.Refused}
	up := plugindist.Upgraded{Report: rep, FromVersion: "1.0.0", FromDigest: strings.Repeat("a", 64)}
	sweep, verr := upgradeAllView([]plugindist.UpgradeOutcome{{Upgraded: up}}, nil, false)
	if verr != nil {
		t.Fatal(verr)
	}
	for page, said := range map[string]string{
		"doctor":                   row,
		"plugin list":              list,
		"the sweep":                fmt.Sprint(view.WarningsOf(sweep)),
		"the receipt of install":   pairText(installView(rep, false).(view.KeyValue).Pairs),
		"the receipt of upgrade":   pairText(upgradeAnswer(up, false).Pairs),
		"the preview of an update": pairText(upgradeAnswer(up, true).Pairs),
	} {
		if n := strings.Count(said, "demo.thing.n"); n != 3 || !strings.Contains(said, "37 more") || !strings.Contains(said, "rta explain demo") {
			t.Errorf("%s names %d of them:\n%s", page, n, said)
		}
	}

	// And that command does.
	if out, _, err := run(t, reg, "explain", "demo", "-o", "json"); err != nil || strings.Count(out, "demo.thing.n") < 40 {
		t.Errorf("explain demo names %d of them (%v)", strings.Count(out, "demo.thing.n"), err)
	}
}

// What a build widens is the plugin's to say as well, one line for each capability,
// and a sweep prints it for every plugin it holds.
func TestASweepNamesAFewOfTheChangesItHoldsAPluginFor(t *testing.T) {
	outcome := func(n int) plugindist.UpgradeOutcome {
		o := plugindist.UpgradeOutcome{Upgraded: plugindist.Upgraded{Report: plugindist.Report{Name: "demo", Version: "2.0.0"}, FromVersion: "1.0.0"}}
		for i := range n {
			o.Widenings = append(o.Widenings, fmt.Sprintf("+ demo.thing.n%02d  destructive", i))
		}
		return o
	}
	for n, more := range map[int]string{1: "", 8: "", 9: "1 more change", 40: "32 more changes"} {
		v, _ := upgradeAllView([]plugindist.UpgradeOutcome{outcome(n)}, nil, false)
		warnings := view.WarningsOf(v)
		if len(warnings) != 1 || strings.Count(warnings[0].Message, "demo.thing.n") != min(n, 8) ||
			strings.Contains(warnings[0].Message, "more") != (more != "") || !strings.Contains(warnings[0].Message, more) ||
			!strings.Contains(warnings[0].Hint, "--dry-run` shows the whole declaration diff") {
			t.Errorf("held for %d changes, the sweep says %+v", n, warnings)
		}
	}
}

// partlyConfigured is a registry holding demo with settings: demo.show, which
// reads `host`, runs, and demo.wipe is refused. It reads `host`, `window`, `addr`,
// which a forward fills, and `keep`, whose type was added since, and takes a
// credential of a type there is and one of a type added since. No profile fills
// `pin`, a credential, or `code`, of a type added since. The build renamed `span` to
// `retention.window`.
func partlyConfigured(t *testing.T) (*registry.Registry, plugin.Plugin, []registry.Refused) {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Config: "host", Help: "host"}
	runs := plugin.Plugin{Name: "demo", Summary: "d", Renamed: map[string]string{"span": "retention.window"}, Capabilities: []plugin.Capability{{
		ID: "demo.show", Summary: "show it", Safety: plugin.Read, Inputs: []plugin.Field{host},
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "shown"}, nil },
	}}}
	refused := []registry.Refused{{
		Capability: plugin.Capability{ID: "demo.wipe", Summary: "wipe it", Safety: plugin.Destructive,
			Inputs: []plugin.Field{host,
				{Name: "window", Type: plugin.Int, Config: "retention.window", Min: 1, Max: 9, Help: "\x1b[31mred"},
				{Name: "keep", Config: "keep", Help: "\x1b[31mred"},
				{Name: "addr", Type: plugin.String, Config: "addr", Local: true, Endpoint: plugin.EndpointAddress},
				{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true},
				{Name: "seal", Local: true, EnvFallback: true},
				{Name: "pin", Type: plugin.Secret},
				{Name: "code"},
			}},
		Unknown: []string{`the restriction "two_person"`},
	}}
	reg := registry.New()
	if err := reg.RegisterFrom(runs, registry.Origin{Path: "/bin/rta-plugin-demo", Digest: strings.Repeat("d", 64)},
		refused...); err != nil {
		t.Fatal(err)
	}
	return reg, runs, refused
}

// What the operator states for a capability this rta refuses is stated, and is
// used by the rta that runs it. No surface says that nothing reads it: the advice
// after those words is to remove the line.
func TestASettingOfARefusedCapabilityIsNotCalledUnread(t *testing.T) {
	run := repinSession(t)
	reg, declared, refused := partlyConfigured(t)
	const body = "plugins:\n  demo@%[1]s:\n    host: db.internal\n    retention.window: 5\n    keep: 3w\n" +
		"profiles:\n  staging:\n    plugins:\n      demo@%[1]s:\n        set:\n          host: s.internal\n" +
		"          keep: 2w\n        only:\n          retention.window: [1, 2]\n" +
		"  tunnelled:\n    plugins:\n      demo@%[1]s:\n        kube: lab/app/svc/demo:5432\n" +
		"        secrets:\n          seal: kv:demo-seal\n"
	stale, now := fmt.Sprintf(body, "111111111111"), fmt.Sprintf(body, "dddddddddddd")

	writeConfig(t, stale)
	up := plugindist.Upgraded{Report: plugindist.Report{Name: "demo", Version: "2.0.0", Declared: declared,
		Refused: refused}, FromDeclared: declared}
	if got := unreadKeyPairs(up, false); len(got) != 0 {
		t.Errorf("the receipt of the move says %+v", got)
	}
	for _, args := range [][]string{
		{"config", "repin", "--plugin", "demo"}, {"profile", "repin", "staging", "--plugin", "demo"},
	} {
		if out, errOut, err := run(reg, append(args, "-o", "json")...); err != nil ||
			!strings.Contains(out, "repinned to demo@dddddddddddd") || strings.Contains(out, "not read") {
			t.Errorf("%v: %v %s\n%s", args, err, errOut, out)
		}
	}

	writeConfig(t, now)
	var rows []string
	doctorPluginConfig(reg, func(check, status, detail string) { rows = append(rows, check+" "+status+" "+detail) })
	if len(rows) != 1 || rows[0] != "plugin config ok 1 configured" {
		t.Errorf("doctor says %q", rows)
	}
	if problems := configProblems(reg, config.Path(), []byte(now)); len(problems) != 0 {
		t.Errorf("the check of the file says %+v", problems)
	}
	out, _, err := run(reg, "config", "show", "-o", "json")
	if err != nil || strings.Contains(out, "nothing in demo reads it") || strings.Contains(out, "(nothing reads it)") {
		t.Errorf("config show (%v) says:\n%s", err, out)
	}
	if out, _, _ := run(reg, "config", "show", "-o", "md"); strings.Count(out, "read by a capability this rta refuses to run") != 2 {
		t.Errorf("config show does not say what the two settings wait for:\n%s", out)
	}
	for _, name := range []string{"staging", "tunnelled"} {
		if out, errOut, err := run(reg, "profile", "show", name, "-o", "json"); err != nil || strings.Contains(out, "problem") {
			t.Errorf("profile show %s (%v %s) says:\n%s", name, err, errOut, out)
		}
	}
}

// And what writes a setting writes it, by the type the refused capability gives it
// where this rta knows the type, and prints none of that declaration's own text: it
// was held to no rule.
func TestASettingOfARefusedCapabilityIsWritten(t *testing.T) {
	run := repinSession(t)
	reg, _, _ := partlyConfigured(t)
	for _, args := range [][]string{
		{"config", "set", "plugins.demo.retention.window", "5"},
		{"config", "set", "plugins.demo.keep", "3w"},
		{"profile", "set", "staging", "--plugin", "demo", "--set", "host=s", "--set", "retention.window=6", "--set", "keep=2w"},
		{"profile", "set", "staging", "--plugin", "demo", "--only", "retention.window=6"},
	} {
		if out, errOut, err := run(reg, args...); err != nil || strings.Contains(out+errOut, "\x1b[31mred") {
			t.Errorf("%v: %v %s%s", args, err, out, errOut)
		}
	}
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	section, conn := cfg.Plugins["demo@dddddddddddd"], cfg.Profiles["staging"].Plugins["demo@dddddddddddd"]
	for name, got := range map[string]any{"section": section["retention.window"], "set": conn.Set["retention.window"]} {
		if text := fmt.Sprintf("%T", got); !strings.Contains(text, "int") {
			t.Errorf("%s: the window is written as %T %v", name, got, got)
		}
	}
	if section["keep"] != "3w" || conn.Set["keep"] != "2w" {
		t.Errorf("a value of a type this rta does not know is not kept as typed: %+v, %+v", section, conn.Set)
	}
	if _, _, err := run(reg, "config", "unset", "plugins.demo.keep"); err != nil {
		t.Errorf("config unset: %v", err)
	}

	// The schema an editor holds the file to says nothing of them, and flags
	// nothing in the section for it. Without a refused capability it is closed.
	open := func(reg *registry.Registry) bool {
		_, declared, _ := partlyConfigured(t)
		return pluginSchema(reg, declared)["additionalProperties"] != false
	}
	whole := registry.New()
	_, declared, _ := partlyConfigured(t)
	if err := whole.Register(declared); err != nil {
		t.Fatal(err)
	}
	if !open(reg) || open(whole) {
		t.Errorf("the schema of the section is open: %v for a plugin read in part, %v for one read whole", open(reg), open(whole))
	}
}

// A plugin all of whose keys are read by the part of it this rta refuses does read
// keys, and a slip in one of them is not told that it has none.
func TestAPluginWhoseKeysAreAllRefusedIsNotSaidToReadNone(t *testing.T) {
	_, runs, refused := partlyConfigured(t)
	runs.Capabilities[0].Inputs = nil
	for name, tc := range map[string]struct {
		refused []registry.Refused
		want    string
	}{
		"read in part": {refused, "upgrade rta"}, "read whole": {nil, "demo reads no config keys at all"},
	} {
		reg := registry.New()
		if err := reg.RegisterFrom(runs, registry.Origin{Path: "/bin/rta-plugin-demo", Digest: strings.Repeat("d", 64)},
			tc.refused...); err != nil {
			t.Fatal(err)
		}
		_, verr := resolveConfigKey(reg, "plugins.demo.windw")
		if verr == nil || verr.Code != "core.config.key.unknown" || !strings.Contains(verr.Hint, tc.want) ||
			(tc.refused != nil && strings.Contains(verr.Hint, "no config keys")) {
			t.Errorf("of a plugin %s: %+v", name, verr)
		}
	}
}

// A key the plugin renamed is named by what it became, on each surface that says
// nothing reads the old one, though what reads the new one is refused here.
func TestAKeyRenamedToOneOfARefusedCapabilityIsToldItsNewName(t *testing.T) {
	run := repinSession(t)
	reg, declared, refused := partlyConfigured(t)
	const became = "it reads `retention.window` in its place"
	const body = "plugins:\n  demo@%[1]s:\n    span: 5\n" +
		"profiles:\n  staging:\n    plugins:\n      demo@%[1]s:\n        set:\n          span: 5\n"

	writeConfig(t, fmt.Sprintf(body, "111111111111"))
	up := plugindist.Upgraded{Report: plugindist.Report{Name: "demo", Version: "2.0.0", Declared: declared,
		Refused: refused}, FromDeclared: declared}
	if got := pairText(unreadKeyPairs(up, false)); strings.Count(got, became) != 2 {
		t.Errorf("the receipt of the move says %q", got)
	}
	for _, args := range [][]string{
		{"config", "repin", "--plugin", "demo"}, {"profile", "repin", "staging", "--plugin", "demo"},
	} {
		if out, errOut, err := run(reg, append(args, "-o", "json")...); err != nil || !strings.Contains(out, became) {
			t.Errorf("%v: %v %s\n%s", args, err, errOut, out)
		}
	}

	// `rta config set` is asked for the old name, of a plugin with other keys and of
	// one whose keys are all read by what is refused.
	keyless := declared
	keyless.Capabilities = slices.Clone(declared.Capabilities)
	keyless.Capabilities[0].Inputs = nil
	alone := registry.New()
	if err := alone.RegisterFrom(keyless, registry.Origin{}, refused...); err != nil {
		t.Fatal(err)
	}
	for name, reg := range map[string]*registry.Registry{"with others": reg, "alone": alone} {
		_, verr := resolveConfigKey(reg, "plugins.demo.span")
		if verr == nil || !strings.Contains(verr.Hint, "demo reads `plugins.demo.retention.window` in its place") {
			t.Errorf("%s: config set says %+v", name, verr)
		}
	}
}

// A profile written for the part of a plugin this rta refuses is no reason for an
// agent to name one: what runs takes none, so no call of it is refused for that.
func TestAProfileForThePartRefusedAsksNothingOfAnAgent(t *testing.T) {
	reg, runs, refused := partlyConfigured(t)
	runs.Capabilities[0].Inputs = nil
	takesNone := registry.New()
	if err := takesNone.RegisterFrom(runs, registry.Origin{Path: "/bin/rta-plugin-demo", Digest: strings.Repeat("d", 64)},
		refused...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	cfg := trustedConfig(t, config.Config{
		Plugins: map[string]map[string]any{"demo@dddddddddddd": {"host": "db.internal"}},
		Profiles: map[string]config.Profile{"staging": {Plugins: map[string]config.Connection{
			"demo@dddddddddddd": {Set: map[string]any{"host": "s.internal"}}}}},
	})
	for reg, want := range map[*registry.Registry]bool{reg: true, takesNone: false} {
		SetPluginConfig(pluginconf.Resolve(cfg, reg))
		var rows []string
		doctorProfiles(reg, func(_, _, detail string) { rows = append(rows, detail) })
		if said := strings.Contains(strings.Join(rows, " "), "agents must now name a profile for demo"); said != want {
			t.Errorf("a capability that takes a profile runs: %v, and doctor says %q", want, rows)
		}
	}
}

// A credential of a refused capability is one: typed where a file is read on every
// call, it is not printed back and not written.
func TestACredentialOfARefusedCapabilityIsStillOne(t *testing.T) {
	run := repinSession(t)
	reg, _, _ := partlyConfigured(t)
	value := strings.Repeat("s3", 6)
	for _, input := range []string{"token", "seal"} {
		writeConfig(t, "plugins:\n  demo@dddddddddddd:\n    host: h\n    "+input+": "+value+"\n"+
			"profiles:\n  staging:\n    plugins:\n      demo@dddddddddddd:\n        set:\n          "+input+": "+value+"\n")
		for _, args := range [][]string{
			{"config", "show"}, {"config", "get", "plugins"}, {"config", "get", "plugins.demo@dddddddddddd." + input},
			{"profile", "show", "staging"},
		} {
			if out, errOut, _ := run(reg, args...); strings.Contains(out+errOut, value) {
				t.Errorf("%v prints the credential:\n%s%s", args, out, errOut)
			}
		}
		_, _, err := run(reg, "profile", "set", "dev", "--plugin", "demo", "--set", input+"="+value)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "core.profile.set.secret" {
			t.Errorf("profile set --set %s answers %v", input, err)
		}
	}
}

// And one no profile fills is not said to be mapped with `--secret`, which would be
// refused in turn: it is given on a call, and rta makes none of this one. What is
// said is that.
func TestAnInputOnlyARefusedCapabilityTakesIsNotAdvisedAsASecret(t *testing.T) {
	run := repinSession(t)
	reg, _, _ := partlyConfigured(t)
	for _, input := range []string{"pin", "code"} {
		for _, args := range [][]string{
			{"config", "set", "plugins.demo." + input, "123"},
			{"profile", "set", "dev", "--plugin", "demo", "--set", input + "=123"},
			{"profile", "set", "dev", "--plugin", "demo", "--only", input + "=123"},
		} {
			_, _, err := run(reg, args...)
			var verr *view.Error
			if !errors.As(err, &verr) || verr.Code != registry.CodeRefused ||
				!strings.Contains(verr.Message, `"`+input+`" is an input of demo.wipe`) || strings.Contains(verr.Message, "123") ||
				!strings.Contains(verr.Message, `the restriction "two_person"`) || verr.Hint != registry.UpgradeHint {
				t.Errorf("%v answers %v (%+v)", args, err, verr)
			}
		}
	}
	// The one a profile fills is stored and mapped, today, for the rta that takes it.
	for _, input := range []string{"token", "seal"} {
		_, _, err := run(reg, "config", "set", "plugins.demo."+input, "123")
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "core.config.key.secret" || !strings.Contains(verr.Hint, "--secret "+input+"=kv:") {
			t.Errorf("config set of %s answers %v", input, err)
		}
	}
}

// A grant on what the new build has refused is not issued again by the command that
// issues the others: that answers with the refusal. It is said apart, in the receipt
// of the move, in a sweep, which prints the same lines, and in doctor.
func TestAGrantOnWhatIsRefusedNowIsSaidToWait(t *testing.T) {
	isolate(t)
	reg, c := partly(t)
	old := strings.Repeat("a", 64)
	now := time.Now()
	stand := func(targets ...string) {
		var grants []grant.Grant
		for _, target := range targets {
			grants = append(grants, grant.Grant{Target: target, Agent: "claude", Digest: old, Issued: now, Expires: now.Add(time.Hour)})
		}
		if verr := grant.Save(grants); verr != nil {
			t.Fatal(verr)
		}
	}
	up := plugindist.Upgraded{Report: plugindist.Report{Name: "demo", Version: "2.0.0", Digest: c.Identity.Digest,
		Declared: c.Declared, Refused: c.Refused}, FromVersion: "1.0.0", FromDigest: old}

	stand("demo.thing.show", "demo.thing.wipe", "demo.burn")
	for dryRun, tense := range map[bool]string{false: "authorize nothing now: ", true: "will authorize nothing after the upgrade: "} {
		var rows []string
		for _, p := range leftBehind(up, dryRun) {
			if p.Key == "your grants" {
				rows = append(rows, p.Value)
			}
		}
		if len(rows) != 2 || !strings.HasPrefix(rows[0], "1 grant issued against demo@aaaaaaaaaaaa ") ||
			!strings.HasSuffix(rows[0], ": demo.thing.show — `rta grant allow` issues it again for demo@dddddddddddd") {
			t.Fatalf("dry run %v: the receipt says %q", dryRun, rows)
		}
		if !strings.HasPrefix(rows[1], "2 grants issued against demo@aaaaaaaaaaaa "+tense+"demo.thing.wipe, demo.burn — ") ||
			!strings.Contains(rows[1], "upgrade rta") || strings.Contains(rows[1], "grant allow") {
			t.Errorf("dry run %v: of the refused ones the receipt says %q", dryRun, rows[1])
		}
	}

	var rows []string
	doctorGrants(reg, func(_, status, detail string) {
		if status == "warn" {
			rows = append(rows, detail)
		}
	})
	if len(rows) != 2 || !strings.Contains(rows[0], "nothing: demo.thing.show — ") || !strings.Contains(rows[0], "`rta grant allow` issues it again") {
		t.Fatalf("doctor says %q", rows)
	}
	if !strings.Contains(rows[1], "nothing: demo.thing.wipe, demo.burn — ") || !strings.Contains(rows[1], "upgrade rta") ||
		strings.Contains(rows[1], "grant allow") {
		t.Errorf("of the refused ones doctor says %q", rows[1])
	}

	// A server that was open through it goes on by the build before, and what it lets through is not
	// nothing.
	server := agentsession.Record{ID: agentsession.NewID(), Agent: "claude", Since: now, PID: 4242, Plugins: map[string]string{"demo": old}}
	if err := agentsession.Start(server); err != nil {
		t.Fatal(err)
	}
	stand("demo.thing.show")
	for dryRun, want := range map[bool]string{
		false: "1 grant issued against demo@aaaaaaaaaaaa still lets calls through in a server that started with that build: demo.thing.show — " +
			"reconnect the client to end that: claude (pid 4242, demo); then `rta grant allow` issues it again for demo@dddddddddddd",
		true: "1 grant issued against demo@aaaaaaaaaaaa will still let calls through after the upgrade in a server that started with that build: demo.thing.show — " +
			"reconnect the client to end that: claude (pid 4242, demo); then `rta grant allow` issues it again for demo@dddddddddddd",
	} {
		if got := pairText(leftBehind(up, dryRun)); !strings.Contains(got, want) || strings.Contains(got, "nothing") {
			t.Errorf("dry run %v: with a server open the receipt says %q, want %q", dryRun, got, want)
		}
	}
	agentsession.End(server.ID)

	// With none left to issue, nothing says to.
	stand("demo.burn")
	if got := pairText(leftBehind(up, false)); strings.Contains(got, "grant allow") || strings.Count(got, "your grants") != 1 {
		t.Errorf("with the refused one alone the receipt says %q", got)
	}
}

// A tile the configuration states of one is listed as what the screen draws of it, and
// doctor says the same.
func TestATileStatedOfARefusedCapabilityIsListedAsThat(t *testing.T) {
	run := repinSession(t)
	writeConfig(t, "dashboard:\n  tiles:\n    - id: demo.thing.show\n    - id: demo.thing.wipe\n")
	reg, _ := partly(t)
	stdout, _, err := run(reg, "dashboard", "list", "-o", "json")
	var got struct {
		Rows     [][]string   `json:"rows"`
		Warnings []view.Error `json:"warnings"`
	}
	if uerr := json.Unmarshal([]byte(stdout), &got); err != nil || uerr != nil {
		t.Fatalf("%v, %v: %s", err, uerr, stdout)
	}
	if len(got.Rows) != 2 || got.Rows[1][0] != "demo.thing.wipe" || got.Rows[1][5] != "never, it is refused" || got.Rows[0][5] == got.Rows[1][5] {
		t.Errorf("the list is %q", got.Rows)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Message != wipeRefused || got.Warnings[0].Hint != registry.UpgradeHint {
		t.Errorf("beside the list it says %+v", got.Warnings)
	}

	var rows []string
	doctorDashboardTiles(reg, func(_, status, detail string) { rows = append(rows, status+" "+detail) })
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "warn tile demo.thing.wipe draws an error: "+wipeRefused) {
		t.Errorf("doctor says %q", rows)
	}
}

// A capability the config names that this rta refuses is refused by name there as
// well. "No capability named" is what a typo is told, with another one offered.
func TestATileOfARefusedCapabilityIsRefusedByName(t *testing.T) {
	for _, args := range [][]string{
		{"dashboard", "add", "demo.thing.wipe"},
		{"config", "set", "dashboard.hidden", "demo.thing.wipe"},
		{"config", "set", "dashboard.order", "demo.thing.wipe@staging"},
	} {
		reg, _ := partly(t)
		_, _, err := run(t, reg, args...)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != registry.CodeRefused || !strings.Contains(verr.Message, wipeRefused) {
			t.Errorf("%v answers %v", args, err)
		}
	}
}

// The receipt of an install or an upgrade is what whoever chose the plugin reads
// before they use it, so what this rta will not run of it is a row there.
func TestTheReceiptsSayWhatIsRefused(t *testing.T) {
	_, c := partly(t)
	rep := plugindist.Report{Name: "demo", Version: "2.0.0", Index: "lab", URL: "file:///x",
		Digest: c.Identity.Digest, Path: "/store/demo", Declared: c.Declared, Refused: c.Refused}
	for name, receipt := range map[string]view.View{
		"install":           installView(rep, false),
		"install --dry-run": installView(rep, true),
		"upgrade":           upgradeAnswer(plugindist.Upgraded{Report: rep, FromVersion: "1.0.0", FromDigest: c.Identity.Digest}, false),
		"upgrade --dry-run": upgradeAnswer(plugindist.Upgraded{Report: rep, FromVersion: "1.0.0", FromDigest: c.Identity.Digest}, true),
	} {
		var rows []string
		for _, p := range receipt.(view.KeyValue).Pairs {
			if p.Key == "refused" {
				rows = append(rows, p.Value)
			}
		}
		said := strings.Join(rows, "\n")
		if len(rows) != 2 || !strings.Contains(said, `demo.thing.wipe — it declares the restriction "two_person"`) ||
			!strings.Contains(said, "demo.burn — it declares a safety class") || !strings.Contains(said, "upgrade rta") {
			t.Errorf("%s says %q of what is refused", name, rows)
		}
	}
	rep.Refused = nil
	for _, p := range installView(rep, false).(view.KeyValue).Pairs {
		if p.Key == "refused" {
			t.Errorf("a plugin this rta reads whole has a refused row: %+v", p)
		}
	}
}

// A sweep is one page for every plugin it moved, and is as much the moment to learn
// that something stopped running as the receipt of one plugin is. A plugin that did
// not move has nothing new to say.
func TestTheSweepSaysWhatIsRefused(t *testing.T) {
	_, c := partly(t)
	up := plugindist.Upgraded{Report: plugindist.Report{Name: "demo", Version: "2.0.0", Digest: c.Identity.Digest,
		Declared: c.Declared, Refused: c.Refused}, FromVersion: "1.0.0", FromDigest: strings.Repeat("a", 64)}
	still := up
	still.UpToDate = true
	for name, tc := range map[string]struct {
		up     plugindist.Upgraded
		dryRun bool
		want   int
	}{
		"moved": {up, false, 2}, "would move": {up, true, 2}, "up to date": {still, false, 0},
	} {
		v, verr := upgradeAllView([]plugindist.UpgradeOutcome{{Upgraded: tc.up}}, nil, tc.dryRun)
		if verr != nil {
			t.Errorf("%s: the sweep failed: %v", name, verr)
		}
		warnings := view.WarningsOf(v)
		if len(warnings) != tc.want {
			t.Errorf("%s: the page says %+v", name, warnings)
			continue
		}
		if tc.want > 0 && !slices.ContainsFunc(warnings, func(w view.Error) bool {
			return w.Code == registry.CodeRefused && w.Message == wipeRefused && strings.Contains(w.Hint, "upgrade rta")
		}) {
			t.Errorf("%s: the page does not name what is refused: %+v", name, warnings)
		}
	}
}

// A field this rta does not know, on a declaration that restricts nothing by it,
// is no error and no warning: the plugin runs whole, and doctor says once that it
// says more than this rta reads. Where a capability is refused the row already
// sends the operator to a newer rta, and is not told twice.
func TestDoctorSaysOnceThatAPluginDeclaresMoreThanItReads(t *testing.T) {
	prev, prevUnread := loadedPlugins, declaresUnread
	t.Cleanup(func() { SetLoadedPlugins(prev); declaresUnread = prevUnread })
	row := func(c *pluginhost.Client, unread bool) string {
		SetLoadedPlugins([]*pluginhost.Client{c})
		declaresUnread = func(*pluginhost.Client) bool { return unread }
		var rows []string
		doctorLoadedPlugins(t.Context(), func(check, status, detail string) { rows = append(rows, check+" "+status+" "+detail) })
		if len(rows) != 1 {
			t.Fatalf("doctor has %d rows for one plugin: %q", len(rows), rows)
		}
		return rows[0]
	}
	const said = "declares something this rta does not read"

	_, c := partly(t)
	if got := row(c, true); strings.Contains(got, said) {
		t.Errorf("a plugin with a refused capability is told twice to upgrade: %s", got)
	}
	c.Refused = nil
	if got := row(c, true); !strings.HasPrefix(got, "plugin demo info ") || strings.Count(got, said) != 1 {
		t.Errorf("doctor says %s", got)
	}
	if got := row(c, false); !strings.HasPrefix(got, "plugin demo ok ") || strings.Contains(got, said) {
		t.Errorf("of a plugin read whole, doctor says %s", got)
	}
	// A note does not take the place of what the operator has to act on.
	c.Declared.Needs = []plugin.Need{plugin.NeedKubeconfig}
	if got := row(c, true); !strings.HasPrefix(got, "plugin demo warn ") || strings.Count(got, said) != 1 {
		t.Errorf("of a plugin with no access to what it asks for, doctor says %s", got)
	}
}

// errText is err as a person would read it, and nothing for none.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
