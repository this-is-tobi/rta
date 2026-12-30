package plugin

import (
	"reflect"
	"testing"
)

// A grant is checked against the records a call names, before the call is
// resolved. A one-entry fence that filled in the input a grant names as its
// scope would hand the handler a record the gate never saw, which is why a
// profile never fills one (ProfileFillable) and why the fence's default does
// not either: the call has to name the value, and the gate sees it.
func TestAFenceDoesNotFillTheInputAGrantNamesAsItsScope(t *testing.T) {
	c := Capability{
		ID: "demo.pods", Scope: "namespace",
		Inputs: []Field{
			{Name: "namespace", Type: String, Config: "namespace"},
			{Name: "cluster", Type: String, Config: "cluster"},
		},
	}
	fence := Fence{"namespace": {"staging"}, "cluster": {"shop"}}

	got := Resolve(c, Inputs{Fence: fence})
	if got["namespace"] != nil {
		t.Errorf("the scope input was filled with %v by a fence the grant gate never saw", got["namespace"])
	}
	if got["cluster"] != "shop" {
		t.Errorf("cluster = %v, want the one value its fence allows", got["cluster"])
	}
	if CheckFence(c, Inputs{Fence: fence}) == nil {
		t.Error("a call that named no value for a fenced scope was not refused")
	}
	if err := CheckFence(c, Inputs{Fence: fence, Caller: map[string]any{"namespace": "staging"}}); err != nil {
		t.Errorf("naming the allowed value was refused: %v", err)
	}
}

// Where no grant stands between the call and the handler, there is no gate for a
// filled scope to go past: a read a person makes and names no scope for reads what
// the connection reaches, which is what the list says. One value is the input's and
// a list is all of them, as for an input that is no scope (fenceDefault).
func TestAReadWithNoGateInFrontReachesTheWholeFence(t *testing.T) {
	pods := Capability{ID: "demo.pods", Safety: Read, Scope: "namespace",
		Inputs: []Field{{Name: "namespace", Type: StringSlice, Config: "namespace"}}}
	pod := Capability{ID: "demo.pod", Safety: Read, Scope: "namespace",
		Inputs: []Field{{Name: "namespace", Type: String, Config: "namespace"}}}
	one, two := Fence{"namespace": {"apps"}}, Fence{"namespace": {"apps", "jobs"}}
	for _, tc := range []struct {
		name  string
		c     Capability
		fence Fence
		want  any
	}{
		{"every value of a list", pods, two, []string{"apps", "jobs"}},
		{"a list of one", pods, one, []string{"apps"}},
		{"the one value", pod, one, "apps"},
	} {
		in := Inputs{Fence: tc.fence, ProfileName: "staging", WholeScope: true}
		if got := Resolve(tc.c, in)["namespace"]; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: namespace = %#v, want %#v", tc.name, got, tc.want)
		}
		if breach := CheckFence(tc.c, in); breach != nil {
			t.Errorf("%s: refused: %+v", tc.name, breach)
		}
		if got := Sources(tc.c, in)["namespace"]; got != (Source{Layer: LayerProfile, Name: "staging"}) {
			t.Errorf("%s: its source reads %+v, want the profile, whose list it is", tc.name, got)
		}
		in.WholeScope = false
		if breach := CheckFence(tc.c, in); breach == nil || !breach.Blank {
			t.Errorf("%s: a call a grant is checked for was filled in: %+v", tc.name, breach)
		}
	}
}

// What the whole scope does not answer: which of several one value is, a value
// somebody did send, a write, which names what it changes, and a file.
func TestTheWholeFenceAnswersNothingButABlankRead(t *testing.T) {
	list := []Field{{Name: "namespace", Type: StringSlice, Config: "namespace"}}
	fence := Fence{"namespace": {"apps", "jobs"}}
	for _, tc := range []struct {
		name   string
		c      Capability
		caller map[string]any
	}{
		{"one of several", Capability{Safety: Read, Scope: "namespace",
			Inputs: []Field{{Name: "namespace", Type: String, Config: "namespace"}}}, nil},
		{"a value outside it", Capability{Safety: Read, Scope: "namespace", Inputs: list},
			map[string]any{"namespace": []string{"apps", "prod"}}},
		{"an empty list that was sent", Capability{Safety: Read, Scope: "namespace", Inputs: list},
			map[string]any{"namespace": []string{}}},
		{"a write", Capability{Safety: Write, Scope: "namespace", Inputs: list}, nil},
		{"a destructive call", Capability{Safety: Destructive, Scope: "namespace", Inputs: list}, nil},
	} {
		tc.c.ID = "demo.call"
		in := Inputs{Fence: fence, Caller: tc.caller, WholeScope: true}
		if CheckFence(tc.c, in) == nil {
			t.Errorf("%s: went through with %#v", tc.name, Resolve(tc.c, in)["namespace"])
		}
	}
}

// A fence says which values an input may have and not which file a call reads, scope or
// not: ProfileFillable keeps a profile from naming one, and so does this.
func TestTheWholeFenceNamesNoFile(t *testing.T) {
	file := Field{Name: "file", Type: Path, Config: "file"}
	for name, c := range map[string]Capability{
		"the scope":      {ID: "demo.file", Safety: Read, Scope: "file", Inputs: []Field{file}},
		"not the scope":  {ID: "demo.file", Safety: Read, Inputs: []Field{file}},
		"beside a scope": {ID: "demo.file", Safety: Read, Scope: "name", Inputs: []Field{file, {Name: "name", Type: String}}},
	} {
		if got := Resolve(c, Inputs{Fence: Fence{"file": {"/etc/hosts"}}, WholeScope: true})["file"]; got != nil {
			t.Errorf("%s: a fence named the file %v", name, got)
		}
	}
}
