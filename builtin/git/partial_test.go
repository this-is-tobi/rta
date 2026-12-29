package git

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// fetchedFromOrigin is what can be done about an object git left with the one remote of a
// partial clone.
const fetchedFromOrigin = "this is a partial clone: git fetches the objects it lacks from origin as it needs them, and " +
	"this reader fetches nothing; asking git the same brings them here, and `git fetch --refetch --no-filter` brings every one"

// historyToFilter is a repository whose older commits hold a file and a directory that the
// newest has otherwise, so that a clone git leaves objects out of lacks some of them.
func historyToFilter(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	// Two answers about a commit of this second are not the same once the next one begins.
	old := time.Now().Add(-50 * time.Hour).Format(time.RFC3339)
	t.Setenv("GIT_AUTHOR_DATE", old)
	t.Setenv("GIT_COMMITTER_DATE", old)
	byGit(t, src, "init", "-q", "-b", "main", ".")
	byGit(t, src, "config", "uploadpack.allowFilter", "true")
	for _, content := range []string{"one\n", "one\ntwo\n", "one\ntwo\nthree\n"} {
		writeFile(t, src, "sub/a.txt", content)
		writeFile(t, src, "sub/same.txt", "same\n")
		writeFile(t, src, "b.txt", "of "+content)
		byGit(t, src, "add", ".")
		byGit(t, src, "commit", "-qm", "with "+strings.ReplaceAll(strings.TrimSpace(content), "\n", " "))
	}
	return src
}

// filtered is the clone git makes of the repository at src with filter, which lacks
// objects.
func filtered(t *testing.T, src, filter string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "clone")
	byGit(t, t.TempDir(), "clone", "-q", "--filter="+filter, "file://"+src, dir)
	if lacks(t, dir) == "" {
		t.Fatalf("a clone made with --filter=%s lacks nothing", filter)
	}
	return dir
}

// lacks is each object the repository at dir names and does not hold, a line each, asked
// so that git fetches none of them.
func lacks(t *testing.T, dir string) string {
	t.Helper()
	var missing strings.Builder
	for line := range strings.Lines(byGit(t, dir, "rev-list", "--objects", "--missing=print", "HEAD")) {
		if strings.HasPrefix(line, "?") {
			missing.WriteString(line)
		}
	}
	return missing.String()
}

// A clone git leaves the older contents out of was refused whole, to each capability that
// reads an object, and what it lacks is only what the older commits held: its status, its
// history, its branches and what is uncommitted in it are answered as in a whole one.
func TestAPartialCloneAnswersAsAWholeOneFromWhatItHolds(t *testing.T) {
	src := historyToFilter(t)
	edit := func(dir string) {
		writeFile(t, dir, "sub/a.txt", "one\n2\nthree\n")
		writeFile(t, dir, "b.txt", "staged\n")
		byGit(t, dir, "add", "b.txt")
		byGit(t, dir, "mv", "sub/same.txt", "moved.txt")
		writeFile(t, dir, "sub/new.txt", "new\n")
	}
	whole := filepath.Join(t.TempDir(), "clone")
	byGit(t, t.TempDir(), "clone", "-q", "file://"+src, whole)
	edit(whole)
	for _, filter := range []string{"blob:none", "tree:0"} {
		dir := filtered(t, src, filter)
		edit(dir)
		before := lacks(t, dir)
		if got, want := porcelain(table(t, runStatus, req(t, dir, nil))), changedByGit(t, dir); got != want || got == "" {
			t.Errorf("%s: the status lists\n%swhere git lists\n%s", filter, got, want)
		}
		for name, answer := range map[string]func(dir string) string{
			"git.log":      func(dir string) string { return logged(logOf(t, dir, map[string]any{})) },
			"git.diff":     func(dir string) string { return text(t, runDiff, req(t, dir, nil)) },
			"git.branches": func(dir string) string { return strings.Join(table(t, runBranches, req(t, dir, nil)).Rows[0], " ") },
			"git.overview": func(dir string) string {
				v, err := compactOverview(context.Background(), req(t, dir, nil), true)
				if err != nil {
					t.Fatal(err)
				}
				var said strings.Builder
				for _, p := range v.(view.KeyValue).Pairs {
					said.WriteString(p.Key + " " + p.Value + "\n")
				}
				return said.String()
			},
		} {
			if got, want := answer(dir), answer(whole); got != want || strings.Contains(got, "missing") {
				t.Errorf("%s: %s answers\n%s\nwhere it answers of a whole clone\n%s", filter, name, got, want)
			}
		}
		if after := lacks(t, dir); after != before {
			t.Errorf("%s: objects were fetched to answer: the clone lacks\n%swhere it lacked\n%s", filter, after, before)
		}
	}
}

