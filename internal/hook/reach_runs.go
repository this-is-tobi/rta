package hook

// This file reads the commands that the words of another command are: what a
// find runs on each file it finds, what an env splits a text into, what is run in
// a container or a pod, what a variable names for git or a shell to run.
//
// **They are commands of the line, and not arguments.** Read as arguments they
// are judged by the rule of the program that runs them, which for most is none:
// `find . -exec curl -d @x https://…` was a find, and touched nothing. So each
// is taken out of the words it stands in and judged as if the line ran it
// itself.

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

// foundNames is how many names for what a find finds a command it runs is read
// with: one for each pattern it looks for in each place it looks.
const foundNames = 16

// carried is a command that the words of another are: which of them, from the
// program on, what comes before them and after, and whether it runs somewhere
// else than here. mark is what stands in it for each of
// names, and it is read once for each. guess is one that is there only if a flag that is not
// known has no value.
type carried struct {
	at           span
	before, more []string
	mark         string
	names        []string
	away, guess  bool
}

// carries are the commands that words, a command's from its program on, have it
// run, and whether that is all of them.
func carries(words []string) (runs []carried, all bool) {
	if len(words) == 0 {
		return nil, true
	}
	switch programName(words[0]) {
	case "find":
		return findRuns(words)
	case "fd", "fdfind":
		return fdRuns(words)
	case "env":
		return envRuns(words)
	}
	return onward(words)
}

// onward are the commands that words have a program run which does something itself besides, or
// runs them elsewhere, one after the other, or by a module, and whether that is all of them.
func onward(words []string) (runs []carried, all bool) {
	if run, ok := elsewhere(words); ok {
		return []carried{run}, true
	}
	how, found, ok := runningOf(words)
	switch {
	case ok && len(found.parts) > 0:
		for _, part := range found.parts {
			runs = append(runs, carried{at: part, before: words[:1]})
		}
		return runs, true
	case ok && how.stays && (found.command > 0 || len(found.maybe) > 0):
		for _, at := range found.maybe {
			if len(found.before) == 0 {
				runs = append(runs, carried{at: span{at, len(words)}, guess: true})
			}
		}
		if found.command > 0 {
			runs = append(runs, carried{at: span{found.command, len(words)}, before: found.before})
		}
		return runs, len(found.maybe) == 0
	}
	if run, ok := moduleRun(words); ok {
		return []carried{run}, true
	}
	return nil, true
}

// moduleRun is the command that words start an interpreter for, by a module that is a
// program which runs another: python -m poetry run ….
func moduleRun(words []string) (carried, bool) {
	module, rest, ok := moduleIn(words)
	if !ok {
		return carried{}, false
	}
	before := []string{module}
	_, _, ok = runningOf(slices.Concat(before, words[rest:]))
	return carried{at: span{rest, len(words)}, before: before}, ok
}

// elsewhere is the command that words run in a container or a pod, and whether
// they run one there.
func elsewhere(words []string) (carried, bool) {
	i, before := len(words), []string(nil)
	switch programName(words[0]) {
	case "docker", "podman", "nerdctl", "docker-compose":
		i, before = containerCommand(words)
	case "kubectl", "oc":
		pos := positionals(words[1:], kubeValued...)
		if end := slices.Index(words, "--"); end > 0 && oneOf(wordAt(pos, 0), "exec run debug rsh") {
			i = end + 1
		}
	}
	if how, found, ok := runningOf(words); ok && how.away && found.command > 0 {
		i = found.command
	}
	return carried{at: span{i, len(words)}, before: before, away: true}, i < len(words) || len(before) > 0
}

