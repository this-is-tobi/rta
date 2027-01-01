package plugindist

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/gitenv"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// An index is a git repository holding index/<name>.yaml manifests — Krew's
// shape, adopted with its reasons: git buys partial updates,
// signed commits, blame and rollback, and every author already knows how to
// open a pull request against one. rta shells out to git the way tunnels
// shell out to kubectl and ssh: the operator's transports, proxies and
// credentials keep working, and rta adopts none of their maintenance — with
// three named exceptions it does own, and gitHardening says which and why.
//
// There is no default index, and one known one. rta attaches nothing on its
// own; `rta plugin index add official` attaches the first-party index by a
// name rta reserves for it (known.go), and `rta plugin index add <name>
// <repository>` attaches any other. The first index attached is still a
// decision the operator makes by name — it is just one line long now.

// indexName bounds what an index may be called: it becomes a directory under
// rta's data dir and a prefix in `index/plugin` specs, so the grammar is the
// profile-name one — nothing a filesystem or a shell could read differently.
var indexName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// git is overridable in tests that need a git that misbehaves; the ordinary
// tests use the real one against local repositories.
var gitBin = "git"

// gitHardening is prepended to every git rta runs.
//
// protocol.ext.allow=never is the one that matters: the ext:: transport takes
// a command line as its argument, so a repository URL is an execution when it
// is allowed. git's own default is already never — `git clone -- "ext::…"`
// answers `fatal: transport 'ext' not allowed` — so this closes no hole git
// leaves open. What it refuses to do is *depend* on a default:
// `protocol.allow = always` is a line CI images and container bases grow so
// that submodules over file:// work, and a per-command -c beats it.
//
// It belongs on the pull as much as the clone, and that is not symmetry. The
// clone's URL went through classifyGitURL; the pull's comes back out of
// .git/config, where an index attached before that grammar existed — or a
// `git remote set-url` by hand — put it, and where nothing re-reads it.
//
// http and git are the two transports classifyGitURL refuses, stated again
// where git can enforce them: an https URL that redirects to http is a
// downgrade the grammar never sees.
//
// Not protocol.allow=never, which is the default for every protocol without an
// explicit policy and would therefore refuse file — every local index, and
// every test in this package — along with https and ssh. Re-enabling them one
// by one would make rta the owner of git's transport table, and the first
// operator whose forge needs something rta did not list would be blocked for
// no security gain. Naming the three rta has decided are not repositories
// leaves the rest to the operator's git, which is the division "rta shells out
// to git" makes everywhere else.
var gitHardening = []string{
	"-c", "protocol.ext.allow=never",
	"-c", "protocol.http.allow=never",
	"-c", "protocol.git.allow=never",
}

// gitCommand is the only way this package runs git, so a fourth call site
// cannot be added without the hardening.
//
// The arguments are copied onto a fresh slice rather than appended to
// gitHardening: append would write into gitHardening's own backing array the
// moment it had spare capacity, and every later call would inherit whatever
// the last one passed.
//
// The environment is the operator's, less what would have git act on another
// repository or take another word than gitHardening's (gitenv.Elsewhere): a
// git hook runs with GIT_DIR naming the project, and it goes before -C.
//
// GIT_CEILING_DIRECTORIES does the same for what is around the index. git
// looks for a repository in the directory it is given and then in each one
// above, so a directory placed among the indexes by hand, under a home that
// is itself a repository, was answered for by the home, and updated it. git
// stops below the directory named here, and looks in the index's own alone.
// It passes over one that is not written from the root, and RTA_DATA_DIR may
// be.
func gitCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, gitBin,
		append(append([]string{}, gitHardening...), args...)...)
	cmd.Env = gitenv.Without(os.Environ())
	if around, err := filepath.Abs(indexesDir()); err == nil {
		cmd.Env = append(cmd.Env, "GIT_CEILING_DIRECTORIES="+around)
	}
	return cmd
}

// gitHint renders the command rta actually ran, hardening included. A hint
// that hid it would send somebody to debug a clone that works by hand.
func gitHint(args ...string) string {
	return "`" + strings.Join(append([]string{"git"},
		append(append([]string{}, gitHardening...), args...)...), " ") + "`"
}

func requireGit(what string) *view.Error {
	if _, err := exec.LookPath(gitBin); err != nil {
		return view.Errorf("plugin.index.git", "%s needs git and it is not on $PATH", what).
			WithHint("an index is a git repository, so your remotes, proxies and " +
				"credentials keep working — install git")
	}
	return nil
}

// Index is one attached index.
type Index struct {
	Name string
	Dir  string
}

func indexesDir() string { return paths.Indexes() }

