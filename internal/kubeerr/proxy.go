package kubeerr

import (
	"context"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/procgroup"
	"github.com/this-is-tobi/rta/internal/proxyenv"
)

// proxyCeiling bounds the question UnreadProxy asks, which reads a file. A kubectl that
// has not answered it by then does not answer the call either, and that one says so.
const proxyCeiling = 30 * time.Second

// UnreadProxy is the proxy variable that a kubectl started now would not read, where its
// call to the cluster of kubeContext, the current one when empty, was to go through the
// proxy it names. It is nil everywhere else.
//
// **kubectl never says this itself.** It is a Go program and reads HTTPS_PROXY as one: a
// password with a bare % in it leaves no proxy, so the call goes to the cluster directly,
// past the proxy the person asked for, and one with a / in it leaves the name they sign in
// with as the proxy, which is then looked up. What came back was a cluster that did not
// answer.
//
// Where the cluster is, and whether the kubeconfig names a proxy for it, which kubectl
// takes before any variable, is asked of kubectl: it reads one file, or the several that
// KUBECONFIG names, and calls nobody. It is asked only where a variable does not read, so
// that nobody else waits for a second kubectl. An answer that is an error is nil as well: a
// context there is none of is what kubectl says best, and it says so before any call.
func UnreadProxy(ctx context.Context, kubectl, kubeContext string) *proxyenv.Unread {
	if !proxyenv.AnyUnread() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, proxyCeiling)
	defer cancel()
	args := []string{"config", "view", "--minify"}
	if kubeContext != "" {
		args = append(args, "--context="+kubeContext)
	}
	cmd := exec.CommandContext(ctx, kubectl,
		append(args, "-o", `jsonpath={.clusters[0].cluster.server}{"\n"}{.clusters[0].cluster.proxy-url}`)...)
	cmd.WaitDelay = procgroup.WaitDelay
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	server, own, _ := strings.Cut(string(out), "\n")
	if server = strings.TrimSpace(server); server == "" || strings.TrimSpace(own) != "" {
		return nil
	}
	// A server with no scheme is called over plain HTTP, a kubeconfig that holds an authority
	// to check it with included.
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	at, err := url.Parse(server)
	if err != nil {
		return nil
	}
	return proxyenv.Ahead(at)
}
