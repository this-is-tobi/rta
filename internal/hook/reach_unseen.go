package hook

// This file tells a script that nobody read: one that the line makes while it
// runs, out of a file, a page or a variable, and hands to a shell.
//
// **A program with a name is not one.** `bash build.sh`, `make` and `$EDITOR notes`
// run what the line does not hold either, and a call that says which program it
// runs is judged by that: were each of them read in part, so would be nearly every
// call, and the word would say nothing. `curl … | sh`, `eval "$(cat f)"` and
// `sh -c "$X"` are another thing. There the line is a shell given a text to run,
// which is what is read here, and the text is not in it. What such a line does was
// not looked for and not found, so it is not said to do nothing.

import (
	"slices"
	"strings"
)

// setUp is what the words after program are where it prints what a shell runs to
// set itself up, none of them where it prints nothing else, and whether it does.
// An eval of that is in every shell's profile, and before the first command of an
// agent whose shell reads none: it runs what the program is named for.
func setUp(program string) (verbs []string, ok bool) {
	switch program {
	case "ssh-agent", "gpg-agent", "keychain", "dircolors", "gdircolors", "lesspipe", "lesspipe.sh", "register-python-argcomplete":
		return nil, true
	case "brew":
		return []string{"shellenv"}, true
	case "mise":
		return []string{"activate", "env", "hook-env", "completion"}, true
	case "direnv":
		return []string{"hook", "export"}, true
	case "starship", "zoxide", "atuin", "pyenv", "rbenv", "nodenv", "jenv", "goenv":
		return []string{"init", "virtualenv-init"}, true
	case "fnm", "opam", "docker-machine":
		return []string{"env"}, true
	case "conda", "mamba":
		return []string{"shell.bash hook", "shell.zsh hook", "shell.posix hook"}, true
	case "minikube":
		return []string{"docker-env", "podman-env", "completion"}, true
	case "rta":
		return []string{"kv env", "completion"}, true
	case "kubectl", "oc", "helm", "kind", "k3d", "flux", "argocd", "gh", "glab", "docker", "podman", "npm", "pnpm", "deno", "rustup":
		return []string{"completion", "completions"}, true
	case "fzf":
		return []string{"--bash", "--zsh"}, true
	case "op":
		return []string{"signin"}, true
	case "thefuck":
		return []string{"--alias"}, true
	}
	return nil, false
}

// setUpVerbs are the words that say so of any program, where the name of a shell is
// among the others. There are more of those than a list would keep up with, and each
// is run by its name, as it is where it prints nothing for a shell.
var setUpVerbs = []string{"completion", "completions", "--completion", "--completions", "shell-completion", "shell-completions",
	"generate-shell-completion", "--generate-shell-completion", "gen-completions", "generate-completion", "--generate-completion",
	"init", "activate", "hook"}

// writesFiles are the programs whose words are the files, or the pages, that they
// write as they are: what is in one that is called init is not theirs.
const writesFiles = "cat bat head tail tac less more curl wget"

// printsSetUp is whether made, the commands of a substitution, are one such program
// and nothing else. Flags of its own may come before the word that says so.
func printsSetUp(made []shellCommand) bool {
	if len(made) != 1 {
		return false
	}
	// A runner of packages is one of them itself, where it is given none to run.
	words, _ := programOf(made[0].words)
	return printsShell(words) || printsShell(made[0].words)
}

func printsShell(words []string) bool {
	if len(words) == 0 {
		return false
	}
	says := func(verb string) bool {
		first, more, _ := strings.Cut(verb, " ")
		rest, ok := after(words, first)
		return ok && (more == "" || wordAt(rest, 0) == more)
	}
	name := programName(words[0])
	verbs, ok := setUp(name)
	return ok && (len(verbs) == 0 || slices.ContainsFunc(verbs, says)) ||
		!oneOf(name, writesFiles) && slices.ContainsFunc(words[1:], namesShell) && slices.ContainsFunc(setUpVerbs, says)
}

// namesShell is whether w is the name of a shell, alone or in a flag: bash, --bash,
// --shell=bash.
func namesShell(w string) bool {
	if strings.HasPrefix(w, "--") {
		w = w[max(2, strings.IndexByte(w, '=')+1):]
	}
	return isShell(w)
}

