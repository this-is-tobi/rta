package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// It asks nothing, starts nothing, and needs neither the plugin nor the program: it is
// what is reached for when one of them is not what it was.
func TestLogoutTakesTheLoginBack(t *testing.T) {
	run := repinSession(t)
	_, starts := signedInPrograms(t)
	body := "# mine\nlogins:\n  github@111111111111: [git.example.com]\n  github@222222222222: [github.com, git.example.com]\n" +
		"  gitlab@222222222222: [gitlab.com]\n"
	reg := testRegistry(t)

	writeConfig(t, body)
	if out, errOut, err := run(reg, "logout", "github", "--dry-run"); err != nil || !strings.Contains(out, "would take back") || configOf(t) != body {
		t.Errorf("a dry run: %v %q\n%s", err, errOut, out)
	}
	if out, errOut, err := run(reg, "logout", "github", "--host", "git.example.com"); err != nil || !strings.Contains(out, "git.example.com") ||
		strings.Contains(out, "github.com") {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	if got := loginsStated(t); len(got) != 2 || !slices.Equal(got["github@222222222222"], []string{"github.com"}) || len(got["gitlab@222222222222"]) != 1 {
		t.Errorf("one server taken back left %v", got)
	}
	out, errOut, err := run(reg, "logout", "github")
	if err != nil || strings.Contains(out, "gitlab") || strings.Contains(out, "still used by") {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	for _, want := range []string{"github on github.com", "no longer act with", "gh", "stays signed in"} {
		if !strings.Contains(out, want) {
			t.Errorf("the answer does not say %q:\n%s", want, out)
		}
	}
	if got := loginsStated(t); len(got) != 1 || len(got["gitlab@222222222222"]) != 1 || !strings.Contains(configOf(t), "# mine") {
		t.Errorf("%v\n%s", got, configOf(t))
	}
	before := configOf(t)
	if out, _, err := run(reg, "logout", "github"); err != nil || !strings.Contains(out, "unchanged") || configOf(t) != before {
		t.Errorf("a second time: %v\n%s", err, out)
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

func TestLogoutOfEveryPlugin(t *testing.T) {
	run := repinSession(t)
	_, starts := signedInPrograms(t)
	reg := testRegistry(t)
	writeConfig(t, "logins:\n  github@222222222222: [github.com, git.example.com]\n  gitlab@222222222222: [gitlab.com, git.example.com]\n")

	out, errOut, err := run(reg, "logout", "--all", "--host", "git.example.com")
	if err != nil || !strings.Contains(out, "github on git.example.com; gitlab on git.example.com") {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	if got := loginsStated(t); !slices.Equal(got["github@222222222222"], []string{"github.com"}) || !slices.Equal(got["gitlab@222222222222"], []string{"gitlab.com"}) {
		t.Errorf("one server of each left %v", got)
	}
	out, errOut, err = run(reg, "logout", "--all")
	if err != nil || !strings.Contains(out, "github on github.com; gitlab on gitlab.com") || strings.Count(out, "stays signed in") != 2 {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	if got := loginsStated(t); len(got) != 0 {
		t.Errorf("left %v", got)
	}
	if out, _, err := run(reg, "logout", "--all"); err != nil || !strings.Contains(out, "unchanged") {
		t.Errorf("a second time: %v\n%s", err, out)
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

// A line somebody wrote by hand is taken back under the name it comes to, as rta login
// lists it, and under the one it is written in.
func TestLogoutOfAServerWrittenAnotherWay(t *testing.T) {
	run := repinSession(t)
	reg := testRegistry(t)
	for _, host := range []string{"git.example.com", "git.example.com/api/v3", "GIT.example.com"} {
		writeConfig(t, "logins:\n  github@222222222222: [git.example.com/api/v3, github.com]\n")
		if out, errOut, err := run(reg, "logout", "github", "--host", host); err != nil || !strings.Contains(out, "taken back") {
			t.Errorf("%s: %v %q\n%s", host, err, errOut, out)
		}
		if got := loginsStated(t)["github@222222222222"]; !slices.Equal(got, []string{"github.com"}) {
			t.Errorf("%s left %v", host, got)
		}
	}
}

func TestLogoutRefusesWhatNamesNoLogin(t *testing.T) {
	run := repinSession(t)
	reg := testRegistry(t)
	body := "logins:\n  github@222222222222: [github.com]\n"
	writeConfig(t, body)
	for name, tc := range map[string]struct {
		args []string
		code string
		says string
	}{
		"nothing named":            {nil, "core.logout.scope", "`rta logout github`, or `rta logout --all`"},
		"a server and no plugin":   {[]string{"--host", "github.com"}, "core.logout.scope", "--all"},
		"a plugin and every one":   {[]string{"github", "--all"}, "core.logout.scope", "two different things"},
		"a server left empty":      {[]string{"github", "--host", ""}, "core.login.host", "`rta logout github --host git.example.com`"},
		"an address":               {[]string{"github", "--host", "https://github.com"}, "core.login.host", "as it stands in"},
		"a plugin with no program": {[]string{"githb"}, "core.login.unknown", "`rta login` lists"},
	} {
		t.Run(name, func(t *testing.T) {
			_, errOut, err := run(reg, append([]string{"logout"}, tc.args...)...)
			if err == nil || !strings.Contains(errOut, tc.code) || !strings.Contains(strings.Join(strings.Fields(errOut), " "), tc.says) {
				t.Errorf("%v %q, want %s and %q", err, errOut, tc.code, tc.says)
			}
			if configOf(t) != body {
				t.Errorf("a refusal wrote:\n%s", configOf(t))
			}
		})
	}
}

// A profile states the login for itself, and an agent granted it goes on acting with it:
// somebody who has just signed out is told, whether or not there was a line to take back.
func TestLogoutNamesTheProfilesThatStillActWithTheLogin(t *testing.T) {
	run := repinSession(t)
	reg := testRegistry(t)
	profiles := "profiles:\n  work:\n    plugins:\n      github@222222222222:\n        secrets:\n          token: login:gh\n" +
		"  other:\n    plugins:\n      gitlab@222222222222:\n        secrets:\n          token: login:glab\n" +
		"  many:\n    plugins:\n      github/bot@222222222222:\n        secrets:\n          token: login:gh\n" +
		"  stored:\n    plugins:\n      github@222222222222:\n        secrets:\n          token: kv:a-token\n"
	for name, logins := range map[string]string{
		"taken back":      "logins:\n  github@222222222222: [github.com]\n",
		"would take back": "logins:\n  github@222222222222: [github.com]\n",
		"unchanged":       "",
	} {
		writeConfig(t, logins+profiles)
		args := []string{"logout", "github", "-o", "json"}
		if name == "would take back" {
			args = append(args, "--dry-run")
		}
		out, errOut, err := run(reg, args...)
		if err != nil || !strings.Contains(out, name) || !strings.Contains(out, "still used by") ||
			!strings.Contains(out, "`rta profile rm work --plugin github`") ||
			!strings.Contains(out, "`rta profile rm many --plugin github/bot`") {
			t.Errorf("%s: %v %q\n%s", name, err, errOut, out)
		}
		if strings.Contains(out, "other") || strings.Contains(out, "stored") {
			t.Errorf("%s names a profile that does not act with gh's login:\n%s", name, out)
		}
	}
	writeConfig(t, profiles)
	if out, _, err := run(reg, "logout", "--all", "-o", "json"); err != nil || !strings.Contains(out, "rta profile rm work --plugin github") ||
		!strings.Contains(out, "rta profile rm other --plugin gitlab") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestLoginAndLogoutCompleteWhatTheyCanBeAbout(t *testing.T) {
	repinSession(t)
	starts := stubLogins(t, "exit 1")
	writeConfig(t, "logins:\n  github@222222222222: [github.com, git.example.com]\n  gitlab@222222222222: [gitlab.com]\n")
	got, _ := completeLoginPlugins(nil, nil, "")
	if len(got) != 2 || !strings.HasPrefix(got[0], "github\t") || !strings.HasPrefix(got[1], "gitlab\t") {
		t.Errorf("%q", got)
	}
	if got, _ := completeLoginPlugins(nil, []string{"github"}, ""); len(got) != 0 {
		t.Errorf("a second plugin is offered: %q", got)
	}
	for _, tc := range []struct {
		args []string
		want []cobra.Completion
	}{
		{[]string{"github"}, []cobra.Completion{"git.example.com", "github.com"}},
		{nil, []cobra.Completion{"git.example.com", "github.com", "gitlab.com"}},
	} {
		if got, how := completeAgreedServers(nil, tc.args, ""); !slices.Equal(got, tc.want) || how != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("%q: %q", tc.args, got)
		}
	}
	if s := starts(); s != nil {
		t.Errorf("a keystroke started %q", s)
	}
}
