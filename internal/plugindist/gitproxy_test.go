package plugindist

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a / in the password leaves of a proxy's address is another address, and git calls
// it or quotes the whole of it. git is asked here what it does, with the address that is
// left being this test's: rta refuses the ones git would have called, and no other. For a
// host the environment excepts, that is up to git's version: one calls it directly, and
// another reads the proxy it is not to use first, and quotes it.
func TestGitIsRefusedAProxyOnlyWhereItWouldGoThroughIt(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var called atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			called.Add(1)
			_ = conn.Close()
		}
	}()
	const index = "https://127.0.0.1:1/org/index"
	left := "http://" + listener.Addr().String() + "/ter2@proxy.corp:3128"
	const closed, excepted = "http://127.0.0.1:1", "excepted"
	for name, tc := range map[string]struct {
		env    map[string]string
		config []string
		want   string
	}{
		"in capitals":                       {map[string]string{"HTTPS_PROXY": left}, nil, "HTTPS_PROXY"},
		"in small letters":                  {map[string]string{"https_proxy": left}, nil, "https_proxy"},
		"small letters are read first":      {map[string]string{"https_proxy": closed, "HTTPS_PROXY": left}, nil, ""},
		"set to nothing in small letters":   {map[string]string{"https_proxy": "", "HTTPS_PROXY": left}, nil, ""},
		"the wrong one is read first":       {map[string]string{"https_proxy": left, "HTTPS_PROXY": closed}, nil, "https_proxy"},
		"for every protocol":                {map[string]string{"ALL_PROXY": left}, nil, "ALL_PROXY"},
		"for every protocol, not for https": {map[string]string{"HTTPS_PROXY": closed, "ALL_PROXY": left}, nil, ""},
		"for http":                          {map[string]string{"HTTP_PROXY": left, "http_proxy": left}, nil, ""},
		"a % that Go does not take":         {map[string]string{"HTTPS_PROXY": strings.Replace(left, "ter2", "50%", 1)}, nil, "HTTPS_PROXY"},
		"a # in it":                         {map[string]string{"HTTPS_PROXY": strings.Replace(left, "/ter2", "#ter2", 1)}, nil, "HTTPS_PROXY"},
		"a ? in it":                         {map[string]string{"HTTPS_PROXY": strings.Replace(left, "/ter2", "?ter2", 1)}, nil, "HTTPS_PROXY"},
		"no scheme":                         {map[string]string{"HTTPS_PROXY": strings.TrimPrefix(left, "http://")}, nil, "HTTPS_PROXY"},
		"one that reads":                    {map[string]string{"HTTPS_PROXY": "http://user:hun%2Fter2@127.0.0.1:1/"}, nil, ""},
		"an exception for the host":         {map[string]string{"HTTPS_PROXY": left, "NO_PROXY": "127.0.0.1"}, nil, excepted},
		"an exception for no host":          {map[string]string{"HTTPS_PROXY": left, "NO_PROXY": "127.0.0.1", "no_proxy": ""}, nil, "HTTPS_PROXY"},
		"a proxy of git's own":              {map[string]string{"HTTPS_PROXY": left}, []string{"http.proxy", closed}, ""},
		"one for another host":              {map[string]string{"HTTPS_PROXY": left}, []string{"http.https://a.example.proxy", closed}, "HTTPS_PROXY"},
		"one for the host":                  {map[string]string{"HTTPS_PROXY": left}, []string{"http.https://127.0.0.1:1.proxy", closed}, ""},
		"no proxy, git's own":               {map[string]string{"HTTPS_PROXY": left}, []string{"http.proxy", ""}, ""},
		"one for what is cloned":            {map[string]string{"HTTPS_PROXY": left}, []string{"remote.origin.proxy", closed}, ""},
		"an address read as another": {map[string]string{"HTTPS_PROXY": left},
			[]string{"url./nowhere/.insteadOf", "https://127.0.0.1:1/"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			for _, variable := range append([]string{"no_proxy", "NO_PROXY", "http_proxy", "HTTP_PROXY"}, gitVariables...) {
				t.Setenv(variable, "")
				if value, set := tc.env[variable]; set {
					t.Setenv(variable, value)
				} else {
					_ = os.Unsetenv(variable)
				}
			}
			t.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(len(tc.config)/2))
			if len(tc.config) > 0 {
				t.Setenv("GIT_CONFIG_KEY_0", tc.config[0])
				t.Setenv("GIT_CONFIG_VALUE_0", tc.config[1])
			}
			dir := t.TempDir()

			called.Store(0)
			out, err := gitCommand(t.Context(), "clone", "--quiet", "--", index, dir+"/clone").CombinedOutput()
			if err == nil {
				t.Fatal("cloned something")
			}
			if strings.Contains(gitSaid(out, err), "ter2") {
				t.Errorf("git is repeated with the password in it: %s", gitSaid(out, err))
			}
			if tc.want == excepted {
				if called.Load() > 0 {
					t.Error("git called the address that is left for a host that is excepted")
				}
				tc.want = ""
			} else if went := called.Load() > 0 || strings.Contains(string(out), "proxy URL '"); went != (tc.want != "") {
				t.Errorf("git goes to the address that is left %t, and the test has it as %q:\n%s", went, tc.want, out)
			}

			called.Store(0)
			verr := unreadProxy(t.Context(), "test.proxy", dir, index)
			switch {
			case called.Load() > 0:
				t.Error("asking git what it would do had it done")
			case tc.want == "" && verr != nil:
				t.Errorf("refused, where git goes another way: %v", verr)
			case tc.want != "" && (verr == nil || verr.Hint != proxyenv.Form ||
				verr.Message != "reaching "+index+": "+tc.want+" does not read as the address of a proxy"):
				t.Errorf("%v, want a refusal over %s", verr, tc.want)
			}
		})
	}
}

