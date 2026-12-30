package ownlogin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

type pins map[string]registry.Origin

func (p pins) Origin(ns string) (registry.Origin, bool) { o, known := p[ns]; return o, known }

var installed = pins{
	"github": {Path: "/bin/rta-plugin-github", Digest: strings.Repeat("a", 64)},
	"gitlab": {Path: "/bin/rta-plugin-gitlab", Digest: strings.Repeat("a", 64)},
}

// token is one no program ever issued, put together here so that the source holds none.
func token() string { return "gho_" + strings.Repeat("Fake0x", 6) }

// signedIn is a machine whose gh and glab answer with a token for whatever they are
// asked, and the arguments of each start of either.
func signedIn(t *testing.T) (starts func() []string) {
	t.Helper()
	return stubbed(t, "printf '"+token()+"\\n'")
}

func stubbed(t *testing.T, body string) (starts func() []string) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv(plugin.LocalEnvVar("github.overview", "token"), "")
	if err := os.Unsetenv(plugin.LocalEnvVar("github.overview", "token")); err != nil {
		t.Fatal(err)
	}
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

func agreedTo(t *testing.T, body string) func() (config.Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.Load
}

func overview(id string, more ...plugin.Field) plugin.Capability {
	return plugin.Capability{ID: id, Inputs: append([]plugin.Field{
		{Name: "url", Type: plugin.String, Default: "https://api.github.com", Config: "url", Local: true, Endpoint: plugin.EndpointURL},
		{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true},
	}, more...)}
}

const both = "logins:\n  github@aaaaaaaaaaaa: [github.com, git.example.com]\n"

func TestACallToAnAgreedServerCarriesItsLoginForOneStart(t *testing.T) {
	c := overview("github.overview")
	for name, tc := range map[string]struct {
		in   plugin.Inputs
		host string
	}{
		"the plugin's own default": {plugin.Inputs{}, "github.com"},
		"the configured one":       {plugin.Inputs{Config: map[string]any{"url": "https://git.example.com/api/v3"}}, "git.example.com"},
		"one typed": {plugin.Inputs{Config: map[string]any{"url": "https://git.example.com/api/v3"},
			Caller: map[string]any{"url": "https://api.github.com/"}}, "github.com"},
	} {
		t.Run(name, func(t *testing.T) {
			starts := signedIn(t)
			in, verr := Add(context.Background(), agreedTo(t, both), installed, c, tc.in)
			if verr != nil {
				t.Fatal(verr)
			}
			if got := plugin.Resolve(c, in)["token"]; got != token() {
				t.Errorf("the call carries %v", got)
			}
			if got := starts(); len(got) != 1 || !strings.HasSuffix(got[0], "--hostname "+tc.host) {
				t.Errorf("started %q, want one for %s", got, tc.host)
			}
		})
	}
}

// Every way an address is not one the person said yes to, wherever it was stated. The
// stub answers for any server, as gh does with a token of its environment, so what
// holds the login back here is rta alone.
func TestAnAddressNobodyAgreedToGetsNoLogin(t *testing.T) {
	c := overview("github.overview")
	for name, address := range map[string]string{
		"another host":           "https://evil.example.com",
		"another port":           "https://git.example.com:8443",
		"the scheme's port":      "https://git.example.com:443",
		"plain http":             "http://git.example.com",
		"no scheme":              "git.example.com",
		"a look-alike":           "https://g\u0131thub.com",
		"a capital for a letter": "https://git.exampIe.com",
		"a trailing dot":         "https://git.example.com.",
		"a user before an @":     "https://git.example.com@evil.example.com",
		"a user":                 "https://me@git.example.com",
		"a percent sign":         "https://git%2eexample.com",
		"an address":             "https://192.0.2.7",
		"a bracketed address":    "https://[2001:db8::7]",
		"a query":                "https://git.example.com?x=.evil.example.com",
		"a fragment":             "https://git.example.com#.evil.example.com",
		"a backslash":            "https://git.example.com\\.evil.example.com",
		"a name under it":        "https://sub.git.example.com",
		"nothing":                "",
	} {
		for from, in := range map[string]plugin.Inputs{
			"typed":      {Caller: map[string]any{"url": address}},
			"configured": {Config: map[string]any{"url": address}},
		} {
			t.Run(name+", "+from, func(t *testing.T) {
				starts := signedIn(t)
				got, verr := Add(context.Background(), agreedTo(t, both), installed, c, in)
				if verr != nil || got.Login != (plugin.Login{}) {
					t.Errorf("%q: %+v, %v", address, got.Login, verr)
				}
				if s := starts(); s != nil {
					t.Errorf("%q started %q", address, s)
				}
			})
		}
	}
}

