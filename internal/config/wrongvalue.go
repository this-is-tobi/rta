package config

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// wrongValue is the key whose value the decoder refused, and where the value is.
type wrongValue struct {
	Finding
	col int
}

// WrongValue is the key that stops the text from loading because its value is not
// of the kind the key takes, and false for text that stops on no value: one that
// loads, and one that is not YAML, which has no keys to name.
func WrongValue(data []byte) (Finding, bool) {
	body, err := yamlguard.Parse(trimBOM(data))
	if err != nil || body == nil {
		return Finding{}, false
	}
	w, found := findWrongValue(body)
	return w.Finding, found
}

// refuseWrongValue is what the loader says of a file the decoder refused: the
// file, the spot, the key, what the file holds there and what the key takes. The
// decoder's own sentence is about Go types and names no key.
func refuseWrongValue(path string, body ast.Node) error {
	w, found := findWrongValue(body)
	if !found {
		// Not reached while both ask one decoder, and a file that does not load is
		// not to be passed for one that does if they ever part.
		return view.Errorf("config.invalid", "parsing %s: a value in it is not of the kind its key takes", path).
			WithHint(schemaHint)
	}
	return view.Errorf("config.invalid", "parsing %s: [%d:%d] %s", path, w.Line, w.col, strings.TrimSpace(w.Key+" "+w.Reason)).
		WithHint(w.Hint)
}

const schemaHint = "`rta config schema` lists every key and what it takes"

// findWrongValue is the deepest value in the file's order that the decoder
// refuses.
//
// **Asked of the decoder, one value at a time, and never judged here.** What it
// takes is wider than what the schema says — a count in quotes and a decimal both
// load where a whole number belongs — so a second opinion would name a value that
// loads, in a file that has another mistake in it. The types say where to look, the
// schema only says what the key takes, and a key added to either is told of from
// then on with nothing to remember here.
//
// It runs on a file that was refused and on no other, so reading the config costs
// nothing for it.
func findWrongValue(body ast.Node) (wrongValue, bool) {
	schema := Schema()
	defs, _ := schema["$defs"].(map[string]any)
	return keyTypes{defs}.find(place{node: body, holds: reflect.TypeOf(Config{}), says: schema})
}

// place is one value of the file: where it is, the Go type it is read into, what
// the schema says of it, and what the nearest key with a description is for.
type place struct {
	node  ast.Node
	key   string
	holds reflect.Type
	says  map[string]any
	about string
	depth int
}

// maxSought is how many levels down a value is looked for. The keys rta knows end
// well above it, and what is under a plugin's own goes as deep as whoever wrote the
// file likes, each level of it decoded once more on the way to the next.
const maxSought = 12

// keyTypes reads the config's own schema (Schema), whose definitions it holds.
type keyTypes struct{ defs map[string]any }

func (k keyTypes) find(p place) (wrongValue, bool) {
	// A figure that may be left out is a pointer, and a decoder handed the address of
	// one takes anything.
	if p.holds.Kind() == reflect.Pointer {
		p.holds = p.holds.Elem()
	}
	if yamlguard.NodeToValue(p.node, reflect.New(p.holds).Interface()) == nil {
		return wrongValue{}, false
	}
	p.says = k.resolved(p.says)
	if about, _ := p.says["description"].(string); about != "" && p.key != "" {
		p.about = about
	}
	if p.depth < maxSought {
		for _, inside := range k.inside(p) {
			if w, found := k.find(inside); found {
				return w, true
			}
		}
	}
	return k.describe(p), true
}

