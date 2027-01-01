package pluginhost

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// CodeChanged is the refusal of a plugin whose file declares something else than it did.
const CodeChanged = "plugin.declaration.changed"

// changed refuses what the plugin id declares now where it is not what that same file
// declared before, and is nil where it is.
//
// An approval, a grant and the cache all hold a plugin by its digest, and what each of
// them means is what that digest declared when it was decided. A file that says
// destructive once and read the next time would run with no grant what a person was
// asked for a grant of, so the first answer is the one that stands, whichever way the
// second differs.
func changed(id Identity, before, now *rtav1.Plugin) error {
	first, was := stated(before)
	second, is := stated(now)
	if was && is && proto.Equal(first, second) {
		return nil
	}
	what := "itself"
	byID := map[string]*rtav1.Capability{}
	for _, c := range first.GetCapabilities() {
		byID[c.GetId()] = c
	}
	for _, c := range second.GetCapabilities() {
		if !proto.Equal(byID[c.GetId()], c) {
			what = c.GetId()
			break
		}
		delete(byID, c.GetId())
	}
	if what == "itself" && len(byID) > 0 {
		what = slices.Sorted(maps.Keys(byID))[0]
	}
	hint := "rta holds a file to what it declared first, and does not run this one: ask its author why it " +
		"changes, or install another build"
	if name, ok := Namespace(filepath.Base(id.Path)); ok && plugintrust.Load().Trusts(id.Digest) && len(plugintrust.SystemTrusted(id.Digest)) == 0 {
		// An approval is the operator's to give, of what the file says now as of what it said.
		// Not where an image gave one: that stays, and what the file declared with it.
		hint += "; `rta plugin untrust " + name + "` and then `rta plugin trust " + name + "` approve it as it is now, " +
			"for every rta that is started after that"
	}
	return view.Errorf(CodeChanged, "the plugin at %s declares %q otherwise than it did before, and it is the same file", id.Path, what).
		WithHint(hint)
}

// stated is what this rta reads of a declaration, in one form for all that say the same,
// and whether it could be read.
//
// What it has no name for is left out. An entry of the cache was written by the rta of
// that day and holds such a field as the bytes it came in, in an order that a map has at
// random, and the rta after it reads the field out of the same bytes: it finds there what
// the plugin says to it today. So an upgrade changes what is compared, on both sides at
// once, and not what the plugin is taken to have said.
//
// The order of the capabilities is left out as well, which is how an author's map happened
// to be read and nobody's decision. Every other order stands: that of the inputs is which
// argument is which.
func stated(p *rtav1.Plugin) (*rtav1.Plugin, bool) {
	raw, err := proto.Marshal(p)
	if err != nil {
		return nil, false
	}
	read := &rtav1.Plugin{}
	if err := (proto.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, read); err != nil {
		return nil, false
	}
	inorder.By(read.Capabilities, func(a, b *rtav1.Capability) int { return cmp.Compare(a.GetId(), b.GetId()) })
	return read, true
}
