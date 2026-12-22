package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// copiedBy is what key copies: the model once the copy has reported back, what
// the clipboard program was handed, and what the terminal was sent (OSC 52). ""
// for one that got nothing. stdin is fakeClipboard's.
func copiedBy(t *testing.T, m Model, stdin, key string) (after Model, program, terminal string) {
	t.Helper()
	_ = os.Remove(stdin)
	next, cmd := m.Update(pressFor(key))
	after = next.(Model)
	for _, msg := range answers(cmd) {
		if said, ok := msg.(copiedMsg); ok {
			settled, _ := after.Update(said)
			after = settled.(Model)
			continue
		}
		if strings.Contains(fmt.Sprintf("%T", msg), "lipboardMsg") {
			terminal = fmt.Sprint(msg)
		}
	}
	if got, err := os.ReadFile(stdin); err == nil {
		program = string(got)
	}
	return after, program, terminal
}

// copiedAs is what choosing row of the record's copy picker copies, as copiedBy
// reads it.
func copiedAs(t *testing.T, m Model, stdin, row string) (after Model, program, terminal string) {
	t.Helper()
	chosen := pump(t, m, pressFor("y"))
	at := slices.Index(copyRowsOf(chosen), row)
	if at < 0 {
		t.Fatalf("y does not offer %q: %q", row, copyRowsOf(chosen))
	}
	for range at {
		chosen = send(t, chosen, "down")
	}
	// Not enter, which moves huh on by a message of its own before it is done.
	return copiedBy(t, chosen, stdin, "ctrl+s")
}

// onField is m, whose record has the keys, with the field cursor on column name.
func onField(t *testing.T, m Model, name string) Model {
	t.Helper()
	m = keysOn(t, m, "home")
	for range 40 {
		if fieldUnder(t, m) == name {
			return m
		}
		m = keysOn(t, m, "down")
	}
	t.Fatalf("no field %q in the record:\n%s", name, paneOf(t, m))
	return m
}

// recordOf is relay.deploys of what list returns with a row's record on screen
// and the keys in it, beside the list and over it.
func recordOf(t *testing.T, ran *[]string, id string, list func() view.View, w int) Model {
	t.Helper()
	m := keysOn(t, relayOn(t, id, ran, list, w, 40), "down", "down", "space")
	if w >= splitFrom {
		m = keysOn(t, m, "tab")
	}
	if !m.recordKeyed() {
		t.Fatalf("the record at %d does not have the keys", w)
	}
	return m
}

// c copies the field under the cursor as the list returned it: whole, with its
// line breaks and none of the wrapping it is drawn with, to the clipboard
// program and to the terminal, which over ssh is the one that reaches the person.
func TestCCopiesTheFieldUnderTheCursor(t *testing.T) {
	stdin := fakeClipboard(t)
	table := relayDeploys(12)
	column := func(name string) int {
		return slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Name == name })
	}
	for _, w := range []int{160, 80} {
		var ran []string
		m := recordOf(t, &ran, "relay.deploys", func() view.View { return relayDeploys(12) }, w)
		for _, name := range []string{"Status", "Image", "Rollout"} {
			label := strings.ToLower(name)
			want := table.Rows[2][column(name)]
			after, program, terminal := copiedBy(t, onField(t, m, label), stdin, "c")
			if program != want || terminal != want {
				t.Errorf("at %d c on %s copied %q and sent the terminal %q, want %q", w, name, program, terminal, want)
			}
			if after.flash != "copied "+label || after.flashBad != "" || after.mode != modeResult {
				t.Errorf("at %d c on %s says %q", w, name, after.flash)
			}
		}
		if len(ran) > 0 {
			t.Errorf("at %d copying ran %v", w, ran)
		}
	}
	// With no program to take it, the terminal was still sent it, and the footer
	// says which of the two is certain.
	var ran []string
	m := onField(t, recordOf(t, &ran, "relay.deploys", func() view.View { return relayDeploys(12) }, 80), "env")
	t.Setenv("PATH", t.TempDir())
	after, _, terminal := copiedBy(t, m, stdin, "c")
	if terminal != "staging-eu" || !strings.HasPrefix(after.flash, "sent env to the terminal") || after.flashBad != "" {
		t.Errorf("with no clipboard program c sent the terminal %q and says %q", terminal, after.flash)
	}
}

