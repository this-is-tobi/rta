package git

import (
	"encoding/binary"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/this-is-tobi/rta/pkg/view"
)

// inUTF16 and inUTF32 are s in that encoding, with no mark of its own.
func inUTF16(s string, order binary.AppendByteOrder) string {
	var out []byte
	for _, unit := range utf16.Encode([]rune(s)) {
		out = order.AppendUint16(out, unit)
	}
	return string(out)
}

func inUTF32(s string, order binary.AppendByteOrder) string {
	var out []byte
	for _, r := range s {
		out = order.AppendUint32(out, uint32(r))
	}
	return string(out)
}

// A file its attributes keep in UTF-16 or UTF-32 is stored in UTF-8, and
// git.status listed it as modified once its timestamp moved, and git.diff said
// that its binary contents differ. Each case is what git itself says of the same
// repository, under each name it takes for the encoding.
func TestAFileIsComparedFromItsEncodingAsGitStoresIt(t *testing.T) {
	const mark = string(rune(byteOrderMark))
	// A letter of two bytes, one of three and one outside the first plane.
	text := "one\ntwo \u00e9\u20ac" + string(rune(0x1F600)) + "\n"
	little16, big16 := inUTF16(text, binary.LittleEndian), inUTF16(text, binary.BigEndian)
	little32, big32 := inUTF32(text, binary.LittleEndian), inUTF32(text, binary.BigEndian)
	mark16, mark16BE := inUTF16(mark, binary.LittleEndian), inUTF16(mark, binary.BigEndian)
	mark32, mark32BE := inUTF32(mark, binary.LittleEndian), inUTF32(mark, binary.BigEndian)
	more := inUTF16("three\n", binary.LittleEndian)
	crlf := strings.ReplaceAll(text, "\n", "\r\n")
	for name, c := range map[string]struct {
		encoding, stored, onDisk string
		also                     string // other attributes of the file
	}{
		"UTF-16LE":                  {encoding: "UTF-16LE", stored: text, onDisk: little16},
		"UTF-16LE and a line more":  {encoding: "UTF-16LE", stored: text, onDisk: little16 + more},
		"UTF-16LE with a mark":      {encoding: "UTF-16LE", stored: text, onDisk: mark16 + little16},
		"UTF-16LE, the other mark":  {encoding: "UTF-16LE", stored: text, onDisk: mark16BE + little16},
		"UTF-16LE, the other order": {encoding: "UTF-16LE", stored: text, onDisk: big16},
		"UTF-16BE":                  {encoding: "UTF-16BE", stored: text, onDisk: big16},
		"UTF-16BE with a mark":      {encoding: "UTF-16BE", stored: text, onDisk: mark16BE + big16},
		"UTF-16, little":            {encoding: "UTF-16", stored: text, onDisk: mark16 + little16},
		"UTF-16, big":               {encoding: "UTF-16", stored: text, onDisk: mark16BE + big16},
		"UTF-16 with no mark":       {encoding: "UTF-16", stored: text, onDisk: little16},
		"UTF-16LE-BOM":              {encoding: "UTF-16LE-BOM", stored: text, onDisk: mark16 + little16},
		"UTF-16LE-BOM, big":         {encoding: "UTF-16LE-BOM", stored: text, onDisk: mark16BE + big16},
		"UTF-16LE-BOM, no mark":     {encoding: "UTF-16LE-BOM", stored: text, onDisk: little16},
		"the same, the other order": {encoding: "UTF-16LE-BOM", stored: text, onDisk: big16},
		"UTF-32LE":                  {encoding: "UTF-32LE", stored: text, onDisk: little32},
		"UTF-32LE with a mark":      {encoding: "UTF-32LE", stored: text, onDisk: mark32 + little32},
		"UTF-32BE":                  {encoding: "UTF-32BE", stored: text, onDisk: big32},
		"UTF-32, little":            {encoding: "UTF-32", stored: text, onDisk: mark32 + little32},
		"UTF-32, big":               {encoding: "UTF-32", stored: text, onDisk: mark32BE + big32},
		"UTF-32 with no mark":       {encoding: "UTF-32", stored: text, onDisk: little32},
		"in lower case, no hyphen":  {encoding: "utf16le", stored: text, onDisk: little16},
		"UTF-8":                     {encoding: "UTF-8", stored: text, onDisk: text + "three\n"},
		"utf8":                      {encoding: "utf8", stored: little16, onDisk: little16},
		"nothing":                   {encoding: "", stored: text, onDisk: little16},
		"stored as it is":           {encoding: "UTF-16LE", stored: little16, onDisk: little16},
		"an empty file":             {encoding: "UTF-16", stored: "", onDisk: ""},
		"emptied":                   {encoding: "UTF-16", stored: text, onDisk: ""},
		"a mark alone":              {encoding: "UTF-16", stored: "", onDisk: mark16},
		// git takes as it is, before any encoding is read, what has no mark where
		// one is asked for.
		"UTF-8 with no mark, so": {encoding: "UTF-16", stored: "one\r\n", onDisk: "one\r\n", also: "text"},
		// Its line endings and its ident are read once it is in UTF-8.
		"text":                       {encoding: "UTF-16LE", stored: text, onDisk: inUTF16(crlf, binary.LittleEndian), also: "text"},
		"text=auto":                  {encoding: "UTF-16LE", stored: text, onDisk: inUTF16(crlf, binary.LittleEndian), also: "text=auto"},
		"text=auto, stored so":       {encoding: "UTF-16LE", stored: crlf, onDisk: inUTF16(crlf, binary.LittleEndian), also: "text=auto"},
		"text=auto, of what is none": {encoding: "UTF-16LE", stored: "a\x00\r\n", onDisk: inUTF16("a\x00\r\n", binary.LittleEndian), also: "text=auto"},
		"-text":                      {encoding: "UTF-16LE", stored: crlf, onDisk: inUTF16(crlf, binary.LittleEndian), also: "-text"},
		"ident":                      {encoding: "UTF-16LE", stored: "$Id$\n", onDisk: inUTF16("$Id: a$\n", binary.LittleEndian), also: "ident"},
		"CRLF in no encoding":        {encoding: "UTF-16", stored: "one\n", onDisk: "one\r\n", also: "text=auto"},
		"a byte, too short for one":  {encoding: "UTF-16", stored: "x", onDisk: "x"},
		// The same bytes on both sides are read from the encoding all the same.
		"stored as it is, with a mark": {encoding: "UTF-16", stored: mark16 + little16, onDisk: mark16 + little16},
		"with no mark, stored so":      {encoding: "UTF-16", stored: "one\r\n", onDisk: "one\r\n", also: "text=auto"},
		"text=auto and ident":          {encoding: "UTF-16LE", stored: "$Id$\r\n", onDisk: inUTF16("$Id: a$\r\n", binary.LittleEndian), also: "text=auto ident"},
		"text=auto and ident, with LF": {encoding: "UTF-16LE", stored: "$Id$\n", onDisk: inUTF16("$Id: a$\r\n", binary.LittleEndian), also: "text=auto ident"},
		"UTF-16LE, a mark inside":      {encoding: "UTF-16LE", stored: "one" + mark + "\n", onDisk: inUTF16("one"+mark+"\n", binary.LittleEndian)},
		"three bytes for two":          {encoding: "UTF-16LE", stored: "\u20ac\u20ac", onDisk: inUTF16("\u20ac\u20ac", binary.LittleEndian)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := lineEndingCase{
				stored: c.stored, onDisk: c.onDisk, attributes: "*.txt " + c.also + " working-tree-encoding=" + c.encoding + "\n",
				name: "a.txt",
			}.repository(t)
			asGit(t, dir)
			_ = exec.Command("git", "-C", dir, "update-index", "-q", "--refresh").Run()
			touch(t, dir, "a.txt")
			asGit(t, dir)
		})
	}
}

