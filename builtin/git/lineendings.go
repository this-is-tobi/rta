package git

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// conversions is what git does to each file of a working tree before it
// compares it with what it has stored, its encoding, its line endings and its
// `$Id$`, read from the attributes the file is given, core.autocrlf and the
// filters the config defines.
//
// **go-git compares the bytes on disk with the bytes stored, and git does
// not.** A file checked out with CRLF, which `*.bat text eol=crlf` asks of it
// everywhere and core.autocrlf on one machine, is stored with LF: git turns each
// CRLF back before it compares, and go-git did not, so once its timestamp moved
// git.status listed as modified a file git calls clean, and one line added to it
// was a git.diff of every line in it.
//
// core.eol, and what eol names, choose what git writes on checkout. Neither
// has a say in this direction, where a CRLF only ever becomes an LF.
type conversions struct {
	attributes *attributesRead
	tree       billy.Filesystem
	entryOf    func(path string) *index.Entry
	auto       bool
	configs    []scopedConfig
	cerr       error
	budget     *statusBudget
}

// lineEndings is what git does to those of a file it compares.
type lineEndings uint8

const (
	undecided lineEndings = iota
	asTheyAre
	// toLF is each CRLF read as an LF.
	toLF
	// toLFWhereText is the same for a file git takes for text and has not
	// stored with a CRLF in it. The second is the safety git gave autocrlf: a
	// file committed with CRLF before anybody set it is left as it is, not
	// listed as changed on every machine that has it set.
	toLFWhereText
)

type conversion struct {
	// through is what git reads the file through first, which this does not.
	through readThrough
	// from is the encoding git reads the file from, nil where it is the UTF-8 it
	// stores.
	from  *encoding
	lines lineEndings
	// ident is a file git stores each `$Id: ... $` of as `$Id$` (identWriter).
	ident bool
	// shown is how git shows a change of the file, which has no say in what it
	// stores.
	shown shownAs
}

// shownAs is whether git shows a changed file by its lines or as a binary one,
// and it is told by what the file holds where no attribute says it.
type shownAs uint8

const (
	byContent shownAs = iota
	asText
	asBinary
)

// binary reports whether git shows f, a side of a change, as binary, content
// being what git looks at of it. The attributes are not asked of a link.
func (s shownAs) binary(f *diffFile, content string) bool {
	if f.regular() && s != byContent {
		return s == asBinary
	}
	return isBinary(content)
}

// readThrough is what git reads a file through before it compares it, and this
// does not: a filter it runs a program for, or an encoding, by its name, which
// this has no table of (encoding) or in which the file is unalike to each git
// (errReadUnalike). Of a submodule it is instead why its repository is not read
// (submodules). It is the zero value for none.
type readThrough struct {
	filter, encoding string
	unalike          bool
	repository       string
}

// why is why a file git reads so is not diffed.
func (t readThrough) why() string {
	switch {
	case t.repository != "":
		return t.repository
	case t.filter != "":
		return "git reads it through the filter " + t.filter + " first, a program this never runs"
	case t.unalike:
		return "git reads it from the encoding " + t.encoding + " first, and what it holds is not read alike by every build of git"
	}
	return "git reads it from the encoding " + t.encoding + " first, which this has no table of"
}

// unalike is what git reads a file through that every build of it does not read
// alike (errReadUnalike).
func (how conversion) unalike() readThrough {
	return readThrough{encoding: how.from.name, unalike: true}
}

// none reports whether git compares the file as it is.
func (how conversion) none() bool {
	return how.through == readThrough{} && how.from == nil && how.lines == asTheyAre && !how.ident
}

// into is a writer to which a file is written as it is, and from which `to`
// gets it as git stores it, once closed: its encoding, its line endings, those
// of a file that may be text as those of one that is, and then its `$Id$`, in
// git's order.
func (how conversion) into(to io.Writer) io.WriteCloser {
	var w io.WriteCloser = stored{to}
	if how.ident {
		w = &identWriter{to: w}
	}
	if how.lines == toLF || how.lines == toLFWhereText {
		w = &lfWriter{to: w}
	}
	if how.from != nil {
		w = &utf8Writer{to: w, from: *how.from}
	}
	return w
}

