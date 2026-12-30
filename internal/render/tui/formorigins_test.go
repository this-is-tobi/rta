package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A box a form fills by itself says who filled it. A host box reading db.internal is
// a different thing when an environment put it there and when a person did, and the
// person about to press enter cannot tell the two from the value.

// statedConfigOf is a PluginConfig that states one section, whichever plugin asks.
type statedConfigOf map[string]any

func (s statedConfigOf) For(string) map[string]any                       { return s }
func (s statedConfigOf) Section(string) string                           { return "" }
func (s statedConfigOf) Withheld(string) (p pluginconf.Problem, no bool) { return p, false }
func (s statedConfigOf) Displaced(string) bool                           { return false }
func (s statedConfigOf) Origin(string) (o registry.Origin, known bool)   { return o, false }

func originsPlugin() plugin.Plugin {
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	return plugin.Plugin{
		Name: "org", Summary: "a service",
		Capabilities: []plugin.Capability{{
			ID: "org.read", Summary: "read", Safety: plugin.Read, Run: run,
			Inputs: []plugin.Field{
				{Name: "sql", Type: plugin.String, Required: true, Help: "the statement"},
				{Name: "limit", Type: plugin.Int, Default: 50, Help: "how many"},
				{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Endpoint: plugin.EndpointHost},
				{Name: "port", Type: plugin.Int, Default: 5432, Config: "port", Local: true, Endpoint: plugin.EndpointPort},
				{Name: "database", Type: plugin.String, Config: "database", Local: true},
				{Name: "mode", Type: plugin.String, Options: []string{"disable", "require"}, Default: "disable",
					Config: "mode", Local: true, Endpoint: plugin.EndpointTLS},
				{Name: "replica", Type: plugin.Bool, Config: "replica", Local: true},
				{Name: "trace", Type: plugin.Bool, Config: "trace", Local: true},
				{Name: "kinds", Type: plugin.StringSlice, Options: []string{"table", "view"}, Config: "kinds", Local: true},
				{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
			},
		}},
	}
}

// originsModel is a shell over the base configuration and an environment, staging,
// that states a host, a switch, and where its password is.
func originsModel(t *testing.T, conn config.Connection) Model {
	t.Helper()
	m := adHocModelWith(t, config.Config{Profiles: map[string]config.Profile{
		"staging": {Plugins: map[string]config.Connection{"org": conn}},
	}}, originsPlugin())
	m.pluginCfg = statedConfigOf{"database": "app", "kinds": []any{"view"}}
	return m
}

// saysOf is a box's row from its answer on.
func saysOf(t *testing.T, m Model, name string) string {
	t.Helper()
	rows := formLines(m)
	if got := answerIn(rows, name); got != "" {
		return got
	}
	t.Fatalf("%s is not on the screen:\n%s", name, strings.Join(rows, "\n"))
	return ""
}

func TestABoxTheFormFilledSaysWhoFilledIt(t *testing.T) {
	password := strings.Repeat("x", 7)
	t.Setenv(plugin.LocalEnvVar("org.read", "password"), password)
	staging := config.Connection{Set: map[string]any{"host": "db.staging", "replica": true}}

	for name, tc := range map[string]struct {
		on   string
		want map[string]string
	}{
		"on the base configuration": {want: map[string]string{
			"limit":    "> 50 (default)",
			"host":     "> localhost (default)",
			"database": "> app (from the config)",
			"mode":     "▾ disable (default)",
			// Off because nobody said on is not a value anybody gave.
			"replica":  "▾ no",
			"kinds":    "▾ view (from the config)",
			"password": "> ******* (from $" + plugin.LocalEnvVar("org.read", "password") + ")",
		}},
		"on an environment": {on: "staging", want: map[string]string{
			"limit":    "> 50 (default)",
			"host":     "> db.staging (from staging)",
			"port":     "> 5432 (default)",
			"database": "> app (from the config)",
			"replica":  "▾ yes (from staging)",
			"trace":    "▾ no",
			"password": "> (secret)",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := originsModel(t, staging)
			if tc.on != "" {
				switchOn(t, &m, tc.on)
			}
			m = openedOn(t, m, "org.read")
			m.form.focusField("sql")
			for box, want := range tc.want {
				if got := saysOf(t, m, box); got != want {
					t.Errorf("%s reads %q, want %q", box, got, want)
				}
			}
			// And with the cursor in it, whatever kind of box it is.
			for _, f := range m.form.fields {
				want, asked := tc.want[f.Name]
				if !asked {
					continue
				}
				if !m.form.focusField(f.Name) {
					t.Fatalf("the cursor does not reach %s", f.Name)
				}
				if got := saysOf(t, m, f.Name); got != want {
					t.Errorf("with the cursor in it %s reads %q, want %q", f.Name, got, want)
				}
			}
			if frame := plain(m.formView()); strings.Contains(frame, password) {
				t.Errorf("the password is on the screen:\n%s", frame)
			}
		})
	}
}

// What a person typed is theirs: the words about who filled the box go with the
// value they were about, and come back with it.
func TestAnAnswerSomebodyGaveIsNotCreditedToAnotherLayer(t *testing.T) {
	m := originsModel(t, config.Connection{Set: map[string]any{"port": 6432}})
	switchOn(t, &m, "staging")
	m = openedOn(t, m, "org.read")
	m.form.focusField("port")
	for _, step := range []struct {
		key  string
		want string
	}{
		{"", "> 6432 (from staging)"},
		{"backspace", "> 643"},
		{"2", "> 6432 (from staging)"},
		{"backspace", "> 643"}, {"backspace", "> 64"}, {"backspace", "> 6"},
		{"backspace", "> (6432 from staging)"},
	} {
		if step.key != "" {
			m = pump(t, m, pressFor(step.key))
		}
		if got := saysOf(t, m, "port"); got != step.want {
			t.Fatalf("after %q port reads %q, want %q", step.key, got, step.want)
		}
	}

	// One given to the run `e` came back from is theirs as well.
	again := originsModel(t, config.Connection{Set: map[string]any{"port": 6432}})
	switchOn(t, &again, "staging")
	again = openedWith(t, again, "org.read", map[string]any{"sql": "select 1", "port": 6432, "limit": 50})
	again.form.focusField("sql")
	for box, want := range map[string]string{"port": "> 6432", "limit": "> 50"} {
		if got := saysOf(t, again, box); got != want {
			t.Errorf("given by hand, %s reads %q, want %q", box, got, want)
		}
	}
}

// The words keep their place on the row of a value too long for it: which server
// this is and who chose it are both on the screen, the value cut and not the words.
func TestALongAnswerIsCutBeforeWhoFilledIt(t *testing.T) {
	m := originsModel(t, config.Connection{Set: map[string]any{
		"host": "postgres-primary.databases.svc.cluster.local.staging.example.com"}})
	switchOn(t, &m, "staging")
	m.width = 60
	m = openedOn(t, m, "org.read")
	m.form.focusField("sql")
	got := saysOf(t, m, "host")
	if !strings.HasSuffix(got, "… (from staging)") && !strings.HasSuffix(got, ".com (from staging)") {
		t.Errorf("host reads %q, want its two ends and then who filled it", got)
	}
	if !strings.Contains(got, "…") || !strings.HasPrefix(got, "> postgres-") {
		t.Errorf("host reads %q, want the value cut in its middle", got)
	}

	// Where it is being typed in nothing of it is cut, and the words go under it.
	m.form.focusField("host")
	if got := saysOf(t, m, "host"); strings.Contains(got, "(") {
		t.Errorf("with the cursor in it host reads %q, over what is typed there", got)
	}
	if rows := formLines(m); !strings.HasSuffix(strings.TrimSpace(rows[rowOf(rows, func(r string) bool {
		return boxTitle(r) == "host"
	})+1]), "from staging") {
		t.Errorf("nothing under the box says who filled it:\n%s", strings.Join(rows, "\n"))
	}
}

// What a run will use is what is credited: a reference the environment maps, or a
// forward, answers a box over the default it is showing.
func TestABoxAnsweredAtTheRunIsNotCreditedToWhatItShows(t *testing.T) {
	m := originsModel(t, config.Connection{Secrets: map[string]string{"host": "kv:pg-host", "password": "kv:pg-password"}})
	switchOn(t, &m, "staging")
	m = openedOn(t, m, "org.read")
	m.form.focusField("sql")
	for box, want := range map[string]string{
		"host":     "> localhost (staging maps it to kv:pg-host",
		"password": "> (staging maps it to kv:pg-password",
		"port":     "> 5432 (default)",
	} {
		if got := saysOf(t, m, box); !strings.HasPrefix(got, want) {
			t.Errorf("%s reads %q, want %q", box, got, want)
		}
	}

	m = originsModel(t, config.Connection{Kube: "homelab/databases/svc/postgres:5433"})
	switchOn(t, &m, "staging")
	m = openedOn(t, m, "org.read")
	m.form.focusField("sql")
	for box, want := range map[string]string{
		"host": "> kube:homelab/databases/svc/postgres (from staging)",
		"port": "> 5433 (from staging)",
		"mode": "▾ disable (the forward sets it)",
	} {
		if got := saysOf(t, m, box); got != want {
			t.Errorf("through a forward %s reads %q, want %q", box, got, want)
		}
	}
}

// The connection a person states for the session is a layer with a name of its own,
// and the checkout is one with no name to give.
func TestEveryLayerHasWords(t *testing.T) {
	for want, s := range map[string]plugin.Source{
		"default":                    {Layer: plugin.LayerDefault},
		"from the config":            {Layer: plugin.LayerConfig},
		"from the git remote":        {Layer: plugin.LayerCheckout},
		"from $RTA_ORG_HOST":         {Layer: plugin.LayerEnvironment, Name: "RTA_ORG_HOST"},
		"from staging":               {Layer: plugin.LayerProfile, Name: "staging"},
		"from gh's login":            {Layer: plugin.LayerLogin, Name: "gh"},
		"from the ad hoc connection": {Layer: plugin.LayerProfile, Name: "ad hoc"},
		"":                           {Layer: plugin.LayerCaller},
	} {
		if got := originWords(s); got != want {
			t.Errorf("%v is said as %q, want %q", s, got, want)
		}
	}
}

// An editor of a file shows the plugin's own default in a box the file says nothing
// of, and says that it is one: the box beside it, which the file does state, looks
// the same otherwise.
func TestAnEditorSaysWhichOfItsBoxesTheFileDoesNotState(t *testing.T) {
	m := originsModel(t, config.Connection{Set: map[string]any{"host": "db.staging"}})
	m.profileOpen = "staging"
	model, _ := m.startConnForm("org")
	nm := model.(Model)
	nm.form.form = startedForm(nm.form)
	nm.fitForm()
	for box, want := range map[string]string{"host": "> db.staging", "port": "> 5432 (default)", "database": ">"} {
		if got := saysOf(t, nm, box); got != want {
			t.Errorf("%s reads %q, want %q", box, got, want)
		}
	}
}

// The connection editor says `default` of what the plugin declares and of nothing the
// person typed, when a refused save brings the form back too.
func TestAPortTypedBeforeARefusedSaveIsNotCreditedToTheDefault(t *testing.T) {
	m := endpointEditorModel(t, config.Connection{Set: map[string]any{"schema": "public"}})
	model, _ := m.startConnForm("db")
	nm := model.(Model)
	nm.width, nm.height = 100, 40
	nm.fitForm()
	if got := saysOf(t, nm, "port"); got != "> 5432 (default)" {
		t.Fatalf("premise: the editor opens on the port %q", got)
	}
	*nm.form.bindings[profileSetPrefix+"port"] = "6432"
	*nm.form.bindings[profileKubeField] = "nonsense"
	model, _ = nm.saveConnForm()
	nm = model.(Model)
	if got := saysOf(t, nm, "port"); got != "> 6432" {
		t.Errorf("the port typed came back as %q", got)
	}
	if got := saysOf(t, nm, "host"); got != "> localhost (default)" {
		t.Errorf("the host nobody typed came back as %q", got)
	}
}

// A name out of a file is in those words, and they are on the box's row.
func TestWhoFilledABoxIsSaidOnItsRow(t *testing.T) {
	m := seededForm(t, map[string]any{"first": "a", "last": "b"},
		plugin.Field{Name: "first", Type: plugin.String}, plugin.Field{Name: "last", Type: plugin.String})
	m.form.origins = map[string]string{"first": "from one\nand two", "last": "from one\nand two"}
	rowsAreRows(t, "a credit of two lines", m)
	if got := saysOf(t, m, "last"); got != "> b (from one and two)" {
		t.Errorf("the row says %q", got)
	}
}
