package grant

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/agentlog"
	core "github.com/this-is-tobi/rta/internal/grant"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const replacesDeploy = `replaces the grant on tok issued just now: 8h left, 1 of 1 use, note "deploy"`

// anAge is how long ago a grant was issued. On a slow machine one made a line up is not
// issued just now any more.
var anAge = regexp.MustCompile(`issued (just now|\d+[sm] ago):`)

func ageless(s string) string { return anAge.ReplaceAllString(s, "issued just now:") }

func deployGrant(t *testing.T) {
	t.Helper()
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "tok", "agent": "claude", "ttl": "8h", "max-uses": 1, "note": "deploy"})
}

// **A grant typed over a standing one says what it takes the place of.** `grant allow kv.get
// tok` over a single use for eight hours left any number of uses for fifteen minutes and no
// note, and neither the receipt nor the dry run said that anything had stood.
func TestAGrantOverAStandingOneSaysWhatItReplaces(t *testing.T) {
	setup(t)
	deployGrant(t)
	again := map[string]any{"target": "kv.get", "scope": "tok", "agent": "claude"}
	for _, dry := range []bool{true, false} {
		v, err := allowH(context.Background(), plugin.NewRequest(again, dry, true).WithSurface(plugin.SurfaceCLI))
		if err != nil {
			t.Fatal(err)
		}
		if body := ageless(v.(view.Text).Body); !strings.Contains(body, "\n"+replacesDeploy) {
			t.Errorf("dry run %v says\n%s\nwant %s", dry, body, replacesDeploy)
		}
	}

	// Whose it was is said of a role's, whose line set what is gone.
	role := standing(t)[0]
	role.Role, role.Agent = "dev", "ci"
	if verr := core.Issue(role, true); verr != nil {
		t.Fatal(verr)
	}
	if body := run(t, allowH, map[string]any{"target": "kv.get", "scope": "tok", "agent": "ci"}).(view.Text).Body; !strings.Contains(body, "replaces role dev's grant on tok ") {
		t.Errorf("over a role's grant:\n%s", body)
	}

	// What stands now has neither the count nor the note, and that is said as well.
	const plain = "replaces the grant on tok issued just now: 15m left, no limit on its uses"
	if body := ageless(run(t, allowH, again).(view.Text).Body); !strings.HasSuffix(strings.Split(body, "\n")[1], plain) {
		t.Errorf("over a plain grant:\n%s", body)
	}

	// Another record, another agent and another capability are other grants.
	for _, other := range []map[string]any{
		{"target": "kv.get", "scope": "tok2", "agent": "claude"},
		{"target": "kv.get", "scope": "tok", "agent": "codex"},
		{"target": "kv.get", "agent": "claude"},
	} {
		if body := run(t, allowH, other).(view.Text).Body; strings.Contains(body, "replaces") {
			t.Errorf("%v replaces nothing, and says\n%s", other, body)
		}
	}
}