// stored is the last writer of a conversion's, with nothing of its own to close.
type stored struct{ io.Writer }

func (stored) Close() error { return nil }

// notCompared is the state of a file whose bytes are not those stored, and
// which git compares only after reading it through what this has not (readThrough).
//
// **The filter is a program, and it is never run.** Its name comes from a
// .gitattributes any commit can carry, and running what a repository names is
// what a read of it must never do. Without it the difference says nothing: a
// file git-lfs keeps is a pointer of three lines in the repository and the
// whole file on disk, and as `M` every one whose timestamp moved read as an
// edit nobody made. So it is neither called clean nor called modified, and no
// more is one in an encoding this cannot read.
const notCompared git.StatusCode = 'F'

// newConversions reads repo's as git reads them for the working tree at tree, nil
// for a bare one, for req, whose path gate a file the config names is put to.
func newConversions(req plugin.Request, repo *git.Repository, tree billy.Filesystem, entryOf func(string) *index.Entry,
	configs []scopedConfig, cerr error, budget *statusBudget,
) *conversions {
	files := &repoFiles{req: req}
	defer files.close()
	var gitDir billy.Filesystem
	root := ""
	if store, ok := repo.Storer.(*filesystem.Storage); ok {
		gitDir = store.Filesystem()
		root = gitDir.Root()
	}
	if tree != nil {
		root = tree.Root()
	}
	return &conversions{
		attributes: newAttributesRead(rootAttributeSources(configs, cerr, root, files), tree, gitDir, entryOf, repo.Storer, cerr == nil && ignoreCase(configs), budget),
		tree:       tree, entryOf: entryOf, auto: cerr == nil && autoCRLF(configs), configs: configs, cerr: cerr, budget: budget,
	}
}

// autoCRLF reports whether git turns the CRLF of a file no attribute speaks for
// into LF: core.autocrlf true or input, as the last of configs that sets it
// has it, set with no value at all being true (valueless).
func autoCRLF(configs []scopedConfig) bool {
	on := false
	for _, f := range configs {
		if core := f.config.Raw.Section("core"); core.HasOption("autocrlf") {
			value := core.Option("autocrlf")
			on = strings.EqualFold(value, "input") || gitBool(value) || f.blank[configKey("core", "", "autocrlf")].last
		}
	}
	return on
}

// runs reports whether git has a program to run for the filter called name on
// a file it compares, which it has not for one no config defines, as in a
// checkout made without git-lfs: such a file it compares as it is. It is taken
// to have one where the config could not be read.
func (c *conversions) runs(name string) bool {
	clean, process := "", ""
	for _, f := range c.configs {
		for _, sub := range f.config.Raw.Section("filter").Subsections {
			if !sub.IsName(name) {
				continue
			}
			if sub.HasOption("clean") {
				clean = sub.Option("clean")
			}
			if sub.HasOption("process") {
				process = sub.Option("process")
			}
		}
	}
	return c.cerr != nil || clean != "" || process != ""
}

// of is what git does to the file at path, as its convert_attrs decides it.
func (c *conversions) of(path string) conversion {
	given := c.attributes.of(path)
	var how conversion
	if filter := given["filter"]; filter.given == attributeValue && c.runs(filter.value) {
		how.through.filter = filter.value
	}
	// Set with no value, it is one git refuses to run with.
	if named := given["working-tree-encoding"]; named.given == attributeValue && named.value != "" {
		name := utfName(named.value)
		from, known := encodings[name]
		switch {
		case known:
			from.name = named.value
			how.from = &from
		case name != "8":
			// The repository's word, of any length: cut to what a name takes.
			how.through.encoding = format.Clip(named.value, 40)
		}
	}
	if diff, ok := given["diff"]; ok {
		how.shown = c.shownAs(diff)
	}
	if ident, ok := given["ident"]; ok {
		how.ident = ident.given == attributeSet
	}
	// crlf is what text was called, and git still reads it where text is not
	// given.
	if how.lines = linesOf(given, "text"); how.lines == undecided {
		how.lines = linesOf(given, "crlf")
	}
	if how.lines == undecided {
		eol := given["eol"]
		switch {
		case eol.is("lf"), eol.is("crlf"):
			how.lines = toLF
		case c.auto:
			how.lines = toLFWhereText
		default:
			how.lines = asTheyAre
		}
	}
	return how
}