// git takes a % that is not written as one for the character it is, and goes through the
// proxy. rta's own calls are refused for the same value, which Go drops.
func TestAPercentInAProxysPasswordIsGitsToTake(t *testing.T) {
	asked := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case asked <- r.Method + " " + r.Host:
		default:
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	for _, variable := range append([]string{"no_proxy", "NO_PROXY", "http_proxy", "HTTP_PROXY"}, gitVariables...) {
		t.Setenv(variable, "")
		_ = os.Unsetenv(variable)
	}
	t.Setenv("HTTPS_PROXY", strings.Replace(srv.URL, "://", "://user:ter2%@", 1))
	const index = "https://a.example/org/index"
	dir := t.TempDir()
	if verr := unreadProxy(t.Context(), "test.proxy", dir, index); verr != nil {
		t.Errorf("refused, where git goes through the proxy: %v", verr)
	}
	out, err := gitCommand(t.Context(), "clone", "--quiet", "--", index, dir+"/clone").CombinedOutput()
	if err == nil {
		t.Fatal("cloned something")
	}
	select {
	case got := <-asked:
		if got != "CONNECT a.example:443" {
			t.Errorf("the proxy was asked %q", got)
		}
	default:
		t.Errorf("git did not go through the proxy: %s", out)
	}
}

// git's own http.proxy is not the variable's, so nothing refuses it before git runs, and
// git repeats one it cannot use whole.
func TestAProxyThatGitRepeatsIsSaidWithoutItsPassword(t *testing.T) {
	failed := errors.New("exit status 128")
	for said, want := range map[string]string{
		"fatal: Invalid proxy URL 'http://ana:4417/kx@proxy:3128': only SOCKS proxies support paths\nmore": "fatal: Invalid proxy URL 'http://***@proxy:3128': only SOCKS proxies support paths",
		"fatal: Invalid proxy URL 'ana:k'x@proxy'":                                                         "fatal: Invalid proxy URL '***@proxy'",
		"fatal: repository 'https://a.example/' not found":                                                 "fatal: repository 'https://a.example/' not found",
		"": "exit status 128",
	} {
		if got := gitSaid([]byte(said), failed); got != want {
			t.Errorf("%q is said as %q, want %q", said, got, want)
		}
	}
}

// A download that was not made for its proxy says how one is written.
func TestADownloadNotMadeForItsProxySaysHowOneIsWritten(t *testing.T) {
	testenv.UnreadProxy(t)
	dst, err := os.Create(filepath.Join(t.TempDir(), "artifact"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dst.Close() })
	said := func(what string, verr *view.Error) {
		t.Helper()
		if verr == nil || !strings.HasSuffix(verr.Message, "HTTPS_PROXY does not read as the address of a proxy") || verr.Hint != proxyenv.Form {
			t.Errorf("%s: %+v", what, verr)
		}
	}
	for _, address := range []string{"https://a.example/artifact.tar.gz", "oci://registry.example/x:v1"} {
		_, verr := Fetch(t.Context(), address, dst)
		said(address, verr)
	}
	_, verr := ociToken(t.Context(), `Bearer realm="https://auth.example/token"`, ociRef{host: "registry.example", repo: "x"})
	said("a token", verr)
}

