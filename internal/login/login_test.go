package login

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/view"
)

// secret is a token no program ever issued, put together here so that the source
// holds none.
func secret(prefix string) string { return prefix + strings.Repeat("Fake0x", 6) }

// stubs puts gh and glab in front of PATH with those bodies, each start of either
// written to the file it answers.
func stubs(t *testing.T, bodies map[string]string) (starts func() []string, dir string) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	logged := map[string]string{}
	for name, body := range bodies {
		logged[name] = `printf '%s\n' "` + name + ` $*" >> "$dir/starts"` + "\n" + body
	}
	dir = testenv.ProgramsFirst(t, logged)
	return func() []string {
		text, err := os.ReadFile(filepath.Join(dir, "starts"))
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	}, dir
}

// holdsNone fails where a refusal repeats the token anywhere a surface could print.
func holdsNone(t *testing.T, verr *view.Error, token string) {
	t.Helper()
	if verr != nil && strings.Contains(verr.Code+verr.Message+verr.Hint, token) {
		t.Errorf("the refusal holds the token: %+v", verr)
	}
}

func TestATokenIsAskedForOneServerWithOneStart(t *testing.T) {
	for _, tc := range []struct{ namespace, server, token, start string }{
		{"github", "github.com", secret("gho_"), "gh auth token --hostname github.com"},
		{"github", "git.example.com:8443", secret("gho_"), "gh auth token --hostname git.example.com:8443"},
		{"gitlab", "gitlab.com", secret("glpat-"), "glab config get token --host gitlab.com"},
	} {
		body := "echo " + tc.token
		starts, _ := stubs(t, map[string]string{"gh": body, "glab": body})
		token, verr := Token(t.Context(), tc.namespace, tc.server)
		if verr != nil || token != tc.token {
			t.Errorf("%s: %q, %v", tc.server, token, verr)
		}
		if got := starts(); !slices.Equal(got, []string{tc.start}) {
			t.Errorf("%s: started %q, want %q alone", tc.server, got, tc.start)
		}
	}
}

func TestAServerIsNeverAFlagNorAnotherSpelling(t *testing.T) {
	starts, _ := stubs(t, map[string]string{"gh": "echo x", "glab": "echo x"})
	for _, server := range []string{"", "--user", "-x", "api.github.com", "GitHub.com", "github.com/x", "a b", "uploads.github.com"} {
		if _, verr := Token(t.Context(), "github", server); verr == nil || verr.Code != "core.login.server" {
			t.Errorf("%q: %v", server, verr)
		}
		if who := Who(t.Context(), "github", server); who != "" {
			t.Errorf("%q: %q", server, who)
		}
	}
	if _, verr := Token(t.Context(), "pg", "github.com"); verr == nil || verr.Code != "core.login.unknown" {
		t.Errorf("a plugin with no program: %v", verr)
	}
	if got := starts(); got != nil {
		t.Errorf("started %q", got)
	}
}

func TestAProgramIsStartedWithNoTokenOfTheEnvironment(t *testing.T) {
	starts, dir := stubs(t, map[string]string{
		"gh":   `/usr/bin/env > "$dir/env"; pwd > "$dir/pwd"; cat > "$dir/stdin"; echo ` + secret("gho_"),
		"glab": `/usr/bin/env > "$dir/env"; pwd > "$dir/pwd"; cat > "$dir/stdin"; echo ` + secret("glpat-"),
	})
	left := []string{
		"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_HOST", "GH_REPO",
		"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN", "GITLAB_HOST", "GITLAB_URI", "GL_HOST", "GITLAB_REPO",
		"GITLAB_API_HOST", "GITLAB_CLIENT_ID", "API_PROTOCOL", "CI_JOB_TOKEN", "GLAB_ENABLE_CI_AUTOLOGIN", "GITLAB_CI",
		"A_TOKEN_OF_THE_NEXT_VERSION", "RTA_GITHUB_TOKEN",
	}
	for _, name := range left {
		t.Setenv(name, "planted")
	}
	kept := map[string]string{
		"HOME": t.TempDir(), "GH_CONFIG_DIR": "/its/gh", "GLAB_CONFIG_DIR": "/its/glab", "XDG_CONFIG_HOME": "/its/config",
		"HTTPS_PROXY": "http://proxy.example:3128", "LC_ALL": "C",
	}
	for name, value := range kept {
		t.Setenv(name, value)
	}
	for namespace, server := range map[string]string{"github": "github.com", "gitlab": "gitlab.com"} {
		if _, verr := Token(t.Context(), namespace, server); verr != nil {
			t.Fatal(verr)
		}
		read := func(name string) string {
			text, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(text)
		}
		given := strings.Split(read("env"), "\n")
		for _, line := range given {
			name, value, _ := strings.Cut(line, "=")
			if slices.Contains(left, name) || value == "planted" {
				t.Errorf("%s was started with %s", namespace, name)
			}
		}
		for name, value := range kept {
			if !slices.Contains(given, name+"="+value) {
				t.Errorf("%s was started without %s", namespace, name)
			}
		}
		quiet := map[string]string{"github": "GH_PROMPT_DISABLED=1", "gitlab": "GLAB_CHECK_UPDATE=false"}[namespace]
		if !slices.Contains(given, quiet) {
			t.Errorf("%s was started without %s", namespace, quiet)
		}
		if at := read("pwd"); at != "/\n" {
			t.Errorf("%s was started in %q", namespace, at)
		}
		if in := read("stdin"); in != "" {
			t.Errorf("%s read %q", namespace, in)
		}
	}
	if len(starts()) != 2 {
		t.Errorf("started %q", starts())
	}
}

