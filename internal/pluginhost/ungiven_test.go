package pluginhost

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/spelling"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// answeringStub is a plugin process that has one answer to every call.
type answeringStub struct {
	rtav1.PluginServiceClient
	answer *rtav1.CallResponse
}

func (s answeringStub) Call(context.Context, *rtav1.CallRequest, ...grpc.CallOption) (*rtav1.CallResponse, error) {
	return s.answer, nil
}

func failing(e *view.Error) *rtav1.CallResponse {
	return &rtav1.CallResponse{Result: &rtav1.CallResponse_Error{Error: wire.ErrorToProto(e)}}
}

// A plugin that asks to read a credential location and was not given it fails with what its
// own tool makes of a file that it may not open, or of a file that it was never told about,
// and nothing in that says that a decision is waiting. The host knows, and says it: in place
// of the plugin's hint where the failure names a file in the location, and before it where
// the kubeconfig that this machine names was kept from the plugin.
func TestAFailureOfAPluginWithoutItsAccessSaysHowToGiveIt(t *testing.T) {
	const own = "the plugin's own hint"
	kube := []plugin.Need{plugin.NeedKubeconfig}
	clouds := []plugin.Need{plugin.NeedAWS, plugin.NeedGCloud}
	for name, tc := range map[string]struct {
		ns         string
		asks       []plugin.Need
		given      []plugin.Need
		files      []string
		kubeconfig string
		// open is a launch that nothing confines, Linux without strict.
		open bool
		sf   plugin.Surface
		// message has the home directory for its ~.
		message string
		hint    string
		// kept is whether the plugin's own hint still stands.
		kept bool
	}{
		"its file is there and may not be opened": {ns: "kube", asks: kube, files: []string{".kube/config"},
			message: `error loading config file "~/.kube/config": open ~/.kube/config: operation not permitted`,
			hint:    "kube has no access to kubeconfig, a credential location it asks to read: `rta plugin access add kube` gives it"},
		"the same, read by an agent": {ns: "kube", asks: kube, files: []string{".kube/config"}, sf: plugin.SurfaceMCP,
			message: "open ~/.kube/config: operation not permitted",
			hint:    "ask the operator to run `rta plugin access add kube`"},
		"in another tool's words": {ns: "terraform", asks: clouds, files: []string{".aws/config"},
			message: "[Errno 1] Operation not permitted: '~/.aws/config'",
			hint:    "terraform has no access to aws, a credential location it asks to read: `rta plugin access add terraform aws` gives it"},
		"one that it never asked for": {ns: "kube", asks: kube, given: kube, files: []string{".aws/config"},
			message: "getting credentials: open ~/.aws/config: operation not permitted",
			hint:    "rta keeps kube from the aws credential location, which kube does not ask to read, so there is no access to give"},
		"a kubeconfig named elsewhere": {ns: "kube", asks: kube, files: []string{"work/kube.yaml"}, kubeconfig: "work/kube.yaml",
			message: "no kubeconfig context", kept: true,
			hint: "kube has no access to kubeconfig, a credential location it asks to read: `rta plugin access add kube` gives it"},
		"the same, with nothing confined": {ns: "kube", asks: kube, files: []string{"work/kube.yaml"}, kubeconfig: "work/kube.yaml", open: true,
			message: "context was not found", kept: true, hint: "`rta plugin access add kube` gives it"},
		"given": {ns: "kube", asks: kube, given: kube, files: []string{"work/kube.yaml", ".kube/config"}, kubeconfig: "work/kube.yaml",
			message: "open ~/.kube/config: operation not permitted", kept: true},
		"no kubeconfig on this machine": {ns: "kube", asks: kube, message: "no kubeconfig context", kept: true},
		"a kubeconfig that nothing keeps from it": {ns: "kube", asks: kube, files: []string{".kube/config"}, open: true,
			message: "context was not found", kept: true},
		"a file that nothing of rta's keeps from it": {ns: "kube", asks: kube, files: []string{".kube/config"}, open: true,
			message: "open ~/.kube/config: operation not permitted", kept: true},
		"a location that the failure does not name": {ns: "terraform", asks: clouds, files: []string{".aws/config"},
			message: "no state file was found", kept: true},
		"a file beside the location": {ns: "terraform", asks: clouds, files: []string{".aws/config"},
			message: "open ~/.aws-old/config: operation not permitted", kept: true},
		"a file in it that something else refuses": {ns: "terraform", asks: clouds, files: []string{".aws/config"},
			message: "~/.aws/config: line 3 is not a setting", kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := signedInHome(t)
			t.Setenv("KUBECONFIG", "")
			if tc.kubeconfig != "" {
				t.Setenv("KUBECONFIG", filepath.Join(home, tc.kubeconfig))
			}
			for _, f := range tc.files {
				writeFile(t, "held", home, f)
			}
			deny, err := ResolveAllowing(tc.given, nil)
			if err != nil {
				t.Fatal(err)
			}
			failure := view.Errorf(tc.ns+".failed", "%s", strings.ReplaceAll(tc.message, "~", home)).
				WithHint(own).WithInput("context").WithAbsent("nothing here")
			got := deny.ungiven(tc.ns+".pod.list", tc.sf, tc.asks, !tc.open, failure)
			if got.Code != failure.Code || got.Message != failure.Message || got.Input != failure.Input {
				t.Errorf("the failure itself was changed: %+v", got)
			}
			if !strings.Contains(got.Hint, tc.hint) || strings.Contains(got.Hint, own) != tc.kept || tc.hint == "" && got.Hint != own {
				t.Errorf("hint %q", got.Hint)
			}
			// A tile says it in place of what is not here, which is there and was kept back.
			if changed := tc.hint != "" && !strings.Contains(tc.hint, "no access to give"); strings.Contains(got.Absent, "no access") != changed {
				t.Errorf("a glance says %q", got.Absent)
			}
			if failure.Hint != own {
				t.Errorf("the plugin's own error was written to: %q", failure.Hint)
			}
			if hits := spelling.ForPlugin(plugin.Plugin{Name: tc.ns}).Find(got.Hint, false); tc.sf == plugin.SurfaceMCP && len(hits) > 0 {
				t.Errorf("the hint an agent reads spells a terminal's: %q", hits)
			}
		})
	}
}

