package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// everydayLines is the least the list below may hold: one that shrank to the
// lines a change happens to leave alone would say nothing about it.
const everydayLines = 200

// A mark on a line that did nothing teaches a person to say yes to the next
// one, and every rule that reads a line more closely is a chance of one. So the
// lines an agent and a person write all day are written down with what each is
// marked as, which for nearly all of them is nothing: a rule that marks one of
// them changes the list, where somebody sees it.
//
// A line is its mark, a tab, and the line, with \n where it breaks.
func TestAnEverydayLineIsMarkedAsWhatItDid(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "everyday.txt"))
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" || line[0] == '#' {
			continue
		}
		mark, command, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("%q has no mark before it", line)
		}
		read++
		if got := touches(strings.ReplaceAll(command, `\n`, "\n")); got != mark {
			t.Errorf("%s\n\tis marked %s, want %s", command, got, mark)
		}
	}
	if read < everydayLines {
		t.Errorf("the list holds %d lines, want at least %d", read, everydayLines)
	}
}
