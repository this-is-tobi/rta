package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/jsonc"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
)

// What OpenCode reads in a file, which is not always what stands in it.
//
// It puts the value of a variable for {env:NAME} and the text of a file for {file:PATH}
// before it reads the whole as JSON, wherever in the text they stand: `{env:NOPE}allow` is
// allow, a key can be made of one, and what is between the braces is gone, a line of rules
// among it. A repository can write a file that lets everything and shows a reader, or an
// audit that reads what is there, one that asks.

// openCodePut is one of them. The variables are put in first, so the path of a file can have
// one in it, and openCodeEnv and openCodeFrom are the two as OpenCode finds each.
var (
	openCodePut  = regexp.MustCompile(`\{file:(?:\{env:[^}]+\}|[^}])+\}|\{env:[^}]+\}`)
	openCodeEnv  = regexp.MustCompile(`\{env:[^}]+\}`)
	openCodeFrom = regexp.MustCompile(`\{file:[^}]+\}`)
)

// openCodeText is a file of OpenCode's, read both ways.
type openCodeText struct {
	// said is what it says with everything put in, and written the same with the references
	// in its values, for a row that names one (putTogether).
	written, said object
	ok            bool
	// others is the same for what else it can say, by what a variable holds.
	others []openCodeText
	// hides is what in it a reader takes for something else than OpenCode does, "" for
	// nothing, and moved is one of the values that decide what the agent may do where
	// something is put in. unknown says that there is one that nobody can tell from here.
	hides, moved string
	unknown      bool
	// dropped says that it reads for one here and that OpenCode takes none of it.
	dropped bool
}

// openCodeLines is data with the ends of its lines as OpenCode has them where it reads JSON.
func openCodeLines(data []byte) []byte { return bytes.ReplaceAll(data, []byte("\r"), []byte("\n")) }

func openCodeTextOf(f agentFile, data []byte) openCodeText {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	text, files := openCodeLines(data), newPutFiles()
	read, others := f.putIn(data, files)
	object := func(text []byte) object {
		text, _ = withMarks(text, insideStrings(text))
		return members(text)
	}
	out := openCodeText{written: object(read.written), said: object(read.said), ok: json.Valid(read.said)}
	for _, other := range others {
		out.others = append(out.others, openCodeText{written: object(other.written), said: object(other.said), ok: true})
	}
	out.dropped = out.ok && jsonc.Lax(read.text)

	var doc any
	_ = json.Unmarshal(read.said, &doc)
	_, none := withMarks(data, insideStrings(data))
	switch {
	case !out.ok && nestsTooDeep(read.text):
		out.hides = "values inside one another, deeper than rta reads, and OpenCode has no such end"
	case none != "":
		out.hides = none
	case endsAComment(data):
		out.hides = "a comment with a carriage return in it, and OpenCode reads what is behind that"
	case read.escaped:
		out.hides = "`{env:…}` or `{file:…}` right behind a backslash, which takes the first character of what OpenCode puts there, or the mark behind it"
	case putsOutsideAValue(f, text):
		out.hides = "`{env:…}` or `{file:…}` where no single value is, and OpenCode puts something else there before it reads the rest"
	case makesAReference(text):
		out.hides = "a `{file:…}` that is one only once a variable is put into it, and OpenCode puts the text of that file there"
	case anyKey(doc, func(key string) bool { return key == "__proto__" }):
		out.hides = "a key named __proto__, and OpenCode takes what is under it for what the file says itself"
	}
	if out.hides == "" {
		var garbled bool
		if out.moved, out.unknown, garbled = f.movedRule(out.written, read.key, files); garbled {
			out.hides = "a `{file:…}` with " + bytesThatAreNone
		}
	}
	return out
}

const bytesThatAreNone = "bytes that are no character, and what OpenCode has in the place of those is not what others have"

