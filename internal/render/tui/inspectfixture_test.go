package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// relay is a deployments plugin nobody ships, and every string of it is
// invented: a list whose rows hold more than a list draws, which is what the
// inspector is for.

// relayServices are the services deployed, in the order their deploys repeat.
var relayServices = []struct{ name, status, word, env, message, started string }{
	{"orbit-api", "ok", "ok", "prod-eu", "fix(api): retry the token refresh once", "12m ago"},
	{"billing-gateway", "ok", "ok", "prod-eu", "chore(deps): bump the pg driver to its last patch", "41m ago"},
	{"notifications-dispatcher", "failed · health check timed out after 90s on 3 of 6 pods", "failed", "staging-eu",
		"feat(dispatch): batch outbound webhooks per tenant and retry 429s with backoff", "1h ago"},
	{"orbit-worker", "ok", "ok", "prod-eu", "perf(worker): reuse the decode buffer", "2h ago"},
	{"stock-sync", "running · 4 of 9 shards", "running", "prod-us", "fix(sync): skip the shards already read", "2h ago"},
	{"search-indexer", "ok", "ok", "prod-us", "feat(index): stream the segments to the merger", "3h ago"},
	{"auth-edge", "ok", "ok", "prod-eu", "fix(edge): keep the session across a region change", "3h ago"},
	{"media-transcoder", "halted · canary at 10%", "halted", "staging-us", "feat(media): add the av1 ladder", "4h ago"},
}

// relayDeploys is a list of n deploys of fourteen columns: an id, the service it
// is read by, facts a list has no room for, a rollout of three lines and an
// approver nobody filled in.
func relayDeploys(n int) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "ID", Role: view.RoleID},
		{Name: "Service", Role: view.RoleTitle},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Env", Priority: 2},
		{Name: "Image", Priority: 3},
		{Name: "Commit", Priority: 3},
		{Name: "Message", Priority: 1},
		{Name: "Pipeline", Priority: 4},
		{Name: "Config", Priority: 4},
		{Name: "Size", Kind: view.KindBytes, Priority: 2},
		{Name: "Started", Kind: view.KindTimestamp},
		{Name: "Took", Kind: view.KindDuration, Priority: 3},
		{Name: "Rollout", Priority: 4},
		{Name: "Approver", Priority: 4},
	}}
	started := deployStarted
	for i := range n {
		s := relayServices[i%len(relayServices)]
		t.Add(view.Plain(relayID(i)), view.Plain(s.name), view.Status(s.status, view.GradeOf(s.word)), view.Plain(s.env),
			view.Plain(fmt.Sprintf("registry.example.invalid/relay/%s@sha256:4f0c9e1d7a%02x", s.name, i)),
			view.Plain(fmt.Sprintf("9c41e7%02x", i)),
			view.Plain(s.message),
			view.Plain(fmt.Sprintf("https://ci.example.invalid/relay/%s/-/pipelines/%d", s.name, 48213-i)),
			view.Plain(fmt.Sprintf("/srv/relay/releases/2026-12-21/%s/values.%s.yaml", s.name, s.env)),
			view.Bytes(int64(50541363)), view.Time(s.started, started), view.Duration("4m 12s", 252*time.Second),
			view.Plain("canary 10%   ok\ncanary 50%   failed: 3 of 6 pods not ready\nhalted       at 50%, previous release serving"),
			view.Plain(""))
	}
	t.Total = n
	return t
}

// relayID is the id of the i-th deploy: ids minted beside one another, which
// their last characters tell apart.
func relayID(i int) string { return fmt.Sprintf("dep_01JG4T8M2X9K7P%02dWQC", 90-i) }

// relayMasked is relayDeploys with columns masked, each cell of them holding a
// value nothing else in the table holds, which must reach no screen and no
// clipboard: relaySecret of its column and row, and the typed value beside it
// too.
func relayMasked(n int, columns ...string) view.Table {
	t := relayDeploys(n)
	t.Redacted = columns
	for col, c := range t.Columns {
		if !slices.Contains(columns, c.Name) {
			continue
		}
		for row := range t.Rows {
			t.Rows[row][col] = relaySecret(c.Name, row)
			if row < len(t.Values) && col < len(t.Values[row]) && t.Values[row][col] != "" {
				t.Values[row][col] = "typed-" + relaySecret(c.Name, row)
			}
		}
	}
	return t
}

// relaySecret is what relayMasked holds in a masked column of a row.
func relaySecret(column string, row int) string {
	return fmt.Sprintf("hushed-%s-%d", strings.ToLower(column), row)
}

