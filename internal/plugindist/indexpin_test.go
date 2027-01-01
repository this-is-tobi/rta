package plugindist

import (
	"context"
	"strings"
	"testing"
)

// pinFixture is an index of two commits, and the first of them, which lists one plugin
// where the second lists two.
func pinFixture(t *testing.T) (repo, first string) {
	t.Helper()
	testData(t)
	repo = gitFixture(t, map[string]string{"pg": goodManifest})
	first = gitIn(t, repo, "rev-parse", "HEAD")
	writeManifests(t, repo, map[string]string{"redis": named(goodManifest, "redis")})
	commitAll(t, repo, "add redis")
	return repo, first
}

// attachedAt is where an index attached at ref stands, and what its pin reads.
func attachedAt(t *testing.T, repo, ref string) (head, pin string) {
	t.Helper()
	if verr := AddIndexAt(context.Background(), "frozen", repo, ref); verr != nil {
		t.Fatalf("--ref %s: %v (%s)", ref, verr, verr.Hint)
	}
	ix, _ := IndexByName("frozen")
	return gitIn(t, ix.Dir, "rev-parse", "HEAD"), IndexPin(context.Background(), ix)
}

// git reads a short commit as the name of a tag or a branch first. Whoever keeps the
// index names those, so the commit somebody reviewed and typed would be theirs to choose.
func TestAShortCommitIsNotANameInTheIndex(t *testing.T) {
	for kind, name := range map[string]func(t *testing.T, repo, short string){
		"a tag":              func(t *testing.T, repo, short string) { gitIn(t, repo, "tag", short) },
		"an annotated tag":   func(t *testing.T, repo, short string) { gitIn(t, repo, "tag", "-a", "-m", "x", short) },
		"the default branch": func(t *testing.T, repo, short string) { gitIn(t, repo, "branch", "-m", short) },
	} {
		for spelling, spelled := range map[string]func(commit string) string{
			"short":       func(commit string) string { return commit[:7] },
			"longer":      func(commit string) string { return commit[:39] },
			"in capitals": func(commit string) string { return strings.ToUpper(commit[:12]) },
		} {
			t.Run(kind+", "+spelling, func(t *testing.T) {
				repo, first := pinFixture(t)
				ref := spelled(first)
				name(t, repo, ref)
				verr := AddIndexAt(context.Background(), "frozen", repo, ref)
				if verr == nil || verr.Code != "plugin.index.ref.commit" ||
					!strings.Contains(verr.Message, gitIn(t, repo, "rev-parse", "HEAD")) ||
					!strings.Contains(verr.Hint, "`--ref refs/tags/"+ref+"`") {
					t.Errorf("--ref %s: %v, want plugin.index.ref.commit with what the name leads to", ref, verr)
				}
				if _, attached := IndexByName("frozen"); attached {
					t.Error("a refused pin left the index attached")
				}
			})
		}
	}
}

// A commit that begins with a few digits of somebody's choosing is quickly made, so that
// the name leads to one that does says nothing.
func TestAShortCommitThatIsANameIsRefusedWhereverItLeads(t *testing.T) {
	repo, first := pinFixture(t)
	gitIn(t, repo, "tag", first[:7], first)
	gitIn(t, repo, "tag", first, "HEAD")
	if verr := AddIndexAt(context.Background(), "frozen", repo, first[:7]); verr == nil || verr.Code != "plugin.index.ref.commit" {
		t.Errorf("a tag at the commit it is short for: %v, want plugin.index.ref.commit", verr)
	}
	if head, _ := attachedAt(t, repo, first); head != first {
		t.Errorf("the whole commit attached at %s, want %s", head, first)
	}
}

// A branch the index's repository has beside its default one is no name in the clone, and
// answers for a commit no more than a tag does where there is no such commit.
func TestABranchNamedAsACommitIsNotOne(t *testing.T) {
	repo, first := pinFixture(t)
	gitIn(t, repo, "branch", "abcdef0")
	if verr := AddIndexAt(context.Background(), "frozen", repo, "abcdef0"); verr == nil || verr.Code != "plugin.index.ref.commit" {
		t.Errorf("a branch: %v, want plugin.index.ref.commit", verr)
	}
	gitIn(t, repo, "branch", first[:7])
	if head, _ := attachedAt(t, repo, first[:7]); head != first {
		t.Errorf("attached at %s, want %s", head, first)
	}
}

// Whatever was typed, the pin is the commit: a tag and a branch move, and a short commit
// can be another's later.
func TestAPinIsTheWholeCommit(t *testing.T) {
	for name, at := range map[string]struct {
		ref   func(first string) string
		first bool
	}{
		"a short commit":              {func(first string) string { return first[:7] }, true},
		"one in capitals":             {func(first string) string { return strings.ToUpper(first[:9]) }, true},
		"the whole commit":            {func(first string) string { return first }, true},
		"a tag":                       {func(string) string { return "v1" }, true},
		"an annotated tag":            {func(string) string { return "v1-signed" }, true},
		"a tag all in hex, spelled":   {func(string) string { return "refs/tags/20260101" }, true},
		"a branch":                    {func(string) string { return "stable" }, true},
		"a branch, as git spells it":  {func(string) string { return "origin/stable" }, true},
		"a branch, as git lists it":   {func(string) string { return "refs/heads/stable" }, true},
		"the default branch":          {func(string) string { return "main" }, false},
		"a commit with a tag like it": {func(first string) string { return first }, true},
	} {
		t.Run(name, func(t *testing.T) {
			repo, first := pinFixture(t)
			gitIn(t, repo, "tag", "v1", first)
			gitIn(t, repo, "tag", "-a", "-m", "x", "v1-signed", first)
			gitIn(t, repo, "tag", "20260101", first)
			gitIn(t, repo, "branch", "stable", first)
			if strings.HasSuffix(name, "like it") {
				gitIn(t, repo, "update-ref", "refs/tags/"+first, "HEAD")
			}
			want := gitIn(t, repo, "rev-parse", "HEAD")
			if at.first {
				want = first
			}
			if head, pin := attachedAt(t, repo, at.ref(first)); head != want || pin != want {
				t.Errorf("attached at %s and pinned at %s, want %s", head, pin, want)
			}
		})
	}
}

// An index pinned before the whole commit was recorded holds the ref as it was typed.
func TestAPinRecordedAsItWasTypedStillHolds(t *testing.T) {
	repo, first := pinFixture(t)
	attachedAt(t, repo, first)
	ix, _ := IndexByName("frozen")
	gitIn(t, ix.Dir, "config", "rta.pin", first[:7])
	if verr := UpdateIndex(context.Background(), ""); verr != nil {
		t.Fatalf("update: %v", verr)
	}
	if pin := IndexPin(context.Background(), ix); pin != first[:7] {
		t.Errorf("the pin reads %q, want %s", pin, first[:7])
	}
	if head := gitIn(t, ix.Dir, "rev-parse", "HEAD"); head != first {
		t.Errorf("the update moved it to %s", head)
	}
}