// What the answer needs and git left with the remote is said to be there, with what brings
// it here, and not to be lost, which `git fsck` would be the word for: it lists nothing of
// it. Nothing is fetched to find that out. Once git was asked the same, it is answered.
func TestWhatAPartialCloneLacksIsSaidToBeWithItsRemote(t *testing.T) {
	src := historyToFilter(t)
	for name, c := range map[string]struct {
		filter string
		run    func(dir string) (view.View, error)
		says   string
		git    []string
	}{
		"a blame": {
			"blob:none", func(dir string) (view.View, error) {
				return runBlame(context.Background(), req(t, dir, map[string]any{"file": filepath.Join(dir, "sub", "a.txt")}))
			},
			"its version in ", []string{"blame", "sub/a.txt"},
		},
		"the diff of a commit": {
			"blob:none", func(dir string) (view.View, error) {
				return runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD"}))
			},
			"sub/a.txt changed, not diffed: its content before, object ", []string{"show"},
		},
		"the diff of a commit without its tree": {
			"tree:0", func(dir string) (view.View, error) {
				return runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD~1"}))
			},
			"reading HEAD~1: the tree of ", []string{"show", "HEAD~1"},
		},
		"the history of a file": {
			"tree:0", func(dir string) (view.View, error) {
				return runLog(context.Background(), req(t, dir, map[string]any{"limit": defaultLogLimit, "file": filepath.Join(dir, "sub", "a.txt")}))
			},
			"walking log: an object it needs is missing from this repository", []string{"log", "--", "sub/a.txt"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filtered(t, src, c.filter)
			before := lacks(t, dir)
			said := saidOf(c.run(dir))
			if !strings.Contains(said, c.says) || !strings.HasSuffix(strings.TrimSpace(said), fetchedFromOrigin) || strings.Contains(said, "fsck") {
				t.Errorf("it says\n%s\nwant %q, and then\n%s", said, c.says, fetchedFromOrigin)
			}
			if after := lacks(t, dir); after != before {
				t.Errorf("objects were fetched to answer: the clone lacks\n%swhere it lacked\n%s", after, before)
			}
			byGit(t, dir, c.git...)
			if said := saidOf(c.run(dir)); strings.Contains(said, "missing") {
				t.Errorf("git was asked the same, and it still says\n%s", said)
			}
		})
	}
}

// saidOf is an answer as it is read: the text of one, or the message of a refusal and its
// hint.
func saidOf(v view.View, err error) string {
	var verr *view.Error
	if errors.As(err, &verr) {
		return verr.Message + "\n" + verr.Hint
	}
	if body, ok := v.(view.Text); ok {
		return body.Body
	}
	return ""
}

// afterTheMissing is what git.diff says can be done about the content of the one file of
// the one commit of the repository at dir, which loses it.
func afterTheMissing(t *testing.T, dir string) string {
	t.Helper()
	loses(t, dir, "HEAD:a.txt")
	body := strings.TrimSuffix(text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})), "\n")
	return body[strings.LastIndexByte(body, '\n')+1:]
}