// relayRegistry declares relay.deploys, the list list returns, with enter to
// show a deploy, p to promote it (a write that answers in the footer) and x to
// roll it back (destructive); relay.events, the same list with no action; and
// what the keys run, each run named in ran. The list and enter's target take a
// server, and the two writes do not, so that a list aimed at one offers enter
// alone.
func relayRegistry(t *testing.T, ran *[]string, list func() view.View) *registry.Registry {
	t.Helper()
	id := plugin.Field{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "the deploy"}
	server := plugin.Field{Name: "server", Type: plugin.String, Local: true, Remote: true, Help: "read this server's deploys"}
	runs := func(name string, v func() view.View) func(context.Context, plugin.Request) (view.View, error) {
		return func(_ context.Context, req plugin.Request) (view.View, error) {
			said := name
			if req.DryRun {
				said += " dry"
			}
			*ran = append(*ran, strings.TrimSpace(said+" "+req.String("id")))
			return v(), nil
		}
	}
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "relay", Summary: "deployments", Capabilities: []plugin.Capability{
		{ID: "relay.deploys", Summary: "Deployments, newest first", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{server},
			Actions: []plugin.Action{
				{Key: "enter", Label: "show", Target: "relay.show", Source: plugin.ActionRow, Bare: true},
				{Key: "p", Label: "promote", Target: "relay.promote", Source: plugin.ActionRow, Bare: true},
				{Key: "x", Label: "roll back", Target: "relay.rollback", Source: plugin.ActionRow},
			},
			Run: runs("deploys", list)},
		{ID: "relay.events", Summary: "Deployments, with nothing to do", Safety: plugin.Read, Idempotent: true,
			Run: runs("events", list)},
		{ID: "relay.show", Summary: "show a deploy", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{id, server},
			Run:    runs("show", func() view.View { return view.KeyValue{Pairs: []view.Pair{{Key: "deploy", Value: "one"}}} })},
		{ID: "relay.promote", Summary: "promote a deploy", Safety: plugin.Write, Flash: true,
			Inputs: []plugin.Field{id},
			Run:    runs("promote", func() view.View { return view.Text{Body: "promoted"} })},
		{ID: "relay.rollback", Summary: "roll a deploy back", Safety: plugin.Destructive, Flash: true,
			Inputs: []plugin.Field{id},
			Run:    runs("rollback", func() view.View { return view.Text{Body: "rolled back"} })},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// relayOn is capability id of relay on screen at w by h, answering what list
// returns, with nothing run since.
func relayOn(t *testing.T, id string, ran *[]string, list func() view.View, w, h int) Model {
	t.Helper()
	m := leafOn(t, relayRegistry(t, ran, list), id, w, h)
	*ran = nil
	return m
}

// deployStarted is a time of day on this machine's clock, whatever its zone is:
// the record says it that way, and its golden frames are read in every zone.
var deployStarted = time.Date(2026, 12, 21, 14, 2, 5, 0, time.Local)

// deploysOn is relay.deploys over n deploys at w by h.
func deploysOn(t *testing.T, n, w, h int) Model {
	t.Helper()
	var ran []string
	return relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(n) }, w, h)
}

// keysOn presses each of keys, by the name a handler gives it.
func keysOn(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		m = send(t, m, k)
	}
	return m
}

// screenLines are the lines the screen holds, with no styling.
func screenLines(m Model) []string { return strings.Split(plain(m.View().Content), "\n") }

// paneOf is the lines of the record on screen: the right of a split from its
// border, or the whole of a sheet, less the bar under them.
func paneOf(t *testing.T, m Model) string {
	t.Helper()
	shape, listW, _ := m.inspectLayout()
	if shape == inspectClosed {
		t.Fatalf("no record is on screen:\n%s", plain(m.View().Content))
	}
	if shape == inspectSheet {
		listW = 0
	}
	var out []string
	for _, line := range screenLines(m)[:m.viewport.Height()+2] {
		out = append(out, string([]rune(line)[listW:]))
	}
	return strings.Join(out, "\n")
}

// flowed is the text of a pane read across its wrapping: what it says, however
// its lines were broken.
func flowed(pane string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(pane)), " ")
}

// recordOnScreen fails t unless the inspector is drawn as shape, with the keys
// in the record or in the list.
func recordOnScreen(t *testing.T, m Model, shape inspectShape, focus bool) {
	t.Helper()
	got, _, _ := m.inspectLayout()
	if got != shape || m.inspect.focus != focus || m.mode != modeResult {
		t.Fatalf("the inspector is drawn as %v with the keys in the record %v (mode %v), want %v and %v:\n%s",
			got, m.inspect.focus, m.mode, shape, focus, plain(m.View().Content))
	}
}

// fieldUnder is the name of the column the field cursor is on, as its mark on
// screen says.
func fieldUnder(t *testing.T, m Model) string {
	t.Helper()
	for line := range strings.SplitSeq(paneOf(t, m), "\n") {
		_, after, found := strings.Cut(line, "▸")
		if !found {
			continue
		}
		words := strings.Fields(strings.TrimLeft(after, " +…"))
		if len(words) > 0 {
			return words[0]
		}
	}
	return ""
}

// quietly is m after msg, which must return no command and start no run: what
// opening the inspector and moving in it are held to.
func quietly(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	seq := m.runSeq
	next, cmd := m.Update(msg)
	if cmd != nil {
		t.Fatalf("%v returned a command", msg)
	}
	after := next.(Model)
	if after.runSeq != seq || after.mode != modeResult {
		t.Fatalf("%v started a run or left the result (run %d to %d, mode %v)", msg, seq, after.runSeq, after.mode)
	}
	return after
}
