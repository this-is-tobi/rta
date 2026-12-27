package audit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fakeKubectl installs a kubectl that answers per resource kind and records
// every invocation, so a test can assert not only what came back but what was
// asked for — which is the whole question for the narrowing below.
func fakeKubectl(t *testing.T, bodies map[string]string) (logPath string) {
	t.Helper()
	answers := t.TempDir()
	logPath = filepath.Join(answers, "calls.log")

	var sb strings.Builder
	sb.WriteString("echo \"$@\" >> " + logPath + "\nfor a in \"$@\"; do\n  case \"$a\" in\n")
	for kind, body := range bodies {
		file := filepath.Join(answers, kind+".json")
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		sb.WriteString("    " + kind + ") cat " + file + "; exit 0;;\n")
	}
	sb.WriteString("  esac\ndone\necho '{\"items\":[]}'\n")

	script := filepath.Join(testenv.ProgramsFirst(t, map[string]string{"kubectl": sb.String()}), "kubectl")
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })
	return logPath
}

func calls(t *testing.T, logPath string) string {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		return ""
	}
	return string(b)
}

func newScopedRequest(ns string) plugin.Request {
	return plugin.NewRequest(map[string]any{"namespace": ns}, false, false)
}

// renderText flattens a view to something a test can search. The audits return
// a table whose cells carry the sentences under test.
func renderText(t *testing.T, v view.View) string {
	t.Helper()
	table, ok := v.(view.Table)
	if !ok {
		t.Fatalf("view is %T, want view.Table", v)
	}
	var sb strings.Builder
	for _, row := range table.Rows {
		sb.WriteString(strings.Join(row, " | "))
		sb.WriteByte('\n')
	}
	return sb.String()
}

// The bug this narrowing would have shipped with, stated as a test.
//
// Namespaces are cluster-scoped, so `kubectl get namespaces --namespace=gitea`
// does not filter — kubectl takes the flag and ignores it. Passing the
// narrowing to both reads therefore narrows only the second: the quota read
// comes back holding gitea alone while the namespace read comes back holding
// the whole cluster, and every namespace that is not gitea then looks like one
// with no coverage. The naive version reports nineteen namespaces as findings
// where four qualify, each one a namespace the caller explicitly excluded.
func TestNarrowingAQuotaAuditDoesNotReportOtherNamespaces(t *testing.T) {
	logPath := fakeKubectl(t, map[string]string{
		"namespaces": `{"items":[{"metadata":{"name":"gitea"}},{"metadata":{"name":"argo-cd"}},
			{"metadata":{"name":"monitoring"}},{"metadata":{"name":"vault-system"}}]}`,
		"resourcequotas": `{"items":[]}`,
	})

	missing, verr := coverageGaps(t.Context(), "", "gitea", "resourcequotas")
	if verr != nil {
		t.Fatal(verr)
	}
	if len(missing) != 1 || missing[0] != "gitea" {
		t.Fatalf("missing = %v, want only [gitea] — every other namespace was explicitly excluded", missing)
	}
	// Two stronger claims, because the output above is the same whether or not
	// the reads were actually narrowed — filtering a cluster-wide answer
	// afterwards produces an identical table and leaves the bug one refactor
	// away.
	got := calls(t, logPath)
	// The namespace list must not have been read at all.
	if strings.Contains(got, " namespaces ") {
		t.Errorf("the namespace list was read despite the audit being narrowed:\n%s", got)
	}
	// And the quota read must itself be narrowed. A narrowed audit that still
	// pulls every namespace's objects reads far more than it names, which is
	// the property this whole tool is built to be honest about — and the one
	// thing a caller narrowing an audit is most likely to assume it does not.
	if strings.Contains(got, "--all-namespaces") {
		t.Errorf("the quota read swept every namespace despite the narrowing:\n%s", got)
	}
	if !strings.Contains(got, "--namespace=gitea") {
		t.Errorf("the quota read did not carry the narrowing:\n%s", got)
	}
}

// The cluster-wide path must keep working: a narrowing fix that quietly
// stopped sweeping every namespace would pass the test above and break the
// capability's actual job.
func TestAnUnscopedQuotaAuditStillSweepsEveryNamespace(t *testing.T) {
	fakeKubectl(t, map[string]string{
		"namespaces": `{"items":[{"metadata":{"name":"gitea"}},{"metadata":{"name":"argo-cd"}},
			{"metadata":{"name":"kube-system"}}]}`,
		"resourcequotas": `{"items":[{"metadata":{"namespace":"argo-cd"}}]}`,
	})

	missing, verr := coverageGaps(t.Context(), "", "", "resourcequotas")
	if verr != nil {
		t.Fatal(verr)
	}
	// argo-cd has one; kube-system is filtered as a system namespace.
	if len(missing) != 1 || missing[0] != "gitea" {
		t.Fatalf("missing = %v, want [gitea]", missing)
	}
}