// containerValued are the flags that take the word after them of docker's exec, run
// and create, then of compose's, podman's and nerdctl's own beside those. One that
// is missing here hides the command, which is then taken for the image's.
var containerValued = []string{"-e", "--env", "--env-file", "-u", "--user", "-w", "--workdir", "--detach-keys", "--index",
	"-v", "--volume", "--volume-driver", "--volumes-from", "--mount", "--tmpfs", "-p", "--publish", "--expose", "--name",
	"--hostname", "--domainname", "-h", "--network", "--net", "--network-alias", "--ip", "--ip6", "--link-local-ip",
	"--mac-address", "--dns", "--dns-option", "--dns-search", "--add-host", "--link", "--entrypoint", "--platform", "--pull",
	"-l", "--label", "--label-file", "--annotation", "--restart", "--blkio-weight", "--blkio-weight-device", "--cpus",
	"-c", "--cpu-shares", "--cpu-count", "--cpu-percent", "--cpu-period", "--cpu-quota", "--cpu-rt-period", "--cpu-rt-runtime",
	"--cpuset-cpus", "--cpuset-mems", "-m", "--memory", "--memory-reservation", "--memory-swap", "--memory-swappiness",
	"--oom-score-adj", "--shm-size", "--ulimit", "--umask", "--pids-limit", "--gpus", "--device", "--device-cgroup-rule",
	"--device-read-bps", "--device-read-iops", "--device-write-bps", "--device-write-iops", "--io-maxbandwidth", "--io-maxiops",
	"--cap-add", "--cap-drop", "--security-opt", "--group-add", "--userns", "--ipc", "--pid", "--uts", "--cgroupns",
	"--cgroup-parent", "--runtime", "--sysctl", "--log-driver", "--log-opt", "--cidfile", "--stop-signal", "--stop-timeout",
	"--health-cmd", "--health-interval", "--health-retries", "--health-start-interval", "--health-start-period",
	"--health-timeout", "-a", "--attach", "--isolation", "--storage-opt",
	"--env-from-file",
	"--arch", "--authfile", "--cert-dir", "--cgroup-conf", "--cgroups", "--chrootdirs", "--conmon-pidfile", "--creds",
	"--decryption-key", "--env-merge", "--gidmap", "--group-entry", "--health-log-destination", "--health-max-log-count",
	"--health-max-log-size", "--health-on-failure", "--health-startup-cmd", "--health-startup-interval",
	"--health-startup-retries", "--health-startup-success", "--health-startup-timeout", "--hosts-file", "--hostuser",
	"--image-volume", "--init-ctr", "--init-path", "--os", "--passwd-entry", "--personality", "--pidfile", "--pod",
	"--pod-id-file", "--preserve-fd", "--preserve-fds", "--rdt-class", "--requires", "--retry", "--retry-delay",
	"--sched-policy", "--sdnotify", "--seccomp-policy", "--secret", "--shm-size-systemd", "--subgidname", "--subuidname",
	"--systemd", "--timeout", "--tz", "--uidmap", "--unsetenv", "--variant",
	"--cosign-certificate-identity", "--cosign-certificate-identity-regexp", "--cosign-certificate-oidc-issuer",
	"--cosign-certificate-oidc-issuer-regexp", "--cosign-key", "--init-binary", "--ipfs-address", "--verify"}

// containerCommand is where in a docker's words, or its kin's, the command is
// that a container runs, and the program it is given to when that is one of its
// flags' (--entrypoint): the last of them, which compose splits into words, and none
// for an empty one, which puts the image's own away. Past the words where it runs
// none, or the image's.
func containerCommand(words []string) (int, []string) {
	rest := words[1:]
	if programName(words[0]) != "docker-compose" {
		rest = skipFlags(rest, containersValued...)
	}
	if programName(words[0]) == "docker-compose" || wordAt(rest, 0) == "compose" {
		if wordAt(rest, 0) == "compose" {
			rest = rest[1:]
		}
		rest = skipFlags(rest, composeValued...)
	} else if wordAt(rest, 0) == "container" {
		rest = rest[1:]
	}
	if !oneOf(wordAt(rest, 0), "exec run create") {
		return len(words), nil
	}
	flags := rest[1:]
	// The container, the image or the service, then what it runs.
	rest = skipFlags(flags, containerValued...)
	if len(rest) == 0 {
		return len(words), nil
	}
	rest = rest[1:]
	var program []string
	if given := flagValues(flags[:len(flags)-len(rest)-1], "--entrypoint", "--entrypoint"); len(given) > 0 {
		program = strings.Fields(given[len(given)-1])
	}
	return len(words) - len(rest), program
}

// envRuns is the command that an env is given as one text, which it splits into
// words as a shell does and puts before the rest of its own: the program, or
// other flags and variables before it, so it is read as another env's.
func envRuns(words []string) ([]carried, bool) {
	text, i, ok := envSplits(words[1:])
	if !ok {
		return nil, true
	}
	split, all := wordsOf(text)
	return []carried{{at: span{i + 1, len(words)}, before: append([]string{"env"}, split...)}}, all
}