// shownAs is how git shows a change of a file given diff so: `-diff`, which
// `binary` gives too, as binary, `diff` as text, and the driver it names as
// diff.<driver>.binary has it in the last of the config that sets it. A driver
// may name a program too, and none is run. diff.default.binary, which git has for
// a file or a link that names no driver, is not read.
func (c *conversions) shownAs(diff attribute) shownAs {
	switch diff.given {
	case attributeSet:
		return asText
	case attributeUnset:
		return asBinary
	case attributeUnspecified:
		return byContent
	}
	shown := byContent
	for _, f := range c.configs {
		for _, driver := range f.config.Raw.Section("diff").Subsections {
			if !driver.IsName(diff.value) || !driver.HasOption("binary") {
				continue
			}
			switch value := driver.Option("binary"); {
			case gitBool(value), f.blank[configKey("diff", diff.value, "binary")].last:
				shown = asBinary
			case isGitBool(value):
				shown = asText
			default:
				// `auto`, or a value git refuses to run with.
				shown = byContent
			}
		}
	}
	return shown
}

func linesOf(given map[string]attribute, name string) lineEndings {
	a, ok := given[name]
	switch {
	case !ok:
		return undecided
	case a.given == attributeSet, a.is("input"):
		return toLF
	case a.given == attributeUnset:
		return asTheyAre
	case a.is("auto"):
		return toLFWhereText
	}
	return undecided
}

// settle puts right what status says of the files go-git compared by their
// bytes, and gives what git reads each it leaves not compared through. opened is the
// tracked files go-git read to compare: any other it knew by its timestamp, as
// git does, and looked no further at.
//
// **In both directions.** A file stored with CRLF and then given `text` is the
// same bytes on both sides, and git calls it modified: committed as it is, it
// would be stored with LF. Those are looked for only where git does something
// to a file before it compares it: anywhere else the same bytes are the same
// file.
//
// And a file that is not the size the index knows is modified whatever it holds
// (resized), one behind a filter too, which that says without the filter.
func (c *conversions) settle(status git.Status, opened []string) map[string]readThrough {
	unread := map[string]readThrough{}
	modified := modifiedPaths(status)
	for _, path := range opened {
		fs, listed := status[path]
		if listed && fs.Worktree != git.Unmodified {
			continue
		}
		if c.budget.past() {
			return unread
		}
		entry := c.entryOf(path)
		if entry == nil || kindOf(entry.Mode) != filemode.Regular {
			continue
		}
		how := c.of(path)
		if how.none() {
			continue
		}
		info, err := c.tree.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		state, through := git.Modified, readThrough{}
		if !resized(info, entry) {
			state, through = c.state(path, info, entry, how, true)
		}
		if state == git.Unmodified {
			continue
		}
		if !listed {
			fs = &git.FileStatus{Staging: git.Unmodified}
			status[path] = fs
		}
		if fs.Worktree = state; state == notCompared {
			unread[path] = through
		}
	}
	for _, path := range modified {
		if c.budget.past() {
			return unread
		}
		entry := c.entryOf(path)
		if entry == nil || kindOf(entry.Mode) != filemode.Regular {
			continue
		}
		how := c.of(path)
		if how.none() {
			continue
		}
		info, err := c.tree.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || resized(info, entry) || !sameMode(info, entry) {
			continue
		}
		switch state, through := c.state(path, info, entry, how, false); state {
		case notCompared:
			status[path].Worktree = notCompared
			unread[path] = through
		case git.Unmodified:
			unmodified(status, path)
		}
	}
	return unread
}

