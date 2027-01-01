package mcp

import (
	"context"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/checkout/remotes"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// forgePlugin reads a repository, which a connection can name, or the checkout this server
// works in, and tells read of it.
func forgePlugin(read func(repo string)) plugin.Plugin {
	return plugin.Plugin{Name: "forge", Summary: "test tools", Capabilities: []plugin.Capability{{
		ID: "forge.pr", Summary: "Show a change", Safety: plugin.Write,
		Inputs: []plugin.Field{
			{Name: "id", Type: plugin.Int, Help: "h"},
			{Name: "url", Type: plugin.String, Help: "h", Config: "url", Default: "https://api.github.com", Local: true, Endpoint: plugin.EndpointURL},
			{Name: "repo", Type: plugin.String, Help: "h", Config: "repo", Checkout: plugin.CheckoutRepo},
			{Name: "limit", Type: plugin.Int, Help: "h", Config: "limit", Default: 20},
		},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			read(req.String("repo"))
			return view.Text{Body: "ok"}, nil
		},
	}}}
}

func registryOf(t *testing.T, p plugin.Plugin) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(p); err != nil {
		t.Fatal(err)
	}
	return reg
}

// configOf is the configuration yaml says, as this machine's own file.
func configOf(t *testing.T, yaml string) config.Config {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_DATA_DIR", dir)
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	if err := writeFile(filepath.Join(dir, "config.yaml"), yaml); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// forge is a server of forgePlugin in a checkout with the given remotes. ran is the
// repositories it has read.
func forge(t *testing.T, yaml string, clone func() []remotes.Remote) (s *sdk.ClientSession, ran func() []string) {
	t.Helper()
	var mu sync.Mutex
	var read []string
	reg := registryOf(t, forgePlugin(func(repo string) {
		mu.Lock()
		defer mu.Unlock()
		read = append(read, repo)
	}))
	cfg := configOf(t, yaml)
	previous := remotes.Set(clone)
	t.Cleanup(func() { remotes.Set(previous) })
	resolver, _ := pluginconf.Resolve(cfg, reg)
	return connectWith(t, reg, Options{
			Consent: true, ConsentWait: 20 * time.Second, Active: func() string { return "" },
			Origin: reg.Origin, Config: resolver.For, Profiles: cfg, Reload: (&config.Loader{}).Load,
			Secrets: func(entry string) (string, *view.Error) {
				if entry == "work-url" {
					return "https://api.github.com", nil
				}
				return "stored/" + entry, nil
			},
		}), func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), read...)
		}
}

func hobby() []remotes.Remote { return []remotes.Remote{{Host: "github.com", Path: "me/hobby"}} }

// through is a configuration whose connection `work` holds lines.
func through(lines ...string) string {
	return "profiles:\n  work:\n    plugins:\n      forge:\n        " + strings.Join(lines, "\n        ") + "\n"
}

// A call through a connection was shown with the repository of the checkout and ran on the
// one the connection names, and the row of one that was declined said the same.
func TestAQuestionShowsWhatTheConnectionFillsIn(t *testing.T) {
	for name, c := range map[string]struct {
		yaml    string
		env     string
		remotes func() []remotes.Remote
		want    string
	}{
		"what it sets":                {yaml: through("set:", "  repo: acme/payroll"), remotes: hobby, want: "acme/payroll"},
		"the one thing it allows":     {yaml: through("only:", "  repo: [acme/payroll]"), remotes: hobby, want: "acme/payroll"},
		"what its variable says":      {yaml: through("set:", "  repo: acme/web"), env: "acme/payroll", remotes: hobby, want: "acme/payroll"},
		"nothing, on a checkout":      {yaml: through("set:", "  limit: 5"), remotes: hobby, want: "me/hobby"},
		"nothing, on another host":    {yaml: through("set:", "  url: https://git.corp.example/api/v3"), remotes: hobby, want: ""},
		"what the configuration says": {yaml: "plugins:\n  forge:\n    repo: acme/payroll\n" + through("set:", "  url: https://git.corp.example/api/v3"), remotes: hobby, want: "acme/payroll"},
		"its variable over a store":   {yaml: through("secrets:", "  repo: kv:work-repo"), env: "acme/payroll", remotes: hobby, want: "acme/payroll"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.env != "" {
				t.Setenv(plugin.ProfileEnvVar("work", "repo"), c.env)
			}
			s, ran := forge(t, c.yaml, c.remotes)
			call := map[string]any{"id": 7, "profile": "work"}
			shown := func(args map[string]any) string { v, _ := args["repo"].(string); return v }

			answered := identicalCallsOf(t, s, 1, "forge_pr", call)
			r := theQuestion(t)
			if got := shown(r.Args); got != c.want {
				t.Errorf("the question is about %q, and the connection leads to %q", got, c.want)
			}
			if url, there := r.Args["url"]; there {
				t.Errorf("the question holds %v, which no agent gives and none is shown", url)
			}
			decideOn(t, r, false)
			answered()
			if rows, err := agentlog.Read(1); err != nil || len(rows) != 1 || shown(rows[0].Args) != c.want {
				t.Errorf("the row of the declined call is %v (%v), want %q", rows, err, c.want)
			}

			answered = identicalCallsOf(t, s, 1, "forge_pr", call)
			decideOn(t, theQuestion(t), true)
			if got := answered(); got[0] != itRan {
				t.Fatalf("the approved call was answered %s", got[0])
			}
			if got := ran(); len(got) != 1 || got[0] != c.want {
				t.Errorf("it read %q, want %q", got, c.want)
			}
		})
	}
}

