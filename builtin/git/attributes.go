package git

import (
	"bytes"
	pathpkg "path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/this-is-tobi/rta/pkg/format"
)

// attributesRead is what one status has read of the files that give a path its
// attributes, and how it matches a path against them: the .gitattributes of
// each directory on the way to it, the repository's info/attributes and the
// files outside the repository (rootAttributeSources), read as the ignore files
// are and held to the same bounds, and the macros they define.
//
// **go-git reads these files too, and its reader is not used.** It indexes past
// the end of a slice for a line holding only a pair of quotes, and for a pattern
// ending in a slash put to a file under the directory it names: one line in a
// repository somebody cloned would have ended the process. It stops at the
// first line it cannot read, where git passes over that one, and reads every
// directory of the working tree before it answers for one path. A pattern here
// is an ignore file's, which git reads and matches with the same code.
type attributesRead struct {
	left    patternsLeft
	tree    billy.Filesystem
	entryOf func(path string) *index.Entry
	store   storer.EncodedObjectStorer
	outside []attributeFile // as git reads them, the last winning
	info    attributeFile
	fold    bool
	macros  map[string][]attribute
	dirs    map[string][]attributeFile
	skipped map[string]string
	budget  *statusBudget
}

// attributeFile is the lines of one file and the directory they reach, with
// its trailing slash, "" for the whole working tree.
type attributeFile struct {
	lines []attributeLine
	reach string
}

type attributeLine struct {
	pattern    ignorePattern
	attributes []attribute
}

// attribute is one a line gives, in the four ways git's syntax has: `text`,
// `-text`, `!text`, which puts it back to not given at all, and `text=auto`.
type attribute struct {
	name, value string
	given       attributeGiven
}

type attributeGiven uint8

const (
	attributeSet attributeGiven = iota
	attributeUnset
	attributeUnspecified
	attributeValue
)

// is reports whether a was given that value, and not merely set.
func (a attribute) is(value string) bool { return a.given == attributeValue && a.value == value }

// newAttributesRead reads the files that reach every path at once, since their
// macros do too: outside, those that are not the repository's, and its own.
// gitDir is the git directory that one is in, nil for a repository held in
// memory, which has none, and tree the working tree, nil for a bare one, where
// git reads no .gitattributes.
func newAttributesRead(outside []rootSource, tree, gitDir billy.Filesystem, entryOf func(string) *index.Entry, store storer.EncodedObjectStorer,
	fold bool, budget *statusBudget,
) *attributesRead {
	r := &attributesRead{
		left: allPatterns("attribute file"), tree: tree, entryOf: entryOf, store: store, fold: fold,
		// The one macro git defines itself.
		macros: map[string][]attribute{"binary": {
			{name: "diff", given: attributeUnset}, {name: "merge", given: attributeUnset}, {name: "text", given: attributeUnset},
		}},
		dirs: map[string][]attributeFile{}, skipped: map[string]string{}, budget: budget,
	}
	// In the order git reads them, a later one's macro winning over an earlier
	// one's, and held to the bounds in it, as the ignore files are (decideRoot).
	for _, s := range outside {
		if file := r.root(s); len(file.lines) > 0 {
			r.outside = append(r.outside, file)
		}
	}
	r.chain("")
	if gitDir != nil {
		r.info = r.root(rootSource{shown: ".git/info/attributes", fs: gitDir, name: filepath.Join("info", "attributes")})
	}
	return r
}

// root is the file at s, one that is not there as one that holds nothing.
func (r *attributesRead) root(s rootSource) attributeFile {
	if s.why != "" {
		return r.parsed(s.shown, nil, s.why, "", true)
	}
	content, why, err := r.left.read(s.fs, s.name, true)
	if err != nil {
		return attributeFile{}
	}
	return r.parsed(s.shown, content, why, "", true)
}

// rootAttributeSources is the files outside the repository that git reads
// attributes from for the working tree at root, each winning over the one
// before: the machine's own (systemAttributeFiles), then the one
// core.attributesFile names or git's default for it (namedSource).
//
// **They were not read.** A person who gives `text` or `-diff` to the files of
// all their repositories there had git.status list such a file as modified for
// its line endings, and git.diff show it line by line.
func rootAttributeSources(configs []scopedConfig, cerr error, root string, files *repoFiles) []rootSource {
	var out []rootSource
	for _, p := range systemAttributeFiles() {
		out = append(out, sourceAt(p, false, files)...)
	}
	return append(out, namedSource(configs, cerr, root, "attributesFile", "attributes", files)...)
}