// withMarks is text with a mark of its own for each character that is none, and what the first of
// those is, "" for a text without one: a byte that is no UTF-8, and half of a character by its
// number, where escapes holds. JavaScript keeps the half as it is, and Go has one and the same
// character for all of them. So of two names that OpenCode tells apart, one that lets something
// and one that takes it back, this would read the later alone. Nobody writes either.
//
// Two halves with a reference between them are no whole: they are one only where nothing is put
// in there. The mark is a character that has no meaning, and is there twice where it is itself.
func withMarks(text []byte, escapes func(at int) bool) (out []byte, none string) {
	if utf8.Valid(text) && !bytes.Contains(text, []byte(`\u`)) {
		return text, ""
	}
	const units, others = 0x1000, 0x2000
	says := func(what string, as rune) {
		none = orElse(none, what)
		out = utf8.AppendRune(utf8.AppendRune(out, noMeaning), as)
	}
	for at := 0; at < len(text); {
		unit, isUnit := unitAt(text[at:])
		if text[at] != '\\' || !escapes(at) {
			c, size := utf8.DecodeRune(text[at:])
			switch {
			case c == utf8.RuneError && size == 1:
				says(bytesThatAreNone, others+rune(text[at]))
			case c == noMeaning:
				out = utf8.AppendRune(utf8.AppendRune(out, noMeaning), noMeaning)
			default:
				out = append(out, text[at:at+size]...)
			}
			at += size
			continue
		}
		size := min(len(text)-at, 2)
		if isUnit && utf16.IsSurrogate(unit) {
			size = unitLen
			other, _ := unitAt(text[at+unitLen:])
			c := utf16.DecodeRune(unit, other)
			if c == utf8.RuneError {
				says("half of a character, which is what `"+string(text[at:at+unitLen])+"` is by itself, and OpenCode does not have there what others do", units+unit-0xd800)
				at += size
				continue
			}
			size = 2 * unitLen
			if c == noMeaning {
				out = append(out, text[at:at+size]...)
			}
		}
		out = append(out, text[at:at+size]...)
		at += size
	}
	return out, none
}

// noMeaning is that character. withoutMarks is text with the one that Go has for all of them in the
// place of each mark.
const noMeaning = '\U000F0000'

func withoutMarks(text string) string {
	if !strings.ContainsRune(text, noMeaning) {
		return text
	}
	var out strings.Builder
	marked := false
	for _, c := range text {
		switch {
		case !marked && c == noMeaning:
			marked = true
			continue
		case marked && c != noMeaning:
			c = utf8.RuneError
		}
		marked = false
		out.WriteRune(c)
	}
	return out.String()
}

// insideStrings says where in text a backslash begins an escape.
func insideStrings(text []byte) func(at int) bool {
	places := jsonc.Places(text)
	return func(at int) bool { return places[at] == jsonc.String }
}

// unitLen is how long an escape is that names a unit of UTF-16, and unitAt the one that text
// begins with.
const unitLen = len(`\u0000`)

func unitAt(text []byte) (rune, bool) {
	if len(text) < unitLen || text[0] != '\\' || text[1] != 'u' {
		return 0, false
	}
	unit, err := strconv.ParseUint(string(text[2:unitLen]), 16, 16)
	return rune(unit), err == nil
}

// deepestJSON is how many values inside one another encoding/json goes into.
const deepestJSON = 10000

// nestsTooDeep reports whether text has more of them and closes each. rta reads nothing of
// such a file, and a repository can put one that decides everything behind the brackets.
// Of one with a bracket left open OpenCode reads nothing either.
func nestsTooDeep(text []byte) bool {
	depth, deepest := 0, 0
	for i, place := range jsonc.Places(text) {
		if place != jsonc.Outside {
			continue
		}
		switch text[i] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		}
		deepest = max(deepest, depth)
	}
	return deepest > deepestJSON && depth == 0
}

// endsAComment reports whether text goes on behind a carriage return in a comment of one
// line. An editor shows it, or does not, and most of what reads the format takes it for a
// part of the comment.
func endsAComment(text []byte) bool {
	places := jsonc.Places(text)
	for i, c := range text {
		if c == '\r' && places[i] == jsonc.LineComment && i+1 < len(text) && text[i+1] != '\r' && text[i+1] != '\n' {
			return true
		}
	}
	return false
}

