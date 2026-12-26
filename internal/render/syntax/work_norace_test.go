//go:build !race

// One goroutine reads some megabytes here: the race detector finds nothing in that, and
// takes fifteen times as long to say so. The fuzz corpus holds the same figure under it.

package syntax

import (
	"strings"
	"testing"
)

// Text comes from anybody: a response's body, a repository's file. What would make a
// scanner look at the rest of it once for each of its characters is an opening nothing
// closes, so each is repeated here.
func TestTheWorkIsInTheLengthOfTheText(t *testing.T) {
	openings := []string{"\"", "'", "`", "\"\\", "/*", "/* ", "<!--", "<", "<a ", "<a b='", "<![CDATA[", "<?", "<<A\n", "<<A ", "${", "$", "'''", "\"\"\"",
		"a: |\n", "- ", "{", "[", "a", "a:", "a ", "a=", "@@ -1 +1 @@\n", "@@ ", "##[", "level=", "10:20:01 ", "[10:20:01", "A ", "[a", "-", "&", " ", "\n", "\\\n", "[[", "a {", "a \"", "'a' "}
	const size = 1 << 16
	for _, word := range Words() {
		for _, open := range openings {
			checkWork(t, word, strings.Repeat(open, size/len(open)))
			checkWork(t, word, "a: '"+strings.Repeat(open, size/len(open)))
		}
	}
}