func TestWhatIsNotATokenIsRefusedAndNotRepeated(t *testing.T) {
	token := secret("gho_")
	for name, body := range map[string]string{
		"two lines":       "echo " + token + "; echo " + token,
		"a space":         "echo '" + token + " x'",
		"no line end":     "printf '%s' " + token,
		"a control":       `printf '` + token + `\033[0m\n'`,
		"another charset": `printf '` + token + `\303\251\n'`,
		"too long":        "i=0; while [ $i -lt 200 ]; do printf '%s' " + token + "; i=$((i+1)); done; echo",
	} {
		stubs(t, map[string]string{"gh": body + "; echo " + token + " >&2"})
		got, verr := Token(t.Context(), "github", "github.com")
		if got != "" || verr == nil || verr.Code != "core.login.unreadable" {
			t.Errorf("%s: %q, %v", name, got, verr)
		}
		holdsNone(t, verr, token)
	}
}

func TestALoginThatIsNotThereSaysHowToSignIn(t *testing.T) {
	token := secret("gho_")
	leak := "echo " + token + "; echo " + token + " >&2; "
	for name, tc := range map[string]struct{ namespace, server, body, code, hint string }{
		"gh signed out": {"github", "github.com", leak + "echo 'no oauth token found for github.com' >&2; exit 1",
			"core.login.signedout", "gh auth login --hostname github.com"},
		"gh prints nothing": {"github", "github.com", "echo", "core.login.signedout", "gh auth login --hostname github.com"},
		"glab signed out": {"gitlab", "gitlab.example.com", "echo",
			"core.login.signedout", "glab auth login --hostname gitlab.example.com"},
		"gh fails":   {"github", "github.com", leak + "exit 4", "core.login.failed", "gh auth status --hostname github.com"},
		"glab fails": {"gitlab", "gitlab.com", leak + "exit 1", "core.login.failed", "glab auth status --hostname gitlab.com"},
	} {
		stubs(t, map[string]string{"gh": tc.body, "glab": tc.body})
		got, verr := Token(t.Context(), tc.namespace, tc.server)
		if got != "" || verr == nil || verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %q, %+v", name, got, verr)
		}
		holdsNone(t, verr, token)
	}
}

func TestATokenOfTheShellIsNamedAsNoLogin(t *testing.T) {
	stubs(t, map[string]string{"gh": "echo 'no oauth token found for github.com' >&2; exit 1"})
	planted := secret("gho_")
	t.Setenv("GITHUB_TOKEN", planted)
	_, verr := Token(t.Context(), "github", "github.com")
	if verr == nil || !strings.Contains(verr.Hint, "$GITHUB_TOKEN") {
		t.Errorf("%+v", verr)
	}
	holdsNone(t, verr, planted)
}

func TestAProgramThatIsNotThereIsNamed(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	testenv.Programs(t, nil)
	_, verr := Token(t.Context(), "gitlab", "gitlab.com")
	if verr == nil || verr.Code != "core.login.missing" || !strings.Contains(verr.Message, "glab") {
		t.Errorf("%+v", verr)
	}
	if Installed("gitlab") || Installed("pg") {
		t.Error("installed")
	}
}