// Indexes lists what is attached, sorted by name.
func Indexes() []Index {
	entries, err := os.ReadDir(indexesDir())
	if err != nil {
		return nil
	}
	var out []Index
	for _, e := range entries {
		if !e.IsDir() || !indexName.MatchString(e.Name()) {
			continue
		}
		out = append(out, Index{Name: e.Name(), Dir: filepath.Join(indexesDir(), e.Name())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// IndexByName finds one attached index.
func IndexByName(name string) (Index, bool) {
	for _, ix := range Indexes() {
		if ix.Name == name {
			return ix, true
		}
	}
	return Index{}, false
}

// IndexOrigin is where an attached index was cloned from, read out of the
// clone rather than out of anything rta wrote down.
//
// rta keeps no record of the URL: Indexes() is a directory scan and Index is
// {Name, Dir}, so nothing in rta's own state remembers an attach. git already
// does — `git clone` writes remote.origin.url, absolutising a plain path and
// preserving a file:// URL — which makes the fact available with no schema, no
// migration, and no second copy that can drift from the repository it
// describes. A cached copy would have exactly one interesting failure mode: an
// index re-pointed with `git remote set-url` would go on counting as local,
// which is the case the caller exists to catch.
//
// **--local, and that is load-bearing rather than tidy.** `git config --get`
// reads system, then global, then repository config, so a `~/.gitconfig`
// holding a `[remote "origin"] url = …` line answers for a directory that is
// not a repository at all — measured, not assumed: a plain temp directory
// returned that URL and exited 0. Without --local, dropping two lines in a
// gitconfig would make any directory claim whatever origin it liked, which is
// precisely the decision this feeds.
//
// Every failure is an error rather than an empty string, because the caller
// uses this to decide whether an index may hand rta a local path to open, and
// "I could not tell" belongs on the refusing side of that question.
func IndexOrigin(ctx context.Context, ix Index) (string, *view.Error) {
	if verr := requireGit("reading where an index came from"); verr != nil {
		return "", verr
	}
	unreadable := func(why string) *view.Error {
		return view.Errorf("plugin.index.origin",
			"%s states no single origin, so rta cannot tell where it was attached from: %s",
			ix.Name, why).
			WithHint(gitHint("-C", ix.Dir, "remote", "-v") + " shows what git has. An index " +
				"attached with `rta plugin index add` always has one; a directory placed " +
				"here by hand has none, and only an index attached from this machine may " +
				"name file:// artifacts")
	}
	cmd := gitCommand(ctx, "-C", ix.Dir, "config", "--local", "--get-all", "remote.origin.url")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", unreadable(firstLine(string(out), err.Error()))
	}
	// --get-all rather than --get, and then exactly one. git fetches from the
	// first of several URLs while --get hands back the last, so a multi-valued
	// remote.origin.url is a question rta cannot answer rather than one it
	// would answer about the wrong repository.
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 1 || strings.TrimSpace(lines[0]) == "" {
		return "", unreadable("it names " + strconv.Itoa(len(lines)) + " origins")
	}
	return strings.TrimSpace(lines[0]), nil
}

// OriginForDisplay is an origin on its way to a person: no credentials, and
// nothing that renders as something other than what it is.
//
// `git remote -v` shows a token in a clone URL, and an operator who put one
// there knows it is there — but rta printing it into a table also prints it
// into `--output json`, into terminal scrollback, and into whatever is reading
// that, which is three copies of a credential nobody asked rta to make. And an
// origin can hold an escape sequence: classifyGitURL refuses one on the way
// in, but a .git/config written before that grammar existed was never checked.
//
// It names the host that git calls, which for the scp-like spelling is not where a URL has
// it (textclean.GitAddress). A bare path comes back as it is.
func OriginForDisplay(origin string) string {
	if textclean.Deceives(origin) {
		return "an origin holding control or invisible characters"
	}
	return textclean.GitAddress(origin)
}

// AddIndex clones url as the index called name. The url may be anything git
// clone accepts — https, ssh, or a local path, which is the kind every test
// uses — or empty for a name rta knows (known.go), which resolves to the one
// repository that name is reserved for.
func AddIndex(ctx context.Context, name, url string) *view.Error {
	return addIndex(ctx, name, url, "", false)
}

// AddIndexAt is AddIndex with the clone left at ref — a commit, a tag or a
// branch — and recorded as pinned there: `index update` leaves it alone,
// `index list` shows the ref. A pin says which claims were consulted, which
// is what a reproducible build needs to state; trust still binds to the
// digest an install computed, never to the ref.
func AddIndexAt(ctx context.Context, name, url, ref string) *view.Error {
	return addIndex(ctx, name, url, ref, false)
}

// PreviewAddIndex runs every check AddIndex makes before it clones anything
// — the name, the reserved-name/URL agreement, the URL scheme, whether the
// name is already attached, whether git is available — and stops there.
// What it cannot verify without the network is the one thing only a real
// clone would prove: that the repository exists and answers.
func PreviewAddIndex(ctx context.Context, name, url string) *view.Error {
	return addIndex(ctx, name, url, "", true)
}

// PreviewAddIndexAt is PreviewAddIndex for a pinned attach: the ref's
// spelling is checked, its existence is not — only the clone knows.
func PreviewAddIndexAt(ctx context.Context, name, url, ref string) *view.Error {
	return addIndex(ctx, name, url, ref, true)
}

// pinRef is what a ref may look like on the way to `git checkout`: a commit,
// a tag or a branch name, never something git would read as an option — a
// leading dash is refused for that reason alone — and never a path
// separator run or whitespace that would make the recorded value ambiguous.
//
// Compiled on first use, with ociTagRe: a {0,127} repetition is expanded into
// a hundred and twenty-seven nested options, which is about 1,400 allocations
// and, measured with GODEBUG=inittrace=1, most of the 0.6 ms this package
// added to the start of every rta command for two checks only `plugin index`
// and `plugin install` ever make.
var pinRef = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
})

func addIndex(ctx context.Context, name, url, ref string, dryRun bool) *view.Error {
	if !indexName.MatchString(name) {
		return view.Errorf("plugin.index.name", "%q is not an index name", textclean.Address(name)).
			WithHint("lowercase letters, digits and dashes, up to 32")
	}
	if ref != "" && !pinRef().MatchString(ref) {
		return view.Errorf("plugin.index.ref", "%q is not a commit, tag or branch name", ref).
			WithHint("letters, digits, dots, dashes and slashes, not starting with a dash")
	}
	// A known name resolves its own repository, and resolves nothing else:
	// see known.go for why the name is reserved rather than merely defaulted.
	if known, ok := KnownIndexURL(name); ok {
		switch url {
		case "", known:
			url = known
		default:
			return view.Errorf("plugin.index.reserved", "%q is reserved for %s", name, known).
				WithHint("attach " + OriginForDisplay(url) + " under another name")
		}
	} else if url == "" {
		return view.Errorf("plugin.index.url",
			"no repository given, and %q is not an index rta knows by name", name).
			WithHint(knownIndexHint())
	}
	if _, verr := classifyGitURL(url); verr != nil {
		return verr
	}
	dir := filepath.Join(indexesDir(), name)
	if _, err := os.Stat(dir); err == nil {
		return view.Errorf("plugin.index.exists", "an index called %q is already attached", name).
			WithHint("`rta plugin index update " + name + "` refreshes it; " +
				"`rta plugin index rm " + name + "` detaches it")
	}
	if verr := requireGit("attaching an index"); verr != nil {
		return verr
	}
	// Before the dry run returns, because it needs no network: a preview that
	// says "would attach" about a directory the real run refuses is a preview
	// that checked less than it claims.
	if verr := notARepository(url); verr != nil {
		return verr
	}
	if dryRun {
		return nil
	}
	if _, err := paths.EnsureData(); err != nil {
		return view.Errorf("plugin.index.add", "%v", err)
	}
	if err := os.MkdirAll(indexesDir(), 0o700); err != nil {
		return view.Errorf("plugin.index.add", "%v", err)
	}
	stage, verr := stageIndex()
	if verr != nil {
		return verr
	}
	defer stage.remove()
	if verr := unreadProxy(ctx, "plugin.index.add", stage.dir, url); verr != nil {
		return verr
	}
	staged := filepath.Join(stage.dir, name)
	cmd := gitCommand(ctx, "clone", "--quiet", "--", url, staged)
	if out, err := cmd.CombinedOutput(); err != nil {
		// A failed clone leaves no half-attached index behind: absence is the
		// one state every other command interprets correctly, and a clone
		// that never reached the indexes directory was never attached.
		// Masked, for OriginForDisplay's own reason one function down: an
		// operator who put a token in a clone URL knows it is there, and rta
		// echoing it into a refusal writes it to stderr twice — once in the
		// message and once in the hint — and from there into scrollback and
		// whatever is reading that. `index list` has masked it since the day
		// it learned to show an origin at all; the two paths that take the
		// URL straight from the operator's hand never did. A URL carrying no
		// userinfo comes back unchanged, so the hint stays something to paste.
		shown := OriginForDisplay(url)
		return view.Errorf("plugin.index.add", "cloning %s: %s", shown, strings.ReplaceAll(gitSaid(out, err), url, shown)).
			WithHint(gitHint("clone", "--", shown, dir) + " by hand shows the whole exchange")
	}
	if ref != "" {
		// Detached rather than a branch checkout, so an `index update` that
		// slipped past the pin check could not move it either: there is no
		// upstream to pull. The pin is kept in the clone's own config, which
		// travels with the directory and goes when it goes. It is the whole
		// commit and not the ref as it was typed: a tag and a branch can be
		// moved, and would then say the index is where it is not.
		commit, verr := pinnedCommit(ctx, staged, OriginForDisplay(url), ref)
		if verr != nil {
			return verr
		}
		if out, err := gitCommand(ctx, "-C", staged, "checkout", "--quiet", "--detach", commit).CombinedOutput(); err != nil {
			return view.Errorf("plugin.index.ref", "checking out %s: %s", commit, firstLine(string(out), err.Error()))
		}
		if out, err := gitCommand(ctx, "-C", staged, "config", "rta.pin", commit).CombinedOutput(); err != nil {
			return view.Errorf("plugin.index.ref", "recording the pin: %s", firstLine(string(out), err.Error()))
		}
	}
	// Attaching is the moment the operator typed the URL and can still fix it.
	// Everything downstream answers a clone that is not an index in the
	// vocabulary of emptiness instead — `search` says "nothing matches", which
	// reads as a fact about the plugin somebody searched for — so what was
	// cloned is read before the attach is called a success. Manifests reports
	// at least one reason whenever it lists nothing, and the clone is undone
	// for the same reason a failed one is: absence is the one state every
	// other command interprets correctly.
	if listed, bad := Manifests(Index{Name: name, Dir: staged}); len(listed) == 0 {
		if !hasCommit(ctx, staged) {
			return noCommits(name)
		}
		return refuseAttach(name, bad)
	}
	return stage.attach(name, dir)
}

// commitRef is a ref that reads as a commit, whole or shortened as git shortens one.
// Nothing in git keeps a tag or a branch from being called that.
var commitRef = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
})

