// Package findings is the shape of a graded check: a report that collects
// findings as checks run and arranges the same findings two ways — a compact
// table for a dashboard tile and the pipe, a sectioned page for the reader
// working through them — with every finding citing the control it grades
// against.
//
// It is part of the SDK rather than a corner of the audit built-in because
// the second audit proved it general and a plugin's audit should not have to
// carry a private copy. A Keycloak realm, a GitHub repository or a Vault
// mount graded by a plugin renders exactly as `rta audit web` does: the same
// columns, the same grade line, the same references section — so a reader
// learns one report and an operator's scripts read one shape. The
// alternative, each audit growing its own notion of a row, a grade and a
// section, is how the compact and detailed views of the same run start
// disagreeing with each other.
//
// Nothing here crosses the wire on its own. A Report renders to the view
// types every capability already returns (view.Table, view.Pair, a
// plugin.Page), which is what makes it a package a plugin imports rather
// than a protocol change the host has to learn.
package findings

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Status vocabulary shared with the renderers' status classifier: "ok"
// greens, "warn" ambers, "fail" reds, "info" mutes. Findings speak it so the
// grade reads at a glance, and Worst grades on only Warn and Fail — Info is a
// fact worth a row, never a mark against the subject, and a check that could
// not run (AddUnchecked) is Info the tally names.
const (
	OK   = "ok"
	Warn = "warn"
	Fail = "fail"
	Info = "info"
)

// Unchecked is what the row of a check that could not run says of itself, in place of the
// Info it is graded as (Finding.Unchecked): nobody knows what it would have found, where an
// Info is something the audit did find.
const Unchecked = "unchecked"

// Group is one area of a report: a stable ID that a script or an agent
// addresses the section by, and a Title a person reads. It was a single
// prose string doing both jobs, so rewording a heading silently renamed the
// key everything else addressed it by — the exact tension view.Section
// exists to resolve, met here by the audit that most wants stable output.
type Group struct{ ID, Title string }

// Finding is one graded check. Findings are values rather than pre-rendered
// table rows so the same set can be counted, grouped into a detail page's
// sections and flattened into the compact table without three separate
// notions of what a row contains — the compact view used to build []string
// rows directly, which meant the summary had to read a status back out of
// row[1] and any column added ahead of it silently broke the tally.
type Finding struct {
	Group  Group
	Check  string
	Status string
	Detail string
	Ref    Reference
	// Where is where the thing the finding is about is found, when that is in more places
	// than its check can name: the workloads that run an image, the nodes at a version. A
	// field rather than the tail of Detail, which is the part of it that a list cuts, and
	// the first thing whoever has to put it right looks for. "" for a finding whose check
	// names the one place there is. Set by FoundIn.
	Where string
	// Link is the one URL that answers this finding, and it is a field rather
	// than the tail of Detail because a detail is cut to the width it is drawn
	// at, and a cut URL is not a URL. Every vulnerable-dependency row read
	// "… — https…". The advisory page is the single most useful thing a hit can
	// carry, and it was the one part guaranteed to be thrown away.
	Link string
	// File is the file the finding is about, where there is one: what is opened to put
	// it right, and what a code host shows it beside. Written from the root of the
	// repository the file is in, with slashes, which is how a host knows it; and as it
	// was given where it is in none. "" for a finding about an address or a cluster.
	// Set by InFile.
	File string
	// Unchecked marks a check that could not run — a lookup that failed or
	// timed out, a file that could not be parsed. It is Info, since it says
	// nothing about the subject, and Worst counts it all the same: a report
	// whose DMARC lookup timed out read "no issues found", a claim about a
	// record nobody read. Set by AddUnchecked.
	Unchecked bool
	// Count is how many checks this finding stands for, where one row says
	// that fifty-seven images were not graded: zero is one, the row of any
	// ordinary finding. Worst and Grade count checks, not rows, so that the
	// overall line does not call fifty-seven checks that could not run one.
	// Set by AddUncheckedN.
	Count int
	// Failed is how many of the checks this finding stands for were tried and
	// could not be made: a lookup nobody answered, a file nobody could open. Not
	// the ones a report leaves out by what it was asked (one namespace, no
	// network) or by what it is, which say so in a row and are no failure. Set by
	// AddFailed, and what Answer reads.
	Failed int
}

