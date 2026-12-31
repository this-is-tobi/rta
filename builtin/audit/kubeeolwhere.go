package audit

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Where an image runs, and what each workload runs.
//
// **"3 pods in 2 namespaces" is a finding nobody can act on.** The next thing done
// about an image out of support is to go to whoever runs it, or to the chart that
// installs it, and for that the row had to be taken back to kubectl, an image at a
// time. The list of pods the versions are read from says it all already, so the
// namespaces and the workloads are named, and no other call is made for them.
//
// An image's row says where it runs, and the page's own table is the same read the
// other way: a namespace at a time, with a line for each image of each workload, its
// containers and the reference as it is written there. That one is cut up and handed
// out to the teams of a cluster.

// usedIn is one workload that runs an image: where somebody goes to move it to
// another release.
type usedIn struct {
	namespace, workload string
	// ref is the image as this workload writes it, registry and mirror included, which
	// is what is searched for in a chart's values.
	ref        string
	containers []string
	pods       int
}

func comparePlaces(a, b *usedIn) int {
	return cmp.Or(cmp.Compare(a.namespace, b.namespace), cmp.Compare(a.workload, b.workload), cmp.Compare(a.ref, b.ref))
}

// at is the place of u that is this workload writing the image as ref, added if it
// is the first pod of it.
func (u *imageUse) at(namespace, workload, ref string) *usedIn {
	for _, p := range u.places {
		if p.namespace == namespace && p.workload == workload && p.ref == ref {
			return p
		}
	}
	p := &usedIn{namespace: namespace, workload: workload, ref: ref}
	u.places = append(u.places, p)
	return p
}

// podMeta is what a pod says of itself and of what made it.
type podMeta struct {
	meta
	Created string `json:"creationTimestamp"`
	Labels  struct {
		TemplateHash string `json:"pod-template-hash"`
	} `json:"labels"`
	Owners []podOwner `json:"ownerReferences"`
}

type podOwner struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Controller bool   `json:"controller"`
}