// The refusal is half of a deadline. The other is that nothing is left running: the
// program, and what it started, which a signal to the program alone leaves behind
// with rta's pipe in its hands.
func TestAProgramThatDoesNotAnswerIsADeadlineAndIsEnded(t *testing.T) {
	was := patience
	patience = 300 * time.Millisecond
	t.Cleanup(func() { patience = was })
	for namespace, server := range map[string]string{"github": "github.com", "gitlab": "gitlab.com"} {
		body := `awaits "$dir/never" &
echo "$! $$" > "$dir/pids"
wait`
		_, dir := stubs(t, map[string]string{"gh": body, "glab": body})
		started := time.Now()
		_, verr := Token(t.Context(), namespace, server)
		if verr == nil || verr.Code != "core.login.timeout" {
			t.Errorf("%s: %+v", namespace, verr)
		}
		if took := time.Since(started); took > 20*time.Second {
			t.Errorf("%s: the refusal took %s", namespace, took)
		}
		text, err := os.ReadFile(filepath.Join(dir, "pids"))
		if err != nil {
			t.Fatal(err)
		}
		for i, field := range strings.Fields(string(text)) {
			pid, err := strconv.Atoi(field)
			if err != nil || pid <= 1 {
				t.Fatalf("no process: %q", text)
			}
			if !gone(pid) {
				t.Errorf("%s: %s is still running", namespace, []string{"what the program started", "the program"}[i])
			}
		}
	}
}

// gone waits a little for a process to have ended, since the signal is sent before
// the refusal and acted on by the kernel when it gets to it.
func gone(pid int) bool {
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
	}
	return false
}

// web is glab with a web login: what it holds is in files beside the stub, and its
// status renews it.
func web(token, next, until string) string {
	return `[ -e "$dir/token" ] || { echo ` + token + ` > "$dir/token"; echo '` + until + `' > "$dir/until"; }
case "$*" in
*' token '*) cat "$dir/token" ;;
*oauth2_expiry_date*) cat "$dir/until" ;;
*is_oauth2*) echo true ;;
*'auth status'*)
	: > "$dir/renewing"
	/bin/sleep 0.2
	echo ` + next + ` > "$dir/token"
	echo '` + time.Now().Add(2*time.Hour).UTC().Format(time.RFC822) + `' > "$dir/until"
	: > "$dir/renewed" ;;
esac`
}

func renewals(starts []string) int {
	return len(slices.DeleteFunc(slices.Clone(starts), func(s string) bool { return !strings.Contains(s, "auth status") }))
}

func TestAWebLoginStillGoodIsNotRenewed(t *testing.T) {
	token := secret("web")
	starts, _ := stubs(t, map[string]string{"glab": web(token, "next", time.Now().Add(time.Hour).UTC().Format(time.RFC822))})
	got, verr := Token(t.Context(), "gitlab", "gitlab.com")
	if verr != nil || got != token || len(starts()) != 2 {
		t.Errorf("%q, %v, started %q", got, verr, starts())
	}
}

func TestTwoCallsAtOnceRenewAWebLoginOnce(t *testing.T) {
	ended, next := secret("web"), secret("next")
	starts, _ := stubs(t, map[string]string{"glab": web(ended, next, "02 Jan 25 15:04 UTC")})
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			if got, verr := Token(context.Background(), "gitlab", "gitlab.com"); verr != nil || got != next {
				t.Errorf("%q, %v", got, verr)
			}
		})
	}
	all.Wait()
	if n := renewals(starts()); n != 1 {
		t.Errorf("renewed %d times: %q", n, starts())
	}
}

func TestACancelledCallDoesNotCutARenewal(t *testing.T) {
	_, dir := stubs(t, map[string]string{"glab": web(secret("web"), secret("next"), "02 Jan 25 15:04 UTC")})
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		defer cancel()
		waitFor(t, filepath.Join(dir, "renewing"))
	}()
	got, verr := Token(ctx, "gitlab", "gitlab.com")
	if got != "" || verr == nil || verr.Code != "core.login.cancelled" {
		t.Errorf("%q, %+v", got, verr)
	}
	waitFor(t, filepath.Join(dir, "renewed"))
	settle(t)
}