// envSplits is the text that args, an env's, have it split into words, and
// which of them comes after it.
func envSplits(args []string) (text string, next int, ok bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || len(a) < 2 || a[0] != '-' {
			break
		}
		if a[1] == '-' {
			name, value, given := strings.Cut(a, "=")
			switch {
			case name == "--split-string" && given:
				return value, i + 1, true
			case name == "--split-string":
				return wordAt(args, i+1), min(i+2, len(args)), i+1 < len(args)
			case !given && (name == "--unset" || name == "--chdir"):
				i++
			}
			continue
		}
		// The first letter of a group that takes a value has the rest of it for
		// its own, or the next word.
		j := strings.IndexAny(a, "SuCP")
		switch {
		case j < 0:
		case a[j] == 'S' && j+1 < len(a):
			return a[j+1:], i + 1, true
		case a[j] == 'S':
			return wordAt(args, i+1), min(i+2, len(args)), i+1 < len(args)
		case j+1 == len(a):
			i++
		}
	}
	return "", 0, false
}

// wordsOf is s split into words as a shell splits a line, and false where it
// was not read whole. What the words do is not read here.
func wordsOf(s string) (words []string, all bool) {
	r := &reading{left: shellBytes, ahead: shellAhead, guesses: shellGuesses, flat: true}
	(&lexer{r: r, t: &text{s: s}, vars: &variables{}}).read(0)
	for _, c := range r.commands {
		if c.level == 0 {
			words = append(words, c.words...)
		}
	}
	return words, !r.partial
}

// findRuns are the commands of a find's -exec and its kin. Its -delete is the
// rm of what it finds, and is read as one.
func findRuns(words []string) ([]carried, bool) {
	var at []span
	deletes := false
	for i := 1; i < len(words); i++ {
		switch {
		case words[i] == "-delete":
			deletes = true
		case findExecutes(words[i]):
			from := i + 1
			for i = from; i < len(words) && !endsExec(words, i); i++ {
			}
			if i > from {
				at = append(at, span{from, i})
			}
		}
	}
	if at == nil && !deletes {
		return nil, true
	}
	names, all := foundBy(words[1:], false)
	runs := make([]carried, 0, len(at)+1)
	for _, s := range at {
		runs = append(runs, carried{at: s, mark: "{}", names: names})
	}
	if deletes {
		runs = append(runs, carried{more: append([]string{"rm", "-rf"}, names...)})
	}
	return runs, all
}

func findExecutes(w string) bool { return oneOf(w, "-exec -execdir -ok -okdir") }

// endsExec is whether the word at i ends the command of an -exec: a ;, or a +
// after the place for the files.
func endsExec(words []string, i int) bool {
	return words[i] == ";" || words[i] == "+" && words[i-1] == "{}"
}

// foundBy is what a find run with args calls the files it finds, as far as its
// words say: each name it looks for in each place it looks, and the place itself
// where it takes all that is there, unless some of it was picked since. all is
// false where there are more of them than are read.
//
// **A pattern is not always what is found.** What comes after a ! is what the
// find leaves out, as what comes before a -prune is, and a search that names a
// key's file to step over it reads none. Nor does an -exec run on what the other
// side of an -o found: in `-name .env -o -name x -exec cat {} +` the cat is x's.
func foundBy(args []string, picked bool) (names []string, all bool) {
	i := 0
	for i < len(args) && oneOf(args[i], "-H -L -P") {
		i++
	}
	from := i
	for i < len(args) && !strings.HasPrefix(args[i], "-") && args[i] != "(" && args[i] != "!" {
		i++
	}
	places := args[from:i]
	if len(places) == 0 {
		places = []string{"."}
	}
	// side is where the patterns of the side of an -o being read begin, outside
	// any parentheses, open how many of those there are, and did whether that side
	// does something with what it finds. whole is whether nothing narrows that.
	var patterns []sought
	side, open, did, whole, short := 0, 0, false, !picked, false
	acts := slices.ContainsFunc(args[i:], findActs)
	for ; i < len(args); i++ {
		switch a := args[i]; {
		case a == "(":
			open++
		case a == ")":
			open--
		case a == "!" || a == "-not":
			i, whole = pastTest(args, i+1), false
		case a == "-o" || a == "-or":
			if open > 0 {
				continue
			}
			if acts && !did {
				patterns, whole = patterns[:side], false
			}
			side, did = len(patterns), false
		case oneOf(a, "-name -iname -path -ipath -wholename -iwholename"):
			i++
			patterns = append(patterns, soughtBy(wordAt(args, i), strings.HasPrefix(a, "-i"), !strings.HasSuffix(a, "name") || strings.HasSuffix(a, "wholename")))
		case a == "-regex" || a == "-iregex":
			i++
			s, read := soughtLike(wordAt(args, i), a == "-iregex", true)
			patterns, short = append(patterns, s), short || !read
		case a == "-mindepth" || a == "-maxdepth" || a == "-regextype":
			i++
		case a == "-type":
			i++
			whole = whole && wordAt(args, i) == "f"
		case findExecutes(a):
			did = true
			for i++; i < len(args) && !endsExec(args, i); i++ {
			}
		case findActs(a):
			did = true
		case !oneOf(a, "-a -and -depth -d -mount -xdev"):
			whole = false
		}
	}
	if len(patterns) == 0 && whole {
		return places[:min(len(places), foundNames)], len(places) <= foundNames
	}
	if len(patterns) == 0 {
		patterns = []sought{{pattern: "*"}}
	}
	names, all = inEach(places, patterns)
	return names, all && !short
}

