package agent

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// atLab runs id against the server named lab on a screen. The TUI's, since a
// passphrase is typed at a terminal and never given to a command.
func atLab(t *testing.T, id string, values map[string]any) view.View {
	t.Helper()
	values["server"], values["passphrase"] = "lab", "correct horse"
	v, err := remoteCap(t, id).Run(context.Background(), plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// drawn is v in format.
func drawn(t *testing.T, v view.View, f cli.Format) string {
	t.Helper()
	var b bytes.Buffer
	if err := cli.Render(&b, v, cli.Options{Format: f, NoColor: true, Screen: f == cli.Pretty}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A request read from another server says "write" of a call that hands over a
// stored value and of one that changes something, and nothing in it says which:
// this machine's catalogue is of what runs here. Where the same screen says
// `reveal` of a local call, `write` alone reads as the other of the two, so every
// place the call is read before it is answered says that it can be either.
func TestACallOfAnotherServerIsNotSaidOnlyToWrite(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	consentServer(t)
	parkAtLab := func(capID, safety, record, preview string) consent.Request {
		p, err := consent.Ask(consent.Call{Cap: capID, Safety: safety, Scopes: []string{record}, Agent: "lab",
			Args: map[string]any{"key": record}, Preview: preview, Why: "no active grant"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p.Request
	}
	r := parkAtLab("kv.get", "write", "app/db-password", "")
	parkAtLab("note.rm", "destructive", "3", "would remove note 3")

	queue := atLab(t, "agent.pending", map[string]any{}).(view.Table)
	safety, would := columnNamed(queue, "Safety"), columnNamed(queue, "Would Do")
	want := map[string][2]string{
		"kv.get":  {"write", "may reveal a stored value"},
		"note.rm": {"destructive", "would remove note 3"},
	}
	if len(queue.Rows) != len(want) {
		t.Fatalf("the queue has %d calls, want %d", len(queue.Rows), len(want))
	}
	for _, row := range queue.Rows {
		capID := row[columnNamed(queue, "Capability")]
		if got := [2]string{row[safety], row[would]}; got != want[capID] {
			t.Errorf("the queue says of %s %q, want %q", capID, got, want[capID])
		}
	}

	page := drawn(t, atLab(t, "agent.show", map[string]any{"id": r.ID}), cli.Pretty)
	got := terminal(t, "n")
	atLab(t, "agent.approve", map[string]any{"id": r.ID})
	for name, said := range map[string]string{"the page": page, "the card": got.card} {
		said = strings.Join(strings.Fields(said), " ")
		if !strings.Contains(said, "reveals") || !strings.Contains(said, "lab does not say") {
			t.Errorf("%s does not say that the server leaves it open what the call hands over:\n%s", name, said)
		}
		for _, wrong := range []string{"is a write", "a write call", "not a masked copy"} {
			if strings.Contains(said, wrong) {
				t.Errorf("%s says %q of a call this machine knows nothing of:\n%s", name, wrong, said)
			}
		}
	}
}

// The card above the question is read by somebody at this machine about a call on
// another: the command it gives for the whole of the call names the server, and what
// this shell can unlock says nothing of what that server can.
func TestTheCardOfACallOnAnotherServerSpeaksOfThatServer(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "app/db-password")
	r.Args = map[string]any{"key": strings.Repeat("app/db/", 20)}
	t.Setenv("RTA_KV_PASSPHRASE", "")
	if card := allowCard(r, false, false, "lab"); strings.Count(card, "rta agent show "+r.ID+" --server lab") != 2 || strings.Contains(card, "warning") {
		t.Errorf("the card of a call on lab:\n%s", card)
	}
	if card := allowCard(r, false, false, ""); strings.Contains(card, "--server") || strings.Count(card, "rta agent show "+r.ID) != 2 {
		t.Errorf("the card of a call on this machine:\n%s", card)
	}
}

// What a program reads of a waiting call is the request, in the words it always
// had: which screen the call is answered on, and what this machine's catalogue
// says of it, change the drawing and nothing a script compares.
func TestEveryFormatButAScreensKeepsTheWordsOfTheRequest(t *testing.T) {
	isolate(t)
	r := park(t, "vault.item.get", "prod/db")
	const sentence = "this one is a write — the capability and its arguments above are the whole of it"
	for name, v := range map[string]view.View{
		"a call that reveals":   showView(plugin.SurfaceCLI, r, true, "", false),
		"one that does not":     showView(plugin.SurfaceCLI, r, false, "", false),
		"one of another server": showView(plugin.SurfaceCLI, r, false, "lab", false),
	} {
		for _, f := range []cli.Format{cli.JSON, cli.YAML, cli.Markdown, cli.Pretty} {
			out := strings.Join(strings.Fields(drawn(t, v, f)), " ")
			if !strings.Contains(out, sentence) || strings.Contains(out, "does not say") {
				t.Errorf("%s in %s does not say %q:\n%s", name, f, sentence, out)
			}
		}
	}
	queue := pendingTable(plugin.SurfaceCLI, []consent.Request{r}, nil, false)
	if got := queue.Rows[0][columnNamed(queue, "Would Do")]; got != "" {
		t.Errorf("a program reads %q of a call with no preview, want nothing", got)
	}
}
