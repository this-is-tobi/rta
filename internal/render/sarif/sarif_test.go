package sarif

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	group = findings.Group{ID: "vulnerabilities", Title: "known vulnerabilities"}
	ref   = findings.Reference{OWASP: findings.OWASPSupplyChain, CWE: "CWE-1395",
		Title: "Dependency on Vulnerable Third-Party Component"}
)

// written is the one run of a log, as a reader of the format decodes it.
type written struct {
	Tool struct {
		Driver struct {
			Name, Version, InformationURI string
			Rules                         []struct {
				ID, HelpURI                             string
				ShortDescription, FullDescription, Help struct{ Text string }
			}
		}
	}
	Invocations []struct {
		ExecutionSuccessful        *bool
		ToolExecutionNotifications []struct {
			Level                      string
			Message                    struct{ Text string }
			Descriptor, AssociatedRule struct{ ID string }
			Locations                  []place
		}
	}
	OriginalURIBaseIDs map[string]any
	ColumnKind         string
	Results            []struct {
		RuleID, Level       string
		RuleIndex           *int
		Message             struct{ Text string }
		Locations           []place
		PartialFingerprints map[string]string
	}
}

type place struct {
	PhysicalLocation *struct {
		ArtifactLocation struct{ URI, URIBaseID string }
		Region           struct{ StartLine, StartColumn, EndLine, EndColumn int }
	}
	LogicalLocations []struct{ Name, Kind string }
}

// write is the run a call is written as, and the bytes of the file.
func write(t *testing.T, c Call) (written, string) {
	t.Helper()
	var b bytes.Buffer
	if err := Write(&b, c); err != nil {
		t.Fatal(err)
	}
	var file struct {
		Schema  string `json:"$schema"`
		Version string
		Runs    []written
	}
	if err := json.Unmarshal(b.Bytes(), &file); err != nil {
		t.Fatalf("%v in %s", err, b.String())
	}
	if file.Version != "2.1.0" || !strings.HasSuffix(file.Schema, "sarif-schema-2.1.0.json") {
		t.Errorf("version %q of the schema %q", file.Version, file.Schema)
	}
	// A host takes one run of a tool in a file.
	if len(file.Runs) != 1 || len(file.Runs[0].Invocations) != 1 {
		t.Fatalf("not one run of one call: %s", b.String())
	}
	return file.Runs[0], b.String()
}

// runOf is write for a test that reads the run alone.
func runOf(t *testing.T, c Call) written {
	t.Helper()
	w, _ := write(t, c)
	return w
}

func deps(r *findings.Report) Call {
	return Call{Version: "1.2.3", ID: "audit.deps", Summary: "Audit a project's dependencies",
		Answers: []Answer{{Report: r, About: "."}}}
}

// What is wrong is a result, at the level its grade has in the format; what is right, and
// what is a fact, is none.
func TestOnlyWhatIsWrongIsAResult(t *testing.T) {
	r := &findings.Report{}
	r.AddLinked(group, "lodash", findings.Fail, "4.17.4 — 9 advisories", ref, "https://osv.dev/vulnerability/GHSA-1")
	r.InFile("web/package-lock.json")
	r.Add(group, "unpinned", findings.Warn, "2 requirements", ref)
	r.InFile("requirements.txt")
	r.Add(group, "scan", findings.OK, "everything read", ref)
	r.Add(group, "dependencies", findings.Info, "2 components", findings.Reference{})
	run := runOf(t, deps(r))
	if d := run.Tool.Driver; d.Name != "rta" || d.Version != "1.2.3" || d.InformationURI == "" {
		t.Errorf("driver %+v", d)
	}
	if len(run.Results) != 2 || len(run.Tool.Driver.Rules) != 2 {
		t.Fatalf("%d results of %d rules, want the failure and the warning: %+v", len(run.Results), len(run.Tool.Driver.Rules), run)
	}
	for i, want := range []struct{ rule, level, text, file string }{
		{"audit.deps/lodash", "error", "lodash: 4.17.4 — 9 advisories (https://osv.dev/vulnerability/GHSA-1)", "web/package-lock.json"},
		{"audit.deps/unpinned", "warning", "unpinned: 2 requirements", "requirements.txt"},
	} {
		got := run.Results[i]
		if got.RuleID != want.rule || got.Level != want.level || got.Message.Text != want.text {
			t.Errorf("result %d = %+v, want %+v", i, got, want)
		}
		if got.RuleIndex == nil || run.Tool.Driver.Rules[*got.RuleIndex].ID != got.RuleID {
			t.Errorf("result %d names another rule by its place than by its id: %+v", i, got)
		}
		if len(got.Locations) != 1 || got.Locations[0].PhysicalLocation == nil {
			t.Fatalf("result %d is in no file: %+v", i, got.Locations)
		}
		at := got.Locations[0].PhysicalLocation
		if at.ArtifactLocation.URI != want.file || run.OriginalURIBaseIDs[at.ArtifactLocation.URIBaseID] == nil {
			t.Errorf("result %d is at %+v, of the bases %v", i, at.ArtifactLocation, run.OriginalURIBaseIDs)
		}
		if at.Region.StartLine != 1 || at.Region.StartColumn != 1 || at.Region.EndLine != 1 || at.Region.EndColumn != 1 {
			t.Errorf("result %d has the region %+v, and GitHub asks for each of the four", i, at.Region)
		}
	}
	if run.ColumnKind == "" {
		t.Error("a column is counted in no unit")
	}
	if ok := run.Invocations[0].ExecutionSuccessful; ok == nil || !*ok {
		t.Error("the run is not said to have succeeded")
	}
}