// systemAttributeFiles is the gitattributes each build of git whose system
// config is read (systemGitConfigs) keeps beside it, in the same order, Apple's
// with the developer tools first; none where GIT_ATTR_NOSYSTEM is set true,
// which GIT_CONFIG_NOSYSTEM has no say in, nor GIT_CONFIG_SYSTEM in where they
// are.
func systemAttributeFiles() []string {
	if envBool("GIT_ATTR_NOSYSTEM") {
		return nil
	}
	var out []string
	for _, p := range slices.Concat(vendorConfigs(), systemGitConfigs) {
		out = append(out, filepath.Join(filepath.Dir(p), "gitattributes"))
	}
	return out
}

// of is the attributes git gives path, by name, one that `!` puts back
// included.
//
// **The last word is the first one found.** git asks the repository's own file,
// then each .gitattributes from the path's directory up to the root, then those
// outside the repository, each from its last line to its first and each line
// from its last attribute, and an attribute once given is not given again. A
// macro gives its own where it is set, at the place it is set.
func (r *attributesRead) of(path string) map[string]attribute {
	dir, name := pathpkg.Split(path)
	chain := r.chain(dir)
	if len(chain) == 0 && len(r.info.lines) == 0 && len(r.outside) == 0 {
		return nil
	}
	given := map[string]attribute{}
	ask := func(file attributeFile) {
		for i := len(file.lines) - 1; i >= 0; i-- {
			if r.budget.tick() {
				return
			}
			line := &file.lines[i]
			p := &line.pattern
			// A pattern ending in a slash reaches a directory, and git gives a
			// directory's attributes to nothing in it.
			if p.dirOnly {
				continue
			}
			if p.basename && p.matchesName(name, r.fold, r.budget) || !p.basename && p.matchesPath(path, file.reach, r.fold, r.budget) {
				r.give(given, line.attributes)
			}
		}
	}
	ask(r.info)
	for _, files := range [][]attributeFile{chain, r.outside} {
		for _, file := range slices.Backward(files) {
			ask(file)
		}
	}
	return given
}

func (r *attributesRead) give(given map[string]attribute, attributes []attribute) {
	for i := len(attributes) - 1; i >= 0; i-- {
		a := attributes[i]
		if _, already := given[a.name]; already {
			continue
		}
		given[a.name] = a
		if a.given == attributeSet {
			r.give(given, r.macros[a.name])
		}
	}
}

// chain is the .gitattributes files that reach what is in dir, a directory of
// the working tree with its trailing slash, "" for the root, the root's first.
// One that gives nothing is left out, so that a repository with none is asked
// once for each directory and matches no path against anything.
func (r *attributesRead) chain(dir string) []attributeFile {
	if chain, ok := r.dirs[dir]; ok {
		return chain
	}
	var chain []attributeFile
	if dir != "" {
		parent, _ := pathpkg.Split(strings.TrimSuffix(dir, "/"))
		above := r.chain(parent)
		chain = above[:len(above):len(above)]
	}
	if !r.budget.past() {
		if file := r.gitattributes(dir); len(file.lines) > 0 {
			chain = append(chain, file)
		}
	}
	r.dirs[dir] = chain
	return chain
}

// gitattributes is the .gitattributes of dir: the working tree's, or the one
// the index records where the working tree has none, as in a sparse checkout, or
// where it was deleted and git still reads it.
func (r *attributesRead) gitattributes(dir string) attributeFile {
	if r.tree == nil {
		return attributeFile{}
	}
	name := dir + ".gitattributes"
	r.budget.files++
	content, why, err := r.left.read(r.tree, name, false)
	if err != nil {
		entry := r.entryOf(name)
		if entry == nil || kindOf(entry.Mode) != filemode.Regular {
			return attributeFile{}
		}
		size, err := r.store.EncodedObjectSize(entry.Hash)
		switch {
		case err != nil:
			return attributeFile{}
		case size > r.left.bytes:
			why = r.left.pastBytes(size)
		default:
			if content, err = storedContent(r.store, entry); err != nil {
				return attributeFile{}
			}
		}
	}
	// git lets a macro be defined where it reaches every path, and passes over
	// the line in any other directory.
	return r.parsed(name, content, why, dir, dir == "")
}