// checks is how many checks the finding stands for.
func (f Finding) checks() int {
	if f.Count < 1 {
		return 1
	}
	return f.Count
}

// Report collects findings as the checks run. The zero value is ready to use.
type Report struct {
	Findings []Finding
}

// Add records one graded check.
//
// Never inlined, and neither is any other way to add one: each is an append of a large
// struct and little else, which the compiler wrote out at every check of every audit.
//
//go:noinline
func (r *Report) Add(g Group, check, status, detail string, ref Reference) {
	r.Findings = append(r.Findings, Finding{Group: g, Check: check, Status: status, Detail: detail, Ref: ref})
}

// AddLinked is Add for a finding that can be followed somewhere.
//
//go:noinline
func (r *Report) AddLinked(g Group, check, status, detail string, ref Reference, link string) {
	r.Findings = append(r.Findings,
		Finding{Group: g, Check: check, Status: status, Detail: detail, Ref: ref, Link: link})
}

// AddUnchecked records a check that could not run, and why: graded Info and
// counted by Worst, so the overall line says what the report did not read.
//
//go:noinline
func (r *Report) AddUnchecked(g Group, check, detail string, ref Reference) {
	r.Findings = append(r.Findings,
		Finding{Group: g, Check: check, Status: Info, Detail: detail, Ref: ref, Unchecked: true})
}

// AddUncheckedN is AddUnchecked for one row that stands for n checks that could
// not run — the images an audit could not grade, which a row per image would
// bury the graded ones under. The overall line counts n.
//
//go:noinline
func (r *Report) AddUncheckedN(g Group, check, detail string, ref Reference, n int) {
	r.Findings = append(r.Findings,
		Finding{Group: g, Check: check, Status: Info, Detail: detail, Ref: ref, Unchecked: true, Count: n})
}

// AddFailed records a check that was tried and could not be made, and why.
// status is Info for one that says nothing about the subject, a DNS lookup that
// timed out, which is then counted by Worst as AddUnchecked's are; and Warn for
// one the subject's owner has to put right, a lockfile that cannot be read.
//
//go:noinline
func (r *Report) AddFailed(g Group, check, status, detail string, ref Reference) {
	r.Findings = append(r.Findings,
		Finding{Group: g, Check: check, Status: status, Detail: detail, Ref: ref, Unchecked: status == Info, Failed: 1})
}

// InFile says which file the finding added last is about (Finding.File).
//
// Said after it and not an argument of each way to add one: most of what is graded is an
// address, a record or an object of a cluster, and has none.
func (r *Report) InFile(file string) {
	if len(r.Findings) > 0 {
		r.Findings[len(r.Findings)-1].File = file
	}
}

// FoundIn says where what the finding added last is about is found (Finding.Where), the
// largest unit first: the namespace, and then its workload.
func (r *Report) FoundIn(where string) {
	if len(r.Findings) > 0 {
		r.Findings[len(r.Findings)-1].Where = where
	}
}

// Answer is v, the report as it was drawn, the way a capability returns it: by
// itself, or beside a failure with the given code when a check was tried and
// could not be made (plugin.AnsweredError).
//
// **The exit status says whether everything was checked, and not what was
// found.** What is wrong is in the rows. A lookup that timed out has no row that
// says the domain is wrong, so a job built on the status, or on there being no
// "fail" among the rows, passed on the night nothing could be read.
func (r *Report) Answer(v view.View, code string) (view.View, error) {
	var failed int
	for _, f := range r.Findings {
		failed += f.Failed
	}
	if failed == 0 {
		return v, nil
	}
	return nil, &plugin.AnsweredError{View: v, Err: view.Errorf(code, "%s could not be made", Plural(failed, "check")).
		WithHint("the report says which, and why; what it did check stands")}
}

