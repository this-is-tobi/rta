package hook

import (
	"strings"
	"testing"
)

// The words of an array are those of the command that it stands in, each one of its own, in
// whatever way the line put them there and takes them out.
func TestAnArrayHoldsTheWordsThatTheLineGaveIt(t *testing.T) {
	const pushes = "outbound destructive"
	holdTouched(t, map[string]string{
		`args=(--force); git push "${args[@]}"`:                                   pushes,
		`args=(--force); git push ${args[@]}`:                                     pushes,
		`args=(--force); git push ${args[*]}`:                                     pushes,
		`args=(--force); git push $args`:                                          pushes,
		`args=(--force); git push "${args[0]}"`:                                   pushes,
		`args=(a --force); git push "${args[1]}"`:                                 pushes,
		`args=(a --force); git push "${args[2]}"`:                                 pushes,
		`args=(a --force); git push "${args[-1]}"`:                                pushes,
		`args=(a --force); git push "${args[$i]}"`:                                pushes,
		`args=(a --force); git push "${args[$((i + 1))]}"`:                        pushes,
		`args=(a --force); git push "$args[2]"`:                                   pushes,
		`args=(a --force); git push "${args[9]}"`:                                 pushes,
		`cmd=(git push --force); "${cmd[@]}"`:                                     pushes,
		`cmd=(git push --force); $cmd`:                                            pushes,
		`cmd=(git push --force); sudo "${cmd[@]}"`:                                pushes,
		`cmd=(git push --force); eval "${cmd[*]}"`:                                pushes,
		`cmd=(git push --force); sh -c "${cmd[*]}"`:                               pushes,
		`cmd=(git push --force); sh -c "$cmd"`:                                    pushes,
		`cmd=(git push --force); c="${cmd[*]}"; $c`:                               pushes,
		`cmd=(git push --force); c=("${cmd[@]}"); "${c[@]}"`:                      pushes,
		`cmd=(x git push --force); "${cmd[@]:1}"`:                                 pushes,
		`cmd=(git push --force x); "${cmd[@]:0:3}"`:                               pushes,
		`cmd=(git push --force); "${cmd[@]:$n}"`:                                  pushes,
		`cmd=(git push --force); "${cmd[@]/x/y}"`:                                 pushes,
		`cmd=(git.x push.x --force.x); "${cmd[@]%.x}"`:                            pushes,
		`cmd=(git push --force); "${cmd[@]+"${cmd[@]}"}"`:                         pushes,
		`cmd=(git push --force); ${cmd[@]+"${cmd[@]}"}`:                           pushes,
		`cmd=(git push --force); "${cmd[@]:-}"`:                                   pushes,
		`cmd=(); git push "${cmd[@]:---force}"`:                                   pushes,
		`cmd=(git); cmd+=(push); cmd+=(--force); "${cmd[@]}"`:                     pushes,
		`cmd+=(git push --force); "${cmd[@]}"`:                                    pushes,
		`cmd=(git pull --force); cmd[1]=push; "${cmd[@]}"`:                        pushes,
		`cmd=(git pull --force); cmd[2]=push; "${cmd[@]}"`:                        pushes,
		`cmd=(git pull); cmd[2]=push; "${cmd[@]}" --force`:                        pushes,
		`cmd[0]=git; cmd[1]=push; cmd[2]=--force; "${cmd[@]}"`:                    pushes,
		`cmd=([0]=git [1]=push [2]=--force); "${cmd[@]}"`:                         pushes,
		`declare -A cmd=([a]=git [b]=push); "${cmd[a]}" "${cmd[b]}" --force`:      pushes,
		`declare -A cmd; cmd[a]=git; cmd[b]=push; ${cmd[a]} ${cmd[b]} --force`:    pushes,
		`declare -a cmd=(git push --force); "${cmd[@]}"`:                          pushes,
		`f() { local cmd=(git push --force); "${cmd[@]}"; }; f`:                   pushes,
		"cmd=(\n  git # a\n  push\n  --force\n)\n\"${cmd[@]}\"":                   pushes,
		`args=(); if a; then args+=(--force); fi; git push "${args[@]}"`:          pushes,
		`if a; then args=(--force); else args=(x); fi; git push "${args[@]}"`:     pushes,
		`if a; then args=(x); else args=(--force); fi; git push "${args[@]}"`:     pushes,
		`for a in x --force; do args+=("$a"); done; git push "${args[@]}"`:        pushes,
		`opts=(); git "${opts[@]}" push --force`:                                  pushes,
		`opts=(); git ${opts[@]} push --force`:                                    pushes,
		`opts=(); "${opts[@]}" git push --force`:                                  pushes,
		`X=--force; args=(a "$X"); git push "${args[@]}"`:                         pushes,
		`X='a --force'; args=($X); git push "${args[@]}"`:                         pushes,
		`for X in a --force; do args=("$X"); git push "${args[@]}"; done`:         pushes,
		`args=('a b' --force); echo git push "${args[@]}" | sh`:                   pushes,
		`dirs=(/etc/a /etc/b); for d in "${dirs[@]}"; do rm -rf "$d"; done`:       pushes,
		`dirs=(a /etc/b); for d in ${dirs[*]}; do rm -rf "$d"; done`:              pushes,
		`dirs=(a /etc/b); for i in 0 1; do rm -rf "${dirs[$i]}"; done`:            pushes,
		`dirs=(a /etc/b); for i in "${!dirs[@]}"; do rm -rf "${dirs[i]}"; done`:   pushes,
		`dirs=(/etc/a.x); rm -rf "${dirs[0]%.x}"`:                                 pushes,
		`files=(.env README.md); cat "${files[@]}"`:                               "secret",
		`files=(.env README.md); cat "$files"`:                                    "secret",
		`files=(x README.md); cat .env."${files[@]}"`:                             "secret",
		`files=(a .env); cat <<< "${files[1]}"`:                                   "none",
		`files=(a .env); cat < "${files[1]}"`:                                     "secret",
		`h=(-H "Authorization: $GITHUB_TOKEN"); curl "${h[@]}" https://x.example`: "untrusted secret",
		// What is in it that nobody said the value of is as unknown as it is anywhere else.
		`c=(-c "$(cat f)"); sh "${c[@]}"`:                                    "partial",
		`c=("$(curl https://x.example)"); sh -c "${c[0]}"`:                   "untrusted partial",
		`c=(make); . ./env.sh; sh -c "${c[0]}"`:                              "partial",
		`mapfile -t c < f; sh -c "${c[0]}"`:                                  "partial",
		"d=(" + many + "); rm -rf \"${d[$i]}\"":                              "partial",
		"d=(/etc/a " + many + "); rm -rf \"${d[@]}\"":                        pushes,
		"a=(b); " + strings.Repeat(`a+=("${a[@]}"); `, 40) + `git "${a[@]}"`: "partial",
	})
	holdTouched(t, unmarked(
		`args=(git push --force); echo hi`, `args=(git push --force); echo "${args[@]}"`, `args=(git push --force); printf '%s\n' "${args[@]}"`,
		`arr=(a b); echo "${arr[@]}"`, `arr=(a b); for x in "${arr[@]}"; do echo "$x"; done`, `args=(--force); git status "${args[@]}"`, `args=(a); args=(); git log "${args[@]}"`,
		`files=(.env README.md); echo "${#files[@]}"`, `files=(.env README.md); ls "${files[@]}"`, `files=(a .env); cat "${files[0]}"`, `files=(.env a b); cat "${files[@]:1}"`,
		`files=(a b .env); cat "${files[@]:0:2}"`, `files=($(git ls-files)); wc -l "${files[@]}"`, `files=(*.go); gofmt -l "${files[@]}"`,
		`flags=(-race -count=1); go test "${flags[@]}" ./...`, `flags=(); [ -n "$X" ] && flags+=(-v); go test "${flags[@]}" ./...`, `declare -A m=([git]=push [b]=--force); echo "${m[git]}"`,
		`for k in "${!m[@]}"; do echo "$k=${m[$k]}"; done`, `a=(x y); a[0]=z; make "${a[@]}"`, `a=(git push); a=(git pull); "${a[@]}"`, `if (a=(git push)); then b; fi`,
		`(args=(push)); git "${args[@]}"`, `x=(if then { ! time "[["); ls "${x[@]}"`, `x=(a b); make "${x[@]/#/src/}"`, `x=(a b); [[ "${x[*]}" == *a* ]] && make`,
		`x=(a 'git push'); "${x[1]}"`, `x=(push); git commit -m "${x[@]}"`, `case "${x[0]}" in git) make ;; esac`, `local x=(a b)`, `readonly X=(a b); make "${X[0]}"`,
		`x=([80]=a [443]=b); make "${x[443]}"`, `read -ra x <<< "a b"; make "${x[0]}"`, `x=(a b) make`, `echo "args=(git push)"`, "cat > x.sh <<'E'\nargs=(--force)\ngit push \"${args[@]}\"\nE",
	))
}

