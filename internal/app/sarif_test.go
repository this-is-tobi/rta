package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// auditedRegistry has an audit of a site, which answers as the name of the site says, and
// commands beside it whose answer is no report.
func auditedRegistry(t *testing.T, ran *atomic.Int32) *registry.Registry {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Help: "host"}
	headers := findings.Group{ID: "headers", Title: "security headers"}
	ref := findings.Reference{OWASP: findings.OWASPMisconfig, CWE: "CWE-319", Title: "Cleartext Transmission of Sensitive Information"}
	audit := func(ctx context.Context, req plugin.Request) (view.View, error) {
		ran.Add(1)
		site := req.String("host")
		if site == "down.internal" {
			return nil, view.Errorf("db.refused", "nothing listens on down.internal")
		}
		r := &findings.Report{}
		r.Add(headers, "hsts", findings.Fail, "not set", ref)
		r.Add(headers, "server", findings.OK, "says nothing", ref)
		if site == "partial.internal" {
			r.AddFailed(headers, "csp", findings.Info, "no answer", ref)
		}
		if !req.Bool("detail") {
			return r.Answer(r.Table(true), "db.audit.incomplete")
		}
		about := []view.Pair{{Key: "target", Value: "https://" + site}}
		return r.Answer(r.Page(ctx, req, []findings.Group{headers}, view.KeyValue{Pairs: append(about, r.Grade()...)}), "db.audit.incomplete")
	}
	status := func(context.Context, plugin.Request) (view.View, error) {
		ran.Add(1)
		return view.KeyValue{Pairs: []view.Pair{view.StatusLine("ok", "")}}, nil
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "db", Summary: "db plugin", Capabilities: []plugin.Capability{
		{ID: "db.audit", Summary: "Grade a site", Safety: plugin.Read, Detailed: true, Inputs: []plugin.Field{host}, Run: audit},
		{ID: "db.status", Summary: "status", Safety: plugin.Read, Inputs: []plugin.Field{host}, Run: status},
		{ID: "db.audit.list", Summary: "list the logs", Safety: plugin.Read, Detailed: true, Run: status},
		{ID: "db.stop", Summary: "stop it", Safety: plugin.Write, Run: status},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// sarifRun is the one run of a log on standard output.
type sarifRun struct {
	Tool struct {
		Driver struct {
			Version string
			Rules   []struct{ ShortDescription struct{ Text string } }
		}
	}
	Invocations []struct {
		ExecutionSuccessful        bool
		ToolExecutionNotifications []struct {
			Level   string
			Message struct{ Text string }
		}
	}
	Results []struct {
		RuleID    string
		Locations []struct{ LogicalLocations []struct{ Name string } }
	}
}

func sarifOf(t *testing.T, out string) sarifRun {
	t.Helper()
	var log struct{ Runs []sarifRun }
	if err := json.Unmarshal([]byte(out), &log); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(log.Runs) != 1 {
		t.Fatalf("%d runs: %s", len(log.Runs), out)
	}
	return log.Runs[0]
}

// The answer of an audit is the log on standard output, with what the page of it says of
// each finding whether or not the page was asked for, and the exit status is what it is in
// any other format.
func TestAnAuditIsWrittenAsSARIF(t *testing.T) {
	var ran atomic.Int32
	out, errOut, err := run(t, auditedRegistry(t, &ran), "db", "audit", "--host", "up.internal", "-o", "sarif")
	if err != nil || errOut != "" {
		t.Fatalf("%v: %s", err, errOut)
	}
	log := sarifOf(t, out)
	if log.Tool.Driver.Version != "test" || !log.Invocations[0].ExecutionSuccessful {
		t.Errorf("run %+v", log)
	}
	if len(log.Results) != 1 || log.Results[0].RuleID != "db.audit/hsts" ||
		log.Results[0].Locations[0].LogicalLocations[0].Name != "https://up.internal" ||
		log.Tool.Driver.Rules[0].ShortDescription.Text != "hsts: Cleartext Transmission of Sensitive Information" {
		t.Errorf("result %+v of %+v", log.Results, log.Tool.Driver.Rules)
	}
	page, _, _ := run(t, auditedRegistry(t, &ran), "db", "audit", "--host", "up.internal", "-o", "sarif", "--detail")
	if page != out {
		t.Errorf("--detail writes another log:\n%s\nwant\n%s", page, out)
	}
	judged, errOut, err := run(t, auditedRegistry(t, &ran), "db", "audit", "--host", "up.internal", "-o", "sarif", "--fail-on", "fail")
	if ExitCode(err) != 4 || judged != out || !strings.Contains(errOut, codeFound) {
		t.Errorf("exit %d: %s\n%s", ExitCode(err), errOut, judged)
	}
}

// A call that could not make a check says so in the log and ends as it does without it, its
// error in words, since the format has a file for its answer and none for an error. One that
// answered nothing writes nothing: a log with no results in it says that all is well.
func TestAFailureIsSaidInTheLogOfWhatItAnswered(t *testing.T) {
	var ran atomic.Int32
	out, errOut, err := run(t, auditedRegistry(t, &ran), "db", "audit", "--host", "partial.internal", "-o", "sarif")
	if ExitCode(err) != 1 || !strings.Contains(errOut, "ERROR db.audit.incomplete") {
		t.Errorf("exit %d: %s", ExitCode(err), errOut)
	}
	made := sarifOf(t, out).Invocations[0]
	if made.ExecutionSuccessful || len(made.ToolExecutionNotifications) != 2 ||
		made.ToolExecutionNotifications[0].Message.Text != "csp: no answer" ||
		made.ToolExecutionNotifications[1].Message.Text != "1 check could not be made" {
		t.Errorf("the run is %+v", made)
	}
	out, errOut, err = run(t, auditedRegistry(t, &ran), "db", "audit", "--host", "down.internal", "-o", "sarif")
	if ExitCode(err) != 1 || out != "" || !strings.Contains(errOut, "ERROR db.refused") {
		t.Errorf("exit %d, %q: %s", ExitCode(err), out, errOut)
	}
}

// An answer that is no report has no place in the format, and which it is shows only when
// it is there: what has none is a mistake on the command line that says who has.
func TestSARIFIsRefusedWhereTheAnswerIsNoReport(t *testing.T) {
	var ran atomic.Int32
	reg := auditedRegistry(t, &ran)
	out, errOut, err := run(t, reg, "db", "status", "-o", "sarif", "--fail-on", "fail")
	ve := asCoded(t, err)
	if ExitCode(err) != 2 || ve.Code != CodeUsage || out != "" || errOut != "" ||
		!strings.Contains(ve.Message, "`rta db status`") || !strings.Contains(ve.Hint, "`rta db audit`") || strings.Contains(ve.Hint, "audit list") {
		t.Errorf("exit %d, %q %q: %+v", ExitCode(err), out, errOut, ve)
	}
	// What cannot be an audit is told so before it runs: a write, a command of rta's own,
	// a group of commands.
	ran.Store(0)
	for _, args := range [][]string{{"db", "stop"}, {"doctor"}, {"db"}, {}} {
		out, _, err := run(t, reg, append(slices.Clone(args), "-o", "sarif")...)
		if err == nil || ExitCode(err) != 2 || out != "" || !strings.Contains(asCoded(t, err).Hint, "`rta db audit`") {
			t.Errorf("rta %s -o sarif: exit %d, %v\n%s", strings.Join(args, " "), ExitCode(err), err, out)
		}
	}
	if ran.Load() != 0 {
		t.Errorf("%d of them ran", ran.Load())
	}
}

// With no audit there is nothing to name, and the refusal says so rather than end on a
// colon.
func TestSARIFIsRefusedWhereNoCommandHasIt(t *testing.T) {
	var ran atomic.Int32
	_, _, err := run(t, gradedRegistry(t, &ran), "fleet", "name", "-o", "sarif")
	if ve := asCoded(t, err); ve.Code != CodeUsage || strings.Contains(ve.Hint, "``") || strings.HasSuffix(strings.TrimSpace(ve.Hint), ":") {
		t.Errorf("%+v", ve)
	}
}

// Typed and never a default: every other command would be refused for it.
func TestSARIFIsNoDefaultFormat(t *testing.T) {
	var ran atomic.Int32
	_, _, err := runWith(t, auditedRegistry(t, &ran), "output: sarif\n", "db", "audit", "--host", "up.internal")
	if ve := asCoded(t, err); ve.Code != CodeOutputInvalid {
		t.Errorf("from the file: %+v", ve)
	}
	t.Setenv("RTA_OUTPUT", "sarif")
	_, _, err = run(t, auditedRegistry(t, &ran), "db", "audit", "--host", "up.internal")
	if ve := asCoded(t, err); ve.Code != CodeOutputInvalid || ran.Load() != 0 {
		t.Errorf("from the environment, ran %d times: %+v", ran.Load(), ve)
	}
	if out, _, err := run(t, auditedRegistry(t, &ran), "db", "audit", "--host", "up.internal", "-o", "sarif"); err != nil {
		t.Errorf("typed over a default that is none: %v\n%s", err, out)
	}
}

// Offered where it can be answered, and named beside the others in a refusal of one.
func TestSARIFIsOfferedOnAnAudit(t *testing.T) {
	var ran atomic.Int32
	reg := auditedRegistry(t, &ran)
	offered := func(args ...string) bool {
		return slices.ContainsFunc(complete(t, reg, args...), func(l string) bool { return strings.HasPrefix(l, "sarif\t") })
	}
	if !offered("db", "audit", "-o", "") {
		t.Error("an audit does not offer it")
	}
	for _, args := range [][]string{{"db", "status"}, {"db", "stop"}, {"doctor"}} {
		if offered(append(args, "-o", "")...) {
			t.Errorf("rta %s offers it", strings.Join(args, " "))
		}
	}
	_, _, err := run(t, reg, "db", "audit", "-o", "serif")
	if ve := asCoded(t, err); !strings.Contains(ve.Hint, "sarif") {
		t.Errorf("a format misspelt: %+v", ve)
	}
	_, _, err = run(t, reg, "db", "audit", "--sarif")
	if ve := asCoded(t, err); !strings.Contains(ve.Hint, "`-o sarif`") || strings.Contains(ve.Hint, "every command") {
		t.Errorf("as a flag of its own: %+v", ve)
	}
}

// The commands a refusal sends somebody to are the ones whose answer is a report. rta's
// own checks have the name and grade no finding.
func TestTheCommandsNamedForSARIFAreTheAudits(t *testing.T) {
	_, _, err := run(t, documentedRegistry(t), "sys", "load", "-o", "sarif")
	hint := asCoded(t, err).Hint
	for _, want := range []string{"clients", "deps", "kube eol", "kube netpol", "kube podsecurity", "kube quotas", "kube rbac", "mail", "web"} {
		if !strings.Contains(hint, "`rta audit "+want+"`") {
			t.Errorf("%s is not named: %s", want, hint)
		}
	}
	for _, not := range []string{"audit doctor", "audit why"} {
		if strings.Contains(hint, not) {
			t.Errorf("%s is named, and answers no report: %s", not, hint)
		}
	}
}

// An environment of several targets is one run, each finding at its target; and a target
// that did not answer is a failure of the run and no word of the others.
func TestSARIFOfAnEnvironmentIsOneRun(t *testing.T) {
	var ran atomic.Int32
	reg := auditedRegistry(t, &ran)
	out, errOut, err := runWith(t, reg, fanOutConfig, "db", "audit", "--profile", "shards", "-o", "sarif")
	if err != nil {
		t.Fatalf("%v: %s", err, errOut)
	}
	log := sarifOf(t, out)
	if len(log.Results) != 2 || log.Results[0].Locations[0].LogicalLocations[0].Name != "shards/a, https://a.internal" ||
		log.Results[1].Locations[0].LogicalLocations[0].Name != "shards/b, https://b.internal" {
		t.Errorf("results %+v", log.Results)
	}
	out, errOut, err = runWith(t, reg, fanOutConfig, "db", "audit", "--profile", "mixed", "-o", "sarif")
	log = sarifOf(t, out)
	if ExitCode(err) != 1 || len(log.Results) != 1 || log.Invocations[0].ExecutionSuccessful ||
		!strings.Contains(log.Invocations[0].ToolExecutionNotifications[0].Message.Text, "mixed/down: nothing listens") {
		t.Errorf("exit %d: %s\n%s", ExitCode(err), errOut, out)
	}
	if out, _, err = runWith(t, reg, fanOutConfig, "db", "status", "--profile", "shards", "-o", "sarif"); ExitCode(err) != 2 || out != "" {
		t.Errorf("no report of any target: exit %d, %s", ExitCode(err), out)
	}
}

// No target that answered is no log, for the reason a call that answered nothing writes
// none.
func TestSARIFOfNoTargetIsNoFile(t *testing.T) {
	var ran atomic.Int32
	config := strings.ReplaceAll(fanOutConfig, "up.internal", "down.internal")
	out, errOut, err := runWith(t, auditedRegistry(t, &ran), config, "db", "audit", "--profile", "mixed", "-o", "sarif")
	if ExitCode(err) != 1 || out != "" || !strings.Contains(errOut, "nothing listens on down.internal") {
		t.Errorf("exit %d, %q: %s", ExitCode(err), out, errOut)
	}
}