// findActs is whether w is a find's way of doing something with what it found: with
// none, it writes the names of all of it.
func findActs(w string) bool {
	return findExecutes(w) || oneOf(w, "-delete -print -print0 -printf -ls")
}

// sought is a pattern of a search: for the name of a file, or for the whole of its
// path, which begins with the place searched, or with a * that stands for it. secret
// is one that a file a credential is kept in is looked for by.
type sought struct {
	pattern      string
	path, secret bool
}

// soughtBy is a pattern with a shell's wildcards, for a name or a path, which is
// matched in either case where fold says so.
func soughtBy(pattern string, fold, path bool) sought {
	s := sought{pattern: pattern, path: path}
	if fold {
		pattern = strings.ToLower(pattern)
	}
	s.secret = credname.Sought(pattern, path)
	return s
}

// inEach is each of patterns in each of places, up to as many as are read.
func inEach(places []string, patterns []sought) (in []string, all bool) {
	for _, place := range places {
		for _, s := range patterns {
			if len(in) == foundNames {
				return in, false
			}
			place := strings.TrimSuffix(place, "/") + "/"
			name := place + s.pattern
			if s.path && !strings.HasPrefix(s.pattern, "*") {
				name = s.pattern
			}
			// What it finds is there, and is a credential's by its own name and not by
			// the wildcards of the pattern.
			switch kept := credname.Path(name); {
			case s.secret && !kept:
				name = place + "credentials"
			case kept && !s.secret:
				name = place + "*"
			}
			in = append(in, name)
		}
	}
	return in, true
}

// wordAt is the word at i, and "" past the last.
func wordAt(words []string, i int) string {
	if i < len(words) {
		return words[i]
	}
	return ""
}

// pastTest is the last word of the test at i of a find: a parenthesis that
// closes the one there, the value of a test that takes one, or the test itself.
func pastTest(args []string, i int) int {
	if i < len(args) && args[i] == "(" {
		for open := 0; i < len(args); i++ {
			switch args[i] {
			case "(":
				open++
			case ")":
				if open--; open == 0 {
					return i
				}
			}
		}
		return i
	}
	if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && args[i+1] != ")" {
		return i + 1
	}
	return i
}

// fdRuns is the command of an fd's -x or -X, which is given the file found
// where nothing in it says where that goes.
func fdRuns(words []string) ([]carried, bool) {
	i := slices.IndexFunc(words, func(w string) bool { return oneOf(w, "-x --exec -X --exec-batch") })
	if i < 0 {
		return nil, true
	}
	to := i + 1
	for to < len(words) && words[to] != ";" {
		to++
	}
	if to == i+1 {
		return nil, true
	}
	run := carried{at: span{i + 1, to}, mark: "{}"}
	if !slices.ContainsFunc(words[i+1:to], func(w string) bool {
		return slices.ContainsFunc([]string{"{}", "{.}", "{/}", "{//}", "{/.}"}, func(mark string) bool { return strings.Contains(w, mark) })
	}) {
		run.more = []string{run.mark}
	}
	var all bool
	run.names, all = foundByFd(words[1:i])
	return []carried{run}, all
}