var (
	ownerKind = lazily(`^[A-Za-z][A-Za-z0-9]*$`)
	ownerName = lazily(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
)

// named says whether an object of the cluster can go by o.
//
// Whoever creates a pod writes its owner, and the API server asks only that it is not
// empty. One that could be the name of no object is a sentence for whoever reads the
// report, and is not repeated.
func (o podOwner) named() bool {
	return len(o.Kind) <= 63 && ownerKind().MatchString(o.Kind) && len(o.Name) <= 253 && ownerName().MatchString(o.Name)
}

// workload is what runs the pod, as kubectl takes it: Deployment/api. It is what is
// changed to move an image to another release, and the pod is not: its name is
// another after each rollout, and a hundred replicas are one thing to change.
//
// **Read off the pod, whose owner is one step short of it for two kinds.** A
// Deployment's pods are owned by a ReplicaSet, and a CronJob's by a Job, each named
// for what made it: the hash the pods are labelled with, and the minute the run was
// due. Asking the cluster would be two lists more on every run, one of them the
// longest there is where a CronJob runs each minute, and a right to read them that a
// credential made for this audit may not have.
//
// A pod of a node's own files says the node owns it, which nobody edits to change an
// image, and goes by its own name as a pod nothing owns does.
func (m podMeta) workload() string {
	for _, o := range m.Owners {
		if !o.Controller || o.Kind == "Node" || !o.named() {
			continue
		}
		switch o.Kind {
		case "ReplicaSet":
			// With no label nothing is cut: no name of an object ends in a dash.
			if name, ok := strings.CutSuffix(o.Name, "-"+m.Labels.TemplateHash); ok {
				return "Deployment/" + name
			}
		case "Job":
			if name, ok := cronJobOf(o.Name, m.Created); ok {
				return "CronJob/" + name
			}
		}
		return o.Kind + "/" + o.Name
	}
	return "Pod/" + m.Name
}

// latestRun is how long after a run was due its pods may be made: a controller that was
// down starts the last run it missed under the name it would have had, a month late for
// a CronJob that runs by the month.
const latestRun = 31 * 24 * time.Hour

// cronJobOf is the CronJob a Job is a run of: its controller names each for itself and for
// the minute it was due, counted from 1970.
//
// A Job somebody made by hand may end in a number too, import-20261231, and is told apart
// by the minute: a run is due shortly before its pods are made, and that number is in 2008.
func cronJobOf(job, created string) (string, bool) {
	i := strings.LastIndexByte(job, '-')
	if i < 0 {
		return "", false
	}
	due, err := strconv.ParseInt(job[i+1:], 10, 32)
	if err != nil {
		return "", false
	}
	made, err := time.Parse(time.RFC3339, created)
	if err != nil {
		return "", false
	}
	late := made.Sub(time.Unix(due*60, 0))
	// The minute of grace is for two clocks: the controller's, and the API server's.
	return job[:i], late > -time.Minute && late < latestRun
}

// everyContainer is every container of the pod by its name, with the suffix the pod
// security audit gives one that is not a main container (gradedCtn).
func (p podImageItem) everyContainer() []imageCtn {
	var all []imageCtn
	for _, group := range []struct {
		containers []imageCtn
		suffix     string
	}{{p.Spec.Containers, ""}, {p.Spec.InitContainers, " (init)"}, {p.Spec.EphemeralContainers, " (ephemeral)"}} {
		for _, c := range group.containers {
			all = append(all, imageCtn{Name: plugin.ListedName(c.Name) + group.suffix, Image: c.Image})
		}
	}
	return all
}

// workloadsNamed is how many workloads a row names. Past it the row says how many there
// are: a proxy in every pod of a cluster is one image and two hundred workloads.
const workloadsNamed = 6

// where says where the image runs, in a row: each namespace by name however many, since
// whose image it is is the first thing asked about one out of support, and in it its
// workloads while they are few. A list cuts the end of it, so the namespace comes first.
//
// A run narrowed to a namespace does not repeat it: there is one, and the caller named it.
func (u *imageUse) where(clusterWide bool) string {
	var namespaces, all []string
	in := map[string][]string{}
	for _, p := range u.places {
		if _, ok := in[p.namespace]; !ok {
			namespaces = append(namespaces, p.namespace)
		}
		if w := plugin.ListedName(p.workload); !slices.Contains(in[p.namespace], w) {
			in[p.namespace] = append(in[p.namespace], w)
			all = append(all, w)
		}
	}
	said := func(workloads []string) string {
		if len(all) > workloadsNamed {
			return findings.Plural(len(workloads), "workload")
		}
		return strings.Join(workloads, ", ")
	}
	if !clusterWide {
		return said(all)
	}
	for i, ns := range namespaces {
		namespaces[i] = plugin.ListedName(ns) + " (" + said(in[ns]) + ")"
	}
	return strings.Join(namespaces, ", ")
}

// byStatus orders the verdicts on two images by what there is to do about them.
func byStatus(a, b string) int {
	order := []string{findings.Fail, findings.Warn, findings.OK, findings.Unchecked, findings.Info}
	return cmp.Compare(slices.Index(order, a), slices.Index(order, b))
}

// workloadTable is the page's table of what each workload runs, a namespace at a time and
// what is out of support first in each workload, or nothing where no pod runs.
//
// The images that were not graded are in it as well. They have a table of their own that
// says why, and this one is read for what a namespace runs, where a list without them
// would say that it runs less.
func workloadTable(images []*imageUse) []view.Section {
	type line struct {
		*usedIn
		status string
	}
	var lines []line
	for _, u := range images {
		for _, p := range u.places {
			lines = append(lines, line{p, u.status})
		}
	}
	if len(lines) == 0 {
		return nil
	}
	inorder.By(lines, func(a, b line) int {
		return cmp.Or(cmp.Compare(a.namespace, b.namespace), cmp.Compare(a.workload, b.workload),
			byStatus(a.status, b.status), cmp.Compare(a.ref, b.ref))
	})
	t := view.Table{Columns: []view.Column{
		{Name: "Namespace", Kind: view.KindName},
		{Name: "Workload", Kind: view.KindName, Role: view.RoleTitle},
		{Name: "Image"},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Container", Priority: 1},
		{Name: "Pods", Kind: view.KindNumber, Priority: 2},
	}}
	for _, l := range lines {
		status := view.Plain(l.status)
		if l.status == findings.Unchecked {
			status = view.Status(l.status, view.GradeInfo)
		}
		t.Add(view.Name(l.namespace), view.Name(l.workload), view.Plain(plugin.ListedName(l.ref)), status,
			view.Plain(strings.Join(l.containers, ", ")), view.Count(l.pods))
	}
	t.Total = len(t.Rows)
	return []view.Section{{ID: "workloads", Title: "workloads", View: t}}
}