// A call that was over before it asked for anything takes no lock and starts nothing: what
// it leaves to end by itself is a renewal, and there is none yet.
func TestACallThatIsOverAlreadyStartsNothing(t *testing.T) {
	starts, _ := stubs(t, map[string]string{"gh": "echo " + secret("gho_")})
	data := filepath.Join(t.TempDir(), "data")
	t.Setenv("RTA_DATA_DIR", data)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, verr := Token(ctx, "github", "github.com"); got != "" || verr == nil || verr.Code != "core.login.cancelled" {
		t.Errorf("%q, %+v", got, verr)
	}
	for range 20 {
		if _, err := os.Stat(data); err == nil {
			t.Fatal("the lock was taken for a call nobody waits for")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if asked := starts(); len(asked) > 0 {
		t.Errorf("started %q", asked)
	}
}

// gh renews inside the start that asks for the token, so that start is the one a
// cancelled call leaves alone.
func TestACancelledCallDoesNotCutGhShort(t *testing.T) {
	_, dir := stubs(t, map[string]string{"gh": `: > "$dir/renewing"; /bin/sleep 0.2; : > "$dir/renewed"; echo ` + secret("gho_")})
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		defer cancel()
		waitFor(t, filepath.Join(dir, "renewing"))
	}()
	if got, verr := Token(ctx, "github", "github.com"); got != "" || verr == nil || verr.Code != "core.login.cancelled" {
		t.Errorf("%q, %+v", got, verr)
	}
	waitFor(t, filepath.Join(dir, "renewed"))
	settle(t)
}

// The process waits for it too: a command that is stopped, or that ends on the
// refusal of a cancelled call, would take the program with it at the worst moment.
func TestAnExitWaitsForARenewal(t *testing.T) {
	_, dir := stubs(t, map[string]string{"glab": web(secret("web"), secret("next"), "02 Jan 25 15:04 UTC")})
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		defer cancel()
		waitFor(t, filepath.Join(dir, "renewing"))
	}()
	if _, verr := Token(ctx, "gitlab", "gitlab.com"); verr == nil {
		t.Error("the cancelled call answered")
	}
	resume := shutdown.Settle()
	_, err := os.Stat(filepath.Join(dir, "renewed"))
	_, held := os.Stat(filepath.Join(os.Getenv("RTA_DATA_DIR"), "login-glab.lock"))
	resume()
	if err != nil {
		t.Errorf("the process was let go in the middle of a renewal: %v", err)
	}
	if held == nil {
		t.Error("and with the lock on the disk, which the next call would wait out")
	}
}

