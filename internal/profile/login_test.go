package profile

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func inventedLogin() string { return "gho_" + strings.Repeat("Fake0x", 6) }

// forges is github, gitlab and a plugin rta knows no login for, each reached at an
// address and with a credential.
func forges(t *testing.T) (*registry.Registry, map[string]plugin.Capability) {
	t.Helper()
	reg, caps := registry.New(), map[string]plugin.Capability{}
	for ns, api := range map[string]string{
		"github": "https://api.github.com", "gitlab": "https://gitlab.com/api/v4", "other": "https://api.other.example",
	} {
		c := plugin.Capability{ID: ns + ".overview", Summary: "what is there", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
			Inputs: []plugin.Field{
				{Name: "url", Type: plugin.String, Default: api, Config: "url", Local: true, Endpoint: plugin.EndpointURL},
				{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true},
				{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
			}}
		if err := reg.Register(plugin.Plugin{Name: ns, Summary: ns, Capabilities: []plugin.Capability{c}}); err != nil {
			t.Fatal(err)
		}
		caps[ns] = c
	}
	return reg, caps
}

// loggedIn replaces gh and glab by a program that does what body says, and answers the
// arguments of each start of either.
func loggedIn(t *testing.T, body string) (starts func() []string) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	bodies := map[string]string{}
	for _, name := range []string{"gh", "glab"} {
		bodies[name] = `printf '%s\n' "` + name + ` $*" >> "$dir/starts"` + "\n" + body
	}
	dir := testenv.ProgramsFirst(t, bodies)
	return func() []string {
		text, err := os.ReadFile(filepath.Join(dir, "starts"))
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	}
}

func acting(as string, set map[string]any) config.Connection {
	return config.Connection{Set: set, Secrets: map[string]string{"token": as}}
}

// What can never be read is said on the page and refused by the run, in one sentence.
func TestALoginAProfileCouldNeverActWithIsRefusedOnThePageAndAtTheRun(t *testing.T) {
	reg, caps := forges(t)
	kube := acting("login:gh", nil)
	kube.Kube = "prod/web/svc/api:443"
	ssh := acting("login:gh", nil)
	ssh.SSH = "bastion/api.internal:443"
	for name, tc := range map[string]struct {
		ns   string
		conn config.Connection
		says string
	}{
		"another program's":    {"github", acting("login:glab", nil), "is gh's"},
		"a plugin with none":   {"other", acting("login:gh", nil), "not a plugin rta knows a login for"},
		"another input":        {"github", config.Connection{Secrets: map[string]string{"password": "login:gh"}}, "a value for `token`"},
		"beside kube:":         {"github", kube, "the forward `kube:` opens hides"},
		"beside ssh:":          {"github", ssh, "the forward `ssh:` opens hides"},
		"an address over http": {"github", acting("login:gh", map[string]any{"url": "http://git.example.com"}), "`set: url` is not the address"},
		"an address with a user": {"github", acting("login:gh", map[string]any{"url": "https://git.example.com@evil.example.com"}),
			"`set: url` is not the address"},
		"an IP address": {"gitlab", acting("login:glab", map[string]any{"url": "https://192.0.2.7/api/v4"}), "`set: url` is not the address"},
	} {
		t.Run(name, func(t *testing.T) {
			problems := CheckConnection("work", tc.ns, tc.conn, reg)
			if len(problems) == 0 || !strings.Contains(problems[0].Reason, tc.says) || problems[0].Hint == "" {
				t.Fatalf("the page: %+v", problems)
			}
			cfg := load(t, "output: json\n")
			cfg.Profiles = map[string]config.Profile{"work": cfg.Stamp(config.Profile{Plugins: map[string]config.Connection{tc.ns: tc.conn}})}
			if _, verr := Lookup(cfg, caps[tc.ns], "work", reg); verr == nil || !strings.Contains(verr.Message, tc.says) {
				t.Errorf("the run: %v", verr)
			}
		})
	}
	for name, conn := range map[string]config.Connection{
		"the plugin's own address": acting("login:gh", nil),
		"a server of its own":      acting("login:gh", map[string]any{"url": "https://git.example.com/api/v3"}),
	} {
		if problems := CheckConnection("work", "github", conn, reg); len(problems) != 0 {
			t.Errorf("%s: %+v", name, problems)
		}
	}
}