// What git writes in an encoding on checkout is what it calls unchanged, and a
// line added to it is the one line git.diff shows.
func TestAFileCheckedOutInItsEncodingIsUnchanged(t *testing.T) {
	for _, encoding := range []string{"UTF-16", "UTF-16LE", "UTF-16BE", "UTF-16LE-BOM", "UTF-32", "UTF-32LE", "UTF-32BE"} {
		dir := lineEndingCase{stored: "one \u00e9\ntwo\n", attributes: "*.txt text eol=crlf working-tree-encoding=" + encoding + "\n", onDisk: "x"}.repository(t)
		byGit(t, dir, "checkout", "-q", "--", "a.txt")
		touch(t, dir, "a.txt")
		if tbl := table(t, runStatus, req(t, dir, nil)); len(tbl.Rows) != 0 || len(tbl.Warnings) != 0 {
			t.Errorf("%s: rows %q, warnings %+v, want neither", encoding, tbl.Rows, tbl.Warnings)
		}
	}
	dir := lineEndingCase{stored: "one\n", attributes: "*.txt working-tree-encoding=UTF-16LE\n",
		onDisk: inUTF16("one\n\u00e9\n", binary.LittleEndian)}.repository(t)
	if body := text(t, runDiff, req(t, dir, nil)); !strings.HasSuffix(body, "\n one\n+\u00e9\n") {
		t.Errorf("the diff is\n%s", body)
	}
}