// state is that of the file at path, which is the size git last saw, beside what
// entry records of it, and what git reads it through where that is not told.
// sameBytes says that it holds what entry records, before git converts it.
//
// **Of a file behind a filter those bytes are the answer.** What is stored came out
// of the filter, and git asks of one that it leaves alone what it made itself: a
// pointer git-lfs has not fetched the file of is what is stored. No encoding is
// asked that: UTF-8 read from another one is other text.
func (c *conversions) state(path string, info os.FileInfo, entry *index.Entry, how conversion, sameBytes bool) (
	git.StatusCode, readThrough,
) {
	if sameBytes {
		how.through.filter = ""
	}
	if how.through != (readThrough{}) {
		return notCompared, how.through
	}
	var same bool
	var err error
	if sameBytes && how.from == nil {
		same = !c.converts(path, info, how)
	} else {
		same, err = c.sameAsStored(path, info, entry, how, sameBytes)
	}
	switch {
	case errors.Is(err, errReadUnalike):
		return notCompared, how.unalike()
	case same:
		return git.Unmodified, readThrough{}
	}
	return git.Modified, readThrough{}
}

// resized reports whether a file is not the size it had when git last compared
// it with entry, of which the index keeps the low 32 bits, as 0 where git never
// did.
//
// **git reads no further than that, and calls the file modified.** A script
// checked out with CRLF and rewritten with LF is what is stored, git diff has
// nothing to show of it, and git status lists it until it is added: so do these.
func resized(info os.FileInfo, entry *index.Entry) bool {
	return entry.Size != 0 && info.Size()&math.MaxUint32 != int64(entry.Size)
}

func sameMode(info os.FileInfo, entry *index.Entry) bool {
	mode, err := filemode.NewFromOSFileMode(info.Mode())
	return err == nil && mode == entry.Mode
}

