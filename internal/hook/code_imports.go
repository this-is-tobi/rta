package hook

import (
	"slices"
	"strings"
)

// startModules are the modules of python's that start a program.
const startModules = "os subprocess asyncio pty"

// imports are the names that python's code gives to what it imports of the modules that
// something is looked for in: o for `import os as o`, run for `from subprocess import run`.
// starred are those that it takes every name of.
type imports struct {
	called  map[string]string
	starred []string
}

// importsOf reads what code imports, wherever it does: in a try, in a function, behind a ;.
func importsOf(code string) imports {
	in := imports{called: map[string]string{}}
	for from := 0; ; {
		i := strings.Index(code[from:], "import")
		if i < 0 {
			return in
		}
		before := code[from : from+i]
		from += i + len("import")
		names := strings.TrimLeft(code[from:], " \t")
		if all, ok := strings.CutPrefix(names, "("); ok {
			names, _, _ = strings.Cut(all, ")")
			from += len(names)
			in.read(moduleBefore(before), withoutComments(names))
			continue
		}
		if end := strings.IndexAny(names, ";\n"); end >= 0 {
			names = names[:end]
		}
		from += len(names)
		in.read(moduleBefore(before), names)
	}
}

// withoutComments is what python reads of lines.
func withoutComments(lines string) string {
	if !strings.Contains(lines, "#") {
		return lines
	}
	var b strings.Builder
	for line := range strings.Lines(lines) {
		line, _, _ = strings.Cut(line, "#")
		b.WriteString(line + "\n")
	}
	return b.String()
}

// moduleBefore is the module that a statement which text ends with imports from, and "" where
// it imports modules.
func moduleBefore(text string) string {
	text = text[strings.LastIndexAny(text, ";\n")+1:]
	words := strings.Fields(text)
	if n := len(words); n >= 2 && words[n-2] == "from" {
		return words[n-1]
	}
	return ""
}

// read is what an import of names, those of module or modules themselves, adds to what is known.
func (in *imports) read(module, names string) {
	for _, one := range strings.Split(names, ",") {
		words := strings.Fields(one)
		if len(words) == 0 {
			continue
		}
		full, called := words[0], words[0]
		if len(words) > 2 && words[1] == "as" {
			called = words[2]
		}
		if module != "" {
			full = module + "." + full
		}
		root, _, _ := strings.Cut(full, ".")
		switch {
		case !oneOf(root, startModules):
		case called == "*":
			if !slices.Contains(in.starred, module) && module == root {
				in.starred = append(in.starred, module)
			}
		default:
			in.called[called] = full
		}
	}
}

// names are what name, as the code has it, may be in full: itself, what an import calls so, and
// one of each module that every name was taken of.
func (in imports) names(name string) []string {
	names := []string{name}
	head, rest, _ := strings.Cut(name, ".")
	if full, ok := in.called[head]; ok && full != head {
		names = append(names, strings.TrimSuffix(full+"."+rest, "."))
	}
	for _, module := range in.starred {
		names = append(names, module+"."+name)
	}
	return names
}

// importedAt is the module that a call given the arguments at i imports, for its value to be
// used at once, and where what follows it starts: __import__("os").system(…).
func (s starters) importedAt(code string, i int) (module string, next int) {
	blank := func() {
		for i < len(code) && strings.IndexByte(" \t\n", code[i]) >= 0 {
			i++
		}
	}
	if blank(); at(code, i) != '(' {
		return "", i
	}
	i++
	if blank(); i == len(code) {
		return "", i
	}
	text, next, _ := s.at(code, i)
	i = next
	if blank(); at(code, i) != ')' {
		return "", i
	}
	return text, i + 1
}

// childProcessIn are the names that JavaScript's code gives to node's child_process and to
// what is in it: x for `{ execSync: x } = require("child_process")` and for
// `x = promisify(exec)`.
func childProcessIn(code string) imports {
	in := imports{called: map[string]string{}}
	const module, statement = "child_process", 512
	for from := 0; ; {
		i := strings.Index(code[from:], module)
		if i < 0 {
			break
		}
		before := strings.TrimSuffix(code[max(from, from+i-statement):from+i], "node:")
		from += i + len(module)
		// import x from "…", const x = require("…")
		before = strings.TrimSuffix(strings.TrimRight(before, "'\"`( \t"), "require")
		before = strings.TrimSuffix(strings.TrimRight(before, "= \t"), "from")
		names, listed := strings.CutSuffix(strings.TrimRight(before, " \t"), "}")
		if !listed {
			in.called[lastName(names)] = module
			continue
		}
		for _, one := range strings.Split(names[strings.LastIndexByte(names, '{')+1:], ",") {
			if words := strings.Fields(strings.ReplaceAll(one, ":", " as ")); len(words) == 3 {
				in.called[words[2]] = module + "." + words[0]
			}
		}
	}
	for from := 0; ; {
		i := strings.Index(code[from:], "promisify")
		if i < 0 {
			return in
		}
		before := strings.TrimSuffix(code[from:from+i], "util.")
		from += i + len("promisify")
		if promised, _, ok := promisedAt(code, from); ok {
			if name := lastName(strings.TrimRight(before, "= \t")); name != "" {
				in.called[name] = promised
			}
		}
	}
}

// lastName is the name that code ends with.
func lastName(code string) string {
	i := len(code)
	for i > 0 && (code[i-1] == '$' || variableName(code[i-1:i]) != "") {
		i--
	}
	return code[i:]
}

// promisedAt is what node's promisify makes a function of that is given the arguments at i, one
// of child_process, and where what follows it starts.
func promisedAt(code string, i int) (name string, next int, ok bool) {
	if at(code, i) != '(' {
		return "", i, false
	}
	given := calledAt(code, i+1)
	if next = i + 1 + len(given); at(code, next) != ')' {
		return "", i, false
	}
	return "child_process." + given[strings.LastIndexByte(given, '.')+1:], next + 1, true
}
