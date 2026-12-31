// Package sarif writes a report of findings as SARIF 2.1.0, the format code scanning on
// GitHub takes, and other hosts and editors read.
//
// **A report and nothing else.** The other formats are of a view, whatever is in it. This
// one has a place for what is wrong and where, and a list of buckets has neither, so it is
// written from the findings read back out of a view (findings.Read) and belongs to the
// commands whose answer is one.
//
// The specification is OASIS's (docs.oasis-open.org/sarif/sarif/v2.1.0), and what GitHub
// takes of it is a part, with rules of its own; where one of those is why a thing is
// written as it is, it is said there.
package sarif

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Call is one call of an audit and what came of it.
type Call struct {
	// Version is rta's own.
	Version string
	// ID and Summary are the capability's.
	ID, Summary string
	// Answers is a report for each target the call was made of, one but over an
	// environment that has several. In one run all the same: GitHub takes one of a tool
	// in a file.
	Answers []Answer
	// Failed is what the call failed with, beside what it answered.
	Failed []view.Error
}

// Answer is the report of one target, and what it is about, "" where it does not say.
type Answer struct {
	Report *findings.Report
	About  string
}

const (
	version = "2.1.0"
	schema  = "https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/schemas/sarif-schema-2.1.0.json"
	home    = "https://github.com/this-is-tobi/rta"

	// sourceRoot is the name of the folder a path is written from, the one GitHub knows
	// the root of a repository by.
	sourceRoot = "%SRCROOT%"

	// longest is the longest description of a rule GitHub takes, in characters.
	longest = 1024
)

type (
	log struct {
		Schema  string `json:"$schema"`
		Version string `json:"version"`
		Runs    []run  `json:"runs"`
	}

	run struct {
		Tool               tool                        `json:"tool"`
		Invocations        []invocation                `json:"invocations"`
		OriginalURIBaseIDs map[string]artifactLocation `json:"originalUriBaseIds,omitempty"`
		ColumnKind         string                      `json:"columnKind,omitempty"`
		// Never left out: a run with no results says that nothing was looked for, and
		// one with an empty list that nothing was found.
		Results []result `json:"results"`
	}

	tool struct {
		Driver driver `json:"driver"`
	}

	driver struct {
		Name           string `json:"name"`
		Version        string `json:"version,omitempty"`
		InformationURI string `json:"informationUri"`
		Rules          []rule `json:"rules"`
	}

	rule struct {
		ID               string  `json:"id"`
		ShortDescription message `json:"shortDescription"`
		FullDescription  message `json:"fullDescription"`
		HelpURI          string  `json:"helpUri,omitempty"`
		Help             message `json:"help"`
	}

	invocation struct {
		ExecutionSuccessful        bool           `json:"executionSuccessful"`
		ToolExecutionNotifications []notification `json:"toolExecutionNotifications,omitempty"`
	}

	notification struct {
		Descriptor     *reference `json:"descriptor,omitempty"`
		AssociatedRule *reference `json:"associatedRule,omitempty"`
		Level          string     `json:"level"`
		Message        message    `json:"message"`
		Locations      []location `json:"locations,omitempty"`
	}

	reference struct {
		ID string `json:"id"`
	}

	result struct {
		RuleID              string            `json:"ruleId"`
		RuleIndex           int               `json:"ruleIndex"`
		Level               string            `json:"level"`
		Message             message           `json:"message"`
		Locations           []location        `json:"locations,omitempty"`
		PartialFingerprints map[string]string `json:"partialFingerprints"`
	}

	location struct {
		PhysicalLocation *physicalLocation `json:"physicalLocation,omitempty"`
		LogicalLocations []logicalLocation `json:"logicalLocations,omitempty"`
	}

	physicalLocation struct {
		ArtifactLocation artifactLocation `json:"artifactLocation"`
		Region           region           `json:"region"`
	}

	artifactLocation struct {
		URI         string   `json:"uri,omitempty"`
		URIBaseID   string   `json:"uriBaseId,omitempty"`
		Description *message `json:"description,omitempty"`
	}

	region struct {
		StartLine   int `json:"startLine"`
		StartColumn int `json:"startColumn"`
		EndLine     int `json:"endLine"`
		EndColumn   int `json:"endColumn"`
	}

	logicalLocation struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}

	message struct {
		Text string `json:"text"`
	}
)

// levels are the grades that are a result, by the word the format has for each. What is ok
// and what is a fact are none: the format can say either, and a host makes an alert of it.
var levels = map[string]string{findings.Warn: "warning", findings.Fail: "error"}

// Write writes c to w as a log of one run. What a terminal acts on is escaped in it as it is
// in -o json (view.MarshalIndent).
func Write(w io.Writer, c Call) error {
	b := builder{call: c, rules: map[string]int{}, seen: map[string]int{}, run: run{
		Tool: tool{Driver: driver{Name: "rta", Version: c.Version, InformationURI: home, Rules: []rule{}}},
		// A call that failed is one whose list of results may be short of some.
		Invocations: []invocation{{ExecutionSuccessful: len(c.Failed) == 0}},
		Results:     []result{},
	}}
	for _, a := range c.Answers {
		for _, f := range a.Report.Findings {
			b.add(f, a.About)
		}
	}
	for _, e := range c.Failed {
		b.notify(notification{Descriptor: &reference{ID: e.Code}, Level: "error", Message: plain(e.Message)})
	}
	raw, err := view.MarshalIndent(log{Schema: schema, Version: version, Runs: []run{b.run}}, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(raw, '\n'))
	return err
}

