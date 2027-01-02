package hook

// This file tells a script that nobody read: one that the line makes while it
// runs, out of a file, a page or a variable that it gives no value, and hands to a shell.
//
// **A program with a name is not one.** `bash build.sh`, `make` and `$EDITOR notes`
// run what the line does not hold either, and a call that says which program it
// runs is judged by that: were each of them read in part, so would be nearly every
// call, and the word would say nothing. `$(which git) push` says it too.
// `$(cat f) push`, `curl … | sh`, `eval "$(cat f)"` and `sh -c "$X"` are another
// thing. There the line is a shell given a text to run, which is what is read here,
// and the text is not in it. What such a line does was not looked for and not found,
// so it is not said to do nothing.
//
// **Nor is a value.** `bash -c "cd $DIR && make"` is read: what a variable or a git of
// the line's fills in there is where it goes. What a page or an issue does is written by
// somebody else, who can end the word it stands in and begin a command of their own, so
// a script with some of that in it is no more read than one that is all of it.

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
	if l.r.brings(from) {
		l.fetches()
	}
}

// prints is fills for a substitution, and what the word gets for it. Where that looks for a
// program it is the name of that, in a directory that nobody said: a rule goes by the name.
func (l *lexer) prints(from int) string {
	made := l.r.commands[min(from, len(l.r.commands)):]
	var names []string
	for _, c := range made {
		switch name := looksFor(c.words); {
		case name != "":
			names = append(names, name)
		case len(c.words) != 1 || !oneOf(c.words[0], "true :"):
			l.printed = l.printed || !printsSetUp(made)
			l.fills(from)
			return "$()"
		}
	}
	if len(names) == 0 {
		l.fills(from)
		return "$()"
	}
	// The first is the one that it runs where that is there.
	name := names[l.way("", len(names))]
	if strings.Contains(name, "/") {
		return name
	}
	return "$()/" + name
}

// looksFor is the program that words print the place of, and "" where they print another thing.
func looksFor(words []string) string {
	if len(words) < 2 {
		return ""
	}
	args, last := words[1:len(words)-1], words[len(words)-1]
	switch programName(words[0]) {
	case "which", "where", "whence":
	case "command":
		if !flagged(args, "v") {
			return ""
		}
	case "type":
		if !flagged(args, "pP") {
			return "" // a sentence about it
		}
	case "xcrun":
		if !flagged(args, "f", "--find") {
			return ""
		}
		args = nil
	default:
		// pyenv which python
		if wordAt(args, 0) != "which" {
			return ""
		}
		args = args[1:]
	}
	if last == "" || last[0] == '-' || strings.ContainsAny(last, "$*?[ \t\n") || slices.ContainsFunc(args, func(a string) bool { return !strings.HasPrefix(a, "-") }) {
		return ""
	}
	return last
}

// fetches notes that some of what fills the word being read came from outside, where the
// text that word is in may be a script itself.
func (l *lexer) fetches() {
	l.fetched = true
	l.r.partial = l.r.partial || l.poured
}

// brings is whether one of the commands read since the from-th takes something in from
// outside. Each is asked once, however many substitutions it is inside.
func (r *reading) brings(from int) bool {
	for ; r.asked < len(r.commands); r.asked++ {
		if takesIn(r.commands[r.asked]) {
			r.brought = r.asked + 1
		}
	}
	return r.brought > from
}

// takesIn is whether c by itself takes in untrusted input.
func takesIn(c shellCommand) bool {
	if slices.ContainsFunc(c.reads, connection) {
		return true
	}
	words, _ := programOf(c.words)
	if len(words) == 0 {
		return false
	}
	judge, ok := programRules()[programName(words[0])]
	return ok && judge(words[1:])&Untrusted != 0
}

// filledIn is whether an expansion filled in one of a command's words from the one
// up to the other, or of the texts it is fed.
func filledIn(notes []notedWord, fed bool, from, to int) bool {
	return slices.ContainsFunc(notes, func(n notedWord) bool { return n.filled && n.fed == fed && from <= n.at && n.at < to })
}

// fetchedIn is filledIn for what came from outside.
func fetchedIn(notes []notedWord, fed bool, from, to int) bool {
	return slices.ContainsFunc(notes, func(n notedWord) bool { return n.fetched && n.fed == fed && from <= n.at && n.at < to })
}