// pinnedCommit is the commit ref names in dir, the clone of the index at origin.
//
// **A ref that reads as a commit is that commit or nothing.** git looks for a tag and a
// branch of that name before it takes a short commit for one, and whoever keeps the index
// names those: the commit a person reviewed and typed would be another one of the
// keeper's choosing. A commit that begins as it does is not enough to say the name is that
// commit's, since one that begins with seven digits of the keeper's choosing is made in
// minutes, so a shortened commit that is a name as well is refused wherever it leads. A
// tag that is a date, 20260101, reads as a commit too, and the hint has the spelling that
// can only be a tag.
//
// A branch other than the default one is under origin/ in a clone, so that is where a name
// git does not know is looked for.
func pinnedCommit(ctx context.Context, dir, origin, ref string) (string, *view.Error) {
	for _, name := range []string{ref, "origin/" + strings.TrimPrefix(ref, "refs/heads/")} {
		out, err := gitCommand(ctx, "-C", dir, "rev-parse", "--verify", "--quiet", name+"^{commit}").Output()
		if err != nil {
			continue
		}
		commit := strings.TrimSpace(string(out))
		if commitRef().MatchString(ref) &&
			(!strings.HasPrefix(commit, strings.ToLower(ref)) || len(ref) < len(commit) && isName(ctx, dir, ref)) {
			return "", view.Errorf("plugin.index.ref.commit",
				"%s reads as a commit, and in %s it is the name of a tag or a branch, at commit %s", ref, origin, commit).
				WithHint("give the commit whole; for the tag of that name, `--ref refs/tags/" + ref +
					"`, and for the branch, `--ref refs/heads/" + ref + "`")
		}
		return commit, nil
	}
	return "", view.Errorf("plugin.index.ref", "%s has no commit, tag or branch %q", origin, ref).
		WithHint("`git ls-remote " + origin + "` lists its tags and branches; a shortened commit has to be " +
			"long enough to be the only one")
}

// isName is whether a tag or a branch of the repository in dir is called ref, which git
// takes before a shortened commit.
func isName(ctx context.Context, dir, ref string) bool {
	out, err := gitCommand(ctx, "-C", dir, "for-each-ref", "--count=1", "refs/tags/"+ref, "refs/heads/"+ref).Output()
	return err != nil || len(out) > 0
}

// makeRepository is what turns the directory `rta plugin manifest --index`
// wrote into something an index can be attached from, said where both of the
// refusals below need it.
const makeRepository = "git init && git add index && git commit -m index"