// builder is a run as the findings of a call are added to it.
type builder struct {
	call Call
	run  run
	// rules is the place of each rule of the driver, by its id.
	rules map[string]int
	// seen is how many results have each fingerprint.
	seen map[string]int
}

// add adds what f is: a result where something is wrong, a word about the run where the
// check could not be made, and nothing otherwise.
func (b *builder) add(f findings.Finding, about string) {
	// The check, under the capability that makes it: two audits have a check named "scan",
	// and to a host the rules of a tool are one list. Not the group, which a table has not
	// (findings.Read), and which would make the rule another with the arrangement.
	id := b.call.ID + "/" + f.Check
	said := f.Check + ": " + f.Detail
	if f.Where != "" {
		said += " — " + f.Where
	}
	if f.Link != "" {
		said += " (" + f.Link + ")"
	}
	level, wrong := levels[f.Status]
	switch {
	case f.Unchecked:
		b.notify(notification{AssociatedRule: &reference{ID: id}, Level: "warning", Message: plain(said),
			Locations: b.locate(f, about)})
	case wrong:
		b.run.Results = append(b.run.Results, result{
			RuleID: id, RuleIndex: b.rule(id, f), Level: level, Message: plain(said),
			Locations: b.locate(f, about), PartialFingerprints: b.fingerprint(id, f, about)})
	}
}

func (b *builder) notify(n notification) {
	made := &b.run.Invocations[0]
	made.ToolExecutionNotifications = append(made.ToolExecutionNotifications, n)
}

// rule is the place of the rule id in the driver, added with the first finding of it.
//
// It says what the check cites, and not what was found: a host titles every alert of the
// rule by it, those of the next run too.
func (b *builder) rule(id string, f findings.Finding) int {
	if at, ok := b.rules[id]; ok {
		return at
	}
	cited := f.Ref.String()
	short, help := f.Ref.Title, cited
	switch {
	case short != "" && cited != "":
		help = cited + ": " + short
	case short == "" && cited != "":
		short = cited
	default:
		short, help = b.call.Summary, b.call.Summary
	}
	r := rule{ID: id,
		ShortDescription: described(f.Check + ": " + short),
		FullDescription:  described(b.call.Summary),
		HelpURI:          webPage(f.Ref.URL()),
		Help:             described(help),
	}
	if r.HelpURI == "" {
		r.HelpURI = webPage(f.Link)
	}
	at := len(b.run.Tool.Driver.Rules)
	b.run.Tool.Driver.Rules, b.rules[id] = append(b.run.Tool.Driver.Rules, r), at
	return at
}

// locate is where f is: in its file, or in what the report is about where it has none.
//
// The file as a whole, by its first character: what is graded is a package of a lockfile
// or a setting that is not there, and GitHub asks for each number of a region.
func (b *builder) locate(f findings.Finding, about string) []location {
	switch {
	case f.File != "":
		b.run.ColumnKind = "unicodeCodePoints"
		b.run.OriginalURIBaseIDs = map[string]artifactLocation{
			sourceRoot: {Description: &message{Text: "the root of the repository the files are in"}}}
		return []location{{PhysicalLocation: &physicalLocation{ArtifactLocation: artifact(f.File),
			Region: region{StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 1}}}}
	case about != "":
		return []location{{LogicalLocations: []logicalLocation{{Name: about, Kind: "resource"}}}}
	}
	return nil
}

// artifact is a file by its path, as a URI: from the root of its repository, which a host
// has at a path of its own, and whole where it is in none.
func artifact(file string) artifactLocation {
	uri := url.URL{Path: file}
	if path.IsAbs(file) {
		uri.Scheme = "file"
		return artifactLocation{URI: uri.String()}
	}
	return artifactLocation{URI: uri.String(), URIBaseID: sourceRoot}
}

// fingerprint is what a host knows an alert by from one run to the next: the check, where
// it was made and the page that answers it.
//
// **Without the words of it.** They change with each version of the package and each day
// before a certificate expires, and a new alert each time is one nobody can dismiss.
//
// **The page is in it, so that another advisory as the worst of a package is another
// alert.** The one an owner dismissed, for a function the project does not call, says
// nothing of the next one, which would arrive dismissed. An advisory that is not the worst
// changes the words alone.
//
// Under the one name GitHub reads, with the count it writes after a colon for lines that
// are alike. The upload reckons it from the first line of the file where a log has none,
// which is the same for every package of a lockfile and another whenever that line is.
func (b *builder) fingerprint(id string, f findings.Finding, about string) map[string]string {
	at := f.File
	if at == "" {
		at = about
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{id, at, f.Link}, "\x00")))
	mark := hex.EncodeToString(sum[:8])
	b.seen[mark]++
	return map[string]string{"primaryLocationLineHash": mark + ":" + strconv.Itoa(b.seen[mark])}
}

// described is a description of a rule, as long as one may be.
func described(s string) message { return plain(format.Clip(s, longest)) }

// plain is s as the text of a message, which is not plain to the format: a number in braces
// is the place of an argument, and square brackets before round ones are a link. Text here
// quotes what a stranger wrote, a record of a domain or the name of a package, and says it
// and does nothing else.
//
// Braces are doubled, which is how the format writes one. It has no such way for a link
// out of one, so the two halves are parted.
func plain(s string) message {
	return message{Text: strings.NewReplacer("{", "{{", "}", "}}", "](", "] (").Replace(s)}
}

// webPage is link where it is one to a page, and "" for anything else a check carries.
func webPage(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	return u.String()
}
