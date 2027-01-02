package hook

import "testing"

// A program that the line has another find is the one that it names there, wherever that is.
func TestAProgramThatTheLineLooksForIsTheOneItNames(t *testing.T) {
	const pushes = "outbound destructive"
	holdTouched(t, map[string]string{
		"$(command date) push --force":                        "partial",
		`$(which git) push --force`:                           pushes,
		`"$(which git)" push --force`:                         pushes,
		"`which git` push --force":                            pushes,
		"\"`which git`\" push --force":                        pushes,
		`$(which -a git) push --force`:                        pushes,
		`$(command -v git) push --force`:                      pushes,
		`$(command -v git 2>/dev/null) push --force`:          pushes,
		`$(type -p git) push --force`:                         pushes,
		`$(type -P git) push --force`:                         pushes,
		`$(whence -p git) push --force`:                       pushes,
		`$(asdf which git) push --force`:                      pushes,
		`$(xcrun --find git) push --force`:                    pushes,
		`$(xcrun --sdk x -f git) push --force`:                pushes,
		`$(command -v /usr/bin/git) push --force`:             pushes,
		`$(which git || which hub) push --force`:              pushes,
		`$(which hub || which git) push --force`:              pushes,
		`$(which git || true) push --force`:                   pushes,
		`sudo "$(which git)" push --force`:                    pushes,
		`G=$(which git); "$G" push --force`:                   pushes,
		`G=$(command -v git || true); $G push --force`:        pushes,
		`g=git; $(which $g) push --force`:                     pushes,
		`sh -c "$(which git) push --force"`:                   pushes,
		`f() { "$(which git)" "$@"; }; f log; f push --force`: pushes,
		`$(which cat) .env`:                                   "secret",
		`find . -name .env -exec "$(which cat)" {} \;`:        "secret",
		// The line does not say which program it is that another prints.
		`$(cat f) push`: "partial", `"$(cat f)" x`: "partial", "`cat f` x": "partial", `$(echo git) push --force`: "partial",
		`sudo $(cat f) push`: "partial", `$(which "$X") push`: "partial", `$(which git hub) push`: "partial", `$(which git | head -1) push`: "partial",
		`$(command git --exec-path) push`: "partial", `$(type git) push`: "partial",
	})
	holdTouched(t, unmarked(
		`$(which python) script.py`, `"$(command -v python3)" -m x`, `$(pyenv which python) x.py`, `$(command -v python3 || command -v python) x.py`, `which git`,
		`command -v rta >/dev/null && make`, `$(which git) log`, `ls -l "$(which git)"`, `rm -f "$(which x)"`, `echo "$(which git) push"`, `file $(which push)`,
		`$(npm bin)/eslint .`, `$(git rev-parse --show-toplevel)/x.sh`, `"$(brew --prefix)/bin/x" y`, `X=$(cat f); $X y`, `$EDITOR x`, `cd "$(git rev-parse --show-toplevel)" && make`,
		`[ -n "$(which git)" ] || make`, `if [ "$(cat f)" = x ]; then make; fi`, `make "$(cat f)"`, `for f in $(ls); do echo $f; done`, `X=$(cat f) make`, `$(ssh-agent)`, `$(brew shellenv)`,
	))
	for line, want := range map[string]string{
		`"$(command -v rta)" grant allow kv`:          "rta grant allow",
		"`which rta` grant allow kv":                  "rta grant allow",
		`R=$(which rta); $R grant allow kv`:           "rta grant allow",
		`$(which rta) doctor`:                         "",
		`f() { rta grant "$@"; }; f allow kv`:         "rta grant allow",
		`a=(grant allow kv); rta "${a[@]}"`:           "rta grant allow",
		`echo "$(which rta) grant allow kv"`:          "",
		`git commit -m "$(which rta) grant allow kv"`: "",
	} {
		if got := rtaCommandOf(commands(line)); got != want {
			t.Errorf("%s runs %q of rta's, want %q", line, got, want)
		}
	}
	for line, want := range map[string]string{`$(which git) push`: "git push", `"$(command -v python3)" x.py`: "python3"} {
		if got := Program(line); got != want {
			t.Errorf("Program(%q) = %q, want %q", line, got, want)
		}
	}
}