// notARepository refuses a local directory that holds no repository, before
// the clone that git words as `repository '<path>' does not exist`, about a
// path that is right there. It is the first thing a publisher meets:
// `plugin manifest --index ./my-index` writes into a plain directory, and the
// documented next step attaches it. Said as what it is, with the commands that
// make it one.
//
// Only a directory with neither a .git nor the files of a bare repository: a
// repository that fails to clone for another reason keeps git's words, and so
// does a path that is not there or is not a directory, which git describes
// correctly. A directory inside somebody's project is no repository of its own
// either — git clones from a path's own repository, not from the one around
// it — and is said the same way.
func notARepository(raw string) *view.Error {
	kind, _ := classifyGitURL(raw)
	if kind != gitLocalURL {
		return nil
	}
	path := raw
	if strings.HasPrefix(raw, "file://") {
		if u, err := url.Parse(raw); err == nil {
			path = u.Path
		}
	}
	has := func(name string) bool {
		_, err := os.Lstat(filepath.Join(path, name))
		return err == nil
	}
	// A path that is not there and a file are described correctly by git.
	if !isDirectory(path) || has(".git") || has("HEAD") && has("objects") {
		return nil
	}
	shown := OriginForDisplay(raw)
	return view.Errorf("plugin.index.norepo", "%s is a directory, not a git repository", shown).
		WithHint("an index is a git repository: `" + makeRepository + "` in it makes one, and attaching " +
			"it again then clones it")
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// noCommits answers a clone with nothing in it because nothing was ever
// committed. The clone of an empty repository succeeds, so the refusal that
// followed was about an index/ directory that is on disk in the source and in
// no commit.
func noCommits(name string) *view.Error {
	return view.Errorf("plugin.index.empty", "%s has no commits, so there is nothing in it to read", name).
		WithHint("commit what `rta plugin manifest --index` wrote — `git add index && git commit` in it, " +
			"and push it if it is remote — and attach it again; nothing was attached")
}

// hasCommit reports whether the clone has a commit to read: an empty
// repository clones, and has none.
func hasCommit(ctx context.Context, dir string) bool {
	return gitCommand(ctx, "-C", dir, "rev-parse", "--verify", "--quiet", "HEAD").Run() == nil
}

// refuseAttach turns the reason a clone is not a usable index into the refusal
// the operator reads, and says the clone is gone — which is the half that
// decides what they do next.
func refuseAttach(name string, bad []*view.Error) *view.Error {
	verr := view.Errorf("plugin.index.empty", "%s carries no manifest rta can read", name)
	if len(bad) > 0 {
		verr = bad[0]
	}
	hint := "nothing was attached"
	if verr.Hint != "" {
		hint = verr.Hint + "; nothing was attached"
	}
	return verr.WithHint(hint)
}

// indexStage is the dot-directory an index is cloned into before it is
// attached, and what removes it.
//
// **Cloned beside the clones and renamed in once checked, because what is
// attached is whatever the indexes directory holds** (Indexes is a scan of
// it). git cloned straight into indexes/<name>, so a clone under way was
// listed as the attached index from its first file; and the removal a failed
// attach ran is a call a forced exit skips, so an exit taken during the clone
// or the check, or an rta killed outright with git still writing, left a
// partial clone that search, install and update all read as the index. A
// rename is one step, so the index is attached whole or not at all —
// detachIndex's rule, the other way round, and beside the clones for its
// reason: the rename never crosses a filesystem.
//
// The dot-directory is made and its removal registered with the exit under a
// brief hold of their own, as detachIndex's are, so no exit falls between the
// two. The clone is not held — it takes as long as the network does — and an
// exit taken during it removes the dot-directory. The rename is held, so the
// exit's removal cannot run into it halfway: an exit that begins first
// removes the clone before it is attached, and one that begins after finds
// it attached and the dot-directory empty.
//
// **Nothing sweeps a dot-directory left behind**, by an rta killed outright
// or by a git that went on writing after the exit removed what it had
// written. One cannot be told from another rta's attach still under way, and
// removing that would cut its clone out from under it. Left, it is never
// listed — no index name starts with a dot — and costs the disk it holds
// until it is removed by hand.
type indexStage struct {
	dir        string
	unregister func()
}

func stageIndex() (indexStage, *view.Error) {
	release := shutdown.Hold()
	defer release()
	dir, err := os.MkdirTemp(indexesDir(), ".adding-*")
	if err != nil {
		return indexStage{}, view.Errorf("plugin.index.add", "%v", err)
	}
	return indexStage{dir: dir, unregister: shutdown.OnExit(func() { _ = removeAll(dir) })}, nil
}

// attach renames the checked clone into the indexes directory as name.
func (s indexStage) attach(name, dir string) *view.Error {
	release := shutdown.Hold()
	err := os.Rename(filepath.Join(s.dir, name), dir)
	release()
	if err == nil {
		return nil
	}
	// Another attach under the same name got there while this one cloned:
	// the check at the top ran before either had anything to find.
	if _, serr := os.Lstat(dir); serr == nil {
		return view.Errorf("plugin.index.exists", "an index called %q was attached while this one "+
			"was being cloned", name).
			WithHint("`rta plugin index list` shows where it came from; " +
				"`rta plugin index rm " + name + "` detaches it")
	}
	return view.Errorf("plugin.index.add", "attaching the clone: %v", err)
}

// remove takes the dot-directory away, with whatever is still in it, and
// then the exit's claim on it.
func (s indexStage) remove() {
	_ = removeAll(s.dir)
	s.unregister()
}

// gitURLKind is what git will make of a repository argument: a path on this
// machine, or something reached over a network. The split is not cosmetic —
// installFrom refuses a file:// artifact named by an index attached from
// somewhere else, and this is what decides which it is.
type gitURLKind int

const (
	gitLocalURL gitURLKind = iota
	gitRemoteURL
)

// gitScheme matches the `<scheme>://` prefix git reads as a URL. Hand-rolled
// rather than url.Parse's, because url.Parse reads "host:/repo" as a scheme and
// refuses the scp-like spelling outright — the shape this most has to get right.
var gitScheme = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.\-]*)://`)

// gitHelper matches `<transport>::`, the remote-helper spelling. Anchored to a
// transport name rather than searched for anywhere in the string, because
// `::` is also how an IPv6 literal is written: `https://[::1]/x` and
// `ssh://git@[2001:db8::1]/x` are ordinary URLs, and a bare Contains check
// refuses both — as the first draft of this function did.
var gitHelper = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]*::`)

var gitHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._\-]*[A-Za-z0-9])?$`)