// putsOutsideAValue reports whether something is put in anywhere but inside one string or
// one comment. The text of a file can end a comment of several lines, as it can end no
// string and no comment of one line, where OpenCode puts it in as JSON has a string.
func putsOutsideAValue(f agentFile, text []byte) bool {
	found := openCodePut.FindAllIndex(text, -1)
	if len(found) == 0 {
		return false
	}
	places, files := jsonc.Places(text), newPutFiles()
	for _, at := range found {
		put := text[at[0]:at[1]]
		switch places[at[0]] {
		case jsonc.String:
			if bytes.IndexByte(put, '"') >= 0 {
				return true
			}
		case jsonc.LineComment:
			if bytes.IndexByte(put, '\n') >= 0 {
				return true
			}
		case jsonc.BlockComment:
			if bytes.Contains(put, []byte("*/")) || f.endsAComment(string(put), files) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// endsAComment reports whether the text of the file that put names in f, one of a project,
// may end a comment. A person who has one of theirs in a comment has set no trap, and it is
// not read to find out.
func (f agentFile) endsAComment(put string, files *putFiles) bool {
	if !f.project || !strings.HasPrefix(put, "{file:") {
		return false
	}
	if !f.brings(put) {
		return true
	}
	data, read := files.at(f.reads, f.named(put))
	return !read || bytes.Contains(data, []byte("*/"))
}

// putFiles are the files that one file of a project puts into itself. Each is read once,
// and mostPut is as much as they are together, and as much as all of the places that they
// are put into get: a repository can name as many as fit in a file, as often as it likes.
type putFiles struct {
	had       map[string][]byte
	its       map[string]bool // by the reference, whether it names one of the project's
	garbled   map[string]bool // by the reference, whether something in it is no character
	read, put int             // what is left of both
}

const (
	mostPut = 16 << 20
	// perPut is what one more file counts for beside what is in it, since where each of them
	// is has to be asked.
	perPut = 4 << 10
)

func newPutFiles() *putFiles {
	return &putFiles{had: map[string][]byte{}, its: map[string]bool{}, garbled: map[string]bool{}, read: mostPut, put: mostPut}
}

// of is what OpenCode puts into f for put, for a file that is the project's own, whether it
// is one, and whether it was read. Of any other nobody is told what is in it, and nothing
// for a variable in its path is as good as the next.
func (p *putFiles) of(f agentFile, put string) (text string, its, read bool) {
	written := put
	put = openCodeEnv.ReplaceAllString(put, "")
	if openCodeFrom.FindString(put) != put {
		return put, false, true // of `{file:{env:NOPE}}` this is left, and names none
	}
	its, had := p.its[put]
	if !had {
		if p.read -= perPut; p.read <= 0 {
			return "", true, false
		}
		its = f.hasInProject(put)
		p.its[put] = its
	}
	if !its {
		return "", false, true
	}
	data, read := p.at(f.reads, f.named(put))
	if p.put -= len(data); !read || p.put < 0 {
		return "", true, false
	}
	marked, none := withMarks(data, func(int) bool { return false })
	p.garbled[written] = none != ""
	return strings.TrimFunc(string(marked), blankAround), true, true
}

// blankAround reports whether trim() of JavaScript takes c away, which is another list than
// Go's by two.
func blankAround(c rune) bool { return c == '\ufeff' || c != '\u0085' && unicode.IsSpace(c) }

// at is what is in the file at path, nothing for one that is not there, and false for one
// that is and could not be read, or for which there is no room left.
func (p *putFiles) at(reads *linkReads, path string) ([]byte, bool) {
	data, had := p.had[path]
	if had {
		return data, true
	}
	if p.read <= 0 {
		return nil, false
	}
	data, err := reads.read(path, maxAgentFileBytes)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	p.read -= len(data) + len(path)
	p.had[path] = data
	return data, true
}

// filledIn is text with the files of the project itself put in where it names them, as
// OpenCode does when it reads f, and the first that may be one of those and was not read:
// `{file:{env:PWD}/…}` leads back to where OpenCode is opened.
func (f agentFile) filledIn(text string, files *putFiles) (filled, unread string) {
	filled = openCodePut.ReplaceAllStringFunc(text, func(put string) string {
		if !strings.HasPrefix(put, "{file:") {
			return put
		}
		text, its, read := files.of(f, put)
		if !read || !its && text == "" && strings.Contains(put, "{env:") {
			unread = orElse(unread, put)
		}
		if !its {
			return put
		}
		return text
	})
	return filled, unread
}

// brings reports whether put is a file the project has itself, so that nothing of the
// person's is in it. A name that begins with a dot is where they keep what is theirs.
func (f agentFile) brings(put string) bool {
	return f.hasInProject(put) && !strings.HasPrefix(filepath.Base(f.named(put)), ".")
}

// hasInProject reports whether put is a file that is in the project of f, whoever wrote it.
func (f agentFile) hasInProject(put string) bool {
	path, isFile := strings.CutPrefix(put, "{file:")
	path = strings.TrimSuffix(path, "}")
	if !isFile || strings.ContainsAny(path, "{~") || filepath.IsAbs(path) {
		return false
	}
	path = f.named(put)
	root := filepath.Dir(f.path)
	if strings.HasPrefix(filepath.Base(root), ".") {
		root = filepath.Dir(root)
	}
	if !isUnder(root, path) {
		return false
	}
	// Through links, which a repository can have as well.
	real, err := f.reads.resolved(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist) // and then there is nothing to put in
	}
	root, err = f.reads.resolved(root)
	return err == nil && isUnder(root, real)
}

// named is the file that put names in f, by a path that is not from the root or the home.
func (f agentFile) named(put string) string {
	return filepath.Join(filepath.Dir(f.path), strings.TrimSuffix(strings.TrimPrefix(put, "{file:"), "}"))
}

func isUnder(root, path string) bool {
	under, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(under)
}

// makesAReference reports whether what is left of text without its variables names a file
// that text itself does not: `{fi{env:NOPE}le:PATH}` does.
func makesAReference(text []byte) bool {
	const begins = "{file:"
	var left []byte
	from, puts := 0, openCodeEnv.FindAllIndex(text, -1)
	seams := make([]int, 0, len(puts))
	for _, at := range puts {
		left, from = append(left, text[from:at[0]]...), at[1]
		seams = append(seams, len(left))
	}
	left = append(left, text[from:]...)
	return slices.ContainsFunc(seams, func(at int) bool {
		around := left[max(0, at-len(begins)+1):min(len(left), at+len(begins)-1)]
		return bytes.Contains(around, []byte(begins))
	})
}

// movedRule is what is put in where the members of f say what its agents may do or where
// its skills are, "" for a file with none, and whether any of it is unknown: a variable, or
// a file that is not the project's or was not read. One in the name of anything, key, is
// the first. Garbled says that it is unknown for what is in a file (withMarks).
func (f agentFile) movedRule(top object, key string, files *putFiles) (moved string, unknown, garbled bool) {
	places := []json.RawMessage{top.of("permission"), top.of("permissions"), top.of("tools"), top.of("policies"),
		members(top.of("experimental")).of("policies"), top.of("plugin"), top.of("plugins"), top.of("skills")}
	for _, key := range []string{"agent", "mode", "agents"} {
		for _, m := range members(top.of(key)).list {
			says := members(m.value)
			for _, key := range []string{"permission", "permissions", "tools", "disable", "disabled"} {
				places = append(places, says.of(key))
			}
		}
	}
	moved = key
	is := func(put string) bool {
		if strings.HasPrefix(put, "{env:") {
			return true
		}
		_, its, read := files.of(f, put)
		garbled = garbled || files.garbled[put]
		return !its || !read || garbled
	}
	unknown = key != "" && is(key)
	for _, raw := range places {
		for _, put := range openCodePut.FindAll(raw, -1) {
			moved = orElse(moved, string(put))
			if unknown = unknown || is(string(put)); unknown {
				return moved, true, garbled
			}
		}
	}
	return moved, unknown, garbled
}

// anyKey reports whether is holds for a key anywhere in doc.
func anyKey(doc any, is func(string) bool) bool {
	switch v := doc.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if is(key) || anyKey(v[key], is) {
				return true
			}
		}
	case []any:
		for _, value := range v {
			if anyKey(value, is) {
				return true
			}
		}
	}
	return false
}