// The address of an index is said back in the refusals of an attach, in what git said and
// in the command to run by hand, and is listed. One that does not parse as a URL, or parses
// as another, was said whole.
func TestAnIndexIsNamedWithoutWhatSignsIn(t *testing.T) {
	word := "ses" + "ame"
	for _, variable := range append([]string{"no_proxy", "NO_PROXY", "http_proxy", "HTTP_PROXY"}, gitVariables...) {
		t.Setenv(variable, "")
		_ = os.Unsetenv(variable)
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	for name, tc := range map[string]struct{ address, want string }{
		"a user and a password":      {"https://ana:" + word + "@127.0.0.1:1/x", "https://***@127.0.0.1:1/x"},
		"an @ after the host":        {"https://127.0.0.1:1/@git.example/x?token=" + word, "https://127.0.0.1:1/@git.example/x?token=***"},
		"a / that leaves no address": {"https://ana:kx/" + word + "@git.example/x", "https://***@git.example/x"},
		"cleartext":                  {"http://ana:" + word + "@git.example/x", "http://***@git.example/x"},
		"a token in the query":       {"https://127.0.0.1:1/x?private_token=" + word, "https://127.0.0.1:1/x?private_token=***"},
	} {
		if got := OriginForDisplay(tc.address); got != tc.want {
			t.Errorf("%s is listed as %q", name, got)
		}
		verr := AddIndex(t.Context(), "other", tc.address)
		if verr == nil || strings.Contains(verr.Message+verr.Hint, word) || strings.Contains(verr.Message, "kx") || !strings.Contains(verr.Message, tc.want) {
			t.Errorf("%s: %v", name, verr)
		}
	}
	if got := OriginForDisplay("ssh://git@git.example/x"); got != "ssh://git@git.example/x" {
		t.Errorf("a name to sign in over SSH with is listed as %q", got)
	}
}

// An index is listed with the host git calls for it. In git's short form that is what
// stands before the first colon, whatever follows it.
func TestAnIndexIsNamedWithTheHostThatGitCalls(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	word := "ses" + "ame"
	dir := t.TempDir()
	asked := filepath.Join(dir, "asked")
	ssh := filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >'"+asked+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH_COMMAND", "'"+ssh+"'")
	t.Setenv("GIT_SSH_VARIANT", "simple")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	callsFor := func(address string) string {
		_ = os.Remove(asked)
		_ = gitCommand(t.Context(), "ls-remote", "--", address).Run()
		args, err := os.ReadFile(asked)
		if err != nil {
			t.Fatalf("git ran no ssh for %s: %v", address, err)
		}
		host, _, _ := strings.Cut(string(args), "\n")
		return host[strings.LastIndex(host, "@")+1:]
	}
	for _, address := range []string{
		"git@evil.example:a@git.example/x", "evil.example:a@git.example/x", "ana:" + word + "@git.example/x",
		"ana:" + word + "@git.example:org/x", "ssh://git@evil.example/a@git.example/x", "ssh://ana:" + word + "@evil.example/x",
	} {
		shown := OriginForDisplay(address)
		if strings.Contains(shown, word) {
			t.Errorf("%s is listed with its password", shown)
		}
		if called, listed := callsFor(address), callsFor(shown); called != listed {
			t.Errorf("an index on %s is listed as %s, which is one on %s", called, shown, listed)
		}
	}
}

// A person who thinks that a plugin is installed from its address types one, and it was
// quoted whole, in as many refusals as there are commands that take a name.
func TestAnAddressInThePlaceOfANameIsSaidWithoutItsPassword(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	word := "ses" + "ame"
	for _, address := range []string{"https://ana:" + word + "@git.example/x", "ana:" + word + "@git.example/x", "//ana:" + word + "@git.example/x"} {
		_, resolved := Resolve(address)
		_, removed := Remove(address)
		_, upgraded := Upgrade(t.Context(), address)
		for command, verr := range map[string]*view.Error{
			"install": resolved, "remove": removed, "upgrade": upgraded,
			"index add": AddIndex(t.Context(), address, "https://git.example/x"), "index remove": RemoveIndex(address),
		} {
			if verr == nil || strings.Contains(verr.Message+verr.Hint, word) || !strings.Contains(verr.Message, "***") {
				t.Errorf("%s of %s: %v", command, strings.Replace(address, word, "…", 1), verr)
			}
		}
	}
}