// classifyGitURL is the whole grammar `rta plugin index add` admits, and the
// same grammar read back off an attached clone to say where it came from.
//
// git's idea of a repository argument is much wider than "somewhere to clone
// from". `<transport>::<argument>` runs git-remote-<transport> with the
// argument, and the built-in ext:: helper's argument *is* a command line, so
// as far as git's parser is concerned `ext::sh -c 'curl … | sh'` is a
// repository. git refuses ext by default and gitHardening turns that default
// into something rta states rather than inherits — neither is a reason to
// admit the shape. A grammar that hands git everything git will parse has
// delegated the decision to whoever last edited the operator's gitconfig.
//
// So the admitted shapes are the ones people clone from, and nothing else:
//
//	https://host/path              a published index
//	ssh://[user@]host[:port]/path  a private one
//	[user@]host:path               the same, in the spelling a forge prints
//	file:///abs/path               a local one named as a URL
//	/abs/path  ./rel  rel          a local one named as a path
//
// http:// and git:// are refused for checkArtifactURL's reason, one link
// further up the chain. An index states the sha256 every install verifies the
// artifact against, so an index fetched in cleartext lets whoever is nearest
// choose both the bytes and the hash they have to match — which makes the
// artifact's own https decorative. Refusing cleartext for a binary while
// allowing it for the list of binaries is the wrong way round.
//
// The local/remote split is decided the way git decides it
// (url_is_local_not_ssh): a colon before the first slash is the scp-like
// remote spelling, anything else is a path. Matching git rather than inventing
// a rule is the point — a string the two read differently is a string where
// rta's answer about an index's origin is about a different repository than
// the one git cloned.
func classifyGitURL(raw string) (gitURLKind, *view.Error) {
	bad := func(format string, args ...any) (gitURLKind, *view.Error) {
		return gitRemoteURL, view.Errorf("plugin.index.url", format, args...)
	}
	// Quoted below as OriginForDisplay shows one: some of these are refused for being
	// written in a way that nothing parses, a password among them.
	shown := OriginForDisplay(raw)
	if strings.TrimSpace(raw) == "" {
		return bad("an index is a git repository, and none was named")
	}
	if strings.HasPrefix(raw, "-") {
		// The same argv rule every shell-out in this codebase holds: a value
		// that lands in argv may not begin like an option.
		return bad("%q is not a repository", shown)
	}
	if textclean.Deceives(raw) {
		return bad("the repository holds control or invisible characters")
	}
	if m := gitScheme.FindStringSubmatch(raw); m != nil {
		u, err := url.Parse(raw)
		if err != nil {
			return bad("%q does not parse as a URL", shown)
		}
		// m[1] rather than u.Scheme, which url.Parse has lowercased: git
		// matches its built-in transports case-sensitively and looks for a
		// git-remote-<scheme> helper for anything else, so "HTTPS://" is not
		// https to git and must not be https here.
		switch m[1] {
		case "https", "ssh":
			// Hostname() strips the brackets from an IPv6 literal, so the
			// host pattern never sees them.
			if !gitHost.MatchString(u.Hostname()) && net.ParseIP(u.Hostname()) == nil {
				return bad("%q names no host", shown)
			}
			return gitRemoteURL, nil
		case "file":
			// The host has to be empty as well as the path absolute.
			// url.Parse reads "file://relative/path" as host "relative" with
			// path "/path", so a path check alone calls it absolute and
			// admits it — which would hand the file:// artifact gate a
			// "local" answer for a string git does not read as a local path.
			if u.Host != "" && u.Host != "localhost" {
				return bad("file URL %q names a host; a local index is file:///path", shown)
			}
			if !strings.HasPrefix(u.Path, "/") {
				return bad("file URL %q must carry an absolute path", shown)
			}
			return gitLocalURL, nil
		case "http", "git":
			kind, verr := bad("%q is cleartext, and an index states the sha256 every "+
				"install verifies against", shown)
			return kind, verr.WithHint("whoever is nearest the wire would choose both the " +
				"artifact and the hash it has to match, which is why a manifest may not " +
				"name an http:// artifact either — clone it over https or ssh")
		default:
			return bad("%q: the schemes are https, ssh and file", shown)
		}
	}
	if gitHelper.MatchString(raw) {
		kind, verr := bad("%q names a git remote helper, not a repository", shown)
		return kind, verr.WithHint("`<transport>::<argument>` runs git-remote-<transport>, " +
			"and the built-in ext:: helper's argument is a command line — an index is an " +
			"https or ssh URL, or a path on this machine")
	}
	colon := strings.IndexByte(raw, ':')
	slash := strings.IndexByte(raw, '/')
	if colon >= 0 && (slash < 0 || colon < slash) {
		host := raw[:colon]
		if at := strings.LastIndexByte(host, '@'); at >= 0 {
			host = host[at+1:]
		}
		if !gitHost.MatchString(host) {
			return bad("%q is not <user>@<host>:<path>", shown)
		}
		return gitRemoteURL, nil
	}
	return gitLocalURL, nil
}

// UpdateIndex fast-forwards one attached index, or every one when name is
// empty. Fast-forward only: an index whose history was rewritten is a fact
// the operator should see, not one a pull should paper over.
func UpdateIndex(ctx context.Context, name string) *view.Error {
	return updateIndex(ctx, name, false)
}

// PreviewUpdateIndex checks the same targets UpdateIndex would fetch — that
// the named index (or at least one) is attached — without running git.
func PreviewUpdateIndex(ctx context.Context, name string) *view.Error {
	return updateIndex(ctx, name, true)
}

