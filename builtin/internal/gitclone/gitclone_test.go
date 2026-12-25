package gitclone

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/ssh"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// testRepo initializes a real, on-disk, non-bare repository in a temp
// directory and commits content bytes to name — enough for InMemory to
// clone from over the local (file) transport, no server needed.
func testRepo(t *testing.T, content []byte) (dir string) {
	t.Helper()
	dir = t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("file"); err != nil {
		t.Fatal(err)
	}
	author := &object.Signature{Name: "Ada Lovelace", Email: "ada@example.com", When: time.Now()}
	if _, err := wt.Commit("add file", &git.CommitOptions{Author: author}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestIsRemoteSeparatesALocalPathFromAURL(t *testing.T) {
	if IsRemote("/tmp/some/checkout") {
		t.Error("a bare local path was classified as remote")
	}
	for _, url := range []string{
		"https://example.com/repo.git",
		"ssh://git@example.com/repo.git",
		"git@example.com:org/repo.git",
	} {
		if !IsRemote(url) {
			t.Errorf("IsRemote(%q) = false, want true", url)
		}
	}
	for _, path := range []string{"./git@example.com:x", "docs/git@example.com:x", "../a:b", "docs/a:b/c"} {
		if IsRemote(path) {
			t.Errorf("%q, a path that git takes for one, was classified as remote", path)
		}
	}
}

type sshNames map[string]string

func (names sshNames) Get(alias, key string) string {
	if key == "Hostname" {
		return names[alias]
	}
	return ""
}

// A clone over SSH goes through the SOCKS proxy ALL_PROXY names, by a reader that takes
// what a / in the password leaves for the address: the name somebody signs in with, which
// was dialled and printed, and the start of the password as its port. With no ssh agent to
// sign in with, a clone that is not refused for its proxy ends before it dials.
func TestACloneOverSSHIsNotSentToWhatIsLeftOfItsProxy(t *testing.T) {
	const left = "socks5://127.0.0.1:1/ter2@proxy.corp:1080"
	config := ssh.DefaultSSHConfig
	t.Cleanup(func() { ssh.DefaultSSHConfig = config })
	ssh.DefaultSSHConfig = sshNames{"shop": "127.0.0.1"}
	t.Setenv("SSH_AUTH_SOCK", "")
	for name, tc := range map[string]struct {
		value, exceptions, remote string
		refused                   bool
	}{
		"an ssh address":                    {left, "", "ssh://git@127.0.0.1:1/x", true},
		"git's short form of one":           {left, "", "git@127.0.0.1:x", true},
		"a # in the password":               {"socks5h://127.0.0.1:1#ter2@proxy.corp:1080", "", "git@127.0.0.1:x", true},
		"a % in the password":               {"socks5://user:ter2%@proxy.corp:1080", "", "git@127.0.0.1:x", true},
		"a %, and an exception":             {"socks5://user:ter2%@proxy.corp:1080", "127.0.0.1", "git@127.0.0.1:x", false},
		"an exception for another host":     {left, "git.corp", "git@127.0.0.1:x", true},
		"an exception for this one":         {left, "git.corp,127.0.0.1", "git@127.0.0.1:x", false},
		"one for the host of a short name":  {left, "127.0.0.1", "git@shop:x", false},
		"one for the short name, not asked": {left, "shop", "git@shop:x", true},
		"a proxy that speaks HTTP":          {"http://127.0.0.1:1/ter2@proxy.corp:1080", "", "git@127.0.0.1:x", false},
		"one that reads":                    {"socks5://user:hun%2Fter2@127.0.0.1:1", "", "git@127.0.0.1:x", false},
		"an https address":                  {left, "", "https://127.0.0.1:1/x", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("NO_PROXY", "")
			t.Setenv("no_proxy", tc.exceptions)
			t.Setenv("ALL_PROXY", "")
			t.Setenv("all_proxy", tc.value)
			_, verr := InMemory(t.Context(), tc.remote, Options{})
			if verr == nil {
				t.Fatal("cloned something")
			}
			said := verr.Error() + " " + verr.Hint
			refused := strings.Contains(said, "all_proxy does not read as the address of a proxy")
			if refused != tc.refused || refused != (verr.Hint == proxyenv.SocksForm) {
				t.Errorf("refused for its proxy %t, want %t: %s", refused, tc.refused, said)
			}
			for _, part := range []string{"ter2", "proxy.corp"} {
				if strings.Contains(said, part) {
					t.Errorf("%q holds %q, a part of the value", said, part)
				}
			}
		})
	}
	t.Setenv("ALL_PROXY", left)
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "git.corp")
	if _, verr := InMemory(t.Context(), "git@127.0.0.1:x", Options{}); verr == nil || verr.Hint == proxyenv.SocksForm {
		t.Errorf("NO_PROXY is not read first: %v", verr)
	}
}

