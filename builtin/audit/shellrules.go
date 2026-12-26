package audit

import (
	"slices"
	"strings"
	"sync"
	"unicode"
)

// What a rule for commands leaves to whoever writes the command.
//
// Such a rule says how a command begins, and goes on with a wildcard. `git *` is a decision
// about git and `bash *` is none, since bash runs what it is given, and between the two there
// are as many spellings as a stranger cares to try: `sudo -u root *`, `"bash" *`, `.venv/bin/*`.
// So what is in front of the wildcard has to be of a plain kind that can be read for sure, and
// is one for any command where it is not. Where a word of it can be two things, because nobody
// here knows whether a flag takes the next word for its value, it is read both ways, and one
// that leaves something open is enough.

// runner is how a program that runs what it is given is given it.
type runner int

const (
	// runsAFile takes a file of code, and what is behind that is for the code. runsAProgram
	// takes a program and its words, and runsBehindOne does behind one more word: how long, in
	// what directory, on which host. runsBehindDashes does behind `--`, with anything before it.
	runsAFile runner = iota + 1
	runsAProgram
	runsBehindOne
	runsBehindDashes
	// runsALine takes one text or makes one of its words, for a shell to read, and there a mark
	// ends the first command and begins another.
	runsALine
	// goesOn is a name that is one of these with the word behind it, and none by itself.
	goesOn
)

// runners are those programs by their names, in small letters and without a version. A list,
// and so not all of them: what it has are shells, the languages people have on a machine to work
// on, what starts another program, and what fetches a package to run it. Of one that does many
// things only the part that does this is here, so that `npm *` is a decision as `git *` is.
//
// The hook that reads what an agent runs has a table of the same programs (internal/hook), for
// which of the words are the command. One that is in either of them has a line in
// internal/runners, by which the tests hold the other to it.
var runners = sync.OnceValue(func() map[string]runner {
	out := map[string]runner{}
	for how, names := range map[runner]string{
		runsAFile: "sh bash zsh dash ash ksh mksh csh tcsh fish pwsh nu node nodejs bun deno python pypy perl ruby php lua luajit tclsh expect " +
			"julia elixir osascript rscript r tsx ts-node source . yash osh oil elvish xonsh rbash powershell " +
			"oksh ysh jshell scala clojure clj bb babashka racket sbcl octave ocaml erl runghc runhaskell",
		runsAProgram: "env xargs command builtin exec sudo doas nohup time nice ionice setsid stdbuf unshare nsenter busybox toybox arch " +
			"caffeinate strace ltrace fakeroot setpriv systemd-run pkexec runuser unbuffer rlwrap cross-env noglob nocorrect - npx bunx pnpx uvx pipx " +
			"valgrind lldb entr watchexec chrt numactl prlimit cgexec linux32 linux64 uname26 i386 x86_64 firejail bwrap proot sandbox-exec eatmydata torsocks " +
			"proxychains proxychains4 tini dumb-init chpst softlimit daemonize start-stop-daemon srun mpirun mpiexec wine sshpass screen lima dotenv " +
			"chronic torify xvfb-run dbus-run-session xcrun xterm alacritty rtk",
		runsBehindOne:    "timeout chroot setarch flock script su sg faketime su-exec gosu s6-setuidgid taskset envchain",
		runsBehindDashes: "onchange gnome-terminal",
		runsALine:        "eval ssh watch parallel trap sem mosh autossh hyperfine nix-shell at batch nodemon chokidar concurrently ansible",
	} {
		for name := range strings.FieldsSeq(names) {
			out[name] = how
		}
	}
	for how, names := range map[runner][]string{
		runsAFile: {"deno run", "go run", "-m timeit", "-m pdb", "-m cprofile", "-m profile", "-m trace", "-m runpy", "dotnet fsi", "dotnet script"},
		runsAProgram: {"npm exec", "npm x", "npm init", "npm create", "pnpm dlx", "pnpm exec", "pnpm create", "yarn dlx", "yarn exec", "yarn create",
			"bun x", "bun create", "uv run", "uv tool run", "pipx run", "poetry run", "pdm run", "pipenv run", "bundle exec",
			"hatch run", "pixi run", "rye run", "conda run", "mamba run", "micromamba run", "asdf exec", "rbenv exec", "pyenv exec", "jenv exec", "fnm exec", "volta run",
			"nix run", "flatpak run", "heroku run", "perf stat", "perf record", "perf trace", "goenv exec", "nodenv exec", "opam exec", "stack exec",
			"cabal exec", "lerna exec", "foreman run", "honcho run", "devbox run", "devcontainer exec", "git bisect run",
			"doppler run", "infisical run", "dotenvx run", "teller run", "rtk bypass", "rtk proxy", "rtk run", "rtk err", "rtk test", "rtk summary"},
		runsBehindOne: {"direnv exec", "docker run", "docker exec", "docker container run", "docker container exec", "docker compose run",
			"docker compose exec", "docker-compose run", "docker-compose exec", "podman run", "podman exec", "podman container run", "podman container exec",
			"podman compose run", "podman compose exec", "nerdctl run", "nerdctl exec", "nerdctl container run", "nerdctl container exec",
			"nerdctl compose run", "nerdctl compose exec", "kubectl exec", "kubectl run", "kubectl debug", "oc exec", "oc run", "oc debug", "oc rsh",
			"nvm exec", "rustup run", "aws-vault exec", "limactl shell", "multipass exec", "lxc exec", "incus exec"},
		runsBehindDashes: {"mise exec", "mise x", "rtx exec", "rtx x", "op run", "chamber exec", "rta kv exec"},
		runsALine: {"deno eval", "nix develop", "nix shell", "vagrant ssh", "tsh ssh", "colima ssh", "gh codespace ssh", "gh cs ssh",
			"gcloud compute ssh", "gcloud beta compute ssh", "gcloud alpha compute ssh", "minikube ssh", "fly ssh console", "flyctl ssh console",
			"aws ecs execute-command", "adb shell", "sops exec-env", "sops exec-file", "cargo watch", "git submodule foreach", "git filter-branch",
			"tmux new", "tmux new-session", "tmux new-window", "tmux neww", "tmux split-window", "tmux splitw", "tmux respawn-pane", "tmux respawnp",
			"tmux respawn-window", "tmux respawnw", "tmux display-popup", "tmux popup", "tmux run-shell", "tmux run", "tmux if-shell", "tmux if",
			"tmux pipe-pane", "tmux pipep", "tmux send-keys", "tmux send"},
	} {
		for _, name := range names {
			out[name] = how
			for at, c := range name {
				if begins := name[:at]; c == ' ' && out[begins] == 0 {
					out[begins] = goesOn
				}
			}
		}
	}
	return out
})