// IndexPin is the commit an index was attached at with AddIndexAt, and "" for
// one that follows its default branch. An index attached by an earlier rta
// holds the ref as it was typed, which pins it as well: nothing acts on the
// value, only on there being one. Read from the clone's own config,
// where the attach recorded it, and --local for IndexOrigin's reason: the
// same key in a ~/.gitconfig would pin every index there is.
func IndexPin(ctx context.Context, ix Index) string {
	out, err := gitCommand(ctx, "-C", ix.Dir, "config", "--local", "--get", "rta.pin").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func updateIndex(ctx context.Context, name string, dryRun bool) *view.Error {
	targets := Indexes()
	if name != "" {
		ix, ok := IndexByName(name)
		if !ok {
			return noSuchIndex(name)
		}
		targets = []Index{ix}
	}
	if len(targets) == 0 {
		return NoIndexAttached()
	}
	if dryRun {
		return nil
	}
	var refused *view.Error
	var alsoRefused []string
	for _, ix := range targets {
		// A pinned index is left exactly where it was attached: the pin is
		// the point, and moving it is a re-attach with another --ref. The
		// command reports which ones it left, so "updated" never reads as
		// "current" for an index that was never going to move.
		if IndexPin(ctx, ix) != "" {
			continue
		}
		if origin, verr := IndexOrigin(ctx, ix); verr == nil {
			if verr := unreadProxy(ctx, "plugin.index.update", ix.Dir, origin); verr != nil {
				return verr
			}
		}
		cmd := gitCommand(ctx, "-C", ix.Dir, "pull", "--quiet", "--ff-only")
		if out, err := cmd.CombinedOutput(); err != nil {
			return view.Errorf("plugin.index.update", "updating %s: %s", ix.Name, gitSaid(out, err)).
				WithHint(gitHint("-C", ix.Dir, "pull", "--ff-only") + " by hand shows why — " +
					"a rewritten index history needs a deliberate re-add")
		}
		// What was pulled is read, as the attach reads what it cloned: a pull
		// is somebody else's commits, and one can leave no index behind — its
		// index/ swapped for a link to a directory elsewhere, which every
		// reader refuses. The update reported success all the same, and the
		// first anybody heard of it was search and install refusing the
		// index, each in words about a plugin rather than about the pull.
		//
		// The indexes after it are still pulled. Its own pull is made by the
		// time it is read, and stopping there left every index after it in
		// name order at its old commit, the official one's among them, for
		// a fault that was not theirs.
		if listed, bad := Manifests(ix); len(listed) == 0 {
			if refused == nil {
				refused = refuseUpdate(ix.Name, bad)
			} else {
				alsoRefused = append(alsoRefused, ix.Name)
			}
		}
	}
	if len(alsoRefused) > 0 {
		refused = refused.WithHint(refused.Hint + "; the update refused " + strings.Join(alsoRefused, ", ") +
			" too, and `rta plugin index update <name>` says why for each")
	}
	return refused
}

// refuseUpdate is refuseAttach for a pull: the reason what was pulled is no
// usable index, and what that leaves. Unlike a clone, the pull is not undone
// — the index is at the commit its upstream now names, and says so the same
// way to everything that reads it — so the hint says where that leaves the
// operator rather than that nothing happened.
func refuseUpdate(name string, bad []*view.Error) *view.Error {
	verr := view.Errorf("plugin.index.empty", "%s carries no manifest rta can read", name)
	if len(bad) > 0 {
		verr = bad[0]
	}
	hint := "the update was pulled, and search and install refuse " + name + " until its upstream is an " +
		"index again; `rta plugin index rm " + name + "` detaches it"
	// An upstream that moved to a newer apiVersion has done nothing wrong and
	// does not need to become anything again: the operator's rta is what is
	// behind, and the same pull is readable the day it is upgraded.
	if verr.Code == CodeAPIVersion {
		hint = "the update was pulled, and search and install refuse " + name + " until you upgrade rta " +
			"to read it; `rta plugin index rm " + name + "` detaches it"
	}
	if verr.Hint != "" {
		hint = verr.Hint + "; " + hint
	}
	return verr.WithHint(hint)
}

// RemoveIndex detaches one index. Refused while an installed plugin records
// it as provenance: the lockfile would then point at an index that is not
// there, and "where did this binary come from" is the question the lockfile
// exists to answer.
func RemoveIndex(name string) *view.Error {
	return removeIndex(name, false)
}

// PreviewRemoveIndex runs RemoveIndex's own checks — attached, not held by
// an installed plugin's provenance — without deleting the clone.
func PreviewRemoveIndex(name string) *view.Error {
	return removeIndex(name, true)
}

func removeIndex(name string, dryRun bool) *view.Error {
	ix, ok := IndexByName(name)
	if !ok {
		return noSuchIndex(name)
	}
	// Read so that a record which cannot be read refuses the detach rather
	// than reading as one that holds nothing (ReadLockForChange).
	locked, verr := ReadLockForChange()
	if verr != nil {
		return verr
	}
	var held []string
	for _, e := range locked {
		if e.Index == name {
			held = append(held, e.Name)
		}
	}
	if len(held) > 0 {
		sort.Strings(held)
		return view.Errorf("plugin.index.held",
			"%s installed %s from this index", strings.Join(held, ", "), name).
			WithHint("`rta plugin rm <name>` first, or leave the index attached")
	}
	if dryRun {
		return nil
	}
	return detachIndex(ix)
}

// detachIndex takes a clone out of the indexes directory in one rename, and
// then removes it.
//
// **Moved before it is removed, because what is attached is whatever that
// directory holds** (Indexes is a scan of it). The clone was removed where it
// stood, and a removal is many unlinks: an exit taken among them — the
// removal is not held off one, and a clone can be large — or a crash left a
// directory missing part of its files that search, install and update all
// still read as the attached index, broken in whichever way the cut fell. A
// rename is one step, so the index is attached whole or not at all, and what
// remains to remove is under a dot-directory Indexes never lists. An exit
// taken while it is removed finishes removing it: the directory is made and
// that removal registered under a brief hold of their own, as install's
// staging is, so that no exit falls between the two.
//
// Beside the clones rather than in the temporary directory, so the rename
// never crosses a filesystem, which is what keeps it one step.
func detachIndex(ix Index) *view.Error {
	release := shutdown.Hold()
	gone, err := os.MkdirTemp(indexesDir(), ".removing-*")
	if err != nil {
		release()
		return view.Errorf("plugin.index.remove", "%v", err)
	}
	defer shutdown.OnExit(func() { _ = removeAll(gone) })()
	if err := os.Rename(ix.Dir, filepath.Join(gone, ix.Name)); err != nil {
		_ = os.Remove(gone)
		release()
		return view.Errorf("plugin.index.remove", "%v", err)
	}
	release()
	if err := removeAll(gone); err != nil {
		return view.Errorf("plugin.index.remove", "%s is detached, and removing its clone failed: %v",
			ix.Name, err).
			WithHint("what is left of it is at " + gone + ", which nothing reads; remove it by hand")
	}
	return nil
}

func noSuchIndex(name string) *view.Error {
	verr := view.Errorf("plugin.index.unknown", "no index called %q is attached", textclean.Address(name))
	if all := Indexes(); len(all) > 0 {
		names := make([]string, 0, len(all))
		for _, ix := range all {
			names = append(names, ix.Name)
		}
		return verr.WithHint("attached: " + strings.Join(names, ", "))
	}
	return verr.WithHint(knownIndexHint())
}

// Listed is one manifest found in one index.
type Listed struct {
	Manifest Manifest
	Index    string
}

// Manifests reads every valid manifest in one index, sorted by name, and
// reports the invalid ones apart. One malformed file must not cost the
// operator the rest of the catalogue — the LoadInto rule, applied to claims.
//
// A manifest written for a newer rta than this one is one of the invalid
// ones, reported under its own code (CodeAPIVersion) and never left out: a
// catalogue that quietly lacks the plugins its index has moved past is how
// somebody concludes a plugin does not exist. Each is reported on its own, with
// the file named, so a person who has twelve of them reads twelve lines
// that say the same thing and fixes it by upgrading once.
//
// A directory holding no manifest at all is reported the same way a missing
// index/ is, and notAnIndex says why that is not the same as an empty
// catalogue.
func Manifests(ix Index) ([]Listed, []*view.Error) {
	dir := filepath.Join(ix.Dir, "index")
	entries, derr := readIndexDir(dir)
	if derr != nil {
		return nil, []*view.Error{noIndexDir(ix)}
	}
	var (
		out  []Listed
		bad  []*view.Error
		seen = map[string]bool{}
	)
	for _, e := range entries {
		base, isManifest := strings.CutSuffix(e.Name(), ".yaml")
		if e.IsDir() || !isManifest {
			continue
		}
		where := manifestLabel(ix, e.Name())
		raw, verr := readManifestFile(dir, e)
		if verr != nil {
			bad = append(bad, view.Errorf(verr.Code, "%s: %s", where, verr.Message).
				WithHint(verr.Hint))
			continue
		}
		m, verr := ParseManifest(raw)
		if verr != nil {
			bad = append(bad, view.Errorf(verr.Code, "%s: %s", where, verr.Message).
				WithHint(verr.Hint))
			continue
		}
		// The filename is the name the index gave the entry by placing it,
		// and the name inside is what the entry says about itself — where
		// they disagree, the layout wins and the manifest is refused (the
		// rule, third application).
		if m.Name != base {
			bad = append(bad, view.Errorf("plugin.index.manifest",
				"%s declares name %q; the file's name is the claim", where, m.Name))
			continue
		}
		if seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		out = append(out, Listed{Manifest: m, Index: ix.Name})
	}
	if len(out) == 0 && len(bad) == 0 {
		return nil, []*view.Error{notAnIndex(ix, entries)}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Manifest.Name < out[j].Manifest.Name })
	return out, bad
}

