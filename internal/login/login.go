// Package login asks another program for the login it already holds: gh for a
// call of the github plugin, glab for one of the gitlab plugin.
//
// **Nothing is copied.** The program is asked for the token at each call, and
// what it answers is handed to that call and kept nowhere: no file, no cache, no
// message. Signing out of the program is what takes the login away, and there is
// no second copy of a broad credential for anybody to forget.
//
// This package answers for one server, and decides nothing about who may have
// the answer. The two places that do are internal/ownlogin, for what a person
// runs, and internal/profile, for a connection that names a login: an agent
// reaches the second alone, through a grant.
package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// program is how one program is asked. The arguments are rta's, whole, and the
// server is the last of them.
type program struct {
	name string
	// server is the name the program keeps its login under for the host an API is
	// on, "" for a host it keeps none for. nil is a program that uses one name.
	server func(host string) string
	token  []string
	user   []string
	signIn []string
	status []string
	// quiet is what keeps the program from asking, from looking for its own next
	// version and from reporting that it was run.
	quiet []string
	// ownToken is the variables the program takes a token from before its login.
	ownToken []string
	// renews is that asking for the token may renew the login on the way.
	renews bool
}

var programs = map[string]program{
	"gh": {
		name:     "gh",
		server:   githubServer,
		token:    []string{"auth", "token", "--hostname"},
		user:     []string{"config", "get", "user", "--host"},
		signIn:   []string{"auth", "login", "--hostname"},
		status:   []string{"auth", "status", "--hostname"},
		quiet:    []string{"GH_NO_UPDATE_NOTIFIER=1", "GH_PROMPT_DISABLED=1"},
		ownToken: []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"},
		renews:   true,
	},
	"glab": {
		name:     "glab",
		token:    []string{"config", "get", "token", "--host"},
		user:     []string{"config", "get", "user", "--host"},
		signIn:   []string{"auth", "login", "--hostname"},
		status:   []string{"auth", "status", "--hostname"},
		quiet:    []string{"GLAB_CHECK_UPDATE=false", "GLAB_SEND_TELEMETRY=false", "NO_PROMPT=true"},
		ownToken: []string{"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN"},
	},
}

// of is the program a call of namespace's plugin acts with the login of, for a
// server named as the program names it. The name is held to what Server answers
// even where Server gave it: it goes to the program as an argument, and a
// caller's own spelling of one could be a flag.
func of(namespace, server string) (program, *view.Error) {
	name, _ := plugin.LoginProgram(namespace)
	p, known := programs[name]
	if !known {
		return program{}, view.Errorf("core.login.unknown", "rta knows no program that %s could act with the login of", namespace)
	}
	if named, ok := Server(namespace, "https://"+server); !ok || named != server {
		return program{}, view.Errorf("core.login.server", "%s keeps no login for %q", name, textclean.Address(server))
	}
	return p, nil
}

// CodeCancelled is the refusal of a call that was stopped while its program was asked: the
// person's own doing, where any other is a login that cannot be had.
const CodeCancelled = "core.login.cancelled"

// Token is the token namespace's program holds for server, which is one Server
// answered.
//
// Each refusal says which program, how to sign in, and nothing the program
// printed: what a program prints beside a token, or in its place, is not known
// not to be one.
func Token(ctx context.Context, namespace, server string) (string, *view.Error) {
	p, verr := of(namespace, server)
	if verr != nil {
		return "", verr
	}
	ask := func(ctx context.Context) (string, *view.Error) { return p.tokenFor(ctx, server) }
	if p.renews {
		return p.whole(ctx, server, ask)
	}
	token, verr := ask(ctx)
	if verr != nil || lasting(token) {
		return token, verr
	}
	if !p.ended(ctx, server) {
		return token, nil
	}
	return p.whole(ctx, server, func(ctx context.Context) (string, *view.Error) {
		// Asked again under the lock: the call that held it before this one renewed
		// the same login, and renewing it twice would end the one just made.
		if p.ended(ctx, server) {
			_, _ = p.ask(ctx, server, p.status...)
			if p.ended(ctx, server) {
				return "", view.Errorf("core.login.ended", "%s's login for %s has ended, and %s did not renew it",
					p.name, server, p.name).WithHint(p.signsIn(server))
			}
		}
		return p.tokenFor(ctx, server)
	})
}

// tokenFor asks the program for server's token and holds what it prints to being
// one.
func (p program) tokenFor(ctx context.Context, server string) (string, *view.Error) {
	printed, verr := p.ask(ctx, server, p.token...)
	if verr != nil {
		return "", verr
	}
	// glab answers a server it knows nothing of with nothing, and succeeds.
	if strings.TrimSpace(printed) == "" {
		return "", p.signedOut(server)
	}
	token, whole := strings.CutSuffix(printed, "\n")
	if !whole || !plainToken(token) {
		return "", view.Errorf("core.login.unreadable", "what %s answered for %s is not a token", p.name, server).
			WithHint("nothing of it was used: `" + p.typed(p.status, server) + "` by hand says what it holds")
	}
	return token, nil
}

