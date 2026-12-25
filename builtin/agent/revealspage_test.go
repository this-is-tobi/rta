package agent

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func revealCatalog(reveals bool) func() []plugin.Capability {
	return func() []plugin.Capability {
		return []plugin.Capability{{
			ID: "vault.item.get", Summary: "a value", Safety: plugin.Write, NeedsGrant: true,
			Scope: "key", Reveals: reveals,
		}}
	}
}

func showPairs(t *testing.T, catalog func() []plugin.Capability, id string) []view.Pair {
	t.Helper()
	c := capability(t, "agent.show")
	req := plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"id": id}}), false, false).
		WithSurface(plugin.SurfaceCLI)
	v, err := runShow(catalog)(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections).Items[0].View.(view.KeyValue).Pairs
}

func pairNamed(pairs []view.Pair, key string) (string, bool) {
	for _, p := range pairs {
		if p.Key == key {
			return p.Value, true
		}
	}
	return "", false
}

// The page an operator decides on says that this answer is the value, taken
// from the catalogue on this machine: the request is a file the agent's server
// wrote, and one that said it revealed nothing would have left the page quiet
// about the one thing it is for.
func TestTheConsentPageSaysWhenTheCallRevealsAValue(t *testing.T) {
	isolate(t)
	r := park(t, "vault.item.get", "prod/db")
	got, ok := pairNamed(showPairs(t, revealCatalog(true), r.ID), "reveals")
	if !ok || !strings.Contains(got, "stored value itself") {
		t.Errorf("the page of a reveal has no reveals line: %q %v", got, ok)
	}
	if _, ok := pairNamed(showPairs(t, revealCatalog(false), r.ID), "reveals"); ok {
		t.Error("the page of a capability that reveals nothing says it reveals")
	}
	if _, ok := pairNamed(showPairs(t, func() []plugin.Capability { return nil }, r.ID), "reveals"); ok {
		t.Error("a capability this machine does not know says it reveals")
	}
}

// The reveals line sits under the capability it is about, not after when the
// call was asked and when it runs out: at 80x24 it was below the fold, on the
// page whose point it is.
func TestTheRevealsLineSitsUnderTheCapability(t *testing.T) {
	isolate(t)
	r := park(t, "vault.item.get", "prod/db")
	pairs := showPairs(t, revealCatalog(true), r.ID)
	if len(pairs) < 3 || pairs[0].Key != "capability" || pairs[1].Key != "reveals" || pairs[2].Key != "safety" || pairs[2].Value != "write" {
		t.Errorf("the page opens %v, want capability, reveals, then the safety class unchanged", keysOf(pairs))
	}
}

// pendingOf runs the local queue with catalog as this machine's catalogue.
func pendingOf(t *testing.T, catalog func() []plugin.Capability) view.Table {
	t.Helper()
	c := capability(t, "agent.pending")
	req := plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{}), false, false).WithSurface(plugin.SurfaceCLI)
	v, err := runPending(catalog)(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Table)
}

func columnNamed(t view.Table, name string) int {
	return slices.IndexFunc(t.Columns, func(c view.Column) bool { return c.Name == name })
}

// The queue says which calls hand the agent a stored value, as the page does
// and from the same catalogue. The safety class stays the gate's, "write", in
// its own column, since that is what scripts and the consent digest read; the
// reveal is said beside it, in a column there only when a call in the queue
// reveals, the way the agent column is.
func TestTheQueueSaysWhichCallsRevealAValue(t *testing.T) {
	isolate(t)
	park(t, "vault.item.get", "prod/db")
	park(t, "note.add")

	queue := pendingOf(t, revealCatalog(true))
	safety, reveals := columnNamed(queue, "Safety"), columnNamed(queue, "Reveals")
	if reveals != safety+1 {
		t.Fatalf("columns %v: want Reveals right after Safety", queue.Columns)
	}
	capCol := columnNamed(queue, "Capability")
	for _, row := range queue.Rows {
		want := ""
		if row[capCol] == "vault.item.get" {
			want = "the stored value"
		}
		if row[reveals] != want || row[safety] != "write" {
			t.Errorf("%s: safety %q, reveals %q; want write and %q", row[capCol], row[safety], row[reveals], want)
		}
	}

	if columnNamed(pendingOf(t, revealCatalog(false)), "Reveals") >= 0 {
		t.Error("a queue with nothing that reveals has a Reveals column")
	}
	if columnNamed(pendingOf(t, func() []plugin.Capability { return nil }), "Reveals") >= 0 {
		t.Error("a capability this machine does not know is said to reveal")
	}
}

