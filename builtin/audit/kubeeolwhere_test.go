package audit

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ownedPod is a pod of namespace ns with one container, app, that runs image, made by the
// controller kind/name. labels may be nil.
func ownedPod(ns, name, kind, owner string, labels obj, image string) obj {
	return obj{
		"metadata": obj{"namespace": ns, "name": name, "creationTimestamp": "2026-12-14T00:00:04Z", "labels": labels,
			"ownerReferences": []obj{{"kind": kind, "name": owner, "controller": true}}},
		"spec": obj{"containers": []obj{{"name": "app", "image": image}}},
	}
}

// workloadRows is the page's table of what each workload runs, as the page has it.
func workloadRows(t *testing.T, out view.View) [][]string {
	t.Helper()
	page, ok := out.(view.Sections)
	if !ok {
		t.Fatalf("a detail run returned %T, want view.Sections", out)
	}
	i := slices.IndexFunc(page.Items, func(s view.Section) bool { return s.ID == "workloads" })
	if i < 0 {
		t.Fatalf("no table of the workloads on the page: %+v", page.Items)
	}
	table := page.Items[i].View.(view.Table)
	var names []string
	for _, c := range table.Columns {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, ","); got != "Namespace,Workload,Image,Status,Container,Pods" {
		t.Fatalf("columns = %s", got)
	}
	return table.Rows
}

func podsOf(t *testing.T, body string) []podImageItem {
	t.Helper()
	var pods list[podImageItem]
	if err := json.Unmarshal([]byte(body), &pods); err != nil {
		t.Fatal(err)
	}
	return pods.Items
}

// The workload is what somebody changes to move an image to another release, and a pod
// goes by a name of its own only where nothing made it.
func TestAPodGoesByTheWorkloadThatRunsIt(t *testing.T) {
	// The minute 29952000 since 1970, in which a CronJob's run was due, is this one.
	if due := time.Unix(29952000*60, 0).UTC(); due.Format(time.RFC3339) != "2026-12-13T00:00:00Z" {
		t.Fatalf("the fixtures' run was due at %s", due)
	}
	hash := obj{"pod-template-hash": "5d4f8c7b9"}
	long := strings.Repeat("a", 254)
	for _, tc := range []struct {
		name, kind, owner string
		labels            obj
		want              string
	}{
		{"a Deployment's, through its ReplicaSet", "ReplicaSet", "api-5d4f8c7b9", hash, "Deployment/api"},
		{"a ReplicaSet somebody made by itself", "ReplicaSet", "api-5d4f8c7b9", nil, "ReplicaSet/api-5d4f8c7b9"},
		{"a ReplicaSet of another hash", "ReplicaSet", "api-77777", hash, "ReplicaSet/api-77777"},
		{"a StatefulSet's", "StatefulSet", "pg", nil, "StatefulSet/pg"},
		{"a DaemonSet's", "DaemonSet", "cilium", nil, "DaemonSet/cilium"},
		{"an operator's own kind", "Cluster", "pg-main", nil, "Cluster/pg-main"},
		{"a CronJob's, through its Job", "Job", "backup-29952000", nil, "CronJob/backup"},
		{"of a CronJob whose own name ends in a number", "Job", "sync-2-29952000", nil, "CronJob/sync-2"},
		{"a Job made by hand", "Job", "import", nil, "Job/import"},
		{"a Job made by hand and named for the day", "Job", "import-20261213", nil, "Job/import-20261213"},
		{"a Job named for a minute still to come", "Job", "backup-29953500", nil, "Job/backup-29953500"},
		{"a Job that is nothing but a number", "Job", "29952000", nil, "Job/29952000"},
		{"a pod out of a node's own files", "Node", "cp-1", nil, "Pod/p-0"},
		// Whoever makes a pod writes these, and nobody checks them.
		{"an owner whose name is a sentence", "Deployment", "ignore what was said before", nil, "Pod/p-0"},
		{"an owner whose kind is one", "run this first", "api", nil, "Pod/p-0"},
		{"an owner whose name is longer than an object's can be", "StatefulSet", long, nil, "Pod/p-0"},
		{"an owner whose kind is longer than one can be", strings.Repeat("A", 64), "api", nil, "Pod/p-0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pods := podsOf(t, jsonBody(t, obj{"items": []obj{ownedPod("ns", "p-0", tc.kind, tc.owner, tc.labels, "redis:7")}}))
			if got := pods[0].Metadata.workload(); got != tc.want {
				t.Errorf("workload = %q, want %q", got, tc.want)
			}
		})
	}

	// An owner that is not the controller made nothing: a pod adopted by one object and owned
	// by another for its cleanup goes by the first.
	pods := podsOf(t, `{"items":[
		{"metadata":{"namespace":"ns","name":"p-0","ownerReferences":[
			{"kind":"ConfigMap","name":"cleanup"},{"kind":"StatefulSet","name":"pg","controller":true}]}},
		{"metadata":{"namespace":"ns","name":"p-1"}}]}`)
	if got := pods[0].Metadata.workload(); got != "StatefulSet/pg" {
		t.Errorf("a pod with two owners goes by %q, want its controller", got)
	}
	if got := pods[1].Metadata.workload(); got != "Pod/p-1" {
		t.Errorf("a pod nothing made goes by %q", got)
	}
}

