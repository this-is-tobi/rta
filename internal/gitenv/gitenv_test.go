package gitenv

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The git on this machine says which variables are local to a repository. One that a later
// git adds is to be read and placed: in Elsewhere, or here with the reason it stays.
func TestWhatGitCallsLocalToARepositoryIsLeftOut(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git on $PATH")
	}
	out, err := exec.Command(gitBin, "rev-parse", "--local-env-vars").Output()
	if err != nil {
		t.Fatal(err)
	}
	local := strings.Fields(string(out))
	if !slices.Contains(local, "GIT_DIR") {
		t.Fatalf("git lists %v, without GIT_DIR", local)
	}
	for _, name := range local {
		if kept := name == "GIT_CONFIG_COUNT"; slices.Contains(Elsewhere, name) == kept {
			t.Errorf("%s: left out %t, want %t", name, !kept, kept)
		}
	}
}

func TestWhatReachesAServerStays(t *testing.T) {
	stays := []string{
		"PATH=/bin", "GIT_SSH_COMMAND=ssh -i a=b", "GIT_SSH=ssh", "GIT_SSH_VARIANT=ssh", "GIT_SSL_CAINFO=ca.pem",
		"GIT_ASKPASS=ask", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL=g", "GIT_CONFIG_SYSTEM=s", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.proxy", "GIT_CONFIG_VALUE_0=http://proxy.corp:3128",
		"HTTPS_PROXY=http://proxy.corp:3128", "GIT_EXEC_PATH=/opt/git", "GIT_PROTOCOL_FROM_USER=0", "GIT_DIRECTORY=x",
	}
	given := []string{}
	for i, entry := range stays {
		given = append(given, entry, Elsewhere[i%len(Elsewhere)]+"=x")
	}
	for _, name := range Elsewhere {
		given = append(given, name+"=", name+"=a=b")
	}
	if got := Without(given); !slices.Equal(got, stays) {
		t.Errorf("kept %q\nwant %q", got, stays)
	}
}
