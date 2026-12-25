package hook

// This file reads the names in a command's words from where they are: from the
// directory that a program goes to before it opens what comes after, out of the
// word they are joined to others in, and out of an address.
//
// **A name says little without its directory.** `tar czf - -C ~ .ssh` packs every
// key there is, and .ssh in the project is the name of nothing. What a cd does to
// the commands after it (Place.walk), a flag of the program does to the words after
// that, and a flag of what only runs the program (env -C) to all of the command.

import (
	"net/url"
	"strings"
)

// going is how a program is told which directory to read the names after it from:
// by a letter or a long flag, valued being all of its letters that take a value, of
// which some come before that one in a group. bare is a program that takes its
// letters without a hyphen too, each value a word after them in their order, and
// before one whose flags end where its command begins.
type going struct {
	letter       string
	long         string
	valued       string
	bare, before bool
}

// goings is a function, not a table built at start, as programRules is.
func goings(program string) (going, bool) {
	switch program {
	case "tar", "gtar", "bsdtar":
		return going{letter: "-C", long: "--directory --cd", valued: "bCfFgHIKLNTVX", bare: true}, true
	case "git":
		return going{letter: "-C", long: "--work-tree", valued: "Cc", before: true}, true
	case "make", "gmake":
		return going{letter: "-C", long: "--directory", valued: "CfIoW"}, true
	case "jar":
		return going{letter: "-C"}, true
	// What only runs another.
	case "env", "genv":
		return going{letter: "-C", long: "--chdir", valued: "uCSP"}, true
	case "sudo":
		return going{letter: "-D", long: "--chdir", valued: "ugCDhprtUTR"}, true
	}
	return going{}, false
}

// at is the directory that the word of args at i, a flag, has the program go to, and
// false where it has it go nowhere, and which word comes after it and its value.
func (g going) at(args []string, i int) (dir string, next int, ok bool) {
	w := args[i]
	if strings.HasPrefix(w, "--") {
		name, value, given := strings.Cut(w, "=")
		for _, long := range strings.Fields(g.long) {
			// One may be cut short, as far as it is no other.
			if name != long && (len(name) < len("--dir") || !strings.HasPrefix(long, name)) {
				continue
			}
			if given {
				return value, i + 1, true
			}
			return wordAt(args, i+1), i + 2, i+1 < len(args)
		}
		return "", i + 1, false
	}
	if len(w) < 2 || w[0] != '-' {
		return "", i + 1, false
	}
	// The first letter that takes a value has the rest of the group for it, or the
	// next word.
	j := strings.IndexAny(w[1:], g.valued+g.letter[1:]) + 1
	goes := j > 0 && w[j] == g.letter[1]
	switch {
	case j == 0:
		return "", i + 1, false
	case j+1 < len(w):
		return w[j+1:], i + 1, goes
	}
	return wordAt(args, i+1), i + 2, goes && i+1 < len(args)
}

// bareAt is the directory in args whose first word is a group of letters without a
// hyphen, and which word comes after their values.
func (g going) bareAt(args []string) (dir string, next int, ok bool) {
	next = 1
	for _, letter := range args[0] {
		if !strings.ContainsRune(g.valued, letter) {
			continue
		}
		if next == len(args) {
			break
		}
		if letter == rune(g.letter[1]) {
			dir, ok = args[next], true
		}
		next++
	}
	return dir, next, ok
}

