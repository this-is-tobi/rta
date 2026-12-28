package git

import (
	"encoding/binary"
	"errors"
	"io"
	"runtime"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// encoding is one a file is kept in on disk, that `working-tree-encoding` names
// and this reads into the UTF-8 git stores: UTF-16 or UTF-32, in units of so
// many bytes.
//
// Any other needs a table, and the tables of all that git's iconv knows would be
// in every rta for the few files kept so: a file in one is not compared
// (notCompared).
type encoding struct {
	name string // as the attributes give it
	unit int
	// order is that of the bytes of a unit, nil where only a byte order mark says
	// it: git reads no file without one as UTF-16 or UTF-32. Nor any with one as
	// an encoding that names its order, but for the one that says it has a mark
	// (marked).
	order  binary.ByteOrder
	marked bool
}

// encodings is each encoding by what follows UTF in its name (utfName).
var encodings = map[string]encoding{
	"16": {unit: 2}, "16LE": {unit: 2, order: binary.LittleEndian}, "16BE": {unit: 2, order: binary.BigEndian},
	"16LE-BOM": {unit: 2, order: unmarkedOrder(), marked: true},
	"32":       {unit: 4}, "32LE": {unit: 4, order: binary.LittleEndian}, "32BE": {unit: 4, order: binary.BigEndian},
}

// unmarkedOrder is the order git reads a file of UTF-16LE-BOM in where its mark
// is gone, which is not the one it names: git hands it to iconv as UTF-16, and
// each library takes that its own way, Apple's for big-endian and glibc for the
// machine's.
func unmarkedOrder() binary.ByteOrder {
	if runtime.GOOS == "darwin" {
		return binary.BigEndian
	}
	return binary.NativeEndian
}

// utfName is what follows UTF in name, as git compares the names of two
// encodings: in any case, with a hyphen before it or none. "" for a name of
// another kind.
func utfName(name string) string {
	rest, utf := strings.CutPrefix(strings.ToUpper(name), "UTF")
	if !utf {
		return ""
	}
	return strings.TrimPrefix(rest, "-")
}

// byMark reports whether git has iconv find the order of the bytes from the mark.
func (e encoding) byMark() bool { return e.order == nil || e.marked }

// at is the first unit of p, read in order.
func (e encoding) at(p []byte, order binary.ByteOrder) rune {
	if e.unit == 2 {
		return rune(order.Uint16(p))
	}
	// Past what a rune holds it is a negative one, which is no character either.
	return rune(order.Uint32(p)) //nolint:gosec // as above
}

var (
	// errTakenAsItIs is a file git does not read from the encoding its attributes
	// name, and compares as it is: one with a mark missing or refused (encoding).
	errTakenAsItIs = errors.New("not a file git reads from the encoding its attributes name")

	// errReadUnalike is a file that holds what is no text in its encoding: half a
	// surrogate pair, a number no character has, a unit cut short, or a mark past
	// the start in one whose order a mark says.
	//
	// **What git stores of one is for the iconv it was built with to say, and no two
	// say the same.** Of a number no character has, Apple's makes a question mark
	// and glibc's an error, at which git takes the file as it is. A mark past the
	// start, which two files joined have, Apple's drops, or turns the order of the
	// bytes after it by, and glibc's keeps. Any answer here would be wrong beside one
	// of them, so there is none (notCompared).
	errReadUnalike = errors.New("every build of git does not read what it holds alike")
)

// byteOrderMark opens a file to tell the order of its bytes, and is no part of
// what git stores of it. swappedMark is one read in the other order.
const (
	byteOrderMark = 0xFEFF
	swappedMark   = 0xFFFE
)

// utf8Writer writes what it is given, in another encoding, to another writer as
// UTF-8, or fails with one of the two errors above.
type utf8Writer struct {
	to    io.WriteCloser
	from  encoding
	order binary.ByteOrder // nil until the first unit is read
	held  []byte           // the start of a unit, whose end is not read yet
	high  rune             // the first half of a surrogate pair, the same
}

func (w *utf8Writer) Write(p []byte) (int, error) {
	n := len(p)
	if len(w.held) > 0 {
		p = append(w.held, p...)
	}
	out := make([]byte, 0, len(p)+len(p)/2)
	for ; len(p) >= w.from.unit; p = p[w.from.unit:] {
		if w.order == nil {
			marked, err := w.begin(p)
			if err != nil {
				return 0, err
			}
			if marked {
				continue
			}
		}
		r := w.from.at(p, w.order)
		switch {
		case w.high != 0:
			if r = utf16.DecodeRune(w.high, r); r == utf8.RuneError {
				return 0, errReadUnalike
			}
			w.high = 0
		case w.from.unit == 2 && r >= 0xD800 && r < 0xDC00:
			w.high = r
			continue
		case !utf8.ValidRune(r), w.from.byMark() && (r == byteOrderMark || r == swappedMark):
			return 0, errReadUnalike
		}
		out = utf8.AppendRune(out, r)
	}
	w.held = append([]byte(nil), p...)
	_, err := w.to.Write(out)
	return n, err
}

// begin settles the order of the bytes from p, which starts with the file's
// first unit, and says whether that is a mark.
func (w *utf8Writer) begin(p []byte) (marked bool, _ error) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		if w.from.at(p, order) == byteOrderMark {
			w.order, marked = order, true
		}
	}
	if marked && w.from.order != nil && !w.from.marked || !marked && w.from.order == nil {
		return false, errTakenAsItIs
	}
	if !marked {
		w.order = w.from.order
	}
	return marked, nil
}

func (w *utf8Writer) Close() error {
	switch {
	case len(w.held) > 0 && w.order == nil && w.from.order == nil:
		// Too short to have the mark it lacks.
		return errTakenAsItIs
	case len(w.held) > 0 || w.high != 0:
		return errReadUnalike
	}
	return w.to.Close()
}
