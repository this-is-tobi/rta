package fs

import (
	"context"
	"crypto/md5"  //nolint:gosec // a hash column for a listing, never a security decision
	"crypto/sha1" //nolint:gosec // same: fs.hash offers the algorithms people compare against, md5 and sha1 included
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/agenttime"
	"github.com/this-is-tobi/rta/builtin/internal/levels"
	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func runTree(ctx context.Context, req plugin.Request) (view.View, error) {
	path, err := resolvePath(req.String("path"))
	if err != nil {
		return nil, err
	}
	info, statErr := pathin.Stat(req, path)
	if statErr != nil {
		return nil, pathError("fs.tree", path, statErr)
	}
	if !info.IsDir() {
		return nil, view.Errorf("fs.tree.notadir", "%s is %s, not a directory", path, notADir(info.Mode())).
			WithHint("pass the directory holding it").WithInput("path")
	}
	// Walked through the directory held open rather than by path names
	// (pathin.Dir): a name a walk looked at and then read by name is one a
	// caller who can write in the tree swaps for a link out between the two,
	// and under a root the walk listed whatever the link led to.
	dir, openErr := pathin.OpenDir(req, path)
	if openErr != nil {
		return nil, pathError("fs.tree", path, openErr)
	}
	defer func() { _ = dir.Close() }()

	depth := req.Int("depth")
	if depth < 1 {
		depth = 1
	}
	budget := req.AnswerBudget()
	if budget > 0 && req.Bool("detail") {
		budget = max(budget-besideTheTree, 1)
	}
	// One for each number of levels tried, since the one tried last may not be the one
	// that is shown.
	walks := map[int]*treeBuilder{}
	tree, shown := levels.Fit(budget, depth, func(n int, room *levels.Room) view.Tree {
		b := &treeBuilder{
			maxDepth: n,
			limit:    req.Int("limit"),
			hidden:   req.Bool("all"),
			surface:  req.Surface(),
			target:   req.LinkTarget,
			room:     room,
		}
		if here, err := dir.Stat(); err == nil {
			b.device, _ = deviceOfInfo(here)
		}
		walks[n] = b
		return view.Tree{Roots: []view.Node{{
			Label:    textclean.Name(filepath.Base(path)) + "/",
			Detail:   path,
			Children: b.children(ctx, dir, ".", 1),
			Ref:      ".",
		}}}
	})
	// **A walk the deadline cut short is not a tree.** children returns nil
	// on cancellation with no marker of its own, and nothing looked again —
	// so a timeout partway through produced a normally-shaped, apparently
	// complete view of a directory nobody finished reading. fs.usage has
	// made this exact check since it was written.
	if err := ctx.Err(); err != nil {
		return nil, view.Errorf("fs.tree.cancelled", "walk of %s was interrupted", path)
	}
	if shown < depth {
		tree.Warnings = []view.Error{levels.Cut(shown, "name a directory below it as "+req.Surface().InputName("path")+" to see further down")}
	}
	if req.Bool("detail") {
		return treeDetail(ctx, req, path, tree, walks[shown]), nil
	}
	return tree, nil
}

type treeBuilder struct {
	maxDepth int
	limit    int
	hidden   bool
	device   uint64
	stats    treeStats
	// surface is the caller's, for the name a branch's "12 hidden" marker
	// gives the input that shows them.
	surface plugin.Surface
	// target is what a link's detail may say it holds (Request.LinkTarget).
	//
	// A link's text is a name, and over MCP it was shown whatever it named:
	// a link inside the root holding /outside/hop told an agent confined to
	// the root what lies outside it — the name the bridge withholds when
	// the same link is the path an agent gives (a neutral phrase instead,
	// which says the link leads out without saying where). The surface
	// answers by its own rule, so the two cannot drift: a target naming
	// only places under the roots, and every target at a terminal, is shown
	// as written.
	target func(dir, target string) string
	// room is what is left of the surface's budget for the answer, nil for one with no
	// end. A walk that has spent it stops, and what it found is not shown (levels.Fit).
	room *levels.Room
}

// besideTheTree is what a detail page is given of the budget for what stands beside the
// tree on it: the summary, what is not shown and the largest entries.
const besideTheTree = 4 << 10

// treeStats is what the walk learned on its way past. The compact tree says
// each of these in the branch it happened in — "3 more", "12 hidden (--all)"
// — which is the right place to read it while looking at that branch and the
// wrong place to answer "am I looking at the whole directory". A person who
// asks for the detail page is asking the second question.
type treeStats struct {
	dirs, files, links int
	hidden             int // skipped for being dotfiles
	truncated          int // cut by --limit
	notDescended       int // directories at --depth
	beyond             int // entries inside those
	unreadable         int
	otherFS            int
	withheld           int // rta's own state, under a root
}

func (b *treeBuilder) sameDevice(info os.FileInfo) bool {
	if b.device == 0 {
		return true
	}
	dev, ok := deviceOfInfo(info)
	if !ok {
		return true
	}
	return dev == b.device
}

// children lists one directory, whose path from the root of the tree is rel: what each
// entry is called beneath it (view.Node.Ref). A branch cut short by --depth or --limit says
// so in its own label: a tree that quietly stopped listing looks exactly like
// a directory that is empty, and that is a lie about the filesystem.
func (b *treeBuilder) children(ctx context.Context, dir *pathin.Dir, rel string, depth int) []view.Node {
	if ctx.Err() != nil || b.room.Spent() {
		return nil
	}
	items, err := dir.ReadDir()
	if err != nil {
		b.stats.unreadable++
		return []view.Node{{Label: view.CutLabel, Detail: "unreadable: " + reason(err)}}
	}

	kept := make([]os.DirEntry, 0, len(items))
	for _, item := range items {
		if !b.hidden && strings.HasPrefix(item.Name(), ".") {
			continue
		}
		kept = append(kept, item)
	}
	hiddenCount := len(items) - len(kept)
	b.stats.hidden += hiddenCount

	directoriesFirst(kept)

	shown := kept
	truncated := 0
	if b.limit > 0 && len(shown) > b.limit {
		truncated = len(shown) - b.limit
		shown = shown[:b.limit]
		b.stats.truncated += truncated
	}

	nodes := make([]view.Node, 0, len(shown)+2)
	for _, item := range shown {
		ref := filepath.Join(rel, item.Name())
		info, err := dir.Lstat(item.Name())
		if err != nil {
			b.stats.unreadable++
			nodes = append(nodes, view.Node{Label: textclean.Name(item.Name()), Detail: "unreadable", Ref: ref})
			continue
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			b.stats.links++
			target, err := dir.Readlink(item.Name())
			if err != nil {
				target = "?"
			} else if b.target != nil {
				target = b.target(dir.Path(), target)
			}
			nodes = append(nodes, view.Node{Label: textclean.Name(item.Name()), Detail: "→ " + textclean.Name(target), Ref: ref})
		case info.IsDir():
			b.stats.dirs++
			node := view.Node{Label: textclean.Name(item.Name()) + "/", Ref: ref}
			switch {
			case !b.sameDevice(info):
				b.stats.otherFS++
				node.Detail = "another filesystem"
			case depth >= b.maxDepth:
				// Not descending is not the same as being empty, and the
				// difference is the whole reason to say how many are down there.
				switch n, err := countEntries(dir, item.Name(), b.hidden); {
				case err != nil:
					node.Detail = b.unopened(err)
				case n > 0:
					b.stats.notDescended++
					b.stats.beyond += n
					node.Detail = format.CountOf(n, "entry")
				}
			default:
				sub, err := dir.OpenDir(item.Name())
				if err != nil {
					node.Detail = b.unopened(err)
					break
				}
				node.Children = b.children(ctx, sub, ref, depth+1)
				_ = sub.Close()
			}
			nodes = append(nodes, node)
		default:
			// Named, as the directory of rta's state is, and not sized: a
			// file of its configuration under the root is refused by name.
			if err := dir.Withheld(item.Name(), info); err != nil {
				nodes = append(nodes, view.Node{Label: textclean.Name(item.Name()), Detail: b.unopened(err), Ref: ref})
				continue
			}
			b.stats.files++
			nodes = append(nodes, view.Node{Label: textclean.Name(item.Name()), Detail: humanBytes(info.Size()), Ref: ref})
		}
	}
	if truncated > 0 {
		nodes = append(nodes, view.Node{Label: view.CutLabel, Detail: fmt.Sprintf("%d more", truncated)})
	}
	if hiddenCount > 0 {
		nodes = append(nodes, view.Node{Label: view.CutLabel, Detail: fmt.Sprintf("%d hidden (%s)", hiddenCount, b.surface.InputName("all"))})
	}
	b.room.Take(nodes)
	return nodes
}

// directoriesFirst sorts items with the directories first, then by name: the
// order a person reads a listing in, and the order every file browser has used
// for thirty years.
func directoriesFirst(items []os.DirEntry) {
	sort.SliceStable(items, func(i, j int) bool {
		di, dj := items[i].IsDir(), items[j].IsDir()
		if di != dj {
			return di
		}
		return items[i].Name() < items[j].Name()
	})
}

// countEntries says how many entries sit inside name, a directory in dir the
// walk stopped at, or why it could not find out.
//
// **"I could not count these" is not "there are none".** The error used to
// be a 0, and a directory at the --depth boundary this user cannot read got no
// detail at all — rendering as a bare `name/`, which is exactly how an empty
// directory renders. The whole reason the boundary reports a count is that
// not descending is not the same as being empty; answering 0 for an
// unreadable one handed back the confusion the count exists to remove.
func countEntries(dir *pathin.Dir, name string, includeHidden bool) (int, error) {
	sub, err := dir.OpenDir(name)
	if err != nil {
		return 0, err
	}
	defer func() { _ = sub.Close() }()
	items, err := sub.ReadDir()
	if err != nil {
		return 0, err
	}
	if includeHidden {
		return len(items), nil
	}
	n := 0
	for _, item := range items {
		if !strings.HasPrefix(item.Name(), ".") {
			n++
		}
	}
	return n, nil
}

// unopened is what a directory the walk could not open says in the tree,
// counted where the detail page gathers what was left out: rta's own state,
// which a walk under a root does not enter (pathin.WithheldError), or a
// directory this user cannot read — or one swapped for something else while
// the walk was looking.
func (b *treeBuilder) unopened(err error) string {
	var withheld *pathin.WithheldError
	if errors.As(err, &withheld) {
		b.stats.withheld++
		return "withheld: rta's own state"
	}
	b.stats.unreadable++
	return "unreadable: " + reason(err)
}

// reason is why a directory could not be read, said in the tree beside the
// name it is about, which is why the path an error carries is left off: a
// directory the walk could not open said "opendir" and its whole path again.
func reason(err error) string {
	if os.IsPermission(err) {
		return "permission denied"
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// hashers are the algorithms worth offering. sha1 and md5 are here because
// they are still what a great many projects publish, and refusing to check a
// checksum somebody actually has helps nobody — the output says what they are
// good for.
var hashers = map[string]func() hash.Hash{
	"sha256": sha256.New,
	"sha512": sha512.New,
	"sha1":   sha1.New,
	"md5":    md5.New,
}

// weakHashes are fine for detecting accidental corruption and useless against
// anybody who wants the file to match.
var weakHashes = map[string]bool{"sha1": true, "md5": true}

func runHash(ctx context.Context, req plugin.Request) (view.View, error) {
	path, pathErr := resolvePath(req.String("path"))
	if pathErr != nil {
		return nil, pathErr
	}
	algo := strings.ToLower(strings.TrimSpace(req.String("algo")))
	if algo == "" {
		algo = "sha256"
	}
	newHash, ok := hashers[algo]
	if !ok {
		names := make([]string, 0, len(hashers))
		for k := range hashers {
			names = append(names, k)
		}
		sort.Strings(names)
		return nil, view.Errorf("fs.hash.algo", "unknown algorithm %q", algo).
			WithHint("one of: " + strings.Join(names, ", ")).WithInput("algo")
	}
	// An expect with no checksum in it is refused rather than skipped. The
	// comparison is the point of the capability, and a skipped one leaves a
	// hash and no verdict, which reads as a check nobody failed: the ordinary
	// way to get here is "sha256:$SUM" with the variable unset, the moment a
	// script meant to stop on a mismatch.
	rawExpect := req.String("expect")
	expect := normalizeChecksum(rawExpect)
	if expect == "" && strings.TrimSpace(rawExpect) != "" {
		return nil, view.Errorf("fs.hash.expect", "%q holds no checksum to compare against", rawExpect).
			WithHint(req.Surface().InputName("expect") + " takes the checksum itself, bare or as shasum prints it").
			WithInput("expect")
	}
	if expect != "" {
		if verr := checkChecksumShape(req.Surface(), algo, expect, newHash().Size()); verr != nil {
			return nil, verr
		}
	}

	// Stat'ed first for the refusal a directory gets, which names the
	// capability that measures one. What is opened is judged again by
	// pathin, which opens only a regular file off the CLI: a named pipe
	// opened blocking held this call, and an OS thread, for good. Both
	// through pathin, which under a root opens from the root rather than
	// by the name a caller could have swapped for a link out since.
	info, err := pathin.Stat(req, path)
	if err != nil {
		return nil, pathError("fs.hash", path, err)
	}
	if info.IsDir() {
		return nil, view.Errorf("fs.hash.isdir", "%s is a directory", path).
			WithHint("hash a file; " + req.Surface().CapabilityName("fs.usage") + " measures a directory").WithInput("path")
	}

	f, _, err := pathin.Open(req, path)
	var notAFile *pathin.NotAFileError
	switch {
	case errors.As(err, &notAFile):
		return nil, view.Errorf("fs.hash.notafile", "%v", err).
			WithHint("name a regular file to hash").WithInput("path")
	case err != nil:
		return nil, pathError("fs.hash", path, err)
	}
	defer func() { _ = f.Close() }()

	ctx, stop := agenttime.Within(ctx, req, agentTime)
	defer stop()
	h := newHash()
	read, err := io.Copy(h, readerWithContext(ctx, f))
	if err != nil && agenttime.Over(ctx) {
		return nil, view.Errorf("fs.hash.timeout", "hashing %s takes longer than the %v one call spends on it: %s of %s read",
			path, agentTime, humanBytes(read), humanBytes(info.Size())).
			WithHint(plugin.AskOperator("fs hash") + " on it, which has no such limit").WithInput("path")
	}
	if err != nil {
		return nil, view.Errorf("fs.hash.read", "reading %s: %v", path, err)
	}
	sum := hex.EncodeToString(h.Sum(nil))

	pairs := []view.Pair{
		{Key: "file", Value: path},
		// What was read and not what the file says of itself, which is nothing for a
		// pipe, and another size for a file that somebody is writing.
		{Key: "size", Value: humanBytes(read)},
		{Key: algo, Value: sum},
	}
	if expect != "" && expect != sum {
		// An error, where it was a row reading NO beside exit 0. Comparing two
		// 64-character hex strings is the point of the capability, and a
		// verdict nothing can branch on is not one: `rta fs hash f --expect
		// $SUM && install f` ran the install on the file it had just found
		// was not the one described.
		return nil, view.Errorf("fs.hash.mismatch", "the %s of %s is %s, not the expected %s", algo, path, sum, expect).
			WithHint("the file is not the one described: download it again, and check where the checksum came from")
	}
	if expect != "" {
		pairs = append(pairs, view.Pair{Key: "match", Value: "yes — the file is the one described"})
	}
	if weakHashes[algo] {
		pairs = append(pairs, view.Pair{Key: "note", Value: algo +
			" detects accidental corruption; it does not detect a file somebody wanted to match"})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// checkChecksumShape refuses an expected checksum that no digest of algo can
// be: not hex, or not as long as one. It is compared with nothing, because
// the comparison it would lose is not the one that was asked for.
//
// **A digest of another algorithm was reported as a mismatch.** A sha512 sum
// given to the default sha256 came back "NO — this is not the described
// file", the one verdict that sends somebody to re-download a file that is
// fine, or worse to distrust a release that is. The two lengths differ for
// every algorithm offered, so the length says which one the checksum is, and
// the refusal names it.
func checkChecksumShape(sf plugin.Surface, algo, expect string, size int) *view.Error {
	for _, r := range expect {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return view.Errorf("fs.hash.expect", "%q is not a checksum: it holds %q, outside 0-9 and a-f", expect, r).
				WithHint(sf.InputName("expect") + " takes the checksum itself, bare or as shasum prints it").
				WithInput("expect")
		}
	}
	if len(expect) == size*2 {
		return nil
	}
	var same []string
	for name, newHash := range hashers {
		if newHash().Size()*2 == len(expect) {
			same = append(same, name)
		}
	}
	sort.Strings(same)
	hint := "a checksum is given whole; one cut short compares as different from the file"
	input := "expect"
	if len(same) > 0 {
		hint = "that is the length of a " + strings.Join(same, " or ") + " checksum: give " +
			sf.InputName("algo") + " " + same[0]
		// Named as neither input: the checksum is a whole one of another
		// algorithm, so it and algo disagree, and changing either one settles
		// it. A form reopened on expect would send somebody to replace a
		// checksum that is right.
		input = ""
	}
	return view.Errorf("fs.hash.expect", "the expected checksum is %s, where a %s is %d",
		format.CountOf(len(expect), "hex digit"), algo, size*2).WithHint(hint).WithInput(input)
}

// normalizeChecksum takes a checksum as it was pasted: any case, wrapped in
// whitespace, possibly carrying its algorithm prefix, possibly followed by
// the filename the way shasum prints it.
//
// The checksum is the first word, taken before anything else is read: the
// algorithm prefix used to be cut at the first colon in the whole line, so
// `<hash>  report:v2.txt` — shasum's own output for a file with a colon in
// its name — compared "v2.txt" against the hash and reported a correct file
// as not the described one. A prefix set off by a space, "sha256: <hash>",
// is a first word ending in the colon, and the hash is the word after it.
func normalizeChecksum(raw string) string {
	words := strings.Fields(raw)
	if len(words) == 0 {
		return ""
	}
	s := words[0]
	if strings.HasSuffix(s, ":") && len(words) > 1 {
		s = words[1]
	}
	if _, after, found := strings.Cut(s, ":"); found {
		s = after
	}
	return strings.ToLower(strings.TrimPrefix(s, "*"))
}

// readerWithContext lets a hash of a very large file be interrupted, rather
// than ignoring cancellation until the read finishes.
func readerWithContext(ctx context.Context, r io.Reader) io.Reader {
	return &ctxReader{ctx: ctx, r: r}
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// treeDetail is fs.tree with the whole screen: the same tree, plus the two
// things a bounded walk owes the person reading it.
//
// The first is what the tree is a sample of. Every other plugin's dashboard
// tile expands into a composed page and this one did not, which left fs as
// the only tile where opening it full-screen showed exactly what the tile
// already showed.
//
// The second is what is missing, gathered into one place. The compact tree
// already says "3 more" and "12 hidden (--all)" in the branch each applies
// to, and that is the right place to read it while looking at that branch.
// It is the wrong place to answer "is this the whole directory", because
// answering that means finding every one of those markers first — and the
// markers for depth, permissions and filesystem boundaries look nothing
// alike. A reader who does not find them concludes the tree is complete,
// which is the one conclusion a bounded walk must never invite.
//
// It composes fs.usage, which an earlier version of this comment argued
// against, and the argument was wrong in a specific way worth recording: it
// treated NoPreview as "never run this from anywhere". NoPreview means do not
// run me *unprompted* — the dashboard refreshes on a timer, and a recursive
// scan every cycle is a real cost nobody asked for. A detail page is the
// opposite case. Somebody pressed enter.
//
// The objection underneath it was sound, and is answered by passing the bound
// rather than by dropping the section: fs.usage descends until maxDepth, so
// handing it this request's own --depth makes its walk the same shape as the
// walk that just happened. What would have been wrong is composing it
// unbounded.
//
// The rest comes from the walk that already happened, so the page costs one
// extra scan of a subtree already visited, not a scan of the world.
func treeDetail(ctx context.Context, req plugin.Request, path string, tree view.Tree, b *treeBuilder) view.View {
	s := b.stats

	shown := format.CountOf(s.dirs, "directory") + " · " + format.CountOf(s.files, "file")
	if s.links > 0 {
		shown += " · " + format.CountOf(s.links, "symlink")
	}
	limit := "all entries"
	if b.limit > 0 {
		limit = "up to " + format.CountOf(b.limit, "entry")
	}
	summary := []view.Pair{
		{Key: "path", Value: path},
		{Key: "showing", Value: shown},
		{Key: "bounded by", Value: fmt.Sprintf("%s, %s per directory", format.CountOf(b.maxDepth, "level"), limit)},
	}

	var missing []view.Pair
	if s.beyond > 0 {
		missing = append(missing, view.Pair{
			Key: "below depth",
			Value: fmt.Sprintf("%s in %s the walk stopped at",
				format.CountOf(s.beyond, "entry"), format.CountOf(s.notDescended, "directory")),
		})
	}
	if s.truncated > 0 {
		missing = append(missing, view.Pair{
			Key:   "past limit",
			Value: format.CountOf(s.truncated, "entry") + " trimmed from the directories that hold more",
		})
	}
	if s.hidden > 0 {
		missing = append(missing, view.Pair{
			Key:   "hidden",
			Value: format.CountOf(s.hidden, "dotfile") + " — " + req.Surface().InputName("all") + " includes them",
		})
	}
	if s.otherFS > 0 {
		missing = append(missing, view.Pair{
			Key: "another filesystem",
			Value: format.CountOf(s.otherFS, "mount point") +
				", not crossed — so a scan cannot wander onto a network mount",
		})
	}
	if s.unreadable > 0 {
		missing = append(missing, view.Pair{
			Key:   "unreadable",
			Value: format.CountOf(s.unreadable, "entry") + " this user cannot read",
		})
	}
	if s.withheld > 0 {
		missing = append(missing, view.Pair{
			Key:   "withheld",
			Value: format.CountOf(s.withheld, "entry") + " of rta's own state, which no agent may look into",
		})
	}

	// PutAs rather than Put throughout: Put leaves the section id empty, and
	// the id is the handle a script or an agent addresses a section by now
	// that it is emitted in JSON. The title is prose and free to change; an
	// id derived from it would not be stable, which is why Page makes this
	// opt-in rather than deriving one.
	p := plugin.NewPage(ctx, req)
	p.PutAs("summary", "summary", view.KeyValue{Pairs: summary})
	p.PutAs("tree", "tree", tree)
	if len(missing) == 0 {
		// Stated rather than left to an absent heading: "complete" and "this
		// build forgot to count" render identically as nothing at all.
		p.PutAs("not-shown", "not shown", view.Text{Body: "Nothing — this is every entry under " + path + "."})
	} else {
		p.PutAs("not-shown", "not shown", view.KeyValue{Pairs: missing})
	}
	// Bounded to this request's own depth, so the section answers "what is
	// using the space in what I am looking at" rather than starting an
	// unbounded scan from a keypress. Its own limit, because usage ranks
	// biggest-first and a tree's per-directory entry cap means something else.
	p.AddAs("largest", "largest entries", Plugin().Capability("fs.usage"), map[string]any{
		"path":  path,
		"depth": req.Int("depth"),
		"limit": detailUsageTop,
	})
	return p.View()
}

// detailUsageTop bounds the biggest-entries section: enough to show where the
// space went, short enough that the tree above it stays on the page.
const detailUsageTop = 10