// inside are the values in a value of the right shape, and none for one of
// another shape, which is itself the mistake.
func (k keyTypes) inside(p place) []place {
	holds := p.holds
	if holds == reflect.TypeOf(ProfileDashboard{}) {
		if !isMapping(p.node) {
			return nil
		}
		holds, p.says = reflect.TypeOf(View{}), k.block(p.says)
	}
	var out []place
	add := func(node ast.Node, key string, t reflect.Type, says map[string]any) {
		out = append(out, place{node: node, key: key, holds: t, says: says, about: p.about, depth: p.depth + 1})
	}
	for _, pair := range mappingPairs(p.node) {
		name := keyText(pair)
		if pair.Key.IsMergeKey() {
			add(pair.Value, joinKey(p.key, name), holds, p.says)
			continue
		}
		switch holds.Kind() {
		case reflect.Struct:
			for field, t := range yamlFields(holds) {
				if field == name {
					add(pair.Value, joinKey(p.key, name), t, entry(p.says, name))
				}
			}
		case reflect.Map:
			add(pair.Value, joinKey(p.key, pathPart(name)), holds.Elem(), entry(p.says, name))
		case reflect.Interface:
			add(pair.Value, joinKey(p.key, pathPart(name)), holds, nil)
		}
	}
	if list, ok := p.node.(*ast.SequenceNode); ok && (holds.Kind() == reflect.Slice || holds.Kind() == reflect.Interface) {
		each, items := holds, map[string]any(nil)
		if holds.Kind() == reflect.Slice {
			each = holds.Elem()
			items, _ = p.says["items"].(map[string]any)
		}
		for i, item := range list.Values {
			add(item, fmt.Sprintf("%s[%d]", p.key, i), each, items)
		}
	}
	return out
}

