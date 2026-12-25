package audit

import (
	"slices"
	"strings"
	"testing"

	ways "github.com/this-is-tobi/rta/internal/runners"
)

// A rule that begins with a program which runs another says nothing about what runs, whichever
// it is and however it is told.
func TestARuleForAProgramThatRunsAnotherIsForAny(t *testing.T) {
	for _, way := range ways.All() {
		rule := "Bash(" + way.Front() + ":*)"
		open := shellRule(rule) == shellInterpreter
		switch {
		case !open && way.NotOpen == "":
			t.Errorf("%s is a rule for one program, and lets %q run", rule, way.Line())
		case open && way.NotOpen != "":
			t.Errorf("%s is for any command, and is not to be: %s", rule, way.NotOpen)
		}
	}
}

// What this package has of a program that runs another, the hook that reads commands is held to
// as well, by the list that both are.
func TestEveryProgramThatRunsAnotherIsInTheListOfBoth(t *testing.T) {
	all := ways.All()
	for name, how := range runners() {
		if strings.HasPrefix(name, "-m ") {
			name = "python3 " + name
		}
		if how != goesOn && !slices.ContainsFunc(all, func(w ways.Way) bool { return w.Says(name) }) {
			t.Errorf("no line of internal/runners is for %q", name)
		}
	}
}
