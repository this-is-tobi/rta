package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A job that looks a repository over before a client is started in it goes by the exit status,
// and a code host by the file of a result: a link in the project is one with its own path, and
// one in a directory above it, which no repository has, is a result with none.
func TestALinkOutOfAProjectIsGradedByItsStatusAndShownInItsFile(t *testing.T) {
	isolate(t)
	reg := documentedRegistry(t)
	home := os.Getenv("HOME")
	project := filepath.Join(home, "work", "app")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	exits := func(what string, onWarn, onFail int) {
		t.Helper()
		for grade, want := range map[string]int{failOnWarn: onWarn, failOnFail: onFail} {
			if out, errOut, err := run(t, reg, "audit", "clients", "--fail-on", grade); ExitCode(err) != want {
				t.Errorf("%s: --fail-on %s exits %d, want %d\n%s%s", what, grade, ExitCode(err), want, out, errOut)
			}
		}
	}
	link := func(at, target string) {
		t.Helper()
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	credentials := filepath.Join(home, "."+"aws", "credentials")
	exits("no link", 0, 0)
	link(filepath.Join(project, "AGENTS.md"), "/elsewhere/house-rules.md")
	exits("a link out", 4, 0)
	link(filepath.Join(project, "CLAUDE.md"), credentials)
	exits("a link to a credential", 4, 4)
	link(filepath.Join(home, "work", "AGENTS.md"), credentials)

	out, errOut, err := run(t, reg, "audit", "clients", "-o", "sarif")
	if err != nil {
		t.Fatalf("%v: %s", err, errOut)
	}
	var log struct {
		Runs []struct {
			Results []struct {
				RuleID    string
				Level     string
				Locations []struct {
					PhysicalLocation *struct {
						ArtifactLocation struct{ URI, URIBaseID string }
					}
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &log); err != nil || len(log.Runs) != 1 {
		t.Fatalf("%v: %s", err, out)
	}
	got := map[string]string{}
	for _, r := range log.Runs[0].Results {
		at := "no file"
		for _, l := range r.Locations {
			if l.PhysicalLocation != nil {
				at = l.PhysicalLocation.ArtifactLocation.URIBaseID + " " + l.PhysicalLocation.ArtifactLocation.URI
			}
		}
		got[r.RuleID] = r.Level + " " + at
	}
	for rule, want := range map[string]string{
		"audit.clients/~/work/app/AGENTS.md": "warning %SRCROOT% AGENTS.md",
		"audit.clients/~/work/app/CLAUDE.md": "error %SRCROOT% CLAUDE.md",
		"audit.clients/~/work/AGENTS.md":     "error no file",
	} {
		if got[rule] != want {
			t.Errorf("%s is %q, want %q\n%s", rule, got[rule], want, out)
		}
	}
}