// What a connection takes from a store is not read to ask a question, which says where it
// comes from.
func TestAQuestionSaysWhereAStoredValueComesFrom(t *testing.T) {
	s, ran := forge(t, through("secrets:", "  repo: kv:work-repo"), hobby)
	answered := identicalCallsOf(t, s, 1, "forge_pr", map[string]any{"id": 7, "profile": "work"})
	r := theQuestion(t)
	if got := r.Args["repo"]; got != "kv:work-repo" {
		t.Errorf("the question is about %v, want the entry it is read from", got)
	}
	if len(r.Masked) != 0 {
		t.Errorf("%v is said to be masked", r.Masked)
	}
	// The same words from the agent are a repository of that name.
	other := identicalCallsOf(t, s, 1, "forge_pr", map[string]any{"id": 7, "profile": "work", "repo": "kv:work-repo"})
	waiting := asManyQuestions(t, 2)
	for _, w := range waiting {
		decideOn(t, w, w.ID == r.ID)
	}
	if got := answered(); got[0] != itRan {
		t.Errorf("the approved call was answered %s", got[0])
	}
	if got := other(); !strings.Contains(got[0], "core.consent.declined") {
		t.Errorf("the other call was answered %s", got[0])
	}
	if got := ran(); len(got) != 1 || got[0] != "stored/work-repo" {
		t.Errorf("it read %q, want what the store holds", got)
	}
}

// Which repository the checkout has on a server is known once the server is, and its address
// is read for the run: the question said there was none, and the call was refused each time it
// was approved for having found one.
func TestAQuestionSaysThatTheCheckoutIsLookedUpOnceTheServerIsRead(t *testing.T) {
	for name, c := range map[string]struct {
		yaml string
		sent any
		want string
		read string
	}{
		"nothing else": {
			yaml: through("secrets:", "  url: kv:work-url"),
			want: "what the checkout has on the server in kv:work-url", read: "me/hobby",
		},
		"over the configuration": {
			yaml: "plugins:\n  forge:\n    repo: acme/web\n" + through("secrets:", "  url: kv:work-url"),
			want: "what the checkout has on the server in kv:work-url, or acme/web", read: "me/hobby",
		},
		"under the connection": {
			yaml: through("secrets:", "  url: kv:work-url", "set:", "  repo: acme/payroll"), want: "acme/payroll", read: "acme/payroll",
		},
		"under the caller": {
			yaml: through("secrets:", "  url: kv:work-url"), sent: "acme/site", want: "acme/site", read: "acme/site",
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, ran := forge(t, c.yaml, hobby)
			call := map[string]any{"id": 7, "profile": "work"}
			if c.sent != nil {
				call["repo"] = c.sent
			}
			answered := identicalCallsOf(t, s, 1, "forge_pr", call)
			r := theQuestion(t)
			if r.Args["repo"] != c.want {
				t.Errorf("the question is about %v, want %q", r.Args["repo"], c.want)
			}
			decideOn(t, r, true)
			if got := answered(); got[0] != itRan {
				t.Fatalf("the approved call was answered %s", got[0])
			}
			if got := ran(); len(got) != 1 || got[0] != c.read {
				t.Errorf("it read %q, want %q", got, c.read)
			}
		})
	}
}

