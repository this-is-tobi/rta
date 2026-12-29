package plugin

import "testing"

func loginCapability(id string) Capability {
	return Capability{ID: id, Inputs: []Field{
		{Name: "url", Type: String, Default: "https://api.github.com", Config: "url", Local: true, Endpoint: EndpointURL},
		{Name: "token", Type: Secret, Local: true, EnvFallback: true},
	}}
}

// Whatever a person stated of the credential wins over the login of a program, an
// empty value among them: that is how a call is made signed out for once.
func TestALoginIsUnderWhatAPersonStatedAndOverNothingElse(t *testing.T) {
	c := loginCapability("github.overview")
	gh := Login{Program: "gh", Token: "the login"}
	for name, tc := range map[string]struct {
		in   Inputs
		env  *string
		want any
		from Source
	}{
		"alone":           {Inputs{Login: gh}, nil, "the login", Source{Layer: LayerLogin, Name: "gh"}},
		"a value typed":   {Inputs{Login: gh, Caller: map[string]any{"token": "typed"}}, nil, "typed", Source{Layer: LayerCaller}},
		"typed empty":     {Inputs{Login: gh, Caller: map[string]any{"token": ""}}, nil, "", Source{Layer: LayerCaller}},
		"the environment": {Inputs{Login: gh}, new("exported"), "exported", Source{Layer: LayerEnvironment, Name: "RTA_GITHUB_TOKEN"}},
		"exported empty":  {Inputs{Login: gh}, new(""), "", Source{Layer: LayerEnvironment, Name: "RTA_GITHUB_TOKEN"}},
		"a profile that has one": {Inputs{Login: gh, ProfileName: "work", Profile: map[string]any{"token": "its own"}}, nil,
			"its own", Source{Layer: LayerProfile, Name: "work"}},
		"a profile that has none": {Inputs{Login: gh, ProfileName: "work"}, nil, nil, Source{}},
		"another build's run":     {Inputs{Login: gh, HoldAmbient: true}, nil, nil, Source{}},
		"another build's run, aimed": {Inputs{Login: gh, HoldAmbient: true, Caller: map[string]any{"url": "https://api.github.com"}},
			nil, nil, Source{}},
		"another program's": {Inputs{Login: Login{Program: "glab", Token: "the login"}}, nil, nil, Source{}},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.env != nil {
				t.Setenv("RTA_GITHUB_TOKEN", *tc.env)
			}
			if got := Resolve(c, tc.in)["token"]; got != tc.want {
				t.Errorf("token %v, want %v", got, tc.want)
			}
			if got := Sources(c, tc.in)["token"]; got != tc.from {
				t.Errorf("from %+v, want %+v", got, tc.from)
			}
		})
	}
}

// A login that was not asked for is named and fills nothing, which is what a form
// says before the call.
func TestALoginNotAskedForIsNamedAndFillsNothing(t *testing.T) {
	c := loginCapability("github.overview")
	in := Inputs{Login: Login{Program: "gh"}}
	if v, filled := Resolve(c, in)["token"]; filled {
		t.Errorf("filled with %v", v)
	}
	if got := Sources(c, in)["token"]; got != (Source{Layer: LayerLogin, Name: "gh"}) {
		t.Errorf("from %+v", got)
	}
}

// Only the plugin of the table, and only the credential its author offered to the
// environment: a login never becomes a value a handler prints as an ordinary one.
func TestALoginFillsNoOtherInput(t *testing.T) {
	gh := Inputs{Login: Login{Program: "gh", Token: "the login"}}
	if v := Resolve(loginCapability("other.overview"), gh)["token"]; v != nil {
		t.Errorf("another plugin was given %v", v)
	}
	for name, change := range map[string]func(*Field){
		"not a secret":           func(f *Field) { f.Type = String },
		"a caller's to send":     func(f *Field) { f.Local = false },
		"not the environment's":  func(f *Field) { f.EnvFallback = false },
		"an input of other name": func(f *Field) { f.Name = "password" },
	} {
		c := loginCapability("github.overview")
		change(&c.Inputs[1])
		if v := Resolve(c, gh)[c.Inputs[1].Name]; v != nil {
			t.Errorf("%s: given %v", name, v)
		}
	}
}