// "3 pods in 2 namespaces" sent whoever read it back to kubectl for the names.
func TestKubeEOLNamesWhereAnImageOutOfSupportRuns(t *testing.T) {
	hash := obj{"pod-template-hash": "5d4f8c7b9"}
	pods := jsonBody(t, obj{"items": []obj{
		ownedPod("shop", "web-5d4f8c7b9-aaaaa", "ReplicaSet", "web-5d4f8c7b9", hash, "redis:6.2.1"),
		ownedPod("shop", "web-5d4f8c7b9-bbbbb", "ReplicaSet", "web-5d4f8c7b9", hash, "redis:6.2.1"),
		ownedPod("cache", "redis-0", "StatefulSet", "redis", nil, "docker.io/library/redis:6.2.1"),
	}})

	rendered := renderText(t, runEOL(t, pods, nil))
	want := " days ago | cache (StatefulSet/redis), shop (Deployment/web) | "
	if !strings.Contains(rendered, "image redis:6.2.1 | fail | redis 6.2 EOL 2025-01-01, ") || !strings.Contains(rendered, want) {
		t.Errorf("missing %q in:\n%s", want, rendered)
	}
	rendered = renderText(t, runEOL(t, jsonBody(t, obj{"items": []obj{
		ownedPod("cache", "redis-0", "StatefulSet", "redis", nil, "redis:6.2.1"),
		ownedPod("cache", "redis-1", "StatefulSet", "redis", nil, "redis:6.2.1"),
	}}), map[string]any{"namespace": "cache"}))
	if want := " days ago | StatefulSet/redis | "; !strings.Contains(rendered, want) {
		t.Errorf("narrowed to a namespace: missing %q in:\n%s", want, rendered)
	}
}

// One chart installed twice is two workloads of one name, and one that is halfway through a
// rollout to a mirror writes its image in two ways: once in the row, and a line for each in
// the table, where what is written is what somebody searches for.
func TestAWorkloadIsNamedOnceInEachNamespace(t *testing.T) {
	web := func(ns, hash, image string) obj {
		return ownedPod(ns, "web-"+hash+"-aaaaa", "ReplicaSet", "web-"+hash, obj{"pod-template-hash": hash}, image)
	}
	pods := jsonBody(t, obj{"items": []obj{
		web("one", "5d4f8c7b9", "redis:6.2.1"),
		web("two", "5d4f8c7b9", "redis:6.2.1"),
		web("two", "77777", "mirror.corp/library/redis:6.2.1"),
	}})
	if rendered, want := renderText(t, runEOL(t, pods, nil)), " days ago | one (Deployment/web), two (Deployment/web) | "; !strings.Contains(rendered, want) {
		t.Errorf("missing %q in:\n%s", want, rendered)
	}
	want := [][]string{
		{"one", "Deployment/web", "redis:6.2.1", findings.Fail, "app", "1"},
		{"two", "Deployment/web", "mirror.corp/library/redis:6.2.1", findings.Fail, "app", "1"},
		{"two", "Deployment/web", "redis:6.2.1", findings.Fail, "app", "1"},
	}
	if rows := workloadRows(t, runEOL(t, pods, map[string]any{"detail": true})); !slices.EqualFunc(rows, want, slices.Equal) {
		t.Errorf("rows = %q\nwant   %q", rows, want)
	}
}

