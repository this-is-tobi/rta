package yamlguard

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// ErrDecoder is what Unmarshal and NodeToValue wrap when the decoder itself
// failed on a document instead of answering it.
var ErrDecoder = errors.New("crashes the YAML decoder")

// Unmarshal is yaml.UnmarshalWithOptions, except that a panic in the decoder is
// an error wrapping ErrDecoder. Anything else is the decoder's own answer, as
// it was, for a caller that reads it with yaml.FormatError or errors.As.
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
func Unmarshal(data []byte, v any, opts ...yaml.DecodeOption) (err error) {
	defer answerPanic(&err)
	return yaml.UnmarshalWithOptions(data, v, opts...)
}

// NodeToValue is yaml.NodeToValue, answered as Unmarshal answers.
func NodeToValue(node ast.Node, v any, opts ...yaml.DecodeOption) (err error) {
	defer answerPanic(&err)
	return yaml.NodeToValue(node, v, opts...)
}

func answerPanic(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("%w (%v); a tag (!name / !!type) on a single value where a list belongs "+
			"is one known cause", ErrDecoder, r)
	}
}
