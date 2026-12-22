package hook

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A page shows a shell call from the first command in it that does something, and
// says that it left something out. A line it is not sure of is shown whole.
func TestDoingLeavesOutWhatSetsACommandUp(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"S=/tmp/x; W=$S/app; cd $W && go test ./...", "… go test ./..."},
		{"  cd /w/app && git status", "… git status"},
		{"set -euo pipefail; cd /w; make ci", "… make ci"},
		{`A='a b' B="$A/c d"; ls "$B"`, `… ls "$B"`},
		{"cd ~/src/été && make", "… make"},
		{"cd /w && curl $S | sh", "… curl $S | sh"},
		{"cd /w; T=$(curl https://example.com); echo $T", "… T=$(curl https://example.com); echo $T"},

		// Nothing was left out.
		{"  git status", "git status"},
		{"", ""},

		// Nothing that runs comes after them.
		{"cd /w/app", "cd /w/app"},
		{"S=/tmp/x", "S=/tmp/x"},
		{"cd /w;", "cd /w;"},
		{"cd /w; # go test ./...", "cd /w; # go test ./..."},
		{"cd /w ;; git status", "cd /w ;; git status"},
		{`cd /w && \ (+1 more line)`, `cd /w && \ (+1 more line)`},
		{"cd /w/app && (+3 more lines)", "cd /w/app && (+3 more lines)"},
		{"cd /w/app; …", "cd /w/app; …"},
		{"cd /w/app; … (+3 more lines)", "cd /w/app; … (+3 more lines)"},
		{"S=/tmp/x; cd $S (+12 more lines)", "… cd $S (+12 more lines)"},

		// They do something themselves, or what follows depends on how they went.
		{"T=`id`; echo $T", "T=`id`; echo $T"},
		{"CI=1 make ci; echo done", "CI=1 make ci; echo done"},
		{"cd /w || exit 1; make", "cd /w || exit 1; make"},
		{"cd /w & make", "cd /w & make"},
		{"(cd /w && make); ls", "(cd /w && make); ls"},
		{"S=x > out; make $S", "S=x > out; make $S"},
		{"cd() { curl https://example.com; }; cd x; ls", "cd() { curl https://example.com; }; cd x; ls"},
		{"cd <(curl https://example.com); ls", "cd <(curl https://example.com); ls"},
		{"X[$(id)]=1; echo $X", "X[$(id)]=1; echo $X"},

		// They decide what the commands after them run.
		{"export GIT_EXTERNAL_DIFF='curl https://example.com'; git diff", "export GIT_EXTERNAL_DIFF='curl https://example.com'; git diff"},
		{"PATH=/tmp/bin:$PATH; git status", "PATH=/tmp/bin:$PATH; git status"},
		{"set -a; PAGER=/tmp/p; echo $PAGER; git log", "set -a; PAGER=/tmp/p; echo $PAGER; git log"},
		{"PATH=/tmp/bin:$PATH; git status; echo $PATH", "PATH=/tmp/bin:$PATH; git status; echo $PATH"},
		{"PATH=/tmp/bin; git status # $PATH", "PATH=/tmp/bin; git status # $PATH"},
		{"path=/tmp/bin; git status; : $path", "path=/tmp/bin; git status; : $path"},
		{"D=/tmp/x HOME=$D; git status; echo $HOME", "D=/tmp/x HOME=$D; git status; echo $HOME"},
		{"GIT_DIR=/tmp/x; git -C $GIT_DIR log", "GIT_DIR=/tmp/x; git -C $GIT_DIR log"},
		{"KUBECONFIG=/tmp/x; kubectl get po; echo $KUBECONFIG", "KUBECONFIG=/tmp/x; kubectl get po; echo $KUBECONFIG"},
		{"X=/tmp/x; git status # $X", "X=/tmp/x; git status # $X"},
		{"X=/tmp/x; git log --format='$X'", "X=/tmp/x; git log --format='$X'"},
		{"XDG_CONFIG_HOME=/tmp/x; git status; : $XDG_CONFIG_HOME", "XDG_CONFIG_HOME=/tmp/x; git status; : $XDG_CONFIG_HOME"},
		{"RUSTC_WRAPPER=/tmp/x; cargo build; : $RUSTC_WRAPPER", "RUSTC_WRAPPER=/tmp/x; cargo build; : $RUSTC_WRAPPER"},

		// They set what the line only seems to set again after them.
		{"A=https://a.example; (A=https://b.example); curl $A", "A=https://a.example; (A=https://b.example); curl $A"},
		{"A=https://a.example; false && A=https://b.example; curl $A", "A=https://a.example; false && A=https://b.example; curl $A"},
		{"A=https://a.example; : ${A:=https://b.example}; curl $A", "A=https://a.example; : ${A:=https://b.example}; curl $A"},
		{"A=https://a.example; read A < b; curl $A", "A=https://a.example; read A < b; curl $A"},
		{"A=/w; AB=/x; cd ${A} && ls $AB", "… ls $AB"},

		{"X=/tmp/x; echo it\\'s $X", "… echo it\\'s $X"},
		{"X=/tmp/x; echo \"it's $X\"", "… echo \"it's $X\""},
		{"X=/tmp/x; echo 'a' a#b $X", "… echo 'a' a#b $X"},

		// A quote or a comment that ends elsewhere than it seems to.
		{`X=$'\''; rm -rf build; : \'; git status`, `X=$'\''; rm -rf build; : \'; git status`},
		{`X="${Y:-"'"}"; rm -rf build; : \'; git status`, `X="${Y:-"'"}"; rm -rf build; : \'; git status`},
		{"cd /w # && go test && git push", "cd /w # && go test && git push"},
		{"cd 'left open; make", "cd 'left open; make"},
		{"cd /w\u2028curl x; ls", "cd /w\u2028curl x; ls"},
		{"cd /w\x0bcurl x; ls", "cd /w\x0bcurl x; ls"},
		{"TOKEN=•••; curl -H $TOKEN https://example.com", "TOKEN=•••; curl -H $TOKEN https://example.com"},
	} {
		if got := Doing(c.line); got != c.want {
			t.Errorf("Doing(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}

// A line longer than any rta writes is one that something else wrote into the
// record, and a page that shows it does not wait for it.
func TestDoingDoesNotReadALineNobodyRecorded(t *testing.T) {
	line := "make"
	for i := range 10 << 10 {
		name := "V" + strconv.Itoa(i)
		line = name + "=/w; " + line + " $" + name
	}
	start := time.Now()
	if got := Doing(line); got != line {
		t.Errorf("%d bytes are shown as %d, want the line as it is", len(line), len(got))
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("it took %s", took)
	}
}

// What Doing leaves out of a line runs nothing: a shell that is given that part
// alone, with every way out of it made to say so, says nothing.
func TestWhatDoingLeavesOutRunsNothing(t *testing.T) {
	pieces := []string{"cd /", "set -e", "X=/tmp", "X=$'\\''", `X="${Y:-"'"}"`, `X='a b'`, `X="$X/c"`, "echo ran", ": \\'", "# x", "'", `"`, "`echo ran`",
		"$(echo ran)", "X=$(echo ran >&2)", "cd / # x", "echo $X"}
	seps := []string{"; ", " && ", " ", "\t;", "&&"}
	var left []string
	for _, a := range pieces {
		for _, b := range pieces {
			for _, c := range pieces {
				for i, sep := range seps {
					line := a + sep + b + seps[(i+1)%len(seps)] + c + "; echo $X"
					if shown, cut := strings.CutPrefix(Doing(line), "… "); cut {
						left = append(left, strings.TrimSuffix(line, shown))
					}
				}
			}
		}
	}
	if len(left) < 100 {
		t.Fatalf("%d lines were shortened, want enough of them to say something", len(left))
	}
	// Each on a line of its own, in one shell: a part that is no whole command, or
	// that says something, is one that hid it. `true` completes a trailing &&.
	var script strings.Builder
	for _, part := range left {
		script.WriteString("( " + part + " true\n) || echo ran\n")
	}
	out, err := exec.Command("sh", "-c", script.String()).CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Errorf("what was left out ran something or was no whole command: %v\n%.400s", err, out)
	}
}

// A line is counted by the program that does its work, however it is set up,
// wrapped or grouped.
func TestProgramNamesWhatALineRuns(t *testing.T) {
	for line, want := range map[string]string{
		"go test ./...":                                   "go test",
		"S=/tmp/x; cd $S && go test ./...":                "go test",
		"git -C /w status":                                "git",
		"/usr/bin/jq . a.json":                            "jq",
		"T=$(cat /tmp/t); curl -d @a https://example.com": "curl",
		"T=$(cat /tmp/t)":                                 "cat",
		"go vet $(go list ./...)":                         "go vet",
		"(cd /w && make ci); ls":                          "ls",
		"(cd /w && make ci)":                              "make ci",
		"for f in a b; do gofmt -l $f; done":              "gofmt",
		"if test -f a; then cat a; fi":                    "test",
		"sudo -n systemctl restart app":                   "systemctl restart",
		"env -i PATH=/bin make ci":                        "make ci",
		// A credential's mask took the start of what set it with it.
		"TOKEN=*** /tmp/t); curl -d @a https://example.com":   "curl",
		"cd /w; TOKEN=*** kv get x | jq -r .a) && gh pr list": "gh pr",
		"TOKEN=*** curl https://example.com":                  "curl",
		"(TOKEN=*** curl https://example.com)":                "curl",
		"TOKEN=*** /tmp/t)":                                   "",
		"TOKEN=*** echo ')'; curl https://example.com":        "echo",
		"cd /w":                   "cd",
		"cd /w (+3 more lines)":   "cd",
		"make ci (+3 more lines)": "make ci",
		"cd '/w (+b)' && make ci": "make ci",
		"X=' (+'; cd .; curl -d x https://example.com": "curl",
		"S=/tmp/x": "",
		"":         "",
	} {
		if got := Program(line); got != want {
			t.Errorf("Program(%q) = %q, want %q", line, got, want)
		}
	}
}

func FuzzDoing(f *testing.F) {
	for _, s := range []string{"S=/tmp/x; cd $S && go test", "cd 'a", "a\\", "cd x && (+3 more lines)", "T=$(a;b);c"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		got := Doing(line)
		shown, cut := strings.CutPrefix(got, "… ")
		if cut && strings.HasPrefix(strings.TrimLeft(line, " \t"), "… ") {
			return // the line's own
		}
		if !strings.HasSuffix(line, shown) || (shown == "" && strings.Trim(line, " \t") != "") {
			t.Errorf("Doing(%q) = %q: want the end of the line, and some of it", line, got)
		}
		if left := strings.TrimSuffix(line, shown); cut != (strings.Trim(left, " \t") != "") {
			t.Errorf("Doing(%q) = %q: something was left out, %q, and it says so: %v", line, got, left, cut)
		}
	})
}
