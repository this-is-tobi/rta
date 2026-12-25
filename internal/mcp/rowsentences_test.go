package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A row says why a call did not go through in the words of whoever stopped it: the guard,
// the gate, a profile, the store, kubectl, the plugin. Each may repeat a value of the call,
// one it was sent with, one the configuration gave it, or one that came with a profile, and
// each sentence is kept, and told to the agent, as the value beside it is.
func TestNoSentenceOfARowRepeatsThePasswordOfAValue(t *testing.T) {
	address := "https://ana:" + slashed + "@git.example/x"
	run := func(_ context.Context, req plugin.Request) (view.View, error) {
		switch said := "no answer from " + req.String("mirror"); req.String("way") {
		case "too large":
			return nil, view.Errorf("core.result.toolarge", "%s", said)
		case "hint":
			return nil, view.Errorf("app.failed", "no answer").WithHint(said)
		default:
			return nil, view.Errorf("app.failed", "%s", said)
		}
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "app", Summary: "app", Capabilities: []plugin.Capability{
		{ID: "app.status", Summary: "status", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{
			{Name: "mirror", Type: plugin.String, Config: "mirror"},
			{Name: "zone", Type: plugin.String, Config: "zone"},
			{Name: "way", Type: plugin.String},
			{Name: "kind", Type: plugin.String, Options: []string{"a", "b"}},
			{Name: "host", Type: plugin.String, Config: "host", Local: true, Endpoint: plugin.EndpointHost},
			{Name: "port", Type: plugin.Int, Config: "port", Local: true, Endpoint: plugin.EndpointPort},
			{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
		}},
		{ID: "app.drop", Summary: "drop", Safety: plugin.Destructive, Run: run, Scope: "record", Inputs: []plugin.Field{
			{Name: "record", Type: plugin.String, Config: "record"},
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("RTA_DATA_DIR", dir)
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	testenv.ProxyVariables(t, nil)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte("#!/bin/sh\necho 'no way to "+address+"' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, "config.yaml"), strings.ReplaceAll(`
plugins:
  app:
    record: ADDRESS
profiles:
  broken: {plugins: {app: {"ADDRESS": x}}}
  fenced: {plugins: {app: {only: {zone: ["ADDRESS"]}}}}
  locked: {plugins: {app: {secrets: {password: "kv:entry"}}}}
  far: {plugins: {app: {kube: homelab/databases/svc/app:5432}}}
  stated: {plugins: {app: {set: {mirror: "ADDRESS"}}}}
  plain: {plugins: {app: {set: {zone: a}}}}
`, "ADDRESS", address)); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	var grants []grant.Grant
	for name := range cfg.Profiles {
		grants = append(grants, grant.Grant{Target: "app", Profile: name, ProfilePin: profile.ConnStampFor(cfg, name, "app"),
			Issued: time.Now(), Expires: time.Now().Add(time.Hour)})
	}
	if verr := grant.Save(grants); verr != nil {
		t.Fatal(verr)
	}
	resolver, _ := pluginconf.Resolve(cfg, reg)
	s := connectWith(t, reg, Options{
		Origin: reg.Origin, Config: resolver.For, Profiles: cfg, Reload: (&config.Loader{}).Load,
		Secrets: func(string) (string, *view.Error) { return "", view.Errorf("kv.notfound", "no entry at %s", address) },
	})
	// A call to app names one of its connections, so one that is about none of them has plain.
	for name, tc := range map[string]struct {
		tool, code, says string
		args             map[string]any
	}{
		"the guard, of what was sent":         {"app_status", "core.input.option", "", map[string]any{"kind": address}},
		"the gate, of the configuration's":    {"app_drop", "core.grant.required", "", map[string]any{}},
		"the plugin, of a profile's":          {"app_status", "app.failed", "no answer from", map[string]any{"profile": "stated"}},
		"the plugin, in its hint":             {"app_status", "app.failed", "", map[string]any{"mirror": address, "way": "hint", "profile": "plain"}},
		"why an answer was not handed over":   {"app_status", "core.result.toolarge", "no answer from", map[string]any{"mirror": address, "way": "too large", "profile": "plain"}},
		"a profile that cannot be used":       {"app_status", "core.profile.unusable", "which nothing reads", map[string]any{"mirror": address, "profile": "broken"}},
		"the fence of a profile":              {"app_status", "core.profile.fenced", "is outside what profile", map[string]any{"mirror": address, "zone": "b", "profile": "fenced"}},
		"a credential that was not read":      {"app_status", "core.profile.secret.unavailable", "no entry at", map[string]any{"mirror": address, "profile": "locked"}},
		"a forward that kubectl did not make": {"app_status", "core.profile.tunnel.unavailable", "no way to", map[string]any{"mirror": address, "profile": "far"}},
	} {
		t.Run(name, func(t *testing.T) {
			res := callTool(t, s, tc.tool, tc.args)
			if told := contentText(t, res); !res.IsError || strings.Contains(told, slashed) {
				t.Errorf("the agent is told %s", told)
			}
			rows, err := agentlog.Read(1)
			if err != nil || len(rows) != 1 {
				t.Fatalf("read %d rows: %v", len(rows), err)
			}
			row, err := json.Marshal(rows[0])
			if err != nil {
				t.Fatal(err)
			}
			if rows[0].Code != tc.code || !strings.Contains(rows[0].Reason+rows[0].Note, tc.says) {
				t.Fatalf("the row is of something else, so this test holds nothing: %s", row)
			}
			if strings.Contains(string(row), slashed) {
				t.Errorf("the row keeps the password: %s", row)
			}
		})
	}
}

// The values of a list are each masked in a sentence, and one that another holds is masked
// after it: the other way round, what was left of the longer one was no value of the call.
func TestASentenceIsMaskedOfEachValueOfAListAndOfTheLongestFirst(t *testing.T) {
	short := "https://ana:" + slashed + "@a.example"
	long := short + "/x,https://bob:" + slashed + "@b.example/y"
	c := plugin.Capability{ID: "web.get", Inputs: []plugin.Field{{Name: "one", Type: plugin.String}, {Name: "urls", Type: plugin.StringSlice}}}
	for name, held := range map[string]map[string]any{
		"as a request holds a list": {"one": short, "urls": []string{"https://c.example", long}},
		"as it arrives":             {"one": short, "urls": []any{"https://c.example", long, 5}},
		"the other way round":       {"one": long, "urls": []string{short}},
	} {
		var rec row
		rec.sent(c, held)
		want := "neither https://***@a.example/x,https://***@b.example/y nor https://***@a.example answered"
		if got := rec.withoutSent("neither " + long + " nor " + short + " answered"); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