// What is on the disk under a name is what the name means, whatever else it spells.
func TestAFileNamedLikeARemoteIsTheFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const file, link = "git@example.com:there", "git@example.com:link"
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", link); err != nil {
		t.Fatal(err)
	}
	const locked = "git@example.com:locked"
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, locked), 0o700) })
	if err := os.MkdirAll("https:/example.com/repo.git", 0o700); err != nil {
		t.Fatal(err)
	}
	open := plugin.NewRequest(nil, false, false)
	outside := open.WithConfinement(func(string, string) (string, *view.Error) {
		return "", view.Errorf("core.test", "outside the roots")
	})
	for name, tc := range map[string]struct {
		req  plugin.Request
		path string
		want bool
	}{
		"a file of that name":                   {open, file, false},
		"a link to nothing":                     {open, link, false},
		"a file in a directory nobody can read": {open, locked + "/file", false},
		"nothing of that name":                  {open, "git@example.com:gone", true},
		"nothing under a file of that name":     {open, file + "/gone", true},
		"a name longer than a file's can be":    {open, "git@example.com:" + strings.Repeat("a", 300), true},
		"a URL":                                 {open, "https://example.org/repo.git", true},
		"a URL that a directory spells":         {open, "https://example.com/repo.git", true},
		"a path":                                {open, dir, false},
		"a file the caller may not see":         {outside, file, true},
	} {
		if got := Elsewhere(tc.req, tc.path); got != tc.want {
			t.Errorf("%s: %t, want %t", name, got, tc.want)
		}
	}
}

func TestInMemoryClonesARealRepository(t *testing.T) {
	dir := testRepo(t, []byte("hello"))

	repo, verr := InMemory(context.Background(), dir, Options{})
	if verr != nil {
		t.Fatalf("cloning a real local repository failed: %v", verr)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	got, err := wt.Filesystem.Open("file")
	if err != nil {
		t.Fatalf("the checked-out worktree does not have the committed file: %v", err)
	}
	got.Close()
}

// The regression this exists to prevent: nothing bounded how much object
// data one clone could pull into memory, so a large or adversarially large
// remote repository had no ceiling below "however much RAM the machine
// has". maxObjectBytes is shrunk rather than the fixture grown to gigabytes
// — the property under test is that the cap is wired in and fires, not
// that 2 GiB is the exact right number.
func TestInMemoryRefusesARepositoryOverTheObjectSizeCap(t *testing.T) {
	old := maxObjectBytes
	maxObjectBytes = 1024 // smaller than the committed file below
	t.Cleanup(func() { maxObjectBytes = old })

	dir := testRepo(t, make([]byte, 4096))

	_, verr := InMemory(context.Background(), dir, Options{})
	if verr == nil {
		t.Fatal("a repository bigger than the object size cap was cloned without complaint")
	}
	// Not just any failure: confirming the cap is what fired, and not some
	// unrelated local-clone error that would pass this test for the wrong
	// reason.
	if !strings.Contains(verr.Message, "object size limit") {
		t.Errorf("InMemory failed with %q, want it to name the object size limit", verr.Message)
	}
}

// Under the cap, ordinary clones are unaffected — this is a ceiling, not a
// tax on every clone regardless of size.
func TestInMemoryClonesFineWellUnderTheCap(t *testing.T) {
	old := maxObjectBytes
	maxObjectBytes = 10 << 20 // 10 MiB — comfortably above a one-line file
	t.Cleanup(func() { maxObjectBytes = old })

	dir := testRepo(t, []byte("small"))

	if _, verr := InMemory(context.Background(), dir, Options{}); verr != nil {
		t.Fatalf("a repository well under the cap was refused: %v", verr)
	}
}

func TestRefuseOverMCPRefusesOnlyOnMCP(t *testing.T) {
	cli := plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceCLI)
	if RefuseOverMCP(cli, "repository") != nil {
		t.Error("a CLI call was refused as though it were MCP")
	}
	mcp := plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceMCP)
	if RefuseOverMCP(mcp, "repository") == nil {
		t.Error("an MCP call reading a remote was not refused")
	}
}

// A host that takes the request and says nothing: told as a clone that did not
// finish, since most of one can have arrived when the time runs out.
func TestACloneThatRanOutOfTimeSaysItDidNotFinish(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, verr := InMemory(ctx, noanswertest.Server(t, "")+"/a.git", Options{})
	if verr == nil || verr.Code != "git.clone.failed" {
		t.Fatalf("got %v, want git.clone.failed", verr)
	}
	noanswertest.Told(t, verr.Message, ": it did not finish in time")
}

