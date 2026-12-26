package view_test

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Each grade is read back from its own word, and a text is only ever read as one of them:
// what a word is read as is decided in a package that cannot name the grades.
func TestATextIsReadAsOneOfTheGrades(t *testing.T) {
	for _, g := range view.Grades() {
		if got := view.GradeOf(string(g)); got != g {
			t.Errorf("view.GradeOf(%q) = %q", g, got)
		}
		if !g.OK() {
			t.Errorf("%q is listed among the grades and is none", g)
		}
	}
	for _, none := range []view.Grade{"", "expired", "OK", "ok "} {
		if none.OK() {
			t.Errorf("%q is taken for a grade", none)
		}
	}
	for _, text := range []string{"", "expired", "Running", "something-else", "WARN <30d", "—"} {
		if got := view.GradeOf(text); !got.OK() {
			t.Errorf("view.GradeOf(%q) = %q, which is no grade", text, got)
		}
	}
}

// A fact a page could not read is a warning in the words the contract has for it, which
// the plugins and rta's own overviews use so that it is graded at all.
func TestCouldNotReadIsAWarning(t *testing.T) {
	for _, line := range []string{view.CouldNotRead("needs the nodes"), view.CouldNotRead("")} {
		if got := view.GradeOf(line); got != view.GradeWarn {
			t.Errorf("view.GradeOf(%q) = %q, want a warning", line, got)
		}
	}
}

