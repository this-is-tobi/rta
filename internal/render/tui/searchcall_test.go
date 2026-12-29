package tui

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// searched types query into the dashboard's search bar and presses enter.
func searched(t *testing.T, query string) Model {
	t.Helper()
	m, _ := realModel(t, 120, 40)
	m = press(t, m, "/")
	m.query = query
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return next.(Model)
}

// The hints on this screen write a call as `grant.allow target=sys.ps
// ttl=15m`, and typed into the bar that way it found grant.allow and opened its
// form empty. The words find the capability; what the call states fills its
// boxes, for the person to read and send.
func TestACallTypedIntoTheSearchBarFillsItsForm(t *testing.T) {
	m := searched(t, "grant.allow target=sys.ps ttl=15m")
	if m.form == nil || m.current.ID != "grant.allow" {
		t.Fatalf("enter opened %v on %q, want grant.allow's form", m.mode, m.current.ID)
	}
	for name, want := range map[string]string{"target": "sys.ps", "ttl": "15m"} {
		got := "(no such box)"
		if b, ok := m.form.bindings[name]; ok {
			got = *b
		}
		if got != want {
			t.Errorf("the %s box holds %q, want %q", name, got, want)
		}
	}
}

// A hint's placeholder is left for the form to ask, an input the capability
// does not have is refused with the bar left open on it, and a secret is never
// taken from the bar, which shows what is typed into it.
func TestACallTypedIntoTheSearchBarIsHeldToItsInputs(t *testing.T) {
	m := searched(t, "grant.allow target=<capability> ttl=1h")
	if m.form == nil || *m.form.bindings["target"] != "" || *m.form.bindings["ttl"] != "1h" {
		t.Errorf("a placeholder was typed into the box, or the rest was dropped")
	}
	for query, want := range map[string]string{
		"grant.allow nonsense=1":     `grant.allow has no input "nonsense"`,
		"kv.set key=db value=s3cret": "value is a secret",
	} {
		m := searched(t, query)
		if m.form != nil || !m.searchEditing || !strings.Contains(m.flashBad, want) {
			t.Errorf("%q: form %v, bar open %v, refusal %q — want the bar kept with %q",
				query, m.form != nil, m.searchEditing, m.flashBad, want)
		}
	}
}

// A hint spells a value holding a space in quotes, and a switch as its bare
// name, and neither was read back: `key="my key"` filled the box with `"my`,
// and `lock.add all`, a call rta hands on, opened its form with nobody locked.
// A value typed without the quotes lost every word after its first. Nothing
// typed is dropped: a word is a value's, a switch, or refused.
func TestEveryWordOfATypedCallIsRead(t *testing.T) {
	for _, c := range []struct {
		query string
		want  map[string]string
	}{
		{`note.add title="buy milk" body=x`, map[string]string{"title": "buy milk", "body": "x"}},
		{`note.add title='buy milk'`, map[string]string{"title": "buy milk"}},
		{`note.add title=buy milk due=tomorrow`, map[string]string{"title": "buy milk", "due": "tomorrow"}},
		{`note.add title="say \"hi\" now"`, map[string]string{"title": `say "hi" now`}},
		{`note.add title=milk todo`, map[string]string{"title": "milk", "todo": "true"}},
		{`note.add title=write todo list`, map[string]string{"title": "write todo list"}},
		{`note.add title="todo"`, map[string]string{"title": "todo"}},
		{`note.add "todo"`, map[string]string{"title": "todo", "todo": "false"}},
		{`note.add title=x tag="a b",c`, map[string]string{"tag": "a b, c"}},
		{`note.add title="buy mi`, map[string]string{"title": `"buy mi`}},
		{`note.add title='tis the season`, map[string]string{"title": "'tis the season"}},
		{`lock.add all`, map[string]string{"all": "true", "name": ""}},
		{`kv.get db/password`, map[string]string{"key": "db/password"}},
		{`note.add buy milk`, map[string]string{"title": "buy milk"}},
		{`net.probe example.com 443`, map[string]string{"host": "example.com", "port": "443"}},
		{`http.get https://example.com/?page=2`, map[string]string{"url": "https://example.com/?page=2"}},
	} {
		m := searched(t, c.query)
		for name, want := range c.want {
			got := "(no form)"
			if m.form != nil {
				got = boxOf(m, name)
				if on := m.form.bools[name]; on != nil {
					got = strconv.FormatBool(*on)
				}
			}
			if got != want {
				t.Errorf("%s: the %s box holds %q, want %q (refused: %q)", c.query, name, got, want, m.flashBad)
			}
		}
	}
}

// What an input cannot hold is refused where it is typed, in the words the
// form refuses it with: `parent=abc` opened the form on note 0. A word no
// input takes is refused too, and names itself in quotes, since "no input
// text" reads as a call that lacks one.
func TestATypedCallIsRefusedForWhatItsInputsCannotHold(t *testing.T) {
	for query, want := range map[string]string{
		"note.add title=x parent=abc":    "parent: must be an integer",
		"note.add title=x text=milk":     `note.add has no input "text"`,
		"gen.password symbols 30":        `gen.password takes no "30"`,
		`note.add title="a b" c`:         "title ends at its closing quote",
		"sys.ps limit=0":                 "limit: must be",
		"net.dns name=a.example todo=":   `net.dns has no input "todo"`,
		"note.add title=x todo=perhaps":  "todo is a yes or a no",
		"kv.set db/password value=a b c": "value is a secret",
	} {
		m := searched(t, query)
		if m.form != nil || !m.searchEditing || !strings.Contains(m.flashBad, want) {
			t.Errorf("%q: form %v, bar open %v, refusal %q — want the bar kept with %q",
				query, m.form != nil, m.searchEditing, m.flashBad, want)
		}
	}
}

// The list of commands reads a call as the bar does, and masks every word of a
// secret: the words after the first are its value too.
func TestTheCommandListReadsATypedCallTheSameWay(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	open := typed(t, openList(t, m), `note.add title=buy milk todo`)
	if shown := plain(open.View().Content); !strings.Contains(shown, "title=buy milk · todo") {
		t.Errorf("the entry does not say what the call states:\n%s", shown)
	}
	open = typed(t, openList(t, m), `kv.set key=db value=horse battery staple`)
	row := ""
	for _, l := range strings.Split(plain(open.View().Content), "\n") {
		if strings.Contains(l, "kv.set") && !strings.Contains(l, "›") {
			row = l
		}
	}
	if !strings.Contains(row, "key=db") || strings.Contains(row, "battery") || strings.Contains(row, "staple") {
		t.Errorf("the row shows a secret's words, or lost the key: %q", row)
	}
}
