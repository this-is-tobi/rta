package config

import (
	"fmt"
	"iter"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/goccy/go-yaml/ast"

	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/yamlguard"
)

// Finding is one key in the config file that rta does not read.
//
// The decoder drops a key it has no field for without a word, so `oputput:
// json` is a valid file that sets nothing and `rta doctor` used to call it ok.
// Naming it is the whole job: the operator's file looks right to them, and a
// setting that silently does nothing is the failure a typo is.
type Finding struct {
	// File is the file the key is in: the config file or one of its drop-ins.
	// Empty for a finding of text that is not on disk yet (CheckText).
	File string
	// Key is the dotted path as `rta config get` spells it: dashboard.colums.
	Key string
	// Line is where the key is written, counted from 1.
	Line   int
	Reason string
	Hint   string
}

func (f Finding) String() string {
	where := f.Key
	if f.Line > 0 {
		where = fmt.Sprintf("%s (line %d)", f.Key, f.Line)
	}
	if f.Hint == "" {
		return where + ": " + f.Reason
	}
	return fmt.Sprintf("%s: %s (%s)", where, f.Reason, f.Hint)
}

// Check reads the config file and its drop-ins as they are now and reports the
// keys in them that rta ignores, file by file and in the order each file has
// them. A file that does not exist has none, and a set that does not parse has
// none either: LoadFile names that fault with the parser's own line, and
// listing every key of files nothing could read would be noise beside it.
func Check() ([]Finding, error) {
	r, err := Read()
	if err != nil {
		return nil, err
	}
	return r.Check(), nil
}

// Check is Check of the files this reading read, from the text it holds:
// nothing is read again. A reading that failed has none.
func (r Reading) Check() []Finding {
	if r.s == nil {
		return nil
	}
	var found []Finding
	for _, l := range r.s.layers {
		for _, f := range CheckText(l.text) {
			f.File = l.path
			found = append(found, f)
		}
	}
	return found
}

// CheckText is Check over text already in hand: what `rta config edit` holds
// before it has put anything on disk.
//
// Two blocks are left to the readers that already answer for them: profiles,
// whose loader names an unknown key (Profile.UnknownKeys), and theme — the top-level block and each
// profile's own, whose slots the palette reports one by one. Naming them here as
// well would say each of those twice in `rta doctor`.
// What is checked is everything else — the top level, the dashboard, its tiles,
// each role — and the shape of a plugins: section, whose own keys are what each
// plugin declares and so are internal/pluginconf's to judge.
func CheckText(data []byte) []Finding {
	body, err := yamlguard.Parse(trimBOM(data))
	if err != nil {
		return nil
	}
	var found []Finding
	walkShape(body, fileShape(), "", &found)
	sort.SliceStable(found, func(i, j int) bool { return found[i].Line < found[j].Line })
	return found
}

// shape is what the file may say at one point, read off the typed structs
// rather than listed beside them: a field added to Config is a known key from
// the moment it exists, and a key removed stops being one, with nothing here to
// remember.
type shape struct {
	// names are a struct's keys in the order it declares them, which is the
	// order a hint lists them in.
	names  []string
	fields map[string]*shape
	// each is the shape of every value of a map whose keys are the operator's
	// own (a role's name, a plugin's namespace); elem is a list's element.
	each, elem *shape
	// open says a key the shape does not name is another reader's to judge, so
	// it is not reported here: a profile's keys are named by the loader
	// (Profile.UnknownKeys), and only the one block it holds that the loader does not read key
	// by key is walked.
	open bool
}

var checkedElsewhere = map[string]bool{"profiles": true, "theme": true}

var fileShape = sync.OnceValue(func() *shape {
	root := shapeOf(reflect.TypeOf(Config{}), checkedElsewhere)
	// A profile's screen, when it is written in place, is a view and is held to
	// the keys a view has — `tile:` for `tiles:` is as much a setting that does
	// nothing there as under `dashboard: views:`. The rest of the entry is the
	// loader's.
	root.fields["profiles"] = &shape{each: &shape{
		open:   true,
		fields: map[string]*shape{"dashboard": shapeOf(reflect.TypeOf(View{}), nil)},
	}}
	return root
})

