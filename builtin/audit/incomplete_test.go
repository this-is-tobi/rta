package audit

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// incomplete is the report beside a failure that says a check could not be
// made: err has to be that failure, with this code.
func incomplete(t *testing.T, err error, code string) view.View {
	t.Helper()
	var answered *plugin.AnsweredError
	if !errors.As(err, &answered) {
		t.Fatalf("err = %v, want the report beside a check that could not be made", err)
	}
	if answered.Err.Code != code {
		t.Errorf("code = %q, want %q", answered.Err.Code, code)
	}
	return answered.View
}

// A nameserver that did not answer is a domain nobody examined, and an audit in
// a pipeline that exits 0 over it reads as a domain with nothing wrong. The
// report is whole all the same: what was looked up is graded in it.
func TestAMailAuditWithALookupThatFailedIsIncomplete(t *testing.T) {
	timedOut := &net.DNSError{Err: "i/o timeout", Name: "d.test", IsTimeout: true}
	whole := mailFacts{domain: "d.test", apexTXT: []string{"v=spf1 -all"}, dmarc: []string{"v=DMARC1; p=reject"},
		dkimName: "s1._domainkey.d.test"}
	for name, fail := range map[string]func(*mailFacts){
		"spf":     func(f *mailFacts) { f.apexErr = timedOut },
		"dkim":    func(f *mailFacts) { f.selector, f.dkimErr = "s1", timedOut },
		"dmarc":   func(f *mailFacts) { f.dmarcErr = timedOut },
		"mta-sts": func(f *mailFacts) { f.mx, f.stsErr = []*net.MX{{Host: "mx.d.test."}}, timedOut },
		"tls-rpt": func(f *mailFacts) { f.mx, f.rptErr = []*net.MX{{Host: "mx.d.test."}}, timedOut },
		"mx":      func(f *mailFacts) { f.mxErr = timedOut },
	} {
		for _, detail := range []bool{false, true} {
			f := whole
			fail(&f)
			v, err := mailReport(t.Context(), req(map[string]any{"detail": detail}), f)
			if v != nil {
				t.Errorf("%s: a view beside the error, which already carries it", name)
			}
			drawn := fmt.Sprint(incomplete(t, err, "audit.mail.incomplete"))
			if !strings.Contains(drawn, name) || !strings.Contains(drawn, "i/o timeout") {
				t.Errorf("%s: the report does not say which lookup failed and why:\n%s", name, drawn)
			}
		}
	}
}

// What an audit leaves out by what it was asked is not a check that failed: a
// domain with no DKIM selector named is audited as far as it can be, and so is
// one with every fault there is.
func TestAMailAuditThatFoundFaultsIsNotIncomplete(t *testing.T) {
	v, err := mailReport(t.Context(), req(map[string]any{}), mailFacts{domain: "d.test"})
	if err != nil {
		t.Fatalf("a domain with nothing published is an answer: %v", err)
	}
	if drawn := renderText(t, v); !strings.Contains(drawn, "fail") || !strings.Contains(drawn, "could not run") {
		t.Fatalf("the case has to hold a fault and a check left out:\n%s", drawn)
	}
}

// Beside a lockfile that was read, one that could not be is a part of the
// project nobody checked. Asked for offline, on the other hand, the advisories
// are left out because the operator said so.
func TestADependencyAuditWithAManifestItCouldNotReadIsIncomplete(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("requirements.txt", "requests==2.31.0\n")
	audited := func(detail bool) (view.View, error) {
		return runDeps(t.Context(), req(map[string]any{"path": dir, "offline": true, "detail": detail}))
	}
	if _, err := audited(false); err != nil {
		t.Fatalf("an audit that read everything it was asked to: %v", err)
	}
	write("package-lock.json", "{ this is not JSON")
	for _, detail := range []bool{false, true} {
		_, err := audited(detail)
		drawn := fmt.Sprint(incomplete(t, err, "audit.deps.incomplete"))
		if !strings.Contains(drawn, "package-lock.json could not be read") {
			t.Errorf("the report does not name the manifest:\n%s", drawn)
		}
	}
}

// A directory the walk could not list holds whatever it holds: the rest of the
// repository is graded, and the audit is not of the whole of it.
func TestADependencyAuditOfATreeItCouldNotListIsIncomplete(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not deny the owner here")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("requests==2.31.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	blind := filepath.Join(dir, "services")
	if err := os.Mkdir(blind, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blind, 0o700) })
	_, err := runDeps(t.Context(), req(map[string]any{"path": dir, "offline": true, "recursive": true}))
	if drawn := renderText(t, incomplete(t, err, "audit.deps.incomplete")); !strings.Contains(drawn, "services") {
		t.Errorf("the report does not name the directory:\n%s", drawn)
	}
}

// The detailed page of an audit of the AI clients ends as its table does.
func TestTheDetailedPageOfTheClientsAuditIsIncompleteToo(t *testing.T) {
	fakeHome(t, nil)
	wd := t.TempDir()
	mkfifo(t, filepath.Join(wd, ".mcp.json"))
	t.Chdir(wd)
	_, err := runClients(t.Context(), req(map[string]any{"detail": true}), testCatalog)
	if drawn := fmt.Sprint(incomplete(t, err, "audit.clients.incomplete")); !strings.Contains(drawn, "could not be read") {
		t.Errorf("the page does not say what went unread:\n%s", drawn)
	}
}
