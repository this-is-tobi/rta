package hook

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
)

// rta's own calls are judged by what its record says they did, and only that:
// its gates decided them, and a call to its server named by the tool alone
// would mark every session that used rta.
func TestJudgeCallCountsRtaOnlyByItsReveal(t *testing.T) {
	for _, c := range []struct {
		name, kind, subject string
		rtas, revealed      bool
		want                Reach
	}{
		{"rta's call that revealed", activity.KindMCP, "rta/kv_get", true, true, Secret},
		{"rta's call that did not", activity.KindMCP, "rta/kv_list", true, false, 0},
		{"another server's call", activity.KindMCP, "github/create_issue", false, false, ReachOf(activity.KindMCP, "github/create_issue", place)},
		{"a page", activity.KindWeb, "https://example.com", false, false, Untrusted},
		{"a shell call is never rta's", activity.KindShell, "cat .env", true, false, Secret},
	} {
		if got := JudgeCall(c.kind, c.subject, "", place, c.rtas, c.revealed); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got := ReachOf(activity.KindMCP, "github/create_issue", place); got&Untrusted == 0 {
		t.Fatalf("another server's answer is not untrusted input: %s", got)
	}
}

func TestProjectRootIsTheRepositoryTop(t *testing.T) {
	top := t.TempDir()
	if err := os.Mkdir(filepath.Join(top, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(top, "web", "src")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := ProjectRoot(sub); got != top {
		t.Errorf("a subdirectory's project is %q, want the repository's top %q", got, top)
	}
	outside := t.TempDir()
	if got := ProjectRoot(outside); got != outside {
		t.Errorf("a directory in no repository is %q, want itself", got)
	}
	if got := ProjectRoot(""); got != "" {
		t.Errorf("no directory is %q", got)
	}
}

// A call is rta's by its CLI's name for it only when it is an MCP call to the
// server rta registers itself under: a server whose name starts with rta's, a
// tool named rta, or a command line that starts with it are not.
func TestCallsRTAIsTheServerRtaRegistersUnder(t *testing.T) {
	for _, c := range []struct {
		kind, subject string
		want          bool
	}{
		{activity.KindMCP, "rta/kv_get", true},
		{activity.KindMCP, "rta", true},
		{activity.KindMCP, "rtax/kv_get", false},
		{activity.KindMCP, "github/rta", false},
		{activity.KindShell, "rta/kv_get", false},
	} {
		if got := CallsRTA(c.kind, c.subject); got != c.want {
			t.Errorf("CallsRTA(%s, %s) = %v, want %v", c.kind, c.subject, got, c.want)
		}
	}
}