// A name is copied as the name and not as it is drawn: one a list has to quote
// is another name with the quotes on.
func TestCCopiesANameAndNotItsDrawing(t *testing.T) {
	stdin := fakeClipboard(t)
	named := func() view.View {
		t := view.Table{Columns: []view.Column{{Name: "Kind", Role: view.RoleTitle}, {Name: "Key", Kind: view.KindName}}}
		for range 3 {
			t.Add(view.Plain("object"), view.Name("a\nb"))
		}
		return t
	}
	var ran []string
	m := onField(t, recordOf(t, &ran, "relay.events", named, 80), "key")
	if after, program, terminal := copiedBy(t, m, stdin, "c"); program != "a\nb" || terminal != "a\nb" {
		t.Errorf("c copied %q and sent the terminal %q, want the name itself (%s)", program, terminal, after.flash)
	}
	// Sent with no value it is a drawing alone, and no copy of it is the name.
	bare := func() view.View {
		t := named().(view.Table)
		t.Values = nil
		return t
	}
	m = onField(t, recordOf(t, &ran, "relay.events", bare, 80), "key")
	after, program, terminal := copiedBy(t, m, stdin, "c")
	if program+terminal != "" || !strings.Contains(after.flashBad, "key") || !strings.Contains(after.flashBad, "escaped") {
		t.Errorf("c on a name its list sent no value for copied %q and %q, saying %q", program, terminal, after.flash)
	}
}

// A masked field is refused, by its name, and by where it is read on a page
// that says so. The mask is not copied either: it would paste as a value.
func TestAMaskedFieldIsNotCopied(t *testing.T) {
	stdin := fakeClipboard(t)
	masked := relayMasked(6, "Commit", "Size")
	pointing := view.Sections{Items: []view.Section{
		{Title: "deploys", View: masked},
		{Title: "about", View: view.KeyValue{Pairs: []view.Pair{{Key: view.RevealKey, Value: "rta relay reveal <id>"}}}},
	}}
	for name, tc := range map[string]struct {
		v    view.View
		says string
	}{
		"a list":                          {masked, "commit is masked on this page"},
		"a page that says where it reads": {pointing, "commit is masked on this page — reveal: rta relay reveal <id>"},
	} {
		var ran []string
		m := onField(t, recordOf(t, &ran, "relay.events", func() view.View { return tc.v }, 80), "commit")
		after, program, terminal := copiedBy(t, m, stdin, "c")
		if program+terminal != "" {
			t.Errorf("on %s c copied %q and sent the terminal %q of a masked field", name, program, terminal)
		}
		if after.flashBad != tc.says || len(ran) > 0 {
			t.Errorf("on %s c on a masked field says %q (ran %v), want %q", name, after.flashBad, ran, tc.says)
		}
	}
}

