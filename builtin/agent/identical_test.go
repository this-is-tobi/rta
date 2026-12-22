package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// sentTimes makes the parked call r one of n identical ones, as the server that
// parked it writes it once they have joined the question.
func sentTimes(t *testing.T, r consent.Request, n int) consent.Request {
	t.Helper()
	r.Calls = n
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(consent.Dir(), r.ID+".request.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

// One row stands for every identical call, so the queue says which rows are more
// than one call and what an answer to one does, in one sentence whatever the
// number of rows and in no column that would take the room of another.
func TestTheQueueSaysWhichRowsAreSeveralIdenticalCalls(t *testing.T) {
	isolate(t)
	once := park(t, "note.add", "1")
	alone := pendingOf(t, nil)
	if len(alone.Warnings) != 0 {
		t.Fatalf("a queue of single calls carries %+v", alone.Warnings)
	}
	three := sentTimes(t, park(t, "note.add", "2"), 3)
	many := sentTimes(t, park(t, "note.add", "3"), 1<<40)
	queue := pendingOf(t, nil)
	if len(queue.Columns) != len(alone.Columns) || len(queue.Rows) != 3 {
		t.Fatalf("%d columns and %d rows, want the %d columns of any queue and a row for each question", len(queue.Columns), len(queue.Rows), len(alone.Columns))
	}
	if len(queue.Warnings) != 1 || queue.Warnings[0].Code != "agent.pending.identical" || !queue.Warnings[0].Advisory {
		t.Fatalf("warnings = %+v, want one that says nothing is missing", queue.Warnings)
	}
	said := queue.Warnings[0].Message
	for _, want := range []string{three.ID + " is 3", many.ID + " is 99+", "approving runs one", "denying refuses them all"} {
		if !strings.Contains(said, want) {
			t.Errorf("the queue says %q, want it to say %q", said, want)
		}
	}
	if strings.Contains(said, once.ID) {
		t.Errorf("a call sent once is said to be several: %q", said)
	}
}

func TestTheCallsPageSaysHowManyIdenticalCallsItStandsFor(t *testing.T) {
	isolate(t)
	r := park(t, "vault.item.get", "prod/db")
	if said, ok := pairNamed(showPairs(t, revealCatalog(true), r.ID), "identical calls"); ok {
		t.Fatalf("the page of a call sent once says %q", said)
	}
	sentTimes(t, r, 3)
	pairs := showPairs(t, revealCatalog(true), r.ID)
	if keys := keysOf(pairs); len(keys) < 3 || keys[0] != "capability" || keys[1] != "reveals" || keys[2] != "identical calls" {
		t.Errorf("the page opens %v, want what the answer is to before the rest", keys)
	}
	if said, _ := pairNamed(pairs, "identical calls"); !strings.HasPrefix(said, "3 wait") || !strings.Contains(said, "approving runs one") {
		t.Errorf("the page says %q", said)
	}
}

// The last line above the question, whatever the arguments and the preview take:
// what a yes does with the calls it does not run is what the question is about.
func TestTheQuestionIsPutWithHowManyIdenticalCallsWait(t *testing.T) {
	isolate(t)
	for _, c := range []struct {
		name   string
		values map[string]any
		sent   int
		want   string
	}{
		{"sent once", nil, 1, ""},
		{"approved once", nil, 3, "3 of this call wait, and approving runs one of them"},
		{"with a grant", map[string]any{"ttl": "15m"}, 3, "3 of this call wait: approving runs one of them, and the grant the others it covers"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := sentTimes(t, parkedRemoval(t), c.sent)
			q := terminal(t, "n")
			values := map[string]any{"id": r.ID}
			for k, v := range c.values {
				values[k] = v
			}
			if _, err := allowAt(t, values, false, false); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimRight(q.card, "\n"), "\n")
			last := lines[len(lines)-1]
			if c.want == "" {
				if strings.Contains(q.card, "identical") {
					t.Fatalf("the card of a call sent once says there are more:\n%s", q.card)
				}
				return
			}
			if !strings.Contains(last, "identical") || !strings.HasSuffix(last, c.want) {
				t.Errorf("the card ends %q, want %q", last, c.want)
			}
		})
	}
}

// A queue on another machine is answered from this one, so what the operator is
// told of it is told there too.
func TestARemoteQueueSaysHowManyIdenticalCallsWait(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	consentServer(t)
	parked, err := consent.Ask(consent.Call{Cap: "note.add", Safety: "write", Agent: "lab", Why: "needs a grant"}, consent.DefaultWait)
	if err != nil {
		t.Fatal(err)
	}
	defer parked.Close()
	sentTimes(t, parked.Request, 4)
	v, err := remoteCap(t, "agent.pending").Run(t.Context(), plugin.NewRequest(
		map[string]any{"server": "lab", "passphrase": "correct horse"}, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if ws := view.WarningsOf(v); len(ws) != 1 || !strings.Contains(ws[0].Message, parked.Request.ID+" is 4") {
		t.Fatalf("the remote queue says %+v", ws)
	}
}