// The system-namespace filter exists so a cluster-wide sweep does not report
// kube-system for a policy nobody expects it to carry. Somebody who typed
// `kube-system` is asking about kube-system, and answering "nothing to report"
// because of a filter they did not ask for is a wrong answer.
func TestANamedSystemNamespaceIsStillAudited(t *testing.T) {
	fakeKubectl(t, map[string]string{"networkpolicies": `{"items":[]}`})

	missing, verr := coverageGaps(t.Context(), "", "kube-system", "networkpolicies")
	if verr != nil {
		t.Fatal(verr)
	}
	if len(missing) != 1 || missing[0] != "kube-system" {
		t.Fatalf("missing = %v, want [kube-system] — a namespace asked for by name is not filtered", missing)
	}
}

// namespacesToCheck must not touch the cluster when narrowed. Proven by
// pointing kubectl at a path that cannot execute: if it were called, this
// would error rather than return the name.
func TestNarrowingSkipsTheNamespaceReadEntirely(t *testing.T) {
	orig := kubectlBin
	kubectlBin = "/nonexistent/kubectl-must-not-run"
	t.Cleanup(func() { kubectlBin = orig })

	names, verr := namespacesToCheck(t.Context(), "", "gitea")
	if verr != nil {
		t.Fatalf("namespacesToCheck contacted the cluster when narrowed: %v", verr)
	}
	if len(names) != 1 || names[0] != "gitea" {
		t.Errorf("names = %v, want [gitea]", names)
	}
}

// Every clean-result sentence was an absolute claim about the cluster, written
// when these audits could only run cluster-wide. Narrowed, those sentences stay
// absolute and become false — an audit of one namespace reporting that no pod
// runs privileged, on a cluster where many do, is worse than no check at all
// because somebody would believe it.
func TestCleanResultsClaimOnlyWhatWasExamined(t *testing.T) {
	if got := within(""); got != "cluster-wide" {
		t.Errorf("within(\"\") = %q", got)
	}
	if got := within("gitea"); !strings.Contains(got, "gitea") {
		t.Errorf("within(gitea) = %q, want the namespace named", got)
	}

	wide := coverageClean("", "NetworkPolicy")
	if !strings.Contains(wide, "every non-system namespace") {
		t.Errorf("cluster-wide coverage sentence = %q", wide)
	}
	scoped := coverageClean("gitea", "NetworkPolicy")
	if strings.Contains(scoped, "every") || !strings.Contains(scoped, "gitea") {
		t.Errorf("scoped coverage sentence = %q, want a claim about gitea alone", scoped)
	}

	// The sharpest case: the cluster-wide RBAC sentence names cluster-admin,
	// and a narrowed run has not examined a single ClusterRoleBinding, so it
	// must not repeat that claim.
	if !strings.Contains(rbacClean(""), "cluster-admin") {
		t.Errorf("cluster-wide rbac sentence = %q", rbacClean(""))
	}
	if strings.Contains(rbacClean("gitea"), "cluster-admin") {
		t.Errorf("scoped rbac sentence = %q, want no claim about cluster-admin", rbacClean("gitea"))
	}
	// And neither claims RoleBindings, which this audit has never read: "no
	// cluster-admin binding" is a claim about every binding there is.
	for _, ns := range []string{"", "gitea"} {
		sentence := strings.ReplaceAll(rbacClean(ns), "ClusterRoleBinding", "")
		if strings.Contains(sentence, "RoleBinding") || strings.Contains(sentence, " binding") {
			t.Errorf("rbac sentence for %q = %q, claims bindings it did not read", ns, rbacClean(ns))
		}
	}
}