// The TUI's bar holds a line, so there it is a note on the page the answer opens as.
func TestTheInterfaceIsToldWhatAGrantReplaces(t *testing.T) {
	setup(t)
	deployGrant(t)
	v, err := allowH(context.Background(), plugin.NewRequest(map[string]any{"target": "kv.get", "scope": "tok", "agent": "claude"},
		false, true).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	got := v.(view.Text)
	if strings.Contains(got.Body, "replaces") || len(got.Warnings) == 0 || ageless(got.Warnings[0].Message) != replacesDeploy || !got.Warnings[0].Advisory {
		t.Errorf("answered %+v", got)
	}
}

// Before a yes as well as after it: the card is the dry run with a question under it.
func TestTheQuestionOfAWideGrantSaysWhatItReplaces(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv", "agent": "test", "ttl": "8h", "note": "deploy"})
	var card string
	r := asked(map[string]any{"target": "kv", "agent": "test"}, func(c string) bool { card = c; return false })
	_, _ = runApprove(context.Background(), r, storeCatalog, builtIn, noneRefused)
	if !strings.Contains(ageless(card), `replaces the grant issued just now: 8h left, no limit on its uses, note "deploy"`) {
		t.Errorf("the question reads\n%s", card)
	}
}

// A line of the terminal is one thing to read, whatever somebody wrote in a note or a
// record's name.
func TestWhatIsReplacedStaysOnItsLine(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "a\nb", "agent": "claude", "note": "x\ny\x1b[2J"})
	body := run(t, allowH, map[string]any{"target": "kv.get", "scope": "a\nb", "agent": "claude"}).(view.Text).Body
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "\x1b") || strings.HasPrefix(line, "y") || strings.HasPrefix(line, "b") {
			t.Errorf("a line of its own came out of what was replaced:\n%q", body)
		}
	}
	if !strings.Contains(body, "replaces the grant on ") {
		t.Errorf("nothing is said to be replaced:\n%s", body)
	}
}

// The grant of a plugin upgraded since stands and covers nothing, which is a call refused
// with the one its number issues taking the old one's place.
func TestAGrantByNumberSaysWhatItReplaces(t *testing.T) {
	configDir, _ := envSetup(t)
	issue := func(values map[string]any, dry bool, sf plugin.Surface) view.Text {
		t.Helper()
		v, err := allowFrom(plugin.NewRequest(values, dry, true).WithSurface(sf))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Text)
	}
	issue(map[string]any{"target": "vault.get", "scope": "token", "profile": "staging", "agent": "claude", "ttl": "8h", "note": "deploy"},
		false, plugin.SurfaceCLI)
	writeFile(t, filepath.Join(configDir, "config.yaml"), strings.Replace(envConfig, "{dsn: store}", "{dsn: elsewhere}", 1))
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}})
	const want = `replaces the grant on token issued just now: 8h left, no limit on its uses, note "deploy"`
	for _, dry := range []bool{true, false} {
		if got := issue(map[string]any{"from": seq}, dry, plugin.SurfaceCLI); !strings.Contains(ageless(got.Body), "\n"+want) {
			t.Errorf("dry run %v says\n%s\nwant %s", dry, got.Body, want)
		}
	}

	// From the form in the interface, whose bar holds the line of what stands now.
	writeFile(t, filepath.Join(configDir, "config.yaml"), envConfig)
	seq = refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}})
	m, verr := Missing(plugin.SurfaceTUI, callCatalog, builtIn, noneRefused, int64(seq), "")
	if verr != nil {
		t.Fatal(verr)
	}
	got := issue(map[string]any{"from": seq, ShownInput: m.Shown()}, false, plugin.SurfaceTUI)
	if len(got.Warnings) != 1 || !strings.HasPrefix(ageless(got.Warnings[0].Message), "replaces the grant on token issued just now: 15m left") {
		t.Errorf("the interface is told %+v", got.Warnings)
	}
}

// The server is asked before the operator signs, and what stands there is its own to say, so
// its draft carries it into the dry run and the receipt alike.
func TestAServersDraftSaysWhatItReplaces(t *testing.T) {
	setup(t)
	deployGrant(t)
	p, verr := PrepareRemote("claude", catalog, builtIn, noneRefused)(operatorid.IssueSpec{Target: "kv.get", Scope: "tok", Agent: "claude"}, "alice")
	if verr != nil {
		t.Fatal(verr)
	}
	receipt := issuedText(plugin.SurfaceCLI, "lab", operatorid.IssueOutcome{Grant: p.Grant}, p.Notes).Body
	for name, body := range map[string]string{"the dry run": draftBody("lab", p), "the receipt": receipt} {
		if !strings.Contains(ageless(body), "\n"+replacesDeploy) {
			t.Errorf("%s says\n%s\nwant %s", name, body, replacesDeploy)
		}
	}
}
