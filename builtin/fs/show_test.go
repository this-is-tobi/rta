package fs

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func write(t *testing.T, name string, body []byte) string {
	t.Helper()
	full := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(full, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return full
}

func shownText(t *testing.T, path string) view.Text {
	t.Helper()
	text, ok := run(t, runShow, map[string]any{"path": path}).(view.Text)
	if !ok {
		t.Fatalf("%s is not shown as a text", path)
	}
	return text
}

func TestAFileIsShownAsTheTextItsNameSaysItIs(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       view.Text
	}{
		{"values.yaml", "replicas: 2\n", view.Text{Body: "replicas: 2\n", Syntax: "yaml"}},
		{"Dockerfile", "FROM scratch\n", view.Text{Body: "FROM scratch\n", Syntax: "dockerfile"}},
		{"README.md", "# Title\n", view.Text{Body: "# Title\n", Markdown: true}},
		{"LICENSE", "Apache\n", view.Text{Body: "Apache\n"}},
		// The name says nothing, and the file does.
		{"pre-commit", "#!/bin/sh\nmake lint\n", view.Text{Body: "#!/bin/sh\nmake lint\n", Syntax: "shell"}},
	} {
		got := shownText(t, write(t, c.name, []byte(c.body)))
		if got.Body != c.want.Body || got.Syntax != c.want.Syntax || got.Markdown != c.want.Markdown {
			t.Errorf("%s is shown as %+v, want %+v", c.name, got, c.want)
		}
		if len(got.Warnings) > 0 {
			t.Errorf("%s is whole and warns %v", c.name, got.Warnings)
		}
	}
}

// Nothing to write in a pipe, and a person is told so.
func TestAnEmptyFileSaysSoBesideItsBody(t *testing.T) {
	path := write(t, "empty.log", nil)
	got := shownText(t, path)
	if got.Body != "" || got.Empty != path+" is empty." {
		t.Errorf("an empty file is shown as %+v", got)
	}
}