// modifiedPaths is each path status lists as modified in the working tree, in
// path order, so that the attribute files read against the bounds are the same
// on every call.
func modifiedPaths(status git.Status) []string {
	var paths []string
	for path, fs := range status {
		if fs.Worktree == git.Modified {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

// unmodified takes the working tree's half of what status says of path back.
func unmodified(status git.Status, path string) {
	fs := status[path]
	fs.Worktree = git.Unmodified
	if fs.Staging == git.Unmodified {
		delete(status, path)
	}
}

// sameAsStored reports whether the file at path, converted as how says, is the
// content entry records, failing where that is for the build of git to say
// (errReadUnalike). sameBytes says that it is before git converts it.
//
// **A size tells most changed files apart without a read.** Each CRLF read as
// an LF is a byte less, and each `$Id$` is shorter than what git wrote for it,
// so a file no longer than what is stored has nothing that would make it that.
// One in another encoding may be shorter, by a third at most: three bytes of UTF-8
// for two.
//
// **What is stored is never read, which may be any size.** The line endings of a
// file that may be text are git's to turn or to leave by what is stored of it
// (storedWithCRLF). But a file is what is stored as it is left only where that has
// its CRLFs, and as it is turned only where that has none, so both are hashed in the
// one read of it, and the hash says which.
func (c *conversions) sameAsStored(path string, info os.FileInfo, entry *index.Entry, how conversion, sameBytes bool) (bool, error) {
	size, err := c.attributes.store.EncodedObjectSize(entry.Hash)
	switch {
	case err != nil:
		return false, err
	case size > info.Size()+info.Size()/2, how.from == nil && info.Size() <= size && !sameBytes:
		return false, nil
	}
	text := conversion{from: how.from}
	how.from = nil
	turned, left := how, how
	if how.lines == toLFWhereText {
		turned.lines, left.lines = toLF, asTheyAre
	}
	var seen, kept textStats
	asTurned, asLeft := plumbing.NewHasher(plumbing.BlobObject, size), plumbing.NewHasher(plumbing.BlobObject, size)
	to := []io.WriteCloser{turned.into(asTurned)}
	all := []io.Writer{&seen, to[0]}
	// With nothing else to convert, a file left as it is is its own bytes.
	if how.lines == toLFWhereText && (how.ident || text.from != nil || sameBytes) {
		to = append(to, left.into(io.MultiWriter(&kept, asLeft)))
		all = append(all, to[1])
	}
	w := text.into(io.MultiWriter(all...))
	err = c.read(path, info, w)
	for _, part := range append([]io.WriteCloser{w}, to...) {
		if err == nil {
			err = part.Close()
		}
	}
	switch {
	case errors.Is(err, errTakenAsItIs):
		return c.sameAsStored(path, info, entry, how, sameBytes)
	case err != nil:
		return false, err
	case how.lines != toLFWhereText:
		return asTurned.Sum() == entry.Hash, nil
	}
	turns := seen.crlf > 0 && !seen.binary()
	if turns && asTurned.Sum() == entry.Hash {
		return true, nil
	}
	return len(to) > 1 && asLeft.Sum() == entry.Hash && (!turns || kept.crlf > 0 && !kept.binary()), nil
}

// converts reports whether git makes anything else of the file at path, whose
// bytes are the ones stored, and which it reads from no other encoding, than what
// it holds. Each conversion that changes a file makes it shorter, so the length
// tells.
func (c *conversions) converts(path string, info os.FileInfo, how conversion) bool {
	// A CRLF in a file that may be text is one stored with it, which git leaves.
	if how.lines == toLFWhereText {
		how.lines = asTheyAre
	}
	if how.none() {
		return false
	}
	var left byteCount
	w := how.into(&left)
	return c.read(path, info, w) == nil && w.Close() == nil && int64(left) != info.Size()
}

// byteCount counts what is written to it.
type byteCount int64

func (n *byteCount) Write(p []byte) (int, error) {
	*n += byteCount(len(p))
	return len(p), nil
}

// read copies the file at path to w, no further than the size info gives it and
// for as long as the budget lasts.
func (c *conversions) read(path string, info os.FileInfo, w io.Writer) error {
	c.budget.files++
	f, err := c.tree.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(w, io.LimitReader(budgetedFile{File: f, budget: c.budget}, info.Size()))
	return err
}

// asStored is content, what the file at path holds, as git would store it, and
// fails where that is not told.
func (c *conversions) asStored(path, content string, how conversion) (string, error) {
	if how.from != nil {
		decoded, err := converted(content, conversion{from: how.from})
		switch {
		case err == nil:
			content = decoded
		case !errors.Is(err, errTakenAsItIs):
			return "", notDiffable(how.unalike().why())
		}
		how.from = nil
	}
	if how.lines == toLFWhereText {
		var seen textStats
		if _, err := io.WriteString(&seen, content); err != nil {
			return "", err
		}
		how.lines = asTheyAre
		if seen.crlf > 0 && !seen.binary() {
			left, err := c.storedWithCRLF(path)
			if err != nil {
				return "", err
			}
			if !left {
				how.lines = toLF
			}
		}
	}
	if how.none() {
		return content, nil
	}
	return converted(content, how)
}

// converted is content as how converts it, in pieces: a file a diff shows is up to
// maxDiffBytes long, and each writer copies what it is given whole.
func converted(content string, how conversion) (string, error) {
	var out strings.Builder
	w := how.into(&out)
	if _, err := io.Copy(w, struct{ io.Reader }{strings.NewReader(content)}); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return out.String(), nil
}

// storedWithCRLF reports whether the index holds path as text with a CRLF in it,
// failing where that is more than a side of a diff may be.
func (c *conversions) storedWithCRLF(path string) (bool, error) {
	entry := c.entryOf(path)
	if entry == nil {
		return false, nil
	}
	if size, err := c.attributes.store.EncodedObjectSize(entry.Hash); err == nil && size > maxDiffBytes {
		return false, notDiffable(fmt.Sprintf("what is staged of it, by which git reads its line endings, is larger than %d MiB",
			maxDiffBytes>>20))
	}
	blob, err := object.GetBlob(c.attributes.store, entry.Hash)
	if err != nil {
		return false, nil
	}
	r, err := blob.Reader()
	if err != nil {
		return false, nil
	}
	defer func() { _ = r.Close() }()
	var seen textStats
	_, err = io.Copy(&seen, r)
	return err == nil && seen.crlf > 0 && !seen.binary(), nil
}

var crlf = []byte("\r\n")

// lfWriter writes what it is given to another writer with each CRLF an LF.
type lfWriter struct {
	to io.WriteCloser
	cr bool // a CR ended the last write, and what follows it is not known yet
}

func (w *lfWriter) Write(p []byte) (int, error) {
	n := len(p)
	if w.cr {
		p = append([]byte{'\r'}, p...)
	}
	if w.cr = bytes.HasSuffix(p, crlf[:1]); w.cr {
		p = p[:len(p)-1]
	}
	_, err := w.to.Write(bytes.ReplaceAll(p, crlf, crlf[1:]))
	return n, err
}

// Close writes the CR that ended the content, if one did.
func (w *lfWriter) Close() error {
	if w.cr {
		if _, err := w.to.Write(crlf[:1]); err != nil {
			return err
		}
	}
	return w.to.Close()
}

// textStats is what git's gather_stats counts of a file to tell text from
// anything else, written to it in as many pieces as it is read in.
type textStats struct {
	crlf, loneCR, nul, printable, nonPrintable int
	last                                       byte
}

func (s *textStats) Write(p []byte) (int, error) {
	for _, c := range p {
		if s.last == '\r' {
			if c == '\n' {
				s.crlf++
			} else {
				s.loneCR++
			}
		}
		s.last = c
		switch {
		case c == '\r', c == '\n':
		case c == 0:
			s.nul++
			s.nonPrintable++
		case c == '\b', c == '\t', c == '\f', c == 0x1b, c >= ' ' && c != 0x7f:
			s.printable++
		default:
			s.nonPrintable++
		}
	}
	return len(p), nil
}

// binary is git's convert_is_binary: a CR with no LF after it, a NUL, or more
// than one byte in 128 that is no text, a DOS end-of-file mark aside.
func (s *textStats) binary() bool {
	odd := s.nonPrintable
	if s.last == 0x1a {
		odd--
	}
	return s.loneCR > 0 || s.last == '\r' || s.nul > 0 || s.printable>>7 < odd
}

// filesNotCompared is the tail of a diff naming the files it left not compared,
// none of which it can say changed, unread being what git reads each through.
func filesNotCompared(paths []string, unread map[string]readThrough) string {
	var b strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&b, "%s not compared: %s\n", p, unread[p].why())
	}
	return b.String()
}

// firstFive is names in a sentence, as many as one holds.
func firstFive(names []string) string {
	if n := len(names); n > 5 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:5], ", "), n-5)
	}
	return strings.Join(names, ", ")
}