// sentTo is where the programs that before are, the words of a command up to its own,
// have it run: each in its turn from where the one before it was.
func sentTo(before []string) (dirs []string) {
	for i := 0; i < len(before); i++ {
		g, ok := goings(programName(before[i]))
		if !ok {
			continue
		}
		// The last is the one it goes to.
		dir, found := "", false
		for i+1 < len(before) {
			if _, ok := goings(programName(before[i+1])); ok {
				break
			}
			to, next, ok := g.at(before, i+1)
			if ok {
				dir, found = to, true
			}
			i = next - 1
		}
		if found {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// gone is where dirs, each read from the one before it, leave a command that starts
// in dir.
func (p Place) gone(dirs []string, dir string) string {
	for _, to := range dirs {
		dir = p.cd([]string{"--", to}, dir)
	}
	return dir
}

// secretThere reports whether one of files, the words of a program called name that
// starts in dir, names a file a credential is kept in from where the program was told to
// go before it.
func (p Place) secretThere(name string, files []string, dir string) bool {
	g, ok := goings(name)
	if !ok {
		return false
	}
	if g.before {
		// git's own, from which every name after its command is read.
		own := files[:len(files)-len(skipFlags(files, gitValued...))]
		var dirs []string
		for i := 0; i < len(own); {
			to, next, ok := g.at(own, i)
			if ok {
				dirs = append(dirs, to)
			}
			i = next
		}
		return len(dirs) > 0 && p.secretIn(files[len(own):], p.gone(dirs, dir))
	}
	at, i, went := dir, 0, false
	if g.bare && len(files) > 0 && files[0] != "" && files[0][0] != '-' {
		var to string
		if to, i, went = g.bareAt(files); went {
			at = p.gone([]string{to}, at)
		}
	}
	for i < len(files) {
		to, next, ok := g.at(files, i)
		switch {
		case ok:
			at, went = p.gone([]string{to}, at), true
		case went && at != "" && p.secretIn(files[i:min(next, len(files))], at):
			return true
		}
		i = next
	}
	return false
}

// secretIn reports whether one of a command's arguments, read from dir, names
// a file a credential is kept in: the word itself, or a name joined to others in it
// (joined). A word of many lines is no file here, and neither is an address, but for
// a file's own (fileAddress).
func (p Place) secretIn(args []string, dir string) bool {
	for _, a := range args {
		if a == "" || strings.Contains(a, "\n") {
			continue
		}
		address := strings.Contains(a, "://")
		if joined(a, func(name string) bool {
			if file, ok := fileAddress(name); ok {
				return p.keepsCredential(file, dir)
			}
			return !address && p.keepsCredential(name, dir)
		}) {
			return true
		}
	}
	return false
}

// joined is whether f holds of a word or of one of the names in it: what follows its
// last = (a flag's value, dd's if=) or its last @ (curl's @file, httpie's field@file),
// and the paths of a list, or of a pair of what is here and what it is called there
// (docker's -v ~/.aws:/root/.aws, and its --mount src=~/.aws,dst=/root/.aws).
//
// Of a list only what is spelled as a path is one: the rest of `NAME:.name,KEY:.key` are
// the fields of an answer.
func joined(word string, f func(string) bool) bool {
	if f(word) {
		return true
	}
	for _, mark := range []byte("=@") {
		if i := strings.LastIndexByte(word, mark); i >= 0 && f(word[i+1:]) {
			return true
		}
	}
	if !strings.ContainsAny(word, ":,") || !strings.Contains(word, "/") || strings.Contains(word, "://") {
		return false
	}
	for piece := range strings.FieldsFuncSeq(word, func(c rune) bool { return c == ':' || c == ',' || c == '=' }) {
		if len(piece) < len(word) && strings.Contains(piece, "/") && strings.TrimSpace(piece) == piece && f(piece) {
			return true
		}
	}
	return false
}

// fileAddress is the file that word is the address of, and whether it is one: the
// file:///srv/x of a browser and of curl, and what aws and openssl take after the same
// letters, which may be read from the directory the command runs in (file://x.json,
// fileb://x, file:x).
func fileAddress(word string) (string, bool) {
	scheme, file, ok := strings.Cut(word, ":")
	if !ok || !strings.EqualFold(scheme, "file") && !strings.EqualFold(scheme, "fileb") {
		return "", false
	}
	if at, ok := strings.CutPrefix(file, "//"); ok {
		file = at
		if host := len("localhost"); len(at) > host && at[host] == '/' && strings.EqualFold(at[:host], "localhost") {
			file = at[host:]
		}
	}
	if i := strings.IndexAny(file, "?#"); i >= 0 {
		file = file[:i]
	}
	if plain, err := url.PathUnescape(file); err == nil {
		file = plain
	}
	return file, true
}
