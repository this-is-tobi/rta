// Package viewtest makes the answers a test of a drawing is walked through: a
// table, or a page of several, that is another at each seed and the same one for
// the same seed.
//
// For a rule that holds of every table there is, such as that a row drawn again is
// the row that was drawn. A table written for a test holds what its author thought
// of, and what breaks such a rule is what nobody did: a cell that ends on a line
// break, in the last row, in a column that wraps.
//
// Both the command line's renderer and the TUI over it are held to such a rule, by
// tests in packages of their own, which is why this is one.
package viewtest

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Rand is the source of the answers of seed.
func Rand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // the answers of a test, which have to be the same ones each time
}

// one is a value of from, and often reports whether something that happens once in
// n times does.
func one[T any](r *rand.Rand, from []T) T { return from[r.IntN(len(from))] }
func often(r *rand.Rand, n int) bool      { return r.IntN(n) == 0 }

// Characters that are drawn wider than one cell or in none, and ones a terminal
// acts on, by their numbers: written as themselves, nobody would see them here.
var (
	wide = []string{
		string([]rune{0x65e5, 0x672c, 0x8a9e}), string([]rune{0x1f469, 0x200d, 0x1f4bb}), string([]rune{'e', 0x0301}),
	}
	hidden = []string{
		string(rune(0x200b)), string(rune(0x202e)), string(rune(0x2011)), string(rune(0x1b)) + "[31m", "\t", "\r",
	}
	words = []string{
		"purge", "the", "staging", "queue", "of", "orbit-api", "waits", "for", "an", "answer", "36.0", "GiB", "and", "a",
		"deploy-orbit-api-eu-west-1-canary", "https://osv.dev/vulnerability/GHSA-35jh-r3h4-6jhm", "no", "session",
	}
)

// sentence is up to most words, on more than one line now and then.
func sentence(r *rand.Rand, most int) string {
	var b strings.Builder
	for range 1 + r.IntN(most) {
		b.WriteString(one(r, words))
		switch {
		case often(r, 25):
			b.WriteString(one(r, wide))
		case often(r, 40):
			b.WriteString(one(r, hidden))
		}
		if often(r, 15) {
			b.WriteString("\n")
		} else {
			b.WriteString(" ")
		}
	}
	if often(r, 4) {
		return b.String()
	}
	return strings.TrimSpace(b.String())
}

// columns are the columns a table is made of: what each holds, and a value of it.
// The names, the paths and the ids are alike but for one part, because a column
// rows are told apart by is cut with an eye on every value in it.
var columns = []struct {
	column view.Column
	value  func(r *rand.Rand) string
}{
	{view.Column{Name: "Name", Kind: view.KindName}, func(r *rand.Rand) string {
		return fmt.Sprintf("deploy-%s-eu-west-%d-canary", one(r, []string{"orbit-api", "orbit", "relay"}), r.IntN(9))
	}},
	{view.Column{Name: "Path"}, func(r *rand.Rand) string {
		return fmt.Sprintf("platform/services/%s/internal/v%d/session_handler_test.go", one(r, words[:6]), r.IntN(4))
	}},
	{view.Column{Name: "ID", Role: view.RoleID}, func(r *rand.Rand) string {
		return fmt.Sprintf("dep_01JF%06dZXK000%dXA", r.IntN(4), r.IntN(10))
	}},
	{view.Column{Name: "No", Kind: view.KindNumber, Role: view.RoleID}, func(r *rand.Rand) string { return fmt.Sprint(r.IntN(2000)) }},
	{view.Column{Name: "Task"}, func(r *rand.Rand) string { return sentence(r, 4) }},
	{view.Column{Name: "Note"}, func(r *rand.Rand) string { return sentence(r, 30) }},
	{view.Column{Name: "Grants", Whole: true}, func(r *rand.Rand) string { return sentence(r, 12) }},
	{view.Column{Name: "Status", Kind: view.KindStatus}, func(r *rand.Rand) string {
		return one(r, []string{
			"ok", "fail", "WARN soon · Oct 31", "refused: the host did not answer in the ten seconds it was given", "closed",
			"could not be read\nno session",
		})
	}},
	{view.Column{Name: "CPU", Kind: view.KindUsage}, func(r *rand.Rand) string {
		return one(r, []string{"7%", "43%", "88%", "100%", "-"})
	}},
	{view.Column{Name: "Memory", Kind: view.KindUsage}, func(r *rand.Rand) string { return fmt.Sprintf("%d%%", r.IntN(130)) }},
	{view.Column{Name: "Size", Kind: view.KindBytes}, func(r *rand.Rand) string { return fmt.Sprintf("%d.%d GiB", r.IntN(900), r.IntN(10)) }},
	{view.Column{Name: "Age", Kind: view.KindDuration}, func(r *rand.Rand) string { return fmt.Sprintf("%dd", r.IntN(400)) }},
	{view.Column{Name: "Seen", Kind: view.KindTimestamp}, func(r *rand.Rand) string { return fmt.Sprintf("2026-10-%02d 11:04", 1+r.IntN(28)) }},
	{view.Column{Name: "Owner"}, func(*rand.Rand) string { return "" }},
	{view.Column{Name: "Secret"}, func(*rand.Rand) string { return "hunter2-and-more-than-that" }},
}

