//go:build !race

package audit

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// overAndOver are what a line made to be read again and again has many of.
var overAndOver = []string{
	"$(a ", "$(a) ", "`a` ", "${", "${a:-", "(", "a;", "-c ", "-c 'a' ", `"a" `, "a=b&", "a=b ", "--a b ", "--password hunter2 ", `{"a":"b"}`,
	"curl -u a:b ", "a", "'", "\\", "https://a:b@c/?d=e&", "X-A: b ",
	"# ", "# it's\n", "<<E ", "<<E\n", "a <<E\nit's\nE\n", "a <<E\n# <<E\nE\n", "ssh 'a b' ", "echo a | ", "$(echo a) ", "$(echo aaaa", "echo a | sudo -S ",
	"# $(echo a) ", "a <<E\n", "${a:=b} ", "a=b;c=d;", "password=a;",
}

// The rules and hooks of a project are somebody else's to write, and a line made to be read
// again for each part of it would hold the audit for as long as they like.
//
// Not under the race detector, which counts what it allocates itself.
func TestALongLineCostsNoMoreThanItsLength(t *testing.T) {
	allocated := func(line string) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		ofServer.words("svc", commandWords([]string{"-c", line}))
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	for _, part := range overAndOver {
		const short, times = maxLine / 8, 8
		long := allocated(strings.Repeat(part, short*times/len(part)))
		if limit := 3 * times * (allocated(strings.Repeat(part, short/len(part))) + 256<<10); long > limit {
			t.Errorf("%q over and over allocates %d KiB, more than %d", part, long>>10, limit>>10)
		}
		// Past the longest there is, the rest is not read.
		if longer := allocated(strings.Repeat(part, 8*maxLine/len(part))); longer > 2*long+1<<20 {
			t.Errorf("%q past any length allocates %d KiB, and %d at it", part, longer>>10, long>>10)
		}
	}
}

// What is looked for again in the rest of the line is not among what it allocates: the end
// of a document that has none, and a comment in a comment. Either takes this many times
// the seconds it is given here where nothing stops it, and a hundredth of them otherwise.
func TestALongLineIsReadInNoTime(t *testing.T) {
	for _, part := range overAndOver {
		began := time.Now()
		ofServer.words("svc", commandWords([]string{"-c", strings.Repeat(part, maxLine/len(part))}))
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("%q over and over takes %s to read", part, took)
		}
	}
}
