package fs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// maxShown is how much of a text is read and shown. A page is for reading: a
	// person who wants line two million of a log has a pager, and a screen that held
	// all of it would be slow to move for the pages nobody reaches.
	maxShown = 1 << 20
	// maxPicture is how large the file of a picture may be to be shown as one, which takes
	// all of it. A photograph is a tenth of that, and what decodes it has a bound of its
	// own, on how many pixels there are.
	maxPicture = 64 << 20
	// maxListed is how many entries of a directory are listed. Each costs a stat, and
	// a mail folder or a cache holds a hundred thousand.
	maxListed = 2000
	// maxDumped is how much of a file that is not text is shown as bytes: what it is
	// is in the first lines, and sixteen of them are that.
	maxDumped = 256
)

func runShow(ctx context.Context, req plugin.Request) (view.View, error) {
	path, pathErr := resolvePath(req.String("path"))
	if pathErr != nil {
		return nil, pathErr
	}
	info, err := pathin.Stat(req, path)
	if err != nil {
		return nil, pathError("fs.show", path, err)
	}
	if info.IsDir() {
		return showDir(ctx, req, path)
	}

	f, info, err := pathin.Open(req, path)
	var notAFile *pathin.NotAFileError
	switch {
	case errors.As(err, &notAFile):
		return nil, view.Errorf("fs.show.notafile", "%v", err).
			WithHint("name a regular file or a directory").WithInput("path")
	case err != nil:
		return nil, pathError("fs.show", path, err)
	}
	defer func() { _ = f.Close() }()

	// One byte past what is shown, which is how a file that was cut is told from one
	// that ends there: the size a stat gives is not the read, and /proc's say 0.
	body, err := io.ReadAll(readerWithContext(ctx, io.LimitReader(f, maxShown+1)))
	if err != nil {
		return nil, pathError("fs.show", path, err)
	}
	if head, rest := format.Head(string(body), maxShown); format.PlainText([]byte(head)) {
		return showText(path, head, rest > 0, info), nil
	}
	picture, whyNot, err := readPicture(io.MultiReader(bytes.NewReader(body), readerWithContext(ctx, f)), body)
	switch {
	case err != nil:
		return nil, pathError("fs.show", path, err)
	case picture != nil:
		return view.Image{Data: picture, Alt: path}, nil
	case whyNot != nil:
		return view.WithWarnings(showBytes(ctx, req, path, body, info), []view.Error{*whyNot}), nil
	}
	return showBytes(ctx, req, path, body, info), nil
}

