package ownlogin

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

func TestACallMadeSignedOutIsOfferedTheLoginOfItsProgram(t *testing.T) {
	starts := signedIn(t)
	c := overview("github.overview")
	got, ok := Offered(installed, c, plugin.Inputs{})
	if want := (Offer{Plugin: "github", Program: "gh", Server: "github.com"}); !ok || got != want {
		t.Errorf("offered %+v (%v), want %+v", got, ok, want)
	}
	if ran := starts(); ran != nil {
		t.Errorf("to offer a login %v was started: a screen offers it for every answer it draws", ran)
	}
}

func TestACallThatALoginWouldNotFillIsOfferedNone(t *testing.T) {
	signedIn(t)
	c := overview("github.overview")
	dev := pins{"github": {Path: "/tmp/rta-plugin-github", Dev: true}}
	for name, tc := range map[string]struct {
		c    plugin.Capability
		pins pins
		in   plugin.Inputs
	}{
		"a token was typed":        {in: plugin.Inputs{Caller: map[string]any{"token": token()}}},
		"an empty one was typed":   {in: plugin.Inputs{Caller: map[string]any{"token": ""}}},
		"a profile gave one":       {in: plugin.Inputs{Profile: map[string]any{"token": token()}, ProfileName: "work"}},
		"it acts with the login":   {in: plugin.Inputs{Login: plugin.Login{Program: "gh", Token: token()}}},
		"the address is not https": {in: plugin.Inputs{Caller: map[string]any{"url": "http://git.example.com/api/v3"}}},
		"its server is checked for another name": {
			c:  overview("github.overview", plugin.Field{Name: "tls-server-name", Type: plugin.String, Local: true, Endpoint: plugin.EndpointTLS}),
			in: plugin.Inputs{Caller: map[string]any{"tls-server-name": "other.example.com"}},
		},
		"a build of rta plugin dev":      {pins: dev},
		"a plugin rta knows no login of": {c: overview("shop.overview"), pins: pins{"shop": installed["github"]}},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.c.ID == "" {
				tc.c = c
			}
			if tc.pins == nil {
				tc.pins = installed
			}
			if got, ok := Offered(tc.pins, tc.c, tc.in); ok {
				t.Errorf("offered %+v", got)
			}
		})
	}
	t.Run("the program is not on this machine", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got, ok := Offered(installed, c, plugin.Inputs{}); ok {
			t.Errorf("offered %+v", got)
		}
	})
}

// said is a gh that answers each question the way the real one does.
const said = `case "$*" in
  "auth token"*) printf 'TOKEN\n' ;;
  "config get user"*) echo octocat ;;
  "auth status"*) echo '{"hosts":{"github.com":[{"state":"success","active":true,"host":"github.com","login":"octocat","scopes":"repo, workflow"}]}}' ;;
esac`

func proposed(t *testing.T, server string) Agreement {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	a, verr := Propose(context.Background(), cfg, "github", installed["github"], server)
	if verr != nil {
		t.Fatal(verr)
	}
	return a
}

func TestAProposalSaysWhoseLoginItIsAndWritesNothingUntilItIsAgreed(t *testing.T) {
	stubbed(t, strings.ReplaceAll(said, "TOKEN", token()))
	agreedTo(t, "logins:\n  github@aaaaaaaaaaaa: [git.example.com]\n")
	before, _ := os.ReadFile(os.Getenv("RTA_CONFIG"))

	a := proposed(t, "github.com")
	if a.Who != "octocat" || !reflect.DeepEqual(a.May, []string{"repo", "workflow"}) || a.Already {
		t.Errorf("proposed %+v", a)
	}
	if want := []string{"git.example.com", "github.com"}; a.Heading != "github@aaaaaaaaaaaa" || !reflect.DeepEqual(a.Line, want) {
		t.Errorf("the line would be %s: %v, want %v", a.Heading, a.Line, want)
	}
	if after, _ := os.ReadFile(os.Getenv("RTA_CONFIG")); string(after) != string(before) {
		t.Fatalf("a proposal wrote to the file:\n%s", after)
	}

	if _, verr := a.Agree(); verr != nil {
		t.Fatal(verr)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"github@aaaaaaaaaaaa": {"git.example.com", "github.com"}}; !reflect.DeepEqual(cfg.Logins, want) {
		t.Errorf("the file has %v, want %v", cfg.Logins, want)
	}
	if again := proposed(t, "github.com"); !again.Already {
		t.Errorf("what was agreed is proposed again: %+v", again)
	}
}

// A question stands for as long as nobody answers it, and the file is anybody's meanwhile.
func TestAnAgreementGoesByTheFileAsItIsWhenItIsGiven(t *testing.T) {
	stubbed(t, strings.ReplaceAll(said, "TOKEN", token()))
	for name, tc := range map[string]struct{ meanwhile, want, refused string }{
		"a server was added":     {"logins:\n  github@aaaaaaaaaaaa: [git.example.com]\n", "[git.example.com github.com]", ""},
		"it was agreed already":  {"logins:\n  github@aaaaaaaaaaaa: [github.com]\n", "[github.com]", ""},
		"another build has some": {"logins:\n  github@bbbbbbbbbbbb: [github.com]\n", "", "core.login.unapplied"},
	} {
		t.Run(name, func(t *testing.T) {
			agreedTo(t, "{}\n")
			a := proposed(t, "github.com")
			if err := os.WriteFile(os.Getenv("RTA_CONFIG"), []byte(tc.meanwhile), 0o600); err != nil {
				t.Fatal(err)
			}
			written, verr := a.Agree()
			if tc.refused != "" {
				if verr == nil || verr.Code != tc.refused {
					t.Fatalf("answered %v, want %s", verr, tc.refused)
				}
			} else if verr != nil {
				t.Fatal(verr)
			}
			if verr == nil && fmt.Sprint(written.Line) != tc.want {
				t.Errorf("says that it wrote %v, want %s", written.Line, tc.want)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Logins["github@aaaaaaaaaaaa"]; tc.want == "" && got != nil || tc.want != "" && !reflect.DeepEqual(strings.Fields(strings.Trim(tc.want, "[]")), got) {
				t.Errorf("the file has %v, want %q", cfg.Logins, tc.want)
			}
		})
	}
}

func TestAProposalOfAProgramThatIsSignedOutIsRefused(t *testing.T) {
	stubbed(t, `echo "no oauth token found for github.com" >&2; exit 1`)
	agreedTo(t, "{}\n")
	a, verr := Propose(context.Background(), config.Config{}, "github", registry.Origin{Path: "/bin/x", Digest: strings.Repeat("a", 64)}, "github.com")
	if verr == nil || verr.Code != "core.login.signedout" || !strings.Contains(verr.Hint, "gh auth login") {
		t.Errorf("proposed %+v and answered %v", a, verr)
	}
}
