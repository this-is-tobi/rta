package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/sarif"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// sarifFormat is the format a report of findings has and no other answer, `-o sarif`.
//
// **Not one of cli.Formats.** Those are what every command can be told, by a flag, by
// `output:` in the config file and by RTA_OUTPUT, and as a default this one would refuse
// every command but the audits. So it is taken where it was typed and is no format
// anywhere else, in the words of any other that is none.
const sarifFormat cli.Format = "sarif"

// typedSARIF is whether cmd was typed with it.
func typedSARIF(cmd *cobra.Command) bool {
	f := cmd.Flag("output")
	return f != nil && f.Changed && f.Value.String() == string(sarifFormat)
}

// noReport is the refusal of the format by a command that has no findings to write in it,
// with the ones that have.
func noReport(cmd *cobra.Command) *view.Error {
	e := &view.Error{Code: CodeUsage, Hint: "-o takes " + formatNames() + " here",
		Message: "-o sarif is the report of an audit, and `" + cmd.CommandPath() + "` has none"}
	if audits := auditCommands(cmd.Root()); len(audits) > 0 {
		e.Hint = "these have one: " + strings.Join(audits, ", ")
	}
	return e
}

// auditCommands is every command under parent whose answer is a report, as it is typed.
func auditCommands(parent *cobra.Command) []string {
	var found []string
	for _, cmd := range parent.Commands() {
		if writesReport(cmd) {
			found = append(found, "`"+cmd.CommandPath()+"`")
		}
		found = append(found, auditCommands(cmd)...)
	}
	return found
}

// writesReport is whether the answer of cmd is a report of findings.
func writesReport(cmd *cobra.Command) bool { return cmd.Annotations[annotAudit] != "" }

// outputsOf is every format cmd can answer in, as cli.Formats has them.
func outputsOf(cmd *cobra.Command) []string {
	formats := cli.Formats()
	if writesReport(cmd) {
		formats = append(formats, string(sarifFormat)+"\tfor code scanning")
	}
	return formats
}

// annotAudit marks the command of a capability whose answer is a report of findings, for
// the help and the completion of -o and for a refusal to name.
//
// **It decides nothing.** Whether an answer is one is read off the answer
// (findings.Read), which a capability does not declare, so a plugin's report is written in
// the format under any name; it is offered by the name an audit has.
const annotAudit = "rta.output.audit"

// audits is whether c is named as an audit is: one of the audit plugin, or the audit of
// another, `rta keycloak audit`. Not `audit doctor`, rta's checks of itself, whose rows
// cite nothing and are no findings.
func audits(c plugin.Capability) bool {
	words := c.Words()
	return c.Detailed && c.Safety == plugin.Read && c.ID != "audit.doctor" &&
		(words[0] == "audit" || words[len(words)-1] == "audit")
}

// writeSARIF writes what a call answered, an answer for each target it was made of, and
// what it failed with. Nothing at all where nothing answered: a log with no results says
// that nothing is wrong, and the host it is uploaded to closes its alerts on it.
func writeSARIF(cmd *cobra.Command, c plugin.Capability, version string, answers []view.Section, failed []view.Error) error {
	call := sarif.Call{Version: version, ID: c.ID, Summary: c.Summary, Failed: failed}
	for _, a := range answers {
		report, about, ok := findings.Read(view.Redact(a.View))
		if !ok {
			return noReport(cmd)
		}
		// Of a target, the target first: two of them can be about one address.
		said := slices.DeleteFunc([]string{a.Title, about}, func(s string) bool { return s == "" })
		call.Answers = append(call.Answers, sarif.Answer{Report: report, About: strings.Join(said, ", ")})
	}
	if len(call.Answers) == 0 {
		return nil
	}
	if err := sarif.Write(cmd.OutOrStdout(), call); err != nil {
		return fmt.Errorf("writing the report: %w", err)
	}
	return nil
}
