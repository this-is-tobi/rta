package plugindist

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/gitenv"
)

// gitIn is what git says of the repository in dir, whatever the environment names.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	base := []string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false",
		"-c", "tag.gpgsign=false", "-c", "maintenance.auto=false"}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Env = gitenv.Without(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// A hook of a linked worktree runs with GIT_DIR naming the project, and rta run from one
// attaches, pins, describes and updates the index, and leaves the project as it was.
func TestAnIndexIsTheRepositoryRtaActsOnWhereGitNamesAnother(t *testing.T) {
	testData(t)
	ctx := context.Background()
	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	first := gitIn(t, repo, "rev-parse", "HEAD")
	writeManifests(t, repo, map[string]string{"redis": named(goodManifest, "redis")})
	commitAll(t, repo, "add redis")

	upstream := gitFixture(t, map[string]string{"pg": goodManifest})
	project := filepath.Join(t.TempDir(), "project")
	if out, err := exec.Command("git", "clone", "--quiet", upstream, project).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v: %s", err, out)
	}
	writeManifests(t, upstream, map[string]string{"etcd": named(goodManifest, "etcd")})
	commitAll(t, upstream, "add etcd")
	state := func() string {
		return gitIn(t, project, "rev-parse", "--symbolic-full-name", "HEAD") + "\n" +
			gitIn(t, project, "rev-parse", "HEAD") + "\n" + gitIn(t, project, "config", "--local", "--list") + "\n" +
			gitIn(t, project, "status", "--porcelain")
	}
	before := state()

	t.Setenv("GIT_DIR", filepath.Join(project, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(project, ".git", "index"))

	if verr := AddIndexAt(ctx, "frozen", repo, first); verr != nil {
		t.Fatalf("add --ref: %v", verr)
	}
	if verr := AddIndex(ctx, "moving", repo); verr != nil {
		t.Fatalf("add: %v", verr)
	}
	frozen, _ := IndexByName("frozen")
	moving, _ := IndexByName("moving")
	if at := gitIn(t, frozen.Dir, "rev-parse", "HEAD"); at != first {
		t.Errorf("the pinned index is at %s, want %s", at, first)
	}
	if pin := IndexPin(ctx, frozen); pin != first {
		t.Errorf("the pin reads %q, want %s", pin, first)
	}
	if origin, verr := IndexOrigin(ctx, moving); verr != nil || origin != repo {
		t.Errorf("the origin reads %q, %v, want %s", origin, verr, repo)
	}
	writeManifests(t, repo, map[string]string{"kube": named(goodManifest, "kube")})
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "--quiet", "-m", "add kube")
	if verr := UpdateIndex(ctx, ""); verr != nil {
		t.Errorf("update: %v", verr)
	}
	if listed, _ := Manifests(moving); len(listed) != 3 {
		t.Errorf("the index that follows its branch lists %d manifests after the update, want 3", len(listed))
	}
	if after := state(); after != before {
		t.Errorf("the project went from\n%s\nto\n%s", before, after)
	}
}

// What git says of one repository and does not list among the variables that do. Each
// would leave the clone of an index without a commit, or without a clone: the namespace
// is asked of the index's repository too, the tree is not in it, and a hook that runs
// while a push is received may move no ref.
func TestAnIndexIsAttachedWhateverIsSaidOfAnotherRepository(t *testing.T) {
	for name, value := range map[string]string{
		"GIT_NAMESPACE":       "project",
		"GIT_ATTR_SOURCE":     "refs/heads/of-the-project",
		"GIT_QUARANTINE_PATH": "objects/incoming",
	} {
		t.Run(name, func(t *testing.T) {
			testData(t)
			repo := gitFixture(t, map[string]string{"pg": goodManifest})
			t.Setenv(name, value)
			if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
				t.Errorf("add: %v", verr)
			}
		})
	}
}

// What a template holds is copied into a clone, hooks with it, and git runs them there.
func TestAnIndexIsClonedWithoutTheTemplateOfAnotherRepository(t *testing.T) {
	testData(t)
	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	template, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	if err := os.Mkdir(filepath.Join(template, "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(template, "hooks", "post-checkout"), []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_TEMPLATE_DIR", template)
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatalf("add: %v", verr)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the template's hook ran on the clone of an index")
	}
}

// git reads GIT_ALLOW_PROTOCOL before its configuration, the -c of rta's included.
func TestTheTransportsRtaRefusesStayRefusedWhateverTheEnvironmentAllows(t *testing.T) {
	testData(t)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:https:ssh:http:git:ext")
	ran := filepath.Join(t.TempDir(), "ran")
	for _, address := range []string{"ext::sh -c touch% " + ran, "http://127.0.0.1:1/index", "git://127.0.0.1:1/index"} {
		out, err := gitCommand(t.Context(), "ls-remote", "--", address).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "not allowed") {
			t.Errorf("%s: %v: %s", address, err, out)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("an ext:: address ran its command")
	}
}

// Data kept under a home that is itself a repository: a directory placed among the
// indexes by hand is none, and the repository around it does not answer for it.
func TestTheRepositoryAroundTheIndexesDoesNotAnswerForOne(t *testing.T) {
	for name, data := range map[string]func(home string) string{
		"data named from the root":               func(home string) string { return filepath.Join(home, "data") },
		"data named from where rta is run, home": func(string) string { return "data" },
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			upstream := gitFixture(t, map[string]string{"pg": goodManifest})
			home := filepath.Join(t.TempDir(), "home")
			if out, err := exec.Command("git", "clone", "--quiet", upstream, home).CombinedOutput(); err != nil {
				t.Fatalf("clone: %v: %s", err, out)
			}
			before := gitIn(t, home, "rev-parse", "HEAD")
			writeManifests(t, upstream, map[string]string{"etcd": named(goodManifest, "etcd")})
			commitAll(t, upstream, "add etcd")
			t.Chdir(home)
			t.Setenv("RTA_DATA_DIR", data(home))
			placed := filepath.Join(indexesDir(), "placed")
			if err := os.MkdirAll(placed, 0o700); err != nil {
				t.Fatal(err)
			}
			writeManifests(t, placed, map[string]string{"pg": goodManifest})

			if origin, verr := IndexOrigin(ctx, Index{Name: "placed", Dir: placed}); verr == nil {
				t.Errorf("a directory that is no repository has the origin %q", origin)
			}
			if verr := UpdateIndex(ctx, "placed"); verr == nil || verr.Code != "plugin.index.update" {
				t.Errorf("updating it: %v, want plugin.index.update", verr)
			}
			if after := gitIn(t, home, "rev-parse", "HEAD"); after != before {
				t.Errorf("updating it moved the repository around it from %s to %s", before, after)
			}
		})
	}
}

// The pin is what the attach wrote in the clone. The same key in a person's own
// configuration would hold every index back.
func TestAPinIsReadFromTheIndexAlone(t *testing.T) {
	testData(t)
	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatalf("add: %v", verr)
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[rta]\n\tpin = v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	ix, _ := IndexByName("lab")
	if pin := IndexPin(context.Background(), ix); pin != "" {
		t.Errorf("an index attached at no ref is pinned at %q", pin)
	}
}
