package yamlguard

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/token"
)

// ErrDecoder is what every read of this package wraps when the library itself,
// its parser or its decoder, failed on a document instead of answering it.
var ErrDecoder = errors.New("crashes the YAML decoder")

// Unmarshal decodes a document that Parse does not refuse: the check and the
// decode are one call, so that nothing decodes text without the check, and they
// are of one tree, so that the text is parsed by the one parser that has been
// spared what it does badly (fill.go) and not again by the decoder's own.
//
// An error is the decoder's, for errors.As to find, in words that repeat no line
// of the text and no value of it (inWords).
func Unmarshal(data []byte, v any, opts ...yaml.DecodeOption) error {
	root, err := Parse(data)
	if err != nil {
		return err
	}
	return NodeToValue(root, v, opts...)
}

// maxMoves is how much the parser may shift about to fill in a document by
// itself, in tokens: what is missing from it, times what there is.
const maxMoves = 1 << 28

// UnmarshalWithComments is Unmarshal that collects the comments of the document
// too, by the path of what each is on.
//
// The parser places a comment by the tokens around it, so it has to be given
// them as they are, with nothing filled in, and does what Unmarshal spares it.
// What that comes to is known once the text has been judged, and a document it
// comes to too much for is refused here, where it is read without its comments.
//
// It reads the first document and says nothing of a second, so it is for a text
// that Parse has not refused.
func UnmarshalWithComments(data []byte, v any, comments yaml.CommentMap) (err error) {
	judged, err := lex(data, maxTokens, maxDocuments)
	if err != nil {
		return err
	}
	for _, tk := range judged.tokens {
		if tk.Type == token.AnchorType || tk.Type == token.AliasType {
			return ErrAnchors
		}
	}
	if len(judged.missing)*len(judged.tokens) > maxMoves {
		return refusal{ErrLeft, fmt.Sprintf("holds comments among %d keys and blank values, more than rta keeps them in", len(judged.missing))}
	}
	defer answerPanic(&err)
	return inWords(yaml.UnmarshalWithOptions(data, v, yaml.CommentToMap(comments)))
}

// NodeToValue is yaml.NodeToValue, except that a panic in the decoder is an
// error wrapping ErrDecoder, and that nothing decodes to nothing.
//
// goccy/go-yaml (v1.19.2, the latest release) panics on a tagged single value
// where the target declares a list (`never: !x pg.dump` into a []string): its
// tag node passes for a list node, has no list to iterate when the value is
// not one, and the decoder dereferences the list that is not there. Fuzzing a
// manifest found it. The guard does not refuse tags instead, because a tag is
// legal YAML and a profile's set: holds values a plugin reads however YAML says
// them, !!binary included; it is the crash that is answered. The files decoded
// here are written by somebody else — a manifest from an index, a policy a
// cloned repository ships — and a document that crashes the decoder has to
// cost the person a refused file and never the command, whichever of the
// decoder's bugs it hits.
//
// Each call builds a decoder of its own, so one that panicked leaves nothing
// behind for the next. The value decoded into is left as far as it got, which
// is what a caller already discards on any error.
func NodeToValue(node ast.Node, v any, opts ...yaml.DecodeOption) (err error) {
	if node == nil {
		return nil
	}
	defer answerPanic(&err)
	return inWords(yaml.NodeToValue(node, v, opts...))
}

func answerPanic(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("%w (%v); a tag (!name / !!type) is the known cause, on a single value where a list belongs, "+
			"or on none in a file that has a %%TAG line", ErrDecoder, r)
	}
}

// spoken is an error of the library's in words of a known length.
type spoken struct {
	error
	says string
}

func (s spoken) Error() string { return s.says }
func (s spoken) Unwrap() error { return s.error }

// maxSaid is how much of a sentence is said whole, and past it how much of its
// beginning and of its end is.
const maxSaid = 300

// quoted is what a sentence of the library's repeats of the text, with the word
// before it.
var quoted = regexp.MustCompile(`(\S+) "(?:[^"\\]|\\.)*"`)

// withoutValues is a sentence of the library's with what it repeats of the text
// left out, unless the word before says that it is a name: the key that is there
// twice, the field nobody knows. Whatever else it repeats is a value, and the one
// that YAML has no reading of without quotes is as likely as any to be a
// password. The line and column say which it is.
func withoutValues(says string) string {
	says = quoted.ReplaceAllStringFunc(says, func(repeated string) string {
		word, _, _ := strings.Cut(repeated, " ")
		switch word {
		case "key", "field", "alias", "version":
			return repeated
		}
		return word + " …"
	})
	at, sentence, _ := strings.Cut(says, "] ")
	if ours, ok := plainly[sentence]; ok {
		return at + "] " + ours
	}
	return says
}

// plainly is what the library's sentences say, for the mistakes a person makes in a
// first file whose sentence names a thing of the parser's and not what to change. It
// is asked for the whole sentence, so one that a later release words otherwise comes
// through as the library's own.
var plainly = map[string]string{
	"invalid header option: …":                                     "a text that begins with | or > has to be in quotes",
	"unexpected directive value. document not started":             "a text that begins with % has to be in quotes",
	"found character '\t' that cannot start any token":             "a tab indents this line, and YAML takes spaces only",
	"found a tab character where an indentation space is expected": "a tab indents this line, and YAML takes spaces only",
	"non-map value is specified":                                   "this line is not a key and its value, written `key: value`",
	"unexpected key name":                                          "this line is not a key and its value, written `key: value`",
	"mapping value is not allowed in this context":                 "a key with its value on its line takes no other key beside or under it",
	"value is not allowed in this context":                         "this is not lined up with anything above it",
	"tab character cannot use as a map key directly":               "a tab indents this line, and YAML takes spaces only",
	"sequence end token ']' not found":                             "the list that [ opens here is not closed with ]",
	"could not find flow mapping end token '}'":                    "the block that { opens here is not closed with }",
	"',' or ']' must be specified":                                 "a list in brackets takes a comma between its entries and a ] at its end",
	"',' or '}' must be specified":                                 "a block in braces takes a comma between its keys and a } at its end",
}

// inWords is an error of the library's as the line and column and what is wrong
// there, without the lines of the document it is about.
//
// The library's own words end in those lines, for whoever reads them at a
// terminal: the one at fault whole, however long, and up to three before it. A
// file that somebody else wrote chooses how much that is, and working them out
// goes with the square of it; and the lines before a mistake in a config are as
// likely as any to hold a password. The sentence itself repeats no value, and a
// long name in it is cut in the middle, where what is wrong is said on both
// sides of it.
func inWords(err error) error {
	if err == nil {
		return nil
	}
	says := withoutValues(strings.TrimSpace(yaml.FormatError(err, false, false)))
	if len(says) > maxSaid {
		head, tail := says[:maxSaid*2/3], says[len(says)-maxSaid/3:]
		for !utf8.ValidString(head) && len(head) > 0 && maxSaid*2/3-len(head) < utf8.UTFMax {
			head = head[:len(head)-1]
		}
		for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
			tail = tail[1:]
		}
		says = head + "…" + tail
	}
	return spoken{err, says}
}
