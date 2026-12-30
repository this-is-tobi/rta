package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const agreedLogin = "logins:\n  github@aaaaaaaaaaaa: [github.com]\n"

func inventedToken() string { return "gho_" + strings.Repeat("Fake0x", 6) }

// signedInModel is a shell over an installed github plugin and the login agreed for it,
// with gh and glab replaced by a program that does what body says. The read answers what
// it was called with, and starts says whether either program was started.
func signedInModel(t *testing.T, body string) (m Model, c plugin.Capability, lr *liveRecorder, starts func() int) {
	t.Helper()
	noHistory(t)
	name := plugin.LocalEnvVar("github.repo", "token")
	t.Setenv(name, "")
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
	stub := `echo start >> "$dir/starts"; ` + body
	dir := testenv.ProgramsFirst(t, map[string]string{"gh": stub, "glab": stub})
	data := t.TempDir()
	t.Setenv("RTA_DATA_DIR", data)
	t.Setenv("RTA_CONFIG", filepath.Join(data, "config.yaml"))
	stateConfig(t, agreedLogin)

	lr = &liveRecorder{}
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "github", Summary: "github", Capabilities: []plugin.Capability{{
		ID: "github.repo", Summary: "one repository", Safety: plugin.Read,
		Inputs: []plugin.Field{
			{Name: "repo", Type: plugin.String, Live: true, Suggest: lr.suggest("octo/one")},
			{Name: "url", Type: plugin.String, Default: "https://api.github.com", Config: "url", Local: true, Endpoint: plugin.EndpointURL},
			{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true},
		},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			if req.String("token") == inventedToken() {
				return view.Text{Body: "signed in"}, nil
			}
			return view.Text{Body: "signed out"}, nil
		},
	}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-github", Digest: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	resolver, problems := pluginconf.Resolve(cfg, reg)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	m = New(reg, config.Dashboard{}, resolver)
	m.width, m.height = 100, 40
	return m, capNamed(t, m, "github.repo"), lr, func() int {
		text, err := os.ReadFile(filepath.Join(dir, "starts"))
		if err != nil {
			return 0
		}
		return strings.Count(string(text), "\n")
	}
}

