package git

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A repository with no commit has no HEAD to read, and git.diff read what was staged
// through the one that was not there and panicked. Everything here answers in one,
// before a file is staged and after, with another beside it that is not tracked, and
// what needs a commit says that there is none.
func TestARepositoryWithNoCommitIsAnswered(t *testing.T) {
	const file = "sub/a.txt"
	for name, c := range map[string]struct {
		run    plugin.Handler
		values map[string]any
		// What the answer holds, or the code of the refusal, with nothing staged
		// and with one file staged.
		empty, staged string
	}{
		"git.status":                  {run: runStatus, empty: "working tree clean", staged: file},
		"git.log":                     {run: runLog, values: map[string]any{"limit": 20}, empty: "no commits yet", staged: "no commits yet"},
		"git.branches":                {run: runBranches, empty: "no branches", staged: "no branches"},
		"git.overview":                {run: runOverview, empty: "Value:no commits yet", staged: "1 staged"},
		"git.blame":                   {run: runBlame, values: map[string]any{"file": file}, empty: "git.blame.nohead", staged: "git.blame.nohead"},
		"git.diff":                    {run: runDiff, empty: "no uncommitted changes", staged: "+++ b/" + file},
		"git.diff of a path":          {run: runDiff, values: map[string]any{"file": file}, empty: "git.path.notfound", staged: "+++ b/" + file},
		"git.diff of a commit":        {run: runDiff, values: map[string]any{"commit": "HEAD"}, empty: "git.diff.unresolved", staged: "git.diff.unresolved"},
		"git.diff of a commit's path": {run: runDiff, values: map[string]any{"commit": "HEAD", "file": file}, empty: "git.diff.unresolved", staged: "git.diff.unresolved"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			answers := func(want string) {
				t.Helper()
				values := map[string]any{}
				for k, v := range c.values {
					if k == "file" {
						v = filepath.Join(dir, file)
					}
					values[k] = v
				}
				v, err := c.run(context.Background(), req(t, dir, values))
				got := fmt.Sprintf("%+v", v)
				if err != nil {
					got = errCode(err)
				}
				if !strings.Contains(got, want) {
					t.Errorf("the answer is %v %s, want %q in it", err, got, want)
				}
			}
			answers(c.empty)
			writeFile(t, dir, file, "one\n")
			byGit(t, dir, "add", ".")
			writeFile(t, dir, "untracked.txt", "one\n")
			answers(c.staged)
		})
	}
}
