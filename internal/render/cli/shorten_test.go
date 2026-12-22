package cli

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// An id is cut in the middle, because the end is what tells two of them apart:
// two ULIDs minted in the same millisecond share their first twenty cells, and
// two digests of one family share their algorithm. The tail is six cells, or
// less where there is less room, and the head takes the rest.
func TestAnIdIsCutInTheMiddleAndKeepsBothEnds(t *testing.T) {
	const digest = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{"dep_01JFZK3Q8F7M2N4P6R8T0V1000XA", 15, "dep_01JF…1000XA"},
		{digest, 19, "sha256:9f86d…f00a08"},
		{digest, 20, "sha256:9f86d0…f00a08"},
		{"dep_01JFZK3Q8F7M2N4P6R8T0V1000XA", 9, "dep_…00XA"},
		{"dep_01JFZK3Q8F7M2N4P6R8T0V1000XA", 33, "dep_01JFZK3Q8F7M2N4P6R8T0V1000XA"},
	} {
		if got := Shorten(tc.s, tc.n, ShapeMiddle, false); got != tc.want {
			t.Errorf("Shorten(%q, %d, middle) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

// A path keeps its root and its first directory, which say where it is, and as
// many whole directories from its end as fit, which say what it is: a file is
// told from its neighbours by its name and the directory it is in. Where not even
// the last name fits beside the head, the head goes, and where the name alone is
// too long it is cut in the middle, keeping its extension, since the extension
// is how a reader knows what kind of file it is.
func TestAPathKeepsItsRootItsFirstDirectoryAndItsEnd(t *testing.T) {
	const deep = "/Users/ada/work/platform/services/orbit-api/internal/handlers/v2/session_handler_00_test.go"
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{deep, 40, "/Users/…/v2/session_handler_00_test.go"},
		{deep, 30, "…/session_handler_00_test.go"},
		{deep, 20, "…/session_h…_test.go"},
		// Room for more of the end than the name, and none for the head.
		{deep, 34, "…/v2/session_handler_00_test.go"},
		{deep, 92, deep},
		{"~/work/platform/services/orbit-api/README.md", 28, "~/work/…/orbit-api/README.md"},
		{"./services/orbit-api/internal/handlers/v2/routes.go", 30, "./services/…/v2/routes.go"},
		{"../shared/lib/ingress/routes/v2/routes.go", 30, "../shared/…/v2/routes.go"},
		{"var/lib/postgresql/17/main/pg_wal/", 24, "var/…/17/main/pg_wal/"},
		{"/var/lib/postgresql/17/main/pg_wal/000000010000001600000002D", 24, "…/00000001000…600000002D"},
		{"billing/db-password-for-the-replica", 20, "…/db-passwo…-replica"},
		// However many slashes it ends in, the name is what is in front of them.
		{"prod/fixtures/db-password-of-main//", 30, "prod/…/db-password-of-main//"},
		{"prod/fixtures/db-password-of-main//", 20, "…/db-passwo…f-main//"},
	} {
		got := Shorten(tc.s, tc.n, ShapePath, false)
		if got != tc.want {
			t.Errorf("Shorten(%q, %d, path) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

// A URL is read from its host and its end. The scheme says nothing a reader
// does not know, so it goes first; then the middle of the path goes, as a
// path's does; and the query, which is long and the least of what names a page,
// is left for a mark that there was one.
func TestAURLDropsItsSchemeThenTheMiddleOfItsPathThenItsQuery(t *testing.T) {
	const pipeline = "https://ci.example.invalid/platform/orbit-api/-/pipelines/48213?ref=main"
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{pipeline, 30, "ci.example.invalid/…/48213?…"},
		{pipeline, 72, pipeline},
		{pipeline, 66, "ci.example.invalid/platform/orbit-api/-/pipelines/48213?ref=main"},
		{pipeline, 57, "ci.example.invalid/platform/orbit-api/-/pipelines/48213?…"},
		{pipeline, 56, "ci.example.invalid/…/orbit-api/-/pipelines/48213?…"},
		{pipeline, 38, "ci.example.invalid/…/pipelines/48213?…"},
		{"https://example.invalid/a/b#section-with-a-long-name", 22, "example.invalid/a/b#…"},
	} {
		got := Shorten(tc.s, tc.n, ShapeURL, false)
		if got != tc.want {
			t.Errorf("Shorten(%q, %d, url) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

// A layout cuts a cell at one width after another, and a cell of a thousand figures
// is one a plugin can send: what a cut costs grows with the cell and not with its
// square. It is held against measuring the cell once, which pays what the machine
// and its instrumentation cost as the cut does. Reading the cell over again for each
// of its phrases, or its words, costs thousands of times that.
func TestAGradedCellIsReadOnceToBeCut(t *testing.T) {
	for name, cell := range map[string]string{
		"of many phrases":               "ok · " + strings.Repeat("up: é, on (it — so) · ", 4000),
		"of phrases parted by one mark": "ok" + strings.Repeat(" · a", 60000),
		"of one with only figures":      "ok · " + strings.Repeat("1234 ", 16000),
		"of figures wider than ASCII":   "ok é · " + strings.Repeat("1234 ", 16000),
	} {
		start := time.Now()
		wide := lipgloss.Width(cell)
		measured := time.Since(start)
		start = time.Now()
		if got := lipgloss.Width(Shorten(cell, wide-1, ShapeVerdict, false)); got >= wide {
			t.Errorf("a cell %s: %d cells of %d", name, got, wide-1)
		}
		if cut := time.Since(start); cut > 50*measured+time.Second {
			t.Errorf("a cell %s took %v to cut, against %v to measure", name, cut, measured)
		}
	}
}

// Whoever reads a URL reads who it goes to, and a path is written by whoever wrote
// the link: one that ends on another host's name, or goes through a directory of
// that name, was cut to `…/api.github.com-repos-…` where its last name left no
// room for the host, and read as a page of that one. The host is what is given up
// last, whole while it fits, and the name it ends on goes first.
func TestAURLIsNeverCutToWhatFollowsItsHost(t *testing.T) {
	const (
		decoy = "https://collect.evil.example/x/api.github.com-repos-this-is-tobi-rta-issues"
		flat  = "https://collect.evil.example/api.github.com-repos-this-is-tobi-rta-issues?page=2"
	)
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{decoy, 60, "collect.evil.example/…/api.github.com-rep…is-tobi-rta-issues"},
		{decoy, 33, "collect.evil.example/…/api.g…sues"},
		{decoy, 32, "collect.evil.example/…"},
		{decoy, 22, "collect.evil.example/…"},
		{decoy, 21, "collect.e…l.example/…"},
		{decoy, 12, "colle…mple/…"},
		{decoy, 4, "co…e"},
		{flat, 33, "collect.evil.example/api.gi…ues?…"},
		{flat, 30, "collect.evil.example/…"},
		// Shown quoted for a character in it nobody would see, which leaves it a URL.
		{`"https://collect.evil.example/x/api.github.com/repos\u200b"`, 48, `"collect.evil.example/…/repos\u200b"`},
		{`"https://collect.evil.example/x/api.github.com/repos\u200b"`, 30, `"collect.evil.example/…`},
	} {
		if got := ShapeOf(view.Column{}, tc.s); got != ShapeURL {
			t.Errorf("%q is not cut as a URL but as %v", tc.s, got)
		}
		got := Shorten(tc.s, tc.n, ShapeURL, false)
		if got != tc.want {
			t.Errorf("Shorten(%q, %d, url) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

// Prose is cut where a word ends, and says so. A cut inside a word leaves a
// fragment that reads as something else, the "3" of "36.0 GiB", and a figure cut
// from its unit, "1…" of "1 hour ago", is a count of nothing: the cut goes back
// to the word before it. A value of one long word is cut where it has to be.
func TestProseIsCutAtAWordAndNeverLeavesAFigureWithoutItsUnit(t *testing.T) {
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{"fix(api): retry the upstream token refresh on 503", 30, "fix(api): retry the upstream…"},
		{"note.rm refused, 1 hour ago", 20, "note.rm refused…"},
		{"warn — pressure, 28.1 of 36.0 GiB", 22, "warn — pressure…"},
		{"ok — 42% of 926.4 GiB on the data volume", 22, "ok — 42% of 926.4 GiB…"},
		{"ZZ0123456789abcdefghij0123456789", 12, "ZZ012345678…"},
	} {
		if got := Shorten(tc.s, tc.n, ShapeEnd, false); got != tc.want {
			t.Errorf("Shorten(%q, %d, end) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

// A verdict is what a graded cell opens with, and what follows it is what gives
// way: a phrase at a time, since half of one reads as another ("WARN toda",
// "refused · no"), and never into the first word, since "refus…" is a verdict
// nobody can read and the colour the cell is drawn in is the colour of the word
// that is left. A reason of a sentence is not a phrase to keep whole or drop: it
// is cut where a word of it ends.
func TestAGradedCellKeepsAPhraseWholeOrDropsIt(t *testing.T) {
	const (
		refused = "refused · bad argument"
		due     = "WARN today · Dec 22"
		dead    = "ERROR: connecting to localhost:18445: dial tcp: refused"
		pages   = "warn — pressure, 28.1 of 36.0 GiB"
	)
	for _, tc := range []struct {
		cell string
		n    int
		want string
	}{
		{refused, 30, refused},
		{refused, 21, "refused…"},
		{refused, 12, "refused…"},
		{refused, 8, "refused…"},
		{refused, 7, "refused"},
		{refused, 6, "refus…"},
		{due, 18, "WARN today…"},
		{due, 11, "WARN today…"},
		{due, 10, "WARN…"},
		{due, 4, "WARN"},
		{pages, 32, "warn — pressure…"},
		{pages, 15, "warn…"},
		{"could not be read — a namespaced token", 20, "could not be read…"},
		{dead, 40, "ERROR: connecting to localhost:18445…"},
		{dead, 30, "ERROR: connecting to…"},
		{dead, 18, "ERROR: connecting…"},
		{dead, 17, "ERROR:…"},
		{"waiting for the previous deployment to finish", 24, "waiting for the…"},
		// A figure is not left without its unit.
		{"ok — kept for the last 30 days of the retention window", 26, "ok — kept for the last…"},
	} {
		if got := Shorten(tc.cell, tc.n, ShapeVerdict, false); got != tc.want {
			t.Errorf("Shorten(%q, %d, verdict) = %q, want %q", tc.cell, tc.n, got, tc.want)
		}
	}
}

// A figure is a shape of its own so that a layout can tell which columns to
// give their natural width, and a layout that has no room left is still held to
// its widths: the cell is cut, as prose, rather than left to push the next one.
func TestAFigureThatHasToBeCutIsCutAsProseIs(t *testing.T) {
	if got := Shorten("12.4 GiB", 8, ShapeWhole, false); got != "12.4 GiB" {
		t.Errorf("a figure that fits was cut: %q", got)
	}
	if got := Shorten("12.4 GiB of 36.0 GiB", 12, ShapeWhole, false); got != "12.4 GiB of…" {
		t.Errorf("a figure that had to be cut was not cut like prose: %q", got)
	}
}

// The ellipsis is drawn with the characters the terminal can show, and what it
// costs is charged to the room: "..." takes three cells, and a cut that left
// the width over would push the next column along.
func TestTheAsciiEllipsisIsChargedToTheRoom(t *testing.T) {
	const deep = "/Users/ada/work/platform/services/orbit-api/internal/handlers/v2/session_handler_00_test.go"
	for _, tc := range []struct {
		s     string
		n     int
		shape Shape
		want  string
	}{
		{"dep_01JFZK3Q8F7M2N4P6R8T0V1000XA", 15, ShapeMiddle, "dep_01...1000XA"},
		{deep, 40, ShapePath, "/Users/.../v2/session_handler_00_test.go"},
		{deep, 20, ShapePath, ".../session...est.go"},
		{"https://ci.example.invalid/platform/orbit-api/-/pipelines/48213?ref=main", 34, ShapeURL, "ci.example.invalid/.../48213?..."},
		{"fix(api): retry the upstream token refresh on 503", 30, ShapeEnd, "fix(api): retry the..."},
		{"refused · bad argument", 21, ShapeVerdict, "refused..."},
	} {
		got := Shorten(tc.s, tc.n, tc.shape, true)
		if got != tc.want || lipgloss.Width(got) > tc.n {
			t.Errorf("Shorten(%q, %d, %d, ascii) = %q (%d cells), want %q", tc.s, tc.n, tc.shape, got, lipgloss.Width(got), tc.want)
		}
	}
}

// Whatever the shape, a value is cut to the room it is given and not a cell
// over, whatever the room is and whichever characters the terminal draws the
// ellipsis with; and a value that fits is handed back as it came.
func TestAShortenedValueNeverOverflowsItsRoom(t *testing.T) {
	values := []string{
		"/Users/ada/work/platform/services/orbit-api/internal/handlers/v2/session_handler_00_test.go",
		"/usr/bin/x",
		"~/a",
		"/var/lib/postgresql/17/main/pg_wal/",
		"https://ci.example.invalid/platform/orbit-api/-/pipelines/48213?ref=main",
		"https://example.invalid",
		"dep_01JFZK3Q8F7M2N4P6R8T0V1000XA",
		"refused · bad argument for the upstream",
		"fix(api): retry the upstream token refresh on 503",
		"日本語のテキストが長い場合の切り詰め",
		"/データ/とても/長い/パス/ファイル名のテスト.txt",
	}
	for _, ascii := range []bool{false, true} {
		for _, shape := range []Shape{ShapeEnd, ShapeMiddle, ShapePath, ShapeURL, ShapeVerdict, ShapeWhole} {
			for _, s := range values {
				whole := lipgloss.Width(s)
				for n := 0; n <= whole+2; n++ {
					got := Shorten(s, n, shape, ascii)
					if w := lipgloss.Width(got); w > n {
						t.Errorf("Shorten(%q, %d, %d, ascii=%v) = %q is %d cells", s, n, shape, ascii, got, w)
					}
					if n >= whole && got != s {
						t.Errorf("Shorten(%q, %d, %d, ascii=%v) = %q, a value that fits was changed", s, n, shape, ascii, got)
					}
					// A URL that loses only its scheme is not marked: the scheme says
					// nothing a reader needs, and a mark would cost cells for it.
					if n >= 6 && n < whole && shape != ShapeVerdict && shape != ShapeURL && !strings.Contains(got, glyphsFor(ascii).ellipsis) {
						t.Errorf("Shorten(%q, %d, %d, ascii=%v) = %q was cut and does not say so", s, n, shape, ascii, got)
					}
				}
			}
		}
	}
}

// What a cell is cut like follows what it holds, and where a column says what
// its cells are, from that. Nothing a reader cannot be sure of is a path: "a
// phrase with a / in it" is prose and is cut as prose.
func TestWhatACellHoldsDecidesHowItIsCut(t *testing.T) {
	text := view.Column{Name: "Value"}
	for _, tc := range []struct {
		name string
		col  view.Column
		cell string
		want Shape
	}{
		{"an id by its role", view.Column{Name: "ID", Role: view.RoleID}, "dep_01JFZK3Q8F7M2N4P6R8T0V1000XA", ShapeMiddle},
		{"an id by its role, whatever it holds", view.Column{Name: "ID", Role: view.RoleID}, "build/48213", ShapeMiddle},
		{"a status", view.Column{Name: "State", Kind: view.KindStatus}, "refused · bad argument", ShapeVerdict},
		{"a usage, which is graded as a status is", view.Column{Name: "Use", Kind: view.KindUsage}, "93%", ShapeVerdict},
		{"a size", view.Column{Name: "Size", Kind: view.KindBytes}, "12.4 GiB", ShapeWhole},
		{"a count", view.Column{Name: "N", Kind: view.KindNumber}, "1423", ShapeWhole},
		{"a share", view.Column{Name: "Share", Kind: view.KindPercent}, "31%", ShapeWhole},
		{"a duration", view.Column{Name: "Age", Kind: view.KindDuration}, "3d", ShapeWhole},
		{"a time", view.Column{Name: "At", Kind: view.KindTimestamp}, "2026-12-21T10:00:00Z", ShapeWhole},
		{"a URL", text, "https://ci.example.invalid/x?y=1", ShapeURL},
		{"a URL of another scheme", text, "git+ssh://git.example.invalid/orbit.git", ShapeURL},
		{"a path", text, "/Users/ada/work/x.go", ShapePath},
		{"a home path", text, "~/work/x.go", ShapePath},
		{"a relative one", text, "services/orbit-api", ShapePath},
		{"a name with a slash and a space, in a column of names", view.Column{Name: "Key", Kind: view.KindName}, "team notes/launch plan", ShapePath},
		{"a name with a space and no slash", view.Column{Name: "Key", Kind: view.KindName}, "launch plan", ShapeEnd},
		{"a phrase with a slash in it", text, "reads and/or writes the store", ShapeEnd},
		{"a phrase that is a URL's neighbour", text, "see https://example.invalid/x", ShapeEnd},
		{"a word that holds a URL in the middle", text, "next=https://example.invalid/x", ShapePath},
		{"a token", text, "9f86d081884c7d659a2feaa0c55ad015", ShapeMiddle},
		{"a log position, which is not a path", text, "16/B374D848", ShapeMiddle},
		{"base64 with a slash in it", text, "esvdO9xq3Lm7Rk2TzW0pQaSL/6XFgDVglY=", ShapeMiddle},
		{"base64 with a plus and a slash, unpadded", text, "Qm9+Lm7Rk2T/zW0pQaSLxq3", ShapeMiddle},
		{"a URL with padding in its query is still a URL", text, "https://ci.example.invalid/x?t=YQ==", ShapeURL},
		{"prose", text, "call the dentist about the appointment", ShapeEnd},
		{"nothing", text, "", ShapeEnd},
	} {
		if got := ShapeOf(tc.col, tc.cell); got != tc.want {
			t.Errorf("%s: ShapeOf(%q) = %d, want %d", tc.name, tc.cell, got, tc.want)
		}
	}
}

// A generated key in base64 is cut in the middle, as any token is, and keeps
// both its ends: cut as a path, it was drawn `…/6XFgDVglY=`, its start gone
// and a slash out of its alphabet read as a directory.
func TestBase64IsCutAsATokenAndNotAsAPath(t *testing.T) {
	// Put together at run time: written out whole beside the word key, a
	// made-up value is what a secret scanner looks for.
	encoded := strings.Repeat("esvd", 6) + "/6XFgDVglY="
	got := Shorten(encoded, 16, ShapeOf(view.Column{Name: "Value"}, encoded), false)
	if want := "esvdesvde…DVglY="; got != want {
		t.Errorf("cut to %q, want %q", got, want)
	}
}

// A WAL position has the look of a path and is not one: the slash joins two
// numbers, and the middle of one cut out reads as a position that never was.
func TestALogPositionIsNotAPath(t *testing.T) {
	for _, s := range []string{"0/3000148", "16/B374D848", "FFFFFFFF/FFFFFFFF"} {
		if !LogPosition(s) {
			t.Errorf("%q is a position", s)
		}
	}
	for _, s := range []string{"/tmp/kv.age", "~/x", "a/b", "https://example.com/x", "10/20/30", "ns/pod-0", "1/2/", "123456789/1", "g/1", ""} {
		if LogPosition(s) {
			t.Errorf("%q is not a position", s)
		}
	}
}