func TestAProfileActsWithTheLoginForItsOwnServer(t *testing.T) {
	_, caps := forges(t)
	starts := loggedIn(t, "printf '"+inventedLogin()+"\\n'")
	conn := acting("login:gh", map[string]any{"url": "https://git.example.com/api/v3"})
	c := caps["github"]

	// Fill leaves it out: what it answers is kept for as long as the environment stands.
	filled, verr := Fill(context.Background(), "work", conn, c, nil, nothing, nil)
	if _, held := filled["token"]; verr != nil || held || starts() != nil {
		t.Fatalf("Fill answered %v, %v and started %q", filled, verr, starts())
	}
	before := maps.Clone(filled)
	in, verr := WithLogin(context.Background(), "work", conn, c, plugin.Inputs{Profile: filled, ProfileName: "work"})
	if verr != nil || plugin.Resolve(c, in)["token"] != inventedLogin() {
		t.Fatalf("%v, %v", plugin.Resolve(c, in), verr)
	}
	if !maps.Equal(before, filled) {
		t.Errorf("the environment's own values hold the token now: %v", filled)
	}
	if got := starts(); len(got) != 1 || !strings.HasSuffix(got[0], "--hostname git.example.com") {
		t.Errorf("started %q", got)
	}
}

func nothing(string) (string, bool) { return "", false }