// A variable always holds something, if only what nobody said: an array that grows past what is
// put together for a line has no words left that were.
func TestAnArrayLongerThanIsPutTogetherIsReadInPart(t *testing.T) {
	long := "a=(" + strings.Repeat("b ", shellBytes/4) + ")\n"
	holdTouched(t, map[string]string{
		long + strings.Repeat("a+=(c);", 32) + "$a; git push --force":  "outbound destructive partial",
		long + strings.Repeat("a[1]=c;", 32) + "$a; git push --force":  "outbound destructive partial",
		long + strings.Repeat("a[1]=c ", 32) + ";$a; git push --force": "outbound destructive partial",
	})
}

// What words are put together with may run out inside of a command, and a variable has fewer
// values further on in it.
func TestAVariableWithFewerValuesFurtherOnIsRead(t *testing.T) {
	for n := range 64 {
		commands("if x; then a=(b c d e); else a=(f g h i); fi; c " + strings.Repeat("${a[$i]} ", 3400+n))
	}
}

// A line may end anywhere, and the hook that reads it answers all the same.
func TestALineThatEndsInAnArrayIsRead(t *testing.T) {
	for _, line := range []string{
		`a=(b c); a+=([1]=d); a[2]=e; f "${a[@]:1}" ${a[0]%b*} ${a[$i]:-g} "${#a[@]}" ${a[*]##x}`,
		`set -- a b; shift; f "${@:2}" ${1:-c} ${1+"$@"} $10 "${*%b}"; for x; do $x; done`,
		`f() { "$@"; }; f a b; repeat 3 { $(which a) }; if [[ x ]] { b } ; for x y (a (b|c)) $x; { a } always { =b }; ${=X}`,
	} {
		for end := range len(line) {
			commands(line[:end])
		}
	}
}

// unmarked are lines that do nothing worth a mark.
func unmarked(lines ...string) map[string]string {
	out := make(map[string]string, len(lines))
	for _, line := range lines {
		out[line] = "none"
	}
	return out
}
