package git

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/cli"
)

// A commit is read by its message and keyed by its hash. A block drawn for a
// narrow terminal was headed by the hash, with the message a field beneath it,
// and a log is read for the messages.
func TestACommitIsHeadedByItsMessageAndFollowedByItsHash(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "retry the token refresh")
	tbl := table(t, runLog, req(t, dir, map[string]any{"limit": defaultLogLimit}))

	var out bytes.Buffer
	if err := cli.Render(&out, tbl, cli.Options{Format: cli.Pretty, NoColor: true, Width: 40}); err != nil {
		t.Fatal(err)
	}
	want := "  retry the token refresh · " + tbl.Rows[0][0]
	if !strings.HasPrefix(out.String(), want+"\n") {
		t.Errorf("the block is not headed %q:\n%s", want, out.String())
	}
	if strings.Contains(out.String(), "message") {
		t.Errorf("the message is also a field of its own block:\n%s", out.String())
	}
}