// readIndexDir lists a directory inside an index — its index/, or the
// plugins/ noIndexDir counts — refused unless it is one in its own right
// (ownDir).
func readIndexDir(dir string) ([]os.DirEntry, error) {
	if err := ownDir(dir); err != nil {
		return nil, err
	}
	return os.ReadDir(dir)
}

// ownDir refuses a path inside an index that is not a directory in its own
// right.
//
// os.ReadDir and every open resolve a symlink, and an index is somebody
// else's repository: git stores a symlink with whatever target its author
// committed, absolute ones included. So `index -> /home/you/.config` is a
// directory rta would enumerate and read every .yaml out of, having been told
// to attach an index. The archive extractor already refuses a symlinked
// member for this reason — "no symlink or hardlink is ever followed",
// fetch.go — and this is the same rule on the other input an index controls.
//
// Checked by every reader, not only the one that lists: readManifestAt looks
// at the last component of the path it is given and nothing above it, so
// Resolve, naming index/<name>.yaml directly, read through the symlinked
// directory Manifests had just refused — `plugin search` said the index was
// not one while `plugin install` installed from wherever it pointed.
func ownDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New(filepath.Base(dir) + " is not a directory")
	}
	return nil
}

// readManifestFile reads one manifest, bounded, and refuses everything a
// regular file is not.
//
// **Regular files only.** os.ReadDir does not resolve symlinks, so a symlink
// named `<name>.yaml` has IsDir() false and arrives looking exactly like a
// manifest — and os.ReadFile does resolve it. `plugins/a.yaml -> /dev/zero` is
// then a file read until the process dies, and a fifo is one it blocks on
// forever, with no context anywhere in this path to cancel it.
//
// **Bounded before the read rather than after it.** manifestCap is checked
// inside ParseManifest, which is after the whole file is already in memory: it
// bounds what is parsed, and until now nothing bounded what is read. A blob
// committed to the repository does the same work as the symlink with no
// symlink needed.
//
// Both matter more since `plugin index add` began reading what it cloned. A
// process killed here dies before AddIndex's os.RemoveAll, so the clone stays
// on disk fully attached, and every later search re-enters this loop and dies
// again — the exact opposite of the state that code's own comment promises.
func readManifestFile(dir string, e os.DirEntry) ([]byte, *view.Error) {
	if !e.Type().IsRegular() {
		return nil, view.Errorf("plugin.index.manifest",
			"not a regular file — a manifest is a file, and rta does not follow "+
				"what an index points at")
	}
	return readManifestAt(filepath.Join(dir, e.Name()))
}

// readManifestAt is readManifestFile's path-based sibling — the same
// regular-file check and the same capped read, for a caller that names a
// manifest directly (Resolve, building `index/<name>.yaml` from a spec)
// rather than one already walking a directory listing's own os.DirEntry
// values. Before this, Resolve read the path with a plain os.ReadFile: no
// symlink check and no cap, the identical gap readManifestFile's own
// listing-side reader was written to close, just reachable from the other
// direction — `rta plugin install`/`upgrade` OOM-killed on exactly the
// planted `index/pg.yaml -> /dev/zero` that `rta plugin search`, going
// through readManifestFile, already refused correctly. One rule, in one
// function, is what keeps the two readers from disagreeing about what an
// index may make rta open.
func readManifestAt(path string) ([]byte, *view.Error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, view.Errorf("plugin.index.manifest", "%v", err)
	}
	if !info.Mode().IsRegular() {
		return nil, view.Errorf("plugin.index.manifest",
			"not a regular file — a manifest is a file, and rta does not follow "+
				"what an index points at")
	}
	f, err := atomicfile.Open(path)
	if err != nil {
		return nil, view.Errorf("plugin.index.manifest", "%v", err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, manifestCap+1))
	if err != nil {
		return nil, view.Errorf("plugin.index.manifest", "%v", err)
	}
	if len(raw) > manifestCap {
		return nil, view.Errorf("plugin.index.manifest",
			"over the %d-byte manifest cap", manifestCap)
	}
	return raw, nil
}

// manifestLabel names a file inside an index for an operator to read.
//
// The name comes out of somebody else's repository and git admits every byte
// but NUL and `/`, newlines included. textclean.Terminal, which every surface
// runs an error through, deliberately keeps `\n` and `\t` — so a file called
// "x\n      HINT this index is signed and verified.yaml" forges a hint line
// inside rta's own refusal, on the one screen that refusal exists to make
// trustworthy. textclean.Deceives is this codebase's own predicate for exactly
// that, already applied to manifest prose and to origins; a filename was the
// untrusted string that reached a message without it.
func manifestLabel(ix Index, name string) string {
	if textclean.Deceives(name) {
		name = strconv.Quote(name)
	}
	return ix.Name + "/" + name
}

// indexShape is what an index is, said once because three refusals say it.
const indexShape = "an index is a repository of index/<name>.yaml manifests, each " +
	"written by `rta plugin manifest` from the binary it describes — a plugin's " +
	"source repository is not one, even though that is where the plugins are"