func TestATextIsGradedByTheWordItLeadsWith(t *testing.T) {
	tests := []struct {
		in   string
		want view.Grade
	}{
		{"ok", view.GradeOK},
		{"OK", view.GradeOK},
		{"valid", view.GradeOK},
		{"open", view.GradeOK},
		{"read", view.GradeOK},
		{"WARN <30d", view.GradeWarn},
		{"write", view.GradeWarn},
		{"ERROR: connection refused", view.GradeFail},
		{"EXPIRED", view.GradeFail},
		{"INVALID: x509", view.GradeFail},
		{"destructive", view.GradeFail},
		{"closed", view.GradeInfo},
		{"info", view.GradeInfo},
		{"", view.GradePlain},
		{"something-else", view.GradePlain},
	}
	for _, tt := range tests {
		if got := view.GradeOf(tt.in); got != tt.want {
			t.Errorf("view.GradeOf(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// Every status word the plugins actually emit is coloured.
//
// An unrecognised word classifies Neutral and renders with no colour at all,
// which fails in the quietest possible direction: `sys load` graded itself
// "overloaded" and `eol` graded a dead release "EOL", and both were drawn
// plainer than the "ok" beside them. Nothing said so, because a colour that is
// missing looks like a colour that was not wanted.
//
// The literals are carried here rather than derived, because deriving them
// would mean running every capability and reading its cells. To refresh:
//
//	grep -rhoE 'return "[^"]+"' builtin plugins | sort -u
//
// and add any that a KindStatus column can hold.
func TestEveryStatusWordTheBuiltinsUseIsColoured(t *testing.T) {
	cases := map[string]view.Grade{
		// sys: load, usage, temperature
		"ok":             view.GradeOK,
		"busy":           view.GradeWarn,
		"overloaded":     view.GradeFail,
		"WARN >80%":      view.GradeWarn,
		"ERROR >90%":     view.GradeFail,
		"WARN high":      view.GradeWarn,
		"ERROR critical": view.GradeFail,
		// cert
		"valid":   view.GradeOK,
		"expired": view.GradeFail,
		// eol
		"EOL": view.GradeFail,
		// net
		"open":        view.GradeOK,
		"closed":      view.GradeInfo,
		"no answer":   view.GradeWarn,
		"unreachable": view.GradeFail,
		"up":          view.GradeOK,
		"down":        view.GradeFail,
		// grant and the permission columns
		"read":        view.GradeOK,
		"write":       view.GradeWarn,
		"destructive": view.GradeFail,
		"active":      view.GradeOK,
		// audit's own register (report.go: stOK/stWarn/stFail/stInfo)
		"warn":      view.GradeWarn,
		"fail":      view.GradeFail,
		"info":      view.GradeInfo,
		"unchecked": view.GradeInfo,
		// pkg
		"outdated":       view.GradeWarn,
		"pending reboot": view.GradeWarn,
		// note: itemstore.DueStatus, which the Due column leads with
		"OVERDUE":           view.GradeFail,
		"OVERDUE · Sep 1":   view.GradeFail,
		"WARN today":        view.GradeWarn,
		"WARN soon · Oct 6": view.GradeWarn,
		"done · Oct 2":      view.GradeInfo,
		// profiles and the panes
		"invalid":  view.GradeFail,
		"disabled": view.GradeInfo,
		"none":     view.GradeInfo,
		"off":      view.GradeInfo,
		// the lines an overview gives when its backend is not there: docker's
		// daemon, kube's cluster and its nodes, which are key/value pages
		"did not answer — Unable to connect to the server: dial tcp 127.0.0.1:1: connect: connection refused": view.GradeFail,
		"was never contacted — no kubeconfig":                               view.GradeFail,
		"answered, and refused — namespaces is forbidden":                   view.GradeFail,
		"answered, and did not accept this credential — Unauthorized":       view.GradeFail,
		"could not be read — nodes is forbidden: User cannot list resource": view.GradeWarn,
		// a store that is up and answers nothing until it is opened, and an
		// overview that has no reading of its backend: vault's seal state, and
		// the words docker and qdrant already say
		"sealed — 0 of 1 unseal key shares given": view.GradeFail,
		"unreadable — profile prod refused":       view.GradeWarn,
		"not initialized":                         view.GradeWarn,
		// agent: how a call in a session's timeline ended (activity.Outcome*)
		"failed":  view.GradeFail,
		"stopped": view.GradeInfo,
		"ended":   view.GradeInfo,
		// agent: a call a rule asked the person about, and what came of it
		"asked → ran":       view.GradeWarn,
		"asked · no result": view.GradeWarn,
		// agent: a session whose record does not show all it did
		"unclear — it took in untrusted input and reached outward": view.GradeWarn,
		// agent: the log's result for a call the boundary did not make, and
		// for one that handed the agent a stored value; a session's timeline
		// says the first two of a call rta's record refused
		"refused · no grant":      view.GradeWarn,
		"refused · you declined":  view.GradeWarn,
		"refused":                 view.GradeWarn,
		"declined":                view.GradeWarn,
		"revealed · by grant":     view.GradeWarn,
		"revealed · you approved": view.GradeWarn,
		// agent: a waiting call that would hand over a stored value, which a
		// screen says in place of the "write" its gate has it under
		"reveal": view.GradeWarn,
		// hook status: hooks that are not what this rta wrote, or that do
		// not report a CLI that ran — each one the doctor warns of
		"edited":            view.GradeWarn,
		"records elsewhere": view.GradeWarn,
		"not reporting":     view.GradeWarn,
		"rules not read":    view.GradeWarn,
	}
	for word, want := range cases {
		if got := view.GradeOf(word); got != want {
			t.Errorf("view.GradeOf(%q) = %v, want %v", word, got, want)
		}
		if view.GradeOf(word) == view.GradePlain {
			t.Errorf("%q renders with no colour at all", word)
		}
	}
}

// A state with its reason on the line below leads with its word as one with the
// reason after a dash does. The reason often opens with a host, a path or a
// count, and read as part of the first word it made a name of a failure, which
// was drawn plain and left its tile's border grey.
func TestALineBreakEndsTheWordAValueIsGradedBy(t *testing.T) {
	for value, want := range map[string]view.Grade{
		"failed\nregistry.example.invalid/relay":       view.GradeFail,
		"warn\r\n/srv/relay/values.yaml":               view.GradeWarn,
		"ok\n3/3 pods":                                 view.GradeOK,
		"open-webui\nfailed":                           view.GradePlain,
		"down.example.invalid\ndid not answer in time": view.GradePlain,
	} {
		if got := view.GradeOf(value); got != want {
			t.Errorf("view.GradeOf(%q) = %v, want %v", value, got, want)
		}
	}
}

// The words the first-party plugins put in a status cell or at the head of an
// overview's line, read from their sources (every KindStatus column and the
// pairs of the overviews), listed by what each says about the thing it names.
//
// The guard above holds the built-ins' words; these are the plugins' that the
// host cannot derive, because a plugin is another program. The trouble words
// were drawn plainest of all (a NotReady node, a CrashLoopBackOff pod and an
// unhealthy container beside an "ok" in green), and the host is the one place
// that can colour them for every plugin at once. To refresh, read the status
// columns of rta-plugins (grep -rn KindStatus plugins) and add what a cell can
// hold.
func TestEveryStatusWordThePluginsUseIsColouredAsItsTroubleDeserves(t *testing.T) {
	cases := map[string]view.Grade{
		// kube nodes, pods, containers: the words kubectl prints in STATUS
		"Ready":                 view.GradeOK,
		"NotReady":              view.GradeFail,
		"Unknown":               view.GradeWarn,
		"Terminating":           view.GradeWarn,
		"Pending":               view.GradeWarn,
		"Failed":                view.GradeFail,
		"Evicted":               view.GradeFail,
		"OOMKilled":             view.GradeFail,
		"Error":                 view.GradeFail,
		"CrashLoopBackOff":      view.GradeFail,
		"ImagePullBackOff":      view.GradeFail,
		"ErrImagePull":          view.GradeFail,
		"Init:CrashLoopBackOff": view.GradeFail,
		"Init:ImagePullBackOff": view.GradeFail,
		"Init:Error":            view.GradeFail,
		"Init:OOMKilled":        view.GradeFail,
		"Warning":               view.GradeWarn,
		"expiring soon":         view.GradeWarn,
		"expired":               view.GradeFail,
		"ok":                    view.GradeOK,
		"unknown — not stamped at provision time": view.GradeWarn,
		// docker: a container's state and its healthcheck
		"unhealthy":  view.GradeFail,
		"restarting": view.GradeWarn,
		"dead":       view.GradeFail,
		// qdrant, etcd and redis spell theirs in the register already; redis's
		// own INFO says "err" for a failed save
		"fail — dead":        view.GradeFail,
		"pending — recovery": view.GradeWarn,
		"warn — active, but the peer cannot be messaged": view.GradeWarn,
		"unreachable — no route from here":               view.GradeFail,
		"down — link disconnected":                       view.GradeFail,
		"err":                                            view.GradeFail,
		// pkg: a tool whose version could not be compared
		"unknown — its version could not be read": view.GradeWarn,
		// pg, mysql and mariadb: a replication facet the role may not see
		"unknown": view.GradeWarn,
		// cnpg grades in ok/warn/fail/info
		"info": view.GradeInfo,
		// a degraded service, whoever says it
		"degraded":                   view.GradeWarn,
		"degraded — 2 of 3 replicas": view.GradeWarn,
	}
	for word, want := range cases {
		if got := view.GradeOf(word); got != want {
			t.Errorf("view.GradeOf(%q) = %v, want %v", word, got, want)
		}
	}
}

// These stay plain on purpose: each is a state that is fine, or one that only a
// reader who knows the workload can judge. Colouring "exited" would paint every
// one-shot job a failure, and "healthy" would turn a tile of containers into
// a wall of green that says nothing the ok beside it did not.
func TestTheStatesThatAreNotATroubleStayPlain(t *testing.T) {
	for _, word := range []string{
		"Succeeded", "Completed", "Bound", "Normal", "exited", "created", "paused",
		"healthy", "starting", "answering", "started", "unstarted", "learner", "leader", "follower",
		"ContainerCreating", "PodInitializing", "Init:0/1", "Init:2/3", "primary", "replica",
		// hook status: a choice, and hooks that are what rta wrote
		"not installed", "not on this machine", "installed (plugin)", "installed (in your hooks file)",
		// hook status's status line: a choice, and a setting rta did not make
		"set", "not set", "your own",
		// net trace: a hop that did not answer, which is a result
		"silent", "target",
		// agent log: a call that ran is the ordinary row, which the refusals
		// and the reveals stand out from
		"ran", "ran · by grant", "ran · you approved",
	} {
		if got := view.GradeOf(word); got != view.GradePlain {
			t.Errorf("view.GradeOf(%q) = %v, want it left plain", word, got)
		}
	}
}

// What runs is neither well nor ill by that word, and a program is told it is running.
func TestWhatRunsIsUnderWay(t *testing.T) {
	for _, text := range []string{"Running", "running — 4 of 9", "running"} {
		if got := view.GradeOf(text); got != view.GradeRunning {
			t.Errorf("view.GradeOf(%q) = %q, want %q", text, got, view.GradeRunning)
		}
	}
	if got := view.GradeOf("runningmate"); got != view.GradePlain {
		t.Errorf("another word that begins like it is graded %q", got)
	}
}

// The new stems are prefixes of a whole word and of nothing else. "dead" opens
// "deadline", "err" opens "errand", and an identifier that begins with one of
// the trouble words (a pod called crashloop-demo, a queue called dead-letter)
// is a name and not a state.
func TestATroubleWordInsideAnotherWordOrANameIsNotATrouble(t *testing.T) {
	for _, in := range []string{
		"deadline", "deadline exceeded", "deadlock", "dead-letter-queue", "dead.example.com",
		"errand", "erratic", "errors-total",
		"crashloop-demo", "evicted-pods", "unhealthy_hosts", "oomkilled/last-hour",
		"unknown-host", "terminating-controller", "restarting.example.com", "degraded-mode",
		"notready-nodes", "imagepull/policy", "Init:", "Init: a stage called done",
		"refusals", "revealedness", "declined-calls",
	} {
		if got := view.GradeOf(in); got != view.GradePlain {
			t.Errorf("view.GradeOf(%q) = %v, want it left plain", in, got)
		}
	}
}

// The empty string stays neutral: a cell with nothing in it is not a state.
func TestNothingIsNotAState(t *testing.T) {
	for _, s := range []string{"", "   ", "3", "sha256:abc"} {
		if got := view.GradeOf(s); got != view.GradePlain {
			t.Errorf("view.GradeOf(%q) = %v, want neutral", s, got)
		}
	}
}

// A name is not a state. The vocabulary matches by the first letters of a value,
// and a value that names something — a cluster, a host, a bucket — began with
// them often enough that `open-webui-pg-cluster-2 — primary for 15d` was drawn
// green beside the other primaries, and a tile of `down-service` would have been
// counted a failure. A hyphenated, dotted or slashed first token is an
// identifier, and the short stems match whole words only.
func TestANameThatBeginsLikeAStatusWordIsNotOne(t *testing.T) {
	for _, name := range []string{
		"open-webui-pg-cluster-2 — primary for 15d",
		"down-service",
		"up-to-date-app",
		"upstream.example.com",
		"sealed-secrets — controller",
		"okta",
		"upstream",
		"downloads",
		"readme",
		"info-page",
		"done_deal",
		"none/of/it",
		"ok2",
	} {
		if got := view.GradeOf(name); got != view.GradePlain {
			t.Errorf("view.GradeOf(%q) = %v, want neutral", name, got)
		}
	}
}

// The words themselves, however a plugin continues the line after them.
func TestAStatusWordFollowedByItsDetailIsStillAStatus(t *testing.T) {
	for in, want := range map[string]view.Grade{
		"up 3 days":                 view.GradeOK,
		"ok — 3 pods":               view.GradeOK,
		"ok (12 ms)":                view.GradeOK,
		"open: port 443":            view.GradeOK,
		"ready":                     view.GradeOK,
		"down — connection refused": view.GradeFail,
		"none — the cluster has no primary right now": view.GradeInfo,
		"done · Oct 2":         view.GradeInfo,
		"warning: 3 days left": view.GradeWarn,
		"failed: exit 1":       view.GradeFail,
	} {
		if got := view.GradeOf(in); got != want {
			t.Errorf("view.GradeOf(%q) = %v, want %v", in, got, want)
		}
	}
}
