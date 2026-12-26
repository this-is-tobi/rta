package plugin

import (
	"context"

	"github.com/this-is-tobi/rta/internal/kubeerr"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/pkg/view"
)

// KubectlProxyRefusal is the refusal, under code (kube.proxy.invalid), of a call that a
// kubectl started now would make past the proxy the operator asked for, and nil for every
// other: ask it before each kubectl that reaches a cluster, and start none when it answers.
//
// **kubectl never says this itself.** A proxy variable whose password has a bare % in it
// leaves it no proxy, and it calls the cluster directly; one with a / in it leaves it a part
// of the address. A plugin that reads what kubectl printed learns of a cluster that did not
// answer, or of nothing at all. The refusal names the variable and none of its value, any
// part of which can be the password.
//
// kubectl is the program the plugin starts, and kubeContext the context it gives it, empty
// when it gives none: where that cluster is, and whether the kubeconfig names a proxy of its
// own for it, is asked of that kubectl, with the environment and the kubeconfig a kubectl
// started with neither changed would read. A `kubectl config` calls no cluster, so asking
// this before one refuses a list of contexts that no proxy stands in the way of.
//
// **Nothing is kept from one call to the next.** One plugin process serves every profile, and
// the kubeconfig can change under it. kubectl is asked only while a variable does not read,
// and then it reads a file and calls nobody. When it cannot say, because it is not there, the
// context is not, or ctx is over, the answer is nil: the call to come fails the same way, and
// says why.
func KubectlProxyRefusal(ctx context.Context, code, kubectl, kubeContext string) *view.Error {
	unread := kubeerr.UnreadProxy(ctx, kubectl, kubeContext)
	if unread == nil {
		return nil
	}
	return view.Errorf(code, "%v, so the cluster was not asked", unread).WithHint(proxyenv.Form)
}
