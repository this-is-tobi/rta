package git

import (
	"bytes"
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
// compares it with what it has stored, its line endings and its `$Id$`, read
// from the attributes the file is given, core.autocrlf and the filters the
// config defines.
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
	lines lineEndings
	// ident is a file git stores each `$Id: ... $` of as `$Id$` (identWriter).
	ident bool
	// filter is the one git runs a program for, "" for none.
	filter string
	// binary is a file whose lines git shows none of, whatever it holds: `-diff`,
	// which `binary` gives too. A driver diff names has no say here: what it
	// adds is a program, and none is run.
	binary bool
}

// none reports whether git compares the file as it is.
func (how conversion) none() bool {
	return how.filter == "" && how.lines == asTheyAre && !how.ident
}

// into is a writer to which a file is written as it is, and from which `to`
// gets it as git stores it, once closed: its line endings, those of a file that
// may be text as those of one that is, and then its `$Id$`, in git's order.
func (how conversion) into(to io.Writer) io.WriteCloser {
	var w io.WriteCloser = stored{to}
	if how.ident {
		w = &identWriter{to: w}
	}
	if how.lines == toLF || how.lines == toLFWhereText {
		w = &lfWriter{to: w}
	}
	return w
}

// stored is the last writer of a conversion's, with nothing of its own to close.
type stored struct{ io.Writer }

func (stored) Close() error { return nil }

// notCompared is the state of a file whose bytes are not those stored, and
// which git compares only after a filter has read it.
//
// **The filter is a program, and it is never run.** Its name comes from a
// .gitattributes any commit can carry, and running what a repository names is
// what a read of it must never do. Without it the difference says nothing: a
// file git-lfs keeps is a pointer of three lines in the repository and the
// whole file on disk, and as `M` every one whose timestamp moved read as an
// edit nobody made. So it is neither called clean nor called modified.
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
		how.filter = filter.value
	}
	if lines, ok := given["diff"]; ok {
		how.binary = lines.given == attributeUnset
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
// bytes, and gives the filter of each it leaves not compared. opened is the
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
func (c *conversions) settle(status git.Status, opened []string) map[string]string {
	filters := map[string]string{}
	modified := modifiedPaths(status)
	for _, path := range opened {
		fs, listed := status[path]
		if listed && fs.Worktree != git.Unmodified {
			continue
		}
		if c.budget.past() {
			return filters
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
		if err != nil || !info.Mode().IsRegular() ||
			!resized(info, entry) && (how.filter != "" || !c.converts(path, info, how)) {
			continue
		}
		if !listed {
			fs = &git.FileStatus{Staging: git.Unmodified}
			status[path] = fs
		}
		fs.Worktree = git.Modified
	}
	for _, path := range modified {
		if c.budget.past() {
			return filters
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
		switch {
		case how.filter != "":
			status[path].Worktree = notCompared
			filters[path] = how.filter
		case c.sameAsStored(path, info, entry, how):
			unmodified(status, path)
		}
	}
	return filters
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
// content entry records.
//
// **A size tells most changed files apart without a read.** Each CRLF read as
// an LF is a byte less, and each `$Id$` is shorter than what git wrote for it,
// so a file no longer than what is stored has nothing that would make it that.
func (c *conversions) sameAsStored(path string, info os.FileInfo, entry *index.Entry, how conversion) bool {
	size, err := c.attributes.store.EncodedObjectSize(entry.Hash)
	if err != nil || info.Size() <= size {
		return false
	}
	// A file with nothing to convert but line endings git leaves is not what is
	// stored, since its bytes are not, and one read tells both. With something
	// else to convert, git may leave them and it still be the same.
	if how.ident {
		how = c.decided(path, how, func(w io.Writer) error { return c.read(path, info, w) })
	}
	var seen textStats
	h := plumbing.NewHasher(plumbing.BlobObject, size)
	w := how.into(h)
	if c.read(path, info, io.MultiWriter(&seen, w)) != nil || w.Close() != nil {
		return false
	}
	return h.Sum() == entry.Hash && (how.lines != toLFWhereText || !seen.binary())
}

// converts reports whether git makes anything else of the file at path, whose
// bytes are the ones stored, than what it holds. Each conversion that changes a
// file makes it shorter, so the length tells.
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

// decided is how with nothing left to tell of the file at path, which read
// writes: whether git reads its line endings, where that is for what it holds
// (toLFWhereText).
func (c *conversions) decided(path string, how conversion, read func(io.Writer) error) conversion {
	if how.lines != toLFWhereText {
		return how
	}
	var seen textStats
	if read(&seen) == nil && seen.crlf > 0 && !seen.binary() && !c.storedWithCRLF(path) {
		how.lines = toLF
	} else {
		how.lines = asTheyAre
	}
	return how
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

// asStored is content, what the file at path holds, as git would store it.
func (c *conversions) asStored(path, content string, how conversion) string {
	read := func(w io.Writer) error {
		_, err := io.WriteString(w, content)
		return err
	}
	how = c.decided(path, how, read)
	if how.none() {
		return content
	}
	var out strings.Builder
	w := how.into(&out)
	if read(w) != nil || w.Close() != nil {
		return content
	}
	return out.String()
}

// storedWithCRLF reports whether the index holds path as text with a CRLF in it.
func (c *conversions) storedWithCRLF(path string) bool {
	entry := c.entryOf(path)
	if entry == nil {
		return false
	}
	blob, err := object.GetBlob(c.attributes.store, entry.Hash)
	if err != nil {
		return false
	}
	r, err := blob.Reader()
	if err != nil {
		return false
	}
	defer func() { _ = r.Close() }()
	var seen textStats
	_, err = io.Copy(&seen, r)
	return err == nil && seen.crlf > 0 && !seen.binary()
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

// behindFilter is why a file git reads through a filter is not diffed.
func behindFilter(name string) string {
	return "git reads it through the filter " + name + " first, a program this never runs"
}

// filteredFiles is the tail of a diff naming the files it left not compared,
// none of which it can say changed.
func filteredFiles(paths []string, filters map[string]string) string {
	var b strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&b, "%s not compared: %s\n", p, behindFilter(filters[p]))
	}
	return b.String()
}

// filteredWarning is the status's for the files it left not compared, filters
// being the filter of each.
func filteredWarning(filters map[string]string) view.Error {
	paths := slices.Sorted(maps.Keys(filters))
	names := slices.Compact(slices.Sorted(maps.Values(filters)))
	more := ""
	if n := len(paths); n > 5 {
		paths, more = paths[:5], fmt.Sprintf(" and %d more", n-5)
	}
	return view.Error{
		Code: "git.status.filter",
		Message: fmt.Sprintf("%s not compared: git reads %s through a filter first (%s), a program this never runs: %s%s",
			format.CountOf(len(filters), "file"), format.Plural(len(filters), "it", "them"), strings.Join(names, ", "),
			strings.Join(paths, ", "), more),
		Hint: "`git status` runs the filter and tells whether " + format.Plural(len(filters), "it", "each") + " changed",
	}
}
