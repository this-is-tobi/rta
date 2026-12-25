package tunnel

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/kubeerr"
	"github.com/this-is-tobi/rta/internal/procgroup"
	"github.com/this-is-tobi/rta/pkg/view"
)

// secretSource resolves which cluster and namespace this target's Secret is
// read from.
//
// Kube wins when both are set, and that ordering is only a tiebreak on input
// config.Check already refuses: a connection states one or the other, so
// reaching here with both means something upstream stopped enforcing it, and
// preferring the coordinate keeps the answer the same as it was before
// SecretsFrom existed rather than silently moving where credentials come from.
func (t Target) secretSource() (kctx, ns string, verr *view.Error) {
	if t.Kube != "" {
		k, n, _, _, _, verr := parseKube(t.Kube)
		return k, n, verr
	}
	return parseKubeNamespace(t.SecretsFrom)
}

// Secrets reads the credentials a target names and returns them keyed by the
// *input* they fill.
//
// The mapping is the operator's, never the plugin's. That is the same rule
// that made the local-credential environment variable derived rather than
// declared: a plugin that could name the secret it wanted
// would be a plugin that could name any secret in the namespace and have the
// host fetch it. Here a plugin declares only that it has an input; which
// secret key fills it is written in the operator's own file.
//
// The value reaches the plugin the way every other credential does — over the
// AutoMTLS socket, resolved by the host — so nothing here is written to
// configuration, exported into an environment, or visible in an argv.
func Secrets(ctx context.Context, name string, t Target) (map[string]string, *view.Error) {
	if t.Secret == "" || len(t.From) == 0 {
		return nil, nil
	}
	// Only the context and namespace are ever used, whichever field stated
	// them — the kind, name and port of a full coordinate are the forward's
	// business and are discarded here. That is exactly why SecretsFrom can
	// exist: reading a Secret never needed the service half, so a connection
	// that opens no forward can still say which namespace to read from.
	kctx, ns, verr := t.secretSource()
	if verr != nil {
		return nil, verr
	}
	if _, err := exec.LookPath(kubectl); err != nil {
		return nil, view.Errorf("tunnel.kubectl.missing",
			"profile %q reads its credentials from a cluster secret and kubectl is not on $PATH", name).
			WithHint("rta shells out rather than linking client-go, so the cluster " +
				"credentials you already have keep working — install kubectl, or " +
				"drop `secret:` and export the credential yourself")
	}
	if verr := proxyUnread(ctx, fmt.Sprintf("profile %q", name), kctx); verr != nil {
		return nil, verr
	}

	// One call, not one per key: N invocations is N cluster round trips and N
	// chances to see a secret mid-rotation and assemble a username from
	// before it with a password from after. It asks for the mapped keys' values
	// and nobody else's (mappedKeys).
	//
	// The namespace is the coordinate's own. A coordinate already names
	// context/namespace, and letting a reference reach into a different one
	// would turn a coordinate for one service into a general-purpose cluster
	// reader — a secret somewhere else is a different connection.
	// `--` before the positional, the same belt-and-braces parseSSH applies
	// to its own argv: the name is refused at parse time for a leading dash,
	// and this keeps the guarantee if that ever moves. Without it a Secret
	// named `--kubeconfig=...` is read by kubectl as a flag, and a kubeconfig
	// naming an exec credential plugin runs it.
	cmd := exec.CommandContext(ctx, kubectl,
		"--context", kctx, "--namespace", ns,
		"get", "secret", "-o", mappedKeys(t.From), "--", t.Secret)
	// The same bound the completion path pays, for a stronger reason: this
	// runs on every call whose connection names `secret:`, so a kubeconfig
	// whose credential helper leaves something behind wedged the whole rta
	// invocation permanently — no error, no ceiling, and the caller's context
	// ignored, because what is stuck is os/exec's copying goroutines rather
	// than the process. Over MCP that is a tool call that never answers and
	// an agent that never gets its turn back.
	cmd.WaitDelay = procgroup.WaitDelay
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// ErrWaitDelay means the process finished and something else was holding
	// the pipes; the bytes may be the whole answer or a prefix of it. The
	// answer says itself where it ends, so readKeys below is a better judge of
	// which than a blanket refusal that throws away a complete answer.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		// The caller's own clock, before what kubectl said: a kubectl killed
		// for running out of it says nothing, and the empty-stderr branch of
		// secretFailed would name a failure to read a secret that was never
		// given the time to be read. Open, probeSSH and kubeLines already
		// report their deadlines as deadlines.
		if ctx.Err() != nil {
			return nil, view.Errorf("tunnel.secret.timeout",
				"profile %q: kubectl did not return secret %q in time", name, t.Secret).
				WithHint("`kubectl --context " + kctx + " -n " + ns + " get secret " + t.Secret +
					"` by hand shows what it is waiting for")
		}
		return nil, secretFailed(name, ns, t.Secret, stderr.String())
	}

	keys, whole := readKeys(string(out))
	if !whole {
		return nil, view.Errorf("tunnel.secret.unreadable",
			"profile %q: kubectl's answer for secret %q does not end where it should", name, t.Secret).
			WithHint("nothing of it was used: a password cut short is still a password, and a wrong one. " +
				"Run it again")
	}

	// Sorted, so a connection that maps three missing keys names the same one
	// twice running and a rerun is about the cluster.
	inputs := make([]string, 0, len(t.From))
	for input := range t.From {
		inputs = append(inputs, input)
	}
	sort.Strings(inputs)

	filled := make(map[string]string, len(t.From))
	for _, input := range inputs {
		key := t.From[input]
		encoded, ok := keys[key]
		if !ok {
			return nil, view.Errorf("tunnel.secret.key.missing",
				"profile %q maps %q to key %q, which secret %q does not have",
				name, input, key, t.Secret).
				WithHint("it has: " + strings.Join(keysOf(keys), ", "))
		}
		value, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, view.Errorf("tunnel.secret.undecodable",
				"profile %q: key %q of secret %q is not base64", name, key, t.Secret)
		}
		filled[input] = string(value)
	}
	return filled, nil
}

