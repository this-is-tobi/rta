package hook

import (
	"strings"
	"testing"
)

// zsh has shorter forms of a loop and of a test, and its own name for where a program is, and
// what stands in one is a command as in any other.
func TestWhatTheShortFormsOfZshRunIsRead(t *testing.T) {
	const pushes = "outbound destructive"
	holdTouched(t, map[string]string{
		"repeat 3 git push --force":                          pushes,
		"repeat $n git push --force":                         pushes,
		"repeat 3 { git push --force }":                      pushes,
		"repeat 3; do git push --force; done":                pushes,
		"repeat 3 do git push --force; done":                 pushes,
		"repeat 3\ndo\ngit push --force\ndone":               pushes,
		"repeat 2 repeat 2 git push --force":                 pushes,
		"if [[ -f x ]] { git push --force }":                 pushes,
		"if [[ -f x ]] git push --force":                     pushes,
		"if [[ -f x ]] { make } else { git push --force }":   pushes,
		"if [[ -f x ]] { make } elif [[ y ]] { cat .env }":   "secret",
		"while [[ -f x ]] { git push --force }":              pushes,
		"until [[ -f x ]] { git push --force }":              pushes,
		"if (( x > 1 )) { git push --force }":                pushes,
		"=git push --force":                                  pushes,
		"sudo =git push --force":                             pushes,
		"=cat .env":                                          "secret",
		"for d (/etc/a /etc/b) rm -rf $d":                    pushes,
		"for d (/etc/a b) { rm -rf $d }":                     pushes,
		"for d (b /etc/a); do rm -rf $d; done":               pushes,
		"foreach d (/etc/a b)\nrm -rf $d\nend":               pushes,
		"for f do cat .env; done":                            "secret",
		"select d (/etc/a b) rm -rf $d":                      pushes,
		`run() { "$@" }; run git push --force`:               pushes,
		`() { "$@" } git push --force`:                       pushes,
		`() { rm -rf "$1" } /etc/a`:                          pushes,
		"F=.env; f() { F=x }; cat $F":                        "secret",
		"for d (a " + many + ") { rm -rf $d }":               "partial",
		"for d (a\n/etc/b # c\n) rm -rf $d":                  pushes,
		"for d (${X:-/etc/a} b) rm -rf $d":                   pushes,
		"for d (/etc/(a|b)) rm -rf $d":                       pushes,
		"(for d (/etc/(a|b)) rm -rf $d)":                     pushes,
		"for a d (x /etc/a) rm -rf $d":                       pushes,
		"for d in /etc/a b; { rm -rf $d }":                   pushes,
		"set a /etc/a; repeat 2 { rm -rf $1; shift }":        pushes,
		"f() { if [[ x ]] { make } }; git push --force":      pushes,
		"f() { echo } ; rm -rf \"$1\"; }; f /etc/a":          "partial",
		"{ make } always { git push --force }":               pushes,
		"f() { if [[ x ]] rm -rf \"$1\" }; f /etc/a":         pushes,
		"a=(git push --force *(N)); \"${a[@]}\"":             pushes,
		"a=(/etc/(a|b) (c)); rm -rf $a":                      pushes,
		"for X in x /etc; do a=($X/a(N) b); rm -rf $a; done": pushes,
		"f() { " + strings.Repeat("if [[ x ]] ", groupsInside) + "rm -rf \"$1\" }; f /etc/a": "partial",
		"C='git push --force'; ${=C}":                       pushes,
		"C='push --force'; git $=C":                         pushes,
		"F=.env; cat ${~F}":                                 "secret",
		"C=make; for C (a 'git push --force') sh -c \"$C\"": pushes,
	})
	holdTouched(t, unmarked(
		"repeat 3 echo hi", "repeat 3 { echo hi }", "repeat 3; do echo hi; done", "echo repeat 3 git push", "echo \"repeat 3 git push\"", "make repeat 3",
		"while a; do repeat 2; do b; done; c; done", "if [[ -f x ]]; then make; fi", "[[ -f x ]] && make", "[[ -f x ]] > /dev/null || make", "[[ -f x && -f y ]]\nmake",
		"[[ \"git push\" == $x ]]", "if [[ -f x ]] { echo git push }", "while [[ $n -lt 3 ]]; do n=$((n+1)); done", "[[ a == b ]] # git push", "[ a = b ]",
		"echo =git push", "test $a = git", "make A==b", "{ make }", "{ make; }", "{ echo a }; make", "echo '}' git push", "echo {a,b} {} }", "C=make; ${=C} all", "a=(*.(go|md)(N)); wc -l $a", "a=(echo (x) git push --force); \"${a[@]}\"", "[[ $x == \"]]\" || $x < .env ]]", "{ make } always { echo hi } && ls", "f() { { a\n} always {\nb\n} }", "echo a$=b ${=}", "[[ $x == \"]]\" ]] && make", "git stash show stash@{0}",
		"F=.env; f() { local F=x }; f; F=a; cat $F", "for f (a b) echo $f", "for f (*.go) gofmt -l $f", "for f (git push) echo $f",
		"for f do gofmt -l $f; done", "for f in do done; do echo $f; done", "f() (cd a && make)", "for f (*.(go|md)) wc -l $f", "x=$(for f (a b) echo $f)",
	))
}

// Nor do they hide that it is a consent of the person which the line gives.
func TestAConsentInAShortFormOfZshIsSeen(t *testing.T) {
	for _, line := range []string{"=rta grant allow kv", "repeat 2 rta grant allow kv", "if [[ -f x ]] { rta grant allow kv }", "for a (kv) rta grant allow $a"} {
		if got := rtaCommandOf(commands(line)); got != "rta grant allow" {
			t.Errorf("%q: %q, want rta grant allow", line, got)
		}
	}
}