// shellWords are those of the shell itself that have a command behind them. OpenCode holds a rule
// against the whole of a command that it cannot take apart, so one can begin like this there.
var shellWords = strings.Fields("if then else elif while until do for select case function coproc not and or begin")

// programNames are the first words of their names, and programRunners those that are one by that
// word alone. They are what a wildcard in a name can be finished as, and so without the few of the
// second kind that begin with a g: `g* status`, for git, would be a rule for those as well.
var (
	programNames = sync.OnceValue(func() []string {
		var out []string
		for name, how := range runners() {
			if !strings.Contains(name, " ") && name != "-m" && (how == goesOn || name[0] != 'g') {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out
	})
	programRunners = sync.OnceValue(func() []string {
		return slices.DeleteFunc(slices.Clone(programNames()), func(name string) bool { return !isRunner(name) })
	})
)

// standAlone are flags that take no value, for the programs that people write a rule with one
// for: `npx -y prettier *` says what runs, and only who knows that -y is all of it can tell.
var standAlone = sync.OnceValue(func() map[string][]string {
	return map[string][]string{
		"arch":         {"-arm64", "-x86_64"},
		"caffeinate":   {"-d", "-i", "-m", "-s", "-u"},
		"env":          {"-", "-i", "-0", "-v"},
		"go run":       {"-race", "-v", "-x", "-a"},
		"rtk":          {"-v", "-vv", "-vvv", "--verbose", "--skip-env"},
		"sudo":         {"-A", "-b", "-E", "-H", "-i", "-k", "-K", "-n", "-P", "-S", "-s"},
		"xargs":        {"-0", "-r", "-t", "-p", "-x"},
		"time":         {"-p", "-l", "-v"},
		"timeout":      {"-f", "-p", "-v", "--foreground", "--preserve-status"},
		"flock":        {"-n", "-x", "-s", "-e", "-u", "-o", "-F"},
		"taskset":      {"-c", "--cpu-list", "-a", "--all-tasks", "-p", "--pid"},
		"script":       {"-q", "-a", "-e", "-f"},
		"npx":          {"-y", "--yes", "--no", "--no-install", "-q", "--quiet"},
		"bunx":         {"--bun"},
		"npm exec":     {"-y", "--yes", "--no"},
		"uv run":       {"--frozen", "--locked", "--isolated", "--no-project", "--no-sync", "--no-dev"},
		"docker run":   {"--rm", "--init", "-d", "-i", "-t", "-it", "-ti"},
		"docker exec":  {"-d", "-i", "-t", "-it", "-ti"},
		"kubectl exec": {"-i", "-t", "-it", "-ti", "--stdin", "--tty"},
		"node": {"--test", "--watch", "--no-warnings", "--enable-source-maps", "--experimental-strip-types", "--experimental-vm-modules",
			"--inspect", "--inspect-brk"},
		"docker compose exec": {"-T", "-d"},
		"docker compose run":  {"--rm", "-T", "-d"},
	}
})

// takesMore is how many words flag, one for the program name, has behind the first, so that none
// of them is taken for the program: `bwrap --bind / / *`.
func takesMore(name, flag string) int {
	var two bool
	switch name {
	case "bwrap":
		if flag == "--overlay" {
			return 2
		}
		two = slices.Contains([]string{"--setenv", "--bind", "--bind-try", "--dev-bind", "--dev-bind-try", "--ro-bind", "--ro-bind-try", "--bind-fd",
			"--ro-bind-fd", "--file", "--bind-data", "--ro-bind-data", "--symlink", "--chmod"}, flag)
	case "mpirun", "mpiexec":
		two = slices.Contains([]string{"-mca", "--mca", "-gmca", "--gmca", "-env", "-genv"}, flag)
	case "nix run":
		two = slices.Contains([]string{"--option", "--override-input", "--override-flake", "--arg", "--argstr"}, flag)
	}
	if two {
		return 1
	}
	return 0
}

// takesAlone reports whether flag, one for the program name, is all there is of it.
func takesAlone(name, flag string) bool {
	switch {
	case slices.Contains(standAlone()[name], flag), strings.Contains(flag, "="):
		return true
	case slices.Contains([]string{"sh", "bash", "zsh", "dash", "ksh"}, name):
		return flag != "-" && strings.Trim(flag[1:], "aefhiklmnpuvxBCEHPT") == ""
	case name == "python":
		return flag != "-" && strings.Trim(flag[1:], "bBdEhiIOPqRsSuvVx") == ""
	case name == "stdbuf":
		return len(flag) > 2 && strings.IndexByte("ioe", flag[1]) >= 0
	}
	// A number behind a letter is its value: `xargs -n1`, `nice -10`.
	digits := strings.TrimLeftFunc(flag[1:], unicode.IsLetter)
	return digits != "" && len(flag)-len(digits) <= 2 && strings.Trim(digits, "0123456789") == ""
}

// reach is what a rule leaves to the one who writes the command, from nothing on.
type reach int

const (
	// reachNamed: the rule says what runs, and leaves the words that program gets.
	reachNamed reach = iota
	// reachFile: it leaves which file of code runs, as far as the name of one goes on from what
	// the rule has of it, and reachProgram which program does.
	reachFile
	reachProgram
	// reachAny: what is given to something that runs it, or a text nobody here can read for sure.
	reachAny
)

// shellFront is what stands in front of the first wildcard of a rule for commands: the words
// that are whole, and what there is of the one that the wildcard is in.
type shellFront struct {
	words []string
	begun string
	// openCode says that the rule is one of OpenCode's, to which a backslash in a command is a
	// slash, so that a slash here can be a mark the shell takes away: `ba/sh *` lets `ba\sh …` run.
	openCode bool
}

// frontOf is what front says, split where a blank is.
func frontOf(front string, openCode bool) shellFront {
	f := shellFront{words: strings.Split(front, " "), openCode: openCode}
	if !openCode {
		f.words = shellWordsOf(front)
	}
	last := len(f.words) - 1
	f.words, f.begun = f.words[:last], f.words[last]
	f.words = slices.DeleteFunc(f.words, func(w string) bool { return w == "" })
	return f
}

// shellWordsOf splits front as a shell does, where a blank in quotes or behind a backslash is
// one of its word: the exec of `kubectl --context="a b" exec *` is the word behind the flag. A
// quote that nothing closes goes on to the wildcard, and past it.
func shellWordsOf(front string) []string {
	var words []string
	begin, quote := 0, byte(0)
	for i := 0; i < len(front); i++ {
		switch c := front[i]; {
		case c == '\\' && quote != '\'':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ' ':
			words, begin = append(words, front[begin:i]), i+1
		}
	}
	return append(words, front[begin:])
}

// isPlain reports whether f has nothing in it but words, the first of which can be a program.
// A shell reads each of those as it is written, and finds one command in all of them.
func (f shellFront) isPlain() bool {
	for i, w := range append(slices.Clone(f.words), f.begun) {
		if i == 0 && !namesAProgram(w) || i > 0 && !isAWord(w) {
			return false
		}
	}
	return true
}

// namesAProgram reports whether w can be the name of a program, one in the home among them. No
// letter but those of ASCII: a file system can have it that another is the same as one of them.
func namesAProgram(w string) bool {
	return strings.IndexFunc(strings.TrimPrefix(w, "~/"), func(r rune) bool {
		return r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._/+-:@,%", r)
	}) < 0
}

// isAWord is that of a word behind the program, which can have a value in it, or the braces
// that stand for one.
func isAWord(w string) bool {
	return strings.IndexFunc(strings.Replace(strings.TrimPrefix(w, "~/"), "{}", "", 1), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._/+-:@,%=", r)
	}) < 0
}

// commandWay is one way to read the words so far: which program the next one is for. valued says
// that a flag goes before it which may take it, and more how many that one takes behind it.
type commandWay struct {
	how    runner
	name   string
	valued bool
	more   int
}

// leaves is how much f leaves open, by every way to read it.
func (f shellFront) leaves() reach {
	ways := []commandWay{{how: runsAProgram}}
	for _, w := range f.words {
		var next []commandWay
		for _, way := range ways {
			for _, then := range f.behind(way, w) {
				if then.how == runsALine {
					return reachAny
				}
				if !slices.Contains(next, then) {
					next = append(next, then)
				}
			}
		}
		if ways = next; len(ways) == 0 {
			return reachNamed
		}
	}
	most := reachNamed
	for _, way := range ways {
		most = max(most, f.leftBy(way))
	}
	return most
}

// behind are the ways to go on from way behind the word w, none where that says what runs.
func (f shellFront) behind(way commandWay, w string) []commandWay {
	plain := f.unquoted(w)
	switch {
	case way.valued && !isAWord(w):
		if way.how == goesOn {
			way.valued = false
			return []commandWay{way} // the flag's, whatever is in it
		}
		return []commandWay{{how: runsALine}} // code, and nobody here says where it ends
	case way.more > 0:
		way.more--
		return []commandWay{way}
	case way.valued:
		way.valued = false
		return append(f.behind(way, w), way)
	case way.name != "" && plain == "--":
		if way.how == runsBehindDashes {
			way.how = runsAProgram
		}
		return []commandWay{way}
	case way.name != "" && f.isFlag(plain):
		return f.flagged(way, strings.TrimLeft(plain, "/"))
	case way.how == runsBehindDashes:
		return []commandWay{way}
	case way.how == runsBehindOne:
		return []commandWay{{how: runsAProgram, name: way.name + " …"}}
	case strings.Contains(w, "=") && slices.Contains([]string{"env", "sudo", "cross-env"}, way.name):
		return []commandWay{way}
	case way.how == runsAFile && whatIsGiven().MatchString(strings.ToLower(strings.ReplaceAll(plain, "/", ""))):
		return []commandWay{{how: runsALine}}
	case way.how == runsAFile || way.how == goesOn:
		return f.named(way.name, w)
	case way.name == "" && f.openCode && slices.Contains(shellWords, w):
		return []commandWay{{how: runsALine}}
	case !namesAProgram(plain) && (plain == w || !isOneText(w)):
		if w == "{}" || way.name == "" && !strings.ContainsAny(w, "$`") {
			return nil // no name, so the flag before it takes it
		}
		return []commandWay{{how: runsALine}}
	}
	return append(f.named(way.name, w), f.named("", w)...)
}

// isOneText reports whether w is a text in quotes from its first letter to its last with nothing
// in it that a shell puts something else for, as the path of a program with a blank in it is.
func isOneText(w string) bool {
	return len(w) > 1 && strings.IndexByte(`"'`, w[0]) >= 0 && strings.IndexByte(w[1:], w[0]) == len(w)-2 && !strings.ContainsAny(w, "$`\\")
}

// whatIsGiven is the path of what a program is given to read, which is no file of its own,
// without its slashes: the code is behind the command then, as in `bash /dev/stdin <<< …`. And
// namesOfThose is that of the directory it is in.
var (
	whatIsGiven  = lazily(`(devstdin|(dev|self)fd[0-9]+)$`)
	namesOfThose = lazily(`(dev|fd)$`)
)

// flagged are those behind a flag of the program that way is for.
func (f shellFront) flagged(way commandWay, flag string) []commandWay {
	switch {
	case way.name == "command" && (flag == "-v" || flag == "-V"):
		return nil // which says where a program is, and runs none
	case (way.name == "python" || way.name == "uv run") && strings.HasSuffix(flag, "m") && !strings.HasPrefix(flag, "--") && !strings.ContainsAny(flag, "cWX"):
		return []commandWay{{how: runsAProgram, name: "-m"}}
	case takesAlone(way.name, flag):
		return []commandWay{way}
	}
	way.valued, way.more = true, takesMore(way.name, flag)
	return []commandWay{way}
}

// named is the program that w is, or that it is with the name before it, if it is a runner.
func (f shellFront) named(before, w string) []commandWay {
	var ways []commandWay
	names := f.names(w)
	if before != "" {
		names = names[len(names)-1:] // the whole word, as `bun ./x` runs a file where `bun x` runs a package
		if !f.openCode && strings.Contains(w, "/") {
			return nil
		}
	}
	for _, name := range names {
		if before != "" {
			name = before + " " + name
		}
		if how := runners()[name]; how != 0 && !slices.Contains(ways, commandWay{how: how, name: name}) {
			ways = append(ways, commandWay{how: how, name: name})
		}
	}
	return ways
}

// leftBy is what is left of the command where way has come to the wildcard.
func (f shellFront) leftBy(way commandWay) reach {
	begun := f.unquoted(f.begun)
	switch {
	case way.name != "" && begun != "" && slices.ContainsFunc(f.named(way.name, begun), func(is commandWay) bool { return is.how != goesOn }):
		return reachAny // the wildcard is at the end of the word that runs something: `docker exec*`
	case way.how == goesOn:
		// Whether or not a flag takes the next word, there is no more in it than in a rule for the
		// program with nothing behind it: `git -C *` leaves what `git *` does.
		return reachNamed
	case strings.ContainsAny(begun, "$`") && way.how != runsAFile:
		return reachAny // a name that the shell puts there
	case way.name == "" && begun != "":
		return reachProgram
	case begun == "" || way.valued || way.how == runsBehindOne || way.how == runsBehindDashes || f.isFlag(begun):
		return reachAny
	case way.how == runsAFile:
		dir := begun[:strings.LastIndexByte(begun, '/')+1]
		if (strings.HasPrefix(dir, "/") || strings.Contains(dir, "..")) && namesOfThose().MatchString(strings.ToLower(strings.ReplaceAll(dir, "/", ""))) {
			return reachAny
		}
		return reachFile
	}
	return reachProgram
}

// unquoted is w as the shell has it, where what holds the rule against a command has it so too.
// Where it does not, f has no mark in it that would have to be taken away (isPlain).
func (f shellFront) unquoted(w string) string {
	if f.openCode || !strings.ContainsAny(w, `"'\`) {
		return w
	}
	return strings.NewReplacer(`"`, "", `'`, "", `\`, "").Replace(w)
}

func (f shellFront) isFlag(w string) bool {
	return strings.HasPrefix(w, "-") || f.openCode && strings.HasPrefix(strings.TrimLeft(w, "/"), "-")
}

// names are what the program w can be called: the last part of its path, in small letters as a
// file system may have it, and without a version. Where a slash can be a mark that the shell
// takes away, the parts before that as well.
func (f shellFront) names(w string) []string {
	parts := strings.Split(f.unquoted(w), "/")
	name, names := "", []string{}
	for _, part := range slices.Backward(parts) {
		name = part + name
		names = append(names, withoutVersion(strings.ToLower(strings.ToUpper(name))))
		if !f.openCode || len(name) > longestRunner {
			break
		}
	}
	return names
}

// longestRunner is more than any of them is long, with its version.
const longestRunner = 64

func withoutVersion(name string) string {
	switch name {
	case "gchroot", "genv", "gnice", "gnohup", "gstdbuf", "gtime", "gtimeout", "gxargs":
		return name[1:] // GNU's, as a Mac has them beside its own
	}
	if runners()[name] != 0 {
		return name
	}
	if at := strings.IndexByte(name, '@'); at > 0 {
		name = name[:at]
	}
	if bare := strings.TrimRight(name, ".0123456789"); bare != name {
		return strings.TrimSuffix(bare, "-")
	}
	return name
}

// How a Bash permission rule of Claude Code bounds the shell.
const (
	// shellScoped: the rule names commands, or is not a shell's at all.
	shellScoped = iota
	// shellOpen: every command, as the bare rule and its argument-less spellings.
	shellOpen
	// shellInterpreter: an interpreter and anything after it, which runs any command.
	shellInterpreter
	// shellAnyPath: whatever is in a directory, or can be named from there.
	shellAnyPath
)

// shellRule reads a Claude Code permission rule for how much of a shell it
// allows.
//
// Only the bare `Bash` was graded, so rewriting the flagged entry as `Bash(*)`
// turned the row green and `Bash(sh:*)` never had one. `*`, `:*` and `**` in the
// brackets say nothing about which command and are the bare rule. What is an interpreter,
// alone or with only its flags (`sh -c`, `python3 -c`), and then a wildcard, is the interpreter
// running anything: `Bash(git status:*)` is a decision about git, and `Bash(python3 script.py)`
// about one script.
//
// It takes a command apart before it holds a rule against each part, and asks about one it
// cannot, so what is in quotes or behind a mark here opens nothing by itself. What says which
// program runs has to be plain here too, and a variable set in front of it is passed over, as
// it does.
func shellRule(rule string) int {
	rule = strings.TrimSpace(rule)
	name, args, bracketed := strings.Cut(rule, "(")
	if !strings.EqualFold(strings.TrimSpace(name), "bash") {
		return shellScoped
	}
	if !bracketed {
		return shellOpen
	}
	args, closed := strings.CutSuffix(strings.TrimSpace(args), ")")
	if !closed {
		return shellScoped
	}
	args = strings.TrimSpace(args)
	if args != "" && strings.Trim(args, "*: ") == "" {
		return shellOpen
	}
	if prefix, whole := strings.CutSuffix(args, ":*"); whole {
		args = prefix + " *"
	}
	front, _, wildcard := strings.Cut(strings.Join(strings.Fields(args), " "), "*")
	if !wildcard {
		return shellScoped
	}
	f := frontOf(front, false)
	for len(f.words) > 0 && strings.IndexByte(f.words[0], '=') > 0 {
		f.words = f.words[1:]
	}
	if len(f.words) == 0 && f.begun == "" {
		if front != "" {
			return shellInterpreter
		}
		return shellScoped
	}
	switch left := f.leaves(); {
	case left == reachAny, left == reachProgram && beginsRunner(f.unquoted(f.begun)):
		return shellInterpreter
	case left != reachNamed && strings.HasSuffix(f.begun, "/"):
		return shellAnyPath
	}
	return shellScoped
}

// isRunner reports whether a program is one by its name alone.
func isRunner(name string) bool {
	how := runners()[name]
	return how != 0 && how != goesOn
}

// beginsRunner reports whether the name of one can go on from begun.
func beginsRunner(begun string) bool {
	name := strings.ToLower(begun[strings.LastIndexByte(begun, '/')+1:])
	return isRunner(withoutVersion(name)) || name != "" && slices.ContainsFunc(programRunners(), func(runner string) bool { return strings.HasPrefix(runner, name) })
}
