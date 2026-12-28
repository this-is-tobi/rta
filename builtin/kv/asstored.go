package kv

import (
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// notPrinted is what the reader of req's answer is not given of value as it is stored, and
// "" where they are given all of it.
//
// Every surface cleans what it shows, and rightly: a value is whatever somebody stored, and
// a terminal would act on it. What that costs is the value: a key file written on Windows
// came out of `kv get` without its carriage returns, and random bytes as so many U+FFFD, on
// exit 0. JSON holds any character, so there only bytes that are not text are lost.
func notPrinted(req plugin.Request, value string) string {
	clean := textclean.Terminal
	if req.Surface() == plugin.SurfaceMCP {
		clean = textclean.Model
	}
	_, exact := req.ReadByProgram()
	switch {
	case !utf8.ValidString(value):
		return "bytes that are not text"
	case exact || clean(value) == value:
		return ""
	}
	if rest := strings.ReplaceAll(value, "\r", ""); clean(rest) == rest {
		return "carriage returns"
	}
	return "characters that are never printed"
}

// inexact says under code that key holds what, which printing loses, and names the call
// that loses nothing. For an agent that call is a person's: out is not an input it has.
func inexact(sf plugin.Surface, code, key, what string) *view.Error {
	if sf == plugin.SurfaceMCP {
		sf = plugin.SurfaceCLI
	}
	return view.Errorf(code, "%s holds %s, and what is printed is not the value as it is stored", textclean.Record(key), what).
		WithHint("`" + sf.Call("kv.get", keyArg(key), plugin.Arg{Name: "out", Value: plugin.Placeholder("path")}) + "` writes it exactly")
}
