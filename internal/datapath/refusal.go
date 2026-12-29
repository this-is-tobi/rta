package datapath

import (
	"errors"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Read is Parse for the text of an input, whose refusal is coded and names the input.
func Read(code, input, text string) (Path, *view.Error) {
	path, err := Parse(text)
	if err == nil {
		return path, nil
	}
	verr := view.Errorf(code, "not a path: %v", err).WithInput(input)
	var wrong *Error
	if errors.As(err, &wrong) {
		verr = verr.WithHint(wrong.Hint)
	}
	return path, verr
}