// fills notes that the word being read holds what the commands read since the
// from-th print.
func (l *lexer) fills(from int) {
	l.filled = l.filled || !printsSetUp(l.r.commands[min(from, len(l.r.commands)):])
}

// filledIn is whether an expansion filled in one of a command's words from the one
// up to the other, or of the texts it is fed.
func filledIn(notes []notedWord, fed bool, from, to int) bool {
	return slices.ContainsFunc(notes, func(n notedWord) bool { return n.filled && n.fed == fed && from <= n.at && n.at < to })
}

// madeFile is the start of the word for a process substitution, a file that is
// there while the line runs.
const madeFile = "<$("

// unseen is whether the command whose words from its program, at before, on are
// words runs what the line made: as a program where the script around it was put
// together by the line, or in a file that is only there while it runs.
func (l *lexer) unseen(c shellCommand, words []string, before int, r reader, notes []notedWord) bool {
	if len(words) == 0 {
		return false
	}
	if l.composed && wholly(words[0]) && filledIn(notes, false, before, before+1) {
		return true
	}
	if r.input != inputData && slices.ContainsFunc(c.reads, func(f string) bool { return strings.HasPrefix(f, madeFile) }) {
		return true
	}
	i := fileRun(words)
	return i > 0 && strings.HasPrefix(words[i], madeFile) && filledIn(notes, false, before+i, before+i+1)
}

// fileRun is which of words is the file that they have a shell or an interpreter
// run, and 0 where none is.
func fileRun(words []string) int {
	file := ""
	switch name := programName(words[0]); {
	case name == "source" || name == ".":
		file = wordAt(words, 1)
	case isShell(name):
		if from, i := shellArgs(words[1:]); from == fromFile {
			return i + 1
		}
	case interprets(name):
		file = wordAt(positionals(words[1:]), 0)
	}
	return max(slices.Index(words, file), 0)
}

// madeCode is whether one of the texts an interpreter is fed for its code is
// nothing but what an expansion left.
func madeCode(fed []string, notes []notedWord) bool {
	for i, code := range fed {
		if wholly(strings.TrimSpace(code)) && filledIn(notes, true, i, i+1) {
			return true
		}
	}
	return false
}

// wholly is whether w is what expansions leave and nothing beside them, as the
// lexer has them: what it holds is not known, and not only a part of it.
func wholly(w string) bool {
	if w == "" {
		return false
	}
	for w != "" {
		switch next := at(w, 1); {
		case w[0] != '$':
			return false
		case next == '(':
			w = strings.TrimPrefix(w[2:], ")")
		case next == '{':
			open, i := 0, 1
			for ; i < len(w); i++ {
				if w[i] == '{' {
					open++
				} else if w[i] == '}' {
					if open--; open == 0 {
						break
					}
				}
			}
			w = w[min(i+1, len(w)):]
		case strings.IndexByte("0123456789@*#?$!-", next) >= 0 && next != 0:
			w = w[2:]
		default:
			name := variableName(w[1:])
			if name == "" {
				return false
			}
			w = w[1+len(name):]
		}
	}
	return true
}

// codeGiven is whether one of args, the interpreter's called name, is a flag with
// the code or the module that it runs in the same word: python's -c'print(1)' and
// -mjson.tool, perl's -lne'print', node's --eval=….
func codeGiven(name string, args []string) bool {
	code, other := "", ""
	switch {
	case strings.HasPrefix(name, "python"):
		code, other = "cm", "WXQ"
	case name == "perl":
		code, other = "eE", "CDFIMVdimx"
	case name == "ruby":
		code, other = "e", "CEFIKTWirx"
	case name == "node":
		code, other = "ep", "Cr"
	case name == "php":
		code, other = "rRBE", "FScdftz"
	}
	return slices.ContainsFunc(args, func(w string) bool {
		if strings.HasPrefix(w, "--eval=") || strings.HasPrefix(w, "--print=") {
			return true
		}
		if len(w) < 2 || w[0] != '-' || w[1] == '-' {
			return false
		}
		// The first letter that takes a value has all that is left.
		i := strings.IndexAny(w, code+other)
		return i > 0 && i+1 < len(w) && strings.IndexByte(code, w[i]) >= 0
	})
}