func TestAProfilesLoginIsNotAskedForWhereItIsNotNeeded(t *testing.T) {
	_, caps := forges(t)
	starts := loggedIn(t, "printf '"+inventedLogin()+"\\n'")
	for name, tc := range map[string]struct {
		conn config.Connection
		in   plugin.Inputs
	}{
		"a token typed":     {acting("login:gh", nil), plugin.Inputs{Caller: map[string]any{"token": "typed"}}},
		"typed empty":       {acting("login:gh", nil), plugin.Inputs{Caller: map[string]any{"token": ""}}},
		"one the shell has": {acting("login:gh", nil), plugin.Inputs{Profile: map[string]any{"token": "exported"}}},
		"another reference": {acting("kv:work-token", nil), plugin.Inputs{}},
		"no reference":      {config.Connection{}, plugin.Inputs{}},
	} {
		tc.in.ProfileName = "work"
		want := plugin.Resolve(caps["github"], tc.in)["token"]
		in, verr := WithLogin(context.Background(), "work", tc.conn, caps["github"], tc.in)
		if got := plugin.Resolve(caps["github"], in)["token"]; verr != nil || got != want {
			t.Errorf("%s: %v, %v", name, got, verr)
		}
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

// The profile says whose login on its own server. A program can hold a token for no
// server in particular, which it answers for any, so what is typed does not choose.
func TestAnAddressTypedOverAProfilesDoesNotGetItsLogin(t *testing.T) {
	_, caps := forges(t)
	starts := loggedIn(t, "printf '"+inventedLogin()+"\\n'")
	c := caps["github"]
	conn := acting("login:gh", nil)
	for _, address := range []string{"https://git.example.com", "http://api.github.com", "https://api.github.com:8443", ""} {
		in := plugin.Inputs{ProfileName: "work", Caller: map[string]any{"url": address}}
		_, verr := WithLogin(context.Background(), "work", conn, c, in)
		if verr == nil || verr.Code != "core.profile.login.elsewhere" {
			t.Errorf("%q: %v", address, verr)
		}
	}
	if _, verr := WithLogin(context.Background(), "work", conn, c,
		plugin.Inputs{ProfileName: "work", Config: map[string]any{"url": "https://192.0.2.7"}}); verr == nil ||
		verr.Code != "core.profile.login.address" {
		t.Errorf("a configured address no login can be for: %v", verr)
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}

	// The same address typed as the profile states it, and one typed with the login beside
	// it, on one line.
	for name, address := range map[string]string{"work": "https://api.github.com/", AdHocName: "https://git.example.com/api/v3"} {
		in, verr := WithLogin(context.Background(), name, conn, c,
			plugin.Inputs{ProfileName: name, Caller: map[string]any{"url": address}})
		if verr != nil || plugin.Resolve(c, in)["token"] != inventedLogin() {
			t.Errorf("%s to %s: %v", name, address, verr)
		}
	}
	if s := starts(); len(s) != 2 {
		t.Errorf("started %q", s)
	}
}

func TestAProfilesLoginThatCannotBeHadIsSaidWithoutWhatWasPrinted(t *testing.T) {
	_, caps := forges(t)
	loggedIn(t, "echo no oauth token found "+inventedLogin()+" >&2; exit 1")
	in, verr := WithLogin(context.Background(), "work", acting("login:gh", nil), caps["github"], plugin.Inputs{ProfileName: "work"})
	if verr == nil || verr.Code != "core.profile.secret.failed" || !strings.Contains(verr.Message, `profile "work" acts with gh's login`) ||
		!strings.Contains(verr.Hint, "gh auth login") {
		t.Errorf("%+v", verr)
	}
	if strings.Contains(verr.Message+verr.Hint, inventedLogin()) || in.Profile["token"] != nil {
		t.Errorf("%+v holds the token, or the call does: %v", verr, in.Profile)
	}
}

// A token pasted after `login:` is no program's name, so it names no source and is
// masked wherever the reference is shown.
func TestWhatIsPastedAfterLoginIsNotShown(t *testing.T) {
	reg, _ := forges(t)
	for _, pasted := range []string{inventedLogin(), "gh " + inventedLogin(), ""} {
		if got := ShownRef(config.SecretRef{Input: "token", Scheme: "login", Ref: pasted}); got != textclean.Masked {
			t.Errorf("shown as %q", got)
		}
		for _, p := range CheckConnection("work", "github", acting("login:"+pasted, nil), reg) {
			if strings.Contains(p.Reason+p.Hint, inventedLogin()) {
				t.Errorf("the page repeats it: %+v", p)
			}
		}
	}
	if got := ShownRef(config.SecretRef{Input: "token", Scheme: "login", Ref: "gh"}); got != "login:gh" {
		t.Errorf("a program's login is shown as %q", got)
	}
}

func TestALoginOnACommandLineIsHeldToTheSameRules(t *testing.T) {
	reg, caps := forges(t)
	if verr := AdHoc(caps["github"], acting("login:gh", nil), reg); verr != nil {
		t.Errorf("%v", verr)
	}
	through := acting("login:gh", nil)
	through.Kube = "prod/web/svc/api:443"
	for says, conn := range map[string]config.Connection{
		"`--secret token` names glab's login": acting("login:glab", nil),
		"the forward `--kube` opens hides":    through,
	} {
		verr := AdHoc(caps["github"], conn, reg)
		if verr == nil || !strings.Contains(verr.Message, says) || strings.Contains(verr.Message+verr.Hint, "secrets:") {
			t.Errorf("want %q in the command line's words, got %+v", says, verr)
		}
	}
}

// A profile that has the certificate checked for another name says so of its own server,
// and its login is for the one in the address.
func TestAProfilesLoginIsNotForAServerCheckedForAnotherName(t *testing.T) {
	_, caps := forges(t)
	starts := loggedIn(t, "printf '"+inventedLogin()+"\n'")
	c := caps["github"]
	c.Inputs = append(slices.Clone(c.Inputs), plugin.Field{Name: "tls-server-name", Type: plugin.String, Default: "", Config: "tls-server-name", Local: true})
	checkedFor := func(name string) (config.Connection, plugin.Inputs) {
		set := map[string]any{"url": "https://git.example.com/api/v3", "tls-server-name": name}
		return acting("login:gh", set), plugin.Inputs{ProfileName: "work", Profile: set}
	}
	conn, in := checkedFor("git.example.net")
	in, verr := WithLogin(context.Background(), "work", conn, c, in)
	if verr == nil || verr.Code != "core.profile.login.servername" || !strings.Contains(verr.Message, "git.example.net") || in.Profile["token"] != nil {
		t.Errorf("%+v, token %v", verr, in.Profile["token"] != nil)
	}
	if got := starts(); got != nil {
		t.Errorf("started %q", got)
	}
	conn, in = checkedFor("git.example.com")
	if in, verr = WithLogin(context.Background(), "work", conn, c, in); verr != nil || plugin.Resolve(c, in)["token"] != inventedLogin() {
		t.Errorf("the name of the address itself: %+v", verr)
	}
}
