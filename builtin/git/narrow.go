package git

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/this-is-tobi/rta/builtin/internal/gitclone"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// narrowed is the part of a repository a diff is asked for: a file or a
// directory, by its path from the root, and "." for the whole.
type narrowed struct{ to string }

func (n narrowed) whole() bool { return n.to == "." }

// paths are the ones of paths a diff of n shows, in their order: the ones in it, and a
// repository that is listed whole (nestedRepositories) and that it is in.
func (n narrowed) paths(paths []string) []string {
	if n.whole() {
		return paths
	}
	holds := within(n.to)
	var out []string
	for _, p := range paths {
		if holds(p) || strings.HasSuffix(p, "/") && strings.HasPrefix(n.to, p) {
			out = append(out, p)
		}
	}
	return out
}

// changes are the ones of changes with a side in n: a move is one change with
// two names, and a file is as much about to where it went as to where it came
// from.
func (n narrowed) changes(changes object.Changes) object.Changes {
	if n.whole() {
		return changes
	}
	holds := within(n.to)
	var out object.Changes
	for _, c := range changes {
		if holds(c.From.Name) || holds(c.To.Name) {
			out = append(out, c)
		}
	}
	return out
}

// lost are the ones of dirs a diff of n says nothing of: a directory in n, and one n
// is in.
func (n narrowed) lost(dirs lostDirs) lostDirs {
	maps.DeleteFunc(dirs, func(dir string, _ error) bool { return !within(n.to)(dir) && !within(dir)(n.to) })
	return dirs
}

// unknown is the refusal of a file neither the working tree nor any of trees
// holds, nil where one does; where says which commit the trees are of.
//
// **An empty patch is an answer about a file.** `no uncommitted changes in
// deplyo.yaml` reads as deploy.yaml being clean, to whoever mistyped it.
func (n narrowed) unknown(req plugin.Request, repo *git.Repository, where string, trees ...*object.Tree) *view.Error {
	for _, t := range trees {
		if t == nil {
			continue
		}
		if _, err := t.FindEntry(n.to); err == nil {
			return nil
		}
	}
	if n.onDisk(req, repo) {
		return nil
	}
	return view.Errorf("git.path.notfound", "%s is neither in the working tree nor in %s", n.to, where).
		WithHint("a relative path is taken from the directory rta runs in").WithInput("file")
}

// onDisk reports whether the working tree of repo has what n names.
func (n narrowed) onDisk(req plugin.Request, repo *git.Repository) bool {
	wt, err := worktreeOf(repo)
	if err != nil {
		return false
	}
	dir, err := worktreeDir(req, wt)
	return err == nil && newWorkingFiles(dir).at(n.to) != nil
}

// openNarrowed opens the repository a diff is asked about, and says which part of
// it: `path` where it is given, and otherwise the repository `file` is in, or the
// one around the working directory where neither is. done is openRepo's.
//
// A checkout named alone is the whole of it: `rta git diff ~/src/shop` names a
// directory, and the changes in it are the checkout's. So is a repository with no
// working tree, which no path is in, and a remote, which is no path at all.
func openNarrowed(ctx context.Context, req plugin.Request) (_ *git.Repository, done func(), _ narrowed, _ *view.Error) {
	path, file := req.String("path"), req.String("file")
	at := func(dir string) (*git.Repository, func(), *view.Error) {
		return openRepo(ctx, req.With(map[string]any{"path": dir}))
	}
	if path == "" && gitclone.Elsewhere(req, file) && !knownHere(ctx, req, file, at) {
		path, file = file, ""
	}
	whole := narrowed{to: "."}
	switch {
	case path == "" && file == "":
		repo, done, verr := at(".")
		return repo, done, whole, verr
	case file == "":
		repo, done, verr := at(path)
		return repo, done, whole, verr
	case path != "":
		repo, done, verr := at(path)
		return narrowTo(req, repo, done, file, verr)
	}
	if repo, done, only, found := recordedHere(ctx, req, file, at); found {
		return repo, done, only, nil
	}
	root, itself, verr := repositoryOf(req, file)
	if verr != nil {
		return nil, nil, whole, verr
	}
	repo, done, verr := at(root)
	switch {
	case verr != nil && verr.Input == "path":
		return nil, nil, whole, verr.WithInput("file")
	case verr != nil || itself:
		return repo, done, whole, verr
	}
	return narrowTo(req, repo, done, file, nil)
}

// narrowTo narrows a diff of repo to file, as the file inputs of this plugin name
// one (repoFile). verr is opening repo's, handed on.
func narrowTo(req plugin.Request, repo *git.Repository, done func(), file string, verr *view.Error) (
	*git.Repository, func(), narrowed, *view.Error,
) {
	if verr != nil {
		return nil, nil, narrowed{}, verr
	}
	rel, verr := repoFile(repo, file, req.Surface(), req.Surface().ArgumentName("file"))
	if verr != nil {
		done()
		return nil, nil, narrowed{}, verr.WithInput("file")
	}
	return repo, done, narrowed{to: rel}, nil
}