// The address somebody typed is said back in the refusal, and the password in it was as
// well: into a scrollback, an answer in JSON, and whatever reads either. go-git says it a
// second time, in the words of the request that failed. The host is this machine in each,
// where nothing listens, or where what listens has no repository.
func TestARefusedCloneSaysItsAddressWithoutWhatSignsIn(t *testing.T) {
	word := "ses" + "ame"
	t.Setenv("SSH_AUTH_SOCK", "")
	for _, name := range []string{"ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	t.Cleanup(broken.Close)
	answers := strings.TrimPrefix(broken.URL, "http://")
	for name, tc := range map[string]struct{ remote, said string }{
		"a user and a password":           {"https://ana:" + word + "@127.0.0.1:1/x", "cloning https://***@127.0.0.1:1/x: dial tcp"},
		"a token in the name's place":     {"https://" + word + "@127.0.0.1:1/x", "cloning https://***@127.0.0.1:1/x: dial tcp"},
		"an answer that is no repository": {"http://" + word + "@" + answers + "/x", "cloning http://***@" + answers + "/x: "},
		"an @ after the host":             {"https://127.0.0.1:1/@git.example/x", "cloning https://127.0.0.1:1/@git.example/x: dial tcp"},
		"a port that is the scheme's own": {"https://127.0.0.2.invalid:443/x", "cloning https://127.0.0.2.invalid:443/x: dial tcp"},
		"a user and a password over scp":  {"ana:" + word + "@127.0.0.1:1:x", "cloning ***@127.0.0.1:1:x: "},
		"a / that leaves no address":      {"https://ana:kx/" + word + "@git.example/x", "cloning https://***@git.example/x: the address does not parse"},
		"a % that leaves none":            {"https://ana:" + word + "%@git.example/x", "cloning https://***@git.example/x: the address does not parse"},
		"a token in the query":            {"https://127.0.0.1:1/x?private_token=" + word, "cloning https://127.0.0.1:1/x?private_token=***: dial tcp"},
		"over SSH":                        {"ssh://ana:" + word + "@127.0.0.1:1/x", "cloning ssh://***@127.0.0.1:1/x: "},
		"over SSH, a name alone":          {"ssh://git@127.0.0.1:1/x", "cloning ssh://git@127.0.0.1:1/x: "},
	} {
		t.Run(name, func(t *testing.T) {
			if !IsRemote(tc.remote) {
				t.Fatal("taken for a path, which is said whole")
			}
			_, verr := InMemory(t.Context(), tc.remote, Options{})
			if verr == nil {
				t.Fatal("cloned something")
			}
			if !strings.HasPrefix(verr.Message, tc.said) || strings.Contains(verr.Message+verr.Hint, word) || strings.Contains(verr.Message, "kx") {
				t.Errorf("%s — %s, want %q", verr.Message, verr.Hint, tc.said)
			}
		})
	}

	t.Setenv("ALL_PROXY", "socks5://127.0.0.1:1/x@proxy.corp:1080")
	if _, verr := InMemory(t.Context(), "ssh://ana:"+word+"@127.0.0.1:1/x", Options{}); verr == nil ||
		!strings.HasPrefix(verr.Message, "cloning ssh://***@127.0.0.1:1/x: ALL_PROXY does not read") {
		t.Errorf("refused for its proxy: %v", verr)
	}
}

// A repository is named with the host go-git calls for it, however the address is written:
// git@evil.example:a@git.example/x is a path on evil.example, and was named as git.example.
func TestARepositoryIsNamedWithTheHostThatIsCalled(t *testing.T) {
	word := "ses" + "ame"
	for _, remote := range []string{
		"git@evil.example:a@git.example/x", "git@evil.example:2222:a@git.example/x", "evil.example:a@git.example/x",
		"git@evil.example:org/x?at=ana@git.example", "ana:" + word + "@evil.example:org/x", "ana:" + word + "@evil.example:2222:org/x@y",
		" ana:" + word + "@evil.example:org/x", "ana:" + word + "@git.example/x", "ana:" + word + "@git.example",
		"ssh://git@evil.example:22/a@git.example/x", "ssh://ana:" + word + "@evil.example/a@git.example/x",
		"https://ana:" + word + "@evil.example/x@git.example", "https://evil.example:443/@git.example/x",
		"https://1.2.3.4.:80/@git.example/x", "git+ssh://ana:" + word + "@evil.example/x",
	} {
		called, err := transport.NewEndpoint(remote)
		if err != nil {
			t.Fatal(err)
		}
		refused := notCloned(remote, errors.New("no")).Message
		shown := strings.TrimSuffix(strings.TrimPrefix(refused, "cloning "), ": no")
		if strings.Contains(shown, word) {
			t.Errorf("%s is named with its password", shown)
		}
		if at, err := transport.NewEndpoint(shown); err != nil || at.Host != called.Host || at.Port != called.Port || at.Protocol != called.Protocol {
			t.Errorf("a clone from %s is named as one of %s (%v)", called.Host, shown, err)
		}
	}
}