// Of every kind of value, and not only of the ones that a comparison takes.
func TestWhatDiffersFromTheQuestionIsNamed(t *testing.T) {
	c := plugin.Capability{Inputs: []plugin.Field{{Name: "tags", Type: plugin.StringSlice}, {Name: "limit", Type: plugin.Int}, {Name: "repo"}}}
	asked := func() map[string]any {
		return map[string]any{"tags": []string{"a", "b"}, "limit": 5, "repo": kept("kv:work-repo")}
	}
	if got := movedFrom(c, asked(), map[string]any{"tags": []string{"a", "b"}, "limit": 5, "repo": "acme/web"}); got != "" {
		t.Errorf("%s is said to differ, and nothing that was read does", got)
	}
	for input, now := range map[string]any{"tags": []string{"a", "c"}, "limit": 6} {
		ran := asked()
		ran[input] = now
		if got := movedFrom(c, asked(), ran); got != input {
			t.Errorf("%s holds %v now, and %q is named", input, now, got)
		}
	}
}

// A forward takes the place of the server a connection names, and no remote of a checkout is
// on it: the run finds no repository there, and neither does the question.
func TestAForwardLeadsToNoCheckout(t *testing.T) {
	cfg := configOf(t, through("kube: lab/tools/svc/forge:443"))
	reg := registryOf(t, forgePlugin(nil))
	previous := remotes.Set(hobby)
	t.Cleanup(func() { remotes.Set(previous) })
	c, _ := reg.Capability("forge.pr")
	if _, verr := profile.Lookup(cfg, c, "work", reg); verr != nil {
		t.Fatal(verr)
	}
	got := Options{}.runsWith(cfg, reg, c, "work", nil, nil)
	if got["repo"] != nil && got["repo"] != "" {
		t.Errorf("the question is about %v", got["repo"])
	}
	if got["limit"] != 20 {
		t.Errorf("the rest of the call is %v", got)
	}
}

// asManyQuestions waits for n questions, one call on each.
func asManyQuestions(t *testing.T, n int) []consent.Request {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		waiting, _ := consent.Pending()
		calls := 0
		for _, r := range waiting {
			calls += max(r.Calls, 1)
		}
		switch {
		case len(waiting) == n && calls == n:
			return waiting
		case calls >= n:
			t.Fatalf("%d calls share %d questions, want %d", calls, len(waiting), n)
		case time.Now().After(deadline):
			t.Fatalf("%d questions wait, want %d", len(waiting), n)
		}
	}
}

// A call that leaves the repository to the connection, and one that names what the first was
// once shown with, run on two repositories.
func TestAnInputLeftOutAndOneThatIsNamedAreTwoQuestions(t *testing.T) {
	s, ran := forge(t, through("set:", "  repo: acme/payroll"), hobby)
	first := identicalCallsOf(t, s, 1, "forge_pr", map[string]any{"id": 7, "profile": "work"})
	read := theQuestion(t)
	second := identicalCallsOf(t, s, 1, "forge_pr", map[string]any{"id": 7, "profile": "work", "repo": "me/hobby"})
	for _, r := range asManyQuestions(t, 2) {
		decideOn(t, r, r.ID == read.ID)
	}
	first()
	second()
	if got := ran(); len(got) != 1 || got[0] != "acme/payroll" {
		t.Errorf("it read %q, want the one that was read", got)
	}
}

// How many places of the queue two calls take is something a client can find out by filling the
// others. It says no more than what the client sent.
func TestAPlaceInTheQueueTellsNothingOfAConnection(t *testing.T) {
	for name, guess := range map[string]map[string]any{
		"of one that is there, an empty value": {"id": 7, "profile": "work", "repo": ""},
		"of one that is there, what it sets":   {"id": 7, "profile": "work", "repo": "acme/payroll"},
		"of one that is there, something else": {"id": 7, "profile": "work", "repo": "acme/other"},
		"of none, an empty value":              {"id": 7, "profile": "wark", "repo": ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := forge(t, through("set:", "  repo: acme/payroll"), nil)
			first := identicalCallsOf(t, s, 1, "forge_pr", map[string]any{"id": 7, "profile": guess["profile"]})
			theQuestion(t)
			second := identicalCallsOf(t, s, 1, "forge_pr", guess)
			for _, r := range asManyQuestions(t, 2) {
				decideOn(t, r, false)
			}
			first()
			second()
		})
	}
}

