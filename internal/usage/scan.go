package usage

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"time"
)

// lineBound is the longest line a reader decodes. The longest line with a
// call's usage measured in Claude Code's history was 344 KB, and the longest
// of any kind 3.4 MB (a pasted image, a large tool output): a line past this
// is skipped, and counted in File.Long when it could have held usage, so
// that what was not counted is said rather than guessed at.
const lineBound = 4 << 20

// readSize is the reading buffer: most lines fit in it, and a longer one is
// gathered across reads.
const readSize = 64 << 10

// clockEvery is how many lines go between two looks at the deadline: often
// enough to stop within a few milliseconds of it, rarely enough that looking
// costs nothing beside decoding.
const clockEvery = 256

// clockBytes is how many bytes go between two looks at the deadline as well:
// 256 lines of a transcript can be a few hundred megabytes when its lines are
// long, and decoding a megabyte of them takes a few milliseconds.
const clockBytes = 1 << 20

// scanLines calls line with each complete line of f from offset from, without
// its newline, and says where it stopped and how many lines it skipped for
// being longer than bound while holding marker in their first bound bytes.
//
// A last line with no newline yet is left for a later scan: the CLI is
// writing it, and half a line read now would be a line lost. A scan stops at
// deadline, on a line boundary, so that the next one continues from there; a
// zero deadline is none. The slice line is given is reused for the next
// line.
func scanLines(f *os.File, from int64, bound int, marker []byte, deadline time.Time, line func([]byte)) (next int64, long int, err error) {
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return from, 0, err
	}
	r := bufio.NewReaderSize(f, readSize)
	next = from
	var held []byte
	looked := from
	for n := 1; ; n++ {
		held = held[:0]
		var size int64
		for {
			chunk, err := r.ReadSlice('\n')
			size += int64(len(chunk))
			if room := bound + 1 - len(held); room > 0 {
				held = append(held, chunk[:min(len(chunk), room)]...)
			}
			if err == nil {
				break
			}
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			if errors.Is(err, io.EOF) {
				return next, long, nil
			}
			return next, long, err
		}
		next += size
		if content := size - 1; content > int64(bound) {
			if bytes.Contains(held[:bound], marker) {
				long++
			}
		} else {
			line(held[:content])
		}
		if n%clockEvery == 0 || next-looked >= clockBytes {
			looked = next
			if !deadline.IsZero() && !time.Now().Before(deadline) {
				return next, long, nil
			}
		}
	}
}