// Worst returns the report's overall grade and a tally to explain it.
//
// A check that could not run never moves the grade — it is not a mark
// against the subject — and always reaches the tally, so an ok is "no issues
// in what was checked" rather than "no issues found" when something was not.
func (r *Report) Worst() (string, string) {
	var warn, fail, unchecked int
	for _, f := range r.Findings {
		switch {
		case f.Unchecked:
			unchecked += f.checks()
		case f.Status == Warn:
			warn += f.checks()
		case f.Status == Fail:
			fail += f.checks()
		}
	}
	var parts []string
	status := OK
	if fail > 0 {
		status = Fail
		parts = append(parts, fmt.Sprintf("%d failing", fail))
	}
	if warn > 0 {
		if status == OK {
			status = Warn
		}
		parts = append(parts, Plural(warn, "warning"))
	}
	notRun := Plural(unchecked, "check") + " could not run"
	switch {
	case len(parts) == 0 && unchecked > 0:
		return OK, "no issues in what was checked, but " + notRun
	case len(parts) == 0:
		return OK, "no issues found"
	case unchecked > 0:
		parts = append(parts, notRun)
	}
	return status, strings.Join(parts, ", ")
}

// The column carrying a finding's link appears only when this report has one
// to put in it. An always-present column would be empty on every row of every
// mail and web audit — and a column of nothing is width taken from the prose
// that needed it, on exactly the narrow terminals this is meant to help.
func (r *Report) linked() bool {
	return slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.Link != "" })
}

// filed is linked for the column of the files.
func (r *Report) filed() bool {
	return slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.File != "" })
}

// placed is linked for the column of the places.
func (r *Report) placed() bool {
	return slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.Where != "" })
}

// columns are the columns of a table of findings, by which Read knows one: with those of
// the places, of the links and of the files where the report has any.
//
// Their priorities say which go first where the width is short. The file does, since what
// is written of a finding names it already where a person has to know it, and then the
// reference: what a finding says is why its row is read, and what it cites is under the
// page's references whole. What was found stays, and where: that is who has to put it
// right, which nothing else in the row says. The link goes for the places and for nothing
// else, being whole in the record of the row and of no use cut.
func columns(places, links, files bool) []view.Column {
	cols := []view.Column{
		{Name: "Check"},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Detail"},
	}
	link := view.Column{Name: "Link"}
	if places {
		cols = append(cols, view.Column{Name: "Where"})
		link.Priority = 1
	}
	cols = append(cols, view.Column{Name: "Reference", Priority: 2})
	if links {
		cols = append(cols, link)
	}
	if files {
		cols = append(cols, view.Column{Name: "File", Kind: view.KindName, Priority: 3})
	}
	return cols
}

// Table is the compact one-table view: one line per finding, and with
// summary the overall grade as the first row.
//
// **A detail is handed over whole, whoever reads it.** How much of one fits is
// the width's to say, and the drawing cuts a row to it (cli.Fit): a page wraps a
// detail where a person asks for the rest of it, and json, csv and an agent have no
// width. It was cut here, at the length of one line, and so everywhere at once: what
// `--wide` and `--no-trunc` show every character of ended in an ellipsis, and a
// plugin, which is not told what its answer is written to, cut `-o json` as well.
func (r *Report) Table(summary bool) view.Table {
	places, links, files := r.placed(), r.linked(), r.filed()
	t := view.Table{Columns: columns(places, links, files)}
	// Exactly as many cells as there are columns, always: a renderer that
	// masks by column name cannot mask a cell that has no column.
	add := func(f Finding) {
		cells := view.PlainRow(f.Check, f.Status, oneLine(f.Detail))
		if f.Unchecked {
			cells[1] = view.Status(Unchecked, view.GradeInfo)
		}
		if places {
			cells = append(cells, view.Plain(oneLine(f.Where)))
		}
		cells = append(cells, view.Plain(f.Ref.String()))
		if links {
			cells = append(cells, view.Plain(f.Link))
		}
		switch {
		case f.File != "":
			cells = append(cells, view.Name(f.File))
		case files:
			cells = append(cells, view.Plain(""))
		}
		t.Add(cells...)
	}
	if summary {
		status, detail := r.Worst()
		add(Finding{Check: view.OverallRow, Status: status, Detail: detail})
	}
	for _, f := range r.Findings {
		add(f)
	}
	t.Total = len(t.Rows)
	return t
}

