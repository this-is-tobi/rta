package plugin

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
)

// The closed set of what the checkout fills, held to its list the way the file
// kinds are: a part declared and missing from checkoutParts is refused by
// validate, so every plugin declaring it would fail to load.
func TestCheckoutPartsCoversEveryDeclaredConstant(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "plugin.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]CheckoutPart{"CheckoutNone": CheckoutNone, "CheckoutRepo": CheckoutRepo}
	declared := 0
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if id, typed := vs.Type.(*ast.Ident); !ok || !typed || id.Name != "CheckoutPart" {
				continue
			}
			declared++
			part, known := byName[vs.Names[0].Name]
			if !known {
				t.Fatalf("CheckoutPart %s was added to plugin.go but not to this test's map", vs.Names[0].Name)
			}
			if !slices.Contains(checkoutParts, part) {
				t.Errorf("CheckoutPart %s is declared but missing from checkoutParts", vs.Names[0].Name)
			}
		}
	}
	if declared == 0 || declared != len(checkoutParts) {
		t.Errorf("%d CheckoutPart constants but %d in checkoutParts", declared, len(checkoutParts))
	}
}

// forge is a capability shaped like the github plugin's reads: a repository
// the checkout may fill, and the API's base URL it has to be on.
func forge() Capability {
	return Capability{ID: "forge.issue.list", Summary: "issues", Safety: Read, Run: noop, Inputs: []Field{
		{Name: "repo", Type: String, Help: "the repository", Config: "repo", Default: "", Checkout: CheckoutRepo},
		{Name: "url", Type: String, Help: "the API", Config: "url", Local: true, Endpoint: EndpointURL,
			Default: "https://api.github.com"},
	}}
}

// withCheckout makes remotes the checkout rta works in for the length of the
// test. Not parallel: the checkout is the process's.
func withCheckout(t *testing.T, named ...remotes.Remote) {
	t.Helper()
	previous := remotes.Set(func() []remotes.Remote { return named })
	t.Cleanup(func() { remotes.Set(previous) })
}

// The checkout's repository fills what nobody named, held to the server the
// call goes to, and under everybody who stated a value for this call or this
// connection.
func TestTheCheckoutFillsTheRepositoryOnTheServerTheCallReaches(t *testing.T) {
	c := forge()
	gh := remotes.Remote{Host: "github.com", Path: "acme/api"}
	for _, tc := range []struct {
		name    string
		remotes []remotes.Remote
		in      Inputs
		want    string
	}{
		{"github.com's API is its api. subdomain", []remotes.Remote{gh}, Inputs{}, "acme/api"},
		{"over the config's default", []remotes.Remote{gh}, Inputs{Config: map[string]any{"repo": "acme/other"}}, "acme/api"},
		{"under the caller", []remotes.Remote{gh}, Inputs{Caller: map[string]any{"repo": "acme/named"}}, "acme/named"},
		{"under a profile", []remotes.Remote{gh},
			Inputs{ProfileName: "work", Profile: map[string]any{"repo": "acme/profiled"}}, "acme/profiled"},
		{"a remote on another forge names nothing here",
			[]remotes.Remote{{Host: "gitlab.com", Path: "acme/api"}}, Inputs{Config: map[string]any{"repo": "acme/other"}}, "acme/other"},
		{"the first remote on the server, not the first remote",
			[]remotes.Remote{{Host: "gitlab.com", Path: "mirror/api"}, gh}, Inputs{}, "acme/api"},
		{"an Enterprise Server serves its API from its own host",
			[]remotes.Remote{{Host: "ghe.corp", Path: "team/svc"}},
			Inputs{Config: map[string]any{"url": "https://ghe.corp/api/v3"}}, "team/svc"},
		// The server is the url's final value: a profile aiming the call at an
		// Enterprise Server is not filled from a clone of github.com, whose
		// path would name some other repository there.
		{"a profile that moved the server is not filled from the old one", []remotes.Remote{gh},
			Inputs{ProfileName: "ghe", Profile: map[string]any{"url": "https://ghe.corp/api/v3"}}, ""},
		{"a caller that moved the server is not filled from the old one", []remotes.Remote{gh},
			Inputs{Caller: map[string]any{"url": "https://ghe.corp/api/v3"}}, ""},
		{"no checkout", nil, Inputs{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withCheckout(t, tc.remotes...)
			if got := Resolve(c, tc.in)["repo"]; got != tc.want {
				t.Errorf("repo = %q, want %q", got, tc.want)
			}
		})
	}
}

// Until a host says where rta works there is no checkout, so a plugin process
// and every sdktest test resolve as their author declared.
func TestNoCheckoutUntilAHostSetsOne(t *testing.T) {
	t.Cleanup(func() { remotes.Set(remotes.Set(nil)) })
	if got := Resolve(forge(), Inputs{})["repo"]; got != "" {
		t.Errorf("repo = %q with no checkout set", got)
	}
}