func stateConfig(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(os.Getenv("RTA_CONFIG"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

type callSaid struct {
	body string
	err  *view.Error
}

// saidBy is what each way the TUI has of making a call answered: the pane, its preview
// and a tile.
func saidBy(m Model, c plugin.Capability, values map[string]any) map[string]callSaid {
	said := func(v view.View, err *view.Error) callSaid {
		text, _ := v.(view.Text)
		return callSaid{text.Body, err}
	}
	ran := func(dryRun bool) any {
		return runCmd(context.Background(), 1, c, values, false, m.configFor(c), "", nil, config.Connection{}, dryRun)()
	}
	run, preview := ran(false).(resultMsg), ran(true).(previewMsg)
	drawn := tileCmd(tile{cap: c, values: values}, m.configFor(c), "", nil, config.Connection{})().(tileMsg)
	return map[string]callSaid{
		"a run": said(run.view, run.err), "a preview": said(preview.view, preview.err), "a tile": said(drawn.v, drawn.err),
	}
}

func TestEveryCallTheTUIMakesActsWithTheAgreedLogin(t *testing.T) {
	m, c, _, starts := signedInModel(t, "printf '"+inventedToken()+"\\n'")
	for by, said := range saidBy(m, c, nil) {
		if said.err != nil || said.body != "signed in" {
			t.Errorf("%s: %q, %v", by, said.body, said.err)
		}
	}
	if n := starts(); n != 3 {
		t.Errorf("three calls started a program %d times", n)
	}
	for by, said := range saidBy(m, c, map[string]any{"url": "https://git.example.com"}) {
		if said.err != nil || said.body != "signed out" {
			t.Errorf("%s to another server: %q, %v", by, said.body, said.err)
		}
	}
	// Taken back in another terminal, it is taken back here.
	stateConfig(t, "output: json\n")
	for by, said := range saidBy(m, c, nil) {
		if said.err != nil || said.body != "signed out" {
			t.Errorf("%s after the login was taken back: %q, %v", by, said.body, said.err)
		}
	}
	if n := starts(); n != 3 {
		t.Errorf("a call that acts with no login started a program: %d", n)
	}
}

func TestNoCallOfTheTUIIsMadeSignedOutInPlaceOfALogin(t *testing.T) {
	m, c, _, _ := signedInModel(t, "echo no oauth token found for "+inventedToken()+" >&2; exit 1")
	for by, said := range saidBy(m, c, nil) {
		if said.err == nil || said.err.Code != "core.login.signedout" || said.body != "" {
			t.Errorf("%s: %q, %v", by, said.body, said.err)
			continue
		}
		if strings.Contains(said.err.Message+said.err.Hint, inventedToken()) {
			t.Errorf("%s: the refusal holds the token", by)
		}
	}
}

func openForm(t *testing.T, m Model, c plugin.Capability) Model {
	t.Helper()
	model, _ := m.startForm(c, nil)
	nm := model.(Model)
	nm.form.form = startedForm(nm.form)
	return pastThePicker(t, nm)
}

// A form says whose login the call acts with and on which server, and asks for it only
// when a call is made: a tab on a box the service completes, and the run.
func TestAFormNamesTheLoginAndATabActsWithIt(t *testing.T) {
	m, c, lr, starts := signedInModel(t, "printf '"+inventedToken()+"\\n'")
	m = openForm(t, m, c)
	screen := strings.Join(formLines(m), "\n")
	if !strings.Contains(screen, "from gh's login for github.com") {
		t.Errorf("the form does not say whose login the call acts with:\n%s", screen)
	}
	if n := starts(); n != 0 {
		t.Errorf("drawing the form started a program %d times", n)
	}
	m = fetchFromCluster(t, m)
	if got := lr.last(t).String("token"); got != inventedToken() {
		t.Errorf("the listing carried %q", got)
	}
	if n := starts(); n != 1 {
		t.Errorf("one tab started a program %d times", n)
	}
	if strings.Contains(strings.Join(formLines(m), "\n"), inventedToken()) {
		t.Error("the form shows the token")
	}
}

func TestATabWithoutTheAgreedLoginAsksTheServiceNothing(t *testing.T) {
	m, c, lr, _ := signedInModel(t, "exit 1")
	m = openForm(t, m, c)
	next, cmd := m.Update(tabKey)
	if cmd == nil {
		t.Fatal("the tab asked nothing")
	}
	next, _ = next.(Model).Update(cmd())
	if lr.calls() != 0 {
		t.Error("the listing was asked for signed out")
	}
	if got := next.(Model).flashBad; !strings.Contains(got, "gh") {
		t.Errorf("the refusal is not said: %q", got)
	}
}

// A connection that names a login acts with it for each call, and the environment's
// values, which the TUI keeps while it stands, never hold the token.
func TestAConnectionThatNamesALoginAsksForItAtEachCall(t *testing.T) {
	m, c, _, starts := signedInModel(t, "printf '"+inventedToken()+"\\n'")
	conn := config.Connection{Secrets: map[string]string{"token": "login:gh"}}
	filled := map[string]any{"url": "https://api.github.com"}
	run := func(name string) resultMsg {
		return runCmd(context.Background(), 1, c, nil, false, m.configFor(c), name, filled, conn, false)().(resultMsg)
	}
	for i, name := range []string{"work", profile.AdHocName} {
		res := run(name)
		if text, _ := res.view.(view.Text); res.err != nil || text.Body != "signed in" || starts() != i+1 {
			t.Errorf("%s: %q, %v, %d starts", name, text.Body, res.err, starts())
		}
	}
	drawn := tileCmd(tile{cap: c}, m.configFor(c), "work", filled, conn)().(tileMsg)
	if text, _ := drawn.v.(view.Text); drawn.err != nil || text.Body != "signed in" {
		t.Errorf("a tile: %q, %v", text.Body, drawn.err)
	}
	if len(filled) != 1 {
		t.Errorf("the environment's values hold %d inputs", len(filled))
	}
}

// The form of a connection held for the session offers the login beside the other
// sources, for the credential it is for.
func TestTheAdHocFormOffersTheLogin(t *testing.T) {
	m, c, _, starts := signedInModel(t, "printf '"+inventedToken()+"\\n'")
	m = pickAdHoc(t, openFormOn(t, m, c))
	box := adHocSecretPrefix + "token"
	if got := m.form.candidates(fieldNamed(t, m, box)); !slices.Contains(got, "login:gh") {
		t.Errorf("the box offers %q", got)
	}
	*m.form.bindings[box] = "login:gh"
	next, _ := m.saveAdHocForm()
	if held := next.(Model).adHoc["github"]; held.Secrets["token"] != "login:gh" {
		t.Errorf("held %+v, %q", held, next.(Model).flash+next.(Model).flashBad)
	}
	if n := starts(); n != 0 {
		t.Errorf("a form started gh %d times", n)
	}
}

func fieldNamed(t *testing.T, m Model, name string) plugin.Field {
	t.Helper()
	for _, f := range m.current.Inputs {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no box %s", name)
	return plugin.Field{}
}
