package yamlguard

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
)

// goccy/go-yaml panics on a tagged single value where the target declares a
// list, and the files decoded here are written by somebody else: a document
// that crashes the decoder is an error the caller can refuse the file with,
// whichever way it decodes.
func TestADocumentThatCrashesTheDecoderIsAnError(t *testing.T) {
	for _, doc := range []string{"l: !x y\n", "l: !!str y\n", "l:\n  ! \n"} {
		var v struct{ L []string }
		if err := Unmarshal([]byte(doc), &v); !errors.Is(err, ErrDecoder) {
			t.Errorf("Unmarshal(%q) = %v, want ErrDecoder", doc, err)
		}
		file, err := Parse([]byte(doc))
		if err != nil {
			t.Fatalf("Parse(%q): %v", doc, err)
		}
		if err := NodeToValue(file, &v); !errors.Is(err, ErrDecoder) {
			t.Errorf("NodeToValue(%q) = %v, want ErrDecoder", doc, err)
		}
	}
}

// The library's parser panics on some of what the decoder never gets to see, and
// reads the same files: a list that is a tag and no more, where the document has
// given `!!` another meaning. Every way in answers it.
func TestADocumentThatCrashesTheParserIsAnError(t *testing.T) {
	for _, doc := range []string{"%TAG !! !x\n---\na: !!seq\n", "%TAG !! !x\n---\n[!!seq\n", "a: 1\n...\n%TAG !! !x\n---\n!!map\n"} {
		var v any
		_, one := Parse([]byte(doc))
		_, all := ParseWithAliases([]byte(doc), unbounded)
		for way, err := range map[string]error{
			"Parse":                 one,
			"ParseWithAliases":      all,
			"Unmarshal":             Unmarshal([]byte(doc), &v),
			"UnmarshalWithComments": UnmarshalWithComments([]byte(doc), &v, yaml.CommentMap{}),
		} {
			if !errors.Is(err, ErrDecoder) || Refused(err) {
				t.Errorf("%s(%q) = %v, want ErrDecoder", way, doc, err)
			}
		}
	}
}

// The person reading the refusal is told what crashed and what is known to
// crash it, so they can find the line without a stack trace.
func TestADecoderCrashSaysWhatCrashedAndAKnownCause(t *testing.T) {
	var v struct{ L []string }
	err := Unmarshal([]byte("l: !x y\n"), &v)
	if err == nil || !strings.Contains(err.Error(), "nil pointer") || !strings.Contains(err.Error(), "a tag") {
		t.Fatalf("Unmarshal = %v, want the panic and the known cause", err)
	}
}

// A password is what a person forgets to put in quotes, and what YAML then has no
// reading of: what is refused for one says where it is, and not what it is.
func TestARefusalRepeatsNoValue(t *testing.T) {
	secret := "hunter2-" + fmt.Sprint(maxSaid)
	const quotes = "a text that begins with | or > has to be in quotes"
	for doc, says := range map[string]string{
		"password: |" + secret + "\n":                "[1:11] " + quotes,
		"password: >" + secret + "\n":                "[1:11] " + quotes,
		"password: |and \" then \\ " + secret + "\n": "[1:11] " + quotes,
		"password: !!bool " + secret + "\n":          "[1:17] cannot convert … to boolean",
		"password: !!bool \"" + secret + "\"\n":      "[1:17] cannot convert … to boolean",
		"password: @" + secret + "\n":                "[1:11] '@' is a reserved character",
		"password: \"" + secret + "\\z\"\n":          "",
		"password: '" + secret + "\n":                "[1:11] could not find end character of single-quoted text",
		"password: %" + secret + "\n":                "[1:11] ",
		"password: *" + secret + "\n":                "anchor or alias",
		"password: {" + secret + "\n":                "[1:12] ",
		"password: " + secret + ": x\n":              "[1:11] ",
	} {
		var v any
		err := Unmarshal([]byte(doc), &v)
		if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want it to say %q", doc, err, says)
		}
	}
	// What a target declares, a value may not be.
	var typed struct {
		Password int
		Every    time.Duration
		Of       []string
		In       map[string]int
	}
	for _, field := range []string{"password", "every", "of", "in", "in: {k"} {
		doc := field + ": " + secret + strings.Repeat("}", strings.Count(field, "{")) + "\n"
		if err := Unmarshal([]byte(doc), &typed); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%q: %v", doc, err)
		}
	}
	// A name is what says which of them it is.
	var v any
	if err := Unmarshal([]byte("in: 1\n\"i\\\"n\": 1\n\"i\\\"n\": 2\n"), &v); err == nil || !strings.Contains(err.Error(), `mapping key "i\"n" already defined`) {
		t.Errorf("a key given twice: %v", err)
	}
}