// A GitLab installed under a path keeps its projects under it too, and an
// HTTPS remote names that path; the API names the project without it.
func TestAGitLabUnderAPathNamesTheProjectWithoutIt(t *testing.T) {
	c := forge()
	withCheckout(t, remotes.Remote{Host: "git.corp", Path: "gitlab/platform/infra/deploy"})
	got := Resolve(c, Inputs{Config: map[string]any{"url": "https://git.corp/gitlab/api/v4"}})["repo"]
	if got != "platform/infra/deploy" {
		t.Errorf("repo = %q, want platform/infra/deploy", got)
	}
	// An SSH remote never carries the path, and is taken as it is.
	withCheckout(t, remotes.Remote{Host: "git.corp", Path: "platform/infra/deploy"})
	got = Resolve(c, Inputs{Config: map[string]any{"url": "https://git.corp/gitlab/api/v4"}})["repo"]
	if got != "platform/infra/deploy" {
		t.Errorf("over SSH: repo = %q, want platform/infra/deploy", got)
	}
}

// A grant is checked against the record a call names, so the checkout never
// fills the input a capability declares as its Scope: a write names its
// repository.
func TestTheCheckoutNeverFillsTheScope(t *testing.T) {
	c := forge()
	c.ID, c.Safety, c.Scope = "forge.run.retry", Write, "repo"
	withCheckout(t, remotes.Remote{Host: "github.com", Path: "acme/api"})
	if got := Resolve(c, Inputs{})["repo"]; got != "" {
		t.Errorf("the scope was filled with %q", got)
	}
	if CheckoutFills(c, c.Inputs[0]) {
		t.Error("CheckoutFills says the scope is filled")
	}
}

// Under a fence the checkout fills a value the fence allows, and nothing else:
// a value outside it would turn a call that ran into one the fence refuses.
func TestUnderAFenceTheCheckoutFillsOnlyWhatItAllows(t *testing.T) {
	c := forge()
	withCheckout(t, remotes.Remote{Host: "github.com", Path: "acme/api"})
	in := Inputs{ProfileName: "work", Fence: Fence{"repo": {"acme/api", "acme/web"}}}
	if got := Resolve(c, in)["repo"]; got != "acme/api" {
		t.Errorf("allowed: repo = %q, want acme/api", got)
	}
	in.Fence = Fence{"repo": {"acme/web"}}
	if got := Resolve(c, in)["repo"]; got != "acme/web" {
		t.Errorf("outside the fence: repo = %q, want the fence's one value, acme/web", got)
	}
}

// A refusal of a value the checkout gave says where it came from, as one of
// the config's or a profile's does: a flag nobody typed is not what to fix.
func TestARefusalOfTheCheckoutsValueSaysWhereItCameFrom(t *testing.T) {
	c := forge()
	c.Inputs[0].Options = []string{"acme/web"}
	withCheckout(t, remotes.Remote{Host: "github.com", Path: "acme/api"})
	verr := CheckInputs(c, ResolveRequest(c, Inputs{}, false, false).WithSurface(SurfaceCLI))
	if verr == nil || !strings.Contains(verr.Message, "a remote of the git checkout rta works in") {
		t.Fatalf("refusal = %v", verr)
	}
}

// Checkout is declared only where it can mean what it says: a String a caller
// may give, with a Config key, in a capability whose server it is held to.
func TestACheckoutInputIsACallersStringOnAServer(t *testing.T) {
	declare := func(c Capability) error {
		p := validPlugin()
		c.ID = "demo.item.show"
		p.Capabilities = append(p.Capabilities, c)
		return p.Validate()
	}
	if err := declare(forge()); err != nil {
		t.Fatalf("a forge read: %v", err)
	}
	local, unkeyed, typed, serverless, unknown := forge(), forge(), forge(), forge(), forge()
	local.Inputs[0].Local = true
	unkeyed.Inputs[0].Config = ""
	typed.Inputs[0].Type, typed.Inputs[0].Default = StringSlice, nil
	serverless.Inputs[0].Checkout = CheckoutRepo
	serverless.Inputs = serverless.Inputs[:1]
	unknown.Inputs[0].Checkout = "branch"
	for name, c := range map[string]Capability{"Local": local, "no Config key": unkeyed, "a StringSlice": typed} {
		if err := declare(c); err == nil || !strings.Contains(err.Error(), "a String a caller may give with a Config key") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := declare(serverless); err == nil || !strings.Contains(err.Error(), "url endpoint role") {
		t.Errorf("no server: %v", err)
	}
	if err := declare(unknown); err == nil || !strings.Contains(err.Error(), `"branch"`) {
		t.Errorf("an unknown part: %v", err)
	}
}
