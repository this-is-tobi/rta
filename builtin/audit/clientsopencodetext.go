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
	"strings"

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
	// written is what stands in it, and said what is left with no variable set and no file
	// to be read, which is as much as the file says by itself.
	written, said object
	ok            bool
	// hides is what in it a reader takes for something else than OpenCode does, "" for
	// nothing, and moved is one of the values that decide what the agent may do where
	// something is put in.
	hides, moved string
	// dropped says that it reads for one here and that OpenCode takes none of it.
	dropped bool
}

func openCodeTextOf(f agentFile, data []byte) openCodeText {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	text := bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	written := jsonc.Strip(text)
	said := written
	left := openCodeFrom.ReplaceAll(openCodeEnv.ReplaceAll(text, nil), nil)
	if put := jsonc.Strip(left); json.Valid(put) {
		said = put
	}
	out := openCodeText{written: members(written), said: members(said), ok: json.Valid(said)}
	out.dropped = out.ok && jsonc.Lax(left)

	var doc any
	_ = json.Unmarshal(said, &doc)
	switch {
	case !out.ok && nestsTooDeep(left):
		out.hides = "values inside one another, deeper than rta reads, and OpenCode has no such end"
	case endsAComment(data):
		out.hides = "a comment with a carriage return in it, and OpenCode reads what is behind that"
	case putsOutsideAValue(f, text):
		out.hides = "`{env:…}` or `{file:…}` where no single value is, and OpenCode puts something else there before it reads the rest"
	case makesAReference(text):
		out.hides = "a `{file:…}` that is one only once a variable is put into it, and OpenCode puts the text of that file there"
	case anyKey(doc, func(key string) bool { return key == "__proto__" }):
		out.hides = "a key named __proto__, and OpenCode takes what is under it for what the file says itself"
	}
	if out.hides == "" {
		out.moved = movedRule(out.written, written)
	}
	return out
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
	data, read := files.at(f.named(put))
	return !read || bytes.Contains(data, []byte("*/"))
}

// putFiles are the files that one file of a project puts into itself. Each is read once,
// and mostPut is as much as they are together, and as much as all of the places that they
// are put into get: a repository can name as many as fit in a file, as often as it likes.
type putFiles struct {
	had       map[string][]byte
	read, put int // what is left of both
}

const mostPut = 16 << 20

func newPutFiles() *putFiles {
	return &putFiles{had: map[string][]byte{}, read: mostPut, put: mostPut}
}

// at is what is in the file at path, nothing for one that is not there, and false for one
// that is and could not be read, or for which there is no room left.
func (p *putFiles) at(path string) ([]byte, bool) {
	data, had := p.had[path]
	if had {
		return data, true
	}
	if p.read <= 0 {
		return nil, false
	}
	data, err := localRead(path, maxAgentFileBytes)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	p.read -= len(data) + len(path)
	p.had[path] = data
	return data, true
}

// filledIn is text with the files of the project itself put in where it names them, as
// OpenCode does when it reads f, and the first of them that could not be read.
func (f agentFile) filledIn(text string, files *putFiles) (filled, unread string) {
	filled = openCodePut.ReplaceAllStringFunc(text, func(put string) string {
		if !f.hasInProject(put) {
			return put
		}
		data, read := files.at(f.named(put))
		if files.put -= len(data); !read || files.put < 0 {
			unread = orElse(unread, put)
			return ""
		}
		return strings.TrimSpace(string(data))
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
	real, err := localPath(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist) // and then there is nothing to put in
	}
	root, err = localPath(root)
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

// movedRule is what is put in where the members of a file say what its agents may do or
// where its skills are, or in the name of anything, "" for a file with none.
func movedRule(top object, text []byte) string {
	put := func(raw []byte) string { return string(openCodePut.Find(raw)) }
	if put(text) == "" {
		return ""
	}
	var doc any
	_ = json.Unmarshal(text, &doc)
	key := ""
	if anyKey(doc, func(name string) bool { key = put([]byte(name)); return key != "" }) {
		return key
	}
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
	for _, raw := range places {
		if found := put(raw); found != "" {
			return found
		}
	}
	return ""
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

// reportText says what of f cannot be told from reading it.
func (c *openCodeConfig) reportText(r *agentReport, f agentFile, text openCodeText) {
	where := f.shown()
	if text.hides != "" {
		status, first := findings.Warn, ""
		if f.project {
			status, first = findings.Fail, "Do not open OpenCode here before you know who wrote that file and what for. "
		}
		r.Add(grpAgentTools, "configuration", status,
			f.ofProject()+" does not say what it does: it has "+text.hides+" — nobody who reads it sees what it lets the agent do", refExcessivePriv)
		r.addFix("configuration", "OpenCode — have "+where+" say what it does", first+"What to take out of it: "+text.hides+".")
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
