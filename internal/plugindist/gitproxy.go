package plugindist

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strings"

	"golang.org/x/net/http/httpproxy"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// gitVariables are the ones git takes the proxy of an https call from, in its order: the
// first that is set, and one that is set to nothing is no proxy. Go's order is another,
// and it does not read the last two.
var gitVariables = []string{"https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY"}

// unreadProxy refuses, under code, to have a git run in dir fetch repository through a
// proxy whose variable is not written as one, nil where git would not go through it. git
// reads the variable for itself: one version of it calls what is left of the address, and
// another quotes the whole of it, password and all, in the line rta repeats.
//
// **git is asked what it would do, and only once a variable does not read.** Its
// configuration comes before the variables, and can send the call to another address
// altogether (url.<base>.insteadOf), so a variable that is wrong is not always one that is
// in the way.
func unreadProxy(ctx context.Context, code, dir, repository string) *view.Error {
	variable, value := "", ""
	for _, name := range gitVariables {
		if set, ok := os.LookupEnv(name); ok {
			variable, value = name, set
			break
		}
	}
	if value == "" || proxyenv.NamesAHost(asGitReads(value)) {
		return nil
	}
	ask := func(args ...string) (string, bool) {
		out, err := gitCommand(ctx, append([]string{"-C", dir}, args...)...).Output()
		return strings.TrimSpace(string(out)), err == nil
	}
	address, ok := ask("ls-remote", "--get-url", "--", repository)
	if !ok {
		address = repository
	}
	if !throughAProxy(address) {
		return nil
	}
	for _, own := range [][]string{{"--get-urlmatch", "http.proxy", address}, {"--get", "remote.origin.proxy"}} {
		if _, set := ask(append([]string{"config"}, own...)...); set {
			return nil
		}
	}
	return view.Errorf(code, "reaching %s: %v", OriginForDisplay(repository), &proxyenv.Unread{Variable: variable}).
		WithHint(proxyenv.Form)
}

// asGitReads is value as git takes the address of a proxy apart: the name and the
// password, and the host, are what is before the first of / ? and #.
func asGitReads(value string) *url.URL {
	if _, address, schemed := strings.Cut(value, "://"); schemed {
		value = address
	}
	rest := ""
	if i := strings.IndexAny(value, "/?#"); i >= 0 {
		value, rest = value[:i], value[i:]
	}
	return &url.URL{Host: value[strings.LastIndex(value, "@")+1:], Path: rest}
}

// throughAProxy reports whether address is one that git calls through the proxy of an
// https call: an https one, that the environment makes no exception for. The name in small
// letters is read first there too.
func throughAProxy(address string) bool {
	at, err := url.Parse(address)
	if err != nil || at.Scheme != "https" {
		return false
	}
	exceptions, ok := os.LookupEnv("no_proxy")
	if !ok {
		exceptions = os.Getenv("NO_PROXY")
	}
	if exceptions == "" {
		return true
	}
	through, err := (&httpproxy.Config{HTTPSProxy: "proxy.invalid", NoProxy: exceptions}).ProxyFunc()(at)
	return err != nil || through != nil
}

// quotedProxy is git repeating a proxy it was given, which is where its password is.
var quotedProxy = regexp.MustCompile(`(proxy URL ')(.*)(')`)

// gitSaid is what a git that went out and failed said of it, on one line.
func gitSaid(out []byte, err error) string {
	return quotedProxy.ReplaceAllStringFunc(firstLine(string(out), err.Error()), func(quoted string) string {
		parts := quotedProxy.FindStringSubmatch(quoted)
		return parts[1] + textclean.Userinfo(parts[2]) + parts[3]
	})
}