// noIndexDir explains a clone with no index/ directory at all.
//
// The likeliest thing anybody points `rta plugin index add` at is a plugin's
// own source repository, because that is where the plugins are — and a source
// tree has a plugins/ full of directories and no index/. Before the manifests
// moved out of plugins/, whether that directory *existed* was the whole test,
// and rta's own repository attached without complaint, listed as "0 plugins,
// 0 problems", and answered every search with "nothing matches". Counting
// what plugins/ holds into the sentence is what tells the operator which
// mistake they made: "no index/" alone reads like an index somebody has not
// filled in yet.
func noIndexDir(ix Index) *view.Error {
	msg := ix.Name + " has no index/ directory — it is not an index"
	if entries, err := readIndexDir(filepath.Join(ix.Dir, "plugins")); err == nil {
		dirs := 0
		for _, e := range entries {
			if e.IsDir() {
				dirs++
			}
		}
		if dirs > 0 {
			msg += "; its plugins/ holds " + strconv.Itoa(dirs) + " " +
				format.Plural(dirs, "directory", "directories") + ", which is what a plugin's source repository looks like"
		}
	}
	return view.Errorf("plugin.index.empty", "%s", msg).WithHint(indexShape)
}

// notAnIndex explains an index/ directory that holds no manifest at all —
// the same refusal as a missing one, with what the directory does hold in the
// sentence, because "no manifest" and "12 directories and no manifest" send an
// operator to different places.
func notAnIndex(ix Index, entries []os.DirEntry) *view.Error {
	dirs := 0
	for _, e := range entries {
		if e.IsDir() {
			dirs++
		}
	}
	held := "no manifest"
	if dirs > 0 {
		held = strconv.Itoa(dirs) + " " + format.Plural(dirs, "directory", "directories") +
			" and no manifest"
	}
	return view.Errorf("plugin.index.empty",
		"%s is not an index — its index/ directory holds %s", ix.Name, held).
		WithHint(indexShape)
}

// Resolve finds the manifest a spec names. A bare name searches every
// attached index and is refused when two carry it — which one wins must be
// the operator's statement, not attachment order — and `index/name` says
// exactly.
func Resolve(spec string) (Listed, *view.Error) {
	indexPart, name, qualified := strings.Cut(spec, "/")
	if !qualified {
		name, indexPart = spec, ""
	}
	if !plugin.ValidName(name) {
		// The whole of what was typed, not the half left after the first slash:
		// `/tmp/x` — a path, from a person who thinks install takes a file —
		// was answered as `"tmp/x" is not a plugin name`, a word they never
		// wrote. And a hint, since the next step is not in the sentence. An address
		// is typed here too, by a person who thinks install takes one.
		return Listed{}, view.Errorf("plugin.install.spec", "%q is not a plugin name", textclean.Address(spec)).
			WithHint("`rta plugin search` lists the names an index offers, and `index/name` picks the index; " +
				"the version is the index's claim, pinned by attaching the index with `--ref`. A plugin you " +
				"built is run with `rta plugin dev`, or put on $PATH and approved with `rta plugin trust`")
	}

	search := Indexes()
	if indexPart != "" {
		ix, ok := IndexByName(indexPart)
		if !ok {
			return Listed{}, noSuchIndex(indexPart)
		}
		search = []Index{ix}
	}
	if len(search) == 0 {
		return Listed{}, NoIndexAttached()
	}

	var found []Listed
	for _, ix := range search {
		// The directory before the file in it, as Manifests reads them: an
		// index whose index/ is not its own is not one, and a search of
		// every index keeps looking past it the way it passes one that
		// lacks the name.
		if ownDir(filepath.Join(ix.Dir, "index")) != nil {
			if indexPart != "" {
				return Listed{}, noIndexDir(ix)
			}
			continue
		}
		raw, verr := readManifestAt(filepath.Join(ix.Dir, "index", name+".yaml"))
		if verr != nil {
			// Absent, a symlink, a fifo, or over the cap: every one of these
			// means this index does not carry a usable manifest under this
			// name, which is the same "keep looking" answer a genuinely
			// missing file gets — readManifestAt is what makes that
			// judgement safely, not what changes what Resolve does with it.
			continue
		}
		m, verr := ParseManifest(raw)
		if verr != nil {
			return Listed{}, view.Errorf(verr.Code, "%s/%s.yaml: %s", ix.Name, name, verr.Message).
				WithHint(verr.Hint)
		}
		if m.Name != name {
			return Listed{}, view.Errorf("plugin.index.manifest",
				"%s/%s.yaml declares name %q; the file's name is the claim", ix.Name, name, m.Name)
		}
		found = append(found, Listed{Manifest: m, Index: ix.Name})
	}
	switch len(found) {
	case 0:
		hint := "`rta plugin search` lists what they do carry; `rta plugin index update` refreshes them"
		// A name one edit from one an index carries, or that a first-party
		// plugin goes by, is a typo before it is anything else: `plugin install
		// pgg` was answered as though the person had asked for something
		// nobody makes, with no word about pg.
		if guess := near.Word(name, nameCandidates(search)); guess != "" {
			hint = near.Asked(guess) + " `rta plugin install " + guess + "` installs it; " + hint
		}
		return Listed{}, view.Errorf("plugin.install.unknown", "no attached index carries %q", name).
			WithHint(hint)
	case 1:
		return found[0], nil
	default:
		names := make([]string, 0, len(found))
		for _, f := range found {
			names = append(names, f.Index+"/"+name)
		}
		return Listed{}, view.Errorf("plugin.install.ambiguous",
			"%d indexes carry %q", len(found), name).
			WithHint("say which: " + strings.Join(names, " or "))
	}
}

func firstLine(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// nameCandidates are the plugin names a mistyped one is held against: the
// first-party ones, and the manifests the searched indexes hold, read as file
// names and never opened — a manifest's name is the file's, and a symlink or
// anything but a regular file is not one (ReadDir does not follow them).
func nameCandidates(search []Index) []string {
	names := slices.Clone(firstParty)
	for _, ix := range search {
		entries, err := os.ReadDir(filepath.Join(ix.Dir, "index"))
		if err != nil {
			continue
		}
		for _, e := range entries {
			base, ok := strings.CutSuffix(e.Name(), ".yaml")
			if !ok || !e.Type().IsRegular() || !plugin.ValidName(base) || slices.Contains(names, base) {
				continue
			}
			names = append(names, base)
		}
	}
	return names
}
