// Package near answers "did you mean" for a word typed against a closed set:
// the config key somebody misspelt, the setting they guessed.
//
// A package of its own because the answer is wanted by a leaf that must not
// import the command tree (internal/config, which names the misspelt keys of a
// file) and by the commands that write those keys (internal/app), and the same
// rule has to hold in both or one of them suggests what the other would not.
package near

import (
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
)

// Asked is the question put to whoever typed a word that is near what there is.
//
// One spelling for every surface, for a hint and not for the message: what is wrong
// is that the word is nothing, which is sure, and what was meant is a guess. The
// names are bare, since a quote or a backtick round one is a mark somebody pastes
// back; a caller whose guess is a whole command line marks it as one.
func Asked(guesses ...string) string { return "did you mean " + format.Or(guesses) + "?" }

// AnotherWord is whether two words are one letter apart by having another letter in
// the same place, in a word too short for that to say anything: `nope` is one letter
// from `note`, and `cart` from `cert`, without being either misspelled. A letter
// dropped, doubled or swapped with its neighbour leaves the letters that were meant,
// so `gte` is still `get`.
//
// Not asked by Word, whose candidates are the few names one place takes: a key of
// four letters that is none of them is one of them misspelled. It is for a word that
// may be about anything, typed where a command or a capability is named.
func AnotherWord(a, b string) bool { return len([]rune(a)) <= shortWord && Replaced(a, b) }

// Replaced is whether two words are one letter apart by having another letter in the
// same place, and not by one that was dropped, added or swapped with its neighbour.
func Replaced(a, b string) bool {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	if len(ra) != len(rb) {
		return false
	}
	var differs []int
	for i := range ra {
		if ra[i] != rb[i] {
			differs = append(differs, i)
		}
	}
	return len(differs) == 1
}

// shortWord is the longest word of which one letter is so much that another in its
// place makes another word.
const shortWord = 4

// Distance is the optimal-string-alignment distance between two words:
// Levenshtein's insertions, deletions and substitutions, and a swap of two
// neighbouring letters as one edit, since that is how most typos are made.
func Distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}

// Qualified are the candidates that are word with a prefix before a dot, in the
// order given: `limit` is the last part of `usage.limit` and `tree.limit`,
// which is where a key that "nothing reads" went when a plugin states the same
// setting once for each capability that takes it. Word cannot find them, since
// the prefix is most of what separates them from the word.
//
// Every one of them. It stopped at three, which a guess can afford and a list
// of where a key went cannot: a plugin that states a limit apiece for five
// listings, as mysql does, was answered with three of the five as if they were
// all, and the two left out were as likely to be the one meant. The list is no
// longer than the plugin's capabilities that read the setting.
func Qualified(word string, candidates []string) []string {
	var out []string
	for _, c := range candidates {
		if i := strings.LastIndex(c, "."); i > 0 && strings.EqualFold(c[i+1:], word) {
			out = append(out, c)
		}
	}
	return out
}

// Word is the candidate word was most likely meant to be, or "" when none is
// close enough to be worth saying.
//
// Close is a small fraction of the word, not a fixed number of edits: two
// edits are the whole of a two-letter name, so a suggestion is kept when it is
// one edit away, or a third of the word's length for a longer one. A prefix of
// three letters or more is kept whatever its length, which is how `col` finds
// `columns`. The nearest wins, and the first of equals in the order given, so
// a caller that lists its candidates in a meaningful order gets a stable
// answer.
func Word(word string, candidates []string) string {
	word = strings.ToLower(word)
	allowed := max(1, len([]rune(word))/3)
	best, bestDistance := "", allowed+1
	for _, c := range candidates {
		lc := strings.ToLower(c)
		d := Distance(word, lc)
		if len(word) >= 3 && strings.HasPrefix(lc, word) {
			d = min(d, 1)
		}
		if d < bestDistance {
			best, bestDistance = c, d
		}
	}
	return best
}