// answerEnds is the last line of what mappedKeys has kubectl print: Kubernetes takes
// no key of that name, so it is none of the Secret's.
const answerEnds = "."

// mappedKeys is the output kubectl is asked for: a line for each key the Secret has,
// with the value beside the ones from maps, and answerEnds after the last.
//
// **A Secret is granted whole and is not read whole.** One commonly holds more than a
// connection names, as cert-manager and CloudNativePG keep a certificate authority's
// private key beside the certificate a profile trusts, and `-o json` put all of it in
// the memory of a process an agent's calls run in. The names of the others are asked for
// because a mapping that names no key is answered with the ones there are.
//
// A key is the operator's text and goes in as a string of the template's own language,
// which is Go's, so that no spelling of one is read as part of the template.
func mappedKeys(from map[string]string) string {
	var named strings.Builder
	for _, key := range slices.Compact(slices.Sorted(maps.Values(from))) {
		named.WriteString(" " + strconv.Quote(key))
	}
	return `go-template={{range $k, $v := .data}}{{$k}}{{if eq $k` + named.String() +
		`}} {{$v}}{{end}}{{"\n"}}{{end}}` + answerEnds + `{{"\n"}}`
}

// readKeys is what mappedKeys had kubectl print: the Secret's keys, with the value, still
// base64, of the mapped ones, and whether the answer is there to its end.
func readKeys(answer string) (keys map[string]string, whole bool) {
	lines, whole := strings.CutSuffix("\n"+answer, "\n"+answerEnds+"\n")
	keys = map[string]string{}
	for line := range strings.SplitSeq(lines, "\n") {
		if key, encoded, _ := strings.Cut(line, " "); key != "" {
			keys[key] = encoded
		}
	}
	return keys, whole
}

// secretFailed classifies kubectl's refusal.
//
// Reading a secret and opening a port-forward are different permissions —
// `get` on `secrets` against `create` on `pods/portforward` — and an operator
// commonly has one and not the other. A message that does not say which was
// refused sends them to check the wrong thing.
func secretFailed(name, ns, secret, stderr string) *view.Error {
	s := strings.TrimSpace(stderr)
	one := s
	if i := strings.IndexByte(one, '\n'); i >= 0 {
		one = one[:i]
	}
	if exe, ok := kubeerr.CredentialPluginMissing(s); ok {
		return credentialMissing(fmt.Sprintf("profile %q", name), exe)
	}
	switch {
	case strings.Contains(s, "not found"):
		return view.Errorf("tunnel.secret.missing",
			"profile %q names secret %q, which does not exist in namespace %q", name, secret, ns).
			WithHint("`kubectl -n " + ns + " get secrets` lists them")
	case kubeerr.CredentialHelperFailed(s), kubeerr.NotAuthenticated(s):
		// The same split the forward's own classifier makes, and it matters
		// more here: this is the path that fetches a credential, so "not
		// allowed to read secret X" sends somebody to argue about RBAC for a
		// secret they can read perfectly well once they log in again.
		return loginFailed(fmt.Sprintf("profile %q", name), s).
			WithHint("nothing was refused — the request never got that far. " +
				"`kubectl -n " + ns + " get secrets` fails the same way, and succeeds " +
				"once you have authenticated again")
	case kubeerr.Unreachable(s) != "":
		return clusterUnreachableError(name, s, "kubectl -n "+ns+" get secrets")
	case strings.Contains(s, "forbidden"):
		return view.Errorf("tunnel.secret.denied",
			"profile %q: not allowed to read secret %q in namespace %q", name, secret, ns).
			WithHint("this is the cluster refusing, not rta — you are authenticated, and the " +
				"verb is `get` on `secrets`, which is a different permission from the one " +
				"port-forward needs")
	case s == "":
		return view.Errorf("tunnel.secret.unreadable",
			"profile %q: kubectl could not read secret %q", name, secret)
	default:
		return view.Errorf("tunnel.secret.unreadable", "%s: %s", name, one).
			WithHint("that message is kubectl's; rta shells out to it so your cluster " +
				"credentials keep working")
	}
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return []string{"(no keys)"}
	}
	return out
}