// repositoryOf is the directory of the repository file is in, and whether file is
// that repository itself. A file that is gone is looked for from the nearest
// directory above it that is there, since a deletion is a change like another,
// and one in no repository is refused as not there before it is as being in none.
func repositoryOf(req plugin.Request, file string) (root string, itself bool, _ *view.Error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", false, view.Errorf("git.path.invalid", "%s: %v", file, err).WithInput("file")
	}
	look := &beneathRoots{req: req}
	defer look.close()
	from := abs
	for {
		checked, verr := req.Confine("path", from)
		if verr != nil {
			return "", false, verr.WithInput("file")
		}
		if _, err := look.Stat(checked); err == nil || filepath.Dir(from) == from {
			break
		}
		from = filepath.Dir(from)
	}
	root, verr := repoRoot(req, from)
	if verr != nil {
		return "", false, verr.WithInput("file")
	}
	if from != abs && root == from && !isRepository(look, root) {
		return "", false, view.Errorf("git.path.notfound", "no such file or directory: %s", asTyped(file, abs)).
			WithHint("name a file or a directory inside a git repository, or a repository itself").WithInput("file")
	}
	return root, realPath(root) == realPath(abs), nil
}

// isRepository reports whether dir is one repoRoot stops at, which it hands back
// as it hands back the path it was given where it found none.
func isRepository(look *beneathRoots, dir string) bool {
	_, err := look.Stat(filepath.Join(dir, gitDirName))
	return err == nil || isGitDir(look, dir)
}

// knownHere reports whether file is one that the repository around the working
// directory has, asked of a name that is not on the disk and that a remote could have
// (gitclone.Elsewhere). A deletion is a change like another, and the row of one names
// a file as whoever wrote the repository called it.
//
// Taken from the root as well, which is where `git status` names a file from. In a
// directory below, a name copied from it is not the file's, and it is refused as one
// that is not there; it was called as a host before.
func knownHere(ctx context.Context, req plugin.Request, file string, at func(string) (*git.Repository, func(), *view.Error)) bool {
	if gitclone.IsURL(file) {
		return false
	}
	repo, done, verr := at(".")
	if verr != nil {
		return false
	}
	defer done()
	names := comparedIn(req)
	if rel, verr := repoFile(repo, file, req.Surface(), ""); verr == nil && (narrowed{to: rel}).recorded(ctx, repo, names) {
		return true
	}
	fromRoot := narrowed{to: file}
	return fromRoot.recorded(ctx, repo, names) || fromRoot.onDisk(req, repo)
}

// comparedIn are the commits a diff req asks for is made of, as they are named: the one it
// names and the one before it, or the two of a range. None is the diff of the working tree.
func comparedIn(req plugin.Request) []string {
	if commit := strings.TrimPrefix(req.String("commit"), "^"); commit != "" {
		return []string{commit, commit + "~1"}
	}
	if r, verr := rangeOf(req); verr == nil && r.dots != "" {
		return []string{r.from, r.to}
	}
	return nil
}

// recorded reports whether repo holds what n names: staged, in the last commit, or in one of
// those names name.
func (n narrowed) recorded(ctx context.Context, repo *git.Repository, names []string) bool {
	if idx, err := repo.Storer.Index(); err == nil {
		if _, err := idx.Entry(n.to); err == nil {
			return true
		}
	}
	trees := []*object.Tree{headTree(repo)}
	if commits, err := commitsOf(repo); err == nil {
		for _, name := range names {
			if commit, err := revision(ctx, repo, commits, name); err == nil {
				tree, _ := commit.Tree()
				trees = append(trees, tree)
			}
		}
	}
	return slices.ContainsFunc(trees, func(t *object.Tree) bool {
		if t == nil {
			return false
		}
		_, err := t.FindEntry(n.to)
		return err == nil
	})
}

// recordedHere is the repository around the working directory, where file is
// another one inside it that it records: a submodule, or a link to a checkout.
//
// **What it records of that one is what its status lists**, the commit it moved
// to, and the diff of the row is about that and not about what is uncommitted
// inside. A clone it does not record is a repository of its own that happens to sit
// there, as every checkout of a versioned home directory does, and naming one still
// answers for it. From inside the submodule the working directory's repository is
// the submodule, and it is the one that answers.
func recordedHere(ctx context.Context, req plugin.Request, file string, at func(string) (*git.Repository, func(), *view.Error)) (
	_ *git.Repository, done func(), _ narrowed, found bool,
) {
	root, itself, verr := repositoryOf(req, file)
	if verr != nil || !itself {
		return nil, nil, narrowed{}, false
	}
	here, verr := repoRoot(req, ".")
	if verr != nil || realPath(here) == realPath(root) {
		return nil, nil, narrowed{}, false
	}
	repo, done, verr := at(here)
	repo, done, only, verr := narrowTo(req, repo, done, file, verr)
	if verr != nil {
		return nil, nil, narrowed{}, false
	}
	if only.recorded(ctx, repo, nil) {
		return repo, done, only, true
	}
	done()
	return nil, nil, narrowed{}, false
}