// foundByFd is foundBy for an fd run with args, whose pattern is a regular
// expression, matched anywhere in a name.
func foundByFd(args []string) (names []string, all bool) {
	pos := positionals(args, "-e", "--extension", "-t", "--type", "-d", "--max-depth", "-E", "--exclude", "-j", "--threads",
		"-S", "--size", "-o", "--owner", "--min-depth", "--exact-depth", "--changed-within", "--changed-before")
	looked, places, read := sought{pattern: "*"}, []string{"."}, true
	if len(pos) > 0 {
		looked, read = soughtLike(pos[0], true, false)
	}
	if len(pos) > 1 {
		places = pos[1:]
	}
	called := []sought{looked}
	if extensions := flagValues(args, "-e", "--extension"); len(extensions) > 0 {
		called = make([]sought, 0, len(extensions))
		for _, e := range extensions {
			k := soughtBy(looked.pattern+"."+e, true, false)
			k.secret = k.secret || looked.secret
			called = append(called, k)
		}
	}
	names, all = inEach(places, called)
	return names, all && read
}

// carry reads the command h that c, whose words from its program on words are,
// runs: once for each name of what it is run on. It leaves none of it among
// c's own words, which are what the judge of c reads, and whole is those with nothing
// taken out yet.
func (l *lexer) carry(c shellCommand, words, whole []string, h carried, notes []notedWord, hops int) {
	from := len(c.words) - len(words) + h.at.from - len(h.before)
	run := slices.Concat(h.before, whole[h.at.from:h.at.to], h.more)
	clear(words[h.at.from:h.at.to])
	var in []notedWord
	for _, n := range notes {
		if n.at -= from; !n.fed && n.at >= len(h.before) && n.at < len(h.before)+h.at.to-h.at.from {
			in = append(in, n)
		}
	}
	goes := c.goes
	if h.away {
		// Which directory that is, the files there would say.
		goes = nil
	}
	l.r.begin(c.level + 1)
	names := h.names
	if h.mark == "" || !slices.ContainsFunc(run, func(w string) bool { return strings.Contains(w, h.mark) }) {
		names = []string{""}
	}
	for _, name := range names {
		k, ok := l.r.filled(run, h.mark, name)
		if !ok {
			return
		}
		program, _ := programOf(k)
		l.run(shellCommand{words: k, level: c.level + 1, at: c.at, away: c.away || h.away, goes: goes}, program, reader{}, in, hops+1)
	}
}

// filled is words with name where mark stands for it, and false where as much
// was made of the command by then as may be (shellMade).
//
// Every word counts for all its letters, though a slice of them is made: one of
// them may be a script, which is read over again for each name.
func (r *reading) filled(words []string, mark, name string) ([]string, bool) {
	size := len(words) * wordBytes
	for _, w := range words {
		size += len(w)
	}
	if !r.make(size) {
		return nil, false
	}
	out := slices.Clone(words)
	for i, w := range words {
		switch {
		case mark == "":
		case w == mark:
			out[i] = name
		default:
			if n := strings.Count(w, mark); n > 0 {
				if !r.make(n * len(name)) {
					return nil, false
				}
				out[i] = strings.ReplaceAll(w, mark, name)
			}
		}
	}
	return out, true
}

// wordBytes is what a word takes beside its letters.
const wordBytes = 16

// make takes n bytes from what may be made beside the command, and reports
// whether it had them.
func (r *reading) make(n int) bool {
	if r.made -= n; r.made >= 0 {
		return true
	}
	r.made, r.partial = 0, true
	return false
}

// commandVariables are the variables whose value is a command that something
// runs: git, what shows its pages or edits its messages, the shell before each
// prompt.
const commandVariables = "GIT_SSH_COMMAND GIT_SSH GIT_EXTERNAL_DIFF GIT_ASKPASS SSH_ASKPASS GIT_EDITOR GIT_SEQUENCE_EDITOR GIT_PAGER " +
	"PAGER MANPAGER EDITOR VISUAL PROMPT_COMMAND"

// loadedVariables are the variables whose value is a file that is run before the
// program is: a library the system loads into it, the script of a shell that is
// given another.
const loadedVariables = "LD_PRELOAD DYLD_INSERT_LIBRARIES BASH_ENV"

