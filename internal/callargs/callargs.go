// Package callargs is the arguments of a call as they are kept in a file: in the question
// that waits for a person, and in the line of the ledger.
package callargs

import (
	"bytes"
	"encoding/json"
)

// Args are a call's arguments by name.
type Args map[string]any

// UnmarshalJSON keeps every number as it is written.
//
// A float64, which encoding/json makes of one by itself, holds a whole number up to 2^53 and
// writes a 1.0 as 1. Read back that way the ledger named the record beside the one that was
// asked for, a limit of 1000000 was shown as 1e+06, and a question did not agree with its own
// digest, which is of the arguments as they are written: it was taken for one that somebody
// had rewritten, and the call waited for an answer that nobody could give.
func (a *Args) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode((*map[string]any)(a))
}