// RoleBindings are the grants that matter most to a namespace's owner — a
// RoleBinding of Group devs to cluster-admin in prod, or of every
// unauthenticated request to read secrets — and the audit never reads them.
// Both runs said "no issues in what was checked" about RBAC, which the
// cluster-wide one wrote as "no cluster-admin binding found": a clean bill for
// a kind of object nobody looked at. The row that says so is a check that
// could not run, counted in the overall like the others.
func TestAnRBACAuditSaysItDidNotReadRoleBindings(t *testing.T) {
	for _, ns := range []string{"", "prod"} {
		t.Run("namespace="+ns, func(t *testing.T) {
			logPath := fakeKubectl(t, map[string]string{
				"clusterrolebindings": `{"items":[]}`,
				"roles":               `{"items":[]}`,
				"clusterroles":        `{"items":[]}`,
				// What a read of them would find, and must not be claimed absent.
				"rolebindings": `{"items":[{"metadata":{"namespace":"prod","name":"devs-admin"},
					"roleRef":{"name":"cluster-admin"},"subjects":[{"kind":"Group","name":"system:unauthenticated"}]}]}`,
			})
			out, err := runKubeRBAC(t.Context(), newScopedRequest(ns))
			if err != nil {
				t.Fatal(err)
			}
			rendered := renderText(t, out)
			for _, want := range []string{
				"RoleBindings not examined | unchecked |",
				"1 check could not run",
			} {
				if ns == "" && !strings.Contains(rendered, want) {
					t.Errorf("cluster-wide: missing %q in:\n%s", want, rendered)
				}
				if ns != "" && !strings.Contains(rendered, strings.Replace(want, "1 check", "2 checks", 1)) {
					t.Errorf("namespace %s: missing %q in:\n%s", ns, want, rendered)
				}
			}
			if strings.Contains(rendered, "overall | ok | no issues found") {
				t.Errorf("a clean bill for RBAC with RoleBindings unread:\n%s", rendered)
			}
			if got := calls(t, logPath); strings.Contains(got, " rolebindings ") {
				t.Errorf("the narrow fix reads RoleBindings after all:\n%s", got)
			}
		})
	}
}

// kubectl takes --all-namespaces for a cluster-scoped kind and ignores it. The
// flag in the log read as though ClusterRoles were swept per namespace, which
// is not a thing, and hid what each read was for.
func TestClusterScopedKindsAreNotReadWithAllNamespaces(t *testing.T) {
	logPath := fakeKubectl(t, map[string]string{
		"clusterrolebindings": `{"items":[]}`, "clusterroles": `{"items":[]}`, "roles": `{"items":[]}`,
		"namespaces": `{"items":[{"metadata":{"name":"a"}}]}`, "resourcequotas": `{"items":[]}`,
		"nodes": `{"items":[]}`,
	})
	if _, err := runKubeRBAC(t.Context(), newScopedRequest("")); err != nil {
		t.Fatal(err)
	}
	if _, err := runKubeQuotas(t.Context(), newScopedRequest("")); err != nil {
		t.Fatal(err)
	}
	var nodes list[limitedNamespace]
	if verr := kubeGetJSON(t.Context(), "", "", "nodes", &nodes); verr != nil {
		t.Fatal(verr)
	}
	namespaced := map[string]bool{"roles": true, "resourcequotas": true}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(calls(t, logPath)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "get" {
			continue
		}
		kind := fields[1]
		seen[kind] = true
		if has := strings.Contains(line, "--all-namespaces"); has != namespaced[kind] {
			t.Errorf("get %s: --all-namespaces = %v, want %v:\n%s", kind, has, namespaced[kind], line)
		}
	}
	for _, kind := range []string{"clusterrolebindings", "clusterroles", "roles", "namespaces", "resourcequotas", "nodes"} {
		if !seen[kind] {
			t.Errorf("%s was never read", kind)
		}
	}
}

// Narrowing the RBAC audit drops two thirds of its subject: ClusterRoleBindings
// to cluster-admin and wildcard ClusterRoles belong to no namespace, so they
// cannot be narrowed — only omitted.
//
// Omitting them silently is the dangerous option, because a cluster-admin
// binding is the headline finding this audit exists for: a scoped run would
// otherwise report a clean RBAC posture having never looked. So the omission is
// itself reported. This asserts both halves — that the cluster-scoped reads do
// not happen, and that the result says they did not.
func TestANarrowedRBACAuditSaysWhatItDidNotExamine(t *testing.T) {
	logPath := fakeKubectl(t, map[string]string{
		// A binding that would grade fail if it were ever read.
		"clusterrolebindings": `{"items":[{"metadata":{"name":"oops"},
			"roleRef":{"name":"cluster-admin"},
			"subjects":[{"kind":"Group","name":"system:authenticated"}]}]}`,
		"roles":        `{"items":[]}`,
		"clusterroles": `{"items":[]}`,
	})

	out, err := runKubeRBAC(t.Context(), newScopedRequest("gitea"))
	if err != nil {
		t.Fatal(err)
	}
	got := calls(t, logPath)
	for _, kind := range []string{"clusterrolebindings", "clusterroles"} {
		if strings.Contains(got, " "+kind+" ") {
			t.Errorf("%s was read despite the audit being narrowed to a namespace:\n%s", kind, got)
		}
	}
	rendered := renderText(t, out)
	if !strings.Contains(rendered, "not examined") {
		t.Errorf("a narrowed RBAC audit did not report what it skipped:\n%s", rendered)
	}
	// In the overall too, which is the line read first: "no issues found"
	// was the clean RBAC posture the row above exists to deny.
	if !strings.Contains(rendered, "could not run") {
		t.Errorf("a narrowed RBAC audit's overall did not say what it skipped:\n%s", rendered)
	}
	// And it must not have reported the binding it never read.
	if strings.Contains(rendered, "oops") {
		t.Errorf("a narrowed audit reported a cluster-scoped finding:\n%s", rendered)
	}
}