func shapeOf(t reflect.Type, opaque map[string]bool) *shape {
	switch t.Kind() {
	case reflect.Struct:
		s := &shape{fields: map[string]*shape{}}
		for name, field := range yamlFields(t) {
			s.names = append(s.names, name)
			if opaque[name] {
				s.fields[name] = &shape{}
				continue
			}
			s.fields[name] = shapeOf(field, nil)
		}
		return s
	case reflect.Slice:
		return &shape{elem: shapeOf(t.Elem(), nil)}
	case reflect.Map:
		if t.Elem().Kind() == reflect.Struct {
			return &shape{each: shapeOf(t.Elem(), nil)}
		}
		if t.Elem().Kind() == reflect.Map {
			return &shape{each: &shape{}}
		}
	}
	return &shape{}
}

// yamlFields are the keys a struct is written with and the type of each, in the
// order it declares them.
func yamlFields(t reflect.Type) iter.Seq2[string, reflect.Type] {
	return func(yield func(string, reflect.Type) bool) {
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if !f.IsExported() || name == "" || name == "-" {
				continue
			}
			if !yield(name, f.Type) {
				return
			}
		}
	}
}

func walkShape(n ast.Node, s *shape, path string, out *[]Finding) {
	switch v := n.(type) {
	case *ast.MappingNode:
		for _, pair := range v.Values {
			walkPair(pair, s, path, out)
		}
	case *ast.MappingValueNode:
		walkPair(v, s, path, out)
	case *ast.SequenceNode:
		if s.elem == nil {
			return
		}
		for i, e := range v.Values {
			walkShape(e, s.elem, fmt.Sprintf("%s[%d]", path, i), out)
		}
	}
}

func walkPair(pair *ast.MappingValueNode, s *shape, path string, out *[]Finding) {
	key := pair.Key.GetToken().Value
	full := key
	if path != "" {
		full = path + "." + key
	}
	switch {
	case s.each != nil:
		walkShape(pair.Value, s.each, full, out)
	case s.fields != nil:
		child, known := s.fields[key]
		if !known {
			if !s.open {
				*out = append(*out, unknownKey(pair, s, path, full))
			}
			return
		}
		walkShape(pair.Value, child, full, out)
	}
}

// unknownKey is the finding for a key its block does not have, with the most
// useful thing to say about it: that it is a dotted path written flat, which is
// the shape `rta explain` prints keys in and the file does not take; the
// neighbour it is one slip from; or the block it belongs in.
func unknownKey(pair *ast.MappingValueNode, s *shape, path, full string) Finding {
	key := pair.Key.GetToken().Value
	f := Finding{Key: full, Line: pair.Key.GetToken().Position.Line, Reason: "is not a key rta reads"}
	if head, _, dotted := strings.Cut(key, "."); dotted && s.fields[head] != nil {
		f.Reason = "is a dotted path written as one key, and the file nests it"
		f.Hint = nestedForm(pair, path)
		return f
	}
	if hint, retired := retiredKey(key, path); retired {
		f.Reason = "is no longer a key"
		f.Hint = hint
		return f
	}
	if guess := near.Word(key, s.names); guess != "" {
		f.Hint = fmt.Sprintf("did you mean %q?", guess)
		return f
	}
	if home, ok := keyHomes()[key]; ok && home != path {
		f.Hint = key + " belongs at the top level of the file"
		if home != "" {
			f.Hint = fmt.Sprintf("%s belongs under `%s:`", key, home)
		}
		return f
	}
	f.Hint = "keys here: " + strings.Join(s.names, ", ")
	return f
}