func TestALongFileIsCutAtALineAndSaysHowMuchIsLeft(t *testing.T) {
	line := strings.Repeat("a", 99) + "\n"
	path := write(t, "big.log", []byte(strings.Repeat(line, maxShown/100+50)))
	got := shownText(t, path)
	if len(got.Body) > maxShown || len(got.Body) < maxShown-100 {
		t.Errorf("%d bytes are shown, want at most %d and close to it", len(got.Body), maxShown)
	}
	if !strings.HasSuffix(got.Body, "a\n") {
		t.Errorf("the text ends inside a line: %q", got.Body[len(got.Body)-20:])
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "fs.show.cut" {
		t.Fatalf("a cut file warns %v", got.Warnings)
	}
	left := maxShown/100*100 + 5000 - len(got.Body)
	if said := got.Warnings[0].Message; !strings.HasSuffix(said, "the last "+humanBytes(int64(left))+" are not") {
		t.Errorf("the warning does not say how much is left, %d bytes: %q", left, said)
	}
}

// "only the first 1023.9 KiB of 1.0 MiB is shown" left the reader to take one
// figure from another that reads the same, in another unit. What is missing is
// what the warning is for, so it is said, in the unit of what is there.
func TestACutFileSaysHowMuchOfItIsMissing(t *testing.T) {
	const kib = 1 << 10
	for name, c := range map[string]struct {
		shown, whole int64
		want         string
	}{
		"a little over":              {1007 * kib, 1024 * kib, "the first 1007.0 KiB are shown, the last 17.0 KiB are not"},
		"a few lines over":           {1024*kib - 300, 1024 * kib, "the first 1023.7 KiB are shown, the last 300 B are not"},
		"about twice as much":        {1024*kib - 60, 2150 * kib, "the first 1.0 MiB are shown, the last 1.1 MiB are not"},
		"far more than is shown":     {1024 * kib, 5 << 30, "the first 1.0 MiB are shown, the last 5.0 GiB are not"},
		"a header and one long line": {6, 6 + 2048*kib, "the first 6 B are shown, the last 2.0 MiB are not"},
		"a size nothing told":        {1024 * kib, 0, "the first 1.0 MiB are shown, the rest is not"},
	} {
		if got := leftOut(c.shown, c.whole); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	line := strings.Repeat("a", 1023) + "\n"
	got := shownText(t, write(t, "over.log", []byte(strings.Repeat(line, maxShown/len(line)+17))))
	if len(got.Warnings) != 1 || got.Warnings[0].Message != "the first 1024.0 KiB are shown, the last 17.0 KiB are not" {
		t.Errorf("a file cut 17 KiB short warns %v", got.Warnings)
	}
}

// One line longer than what is shown has no end to be cut at, and a character
// is not split: half of one would read as a file that is not text.
func TestALongLineIsCutBetweenTwoCharacters(t *testing.T) {
	path := write(t, "min.json", []byte("x"+strings.Repeat(string(rune(0xe9)), maxShown)))
	got := shownText(t, path)
	if len(got.Body) != maxShown-1 {
		t.Errorf("%d bytes are shown, want %d", len(got.Body), maxShown-1)
	}
	if len(got.Warnings) != 1 {
		t.Errorf("a cut file warns %v", got.Warnings)
	}
}

func TestAFileExactlyAsLongAsWhatIsShownIsWhole(t *testing.T) {
	path := write(t, "exact.txt", bytes.Repeat([]byte("a"), maxShown))
	if got := shownText(t, path); len(got.Body) != maxShown || len(got.Warnings) > 0 {
		t.Errorf("%d bytes are shown with %v, want the whole file", len(got.Body), got.Warnings)
	}
}

func TestAFileThatIsNotTextIsDescribed(t *testing.T) {
	zip := append([]byte("PK\x03\x04"), make([]byte, 400)...)
	tar := make([]byte, 512)
	copy(tar[257:], "ustar")
	for _, c := range []struct {
		name, kind string
		body       []byte
	}{
		{"a.zip", "a ZIP archive, or a document kept as one", zip},
		{"a.tar", "a tar archive", tar},
		{"a.bin", "binary data", make([]byte, 40)},
		{"image.png", "a PNG picture", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")},
		{"app", "a Linux program", []byte("\x7fELF\x02\x01\x01\x00\x00")},
	} {
		path := write(t, c.name, c.body)
		page, ok := run(t, runShow, map[string]any{"path": path}).(view.Sections)
		if !ok {
			t.Fatalf("%s is not described", c.name)
		}
		facts, ok := page.Items[0].View.(view.KeyValue)
		if !ok {
			t.Fatalf("%s: the page opens with %T", c.name, page.Items[0].View)
		}
		if got := pair(facts, "kind"); got != c.kind {
			t.Errorf("%s is %q, want %q", c.name, got, c.kind)
		}
		if got := pair(facts, "path"); got != path {
			t.Errorf("%s: the path is %q", c.name, got)
		}
		for _, key := range []string{"size", "modified", "permissions"} {
			if pair(facts, key) == "" {
				t.Errorf("%s does not say its %s", c.name, key)
			}
		}
		// Its first line is the bytes: a count of them would be of what was read.
		if begins, ok := page.Items[1].View.(view.Text); !ok || !strings.HasPrefix(begins.Body, "00000000  ") {
			t.Errorf("%s does not show how it begins", c.name)
		}
	}
}

// aPicture is a PNG of noise, which does not compress: its file is as large as the pixels.
func aPicture(t *testing.T, side int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	source := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // noise, and the same on every run
	for i := range img.Pix {
		img.Pix[i] = uint8(source.Uint32() >> 24) //nolint:gosec // the top byte
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// What says that a file is a picture is what it holds, and all of it is read: one that is
// cut at what is read of a text is no picture.
func TestAPictureIsShownAsOne(t *testing.T) {
	small, large := aPicture(t, 8), aPicture(t, 700)
	if len(large) <= maxShown {
		t.Fatalf("a picture of %d bytes is read whole as a text is", len(large))
	}
	for name, body := range map[string][]byte{"small.png": small, "large.png": large, "no-name-for-it": small, "notes.txt": small} {
		path := write(t, name, body)
		img, ok := run(t, runShow, map[string]any{"path": path}).(view.Image)
		if !ok || !bytes.Equal(img.Data, body) || img.Alt != path || len(img.Warnings) > 0 {
			t.Errorf("%s: %v, %d bytes of %d, %q, %v", name, ok, len(img.Data), len(body), img.Alt, img.Warnings)
		}
	}
}

// One that cannot be drawn is described as any file that is not text is, and why.
func TestAPictureThatCannotBeDrawnIsDescribedAndSaidWhy(t *testing.T) {
	whole := aPicture(t, 8)
	sized := func(name string, size int64) string {
		path := write(t, name, whole)
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if _, ok := run(t, runShow, map[string]any{"path": sized("at-the-bound.png", maxPicture)}).(view.Image); !ok {
		t.Error("a picture as large as may be is not shown")
	}
	for _, c := range []struct{ path, code, says string }{
		{sized("large.png", maxPicture+1), "fs.show.picture", "larger than 64.0 MiB"},
		{write(t, "cut.png", whole[:20]), "core.image.unreadable", "cut short"},
	} {
		page, ok := run(t, runShow, map[string]any{"path": c.path}).(view.Sections)
		if !ok || len(page.Items) != 2 {
			t.Fatalf("%s is not described", c.path)
		}
		if w := page.Warnings; len(w) != 1 || w[0].Code != c.code || !strings.Contains(w[0].Message, c.says) || w[0].Hint == "" {
			t.Errorf("%s says %+v", c.path, w)
		}
		if facts, _ := page.Items[0].View.(view.KeyValue); pair(facts, "kind") != "a PNG picture" {
			t.Errorf("%s is %+v", c.path, facts)
		}
	}
	if page, _ := run(t, runShow, map[string]any{"path": write(t, "a.zip", []byte("PK\x03\x04\x00"))}).(view.Sections); len(page.Warnings) > 0 {
		t.Errorf("a file that is no picture says %v", page.Warnings)
	}
}

func pair(kv view.KeyValue, key string) string {
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

func TestADirectoryIsShownAsWhatItHolds(t *testing.T) {
	root := fixture(t, map[string]int{"b.txt": 2048, "a.txt": 10, "sub/deep.txt": 5, ".hidden": 1})
	if err := os.Symlink("a.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	tbl, ok := run(t, runShow, map[string]any{"path": root}).(view.Table)
	if !ok {
		t.Fatal("a directory is not shown as a table")
	}
	var names, opens []string
	for i, r := range tbl.Rows {
		names = append(names, r[0])
		opens = append(opens, tbl.Values[i][0])
	}
	if want := []string{"sub/", ".hidden", "a.txt", "b.txt", "link → a.txt", "pipe"}; !slices.Equal(names, want) {
		t.Errorf("entries = %v, want %v", names, want)
	}
	if want := []string{"sub", ".hidden", "a.txt", "b.txt", "link", "pipe"}; !slices.Equal(opens, want) {
		t.Errorf("the names a key opens = %v, want %v", opens, want)
	}
	if got := rowFor(t, tbl, "b.txt")[1]; got != "2.0 KiB" {
		t.Errorf("b.txt is %q", got)
	}
	for _, name := range []string{"sub/", "link → a.txt", "pipe"} {
		if got := rowFor(t, tbl, name)[1]; got != "—" {
			t.Errorf("%s has the size %q, and none was asked for", name, got)
		}
	}
	if tbl.Total != 6 {
		t.Errorf("total = %d, want 6", tbl.Total)
	}
}

func TestALongDirectoryIsCutAndCounted(t *testing.T) {
	files := map[string]int{}
	for i := range maxListed + 3 {
		files[fmt.Sprintf("f%05d", i)] = 0
	}
	tbl := run(t, runShow, map[string]any{"path": fixture(t, files)}).(view.Table)
	if len(tbl.Rows) != maxListed || tbl.Total != maxListed+3 {
		t.Errorf("%d rows of %d, want %d of %d", len(tbl.Rows), tbl.Total, maxListed, maxListed+3)
	}
}

func TestAnEmptyDirectorySaysSo(t *testing.T) {
	root := t.TempDir()
	tbl := run(t, runShow, map[string]any{"path": root}).(view.Table)
	if len(tbl.Rows) != 0 || tbl.Empty != root+" is empty." {
		t.Errorf("an empty directory is %d rows and says %q", len(tbl.Rows), tbl.Empty)
	}
}

// The page of a file is for the person at the terminal. An agent has the file
// tools of its own client, which answer to that client's rules about what may
// be read, and one more way to read a file would be one more place for those
// rules to be missed.
func TestAFileIsNeverShownToAnAgent(t *testing.T) {
	show := Plugin().Capability("fs.show")
	if show.ID == "" || !show.HumanOnly {
		t.Fatal("fs.show can be offered as a tool")
	}
}

func TestShowingAPipeOffTheCommandLineIsRefusedAtOnce(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := runShow(context.Background(),
		plugin.NewRequest(map[string]any{"path": fifo}, false, false).WithSurface(plugin.SurfaceTUI))
	if code, input := refusedInput(t, "fs.show", err); code != "fs.show.notafile" || input != "path" {
		t.Errorf("a pipe is refused as %s naming %q", code, input)
	}
}