// A rule says what its check is about by what it cites, for whoever has the alert and not
// the audit; and one that cites nothing by the audit itself. No text of it is empty, which
// GitHub refuses.
func TestARuleSaysWhatItsCheckCites(t *testing.T) {
	r := &findings.Report{}
	r.AddLinked(group, "cited", findings.Fail, "d", ref, "https://osv.dev/1")
	r.AddLinked(group, "linked", findings.Fail, "d", findings.Reference{}, "https://endoflife.date/go")
	r.AddLinked(group, "bare", findings.Fail, "d", findings.Reference{}, "not a link")
	r.Add(group, "untitled", findings.Fail, "d", findings.Reference{Source: "CIS Kubernetes Benchmark", Control: "5.1.3"})
	rules := runOf(t, deps(r)).Tool.Driver.Rules
	for i, want := range []struct{ short, help, uri string }{
		{"cited: Dependency on Vulnerable Third-Party Component",
			"A03:2025 Software Supply Chain Failures · CWE-1395: Dependency on Vulnerable Third-Party Component",
			"https://cwe.mitre.org/data/definitions/1395.html"},
		{"linked: Audit a project's dependencies", "Audit a project's dependencies", "https://endoflife.date/go"},
		{"bare: Audit a project's dependencies", "Audit a project's dependencies", ""},
		{"untitled: CIS Kubernetes Benchmark 5.1.3", "CIS Kubernetes Benchmark 5.1.3", ""},
	} {
		got := rules[i]
		if got.ShortDescription.Text != want.short || got.Help.Text != want.help || got.HelpURI != want.uri {
			t.Errorf("rule %d = %+v, want %+v", i, got, want)
		}
		if got.FullDescription.Text != "Audit a project's dependencies" {
			t.Errorf("rule %d is described as %q", i, got.FullDescription.Text)
		}
	}
}

// One check that found two things is one rule with two results.
func TestACheckIsOneRule(t *testing.T) {
	r := &findings.Report{}
	for _, file := range []string{"a/go.mod", "b/go.mod"} {
		r.Add(group, "manifest", findings.Warn, "could not be read", ref)
		r.InFile(file)
	}
	run := runOf(t, deps(r))
	if len(run.Tool.Driver.Rules) != 1 || len(run.Results) != 2 || *run.Results[1].RuleIndex != 0 {
		t.Errorf("%d rules of %d results", len(run.Tool.Driver.Rules), len(run.Results))
	}
}