// An encoding this has no table of leaves a file not compared, as a filter does,
// and says so with the encoding, whose name is the repository's to choose and is
// not given more room than a name takes.
func TestAFileInAnEncodingThisCannotReadIsNotCompared(t *testing.T) {
	dir := lineEndingCase{stored: "\u00e9\n", attributes: "*.txt working-tree-encoding=ISO-8859-1\n", onDisk: "\xe9\n"}.repository(t)
	tbl := table(t, runStatus, req(t, dir, nil))
	if row := rowFor(t, tbl, "Path", "a.txt"); row[1] != " " || row[2] != "not compared" {
		t.Errorf("a.txt is listed as %q", row)
	}
	const said = "1 file not compared: git reads it from another encoding first (ISO-8859-1), which this has no table of: a.txt"
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.status.encoding" || tbl.Warnings[0].Message != said {
		t.Errorf("warnings %+v, want git.status.encoding saying %q", tbl.Warnings, said)
	}
	if body := text(t, runDiff, req(t, dir, nil)); body != "a.txt not compared: git reads it from the encoding ISO-8859-1 first, which this has no table of\n" {
		t.Errorf("the diff is\n%s", body)
	}

	// What git takes for UTF-8 or UTF-16 says so.
	for _, name := range []string{"8", "16LE", "UTF"} {
		writeFile(t, dir, ".git/info/attributes", "*.txt working-tree-encoding="+name+"\n")
		if row := rowFor(t, table(t, runStatus, req(t, dir, nil)), "Path", "a.txt"); row[2] != "not compared" {
			t.Errorf("in %s, a.txt is listed as %q", name, row)
		}
	}
	writeFile(t, dir, ".git/info/attributes", "")

	// The bytes stored are other text in the encoding, and git lists them.
	writeFile(t, dir, "a.txt", "\u00e9\n")
	if tbl := table(t, runStatus, req(t, dir, nil)); porcelain(tbl) != " n a.txt\n" || len(tbl.Warnings) != 1 {
		t.Errorf("with the bytes stored:\n%swarnings %+v", porcelain(tbl), tbl.Warnings)
	}
	// Another size than git last saw needs no table.
	writeFile(t, dir, "a.txt", "\xe9\n")
	byGit(t, dir, "update-index", "-q", "--refresh")
	writeFile(t, dir, "a.txt", "\xe9\nmore\n")
	if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != " M a.txt\n" {
		t.Errorf("with another size:\n%s", got)
	}
	if body := text(t, runDiff, req(t, dir, nil)); !strings.Contains(body, "a.txt changed, not diffed: git reads it from the encoding ISO-8859-1 first") {
		t.Errorf("the diff with another size:\n%s", body)
	}
}

