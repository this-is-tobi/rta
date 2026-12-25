package profile

import (
	"fmt"
	"slices"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Withheld is why a value a connection states is not shown.
type Withheld int

const (
	// NotWithheld is a value that is shown, less what in it is a credential by its shape.
	NotWithheld Withheld = iota
	// WithheldCredential is the value of a name the plugin declares as a credential.
	WithheldCredential
	// WithheldUnknown is the value of a key the plugin declares nothing under.
	WithheldUnknown
)

// Shown is v as a screen may hold it, where v is what a connection states under key in its
// `set:` or its `only:` and caps is all that its plugin declares.
//
// **The file is meant to hold no credential, and this is for the day it does.** Each of the
// three ways one gets there was printed by some screen that says where a connection goes: a
// password under its own name, one under a name nobody declares (`pasword:`, which is how a
// credential is typed into the wrong block unnoticed), and one inside a value that is no
// credential itself, a URL or a DSN. The second is why an unknown key is withheld rather than
// shown as it is written: nothing says what its value is, and the reader who needs it has the
// file.
//
// A list stays one, so that whoever writes it out says it in the caller's own words.
func Shown(caps []plugin.Capability, key string, v any) (any, Withheld) {
	declared := false
	for _, c := range caps {
		for _, f := range c.Inputs {
			if f.Name != key && (f.Config == "" || f.Config != key) {
				continue
			}
			if HoldsCredential(f) {
				return textclean.Masked, WithheldCredential
			}
			declared = true
		}
	}
	if !declared {
		return textclean.Masked, WithheldUnknown
	}
	return WithoutCredential(v), NotWithheld
}

// ShownTile is t as a screen may hold it, what its `with:` states shown by the rule of a
// connection's (Shown) for the capability it runs, one of declared, and whether that is the
// whole of it: a tile with something withheld is not put back by the line that prints it.
func ShownTile(declared []plugin.Capability, t config.Tile) (shown config.Tile, whole bool) {
	caps := slices.DeleteFunc(slices.Clone(declared), func(c plugin.Capability) bool { return c.ID != t.ID })
	shown, whole = t, true
	if t.With != nil {
		shown.With = make(map[string]any, len(t.With))
	}
	for name, v := range t.With {
		shown.With[name], _ = Shown(caps, name, v)
		whole = whole && fmt.Sprint(shown.With[name]) == fmt.Sprint(v)
	}
	return shown, whole
}

// HoldsCredential reports whether f's value is one a screen and a file must not
// carry. An input of a type this rta does not know may be a new kind of
// credential, and only one that offers a config key says it is not: a credential
// never has one (plugin.Plugin.Validate).
func HoldsCredential(f plugin.Field) bool {
	return f.Type.Sensitive() || (f.Type == "" && f.Config == "")
}

// WithoutCredential is a value of the configuration with what in it is a credential by its
// shape masked, in each element of a list. One that is neither text, nor a number, nor a
// list of them is a block, which no input takes, and is masked whole.
func WithoutCredential(v any) any {
	switch v := v.(type) {
	case nil, bool, int, int64, uint64, float64:
		return v
	case string:
		return textclean.Setting(v)
	}
	list, isList := plugin.FenceList(v)
	if !isList {
		return textclean.Masked
	}
	out := make([]any, len(list))
	for i, e := range list {
		out[i] = WithoutCredential(e)
	}
	return out
}

// ShownRef is where a connection takes a credential from, as its `secrets:` block names it.
//
// One with no source this rta knows is refused wherever it is read, and is masked here,
// since what stands there may be the credential itself, typed where the name of one goes.
func ShownRef(ref config.SecretRef) string {
	written := ref.Scheme + ":" + ref.Ref
	if slices.Contains((config.Connection{Secrets: map[string]string{ref.Input: written}}).BadSecretRefs(), "secrets."+ref.Input) {
		return textclean.Masked
	}
	return written
}