// A host keeps an alert by its rule and its fingerprint, so what is said of a finding may
// change and the alert stay: another version of the package, one advisory more. Another
// file, and another advisory as the worst, are another alert: who dismissed the first has
// not looked at the second.
func TestAnAlertIsKeptByWhatItIsAbout(t *testing.T) {
	mark := func(check, detail, link, file string) string {
		r := &findings.Report{}
		r.AddLinked(group, check, findings.Fail, detail, ref, link)
		r.InFile(file)
		return runOf(t, deps(r)).Results[0].PartialFingerprints["primaryLocationLineHash"]
	}
	was := mark("lodash", "4.17.4 — 9 advisories", "https://osv.dev/1", "package-lock.json")
	if was == "" || !strings.HasSuffix(was, ":1") {
		t.Fatalf("fingerprint %q", was)
	}
	if now := mark("lodash", "4.17.5 — 10 advisories", "https://osv.dev/1", "package-lock.json"); now != was {
		t.Errorf("reworded, the alert is another: %q, was %q", now, was)
	}
	for name, now := range map[string]string{
		"another check": mark("minimist", "4.17.4 — 9 advisories", "https://osv.dev/1", "package-lock.json"),
		"another file":  mark("lodash", "4.17.4 — 9 advisories", "https://osv.dev/1", "web/package-lock.json"),
		"another worst": mark("lodash", "4.17.4 — 9 advisories", "https://osv.dev/2", "package-lock.json"),
	} {
		if now == was {
			t.Errorf("%s is the same alert", name)
		}
	}
}

// The places a finding is in are told with what was found, and are no part of what the
// alert is about: one more workload on an old image is the alert that was there.
func TestAnAlertNamesWhereItIsFoundAndStaysWhenThatChanges(t *testing.T) {
	found := func(where string) (text, mark string) {
		r := &findings.Report{}
		r.AddLinked(group, "redis:6.2", findings.Fail, "out of support", ref, "https://endoflife.date/redis")
		r.FoundIn(where)
		got := runOf(t, deps(r)).Results[0]
		return got.Message.Text, got.PartialFingerprints["primaryLocationLineHash"]
	}
	text, was := found("shop (Deployment/web)")
	if want := "redis:6.2: out of support — shop (Deployment/web) (https://endoflife.date/redis)"; text != want {
		t.Errorf("the alert says %q, want %q", text, want)
	}
	if _, now := found("cache (StatefulSet/redis), shop (Deployment/web)"); now == "" || now != was {
		t.Errorf("found in one place more, the alert is another: %q, was %q", now, was)
	}
}

// Two findings that nothing tells apart are still two alerts, by the order they come in.
func TestTwoAlikeAreTwoAlerts(t *testing.T) {
	r := &findings.Report{}
	for range 2 {
		r.Add(group, "manifest", findings.Warn, "could not be read", ref)
		r.InFile("go.mod")
	}
	run := runOf(t, deps(r))
	a, b := run.Results[0].PartialFingerprints["primaryLocationLineHash"], run.Results[1].PartialFingerprints["primaryLocationLineHash"]
	if a == b || strings.TrimSuffix(a, ":1") != strings.TrimSuffix(b, ":2") {
		t.Errorf("fingerprints %q and %q", a, b)
	}
}

// An audit of an address or a cluster has no file, and says what it is about where a file
// would be: two of them in one log are two alerts.
func TestAFindingWithNoFileSaysWhatItIsAbout(t *testing.T) {
	report := func() *findings.Report {
		r := &findings.Report{}
		r.Add(group, "hsts", findings.Fail, "not set", ref)
		return r
	}
	run := runOf(t, Call{ID: "audit.web", Answers: []Answer{
		{Report: report(), About: "https://a.example"}, {Report: report(), About: "https://b.example"}, {Report: report()}}})
	marks := map[string]bool{}
	for i, about := range []string{"https://a.example", "https://b.example"} {
		at := run.Results[i].Locations
		if len(at) != 1 || at[0].PhysicalLocation != nil || len(at[0].LogicalLocations) != 1 ||
			at[0].LogicalLocations[0].Name != about || at[0].LogicalLocations[0].Kind != "resource" {
			t.Errorf("result %d is at %+v, want %s", i, at, about)
		}
		mark, _, _ := strings.Cut(run.Results[i].PartialFingerprints["primaryLocationLineHash"], ":")
		marks[mark] = true
	}
	if len(marks) != 2 {
		t.Errorf("two addresses are %d alert", len(marks))
	}
	if at := run.Results[2].Locations; at != nil {
		t.Errorf("an audit that does not say what it is about is at %+v", at)
	}
	if run.ColumnKind != "" || run.OriginalURIBaseIDs != nil {
		t.Error("a log with no file in it says how the files of it are named")
	}
}