// only narrows a report to one group, so a section renders through exactly
// the same table builder the compact view uses.
func (r *Report) only(g Group) *Report {
	out := &Report{}
	for _, f := range r.Findings {
		if f.Group == g {
			out.Findings = append(out.Findings, f)
		}
	}
	return out
}

// Grade is the two lines every detail page opens with, so that a reader who
// stops after the summary has still read the answer.
func (r *Report) Grade() []view.Pair {
	status, tally := r.Worst()
	var checks int
	for _, f := range r.Findings {
		checks += f.checks()
	}
	return []view.Pair{
		{Key: view.GradeKey, Value: status + " — " + tally},
		{Key: "checks", Value: strconv.Itoa(checks)},
	}
}

// Page is the full-page report: the same findings, grouped into the areas a
// hardening pass actually works through one at a time, plus the controls
// they cite. Nothing is recomputed — a detail page is an arrangement of what
// the compact view already found, which is what keeps the two from ever
// disagreeing.
//
// order names the groups and fixes their sequence. It is per-audit because
// the areas differ, but the assembly does not. summary is the page's opening
// section: a view.KeyValue built around Grade, with whatever the page is about
// ahead of it (the domain, the cluster, the realm).
//
// **It is a KeyValue and not a view.View on purpose.** The findings are the
// group sections below it; the compact table a tile draws holds the same
// findings, so handing it over as the summary put every finding on the page
// twice, and five audits did exactly that — each reported as "it runs the check
// twice" when the check ran once and the page said everything twice. A type
// that cannot hold a table makes that mistake a compile error instead of
// something a reader notices on a screen.
//
// extra are sections that are not groups of findings, placed after the groups
// and before the references: a table of its own where each row is a thing and
// not a check, such as the images an audit could not grade and why. A finding's
// detail is one cell, and a list of fifty-seven names in one cell is how that
// list came to be unreadable; as a table each has a row.
func (r *Report) Page(ctx context.Context, req plugin.Request, order []Group, summary view.KeyValue, extra ...view.Section) view.View {
	p := plugin.NewPage(ctx, req)
	p.PutAs(summarySection, summarySection, summary)
	for _, g := range order {
		// A group with nothing to say (no cookies were set, no CORS headers
		// came back) gets no heading: an empty section reads as a check that
		// failed to run rather than one that had no subject.
		if sub := r.only(g); len(sub.Findings) > 0 {
			p.PutAs(g.ID, g.Title, sub.Table(false))
		}
	}
	for _, s := range extra {
		p.PutAs(s.ID, s.Title, s.View)
	}
	p.PutAs(referencesSection, referencesSection, r.References())
	return p.View()
}

// The two sections every page of a report has, around its groups: what it is about with
// its grade, and what it cites.
const (
	summarySection    = "summary"
	referencesSection = "references"
)

// mostQuoted is how much of a text somebody else wrote a detail quotes: a mail
// policy record in full, which is meant to fit a DNS answer of 512 bytes, and not the
// sixty-four thousand a name server may send in its place.
const mostQuoted = 1000

// Clip bounds a text somebody else chose, such as a DNS record or an error message,
// where a detail quotes it: nothing after it does (Report.Table). On one line, as a
// detail is.
func Clip(s string) string { return format.Clip(oneLine(s), mostQuoted) }

// oneLine is s with every run of blanks, line breaks among them, as one space: a row
// is a line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Plural counts a noun: Plural(2, "advisory") is "2 advisories".
//
// format.CountOf is the implementation and the place to add to. This stays
// because it is published — a plugin's report is written against it — and
// because a findings producer should not have to reach for a second package
// to count what it found. The rule itself lived here and in three other
// packages, one of which had it wrong.
func Plural(n int, noun string) string { return format.CountOf(n, noun) }
