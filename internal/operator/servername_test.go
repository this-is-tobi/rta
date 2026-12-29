package operator

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A server name the list does not hold is refused naming the server input,
// the one every operator call takes it in, so a form opens again on that box.
func TestAServerTheListDoesNotHoldNamesTheServerInput(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	if err := os.WriteFile(RemotesPath(), []byte("servers:\n  prod:\n    url: https://rta.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, verr := ServerURL("lab"); verr == nil || verr.Code != "core.operator.server" || verr.Input != "server" {
		t.Errorf("ServerURL(lab) = %v, want core.operator.server naming the server input", verr)
	}
}

// One that is no YAML is refused in a sentence, however much of it there is.
func TestAServerListThatDoesNotParseIsNotRepeated(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	for text, says := range map[string]string{
		"servers: [" + strings.Repeat("1,", 125_000): "[1:10] the list that [ opens here is not closed with ]",
		strings.Repeat("@", 250_000):                 "[1:1] '@' is a reserved character",
	} {
		if err := os.WriteFile(RemotesPath(), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, verr := ServerURL("prod")
		runtime.ReadMemStats(&after)
		if got := after.TotalAlloc - before.TotalAlloc; got > 512<<20 {
			t.Errorf("allocated %d MiB for %d KiB", got>>20, len(text)>>10)
		}
		if verr == nil || verr.Code != "core.operator.remotes" || !strings.Contains(verr.Message, says) || len(verr.Message) > 600 {
			t.Errorf("got %.700v, want core.operator.remotes saying %s", verr, says)
		}
	}
}

// The list of servers is read as every other YAML file is: what nests deeper
// than such a list can is refused before the parser has read it.
func TestAServerListThatNestsTooDeepIsRefused(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	if err := os.WriteFile(RemotesPath(), []byte("servers: "+strings.Repeat("[", 20_000)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, verr := ServerURL("prod")
	if verr == nil || verr.Code != "core.operator.remotes" || !strings.Contains(verr.Message, "more than 1000 deep") {
		t.Fatalf("got %v, want core.operator.remotes naming the limit", verr)
	}
}

// **A repository does not choose where a signed call goes.** With no config directory the
// config is the working directory's, and the server list beside it was read from there too:
// `--server prod` in a clone went to the address its author gave prod.
func TestTheServerListOfAWorkingDirectoryIsNotRead(t *testing.T) {
	for _, name := range []string{"RTA_CONFIG", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(name, "")
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("remotes.yaml", []byte("servers:\n  prod:\n    url: https://rta.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	url, verr := ServerURL("prod")
	if verr == nil || verr.Code != "core.operator.remotes" || !strings.Contains(verr.Hint, "RTA_CONFIG") {
		t.Errorf("--server prod: %q, %v, want the list refused and RTA_CONFIG named", url, verr)
	}
	if names := ServerNames(); len(names) != 0 {
		t.Errorf("a tab offers %v", names)
	}
}
