package app

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// --fail-on makes what an answer found its exit status.
//
// The status of a capability says whether it did what it was asked, and of an audit
// whether every check could be made (findings.Report.Answer): a page of findings is an
// answer, and answering is success. A job that has to stop on one had to read the json
// for it, by the number of a column, and a script that names no such row passed.
//
// **The host's, and an input of nothing.** What is red is the renderer's to say, for a
// plugin's listing as for an audit, so nothing about it is declared, crosses the wire or
// is offered to an agent: a model reads the answer, and an exit status is a shell's.
//
// **And typed, each time.** Not a key of the config file nor a variable, where it would
// change the status of every script on the machine that reads a listing.

// failOnFlag is the flag, a name no input may take (plugin.ReservedInputs).
const failOnFlag = "fail-on"

// The two words --fail-on takes, from the milder: an answer that reaches the second has
// reached the first.
const (
	failOnWarn = "warn"
	failOnFail = "fail"
)

const (
	// codeFound is an answer in which something reached the grade: exit 4, which no
	// other error has, so that a script tells what was found from what went wrong.
	codeFound = "core.failon.found"
	// codeUngraded is an answer in which nothing carries a grade. It exits 1 and not
	// 2, though the fix is on the command line: 2 says that nothing ran, and this is
	// known only of an answer, which a write has given by then.
	codeUngraded = "core.failon.ungraded"
	// codeCut is a list with nothing wrong in the rows it was cut to. It exits 1, as a
	// check that could not be made does.
	codeCut = "core.failon.cut"
)

// failOnGrade is the flag's value, one of the two words or "" where it was not given.
type failOnGrade string

func (g *failOnGrade) String() string { return string(*g) }

// Type is what a refusal of a value finds the words by (refuseFlagValue).
func (g *failOnGrade) Type() string { return failOnFlag }

func (g *failOnGrade) Set(word string) error {
	if word != failOnWarn && word != failOnFail {
		return errors.New("it is warn or fail")
	}
	*g = failOnGrade(word)
	return nil
}

// addFailOnFlag gives a capability's command the flag. To each of them, and not to the
// root for every command to inherit: `rta doctor` and `rta plugin list` end on what they
// have to say themselves, and a flag one of them takes and passes over is a job that
// never fails.
func addFailOnFlag(cmd *cobra.Command, c plugin.Capability) {
	if cmd.Flags().Lookup(failOnFlag) != nil {
		return
	}
	cmd.Flags().Var(new(failOnGrade), failOnFlag, "exit 4 when something in the answer is this bad: warn or fail")
	// Listed on a read, which is what is looked at for what is wrong. The answer of a
	// write is what it did, and most are a sentence.
	if c.Safety != plugin.Read {
		_ = cmd.Flags().SetAnnotation(failOnFlag, annotUnlisted, []string{"true"})
	}
	completeFlag(cmd, failOnFlag, func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return []cobra.Completion{
			failOnWarn + "\texit 4 on a warning or a failure, what is drawn amber or red",
			failOnFail + "\texit 4 on a failure, what is drawn red",
		}, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
	})
}

// failOnAsked is the grade cmd was told to fail on, "" for none.
func failOnAsked(cmd *cobra.Command) string {
	if f := cmd.Flags().Lookup(failOnFlag); f != nil {
		return f.Value.String()
	}
	return ""
}

// judged is how a call ends once its answers are drawn. failed is how it ends without
// --fail-on: nil, or what the call was refused with, which has been said. answers are
// what it drew, one of them but over an environment of several targets, each titled by
// its target.
//
// A list cut to a number of rows nobody typed is not passed on the ones it has: the row
// that is wrong may be the next. Typed, `--limit 1` is the question, was the last run
// red, and an answer to it.
func judged(cmd *cobra.Command, c plugin.Capability, answers []view.Section, failed error, opts cli.Options) error {
	grade := failOnAsked(cmd)
	if grade == "" {
		return failed
	}
	found := tallyOf(answers)
	reached := found.Bad
	if grade == failOnWarn {
		reached += found.Warn
	}
	switch {
	case reached > 0:
		return refuse(cmd, foundError(found, grade), opts)
	case failed != nil:
		return failed
	case !found.Graded:
		return refuse(cmd, &view.Error{Code: codeUngraded,
			Message: "nothing in this answer says whether it is good or bad, so there is nothing for --" + failOnFlag + " to go by",
			Hint:    "--" + failOnFlag + " goes by what an answer draws in amber or red: a status, or how full something is"}, opts)
	case found.Cut && !cmd.Flags().Changed(limitInput):
		return refuse(cmd, cutError(c, found, grade), opts)
	}
	return nil
}

// tallyOf is the tally of all of answers: graded only if each of them is, and the worst
// of the first that has one as bad, with the target it is of.
func tallyOf(answers []view.Section) cli.Tally {
	all := cli.Tally{Graded: len(answers) > 0}
	for _, a := range answers {
		t := cli.Tally{}
		if a.View != nil {
			t = cli.TallyOf(a.View)
		}
		if t.Bad > 0 && all.Bad == 0 || t.Warn > 0 && all.Bad+all.Warn == 0 {
			if all.Worst = t.Worst; a.Title != "" {
				all.Worst += " (" + a.Title + ")"
			}
		}
		all.Bad, all.Warn, all.Graded = all.Bad+t.Bad, all.Warn+t.Warn, all.Graded && t.Graded
		if t.Cut && !all.Cut {
			all.Cut, all.Rows, all.Total = true, t.Rows, t.Total
		}
	}
	return all
}

// foundError says how much reached grade and what the worst of it is, on the one line a
// job's log is read for. What did not reach it is not in it: a warning is no part of why
// `--fail-on fail` ended the job.
func foundError(found cli.Tally, grade string) *view.Error {
	var counts []string
	total := found.Bad
	if found.Bad > 0 {
		counts = append(counts, fmt.Sprintf("%d failing", found.Bad))
	}
	if grade == failOnWarn && found.Warn > 0 {
		counts = append(counts, format.CountOf(found.Warn, "warning"))
		total += found.Warn
	}
	worst := ", "
	if total > 1 {
		worst = ", the worst is "
	}
	return &view.Error{Code: codeFound,
		Message: "found " + strings.Join(counts, " and ") + worst + found.Worst,
		Hint:    "the answer says what and why; the exit status is 4, for --" + failOnFlag + " " + grade}
}

// cutError is the refusal to pass a list on the rows it was cut to, with the flag that
// lists the others where the capability has one.
func cutError(c plugin.Capability, found cli.Tally, grade string) *view.Error {
	listed := "the first " + format.CountOf(found.Rows, "row")
	if found.Total > 0 {
		listed = fmt.Sprintf("%d of %s", found.Rows, format.CountOf(found.Total, "row"))
	}
	e := &view.Error{Code: codeCut, Hint: "ask for less, so that the whole of it is listed",
		Message: "only " + listed + " " + format.Plural(found.Rows, "is", "are") + " listed, and none of those reaches " + grade}
	at := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == limitInput })
	if at < 0 {
		return e
	}
	more := "N"
	if _, ok := c.Inputs[at].Range(found.Total); ok && found.Total > 0 {
		more = strconv.Itoa(found.Total)
	}
	e.Hint = "`--limit " + more + "` lists more, and with a limit you type the rows it lists are all that is judged"
	return e
}

// limitInput is the name a capability gives the input that bounds how much it lists.
const limitInput = "limit"