// gitCommands are the keys of git's configuration whose value is a command, in
// lower case, as git compares them.
const gitCommands = "core.sshcommand core.pager core.editor core.askpass core.fsmonitor sequence.editor diff.external"

// namedCommand is a command that a variable, or a key of git's, names.
type namedCommand struct{ name, script string }

// namedBy are the commands that a line's variables name, and whether one of them
// has a file loaded, which is no command of the line and is not read: before are a
// command's words up to its program, where what is set for it alone is, and words
// those from it on.
//
// Whatever program comes after it: a line that sets one for a git that never
// opens a pager has still written down a command for the next that does.
func namedBy(before, words []string) (named []namedCommand, loads bool) {
	program := ""
	if len(words) > 0 {
		program = programName(words[0])
	}
	set := func(w string) {
		name, value, _ := strings.Cut(w, "=")
		switch name = strings.TrimSuffix(name, "+"); {
		case value == "":
		case oneOf(name, commandVariables):
			named = append(named, namedCommand{name, value})
		case oneOf(name, loadedVariables), name == "ENV" && isShell(program) && (strings.Contains(value, "/") || strings.HasPrefix(value, madeFile)):
			// ENV is a sh's file, and of anything else the name of where it is deployed.
			loads = true
		}
	}
	for _, w := range before {
		set(w)
	}
	switch program {
	case "export", "declare", "typeset", "readonly", "local":
		for _, w := range words[1:] {
			set(w)
		}
	case "git":
		named = append(named, gitSettings(words[1:])...)
	}
	return named, loads
}

// gitSettings are the commands that the -c of git's own flags, the ones before
// its command, name, those that a clone is given for what it makes, and the one that a
// config keeps for every git after it.
func gitSettings(args []string) (named []namedCommand) {
	set := func(key, value string) {
		if n, ok := gitSetting(strings.ToLower(key), value); ok {
			named = append(named, n)
		}
	}
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		if !slices.Contains(gitValued, args[i]) {
			continue
		}
		if i++; args[i-1] == "-c" {
			key, value, _ := strings.Cut(wordAt(args, i), "=")
			set(key, value)
		}
	}
	args = args[min(i, len(args)):]
	switch wordAt(args, 0) {
	case "clone":
		for _, s := range flagValues(args, "-c", "--config") {
			key, value, _ := strings.Cut(s, "=")
			set(key, value)
		}
	case "config":
		pos := positionals(args[1:], "-f", "--file", "--blob", "-t", "--type", "--default", "--comment", "--value")
		if len(pos) > 2 && pos[0] == "set" {
			pos = pos[1:]
		}
		if len(pos) > 1 {
			set(pos[0], pos[1])
		}
	}
	return named
}

// gitSetting is the command that value is for key, one of git's configuration, and
// false where it is none. An alias is a command of git's, and one of the shell's
// behind a !, which a credential helper that is not the name of one is too.
func gitSetting(key, value string) (namedCommand, bool) {
	script, shell := strings.CutPrefix(value, "!")
	alias, helper := strings.HasPrefix(key, "alias."), strings.HasPrefix(key, "credential.") && strings.HasSuffix(key, ".helper")
	switch {
	case value == "":
	case (alias || helper) && shell, oneOf(key, gitCommands), strings.HasPrefix(key, "pager."):
		return namedCommand{key, script}, true
	case alias:
		return namedCommand{key, "git " + value}, true
	}
	return namedCommand{}, false
}

// runNamed reads the command n, which c sets.
//
// **The ssh that git connects with is git's connection**, and git's rule says
// whether that sends: a fetch told which key to use is still a fetch. So it goes
// by the name of the setting, which has no rule, and only its words are judged.
func (l *lexer) runNamed(n namedCommand, c shellCommand) {
	from := len(l.r.commands)
	l.sub(n.script, c.at, l.away || c.away, false)
	for i := from; i < len(l.r.commands); i++ {
		l.r.commands[i].set = true
	}
	if oneOf(n.name, "GIT_SSH_COMMAND GIT_SSH core.sshcommand") {
		l.r.connecting(from, n.name)
	}
}

// connecting has the commands read since the from-th go by name where they are an ssh:
// the connection of the program that they are given to.
func (r *reading) connecting(from int, name string) {
	for _, k := range r.commands[min(from, len(r.commands)):] {
		if words, _ := programOf(k.words); len(words) > 0 && programName(words[0]) == "ssh" {
			words[0] = name
		}
	}
}
