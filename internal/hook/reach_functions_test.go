package hook

import (
	"strings"
	"testing"
)

// What a shell is given behind its script is what "$@" and $1 are in it.
func TestAScriptHoldsTheArgumentsThatTheLineGivesIt(t *testing.T) {
	const pushes = "outbound destructive"
	holdTouched(t, map[string]string{
		`bash -c '"$@"' _ git push --force`:                                    pushes,
		`bash -c '$@' _ git push --force`:                                      pushes,
		`bash -c '$*' _ git push --force`:                                      pushes,
		`bash -c 'eval "$*"' _ git push --force`:                               pushes,
		`sh -c '"$0" "$@"' git push --force`:                                   pushes,
		`sh -c 'git "$1" "$2"' _ push --force`:                                 pushes,
		`sh -c 'git push ${1}' _ --force`:                                      pushes,
		`sh -c 'git push ${1:-x}' _ --force`:                                   pushes,
		`sh -c 'git push ${2:---force}' _ x`:                                   pushes,
		`sh -c 'git push ${1%.x}' _ --force.x`:                                 pushes,
		`sh -c 'git push ${1+"$@"}' _ --force`:                                 pushes,
		`sh -c '"${@:2}"' _ x git push --force`:                                pushes,
		`sh -c 'shift; "$@"' _ x git push --force`:                             pushes,
		`sh -c 'shift 2; "$@"' _ x y git push --force`:                         pushes,
		`sh -c 'x=$1; shift; "$@"' _ x git push --force`:                       pushes,
		`sh -c 'sh -c "$1"' _ 'git push --force'`:                              pushes,
		`sh -c 'X=$(echo; "$@")' _ git push --force`:                           pushes,
		`sudo sh -c '"$@"' _ git push --force`:                                 pushes,
		`docker exec c sh -c '"$@"' _ git push --force`:                        pushes,
		`X=git; sh -c '"$@"' _ "$X" push --force`:                              pushes,
		`a=(git push --force); sh -c '"$@"' _ "${a[@]}"`:                       pushes,
		`sh -c 'for d; do rm -rf "$d"; done' _ a /etc/b`:                       pushes,
		`sh -c 'for d do rm -rf "$d"; done' _ a /etc/b`:                        pushes,
		`sh -c 'for d in "$@"; do rm -rf "$d"; done' _ a /etc/b`:               pushes,
		`sh -c 'while [ $# -gt 0 ]; do rm -rf "$1"; shift; done' _ a /etc/b`:   pushes,
		`sh -c 'while a; do shift; rm -rf "$1"; done' _ a b /etc/b`:            pushes,
		`set -- git push --force; "$@"`:                                        pushes,
		`set -- push --force; git "$1" "$2"`:                                   pushes,
		`set -e -o pipefail push; git "$1" --force`:                            pushes,
		`set -- push; set -- "$@" --force; git "$@"`:                           pushes,
		`echo 'git push $1' > x.sh; bash x.sh --force`:                         pushes,
		`echo 'git push $1' > x.sh; chmod +x x.sh; ./x.sh --force`:             pushes,
		`echo 'git push $1' > x.sh; . ./x.sh --force`:                          pushes,
		"cat > x.sh <<'E'\n\"$@\"\nE\nsh x.sh git push --force":                pushes,
		`find /etc -name old -exec sh -c 'rm -rf "$1"' _ {} \;`:                pushes,
		`find /etc -name old -exec sh -c 'rm -rf "$0"' {} \;`:                  pushes,
		`find /etc -name old -exec sh -c 'for f; do rm -rf "$f"; done' _ {} +`: pushes,
		`find ~/.ssh -type f -exec sh -c 'cat "$1"' _ {} \;`:                   "secret",
		`xargs sh -c 'rm -rf "$@"' _ <<< /etc/a`:                               pushes,
		`echo /etc/a | xargs -I{} sh -c 'rm -rf "$1"' _ {}`:                    pushes,
		`sh -c 'cat "$1"' _ .env`:                                              "secret",
		`sh -c 'sh -c "$1"' _ "$X"`:                                            "partial",
		`sh -c 'sh -c "$1"' _ "$(cat f)"`:                                      "partial",
		`sh -c 'sh -c "$2"' _ make`:                                            "partial",
		"echo 'git push $1' | bash -s x --force":                               "outbound partial",
		"bash -s git push --force <<'E'\n\"$@\"\nE":                            "partial",
		`ls | xargs sh -c 'sh -c "$1"' _`:                                      "partial",
	})
	holdTouched(t, unmarked(
		`sh -c 'echo "$@"' _ git push --force`, `sh -c 'echo "$1"; make' _ 'git push'`, `bash -c 'cd "$1" && make' _ web`, `sh -c 'for f in "$@"; do gofmt "$f"; done' _ a b`,
		`sh -c '"$@"' _ make test`, `sh -c 'shift; "$@"' _ git make push`, `sh -c 'shift; echo "$@"' _ git push`, `sh -c 'git log "$1"' _ --force`, `sh -c 'git "$2"' _ push log`,
		`sh -c "sh -c 'echo \$1'" _ 'git push'`, `"$@"`, `git log "$@"`, `set -e; "$@"`, `set -euo pipefail`, `set -- a b; echo "$1"`, `set -- git push; set -- make; "$@"`,
		`ls | xargs sh -c 'gofmt "$@"' _`, `find . -name '*.go' -exec sh -c 'gofmt -l "$1"' _ {} \;`, "cat > x.sh <<'E'\n\"$@\"\nE\nchmod +x x.sh",
		"cat > x.sh <<'E'\ngit push \"$1\"\nE", `awk '{ print $1 }' x`, `sh -c 'awk "{ print \$1 }" x' _ push`, `sh -c 'while [ $# -gt 0 ]; do echo "$1"; shift; done' _ git push`,
		`sh -c 'case "$1" in push) make ;; esac' _ git`, `echo 'make $1' > x.sh; bash x.sh git push`,
		"bash -s a b <<'E'\nmake\nE", "bash -s <<'E'\nmake \"$1\"\nE", `sh -c 'for t; do echo "$t"; done' _ a`, `set -- a; for token; do echo "$token"; done`,
	))
}