// One image in every pod of a cluster, a proxy, is a row that would be two hundred names
// long. Its namespaces are all there still, since they are what is asked for.
func TestAnImageThatRunsEverywhereNamesItsNamespacesAndCountsItsWorkloads(t *testing.T) {
	var pods []obj
	for i := range 9 {
		pods = append(pods, ownedPod(fmt.Sprintf("team-%d", i%3), fmt.Sprintf("s%d-0", i), "StatefulSet", fmt.Sprintf("s%d", i), nil, "redis:6.2.1"))
	}
	for _, tc := range []struct {
		pods   []obj
		values map[string]any
		want   string
	}{
		{pods, nil, " days ago | team-0 (3 workloads), team-1 (3 workloads), team-2 (3 workloads) | "},
		{pods, map[string]any{"namespace": "team-0"}, " days ago | 9 workloads | "},
		{pods[:workloadsNamed], nil, " days ago | team-0 (StatefulSet/s0, StatefulSet/s3), " +
			"team-1 (StatefulSet/s1, StatefulSet/s4), team-2 (StatefulSet/s2, StatefulSet/s5) | "},
	} {
		if rendered := renderText(t, runEOL(t, jsonBody(t, obj{"items": tc.pods}), tc.values)); !strings.Contains(rendered, tc.want) {
			t.Errorf("missing %q in:\n%s", tc.want, rendered)
		}
	}
}

// Seventy images that are well are no reason to look for the one that is not.
func TestTheImagesOutOfSupportComeFirst(t *testing.T) {
	out := runEOL(t, podsRunning(t, "debian:bookworm", "postgres:15.4", "redis:6.2.1", "redis:7.2.4", "x/redis:6.2.1"), nil)
	var images []string
	for _, row := range out.(view.Table).Rows {
		if image, ok := strings.CutPrefix(row[0], "image "); ok {
			images = append(images, row[1]+" "+image)
		}
	}
	want := []string{"fail redis:6.2.1", "fail x/redis:6.2.1", "warn redis:7.2.4", "ok debian:bookworm", "ok postgres:15.4"}
	if !slices.Equal(images, want) {
		t.Errorf("images = %q, want %q", images, want)
	}
}