// madeFile is the start of the word for a process substitution, a file that is
// there while the line runs.
const madeFile = "<$("

// unseen is whether the command whose words from its program, at before, on are
// words runs what the line made: as a program that another prints, or any where the
// script around it was put together by the line, or in a file that is only there while
// it runs.
func (l *lexer) unseen(c shellCommand, words []string, before int, r reader, notes []notedWord) bool {
	if len(words) == 0 {
		return false
	}
	if wholly(words[0]) && (l.composed && filledIn(notes, false, before, before+1) || fetchedIn(notes, false, before, before+1) ||
		slices.ContainsFunc(notes, func(n notedWord) bool { return n.printed && !n.fed && n.at == before })) {
		return true
	}
	if r.input != inputData && (c.copied || slices.ContainsFunc(c.reads, func(f string) bool { return strings.HasPrefix(f, madeFile) })) {
		return true
	}
	return slices.ContainsFunc(filesRun(words), func(f ranFile) bool {
		switch {
		case strings.HasPrefix(f.name, madeFile):
			return filledIn(notes, false, before+f.at, before+f.at+1)
		case strings.HasPrefix(f.name, "/dev/fd/") || strings.HasPrefix(f.name, "/proc/self/fd/"):
			return !standardInput(f.name)
		}
		// A page, which a deno runs as it does a file.
		return strings.HasPrefix(f.name, "https://") || strings.HasPrefix(f.name, "http://")
	})
}

// ranFile is a file that a command has a program run, by the name it gives it, and which
// of the command's words that is in.
type ranFile struct {
	at   int
	name string
}

// filesRun are the files that words have a shell, an interpreter or another program run
// the commands or the code in: the one it is started with, and those that its flags name.
func filesRun(words []string) (files []ranFile) {
	args, name := words[1:], programName(words[0])
	first := func(file string) {
		code, _ := codeIn(words)
		if i := slices.Index(args, file); i >= 0 && !slices.Contains(code, i+1) {
			files = append(files, ranFile{i + 1, file})
		}
	}
	switch {
	case name == "source" || name == ".":
		first(wordAt(args, 0))
	case isShell(name):
		from, i := shellArgs(words)
		if from == fromNone {
			return nil
		}
		if from == fromFile {
			files = append(files, ranFile{i + 1, args[i]})
		}
	case interprets(name):
		in, from := languageIn(words)
		first(wordAt(in.operands(words[from:]), 0))
	default:
		if _, found, ok := runningOf(words); ok && found.file > 0 {
			files = append(files, ranFile{found.file, words[found.file]})
		}
	}
	flags := strings.Fields(runsFiles(name))
	for i, a := range args {
		for _, flag := range flags {
			long, value, given := strings.Cut(a, "=")
			switch {
			case a == flag || len(a) > 2 && len(flag) == 2 && valuedLetter(a, []string{flag}) == len(a)-1:
				if i+1 < len(args) {
					files = append(files, ranFile{i + 2, args[i+1]})
				}
			case given && long == flag:
				files = append(files, ranFile{i + 1, value})
			case len(flag) == 2 && len(a) > 2 && strings.HasPrefix(a, flag):
				files = append(files, ranFile{i + 1, a[2:]})
			}
		}
	}
	return files
}

// runsFiles are the flags of a program that name a file it runs: a shell's before it
// reads a command, a make's in place of its own.
func runsFiles(program string) string {
	switch program {
	case "bash", "zsh", "sh":
		return "--rcfile --init-file"
	case "make":
		return "-f --file --makefile"
	case "awk", "gawk", "mawk", "nawk", "sed", "php":
		return "-f --file"
	case "just":
		return "-f --justfile"
	case "node", "tsx", "ts-node", "bun":
		return "-r --require --import --preload"
	case "ruby":
		return "-r"
	case "expect":
		return "-f"
	case "vim", "nvim", "vi":
		return "-S -u"
	case "emacs":
		return "-l --load"
	case "gdb":
		return "-x --command"
	}
	return ""
}

// madeCode is whether one of the texts an interpreter is fed for its code is
// nothing but what an expansion left, or has some of it from outside.
func madeCode(fed []string, notes []notedWord) bool {
	for i, code := range fed {
		if fetchedIn(notes, true, i, i+1) || wholly(strings.TrimSpace(code)) && filledIn(notes, true, i, i+1) {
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