// What a function is given is what "$@" and $1 are in it, wherever in the line it stands.
func TestAFunctionIsReadWithWhatItIsCalledWith(t *testing.T) {
	const pushes = "outbound destructive"
	holdTouched(t, map[string]string{
		`run() { "$@"; }; run git push --force`:                                                           pushes,
		`run() { echo "+ $*"; "$@"; }; run git push --force`:                                              pushes,
		`function run { "$@"; }; run git push --force`:                                                    pushes,
		`function run() { "$@"; }; run git push --force`:                                                  pushes,
		"run()\n{\n  \"$@\"\n}\nrun git push --force":                                                     pushes,
		`run () ( "$@" ); run git push --force`:                                                           pushes,
		`run() if a; then "$@"; fi; run git push --force`:                                                 pushes,
		`run() "$@"; run git push --force`:                                                                pushes,
		`run() { local c=$1; shift; "$c" "$@"; }; run git push --force`:                                   pushes,
		`run() { "$@"; }; X=1 run git push --force`:                                                       pushes,
		`run() { "$@"; }; time run git push --force`:                                                      pushes,
		`run() { "$@"; }; if a; then run git push --force; fi`:                                            pushes,
		`run() { "$@"; }; (cd x && run git push --force)`:                                                 pushes,
		`run() { "$@"; }; x=$(run git push --force)`:                                                      pushes,
		`run() { "$@"; }; a=(git push --force); run "${a[@]}"`:                                            pushes,
		`run() { "$@"; }; for c in log push; do run git $c --force; done`:                                 pushes,
		`run() { "$@"; }; eval 'run git push --force'`:                                                    pushes,
		`run() { "$@"; }; trap 'run git push --force' EXIT`:                                               pushes,
		`run() { bash -c "$*"; }; run git push --force`:                                                   pushes + " partial",
		`run() { sh -c "$1"; }; run 'git push --force'`:                                                   pushes + " partial",
		`try() { run "$@"; }; run() { "$@"; }; try git push --force`:                                      pushes,
		`main() { run git push --force; }; run() { "$@"; }; main`:                                         pushes,
		`main() { try git push --force; }; try() { run "$@"; }; run() { "$@"; }; main`:                    pushes,
		`if a; then run() { "$@"; }; else run() { echo "$@"; }; fi; run git push --force`:                 pushes,
		`run() { echo "$@"; }; run() { "$@"; }; run git push --force`:                                     pushes,
		`retry() { until "$@"; do sleep 1; done; }; retry git push --force`:                               pushes,
		`retry() { n=$1; shift; for i in $(seq $n); do "$@" && return; done; }; retry 3 git push --force`: pushes,
		`f() { if a; then shift; f "$@"; else "$@"; fi; }; f x git push --force`:                          pushes + " partial",
		`git() { command git "$@"; }; git push --force`:                                                   pushes,
		`wipe() { rm -rf "$1"; }; wipe /etc/a`:                                                            pushes,
		`wipe() { rm -rf "${1:?}"/*; }; wipe /etc/a`:                                                      pushes,
		`wipe() { local d=$1; rm -rf "$d"; }; wipe a; wipe /etc/a`:                                        pushes,
		`wipe() { local d; for d in "$@"; do rm -rf "$d"; done; }; wipe a /etc/a`:                         pushes,
		`go_to() { cd "$1"; }; go_to /etc; rm -rf a`:                                                      pushes,
		`set_f() { F=$1; }; set_f .env; cat "$F"`:                                                         "secret",
		`show() { cat "$1"; }; show .env`:                                                                 "secret",
		`show() { cat "$1"; }; f=.env; show "$f"`:                                                         "secret",
		`run() { "$@"; }; echo 'git push --force' | run bash`:                                             pushes,
		`run() { "$@"; }; run sh -c "$X"`:                                                                 "partial",
		// One that calls itself is read up to a bound, and what is left may be a command.
		`f() { shift; f "$@"; "$@"; }; f a b c d e f g make`: "partial",
	})
	holdTouched(t, unmarked(
		`run() { "$@"; }`, `run() { "$@"; }; run`, `run() { "$@"; }; run make test`, `run() { "$@"; }; run echo git push --force`, `run() { echo "$@"; }; run git push --force`,
		`run() { "$@"; }; echo run git push`, `run() { "$@"; }; command run git push`, `log() { printf '%s\n' "$*" >&2; }; log "git push --force"; make`,
		`wipe() { rm -rf "$1"; }; wipe ./out`, `wipe() { rm -rf "$1"; }; echo wipe /etc/a`, `f() { echo "$1"; }; g() { git log "$1"; }; f push; g main`, `f() { shift; make "$@"; }; f git push`,
		`walk() { for f in "$1"/*; do [ -d "$f" ] && walk "$f"; done; }; walk .`, `fact() { [ "$1" -le 1 ] && echo 1 || echo $(($1 * $(fact $(($1 - 1))))); }; fact 5`,
		`F=log; f() { local F=$1; }; f push; git "$F"`, `f() { set -- a; git "$@"; }; f push`, `die() { echo "$1" >&2; exit 1; }; [ -f x ] || die "no x, run git push"`,
		`f() { awk '{ print $1 }' "$1"; }; f x`, `usage() { echo "usage: $0 git push"; }; usage x`, "cat > x.sh <<'E'\nrun() { \"$@\"; }\nrun git push --force\nE",
		`parse() { while [ $# -gt 0 ]; do case "$1" in -o) O=$2; shift 2 ;; *) shift ;; esac; done; }; parse -o out x; make "$O"`, `f() { sh -c 'echo "$1"' _ x; }; f 'git push'`,
		"f() { bash <<'E'\n\"$@\"\nE\n}; f git push --force", `f() { echo '"$@"' | bash; }; f git push`, `echo '"$@"' > x.sh; f() { bash x.sh; }; f git push`,
		`f() { g() { echo "$1"; }; g "$1"; }; f 'git push'`, `run() { "$@"; }; set -- git push; run make`,
	))
}

// A script whose functions call each other is read for as long as any other.
func TestCallsInCallsAreReadUpToABound(t *testing.T) {
	var deep, wide strings.Builder
	for i := range 40 {
		name := strings.Repeat("f", i+1)
		deep.WriteString(name + "() { f" + name + ` "$@"; }; `)
		wide.WriteString(name + "() { f" + name + ` "$@"; f` + name + ` "$@"; }; `)
	}
	holdTouched(t, map[string]string{
		deep.String() + "f x":                              "partial",
		wide.String() + "f x":                              "partial",
		"f() { f \"$@\" a; f \"$@\" b; f c \"$@\"; }; f x": "none",
	})
}