// Three calls that read the same to a person where the connection fills in, or a default is,
// what one of them spells out. How many of them are asked about is told to their client.
func TestHowManyOfTheCallsAreAskedAboutTellsNothingOfAConnection(t *testing.T) {
	for name, guess := range map[string]map[string]any{
		"of one that is there, what it sets":   {"profile": "work", "repo": "acme/payroll"},
		"of one that is there, something else": {"profile": "work", "repo": "acme/other"},
		"of one that is there, a default":      {"profile": "work", "limit": 20},
		"of none, a default":                   {"profile": "wark", "limit": 20},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := forge(t, through("set:", "  repo: acme/payroll"), nil)
			both := maps.Clone(guess)
			both["id"], both["limit"] = 7, 20
			if guess["limit"] != nil {
				both["repo"] = ""
			}
			guess["id"] = 7
			var answers []func() []string
			for _, args := range []map[string]any{{"id": 7, "profile": guess["profile"]}, guess, both} {
				answers = append(answers, identicalCallsOf(t, s, 1, "forge_pr", args))
			}
			for _, r := range asManyQuestions(t, 3) {
				decideOn(t, r, false)
			}
			for _, answer := range answers {
				answer()
			}
		})
	}
}

// Nor of a path that the operator's configuration names, which is put in the call before it is
// judged.
func TestAPathThatIsLeftOutAndOneThatIsNamedAreTwoQuestions(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	root := t.TempDir()
	guard, err := pathguard.New(root)
	if err != nil {
		t.Fatal(err)
	}
	at, verr := guard.Check("dir", root)
	if verr != nil {
		t.Fatal(verr)
	}
	reg := registryOf(t, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{{
		ID: "demo.write", Summary: "writes", Safety: plugin.Write,
		Inputs: []plugin.Field{{Name: "dir", Type: plugin.Path, Config: "dir", Help: "where"}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "written"}, nil },
	}}})
	s := connectWith(t, reg, Options{Consent: true, ConsentWait: 20 * time.Second, Paths: guard,
		Config: func(string) map[string]any { return map[string]any{"dir": at} }})
	leftOut := identicalCallsOf(t, s, 1, "demo_write", nil)
	named := identicalCallsOf(t, s, 1, "demo_write", map[string]any{"dir": at})
	for _, r := range asManyQuestions(t, 2) {
		decideOn(t, r, false)
	}
	leftOut()
	named()
}

// Whether a connection of that name exists is the operator's to know: the question about it
// shows more, and the agent hears the same.
func TestAnAgentHearsTheSameOfAConnectionThatIsNotThere(t *testing.T) {
	s, _ := forge(t, through("set:", "  repo: acme/payroll"), hobby)
	answer := func(name string, allow bool) string {
		answered := identicalCallsOf(t, s, 1, "forge_pr", map[string]any{"id": 7, "profile": name})
		decideOn(t, theQuestion(t), allow)
		return strings.ReplaceAll(answered()[0], name, "<name>")
	}
	if there, missing := answer("work", false), answer("wark", false); there != missing {
		t.Errorf("a connection that exists is answered\n%s\nand one that does not\n%s", there, missing)
	}
}

// The checkout is read by the process and not by the call, so nothing changes under a call
// today. Were it to, the yes was to the repository on the page.
func TestAnApprovedCallRunsWithWhatWasShownOrNotAtAll(t *testing.T) {
	var mu sync.Mutex
	remote := "me/hobby"
	s, ran := forge(t, "", func() []remotes.Remote {
		mu.Lock()
		defer mu.Unlock()
		return []remotes.Remote{{Host: "github.com", Path: remote}}
	})
	answered := identicalCallsOf(t, s, 1, "forge_pr", map[string]any{"id": 7})
	r := theQuestion(t)
	mu.Lock()
	remote = "acme/payroll"
	mu.Unlock()
	decideOn(t, r, true)
	if got := answered(); !strings.Contains(got[0], "core.consent.moved") || !strings.Contains(got[0], "its repo is no longer") {
		t.Errorf("the call was answered %s", got[0])
	}
	if got := ran(); len(got) != 0 {
		t.Errorf("it read %q, and the question was about me/hobby", got)
	}
	rows, err := agentlog.Read(1)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if row := rows[0]; row.Outcome != agentlog.Refused || row.Code != "core.consent.moved" || !strings.Contains(row.Note, "nothing ran on it") {
		t.Errorf("the row is %+v", row)
	}
}
