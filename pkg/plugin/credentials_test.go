package plugin

import (
	"strings"
	"testing"
)

// Where a credential goes is named the way the call reads it: the plugin's
// own variable with no profile, the profile's own with one, none for a
// labelled instance, which reads secrets: alone.
func TestCredentialSourcesNameTheVariableTheCallReads(t *testing.T) {
	cli := NewRequest(nil, false, false).WithSurface(SurfaceCLI)
	for _, tc := range []struct {
		req  Request
		want string
	}{
		{cli, "$" + LocalEnvVar("keycloak.overview", "client-secret") + " or --client-secret, " +
			"or a reference in the `secrets:` of a profile"},
		{cli.WithProfile("staging", TunnelNone), "$" + ProfileEnvVar("staging", "client-secret") +
			" or --client-secret, or a reference in the `secrets:` of profile staging"},
		{cli.WithProfile("staging/eu", TunnelNone), "--client-secret, or a reference in the `secrets:` of profile staging/eu"},
		{cli.WithProfile(AdHocProfile, TunnelKube), "`--secret client-secret=<reference>` or --client-secret"},
		{cli.WithSurface(SurfaceTUI).WithProfile(AdHocProfile, TunnelKube),
			"the client-secret box, or a reference in the connection that was typed for it"},
	} {
		if got := CredentialSources(tc.req, "keycloak.overview", "client-secret"); got != tc.want {
			t.Errorf("profile %q: got %q, want %q", tc.req.Profile(), got, tc.want)
		}
	}
	if got := CredentialSources(NewRequest(nil, false, false).WithSurface(SurfaceMCP).WithProfile("staging", TunnelNone),
		"keycloak.overview", "client-secret"); got != "$"+ProfileEnvVar("staging", "client-secret")+
		" or the operator's `client-secret` setting, or a reference in the `secrets:` of profile staging" {
		t.Errorf("to an agent: %q", got)
	}
}

// A login is named where a call could be made with one: to a person, for the
// input it fills, with no profile in play. An agent told of it would ask for a
// command that changes nothing for its calls.
func TestCredentialSourcesNameTheLoginOnlyWhereACallCouldUseIt(t *testing.T) {
	const github = "gh's login (`rta login github`)"
	for _, s := range []Surface{SurfaceCLI, SurfaceTUI} {
		req := NewRequest(nil, false, false).WithSurface(s)
		want := "$" + LocalEnvVar("github.overview", "token") + " or " + s.SettingName("token") + ", " + github +
			", or a reference in the `secrets:` of a profile"
		if got := CredentialSources(req, "github.overview", "token"); got != want {
			t.Errorf("on %v: got %q, want %q", s, got, want)
		}
		if got := CredentialSources(req, "gitlab.mr.list", "token"); !strings.Contains(got, "glab's login (`rta login gitlab`)") {
			t.Errorf("on %v, for gitlab: %q", s, got)
		}
	}
	person := NewRequest(nil, false, false).WithSurface(SurfaceCLI)
	for name, got := range map[string]string{
		"an agent":              CredentialSources(NewRequest(nil, false, false).WithSurface(SurfaceMCP), "github.overview", "token"),
		"a surface not named":   CredentialSources(NewRequest(nil, false, false), "github.overview", "token"),
		"a profile":             CredentialSources(person.WithProfile("work", TunnelNone), "github.overview", "token"),
		"a labelled instance":   CredentialSources(person.WithProfile("work/eu", TunnelNone), "github.overview", "token"),
		"another input":         CredentialSources(person, "github.overview", "webhook-secret"),
		"a plugin without one":  CredentialSources(person, "keycloak.overview", "token"),
		"a plugin named nearly": CredentialSources(person, "githubby.overview", "token"),
	} {
		if strings.Contains(got, "login") {
			t.Errorf("%s is told of a login its call never acts with: %q", name, got)
		}
	}
}