// nestedForm spells a dotted key as the block that states it, in the one-line
// form a person can paste, and the command that writes it. The value is a
// placeholder and never the one in the file: this runs over a file somebody
// else may have written, and a misplaced `plugins.pg.password: …` is exactly
// the line whose value must not be printed into a report.
func nestedForm(pair *ast.MappingValueNode, path string) string {
	dotted := pair.Key.GetToken().Value
	parts := strings.Split(dotted, ".")
	nest := "<value>"
	for i := len(parts) - 1; i >= 0; i-- {
		nest = parts[i] + ": " + nest
		if i > 0 {
			nest = "{" + nest + "}"
		}
	}
	line := "write it nested, `" + nest + "`"
	if path == "" {
		line += ", or let `rta config set " + dotted + " <value>` do it"
	}
	return line
}

// keyHomes maps a key to the one block that has it, for a key written in the
// wrong one: `columns:` at the top of the file once belonged under `dashboard:`.
// Only the blocks that are mappings of fixed keys count; the name a key has in
// two of them is no answer.
var keyHomes = sync.OnceValue(func() map[string]string {
	homes := map[string]string{}
	clash := map[string]bool{}
	add := func(block string, s *shape) {
		for _, name := range s.names {
			if _, taken := homes[name]; taken {
				clash[name] = true
			}
			homes[name] = block
		}
	}
	root := fileShape()
	add("", root)
	for _, name := range root.names {
		if child := root.fields[name]; child.fields != nil {
			add(name, child)
		}
	}
	for name := range clash {
		delete(homes, name)
	}
	return homes
})

// KeyLines is the line each key of the text is written on, by its dotted path:
// output, dashboard.width, plugins.http.timeout, and dashboard.add[1].id for
// a key inside a list. A key written flat, with a dot in its name, has the
// path it spells, and a plain value of a list is a line of its own:
// dashboard.hidden[0]. What a reader that keeps no position of its own — the
// palette, a plugin's declaration — names a problem by, to be given a line.
func KeyLines(data []byte) map[string]int {
	lines := map[string]int{}
	body, err := yamlguard.Parse(trimBOM(data))
	if err != nil {
		return lines
	}
	var walk func(n ast.Node, path string)
	walk = func(n ast.Node, path string) {
		switch v := n.(type) {
		case *ast.MappingNode:
			for _, pair := range v.Values {
				walk(pair, path)
			}
		case *ast.MappingValueNode:
			key := v.Key.GetToken().Value
			if path != "" {
				key = path + "." + key
			}
			if _, seen := lines[key]; !seen {
				lines[key] = v.Key.GetToken().Position.Line
			}
			walk(v.Value, key)
		case *ast.SequenceNode:
			for i, e := range v.Values {
				at := fmt.Sprintf("%s[%d]", path, i)
				if _, plain := e.(ast.ScalarNode); plain {
					lines[at] = e.GetToken().Position.Line
				}
				walk(e, at)
			}
		}
	}
	walk(body, "")
	return lines
}

// retiredKey is the answer for a dashboard key the grid replaced. `columns:` and
// `span:` counted columns of a grid whose width came from the terminal, so the
// same number meant two tiles to a row on a laptop and four on a monitor; the
// grid is twelve tracks wide and `width:` is a fraction of the screen. The words
// are not renamed in place because the old number would then have been read, with
// no error, as something else: `span: 2` was two of four columns and is two
// twelfths. Refusing the old key says so instead, with the number to write.
func retiredKey(key, path string) (string, bool) {
	if path != "" && !strings.Contains(path, "dashboard") {
		return "", false
	}
	switch key {
	case "columns":
		return "`width:` replaces it, in twelfths of the screen: `columns: 2` is `width: 6`, `columns: 3` is `width: 4`", true
	case "span":
		return "`width:` replaces it, in twelfths of the screen and not in columns the terminal sized: " +
			"half is `width: 6`, a third `width: 4`, the whole row `width: 12`", true
	}
	return "", false
}