func TestACallCancelledInTheQueueStartsNothing(t *testing.T) {
	starts, _ := stubs(t, map[string]string{"gh": "echo " + secret("gho_")})
	lock := filepath.Join(os.Getenv("RTA_DATA_DIR"), "login-gh.lock")
	release, err := filelock.Acquire(lock, filelock.DefaultStale, filelock.DefaultRetry, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, verr := Token(ctx, "github", "github.com"); verr == nil || verr.Code != "core.login.timeout" {
		t.Errorf("%+v", verr)
	}
	release()
	// The queued call looks again every DefaultRetry, and must have had its turn.
	time.Sleep(10 * filelock.DefaultRetry)
	settle(t)
	if got := starts(); got != nil {
		t.Errorf("started %q for a call nobody waits for", got)
	}
}

// A command may end on the answer, and the lock it left would hold the next one off.
func TestTheLockIsGivenBackBeforeTheAnswer(t *testing.T) {
	stubs(t, map[string]string{"gh": "echo " + secret("gho_")})
	for range 20 {
		if _, verr := Token(t.Context(), "github", "github.com"); verr != nil {
			t.Fatal(verr)
		}
		if _, err := os.Stat(filepath.Join(os.Getenv("RTA_DATA_DIR"), "login-gh.lock")); err == nil {
			t.Fatal("the lock is still held")
		}
	}
}

func TestARenewalThatDidNotHappenIsARefusal(t *testing.T) {
	ended := secret("web")
	stubs(t, map[string]string{"glab": `case "$*" in
*' token '*) echo ` + ended + ` ;;
*oauth2_expiry_date*) echo '02 Jan 25 15:04 UTC' ;;
*is_oauth2*) echo true ;;
*) exit 1 ;;
esac`})
	got, verr := Token(t.Context(), "gitlab", "gitlab.com")
	if got != "" || verr == nil || verr.Code != "core.login.ended" || !strings.Contains(verr.Hint, "glab auth login") {
		t.Errorf("%q, %+v", got, verr)
	}
	holdsNone(t, verr, ended)
}

// glab leaves the date of a web login behind the personal token that replaced it.
func TestATokenThatIsNoWebLoginIsNotRenewed(t *testing.T) {
	token := secret("corp-")
	starts, _ := stubs(t, map[string]string{"glab": `case "$*" in
*' token '*) echo ` + token + ` ;;
*oauth2_expiry_date*) echo '02 Jan 25 15:04 UTC' ;;
*is_oauth2*) echo false ;;
esac`})
	got, verr := Token(t.Context(), "gitlab", "gitlab.com")
	if verr != nil || got != token || renewals(starts()) != 0 {
		t.Errorf("%q, %v, started %q", got, verr, starts())
	}
}

func TestWhoAndWhatALoginMayDoAreSaidWithoutWhatElseIsPrinted(t *testing.T) {
	token := secret("gho_")
	starts, _ := stubs(t, map[string]string{"gh": `case "$*" in
'config get user'*) echo somebody ;;
'auth status'*) echo '{"hosts":{"github.com":[{"state":"success","login":"somebody","scopes":"gist, repo, workflow"}]}}' ;;
esac`, "glab": "echo " + token})
	if who := Who(t.Context(), "github", "github.com"); who != "somebody" {
		t.Errorf("who: %q", who)
	}
	if may := May(t.Context(), "github", "github.com"); !slices.Equal(may, []string{"gist", "repo", "workflow"}) {
		t.Errorf("may: %q", may)
	}
	if got := starts(); got[len(got)-1] != "gh auth status --hostname github.com --active --json hosts" {
		t.Errorf("started %q", got)
	}
	// glab says nothing of the second, and a program that answers with a token where
	// a name was asked for is not repeated.
	if may := May(t.Context(), "gitlab", "gitlab.com"); may != nil {
		t.Errorf("glab: %q", may)
	}
	// What is left out is counted: a list that is short of one reads as the whole of it.
	stubs(t, map[string]string{"gh": `echo '{"hosts":{"github.com":[{"scopes":"gist, ` + strings.Repeat("x", 101) + `, ` + token + `"}]}}'`})
	if may := May(t.Context(), "github", "github.com"); !slices.Equal(may, []string{"gist", "and 2 more that cannot be shown here"}) {
		t.Errorf("may: %q", may)
	}
	stubs(t, map[string]string{"gh": `echo '{"hosts":{"github.com":[{"scopes":"` + token + `"}]}}'`})
	if may := May(t.Context(), "github", "github.com"); !slices.Equal(may, []string{"1 permission that cannot be shown here"}) {
		t.Errorf("may: %q", may)
	}
	if who := Who(t.Context(), "gitlab", "gitlab.com"); who != "" {
		t.Errorf("a token was said as a name: %q", who)
	}
}

func waitFor(t *testing.T, path string) {
	t.Helper()
	for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	t.Errorf("%s was never made", filepath.Base(path))
}

// settle waits for the lock a call left to its renewal, which is written in a
// directory the test is about to remove.
func settle(t *testing.T) {
	t.Helper()
	for _, name := range []string{"gh", "glab"} {
		release, err := filelock.Acquire(filepath.Join(os.Getenv("RTA_DATA_DIR"), "login-"+name+".lock"),
			filelock.DefaultStale, filelock.DefaultRetry, 20*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
}

// The lock is between two calls of rta. A data directory that cannot be written, as on a
// container's read-only disk, holds none, and is no reason to be without the login.
func TestALoginIsHadWithADataDirectoryThatCannotBeWritten(t *testing.T) {
	token := secret("gho_")
	stubs(t, map[string]string{"gh": "echo " + token})
	closed := t.TempDir()
	if err := os.Chmod(closed, 0o500); err != nil { //nolint:gosec // a directory nobody may write into is the case
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) }) //nolint:gosec // to be removed again
	for _, dir := range []string{closed, filepath.Join(closed, "none", "yet")} {
		t.Setenv("RTA_DATA_DIR", dir)
		if got, verr := Token(t.Context(), "github", "github.com"); verr != nil || got != token {
			t.Errorf("%q, %+v", got, verr)
		}
	}
	// A lock that cannot be had for another reason may be another call's renewal.
	open := t.TempDir()
	t.Setenv("RTA_DATA_DIR", open)
	if err := os.Mkdir(filepath.Join(open, "login-gh.lock"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, verr := Token(t.Context(), "github", "github.com"); got != "" || verr == nil || verr.Code != "core.login.lock" {
		t.Errorf("a lock that cannot be read: %v, %+v", got != "", verr)
	}
}
