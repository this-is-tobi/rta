// Package yamlguard refuses a YAML document that would cost far more to parse
// or to decode than it costs to store.
//
// Three files rta reads are written by somebody other than the person running
// it, and every one of them is decoded before anything about it is trusted:
// the config file (shared between operators and machines), the team policy
// file (found by walking up to 64 parent directories, so a cloned repository
// can ship one), and a plugin index's manifests (cloned from a repository
// somebody else merges to, and re-read on every search). A guard that lived in
// only one of them was the actual state of this codebase until a scan found
// the other two.
package yamlguard

import (
	"errors"
	"fmt"
	"math"

	"github.com/goccy/go-yaml/ast"
)

// ErrAnchors is what Parse returns for an anchor or an alias. Callers wrap it
// in their own *view.Error so the message names the file the reader can actually
// go and fix — a policy file and a manifest are read by different people.
var ErrAnchors = errors.New(
	"uses a YAML anchor or alias (&name / *name), which this file does not support")

// Parse is the syntax tree of a document that is not refused: the body of the
// one in the file that says something, and nil when none does.
//
// A second one that does is refused too. The files this guards are one document
// each, so what follows it would be read by nobody and dropped without a word,
// and the file goes on looking as if it said both: in a policy, a limit that
// holds nothing.
//
// It is refused when it would cost far more to read than it does to store: when
// parsing alone would make gigabytes of it (see weigh.go), and when it uses a
// YAML anchor or alias (&name / *name), before a decoder ever gets to substitute
// one.
//
// None of the files this guards has a legitimate use for either: they are
// flat, known sets of fields, none of which benefit from YAML's own
// value-reuse syntax. What anchors enable instead is a "billion laughs" bomb —
// a handful of nested anchor/alias pairs, each fanning out 10x into the next,
// expands a few hundred bytes of syntactically valid YAML into 10^9+ decoded
// values, exhausting memory. Measured against this repository's own Ceiling
// struct rather than assumed: 510 bytes of policy file cost 37.8 seconds and
// 34.7 GB of allocation before the decoder gave up on a type mismatch. The
// type error arrives *after* the memory is committed, so a mismatched shape is
// not a defense.
//
// Rather than pick a "safe" nesting depth or alias count a cleverer bomb could
// still clear, this refuses the syntax outright — checked by parsing alone,
// never decoding: an AliasNode holds the name it references, not a dereferenced
// copy of the anchor's subtree, so once the text has been judged fit to parse,
// walking the tree costs what parsing it already did, before anything is
// substituted.
//
// It is not a substitute for a size cap: 510 bytes was enough, so a cap on the
// file bounds the parse and this bounds the expansion, and the two are not
// interchangeable.
func Parse(data []byte) (ast.Node, error) {
	// Documents are counted before the parse, where one that is refused has cost
	// its tokens and no trees.
	file, err := parse(data, maxTokens, maxDocuments)
	if err != nil {
		return nil, err
	}
	if anchored(file) {
		return nil, ErrAnchors
	}
	return only(file)
}

// only is the body of the one document of file that has one.
func only(file *ast.File) (ast.Node, error) {
	var body ast.Node
	for _, doc := range file.Docs {
		// The parser makes a document of a directive, too.
		if _, directive := doc.Body.(*ast.DirectiveNode); doc.Body == nil || directive {
			continue
		}
		if body == nil {
			body = doc.Body
			continue
		}
		begins := doc.Start
		if begins == nil {
			begins = doc.Body.GetToken()
		}
		return nil, refusal{ErrDocuments, fmt.Sprintf("begins a second document on line %d, and rta reads one from a file; "+
			"put what both say in one, with no --- or ... line between them", begins.Position.Line)}
	}
	return body, nil
}

// Refused tells what this package will not read from what the parser could not.
func Refused(err error) bool {
	for _, refused := range []error{ErrAnchors, ErrNesting, ErrPaths, ErrLeft, ErrRuns, ErrTabs, ErrTags, ErrTokens, ErrDocuments} {
		if errors.Is(err, refused) {
			return true
		}
	}
	return false
}

// ParseWithAliases is every document of data, for a caller that takes anchors in
// them, and any number of them, and says how many words and marks they may hold.
// An alias node names what it stands for and does not hold it; what they expand
// into is that caller's to count.
func ParseWithAliases(data []byte, most int) (*ast.File, error) {
	return parse(data, most, math.MaxInt)
}

func parse(data []byte, most, documents int) (*ast.File, error) {
	judged, err := lex(data, most, documents)
	if err != nil {
		return nil, err
	}
	file, err := parseDocuments(fillIn(judged.tokens, judged.missing))
	return file, inWords(err)
}

// anchored reports whether any document of file uses an anchor or an alias.
//
// The matched node is deliberately not echoed into a message: an AnchorNode's
// own String() walks the value it anchors, and while that is bounded by what is
// actually written in the file (never a dereferenced, expanded copy), there is
// no reason to stringify attacker-controlled YAML into an error message when
// naming the rule is enough.
func anchored(file *ast.File) bool {
	v := &anchorVisitor{}
	for _, doc := range file.Docs {
		ast.Walk(v, doc)
		if v.found {
			return true
		}
	}
	return false
}

type anchorVisitor struct{ found bool }

func (v *anchorVisitor) Visit(n ast.Node) ast.Visitor {
	if v.found {
		return nil
	}
	switch n.(type) {
	case *ast.AnchorNode, *ast.AliasNode:
		v.found = true
		return nil
	}
	return v
}