// The mistakes of a first file say what to change on the line, where the library
// names a token, a node or a context of its own.
func TestASlipOfTheKeyboardSaysWhatToChange(t *testing.T) {
	const (
		tab    = "a tab indents this line, and YAML takes spaces only"
		noKey  = "this line is not a key and its value, written `key: value`"
		beside = "a key with its value on its line takes no other key beside or under it"
	)
	for doc, says := range map[string]string{
		"a:\n\tb: c\n":         "[2:1] " + tab,
		"a: |\n\tb\n":          "[2:1] " + tab,
		"a: b\nfoo\n":          "[2:1] " + noKey,
		"foo\nc: d\n":          "[1:1] " + noKey,
		"a: b: c\n":            "[1:4] " + beside,
		"a: b\n  c: d\n":       "[1:4] " + beside,
		"a:\n  b: 3\n c: 4\n":  "[3:2] this is not lined up with anything above it",
		"a: %b\n":              "[1:4] a text that begins with % has to be in quotes",
		"\ta: b\n":             "[1:2] " + tab,
		"a:\n  b: c\n\td: e\n": "[3:1] " + tab,
		"a: [b, c\n":           "[1:4] the list that [ opens here is not closed with ]",
		"a: {b: c\n":           "[1:4] the block that { opens here is not closed with }",
		"a: [b, c\nd: e\n":     "[2:1] a list in brackets takes a comma between its entries and a ] at its end",
		"a: {b: c\nd: e\n":     "[2:1] a block in braces takes a comma between its keys and a } at its end",
	} {
		_, err := Parse([]byte(doc))
		if err == nil || err.Error() != says {
			t.Errorf("%q: %v, want %q", doc, err, says)
		}
	}
}

// Everything else is the decoder's own answer, for callers to find with
// errors.As.
func TestTheDecodersOwnAnswerIsPassedOn(t *testing.T) {
	var v struct{ A int }
	err := Unmarshal([]byte("a: 1\nb: 2\n"), &v, yaml.Strict())
	var unknown *yaml.UnknownFieldError
	if !errors.As(err, &unknown) || errors.Is(err, ErrDecoder) {
		t.Fatalf("Unmarshal = %v, want the decoder's unknown-field error", err)
	}
	if got := err.Error(); got != `[2:1] unknown field "b"` {
		t.Errorf("says %q", got)
	}
	if err := Unmarshal([]byte("a: 1\n"), &v); err != nil || v.A != 1 {
		t.Fatalf("Unmarshal = %v with a = %d, want a = 1", err, v.A)
	}
}

// Comments are found by the tokens around them, so they are read with nothing
// filled in, at the cost Unmarshal spares: only as far as that goes.
func TestCommentsAreReadWhereThatCostsLittle(t *testing.T) {
	var v map[string]any
	comments := yaml.CommentMap{}
	if err := UnmarshalWithComments([]byte("# top\na: 1 # one\nb:\n  # two\n  c:\n  d: 2\ne:\nf: 3\n"), &v, comments); err != nil {
		t.Fatal(err)
	}
	if len(v) != 4 || len(comments["$.a"]) != 2 || len(comments["$.b.c"]) != 1 {
		t.Errorf("read %v with the comments %v", v, comments)
	}

	long := []byte("# top\n" + distinctKeys(400<<10, "k%d:\n"))
	var err error
	if got := allocated(func() { err = UnmarshalWithComments(long, &v, yaml.CommentMap{}) }); !errors.Is(err, ErrLeft) || got > 200<<20 {
		t.Errorf("a page of keys: %v, for %d MiB", err, got>>20)
	}
	if err := Unmarshal(long, &v); err != nil {
		t.Errorf("the same without its comments: %v", err)
	}

	for doc, want := range map[string]error{
		"a: &x 1\n": ErrAnchors, "a: *x\n": ErrAnchors, "a: " + strings.Repeat("[", 20_000): ErrNesting,
	} {
		if err := UnmarshalWithComments([]byte(doc), &v, comments); !errors.Is(err, want) {
			t.Errorf("%.20q: %v, want %v", doc, err, want)
		}
	}
	var list struct{ L []string }
	if err := UnmarshalWithComments([]byte("l: !x y # why\n"), &list, comments); !errors.Is(err, ErrDecoder) {
		t.Errorf("a document that crashes the decoder: %v", err)
	}
	if err := UnmarshalWithComments([]byte("zebra: x\na: [1\n"), &v, comments); err == nil || strings.Contains(err.Error(), "zebra") {
		t.Errorf("a mistake repeats the document: %v", err)
	}
}