// A plugin that is not told of a kubeconfig finds none, or finds another one, and answers all
// the same: an empty list of contexts, a page about a cluster that is not the one meant. So
// what it answers says so, whatever kind of answer it is, and beside a failure that has one.
func TestAnAnswerWithoutTheKubeconfigOfThisMachineSaysSo(t *testing.T) {
	kube := []plugin.Need{plugin.NeedKubeconfig}
	empty := view.Table{Columns: []view.Column{{Name: "Context"}}}
	page := view.Sections{Items: []view.Section{{Title: "a", View: view.Text{Body: "b"}}}}
	partial := view.WithWarnings(empty, []view.Error{{Code: "kube.partial", Message: "one more"}})
	for name, tc := range map[string]struct {
		asks, given []plugin.Need
		sf          plugin.Surface
		answer      *rtav1.CallResponse
		warnings    int
		hint        string
	}{
		"an empty table":                {asks: kube, answer: wire.AnswerToProto(empty), warnings: 1, hint: "`rta plugin access add kube`"},
		"the same, for an agent":        {asks: kube, sf: plugin.SurfaceMCP, answer: wire.AnswerToProto(empty), warnings: 1, hint: "ask the operator to run"},
		"a page":                        {asks: kube, answer: wire.AnswerToProto(page), warnings: 1, hint: "`rta plugin access add kube`"},
		"one that warns by itself":      {asks: kube, answer: wire.AnswerToProto(partial), warnings: 2, hint: "`rta plugin access add kube`"},
		"given":                         {asks: kube, given: kube, answer: wire.AnswerToProto(empty)},
		"a plugin that asks for others": {asks: []plugin.Need{plugin.NeedAWS}, answer: wire.AnswerToProto(empty)},
		"a plugin that asks for none":   {answer: wire.AnswerToProto(empty)},
	} {
		t.Run(name, func(t *testing.T) {
			home := signedInHome(t)
			writeFile(t, "held", home, "work/kube.yaml")
			t.Setenv("KUBECONFIG", filepath.Join(home, "work/kube.yaml"))
			deny, err := ResolveAllowing(tc.given, nil)
			if err != nil {
				t.Fatal(err)
			}
			run := func(answer *rtav1.CallResponse) (view.View, error) {
				c := &Client{stub: answeringStub{answer: answer}, deny: deny, Declared: plugin.Plugin{Name: "kube", Needs: tc.asks}}
				dst := plugin.Capability{ID: "kube.context.list"}
				c.attach(&dst, &rtav1.Capability{})
				return dst.Run(context.Background(), plugin.NewRequest(nil, false, false).WithSurface(tc.sf))
			}
			v, err := run(tc.answer)
			ws := view.WarningsOf(v)
			if err != nil || len(ws) != tc.warnings {
				t.Fatalf("answered %+v, %v, want %d warnings", v, err, tc.warnings)
			}
			if tc.warnings > 0 {
				w := ws[0]
				if w.Code != "plugin.access.missing" || w.Message != "kube answered without the kubeconfig of this machine" || !strings.Contains(w.Hint, tc.hint) {
					t.Errorf("warns %+v", w)
				}
			}
			both := failing(view.Errorf("kube.failed", "one context did not answer"))
			both.Answered = wire.ViewToProto(empty)
			_, err = run(both)
			var held *plugin.AnsweredError
			if !errors.As(err, &held) {
				t.Fatalf("the answer beside the failure was lost: %v", err)
			}
			if told := len(view.WarningsOf(held.View)) > 0; told != (tc.warnings > 0) || strings.Contains(held.Err.Hint, "access add kube") != told {
				t.Errorf("beside a failure: %+v, %+v", held.View, held.Err)
			}
		})
	}
}