// kubectl answers an empty list, and exit 0, for any namespace at all —
// `prd` typed for `prod` included — so every narrowed audit reported about a
// namespace that does not exist: a warning for its missing quota, or a clean
// bill for its pods. Asked first, the cluster says NotFound, and the audit
// says so. A context that may not read namespaces gets its audit, and a row
// saying the name could not be confirmed.
func TestANarrowedKubeAuditRefusesANamespaceThatDoesNotExist(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "kubectl")
	body := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"  'get namespace nope '*) echo 'Error from server (NotFound): namespaces \"nope\" not found' >&2; exit 1;;\n" +
		"  'get namespace hidden '*) echo 'Error from server (Forbidden): namespaces \"hidden\" is forbidden: " +
		"User \"u\" cannot get resource \"namespaces\"' >&2; exit 1;;\n" +
		"esac\n" +
		"echo '{\"items\":[]}'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })

	audits := map[string]func(context.Context, plugin.Request) (view.View, error){
		"rbac": runKubeRBAC, "podsecurity": runKubePodSecurity,
		"quotas": runKubeQuotas, "netpol": runKubeNetworkPolicy,
		"eol": func(ctx context.Context, req plugin.Request) (view.View, error) {
			return runKubeEOLAt(ctx, req, "http://127.0.0.1:1")
		},
	}
	for name, run := range audits {
		_, err := run(t.Context(), newScopedRequest("nope"))
		if err == nil {
			t.Errorf("%s answered a report about a namespace that does not exist", name)
		} else if ve := view.AsError(err, "x"); ve.Code != "audit.kube.namespace.notfound" {
			t.Errorf("%s on a namespace that does not exist: %+v, want audit.kube.namespace.notfound", name, ve)
		}
		if name == "eol" {
			continue // the rest of it asks endoflife.date, which this test does not stand up
		}
		out, err := run(t.Context(), newScopedRequest("hidden"))
		if err != nil {
			t.Fatalf("%s where namespaces cannot be read: %v", name, err)
		}
		if got := renderText(t, out); !strings.Contains(got, "could not be confirmed") {
			t.Errorf("%s did not say the namespace could not be confirmed:\n%s", name, got)
		}
	}
}

// A namespace goes into a kubectl argument, and a name that is not one should
// be refused as a name rather than surface as kubectl's complaint about a flag.
func TestAnUnusableNamespaceIsRefused(t *testing.T) {
	for _, bad := range []string{"-kubeconfig=/tmp/theirs", "Gitea", "git ea", "a/b", strings.Repeat("x", 64), " gitea", " "} {
		if verr := checkNamespace(bad); verr == nil {
			t.Errorf("%q was accepted as a namespace name", bad)
		}
	}
	for _, ok := range []string{"", "gitea", "kube-system", "a", "argo-cd-2"} {
		if verr := checkNamespace(ok); verr != nil {
			t.Errorf("%q was refused: %v", ok, verr)
		}
	}
}

// The namespace an audit reads is the record the gate judged. It was trimmed
// first, so a call on " prod" — its own record to the gate, which a grant on
// prod does not cover — audited prod, and a namespace of white space alone
// trimmed to none and audited the whole cluster. Each is refused as a name,
// before kubectl is asked anything.
func TestANamespaceWithWhiteSpaceAroundItIsRefusedBeforeKubectlIsAsked(t *testing.T) {
	nbsp := string(rune(0xa0))
	audits := map[string]func(context.Context, plugin.Request) (view.View, error){
		"rbac": runKubeRBAC, "podsecurity": runKubePodSecurity,
		"quotas": runKubeQuotas, "netpol": runKubeNetworkPolicy,
		"eol": func(ctx context.Context, req plugin.Request) (view.View, error) {
			return runKubeEOLAt(ctx, req, "http://127.0.0.1:1")
		},
	}
	for _, ns := range []string{" prod", "prod ", "prod" + nbsp, "prod\n", " ", "\t"} {
		for name, run := range audits {
			logPath := fakeKubectl(t, map[string]string{})
			_, err := run(t.Context(), newScopedRequest(ns))
			if ve := view.AsError(err, "x"); err == nil || ve.Code != "audit.kube.namespace.invalid" {
				t.Errorf("%s on namespace %q: err = %v, want audit.kube.namespace.invalid", name, ns, err)
			}
			if got := calls(t, logPath); got != "" {
				t.Errorf("%s on namespace %q asked kubectl:\n%s", name, ns, got)
			}
		}
	}
}
