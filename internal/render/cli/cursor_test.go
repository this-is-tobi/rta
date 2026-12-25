package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// view.Table.Page was in the contract, crossed the wire through pkg/sdk/wire,
// and was read by no surface — so a listing bounded at its limit came back
// looking exactly like a complete one.
//
// Same defect the csv branch already records for Total, one field along: a
// source of a thousand objects answering with two hundred is not wrong,
// answering with two hundred and saying nothing is. The continuation value is
// shown rather than merely flagged, because it is the argument somebody types
// next.

func bounded() view.Table {
	return view.Table{
		Columns: []view.Column{{Name: "key"}},
		Rows:    [][]string{{"obj-0001"}, {"obj-0002"}},
		Total:   2,
		Page:    &view.Cursor{Next: "obj-0002"},
	}
}

func TestPrettySaysAListingContinues(t *testing.T) {
	var out bytes.Buffer
	if err := Render(&out, bounded(), Options{Format: Pretty, NoColor: true, Width: 80}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "more rows after obj-0002") {
		t.Errorf("a bounded listing rendered as a complete one:\n%s", out.String())
	}
}

func TestCSVReportsAContinuationOnTheNotesChannel(t *testing.T) {
	var out, notes bytes.Buffer
	if err := Render(&out, bounded(), Options{Format: CSV, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notes.String(), "more rows after obj-0002") {
		t.Errorf("notes = %q, want the continuation reported", notes.String())
	}
	// The body stays pure csv, the same rule the row-count note follows.
	if strings.Contains(out.String(), "#") {
		t.Errorf("the note leaked into the csv body:\n%s", out.String())
	}
}

// What a table could not read is reported on the notes channel too.
//
// Pretty output prints a table's warnings under it and json, yaml and md
// carry them; csv wrote the rows and nothing else, so a listing missing the
// namespaces its credential may not read came out as the whole of a smaller
// one — the defect Warnings exists to prevent, in the format that is fed to
// another program.
func TestCSVReportsWhatATableCouldNotReadOnTheNotesChannel(t *testing.T) {
	partial := bounded()
	partial.Page = nil
	partial.Warnings = []view.Error{{Code: "kube.ns.forbidden", Message: "namespace prod could not be listed"}}
	var out, notes bytes.Buffer
	if err := Render(&out, partial, Options{Format: CSV, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notes.String(), "kube.ns.forbidden") || !strings.Contains(notes.String(), "namespace prod could not be listed") {
		t.Errorf("notes = %q, want the warning reported", notes.String())
	}
	if strings.Contains(out.String(), "#") || strings.Contains(out.String(), "forbidden") {
		t.Errorf("the warning leaked into the csv body:\n%s", out.String())
	}
}

// Every line of a note is marked as one, not only the first.
//
// A warning whose message ran to a second line — a driver's error quoted
// whole, a list of what could not be read — had "#" on its first line alone,
// so whatever reads the notes stream for its "#" lines took the rest as
// something else: a second message with no code, or data.
func TestAMultiLineWarningIsANoteOnEveryLine(t *testing.T) {
	partial := bounded()
	partial.Page = nil
	partial.Warnings = []view.Error{{Code: "kube.ns.forbidden", Message: "two namespaces could not be listed:\nprod\nstaging"}}
	var out, notes bytes.Buffer
	if err := Render(&out, partial, Options{Format: CSV, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(notes.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("notes = %q, want the warning's three lines", notes.String())
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "# ") {
			t.Errorf("note line %q is not marked as a note in %q", line, notes.String())
		}
	}
}

// A complete answer says nothing about continuing: a cursor on a finished
// listing sends somebody looking for data that is not there.
func TestACompleteListingSaysNothingAboutContinuing(t *testing.T) {
	whole := bounded()
	whole.Page = nil
	var out bytes.Buffer
	if err := Render(&out, whole, Options{Format: Pretty, NoColor: true, Width: 80}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "more rows") {
		t.Errorf("a complete listing claims there is more:\n%s", out.String())
	}
}

// Both facts fit on the one footer line: how much of the whole this is, and
// where to pick it up.
func TestTheRowCountAndTheContinuationShareTheFooter(t *testing.T) {
	page := bounded()
	page.Total = 744
	var out bytes.Buffer
	if err := Render(&out, page, Options{Format: Pretty, NoColor: true, Width: 80}); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	if !strings.Contains(body, "2 of 744 rows") || !strings.Contains(body, "more rows after obj-0002") {
		t.Errorf("the footer dropped one of the two facts:\n%s", body)
	}
}

// goingOn is a listing cut at its limit by a producer that knows there is more and
// not how much, as a git log of a long history is.
func goingOn() view.Table {
	t := bounded()
	t.Total, t.Page, t.More = 0, nil, true
	return t
}

// Every format says that such a listing goes on: a program by the field, and a person,
// a script reading csv and a report in words.
func TestEveryFormatSaysAnUncountedListingGoesOn(t *testing.T) {
	render := func(tbl view.Table, opts Options) (body, notes string) {
		var out, said bytes.Buffer
		opts.Notes, opts.NoColor, opts.Width = &said, true, 80
		if err := Render(&out, tbl, opts); err != nil {
			t.Fatal(err)
		}
		return out.String(), said.String()
	}
	whole := goingOn()
	whole.More = false

	const goesOn = "more rows, not counted"
	if body, _ := render(goingOn(), Options{Format: Pretty}); !strings.Contains(body, "\n"+goesOn) {
		t.Errorf("pretty output reads as the whole of a list:\n%s", body)
	}
	if body, notes := render(goingOn(), Options{Format: CSV}); !strings.Contains(notes, "# "+goesOn) || strings.Contains(body, goesOn) {
		t.Errorf("csv says %q beside:\n%s", notes, body)
	}
	for name, tbl := range map[string]view.Table{"one that says it goes on": goingOn(), "one that says where it stopped": bounded()} {
		if body, _ := render(tbl, Options{Format: Markdown}); !strings.Contains(body, "_Showing 2 rows; there are more, not counted._") {
			t.Errorf("%s: a report reads as the whole of a list:\n%s", name, body)
		}
	}
	if body, _ := render(goingOn(), Options{Format: JSON}); !strings.Contains(body, `"more": true`) || strings.Contains(body, `"total"`) {
		t.Errorf("json does not say there is more, or counts it:\n%s", body)
	}
	for _, f := range []Format{Pretty, CSV, Markdown, JSON} {
		if body, notes := render(whole, Options{Format: f}); strings.Contains(body+notes, "more") {
			t.Errorf("%s says there is more of a list that has none:\n%s%s", f, body, notes)
		}
	}
}

// What was counted is still said, and where a call left off says more than that there is
// more: it is what to give the next one.
func TestAnUncountedListingSaysWhatItDoesKnow(t *testing.T) {
	counted := goingOn()
	counted.Total = 40
	at := goingOn()
	at.Page = &view.Cursor{Next: "obj-0002"}
	for want, tbl := range map[string]view.Table{
		"\n2 of 40 rows · more rows, not counted\n": counted,
		"\nmore rows after obj-0002\n":              at,
	} {
		var out bytes.Buffer
		if err := Render(&out, tbl, Options{Format: Pretty, NoColor: true, Width: 80}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("the foot is not %q:\n%s", want, out.String())
		}
	}
}

// A tile is a look at the first rows, and its room is theirs: git.log's is of the newest
// commits, under which that there are older ones is news to nobody.
func TestATileDoesNotSpendALineOnAnUncountedListing(t *testing.T) {
	opts := Options{Format: Pretty, NoColor: true, Width: 40, Tile: true}
	drawing, err := Draw(goingOn(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(drawing.Text, "more rows") {
		t.Errorf("a tile says:\n%s", drawing.Text)
	}
}