// What answers for the credential already, what is no part of what was agreed, and what
// nobody agreed to at all: none of them starts a program.
func TestACallThatNeedsNoLoginStartsNothing(t *testing.T) {
	stated := "stated"
	for name, tc := range map[string]struct {
		c      plugin.Capability
		in     plugin.Inputs
		pins   pins
		config string
		env    *string
	}{
		"typed":                         {in: plugin.Inputs{Caller: map[string]any{"token": stated}}},
		"typed empty":                   {in: plugin.Inputs{Caller: map[string]any{"token": ""}}},
		"exported":                      {env: &stated},
		"a profile that has one":        {in: plugin.Inputs{ProfileName: "work", Profile: map[string]any{"token": stated}}},
		"a profile without one":         {in: plugin.Inputs{ProfileName: "work", Profile: map[string]any{"url": "https://api.github.com"}}},
		"a displaced build":             {in: plugin.Inputs{HoldAmbient: true}},
		"a dev build of the same bytes": {pins: pins{"github": {Path: "/src/github", Digest: strings.Repeat("a", 64), Dev: true}}},
		"a plugin nobody has":           {pins: pins{}},
		"no block":                      {config: "output: json\n"},
		"another plugin's line":         {config: "logins:\n  gitlab@aaaaaaaaaaaa: [github.com]\n"},
		"a plugin outside the table":    {c: overview("other.overview")},
		"two places to go": {c: overview("github.overview",
			plugin.Field{Name: "mirror", Type: plugin.String, Local: true, Endpoint: plugin.EndpointURL})},
		"no credential": {c: plugin.Capability{ID: "github.version"}},
	} {
		t.Run(name, func(t *testing.T) {
			starts := signedIn(t)
			if tc.c.ID == "" {
				tc.c = overview("github.overview")
			}
			if tc.pins == nil {
				tc.pins = installed
			}
			if tc.config == "" {
				tc.config = both
			}
			if tc.env != nil {
				t.Setenv(plugin.LocalEnvVar("github.overview", "token"), *tc.env)
			}
			got, verr := Add(context.Background(), agreedTo(t, tc.config), tc.pins, tc.c, tc.in)
			if verr != nil || got.Login != (plugin.Login{}) {
				t.Errorf("%+v, %v", got.Login, verr)
			}
			if s := starts(); s != nil {
				t.Errorf("started %q", s)
			}
		})
	}
}