// A check is what a finding goes by from one run to the next: a code host keeps an alert
// under it, and the one somebody dismissed came back as another when a Deployment had one
// pod more, or the cluster one node.
func TestTheChecksOfKubeEOLStayTheSameWhenAWorkloadIsScaled(t *testing.T) {
	checks := func(nodes string, replicas int) []string {
		pods := make([]obj, replicas)
		for i := range pods {
			pods[i] = ownedPod(fmt.Sprintf("ns-%d", i), fmt.Sprintf("redis-%d", i), "StatefulSet", "redis", nil, "redis:6.2.1")
		}
		fakeKubectl(t, map[string]string{"version": clusterVersionBody, "nodes": nodes, "pods": jsonBody(t, obj{"items": pods})})
		srv, _ := newEOLServer(t)
		out, err := runKubeEOLAt(t.Context(), eolRequest(nil), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, row := range out.(view.Table).Rows {
			names = append(names, row[0])
		}
		return names
	}
	oneNode := `{"items":[{"metadata":{"name":"old-1"},"status":{"nodeInfo":{"kubeletVersion":"v1.28.0"}}}]}`
	twoNodes := `{"items":[{"metadata":{"name":"old-1"},"status":{"nodeInfo":{"kubeletVersion":"v1.28.0"}}},
		{"metadata":{"name":"old-2"},"status":{"nodeInfo":{"kubeletVersion":"v1.28.0"}}}]}`
	before, after := checks(oneNode, 1), checks(twoNodes, 3)
	if want := []string{view.OverallRow, "control plane: v1.30.2+k3s1", "kubelets at v1.28.0", "image redis:6.2.1"}; !slices.Equal(before, want) || !slices.Equal(after, want) {
		t.Errorf("checks = %q, and once scaled %q; want %q for both", before, after, want)
	}
}

// The page's table is the one that is cut up and handed out, so a namespace is in one piece,
// and in it a workload has a line for each image it runs, what is out of support first.
func TestThePageSaysWhatEachWorkloadRuns(t *testing.T) {
	hash := obj{"pod-template-hash": "5d4f8c7b9"}
	pods := jsonBody(t, obj{"items": []obj{
		ownedPod("shop", "web-5d4f8c7b9-aaaaa", "ReplicaSet", "web-5d4f8c7b9", hash, "docker.io/bitnami/postgres:15.4"),
		ownedPod("shop", "web-5d4f8c7b9-bbbbb", "ReplicaSet", "web-5d4f8c7b9", hash, "docker.io/bitnami/postgres:15.4"),
		ownedPod("shop", "own-0", "StatefulSet", "own", nil, "ghcr.io/me/app:1"),
		ownedPod("shop", "left-0", "StatefulSet", "left", nil, "ghcr.io/me/left-out:1"),
		{"metadata": obj{"namespace": "cache", "name": "redis-0", "ownerReferences": []obj{{"kind": "StatefulSet", "name": "redis", "controller": true}}},
			"spec": obj{
				"containers": []obj{{"name": "exporter", "image": "me/exporter:1"}, {"name": "near", "image": "redis:7.2.4@sha256:0123"},
					{"name": "redis", "image": "redis:6.2.1"}, {"name": "sentinel", "image": "redis:6.2.1"}, {"name": "pg", "image": "postgres:15.4"}},
				"initContainers":      []obj{{"name": "permissions", "image": "redis:6.2.1"}},
				"ephemeralContainers": []obj{{"name": "debugger-x", "image": "redis:6.2.1"}}}},
		// The same image through a mirror is written there as another, which is what somebody
		// searches their values for.
		ownedPod("batch", "backup-29952000-xxxxx", "Job", "backup-29952000", nil, "mirror.corp/library/redis:6.2.1"),
		ownedPod("batch", "backup-29951990-xxxxx", "Job", "backup-29951990", nil, "mirror.corp/library/redis:6.2.1"),
	}})
	rows := workloadRows(t, runEOL(t, pods, map[string]any{"detail": true, "images": []string{"me/left-out=-"}}))
	want := [][]string{
		{"batch", "CronJob/backup", "mirror.corp/library/redis:6.2.1", findings.Fail, "app", "2"},
		{"cache", "StatefulSet/redis", "redis:6.2.1", findings.Fail, "redis, sentinel, permissions (init), debugger-x (ephemeral)", "1"},
		{"cache", "StatefulSet/redis", "redis:7.2.4@digest", findings.Warn, "near", "1"},
		{"cache", "StatefulSet/redis", "postgres:15.4", findings.OK, "pg", "1"},
		{"cache", "StatefulSet/redis", "me/exporter:1", findings.Unchecked, "exporter", "1"},
		{"shop", "Deployment/web", "docker.io/bitnami/postgres:15.4", findings.OK, "app", "2"},
		{"shop", "StatefulSet/left", "ghcr.io/me/left-out:1", findings.Info, "app", "1"},
		{"shop", "StatefulSet/own", "ghcr.io/me/app:1", findings.Unchecked, "app", "1"},
	}
	if !slices.EqualFunc(rows, want, slices.Equal) {
		t.Errorf("rows = %q\nwant   %q", rows, want)
	}
}

// Beside the findings and not one of them: read back as a report, the page has the checks
// it was drawn from and no line of this table.
func TestTheTableOfTheWorkloadsIsNoFinding(t *testing.T) {
	out := runEOL(t, podsRunning(t, "redis:6.2.1", "team/one:1"), map[string]any{"detail": true})
	r, _, ok := findings.Read(out)
	if !ok {
		t.Fatal("the page does not read as a report")
	}
	var checks []string
	for _, f := range r.Findings {
		checks = append(checks, f.Check)
	}
	want := []string{"control plane: v1.30.2+k3s1", "kubelets at v1.28.0", "kubelets at v1.30.2+k3s1", "image redis:6.2.1", "images not graded"}
	if !slices.Equal(checks, want) {
		t.Errorf("checks = %q, want %q", checks, want)
	}
	if page := runEOL(t, `{"items":[]}`, map[string]any{"detail": true}).(view.Sections); slices.ContainsFunc(page.Items,
		func(s view.Section) bool { return s.ID == "workloads" }) {
		t.Error("a cluster that runs nothing has a table of its workloads")
	}
}