// notComparedWarnings is the status's for the files it left not compared,
// unread being what git reads each through: one for the filters, one for the
// encodings this has no table of and one for those read in more ways than one. And
// one for the submodules whose repository is not read, each with why.
func notComparedWarnings(unread map[string]readThrough) []view.Error {
	filters, unknown, unalike := map[string]string{}, map[string]string{}, map[string]string{}
	var unopened []string
	for path, t := range unread {
		switch {
		case t.repository != "":
			unopened = append(unopened, path+" ("+t.repository+")")
		case t.filter != "":
			filters[path] = t.filter
		case t.unalike:
			unalike[path] = t.encoding
		default:
			unknown[path] = t.encoding
		}
	}
	var out []view.Error
	add := func(code, how, why, hint string, files map[string]string) {
		if len(files) == 0 {
			return
		}
		out = append(out, view.Error{
			Code: code,
			Message: fmt.Sprintf("%s not compared: git reads %s %s first (%s), %s: %s",
				format.CountOf(len(files), "file"), format.Plural(len(files), "it", "them"), how,
				firstFive(slices.Compact(slices.Sorted(maps.Values(files)))), why, firstFive(slices.Sorted(maps.Keys(files)))),
			Hint: hint + format.Plural(len(files), "it", "each") + " changed",
		})
	}
	const encodingHint = "`git status` reads the encoding and tells whether "
	add("git.status.filter", "through a filter", "a program this never runs", "`git status` runs the filter and tells whether ", filters)
	add("git.status.encoding", "from another encoding", "which this has no table of", encodingHint, unknown)
	add("git.status.encoding", "from another encoding",
		"and what "+format.Plural(len(unalike), "it holds", "they hold")+" is not read alike by every build of git", encodingHint, unalike)
	if n := len(unopened); n > 0 {
		sort.Strings(unopened)
		out = append(out, view.Error{
			Code:    "git.status.submodule",
			Message: format.CountOf(n, "submodule") + " not compared: " + firstFive(unopened),
			Hint:    "`git status` in " + format.Plural(n, "its directory", "the directory of each") + " tells what changed there",
		})
	}
	return out
}