// readPicture is the whole of a file that begins as a picture rta draws. For one that
// cannot be drawn all the same, whyNot says so; a file that is something else is neither.
func readPicture(file io.Reader, beginning []byte) (data []byte, whyNot *view.Error, err error) {
	if _, bad := (view.Image{Data: beginning}).Info(); bad != nil && bad.Code == "core.image.format" {
		return nil, nil, nil
	}
	data, err = io.ReadAll(io.LimitReader(file, maxPicture+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxPicture {
		return nil, view.Errorf("fs.show.picture", "the picture is not drawn: its file is larger than %s", humanBytes(maxPicture)).
			WithHint("open it in a program made for pictures"), nil
	}
	if _, whyNot = (view.Image{Data: data}).Info(); whyNot != nil {
		return nil, whyNot, nil
	}
	return data, nil, nil
}

// showText is a text file as the text its name says it is.
func showText(path, body string, cut bool, info os.FileInfo) view.Text {
	if cut {
		// Whole lines, unless there is one line and no end to it.
		if end := strings.LastIndexByte(body, '\n'); end >= 0 {
			body = body[:end+1]
		}
	}
	text := view.TextOf(filepath.Base(path), body)
	text.Empty = path + " is empty."
	if cut {
		text.Warnings = append(text.Warnings, view.Error{
			Code:    "fs.show.cut",
			Message: leftOut(int64(len(body)), info.Size()),
			Hint:    "open it in a pager to read the rest",
		})
	}
	return text
}

// leftOut is what a file of whole bytes is told by when its first shown are all
// that is on the page: how much of it is not. Of the whole it was the figure a
// reader had to work out, and with a file just over the limit from two that read
// the same, "1.0 MiB of 1.0 MiB".
//
// A size not above what was read is no size: a file of /proc has none, and one
// that was written over has the size of what it was.
func leftOut(shown, whole int64) string {
	if whole <= shown {
		return "the first " + humanBytes(shown) + " are shown, the rest is not"
	}
	first, last := inOneUnit(shown, whole-shown)
	return "the first " + first + " are shown, the last " + last + " are not"
}

// inOneUnit is humanBytes for two sizes read side by side: both in the unit of
// the smaller, so that neither has to be converted to compare them. Two that are
// a unit apart anyway are each in their own, since nobody takes them for near.
func inOneUnit(a, b int64) (string, string) {
	small, large := min(a, b), max(a, b)
	if large/1024 >= small {
		return humanBytes(a), humanBytes(b)
	}
	unit, name := 1.0, "B"
	for _, next := range []string{"KiB", "MiB", "GiB", "TiB", "PiB"} {
		if float64(small)/unit < 1000 {
			break
		}
		unit, name = unit*1024, next
	}
	in := func(n int64) string {
		if name == "B" {
			return strconv.FormatInt(n, 10) + " B"
		}
		return strconv.FormatFloat(float64(n)/unit, 'f', 1, 64) + " " + name
	}
	return in(a), in(b)
}

// showBytes describes a file that is not text: what it is, by how it begins, and those
// bytes for the reader who knows a format this does not.
func showBytes(ctx context.Context, req plugin.Request, path string, body []byte, info os.FileInfo) view.View {
	p := plugin.NewPage(ctx, req)
	p.PutAs("summary", "summary", view.KeyValue{Pairs: []view.Pair{
		{Key: "path", Value: path},
		{Key: "kind", Value: kindOf(body)},
		{Key: "size", Value: humanBytes(info.Size())},
		{Key: "modified", Value: format.Ago(info.ModTime())},
		{Key: "permissions", Value: info.Mode().Perm().String()},
	}})
	// Without the line a dump opens with, which counts the bytes it was handed: that is
	// what was read of the file, and its size is above.
	_, lines, _ := strings.Cut(format.Dump(body[:min(len(body), maxDumped)], maxDumped), "\n")
	p.PutAs("beginning", "first bytes", view.Text{Body: lines})
	return p.View()
}

// kinds names what a file is by the bytes it begins with, which is what says it: a
// name is whatever somebody chose. Only what a person meets, and worded for them.
var kinds = []struct {
	at    int
	magic string
	name  string
}{
	{0, "\x89PNG\r\n\x1a\n", "a PNG picture"},
	{0, "\xff\xd8\xff", "a JPEG picture"},
	{0, "GIF8", "a GIF picture"},
	{8, "WEBP", "a WebP picture"},
	{0, "%PDF-", "a PDF document"},
	{0, "PK\x03\x04", "a ZIP archive, or a document kept as one"},
	{257, "ustar", "a tar archive"},
	{0, "\x1f\x8b", "data compressed with gzip"},
	{0, "\x28\xb5\x2f\xfd", "data compressed with zstd"},
	{0, "\xfd7zXZ\x00", "data compressed with xz"},
	{0, "BZh", "data compressed with bzip2"},
	{0, "\x7fELF", "a Linux program"},
	{0, "\xcf\xfa\xed\xfe", "a macOS program"},
	{0, "\xca\xfe\xba\xbe", "a macOS program for several processors, or a Java class"},
	{0, "\x00asm", "a WebAssembly module"},
	{0, "SQLite format 3\x00", "a SQLite database"},
	{4, "ftyp", "a video or a picture in an MP4 container"},
	{0, "ID3", "an MP3 recording"},
}

func kindOf(body []byte) string {
	for _, k := range kinds {
		if len(body) >= k.at && bytes.HasPrefix(body[k.at:], []byte(k.magic)) {
			return k.name
		}
	}
	return "binary data"
}

// showDir is a directory as what it holds, one level of it. Hidden entries are in it:
// a person who opens a folder to look asked what is there.
func showDir(ctx context.Context, req plugin.Request, path string) (view.View, error) {
	dir, err := pathin.OpenDir(req, path)
	if err != nil {
		return nil, pathError("fs.show", path, err)
	}
	defer func() { _ = dir.Close() }()
	items, err := dir.ReadDir()
	if err != nil {
		return nil, pathError("fs.show", path, err)
	}
	directoriesFirst(items)

	t := view.Table{
		Columns: []view.Column{
			{Name: "Name", Kind: view.KindName},
			{Name: "Size", Kind: view.KindBytes},
			{Name: "Modified", Kind: view.KindTimestamp},
		},
		Total: len(items),
		Empty: path + " is empty.",
	}
	for _, item := range items[:min(len(items), maxListed)] {
		if ctx.Err() != nil {
			return nil, view.Errorf("fs.show.cancelled", "listing %s was interrupted", path)
		}
		t.Add(entryRow(dir, item)...)
	}
	return t, nil
}

// entryRow is one entry of a directory: what it is called, with the mark that says what
// it is, and for a file how large it is. The name a key opens is the entry's own and
// has no mark (view.Name).
func entryRow(dir *pathin.Dir, item os.DirEntry) []view.Cell {
	name, size := view.Name(item.Name()), view.Plain("—")
	info, err := dir.Lstat(item.Name())
	if err != nil {
		return []view.Cell{name, view.Plain("unreadable"), view.Plain("—")}
	}
	switch {
	case info.IsDir():
		name.Text += "/"
	case info.Mode()&os.ModeSymlink != 0:
		if target, err := dir.Readlink(item.Name()); err == nil {
			name.Text += " → " + textclean.Name(target)
		}
	case info.Mode().IsRegular():
		size = view.Bytes(info.Size())
	}
	return []view.Cell{name, size, view.Ago(info.ModTime())}
}