// Table is a table of up to most rows, and of none now and then.
func Table(r *rand.Rand, most int) view.Table {
	kinds := r.Perm(len(columns))[:1+r.IntN(8)]
	t := view.Table{Empty: "nothing is stored yet"}
	title := -1
	if often(r, 3) {
		title = r.IntN(len(kinds))
	}
	for i, k := range kinds {
		c := columns[k].column
		if often(r, 3) {
			c.Priority = 1 + r.IntN(3)
		}
		if i == title {
			c.Role = view.RoleTitle
		}
		t.Columns = append(t.Columns, c)
		if c.Name == "Secret" {
			t.Redacted = append(t.Redacted, c.Name)
		}
	}
	rows := 1 + r.IntN(max(most, 1))
	if often(r, 25) {
		rows = 0
	}
	graded := slices.IndexFunc(t.Columns, func(c view.Column) bool { return c.Kind == view.KindStatus })
	for range rows {
		row := make([]string, len(kinds))
		for i, k := range kinds {
			if row[i] = columns[k].value(r); often(r, 12) {
				row[i] = one(r, []string{"", "—"})
			}
		}
		if often(r, 20) {
			row = row[:1+r.IntN(len(row))]
		}
		t.Rows = append(t.Rows, row)
		var values []string
		if graded >= 0 && often(r, 3) {
			values = make([]string, len(kinds))
			values[graded] = one(r, []string{"ok", "fail", "warn"})
		}
		t.Values = append(t.Values, values)
	}
	if often(r, 3) {
		t.Total = rows + r.IntN(400)
	}
	if often(r, 4) {
		t.Page = &view.Cursor{Next: "obj-0002"}
	}
	if often(r, 4) {
		t.Warnings = []view.Error{{Code: "demo.partial", Message: sentence(r, 20), Hint: "ask again"}}
	}
	return t
}

// PNG is a picture of w by h pixels as a file holds it, no two of its corners alike and
// no pixel like the one beside it, so that a picture drawn turned, mirrored, cut or not
// at all is another one, and a file of it is about as heavy as one can be.
func PNG(w, h int) []byte {
	r := Rand(1)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: byte(x * 200 / w), G: byte(y * 200 / h), B: byte(r.IntN(50)), A: 255, //nolint:gosec // under 200
			})
		}
	}
	var b bytes.Buffer
	// Not packed tighter: that is most of what a picture costs a test, and noise gives nothing for it.
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// Answer is a table, or a page of several among sections of other kinds: some of
// them under one key, some in a page of their own.
func Answer(r *rand.Rand, most int) view.View {
	if often(r, 2) {
		return Table(r, most)
	}
	var page view.Sections
	for i := range 1 + r.IntN(4) {
		s := view.Section{Title: fmt.Sprintf("Section %d", i)}
		switch r.IntN(7) {
		case 0:
			body := sentence(r, 40)
			s.View = view.Text{Body: body}
			// By what the text came out as and not by r, whose next answers are the
			// ones a test counts its steps over.
			if n := len(body); n%2 == 0 {
				s.View = view.Image{Data: PNG(1+n%300, 1+n%200), Alt: body}
			}
		case 1:
			s.View = view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: sentence(r, 6)}, {Key: "state", Value: "ok"}}}
		case 2:
			s.View = view.Sections{Items: []view.Section{{Title: "Inner", View: Table(r, most)}}}
		default:
			s.View = Table(r, most)
		}
		if often(r, 5) {
			s.ID = "rows"
		}
		page.Items = append(page.Items, s)
	}
	if often(r, 4) {
		page.Warnings = []view.Error{{Code: "demo.partial", Message: "a section is missing"}}
	}
	return page
}

// Tree is a tree of a few levels, some of its nodes with a detail and some with a name
// a key would open them by.
func Tree(r *rand.Rand) view.Tree {
	var nodes func(depth int) []view.Node
	nodes = func(depth int) []view.Node {
		out := make([]view.Node, 0, 4)
		for range r.IntN(4) {
			n := view.Node{Label: sentence(r, 4)}
			if r.IntN(2) == 0 {
				n.Detail = sentence(r, 12)
			}
			if often(r, 3) {
				n.Ref = fmt.Sprintf("node-%d", r.IntN(1000))
			}
			if depth > 0 {
				n.Children = nodes(depth - 1)
			}
			out = append(out, n)
		}
		return out
	}
	return view.Tree{Roots: append(nodes(3), view.Node{Label: "root", Children: nodes(2)})}
}
