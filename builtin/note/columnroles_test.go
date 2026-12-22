package note

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/view"
)

// narrow draws v the way a terminal this wide would, with no colour.
func narrow(t *testing.T, v view.View, width int) string {
	t.Helper()
	var out bytes.Buffer
	if err := cli.Render(&out, v, cli.Options{Format: cli.Pretty, NoColor: true, Width: width}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// A note is read by its words and keyed by its number. Left to the first
// column, a block drawn for a narrow terminal was headed "id 1" and the words
// were a field beneath it; the number now follows the words, on every list a
// note is drawn in.
func TestEveryNoteListIsHeadedByTheNoteAndFollowedByItsNumber(t *testing.T) {
	setup(t)
	text(t, runAdd, map[string]any{"title": "renew the registrar", "body": "it lapses at the end of the month", "tag": []string{"ops", "money"}}, false)
	text(t, runAdd, map[string]any{"title": "pay the invoice", "parent": 1}, false)
	text(t, runAdd, map[string]any{"title": "ring the bank", "body": "settle #1 before friday"}, false)

	for name, c := range map[string]struct {
		v     view.View
		width int
		want  string
	}{
		// A note with sub-notes says how many are done in the cell itself.
		"list":       {table(t, runList, map[string]any{"detail": true, "all": true}), 44, "renew the registrar (0/1) · 1"},
		"search":     {table(t, runSearch, map[string]any{"query": "registrar"}), 30, "renew the registrar · 1"},
		"sub-notes":  {section(t, show(t, 1), "sub-notes"), 22, "pay the invoice · 2"},
		"references": {section(t, show(t, 3), "references"), 30, "renew the registrar · 1"},
	} {
		out := narrow(t, c.v, c.width)
		if !strings.Contains(out, c.want) {
			t.Errorf("%s: no block is headed %q:\n%s", name, c.want, out)
		}
		if strings.Contains(out, "id 1") || strings.Contains(out, "id 2") || strings.Contains(out, "id 3") {
			t.Errorf("%s: a block is still headed by its number:\n%s", name, out)
		}
	}
}

// When a note was written is what a narrow list can do without: its number is
// what `rta note show 1` is given, and when it is due is what a list of notes is
// scanned for.
func TestANarrowListGivesUpWhenANoteWasWrittenFirst(t *testing.T) {
	setup(t)
	text(t, runAdd, map[string]any{"title": "call the dentist about the appointment", "due": "today"}, false)
	text(t, runAdd, map[string]any{"title": "buy oat milk and coffee beans for the week"}, false)

	list := table(t, runList, nil)
	out := narrow(t, list, 66)
	head, _, _ := strings.Cut(out, "\n")
	if want := "ID STATUS DUE NOTE"; strings.Join(strings.Fields(head), " ") != want {
		t.Errorf("the list is headed %q, want %q:\n%s", head, want, out)
	}
	// Read off the list, which says "today" of the first note only until midnight.
	at := slices.IndexFunc(list.Columns, func(c view.Column) bool { return c.Name == "Due" })
	if due := list.Rows[0][at]; due == "" || !strings.Contains(out, due) {
		t.Errorf("the day it is due was cut, want %q whole:\n%s", due, out)
	}
	if !strings.Contains(out, "1 column hidden to fit: Created") {
		t.Errorf("the list does not say what it left out:\n%s", out)
	}
}