func joinKey(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func (k keyTypes) describe(p place) wrongValue {
	at := p.node.GetToken().Position
	w := wrongValue{Finding: Finding{Key: p.key, Line: at.Line}, col: at.Column}
	holds := describeValue(p.node)
	if _, list := p.node.(*ast.SequenceNode); list && p.holds == reflect.TypeOf(ProfileDashboard{}) {
		holds = "a list of something other than names"
	}
	if _, tagged := p.node.(*ast.TagNode); !tagged && p.holds.Kind() == reflect.Int {
		// The parser reads no number from one an int cannot hold, so it is told from
		// a word by what it spells.
		if _, err := strconv.Atoi(p.node.GetToken().Value); errors.Is(err, strconv.ErrRange) {
			holds = "a number too large"
		}
	}
	w.Reason = "is " + holds + ", and takes " + k.takes(p.holds, p.says)
	if p.key == "" {
		w.Reason = "the file " + w.Reason
	}
	w.Hint = schemaHint
	switch text := isText(p.node); {
	// The commonest way a block ends up as text, and the parser does not see it.
	case text && takesBlock(p):
		w.Hint = "write each key on a line of its own, indented under the key it belongs to, with a space after its " +
			"colon — `output: json` and not `output:json`; " + schemaHint
	case p.about != "":
		w.Hint = firstSentence(p.about) + " — " + schemaHint
	}
	return w
}

func isText(n ast.Node) bool {
	_, text := n.(*ast.StringNode)
	return text
}

func takesBlock(p place) bool {
	return p.holds.Kind() == reflect.Map || p.holds.Kind() == reflect.Struct && p.holds != reflect.TypeOf(ProfileDashboard{})
}

// firstSentence is a description without what follows its first sentence: they are
// written for an editor's pane, and a hint is one line.
func firstSentence(about string) string {
	for i := 0; i+2 < len(about); i++ {
		if about[i] == '.' && about[i+1] == ' ' && about[i+2] >= 'A' && about[i+2] <= 'Z' {
			return about[:i]
		}
	}
	return strings.TrimSuffix(about, ".")
}

// resolved is what a schema that refers to a definition refers to, and any other
// itself.
func (k keyTypes) resolved(s map[string]any) map[string]any {
	ref, _ := s["$ref"].(string)
	if def, ok := k.defs[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any); ok {
		return def
	}
	return s
}

// entry is what the schema says of one key in a block: by its name, or what it
// says of every key of a block whose names are the person's own.
func entry(block map[string]any, name string) map[string]any {
	properties, _ := block["properties"].(map[string]any)
	if named, ok := properties[name].(map[string]any); ok {
		return named
	}
	each, _ := block["additionalProperties"].(map[string]any)
	return each
}

// block is the one of a key's alternatives that is a block of keys.
func (k keyTypes) block(s map[string]any) map[string]any {
	alternatives, _ := s["oneOf"].([]any)
	for _, a := range alternatives {
		if one, _ := a.(map[string]any); k.resolved(one)["type"] == "object" {
			return k.resolved(one)
		}
	}
	return s
}

// takes is what a key takes, in the words of a person who has to write it.
func (k keyTypes) takes(t reflect.Type, s map[string]any) string {
	s = k.resolved(s)
	if t == reflect.TypeOf(ProfileDashboard{}) {
		return "the name of a view, a list of names or " + k.takes(reflect.TypeOf(View{}), k.block(s))
	}
	if words := wordsOf(s["enum"]); len(words) > 1 {
		return "one of " + format.Or(words)
	} else if len(words) == 1 {
		return "only " + words[0]
	}
	switch t.Kind() {
	case reflect.Struct:
		return "a block of keys: " + strings.Join(keysOf(t), ", ")
	case reflect.Map:
		if names, _ := s["propertyNames"].(map[string]any); names != nil {
			if words := wordsOf(names["enum"]); len(words) > 0 {
				return "a block of keys: " + strings.Join(words, ", ")
			}
		}
		if each := t.Elem().Kind(); each == reflect.Struct || each == reflect.Map {
			return "a block of names, each with a block of keys under it"
		}
		return "a block of keys, each with its value"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Struct {
			return "a list, each entry " + k.takes(t.Elem(), nil)
		}
		return "a list, written as [one, two]"
	case reflect.Int:
		return "a whole number" + bounds(s)
	case reflect.Float64:
		return "a number" + bounds(s)
	case reflect.Bool:
		return "true or false"
	case reflect.String:
		return "text"
	}
	return "a value with no ! tag in it"
}

// bounds is the range a number is held to, as far as the schema states one.
func bounds(s map[string]any) string {
	least, from := s["minimum"].(int)
	most, to := s["maximum"].(int)
	switch {
	case from && to:
		return fmt.Sprintf(" from %d to %d", least, most)
	case from:
		return fmt.Sprintf(" from %d up", least)
	}
	return ""
}

func wordsOf(enum any) []string {
	var words []string
	switch list := enum.(type) {
	case []string:
		return list
	case []any:
		for _, one := range list {
			words = append(words, fmt.Sprint(one))
		}
	}
	return words
}

// mappingPairs are the pairs of a YAML mapping in the order it states them, and
// none for anything that is not one.
func mappingPairs(n ast.Node) []*ast.MappingValueNode {
	switch v := n.(type) {
	case *ast.MappingNode:
		return v.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{v}
	}
	return nil
}

func isMapping(n ast.Node) bool {
	switch n.(type) {
	case *ast.MappingNode, *ast.MappingValueNode:
		return true
	}
	return false
}

func keyText(pair *ast.MappingValueNode) string { return pair.Key.GetToken().Value }

// pathPart is a name as it stands in a dotted path a person would look a key up
// by: as it is when it can be a heading, and quoted when it holds what a path
// could not show, a line break or an escape sequence.
func pathPart(name string) string {
	if ValidSectionName(name) {
		return name
	}
	return strconv.Quote(name)
}

// describeValue is what a YAML value is, in the words a person who wrote it would
// use.
func describeValue(n ast.Node) string {
	switch n.(type) {
	case *ast.SequenceNode:
		return "a list"
	case *ast.MappingNode, *ast.MappingValueNode:
		return "a block of keys"
	case *ast.IntegerNode, *ast.FloatNode, *ast.InfinityNode, *ast.NanNode:
		return "a number"
	case *ast.BoolNode:
		return "true or false"
	case *ast.StringNode:
		return "text"
	case *ast.LiteralNode:
		return "a block of text"
	case *ast.TagNode:
		return "a value with a ! tag"
	case *ast.NullNode:
		return "empty"
	}
	return "not a plain value"
}