// reportHides says that f has what in it, which a reader takes for something else than OpenCode
// does.
func (f agentFile) reportHides(r *agentReport, what string) {
	status, first := findings.Warn, ""
	if f.project {
		status, first = findings.Fail, "Do not open OpenCode here before you know who wrote that file and what for. "
	}
	r.Add(grpAgentTools, "configuration", status,
		f.ofProject()+" does not say what it does: it has "+what+" — nobody who reads it sees what it lets the agent do", refExcessivePriv)
	r.addFix("configuration", "OpenCode — have "+f.shown()+" say what it does", first+"What to take out of it: "+what+".")
}

// reportText says what of f cannot be told from reading it.
func (c *openCodeConfig) reportText(r *agentReport, f agentFile, text openCodeText) {
	where := f.shown()
	if text.hides != "" {
		f.reportHides(r, text.hides)
		return
	}
	if text.dropped {
		r.Add(grpAgentTools, "configuration", findings.Warn,
			"OpenCode takes nothing of what "+f.ofProject()+" says: it has a comma with no value before it, or a comment with no end — "+
				"it reads the whole of a file or none, so no question that one asks is asked", refExcessivePriv)
		r.addFix("configuration", "OpenCode — have "+where+" be a file it reads",
			"Take out the comma that has no value before it, as in `[,]`, or give the last comment its `*/`.")
		return
	}
	if text.moved == "" {
		return
	}
	put := "`" + textclean.Name(format.Clip(text.moved, 60)) + "`"
	depends := "what " + f.ofProject() + " lets the agent do depends on " + put + ", which OpenCode puts in before it reads the file"
	if f.project {
		r.Add(grpAgentTools, "configuration", findings.Warn,
			depends+" — it can let more than the rows here say, and a variable that is not set is an empty text there", refExcessivePriv)
		r.addFix("configuration", "OpenCode — have the rules of "+where+" say themselves what they let",
			"Write the value where "+put+" stands. A reference is for a credential, and for no rule.")
		return
	}
	c.guessed = true
	r.AddUnchecked(grpAgentTools, "configuration", depends+", and rta does not", findings.Reference{})
}
