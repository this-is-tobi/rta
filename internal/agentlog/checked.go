package agentlog

import (
	"encoding/json"
	"io"
	"iter"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// checked is a line of the record that holds an entry, and whether it carries the seal
// rta would have written for it.
type checked struct {
	Entry
	sealed bool
}

// blockLines is how many lines are read before they are checked together: enough that
// sharing them out costs little beside the checking, and few enough that what is held of
// the record at once does not grow with it. A var for a test, whose records are short.
var blockLines = 2048

// checkedLines is each entry of seg in the order it stands there, and last what ended the
// reading, when something did. sealing says whether the seals are still asked about, which
// they are not once the record is known to be broken.
//
// **Reading a line and checking its seal needs nothing of any other line, so the
// processors share that out, and it is all but a little of what a verification costs.**
// Whether each entry follows the one before it does need the others, and is asked by the
// one walk that receives them here in order. What is checked, and in which order it is
// judged, is as it was.
//
// Not a shorter walk instead, from where the last one ended. Whoever can change a line of
// the record can write a file that says how far it was verified, and a process that
// remembers it for itself would go on saying that a record verifies whose old lines were
// changed after it looked.
func checkedLines(seg openSegment, key []byte, sealing func() bool) iter.Seq2[checked, error] {
	return func(yield func(checked, error) bool) {
		sc := newLineReader(io.LimitReader(seg.f, seg.size))
		lines, block := make([]string, 0, blockLines), make([]blockLine, blockLines)
		for more := true; more; {
			lines = lines[:0]
			for len(lines) < blockLines {
				if more = sc.Scan(); !more {
					break
				}
				if line := strings.TrimSpace(sc.Text()); line != "" {
					lines = append(lines, line)
				}
			}
			checkBlock(block, lines, key, sealing())
			for _, c := range block[:len(lines)] {
				if c.entry && !yield(c.checked, nil) {
					return
				}
			}
		}
		if err := sc.Err(); err != nil {
			yield(checked{}, err)
		}
	}
}

// blockLine is a line of a block, which may hold no entry.
type blockLine struct {
	checked
	entry bool
}

// runLines is how many lines of a block a processor takes at a time: the processors of
// one machine are not all as fast, and shares of equal size would wait for the slowest.
const runLines = 64

// takeLines runs whenever a processor takes lines of a block: a test's way to see that
// more than one does.
var takeLines = func() {}

// checkBlock reads and checks lines into out, shared between the processors there are.
func checkBlock(out []blockLine, lines []string, key []byte, sealing bool) {
	var checking sync.WaitGroup
	var taken atomic.Int64
	for range min(runtime.GOMAXPROCS(0), (len(lines)+runLines-1)/runLines) {
		checking.Go(func() {
			for {
				to := int(taken.Add(runLines))
				from := to - runLines
				if from >= len(lines) {
					return
				}
				takeLines()
				for i := from; i < min(to, len(lines)); i++ {
					out[i] = checkLine([]byte(lines[i]), key, sealing)
				}
			}
		})
	}
	checking.Wait()
}

func checkLine(line, key []byte, sealing bool) blockLine {
	var c blockLine
	if json.Unmarshal(line, &c.Entry) != nil {
		return blockLine{}
	}
	c.entry = true
	c.sealed = sealing && verifies(key, line, c.Entry)
	return c
}