// What git makes of a file that is not text in its encoding is for the library it
// was built with, and they differ: such a file is not compared, the bytes on disk
// the ones stored or others, and the diff says why.
func TestAFileNoTwoBuildsOfGitReadAlikeIsNotCompared(t *testing.T) {
	const mark, swapped = string(rune(byteOrderMark)), string(rune(swappedMark))
	const half = "a\x00\x00\xd8"
	mark16, mark32 := inUTF16(mark, binary.LittleEndian), inUTF32(mark, binary.LittleEndian)
	for name, c := range map[string]struct{ encoding, onDisk string }{
		"a unit cut short":                {"UTF-16LE", inUTF16("one", binary.LittleEndian) + "x"},
		"half a pair, then a letter":      {"UTF-16LE", half + "b\x00"},
		"half a pair at the end":          {"UTF-16", mark16 + half},
		"the other half":                  {"UTF-16LE", "a\x00\x00\xdcb\x00"},
		"half a pair in UTF-32":           {"UTF-32LE", "a\x00\x00\x00\x00\xd8\x00\x00"},
		"text of bytes, read as UTF-32":   {"UTF-32LE", "ab\r\ncd\r\n"},
		"a mark past the start":           {"UTF-16", mark16 + inUTF16("one\n"+mark+"two\n", binary.LittleEndian)},
		"the other mark past the start":   {"UTF-16LE-BOM", mark16 + inUTF16("one\n"+swapped+"two\n", binary.LittleEndian)},
		"a mark past the start in UTF-32": {"UTF-32", mark32 + inUTF32("one\n"+mark+"two\n", binary.LittleEndian)},
	} {
		for side, stored := range map[string]string{"stored so": c.onDisk, "stored otherwise": strings.Repeat("x", len(c.onDisk)/2)} {
			t.Run(name+", "+side, func(t *testing.T) {
				t.Parallel()
				dir := lineEndingCase{stored: stored, onDisk: c.onDisk, attributes: "*.txt working-tree-encoding=" + c.encoding + "\n"}.repository(t)
				tbl := table(t, runStatus, req(t, dir, nil))
				said := "1 file not compared: git reads it from another encoding first (" + c.encoding +
					"), and what it holds is not read alike by every build of git: a.txt"
				if porcelain(tbl) != " n a.txt\n" || len(tbl.Warnings) != 1 || tbl.Warnings[0].Message != said {
					t.Errorf("listed as %q with %+v, want not compared and %q", porcelain(tbl), tbl.Warnings, said)
				}
				why := "git reads it from the encoding " + c.encoding + " first, and what it holds is not read alike by every build of git\n"
				if body := text(t, runDiff, req(t, dir, nil)); body != "a.txt not compared: "+why {
					t.Errorf("the diff is\n%s", body)
				}
			})
		}
	}
	dir := lineEndingCase{stored: strings.Repeat("x", 100), onDisk: half, attributes: "*.txt working-tree-encoding=UTF-16LE\n"}.repository(t)
	want := "a.txt changed, not diffed: git reads it from the encoding UTF-16LE first, and what it holds is not read alike by every build of git\n"
	if body := text(t, runDiff, req(t, dir, nil)); body != want {
		t.Errorf("the diff of one that did change is\n%s", body)
	}
}

// unread is a store whose blobs are not to be read.
type unread struct {
	storer.EncodedObjectStorer
	t *testing.T
}

func (s unread) EncodedObject(kind plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	s.t.Errorf("%s was read", h)
	return s.EncodedObjectStorer.EncodedObject(kind, h)
}