func storedContent(store storer.EncodedObjectStorer, entry *index.Entry) ([]byte, error) {
	blob, err := object.GetBlob(store, entry.Hash)
	if err != nil {
		return nil, err
	}
	content, err := blobContent(blob)
	return []byte(content), err
}

// parsed is content as a file whose lines reach what is in reach, or none of
// it where there is a reason it is not applied, which is kept under shown.
func (r *attributesRead) parsed(shown string, content []byte, why, reach string, macros bool) attributeFile {
	file := attributeFile{reach: reach}
	defined := map[string][]attribute{}
	if why == "" {
		file.lines, defined = parseAttributes(content)
		why = r.left.spend(len(content), len(file.lines)+len(defined))
	}
	if why != "" {
		r.skipped[shown] = why
		return attributeFile{}
	}
	if macros {
		for name, attributes := range defined {
			r.macros[name] = attributes
		}
	}
	return file
}

// unapplied is what was not applied of the attribute files read.
func (r *attributesRead) unapplied() unapplied {
	out := make(unapplied, 0, len(r.skipped))
	for name, why := range r.skipped {
		out = append(out, notApplied{path: name, why: why})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// asOnDisk is what an answer carries for the attribute files it did not apply.
func (u unapplied) asOnDisk() string {
	return "a file " + format.Plural(len(u), "it gives", "they give") + " its line endings or its encoding may be listed as modified for them alone"
}

// maxAttributeLine is the length of a line git passes over in an attribute
// file, as too long to be one.
const maxAttributeLine = 2048

// parseAttributes is the lines of content, an attribute file, as git's
// parse_attr_line reads them, and the macros it defines, the last of a name
// winning. A line git refuses is passed over alone, as git passes over it: one
// naming an attribute it takes no such name for, or whose pattern is negated.
func parseAttributes(content []byte) (lines []attributeLine, macros map[string][]attribute) {
	content = bytes.TrimPrefix(content, utf8BOM)
	macros = map[string][]attribute{}
	for rest := content; len(rest) > 0; {
		raw, after, _ := bytes.Cut(rest, []byte{'\n'})
		rest = after
		if nul := bytes.IndexByte(raw, 0); nul >= 0 {
			raw = raw[:nul]
		}
		line := strings.TrimLeft(string(raw), gitSpace)
		if line == "" || line[0] == '#' || len(raw) >= maxAttributeLine {
			continue
		}
		name, states := attributePattern(line)
		attributes, ok := parseAttributeStates(states)
		if !ok {
			continue
		}
		if macro, is := strings.CutPrefix(name, "[attr]"); is && macro != "" {
			if attributeName(macro) {
				macros[macro] = attributes
			}
			continue
		}
		if p := parsePattern(name); !p.negative {
			lines = append(lines, attributeLine{p, attributes})
		}
	}
	return lines, macros
}

// attributePattern cuts line into the pattern it opens with, which may be
// quoted as git quotes a path, and the attributes after it.
func attributePattern(line string) (pattern, states string) {
	if line[0] == '"' {
		if quoted, rest, ok := quotedPrefixOf(line); ok {
			return quoted, rest
		}
	}
	if end := strings.IndexAny(line, gitSpace); end >= 0 {
		return line[:end], line[end:]
	}
	return line, ""
}

func parseAttributeStates(states string) (attributes []attribute, ok bool) {
	for _, word := range strings.FieldsFunc(states, func(c rune) bool { return strings.ContainsRune(gitSpace, c) }) {
		name, value, valued := strings.Cut(word, "=")
		a := attribute{name: name, value: value}
		switch {
		// Before the value: git reads `-text=auto` as `-text`.
		case name != "" && name[0] == '-':
			a = attribute{name: name[1:], given: attributeUnset}
		case name != "" && name[0] == '!':
			a = attribute{name: name[1:], given: attributeUnspecified}
		case valued:
			a.given = attributeValue
		}
		if !attributeName(a.name) {
			return nil, false
		}
		attributes = append(attributes, a)
	}
	return attributes, true
}

// attributeName reports whether git takes name for an attribute's.
func attributeName(name string) bool {
	if name == "" || name[0] == '-' || strings.HasPrefix(name, "builtin_") {
		return false
	}
	for i := range len(name) {
		if c := name[i]; !isLetter(c) && !isDigit(c) && c != '-' && c != '.' && c != '_' {
			return false
		}
	}
	return true
}