// A check that could not be made is no result, which would be an alert about the project:
// it is told as the run's own, and so is a call that failed beside its answer.
func TestACheckThatCouldNotBeMadeIsToldOfTheRun(t *testing.T) {
	r := &findings.Report{}
	r.AddFailed(group, "advisories", findings.Info, "osv.dev did not answer", ref)
	r.InFile("go.mod")
	c := deps(r)
	run := runOf(t, c)
	if len(run.Results) != 0 || len(run.Tool.Driver.Rules) != 0 {
		t.Errorf("results %+v", run.Results)
	}
	told := run.Invocations[0].ToolExecutionNotifications
	if len(told) != 1 || told[0].Level != "warning" || told[0].Message.Text != "advisories: osv.dev did not answer" ||
		told[0].AssociatedRule.ID != "audit.deps/advisories" || len(told[0].Locations) != 1 {
		t.Errorf("told as %+v", told)
	}
	if !*run.Invocations[0].ExecutionSuccessful {
		t.Error("a check left out by what was asked is a failure of the run")
	}
	c.Failed = []view.Error{*view.Errorf("audit.deps.incomplete", "1 check could not be made")}
	run = runOf(t, c)
	told = run.Invocations[0].ToolExecutionNotifications
	if *run.Invocations[0].ExecutionSuccessful || len(told) != 2 || told[1].Level != "error" ||
		told[1].Message.Text != "1 check could not be made" || told[1].Descriptor.ID != "audit.deps.incomplete" {
		t.Errorf("a call that failed is told as %+v", run.Invocations)
	}
}

// Nothing found is an empty list. A file with none in it says that nothing was looked for,
// and a host refuses it.
func TestNothingFoundIsAnEmptyList(t *testing.T) {
	_, raw := write(t, deps(&findings.Report{}))
	for _, want := range []string{`"results": []`, `"rules": []`} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, "Notifications") {
		t.Errorf("notifications of nothing: %s", raw)
	}
}

// A path is a URI, with what a URI reads as something else escaped. One from the root of
// the machine names the machine's file, and no base goes with it.
func TestAPathIsWrittenAsAURI(t *testing.T) {
	for file, want := range map[string]struct{ uri, base string }{
		"web app/100%/a#b?c/go.mod": {"web%20app/100%25/a%23b%3Fc/go.mod", "%SRCROOT%"},
		"é/go.mod":                  {"%C3%A9/go.mod", "%SRCROOT%"},
		"c:x/go.mod":                {"./c:x/go.mod", "%SRCROOT%"},
		"a\x1b[31m/go.mod":          {"a%1B%5B31m/go.mod", "%SRCROOT%"},
		"/srv/my app/go.mod":        {"file:///srv/my%20app/go.mod", ""},
	} {
		r := &findings.Report{}
		r.Add(group, "unpinned", findings.Warn, "d", ref)
		r.InFile(file)
		run := runOf(t, deps(r))
		if got := run.Results[0].Locations[0].PhysicalLocation.ArtifactLocation; got.URI != want.uri || got.URIBaseID != want.base {
			t.Errorf("%q is written %+v, want %+v", file, got, want)
		}
	}
}

// A detail quotes what a stranger wrote. A brace in it is no place for an argument and a
// Markdown link no link, which is how the format would read them, and what a terminal acts
// on is escaped as -o json escapes it.
func TestAMessageIsItsTextAndNothingElse(t *testing.T) {
	r := &findings.Report{}
	r.Add(group, "spf", findings.Warn, "v=spf1 exists:%{i}.x {0} [fix it](https://evil.example)\u202e\u009b", ref)
	w, raw := write(t, deps(r))
	if got, want := w.Results[0].Message.Text,
		"spf: v=spf1 exists:%{{i}}.x {{0}} [fix it] (https://evil.example)\u202e\u009b"; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
	if strings.ContainsAny(raw, "\u202e\u009b") {
		t.Error("a character a terminal acts on is written as it came")
	}
}

// GitHub takes a description of 1024 characters and no longer, and the name of a check can
// be a stranger's.
func TestADescriptionIsBounded(t *testing.T) {
	r := &findings.Report{}
	r.Add(group, strings.Repeat("é", 5000), findings.Warn, "d", ref)
	c := deps(r)
	c.Summary = strings.Repeat("s", 5000)
	rule := runOf(t, c).Tool.Driver.Rules[0]
	for _, text := range []string{rule.ShortDescription.Text, rule.FullDescription.Text} {
		if n := utf8.RuneCountInString(text); n > 1024 {
			t.Errorf("a description of %d characters", n)
		}
	}
}