// plainToken is whether s can be a token: one word of printable ASCII, and no
// longer than one is.
func plainToken(s string) bool {
	const longest = 4096
	if s == "" || len(s) > longest {
		return false
	}
	for _, c := range []byte(s) {
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}

// lasting is whether a token says by its own spelling that it is a personal one,
// which does not end after two hours. It is what keeps the common login at one
// start of the program: whether any other has ended is another question to ask.
func lasting(token string) bool { return strings.HasPrefix(token, "glpat-") }

// ended is whether the login glab holds for server is a web one whose time is
// over. glab answers with it all the same, and only its status renews it. A date
// that does not read is no reason to renew: the server is the judge of the token.
func (p program) ended(ctx context.Context, server string) bool {
	const early = 10 * time.Second
	date, verr := p.ask(ctx, server, "config", "get", "oauth2_expiry_date", "--host")
	if verr != nil {
		return false
	}
	until, err := time.Parse(time.RFC822, strings.TrimSpace(date))
	if err != nil || time.Now().Before(until.Add(-early)) {
		return false
	}
	// The date stays behind a web login that a token of the person's own replaced.
	web, verr := p.ask(ctx, server, "config", "get", "is_oauth2", "--host")
	return verr == nil && strings.TrimSpace(web) == "true"
}

// Who is who namespace's program is signed in to server as, "" when it does not
// say. It asks no network, and says nothing of whether there is a login: gh knows no
// user for a server it holds a token for by hand, and Token is what tells the rest.
func Who(ctx context.Context, namespace, server string) string {
	p, verr := of(namespace, server)
	if verr != nil {
		return ""
	}
	printed, verr := p.ask(ctx, server, p.user...)
	if verr != nil {
		return ""
	}
	return said(printed)
}

// May is what the login namespace's program holds for server may do, which gh asks
// its server and glab does not say. nil when nothing said so.
func May(ctx context.Context, namespace, server string) []string {
	p, verr := of(namespace, server)
	if verr != nil || p.name != "gh" {
		return nil
	}
	printed, verr := p.whole(ctx, server, func(ctx context.Context) (string, *view.Error) {
		return p.askWith(ctx, append(append(slices.Clone(p.status), server), "--active", "--json", "hosts"), server)
	})
	if verr != nil {
		return nil
	}
	var answer struct {
		Hosts map[string][]struct {
			Scopes string `json:"scopes"`
		} `json:"hosts"`
	}
	if json.Unmarshal([]byte(printed), &answer) != nil {
		return nil
	}
	var may []string
	unsaid := 0
	for _, account := range answer.Hosts[server] {
		for scope := range strings.SplitSeq(account.Scopes, ",") {
			if strings.TrimSpace(scope) == "" {
				continue
			}
			if scope = said(scope); scope == "" {
				unsaid++
				continue
			}
			may = append(may, scope)
		}
	}
	// Counted, since a person reads the list as all of it and says yes to that.
	switch {
	case unsaid > 0 && len(may) > 0:
		may = append(may, fmt.Sprintf("and %d more that cannot be shown here", unsaid))
	case unsaid > 0:
		may = []string{format.CountOf(unsaid, "permission") + " that cannot be shown here"}
	}
	return may
}

// said is a word a program said, as rta may print it: one line, bounded, and
// nothing where it holds what a token looks like.
func said(printed string) string {
	const longest = 100
	word := strings.TrimSpace(printed)
	if len(word) > longest || strings.ContainsAny(word, "\n\r") || textclean.HasToken(word) {
		return ""
	}
	return textclean.Terminal(word)
}

// Installed is whether namespace's program is on this machine.
func Installed(namespace string) bool {
	name, _ := plugin.LoginProgram(namespace)
	if name == "" {
		return false
	}
	_, err := exec.LookPath(name)
	return err == nil
}

// SignIn is the command that signs namespace's program in to server.
func SignIn(namespace, server string) string {
	name, _ := plugin.LoginProgram(namespace)
	p := programs[name]
	return p.typed(p.signIn, server)
}

// typed is a command of the program as a person types it.
func (p program) typed(args []string, server string) string {
	return p.name + " " + strings.Join(append(slices.Clone(args), server), " ")
}

func (p program) signsIn(server string) string {
	return "`" + p.typed(p.signIn, server) + "` signs in"
}

// signedOut is the refusal of a login the program does not hold. It names a token
// the environment holds, which the program would have answered with and rta takes
// out of what it is started with (environment): its status says it is signed in.
func (p program) signedOut(server string) *view.Error {
	hint := p.signsIn(server)
	for _, name := range p.ownToken {
		if os.Getenv(name) != "" {
			hint += "; $" + name + " is a token of this shell's and no login, so it is left out"
			break
		}
	}
	return view.Errorf("core.login.signedout", "%s is not signed in to %s", p.name, server).WithHint(hint)
}

// stopped is the refusal of a call whose own time ran out, or that was cancelled,
// while the program was asked.
func (p program) stopped(err error, server string) *view.Error {
	if errors.Is(err, context.Canceled) {
		return view.Errorf(CodeCancelled, "the call was cancelled while %s was asked for its login", p.name)
	}
	return view.Errorf("core.login.timeout", "%s did not give its login for %s in time", p.name, server).
		WithHint("`" + p.typed(p.status, server) + "` by hand shows what it waits for: a keychain that asks, most often")
}