// What a call would do is its dry run's answer, and only that: a call with no
// preview listed its arguments there, which the record beside it had already
// said (`key=app/db-password` beside `app/db-password`).
func TestTheQueueSaysWouldDoOnlyForAPreview(t *testing.T) {
	isolate(t)
	park(t, "kv.get", "db-password")
	previewed, err := consent.Ask(consent.Call{
		Cap: "note.rm", Safety: "destructive", Scopes: []string{"2"},
		Args: map[string]any{"id": "2"}, Preview: "would remove note 2: third note", Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(previewed.Close)

	queue := pendingOf(t, revealCatalog(false))
	capCol, would := columnNamed(queue, "Capability"), columnNamed(queue, "Would Do")
	for _, row := range queue.Rows {
		want := ""
		if row[capCol] == "note.rm" {
			want = "would remove note 2: third note"
		}
		if row[would] != want {
			t.Errorf("%s: would do = %q, want %q", row[capCol], row[would], want)
		}
	}
}

// The card a terminal asks its question under says it too, in its own row.
func TestTheAnswerCardSaysWhenTheCallRevealsAValue(t *testing.T) {
	isolate(t)
	r := park(t, "vault.item.get", "prod/db")
	if card := allowCard(r, true, false, ""); !strings.Contains(card, "reveals") || !strings.Contains(card, "stored value itself") {
		t.Errorf("the card of a reveal does not say so:\n%s", card)
	}
	if card := allowCard(r, false, false, ""); strings.Contains(card, "reveals") {
		t.Errorf("the card of a plain call says it reveals:\n%s", card)
	}
}

// On a screen the class of a call that reveals is the word the catalogue has for
// it, and what it would do is said where what a call would do is read. "write"
// beside kv.get told the person answering that something would be changed, on the
// one screen where what a call does is the question.
func TestAScreenSaysAWaitingCallRevealsAndNotThatItWrites(t *testing.T) {
	isolate(t)
	park(t, "vault.item.get", "prod/db")
	park(t, "note.add")
	unwraps, err := consent.Ask(consent.Call{
		Cap: "vault.item.unwrap", Safety: "destructive", Scopes: []string{"prod/db"},
		Preview: "would spend the wrapping token", Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unwraps.Close)
	catalog := func() []plugin.Capability {
		return append(revealCatalog(true)(), plugin.Capability{ID: "vault.item.unwrap", Safety: plugin.Destructive, Reveals: true})
	}

	defer compact.Pretend(true)()
	queue := pendingOf(t, catalog)
	if columnNamed(queue, "Reveals") >= 0 {
		t.Errorf("columns %v: what a call reveals is said twice", queue.Columns)
	}
	capCol, safety, would := columnNamed(queue, "Capability"), columnNamed(queue, "Safety"), columnNamed(queue, "Would Do")
	want := map[string][3]string{ // the class as it is read, as a script has it, and what the call would do
		"vault.item.get":    {"reveal", "write", "reveals the stored value"},
		"note.add":          {"write", "write", `with key "db-password"`},
		"vault.item.unwrap": {"destructive", "destructive", "reveals the stored value · would spend the wrapping token"},
	}
	for i, row := range queue.Rows {
		got := [3]string{row[safety], queue.Value(i, safety), row[would]}
		if got != want[row[capCol]] {
			t.Errorf("%s: %q, want %q", row[capCol], got, want[row[capCol]])
		}
	}
}

// A preview opens with "would", and the queue has a column headed Would Do for it. On
// a screen the word is not said again, where a narrow cell is a word or two. A program
// gets the preview as the dry run gave it.
func TestTheQueueDoesNotSayWouldUnderWouldDo(t *testing.T) {
	isolate(t)
	parkFrom(t, "kv.rm", "destructive", "prod/payments/db-password", "would purge prod/payments/db-password (secret) — no restore")
	reqs, err := consent.Pending()
	if err != nil {
		t.Fatal(err)
	}
	for screen, want := range map[bool]string{
		true:  "purge prod/payments/db-password (secret) — no restore",
		false: "would purge prod/payments/db-password (secret) — no restore",
	} {
		queue := pendingTable(plugin.SurfaceCLI, reqs, nil, screen)
		if got := queue.Rows[0][columnNamed(queue, "Would Do")]; got != want {
			t.Errorf("on a screen %v: would do = %q, want %q", screen, got, want)
		}
	}
}

// The page of one call says it the same way, and a pipe keeps the class every
// gate reads.
func TestTheConsentPageOfARevealDoesNotCallItAWriteOnAScreen(t *testing.T) {
	isolate(t)
	r := park(t, "vault.item.get", "prod/db")
	for screen, want := range map[bool]string{true: "reveal", false: "write"} {
		restore := compact.Pretend(screen)
		got, _ := pairNamed(showPairs(t, revealCatalog(true), r.ID), "safety")
		plain, _ := pairNamed(showPairs(t, revealCatalog(false), r.ID), "safety")
		restore()
		if got != want || plain != "write" {
			t.Errorf("screen %v: a reveal's class is %q, want %q, and a write's %q", screen, got, want, plain)
		}
	}
}

// Why there is no preview is said to the person answering, and a sentence that
// ended "this one is a write" told them of a reveal that something would be changed.
func TestTheMissingPreviewOfARevealIsNotExplainedByAWrite(t *testing.T) {
	isolate(t)
	r := park(t, "vault.item.get", "prod/db")
	long := r
	long.Args = map[string]any{"key": strings.Repeat("prod/db/", 20)}
	page := func(reveals bool) string {
		items := showView(plugin.SurfaceCLI, r, reveals, "", true).(view.Sections).Items
		return items[len(items)-1].View.(view.Text).Body
	}
	for reveals, want := range map[bool]string{true: "hands over a stored value", false: "a write"} {
		for name, said := range map[string]string{
			"the page": page(reveals), "the card": allowCard(r, reveals, false, ""), "a card that is cut": allowCard(long, reveals, false, ""),
		} {
			if !strings.Contains(said, want) || (reveals && strings.Contains(said, "write")) {
				t.Errorf("%s, reveals %v, does not say %q:\n%s", name, reveals, want, said)
			}
		}
	}
}