// revealing is one capability whose answer is the secret it was asked for,
// listed: what it shows goes to the clipboard program and never through the
// terminal, as a generated password does.
func revealing(t *testing.T, w int) Model {
	t.Helper()
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "vaulted", Summary: "secrets", Capabilities: []plugin.Capability{{
		ID: "vaulted.reveal", Summary: "the secrets, in clear", Safety: plugin.Write, Reveals: true, HumanOnly: true,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			t := view.Table{Columns: []view.Column{{Name: "Key", Role: view.RoleTitle}, {Name: "Secret"}}}
			t.Add(view.Plain("db"), view.Plain("hushed-in-clear"))
			return t, nil
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return keysOn(t, leafOn(t, reg, "vaulted.reveal", w, 24), "enter")
}

// Neither a field of it nor the whole record, which holds the same secret.
func TestARecordOfARevealingPageNeverGoesThroughTheTerminal(t *testing.T) {
	stdin := fakeClipboard(t)
	m := onField(t, revealing(t, 160), "secret")
	if after, program, terminal := copiedBy(t, m, stdin, "c"); program != "hushed-in-clear" || terminal != "" || after.flash != "copied secret" {
		t.Errorf("c copied %q, sent the terminal %q and says %q; want the program alone", program, terminal, after.flash)
	}
	for row, want := range map[string]string{"secret: hushed-in-clear": "hushed-in-clear", "the record as JSON": `"Secret": "hushed-in-clear"`} {
		if _, program, terminal := copiedAs(t, m, stdin, row); !strings.Contains(program, want) || terminal != "" {
			t.Errorf("%q copied %q and sent the terminal %q; want the program alone", row, program, terminal)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if after, _, terminal := copiedBy(t, m, stdin, "c"); terminal != "" || !strings.HasPrefix(after.flashBad, "not copied") {
		t.Errorf("with no clipboard program c sent the terminal %q and says %q", terminal, after.flash)
	}
}

// ownCopy is a list whose rows bind c to a call of their own, as a store's bind
// it to copying the secret a row only names.
func ownCopy(t *testing.T, ran *[]string, w int) Model {
	t.Helper()
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "vaulted", Summary: "secrets", Capabilities: []plugin.Capability{
		{ID: "vaulted.list", Summary: "the keys", Safety: plugin.Read, Idempotent: true,
			Actions: []plugin.Action{{Key: "c", Label: "copy secret", Target: "vaulted.copy", Source: plugin.ActionRow, Bare: true}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				t := view.Table{Columns: []view.Column{{Name: "Key", Role: view.RoleTitle}, {Name: "Kind"}, {Name: "Scope"}}}
				t.Add(view.Plain("db"), view.Plain("password"), view.Plain("password"))
				return t, nil
			}},
		{ID: "vaulted.copy", Summary: "copy a secret", Safety: plugin.Write, Flash: true,
			Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Positional: true, Required: true, Help: "k"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				*ran = append(*ran, req.String("key"))
				return view.Text{Body: "copied"}, nil
			}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return keysOn(t, leafOn(t, reg, "vaulted.list", w, 24), "enter")
}

// A key the list declares is the list's wherever it is pressed. A field copied in
// its place would be the name of the secret somebody meant, or the secret
// where they meant its name. Its fields are reached by y all the same.
func TestADeclaredCWinsOverTheFieldsCopy(t *testing.T) {
	stdin := fakeClipboard(t)
	for _, w := range []int{160, 80} {
		var ran []string
		m := ownCopy(t, &ran, w)
		if bar := barOf(m); !strings.Contains(bar, "c copy secret") {
			t.Errorf("at %d the bar does not say what c does:\n%s", w, bar)
		}
		if done := pump(t, m, pressFor("c")); !slices.Equal(ran, []string{"db"}) || !done.recordKeyed() {
			t.Errorf("at %d c ran %v and left the keys in the record %v", w, ran, done.recordKeyed())
		}
		if got, err := os.ReadFile(stdin); err == nil {
			t.Errorf("at %d c copied the field too: %q", w, got)
		}
		m = pump(t, m, pressFor("y"))
		if options := copyRowsOf(m); len(options) != 4 || options[1] != "key: db" || options[2] != "kind: password" {
			t.Errorf("at %d y offers %q", w, options)
		}
	}
}

// copyRowsOf are the rows of the copy picker on screen, in order.
func copyRowsOf(m Model) []string {
	if m.pick == nil {
		return nil
	}
	var out []string
	for _, c := range m.pick.copies {
		out = append(out, c.label)
	}
	return out
}

// y on a record asks which of it: the record as JSON first, then each field that
// holds something, the ones its heading has and an exact value beside a rounded
// one among them, and none that is masked.
func TestYAsksWhatOfTheRecordToCopy(t *testing.T) {
	stdin := fakeClipboard(t)
	var ran []string
	m := recordOf(t, &ran, "relay.deploys", func() view.View { return relayMasked(6, "Commit", "Message") }, 80)
	open := pump(t, m, pressFor("y"))
	if open.mode != modePick {
		t.Fatalf("y on a record left the screen %v, want the copy picker", open.mode)
	}
	want := []string{"the record as JSON", "id: " + relayID(2), "service: notifications-dispatcher",
		"status: failed · health check timed out after 90s on 3 of 6 pods", "env: staging-eu"}
	got := copyRowsOf(open)
	if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("y offers %q, want them to begin %q", got, want)
	}
	for _, row := range got {
		if strings.HasPrefix(row, "commit") || strings.HasPrefix(row, "message") || strings.HasPrefix(row, "approver") ||
			strings.Contains(row, "hush") || strings.Contains(row, view.Mask) {
			t.Errorf("y offers %q, which is masked or empty", row)
		}
	}
	if screen := plain(open.View().Content); strings.Contains(screen, "hush") {
		t.Errorf("the picker shows a masked value:\n%s", screen)
	}
	choose := func(row string) (Model, string, string) { return copiedAs(t, m, stdin, row) }
	started := deployStarted.UTC().Format(time.RFC3339)
	for row, want := range map[string][2]string{
		"size (bytes): 50541363": {"50541363", "copied size"},
		"took (s): 252":          {"252", "copied took"},
		"started: " + started:    {started, "copied started"},
		"env: staging-eu":        {"staging-eu", "copied env"},
	} {
		after, program, terminal := choose(row)
		if program != want[0] || terminal != want[0] || after.flash != want[1] {
			t.Errorf("%q copied %q, sent the terminal %q and says %q; want %q and %q", row, program, terminal, after.flash, want[0], want[1])
		}
		if !after.recordKeyed() || after.row != 2 {
			t.Errorf("%q left the record: keyed %v on row %d", row, after.recordKeyed(), after.row)
		}
	}

	after, program, terminal := choose("the record as JSON")
	if program != terminal || after.flash != "copied the record as JSON" {
		t.Errorf("the record's JSON is %q on the clipboard and %q for the terminal (%s)", program, terminal, after.flash)
	}
	if strings.Contains(program, "hush") {
		t.Errorf("the record's JSON holds a masked value:\n%s", program)
	}
	// What -o json has for the row among its records.
	raw, err := view.MarshalIndent(view.Envelope{View: view.Redact(relayMasked(6, "Commit", "Message")), Records: true}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var listed struct{ Records []map[string]any }
	var record map[string]any
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(program), &record); err != nil {
		t.Fatalf("the record's JSON does not read back: %v\n%s", err, program)
	}
	if fmt.Sprint(record) != fmt.Sprint(listed.Records[2]) || record["Commit"] != view.Mask || record["Size"] != 50541363.0 {
		t.Errorf("the record's JSON is\n%v\nwant the row's of -o json\n%v", record, listed.Records[2])
	}
	if len(ran) > 0 {
		t.Errorf("copying ran %v", ran)
	}
}

// The copy picker gives a field one row, cut by what it is, and copies it whole:
// one long message wrapped in it would push every other field off a short pane.
func TestALongFieldTakesOneRowOfTheCopyPicker(t *testing.T) {
	stdin := fakeClipboard(t)
	long := strings.TrimSpace(strings.Repeat("retry the token refresh ", 60))
	list := func() view.View {
		t := relayDeploys(6)
		t.Rows[2][slices.IndexFunc(t.Columns, func(c view.Column) bool { return c.Name == "Message" })] = long
		return t
	}
	for _, w := range []int{160, 80} {
		var ran []string
		m := pump(t, recordOf(t, &ran, "relay.deploys", list, w), pressFor("y"))
		rows := copyRowsOf(m)
		screen := plain(m.View().Content)
		for _, row := range rows {
			if !strings.Contains(screen, row) {
				t.Errorf("at %d the picker does not have %q on one line:\n%s", w, row, screen)
			}
		}
		if w == 80 && !slices.Contains(rows, "image: …/relay/notifications-dispatcher@sha256:4f0c9e1d7a02") {
			t.Errorf("at %d an image is offered without the end that names it: %q", w, rows)
		}
		at := slices.IndexFunc(rows, func(row string) bool { return strings.HasPrefix(row, "message: ") })
		for range at {
			m = send(t, m, "down")
		}
		_ = os.Remove(stdin)
		_, cmd := m.fastSubmitPick()
		answers(cmd)
		if program, _ := os.ReadFile(stdin); string(program) != long {
			t.Errorf("at %d the message copied is %q", w, program)
		}
	}
}

// With the keys in the list y is the page's, record open or not.
func TestYInTheListCopiesWhatTheListShows(t *testing.T) {
	stdin := fakeClipboard(t)
	m := keysOn(t, deploysOn(t, 12, 160, 40), "space")
	after, program, _ := copiedBy(t, m, stdin, "y")
	if after.mode != modeResult || after.flash != "copied as JSON" || strings.Count(program, "registry.example.invalid") != 12 {
		t.Errorf("y in the list beside a record left the screen %v and says %q", after.mode, after.flash)
	}
}

// A generator's own copy is the value it declares; in the record of its answer
// c is the field's, and the bar teaches the key once.
func TestTheRecordOfAGeneratorCopiesTheFieldUnderTheCursor(t *testing.T) {
	stdin := fakeClipboard(t)
	m := keysOn(t, passwordOnScreen(t), "enter")
	if bar := barOf(m); !strings.Contains(bar, "c copy ") || strings.Contains(bar, "copy value") {
		t.Errorf("the bar over the record of a generated password teaches c as:\n%s", bar)
	}
	m = onField(t, m, "entropy")
	if _, program, _ := copiedBy(t, m, stdin, "c"); program != "94.2" {
		t.Errorf("c copied %q, want the field under the cursor", program)
	}
}

// What a generator made is on no page but this one, unmasked, and its own copy
// keeps it out of the terminal's stream. The record's copies of it do too.
func TestARecordOfAGeneratorNeverGoesThroughTheTerminal(t *testing.T) {
	const made = "qT8!vN2vX9!fL3jRb@Yz"
	stdin := fakeClipboard(t)
	m := keysOn(t, passwordOnScreen(t), "enter")
	for _, row := range []string{"password: " + made, "the record as JSON"} {
		if _, program, terminal := copiedAs(t, m, stdin, row); !strings.Contains(program, made) || terminal != "" {
			t.Errorf("%q copied %q and sent the terminal %q; want the program alone", row, program, terminal)
		}
	}
}
