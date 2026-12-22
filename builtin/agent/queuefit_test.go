package agent

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// parkFrom is a call of claude's, waiting, with what its dry run said of it.
func parkFrom(t *testing.T, capID, safety, record, preview string) consent.Request {
	t.Helper()
	p, err := consent.Ask(consent.Call{
		Cap: capID, Safety: safety, Scopes: []string{record}, Agent: "claude",
		Args: map[string]any{"key": record}, Preview: preview, Why: "no active grant",
	}, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request
}

// drawnQueue is the queue as o's host draws it, and the line under it.
func drawnQueue(t *testing.T, queue view.Table, o cli.Options) (head, out string) {
	t.Helper()
	o.Format, o.NoColor, o.Screen = cli.Pretty, true, true
	var b bytes.Buffer
	if err := cli.Render(&b, queue, o); err != nil {
		t.Fatal(err)
	}
	head, _, _ = strings.Cut(b.String(), "\n")
	return strings.Join(strings.Fields(head), " "), b.String()
}

// The queue is read to answer a call: which one it is, for the command that
// answers it, and what it would do. At eighty columns both are there, and how long
// the question has left is what goes, since the page and the answer say it.
func TestTheQueueKeepsWhatAnAnswerNeedsAtEightyColumns(t *testing.T) {
	isolate(t)
	r := parkFrom(t, "note.rm", "destructive", "3", "would remove note 3: postgres 17 upgrade runbook lives in the wiki")
	parkFrom(t, "kv.set", "write", "app/db-password", "")

	defer compact.Pretend(true)()
	head, out := drawnQueue(t, pendingOf(t, revealCatalog(false)), cli.Options{Width: 80})
	if want := "ID AGENT CAPABILITY RECORD SAFETY WOULD DO"; head != want {
		t.Errorf("the queue is headed %q, want %q:\n%s", head, want, out)
	}
	for _, want := range []string{r.ID, "remove note", "app/db-password", "Expires In"} {
		if !strings.Contains(out, want) {
			t.Errorf("the queue does not say %q:\n%s", want, out)
		}
	}
}

// In the TUI the row under the cursor is the one answered, so its id is the
// first thing the queue does without: no key there asks for it.
func TestTheQueueInTheTUIGivesUpTheIDForWhatTheCallWouldDo(t *testing.T) {
	isolate(t)
	parkFrom(t, "note.rm", "destructive", "3", "would remove note 3: postgres 17 upgrade runbook lives in the wiki")
	parkFrom(t, "kv.set", "write", "app/db-password", "")
	reqs, err := consent.Pending()
	if err != nil {
		t.Fatal(err)
	}

	head, out := drawnQueue(t, pendingTable(plugin.SurfaceTUI, reqs, nil, true), cli.Options{Width: 74, KeepGrid: true})
	if want := "AGENT CAPABILITY RECORD SAFETY WOULD DO"; head != want {
		t.Errorf("the queue is headed %q, want %q:\n%s", head, want, out)
	}
	if want := "remove note"; !strings.Contains(out, want) {
		t.Errorf("the queue does not say %q:\n%s", want, out)
	}
	if want := "ID, Expires In"; !strings.Contains(out, want) {
		t.Errorf("the line under the queue does not name %q:\n%s", want, out)
	}
}