// A line pinned to a build that is not the installed one agrees to nothing, and a call
// it was agreed for is refused rather than made signed out. One to another server never
// had a login to lose.
func TestALoginAgreedForAnotherBuildIsRefusedAndNotDropped(t *testing.T) {
	starts := signedIn(t)
	c := overview("github.overview")
	load := agreedTo(t, "logins:\n  github@bbbbbbbbbbbb: [github.com]\n")
	in, verr := Add(context.Background(), load, installed, c, plugin.Inputs{})
	if verr == nil || verr.Code != "core.login.unapplied" || !strings.Contains(verr.Message, "logins.github@bbbbbbbbbbbb") ||
		!strings.Contains(verr.Hint, "rta config repin --plugin github") {
		t.Errorf("%+v", verr)
	}
	if in.Login != (plugin.Login{}) {
		t.Errorf("handed on %+v", in.Login)
	}
	if _, verr := Add(context.Background(), load, installed, c,
		plugin.Inputs{Caller: map[string]any{"url": "https://git.example.com"}}); verr != nil {
		t.Errorf("a server the line does not name: %v", verr)
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

func TestALoginThatCannotBeHadIsRefusedAndSaysHowToGoOn(t *testing.T) {
	for name, tc := range map[string]struct{ body, code string }{
		"signed out":  {"echo 'no oauth token found for github.com' >&2; exit 1", "core.login.signedout"},
		"not a token": {"printf '" + token() + " " + token() + "\\n'; echo " + token() + " >&2", "core.login.unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			stubbed(t, tc.body)
			in, verr := Add(context.Background(), agreedTo(t, both), installed, overview("github.overview"), plugin.Inputs{})
			if verr == nil || verr.Code != tc.code || !strings.Contains(verr.Hint, "rta login github --off") {
				t.Fatalf("%+v", verr)
			}
			if in.Login != (plugin.Login{}) {
				t.Error("a login that was refused was handed on")
			}
			if strings.Contains(verr.Message+verr.Hint, token()) {
				t.Errorf("the refusal holds the token: %+v", verr)
			}
		})
	}
}

// For is what a form says before the call: it is drawn on the update loop.
func TestTheLoginACallWouldActWithIsNamedWithoutAskingForIt(t *testing.T) {
	starts := signedIn(t)
	got, verr := For(agreedTo(t, both), installed, overview("github.overview"), plugin.Inputs{})
	if verr != nil || got != (Agreed{Program: "gh", Server: "github.com"}) {
		t.Errorf("%+v, %v", got, verr)
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

// What was agreed is in the file, so one that does not read is not one that agreed to
// nothing: broken by an edit while the TUI is open, it would have the next page come
// back without what is private and no word of why.
func TestAFileThatDoesNotReadIsARefusalAndNotACallSignedOut(t *testing.T) {
	starts := signedIn(t)
	load := agreedTo(t, "logins: [\n")
	_, verr := Add(context.Background(), load, installed, overview("github.overview"), plugin.Inputs{})
	if verr == nil || verr.Code != "core.login.config" || !strings.Contains(verr.Message, "github.com") ||
		!strings.Contains(verr.Hint, "`rta config check`") {
		t.Errorf("%+v", verr)
	}
	// A call no login could be for goes on without the file, as it does with none.
	for name, caller := range map[string]map[string]any{
		"a token of its own": {"token": "stated"}, "an address with no server": {"url": "http://localhost:3000"},
	} {
		if _, verr := Add(context.Background(), load, installed, overview("github.overview"), plugin.Inputs{Caller: caller}); verr != nil {
			t.Errorf("%s: %v", name, verr)
		}
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

// The file is read for a call a login could fill and for no other.
func TestTheConfigurationIsReadOnlyForACallALoginCouldFill(t *testing.T) {
	signedIn(t)
	reads := 0
	load := func() (config.Config, error) { reads++; return config.Config{}, errors.New("unreadable") }
	for _, c := range []plugin.Capability{overview("pg.query"), {ID: "github.version"}} {
		if _, verr := Add(context.Background(), load, installed, c, plugin.Inputs{}); verr != nil {
			t.Error(verr)
		}
	}
	if reads != 0 {
		t.Errorf("read %d times", reads)
	}
}

// The person agreed to a server, and a certificate checked for another name lets whoever
// has that one answer in its place.
func TestACallWhoseServerIsCheckedForAnotherNameIsNotGivenItsLogin(t *testing.T) {
	starts := signedIn(t)
	c := overview("github.overview", plugin.Field{Name: "tls-server-name", Type: plugin.String, Default: "", Config: "tls-server-name", Local: true})
	named := func(name string) plugin.Inputs {
		return plugin.Inputs{Config: map[string]any{"tls-server-name": name}}
	}
	in, verr := Add(t.Context(), agreedTo(t, both), installed, c, named("git.example.net"))
	if verr == nil || verr.Code != "core.login.servername" || !strings.Contains(verr.Message, "git.example.net") || in.Login.Token != "" {
		t.Errorf("%+v, token %v", verr, in.Login.Token != "")
	}
	if got := starts(); got != nil {
		t.Errorf("started %q", got)
	}
	// To a server nobody agreed anything of, it is a call as it always was.
	elsewhere := named("git.example.net")
	elsewhere.Caller = map[string]any{"url": "https://git.example.org"}
	if in, verr = Add(t.Context(), agreedTo(t, both), installed, c, elsewhere); verr != nil || in.Login.Token != "" {
		t.Errorf("a server nobody agreed to: %+v", verr)
	}
	if in, verr = Add(t.Context(), agreedTo(t, both), installed, c, named("api.github.com")); verr != nil || in.Login.Token == "" {
		t.Errorf("the name of the address itself: %+v", verr)
	}
}

// Taking the login back is the way on from a login that cannot be had, and not from a call
// the person stopped.
func TestACancelledCallIsNotToldToTakeTheLoginBack(t *testing.T) {
	signedIn(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, verr := Add(ctx, agreedTo(t, both), installed, overview("github.overview"), plugin.Inputs{})
	if verr == nil || verr.Code != "core.login.cancelled" || strings.Contains(verr.Hint, "--off") {
		t.Errorf("%+v", verr)
	}
}