// What the index holds of a file is as long as whoever staged it made it, and git
// reads the line endings of the file by it. The status told a file of ten bytes from
// one of a gigabyte by reading the gigabyte: it reads none of it, whichever of the
// two the file is. The diff does, no further than one side of it may be.
func TestWhatIsStagedOfAFileIsNotReadForItsLineEndings(t *testing.T) {
	const crlf = "one\r\ntwo\r\n"
	for stored, want := range map[string]git.StatusCode{
		"one\ntwo\n": git.Unmodified, crlf: git.Unmodified, "one\ntwo\r\n": git.Modified, strings.Repeat(crlf, 20): git.Modified,
	} {
		dir := lineEndingCase{stored: stored, attributes: "*.txt text=auto working-tree-encoding=UTF-16LE\n",
			onDisk: inUTF16(crlf, binary.LittleEndian)}.repository(t)
		repo, err := git.PlainOpen(dir)
		if err != nil {
			t.Fatal(err)
		}
		idx, err := repo.Storer.Index()
		if err != nil {
			t.Fatal(err)
		}
		tree := osfs.New(dir)
		c := newConversions(req(t, dir, nil), repo, tree, indexLookup(idx), nil, nil,
			&statusBudget{ctx: t.Context(), deadline: time.Now().Add(time.Hour)})
		how := c.of("a.txt")
		c.attributes.store = unread{repo.Storer, t}
		info, err := tree.Lstat("a.txt")
		if err != nil {
			t.Fatal(err)
		}
		if state, _ := c.state("a.txt", info, c.entryOf("a.txt"), how, false); state != want {
			t.Errorf("stored as %q, the file is %q, want %q", stored, state, want)
		}
		if got := changedByGit(t, dir); (got == "") != (want == git.Unmodified) {
			t.Errorf("stored as %q, git says %q", stored, got)
		}
	}

	saved := maxDiffBytes
	maxDiffBytes = 64
	t.Cleanup(func() { maxDiffBytes = saved })
	dir := lineEndingCase{stored: "one\n", attributes: "a.txt text=auto working-tree-encoding=UTF-16LE\n",
		onDisk: inUTF16(crlf, binary.LittleEndian)}.repository(t)
	writeFile(t, dir, "long", strings.Repeat(crlf, 20))
	byGit(t, dir, "update-index", "--cacheinfo", "100644,"+strings.TrimSpace(byGit(t, dir, "hash-object", "-w", "long"))+",a.txt")
	const why = "a.txt changed, not diffed: what is staged of it, by which git reads its line endings, is larger than 0 MiB\n"
	if body := text(t, runDiff, req(t, dir, nil)); !strings.Contains(body, why) {
		t.Errorf("the diff is\n%s", body)
	}
}

// Files left not compared for a filter and for an encoding are told apart, and
// a repository that names an encoding for each file is not answered with all of
// them.
func TestTheEncodingsOfFilesNotComparedAreSaidWithinReason(t *testing.T) {
	unread := map[string]readThrough{"big": {filter: "lfs"}}
	for i := range 7 {
		unread["f"+strconv.Itoa(i)] = readThrough{encoding: "E" + strconv.Itoa(i)}
	}
	var said []string
	for _, w := range notComparedWarnings(unread) {
		said = append(said, w.Code+": "+w.Message)
	}
	want := "git.status.filter: 1 file not compared: git reads it through a filter first (lfs), a program this never runs: big\n" +
		"git.status.encoding: 7 files not compared: git reads them from another encoding first (E0, E1, E2, E3, E4 and 2 more), " +
		"which this has no table of: f0, f1, f2, f3, f4 and 2 more"
	if got := strings.Join(said, "\n"); got != want {
		t.Errorf("the warnings are\n%s\nwant\n%s", got, want)
	}

	dir := lineEndingCase{stored: "a\n", attributes: "*.txt working-tree-encoding=" + strings.Repeat("x", 1000) + "\n", onDisk: "b\n"}.repository(t)
	var warned view.Error
	if tbl := table(t, runStatus, req(t, dir, nil)); len(tbl.Warnings) == 1 {
		warned = tbl.Warnings[0]
	}
	if !strings.Contains(warned.Message, "(xxx") || len(warned.Message) > 200 {
		t.Errorf("the warning is %q", warned.Message)
	}
}

// A file is read in pieces, and one may end anywhere in a character.
func TestAnEncodingIsReadAcrossTheCutsOfARead(t *testing.T) {
	text := "a\u20ac" + string(rune(0x1F600)) + "b"
	for name, onDisk := range map[string]string{
		"UTF-16": inUTF16(string(rune(byteOrderMark))+text, binary.LittleEndian),
		"UTF-32": inUTF32(string(rune(byteOrderMark))+text, binary.BigEndian),
	} {
		from := encodings[utfName(name)]
		for size := 1; size <= len(onDisk); size++ {
			var out strings.Builder
			w := conversion{from: &from}.into(&out)
			for rest := onDisk; rest != ""; {
				n := min(size, len(rest))
				if _, err := io.WriteString(w, rest[:n]); err != nil {
					t.Fatal(err)
				}
				rest = rest[n:]
			}
			if err := w.Close(); err != nil || out.String() != text {
				t.Errorf("%s, %d bytes at a time: %q, %v", name, size, out.String(), err)
			}
		}
	}
}
