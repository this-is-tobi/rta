package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fleetNote is a value longer than any terminal, which a pipe with no width
// writes whole.
const fleetNote = "drained for the kernel upgrade on the second rack, back once the firmware is rolled out everywhere"

// fleetRegistry has a listing of hosts, every one of them in a region, and a
// destructive call whose preview is a table.
func fleetRegistry(t *testing.T, ran *int) *registry.Registry {
	t.Helper()
	hosts := func() view.Table {
		tbl := view.Table{Columns: []view.Column{{Name: "Host"}, {Name: "Region"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Note"}}}
		tbl.Add(view.Plain("alpha"), view.Plain("eu-west-1"), view.Plain("ok"), view.Plain(fleetNote))
		tbl.Add(view.Plain("beta"), view.Plain("us-east-2"), view.Plain("warn"), view.Plain("-"))
		return tbl
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "fleet", Summary: "a fleet of hosts", Capabilities: []plugin.Capability{
		{ID: "fleet.host.list", Summary: "list the hosts", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				*ran++
				return hosts(), nil
			}},
		{ID: "fleet.host.drain", Summary: "drain the hosts", Safety: plugin.Destructive,
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				if !req.DryRun {
					*ran++
				}
				return hosts(), nil
			}},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// --columns narrows the answer in every format, in the order it names, and a
// pipe with no width still writes what it keeps whole.
func TestColumnsNarrowsEveryFormatOfAnAnswer(t *testing.T) {
	t.Setenv("COLUMNS", "")
	var ran int
	for _, format := range []string{"pretty", "json", "yaml", "csv", "md"} {
		out, errOut, err := run(t, fleetRegistry(t, &ran), "fleet", "host", "list", "--columns", "status, host", "-o", format)
		if err != nil {
			t.Fatalf("-o %s: %v %s", format, err, errOut)
		}
		for _, gone := range []string{"eu-west-1", "us-east-2", "drained", "Region", "REGION"} {
			if strings.Contains(out, gone) {
				t.Errorf("-o %s holds %q, which --columns left out:\n%s", format, gone, out)
			}
		}
		status, host := strings.Index(strings.ToLower(out), "status"), strings.Index(strings.ToLower(out), "host")
		if status < 0 || host < 0 || status > host || !strings.Contains(out, "alpha") {
			t.Errorf("-o %s is not Status and then Host:\n%s", format, out)
		}
	}
	out, _, _ := run(t, fleetRegistry(t, &ran), "fleet", "host", "list", "--columns", "note,host", "-o", "json")
	var answer struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if len(answer.Records) != 2 || len(answer.Records[0]) != 2 || answer.Records[0]["Note"] != fleetNote || answer.Records[0]["Host"] != "alpha" {
		t.Errorf("the records are %v, want each a Note and a Host", answer.Records)
	}
	piped, _, _ := run(t, fleetRegistry(t, &ran), "fleet", "host", "list", "--columns", "note,host")
	if !strings.HasPrefix(piped, "NOTE") || !strings.Contains(piped, fleetNote) {
		t.Errorf("a pipe with no width did not write the note whole under its heading:\n%s", piped)
	}
}

// A name no table of the answer has is said on stderr, with the columns there
// are, and the call stands as it ran: its answer and its exit are what they
// would have been, since by then it has run.
func TestColumnsSaysWhatItCouldNotFindAndTheCallStands(t *testing.T) {
	t.Setenv("COLUMNS", "")
	var ran int
	out, errOut, err := run(t, fleetRegistry(t, &ran), "fleet", "host", "list", "--columns", "host,owner")
	if err != nil {
		t.Fatalf("a name nobody has failed the call: %v", err)
	}
	if want := `# --columns: no column "owner" (columns: Host, Region, Status, Note)`; !strings.Contains(errOut, want) {
		t.Errorf("stderr is %q, want %q", errOut, want)
	}
	if strings.Contains(out, "--columns") || !strings.HasPrefix(out, "HOST\n") {
		t.Errorf("the answer is not the hosts alone:\n%s", out)
	}
	if ran != 1 {
		t.Errorf("the call ran %d times", ran)
	}
}

// What a destructive call would do is shown whole before anyone is asked:
// --columns narrows the answer, and not the question.
func TestADestructivePreviewIsNotNarrowed(t *testing.T) {
	t.Setenv("COLUMNS", "")
	askedOf(t, "n", nil)
	var ran int
	_, errOut, _ := run(t, fleetRegistry(t, &ran), "fleet", "host", "drain", "--columns", "host")
	for _, heading := range []string{"REGION", "STATUS", "NOTE"} {
		if !strings.Contains(errOut, heading) {
			t.Errorf("the preview has no %s:\n%s", heading, errOut)
		}
	}
	if strings.Contains(errOut, "--columns:") {
		t.Errorf("the preview said something of --columns:\n%s", errOut)
	}
	if ran != 0 {
		t.Errorf("a declined drain ran %d times", ran)
	}
}

// --columns is the host's on every capability command, so no plugin input
// may take its name.
func TestColumnsIsTheHostsOwn(t *testing.T) {
	if !slices.Contains(plugin.ReservedInputs(), "columns") {
		t.Error("columns is not reserved")
	}
}
