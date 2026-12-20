package yamlguard

import (
	"errors"
	"strings"
	"testing"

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
		if err := NodeToValue(file.Docs[0].Body, &v); !errors.Is(err, ErrDecoder) {
			t.Errorf("NodeToValue(%q) = %v, want ErrDecoder", doc, err)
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

// Everything else is the decoder's own answer, passed on as it was: callers
// read it with yaml.FormatError and errors.As.
func TestTheDecodersOwnAnswerIsPassedOnAsItIs(t *testing.T) {
	var v struct{ A int }
	err := Unmarshal([]byte("a: 1\nb: 2\n"), &v, yaml.Strict())
	var unknown *yaml.UnknownFieldError
	if !errors.As(err, &unknown) || errors.Is(err, ErrDecoder) {
		t.Fatalf("Unmarshal = %v, want the decoder's unknown-field error", err)
	}
	if err := Unmarshal([]byte("a: 1\n"), &v); err != nil || v.A != 1 {
		t.Fatalf("Unmarshal = %v with a = %d, want a = 1", err, v.A)
	}
}
