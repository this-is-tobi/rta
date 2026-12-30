package image

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/oci"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxPlatforms bounds the table of them. The most built image there is has some twenty,
// and an index is a stranger's document.
const maxPlatforms = 100

// maxSaid is how much is shown of a text the image's author wrote: a label holds a whole
// README as easily as a title.
const maxSaid = 300

// maxName is how much is shown of a platform's name, a stranger's text as well.
const maxName = 60

type descriptor struct {
	MediaType   string            `json:"mediaType"`
	Digest      string            `json:"digest"`
	Size        int64             `json:"size"`
	Annotations map[string]string `json:"annotations"`
	Platform    *platform         `json:"platform"`
}

type platform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Variant      string `json:"variant"`
	// OSVersion is the build of Windows an image is for, which is what tells two of
	// one architecture apart.
	OSVersion string `json:"os.version"`
}

func (p platform) String() string {
	out := p.OS + "/" + p.Architecture
	if p.Variant != "" {
		out += "/" + p.Variant
	}
	return out
}

// name is p as it is shown, which is what a stranger's document calls it.
func (p platform) name() string { return format.Clip(p.String(), maxName) }

// quoted is p's name in a sentence of rta's own, where a bare one went on as the sentence,
// over as many lines as it held. One of letters, digits and what joins them stays bare, as
// nearly every one is: with no blank in it there is no sentence to read, and it is there to
// be copied.
func (p platform) quoted() string {
	const plain = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-/"
	name := p.String()
	if len(name) <= maxName && strings.Trim(name, plain) == "" {
		return name
	}
	return textclean.Quoted(name, maxName)
}

// said reports whether p says what an image is for.
func (p platform) said() bool { return p.OS != "" && p.Architecture != "" }

// base is p without its variant.
func (p platform) base() platform { return platform{OS: p.OS, Architecture: p.Architecture} }

// is reports whether p is the platform want names, whatever the case.
func (p platform) is(want string) bool { return strings.EqualFold(p.String(), want) }

// manifest is the two documents a reference may name, an index of manifests or one of
// them, and what tells which.
type manifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	ArtifactType  string            `json:"artifactType"`
	Manifests     []descriptor      `json:"manifests"`
	Config        descriptor        `json:"config"`
	Layers        []descriptor      `json:"layers"`
	Annotations   map[string]string `json:"annotations"`
}

// config is what an image runs as. Its environment is left where it is: a value there is
// as often a credential somebody built in as it is a version.
type config struct {
	Created *time.Time `json:"created"`
	platform
	Config struct {
		User         string              `json:"User"`
		ExposedPorts map[string]struct{} `json:"ExposedPorts"`
		Entrypoint   []string            `json:"Entrypoint"`
		Cmd          []string            `json:"Cmd"`
		Volumes      map[string]struct{} `json:"Volumes"`
		WorkingDir   string              `json:"WorkingDir"`
		Labels       map[string]string   `json:"Labels"`
	} `json:"config"`
}

// imageConfigs are the media types of a configuration that is an image's. Another is an
// artifact's, a chart's or a plugin's, whose configuration is a document of its own.
var imageConfigs = []string{"application/vnd.oci.image.config.v1+json", "application/vnd.docker.container.image.v1+json"}

// found is what a call has read of an image by the time it is drawn.
type found struct {
	full, digest string
	// platforms are the ones the image is published for, and attested how many of
	// them it holds a build's attestation about.
	platforms []descriptor
	attested  int
	// listed is the platform the index has the image under, and nil without an index.
	listed   *platform
	manifest manifest
	// config is nil for an artifact that is no image.
	config *config
	notes  []map[string]string
}

func runShow(ctx context.Context, req plugin.Request, src source) (view.View, error) {
	ref, full, verr := parse(req.String("ref"))
	if verr != nil {
		return nil, verr
	}
	ctx, cancel, client := src.client(ctx, req)
	defer cancel()
	doc, digest, verr := client.Manifest(ctx, ref)
	if verr != nil {
		return nil, verr
	}
	out := found{full: full, digest: digest}
	m, verr := read(full, doc)
	if verr != nil {
		return nil, verr
	}
	at, own := ref, digest
	want := strings.TrimSpace(req.String("platform"))
	if len(m.Manifests) > 0 {
		out.notes = append(out.notes, m.Annotations)
		out.platforms, out.attested = published(m.Manifests)
		one, verr := pick(req.Surface(), full, out.platforms, want)
		if verr != nil {
			return nil, verr
		}
		if !oci.IsDigest(one.Digest) {
			return nil, view.Errorf(codeManifest, "%s: the registry gives %s a digest rta cannot read: %q", full, one.Platform.quoted(), format.Clip(one.Digest, 80))
		}
		at.Name, own, out.listed = one.Digest, one.Digest, one.Platform
		if doc, _, verr = client.Manifest(ctx, at); verr != nil {
			return nil, verr
		}
		if m, verr = read(full, doc); verr != nil {
			return nil, verr
		}
		if len(m.Manifests) > 0 {
			return nil, view.Errorf(codeManifest, "%s: what it holds for %s is an index again, and not an image", full, one.Platform.quoted())
		}
	}
	out.manifest = m
	if slices.Contains(imageConfigs, m.Config.MediaType) {
		raw, verr := client.Config(ctx, at, m.Config.Digest)
		if verr != nil {
			return nil, verr
		}
		out.config = &config{}
		if err := json.Unmarshal(raw, out.config); err != nil {
			return nil, view.Errorf(codeManifest, "%s: its configuration is not JSON rta understands: %s", full, unread(err))
		}
		out.notes = append([]map[string]string{out.config.Config.Labels, m.Annotations}, out.notes...)
		// An image for one platform is held to the one asked for as well: shown for
		// linux/amd64, it was the answer to a question about linux/arm64.
		switch {
		case out.listed != nil:
		case out.config.said():
			out.platforms = []descriptor{{Digest: own, Platform: &out.config.platform}}
			if _, verr := pick(req.Surface(), full, out.platforms, want); verr != nil {
				return nil, verr
			}
		case want != "":
			return nil, view.Errorf(codePlatform, "%s does not say which platform it is for", full).WithInput("platform").
				WithHint("without " + req.Surface().InputName("platform") + " it is shown as what it is")
		}
	} else {
		out.notes = append([]map[string]string{m.Annotations}, out.notes...)
	}
	return out.view(), nil
}

// unread is why a document of the registry's did not parse. That quotes the date or the number
// it stopped at, which is as long as whoever wrote it made it.
func unread(err error) string { return format.Clip(err.Error(), maxSaid) }

func read(full string, doc []byte) (manifest, *view.Error) {
	var m manifest
	if err := json.Unmarshal(doc, &m); err != nil {
		return m, view.Errorf(codeManifest, "%s: the registry's manifest is not JSON rta understands: %s", full, unread(err))
	}
	if m.SchemaVersion != 2 {
		return m, view.Errorf(codeManifest, "%s: its manifest is of schema version %d, and only 2 is read", full, m.SchemaVersion).
			WithHint("version 1 is what Docker wrote before 2016; pushing the image again writes the current one")
	}
	return m, nil
}

// published is the platforms an index names, and how many attestations it holds beside
// them: what BuildKit keeps of a build's provenance and its contents is a manifest among
// the others, for a platform called unknown/unknown.
func published(all []descriptor) (platforms []descriptor, attested int) {
	for _, d := range all {
		switch {
		case d.Annotations["vnd.docker.reference.type"] == "attestation-manifest":
			attested++
		case d.Platform != nil && d.Platform.OS != "" && d.Platform.OS != "unknown":
			platforms = append(platforms, d)
		}
	}
	return platforms, attested
}

// pick is the platform an image is described for: the one asked for, else linux/amd64,
// else the first.
func pick(sf plugin.Surface, full string, platforms []descriptor, want string) (descriptor, *view.Error) {
	if len(platforms) == 0 {
		return descriptor{}, view.Errorf(codeManifest, "%s is an index that names no platform", full).
			WithHint("what it holds is no image; its publisher says how it is read")
	}
	// The one of that very name before a variant of it: linux/arm64 is linux/arm64/v8 where
	// that is all there is, and linux/amd64/v3 does not start on every amd64 machine.
	asked := cmp.Or(want, "linux/amd64")
	for _, name := range []func(platform) platform{func(p platform) platform { return p }, platform.base} {
		for _, d := range platforms {
			if name(*d.Platform).is(asked) {
				return d, nil
			}
		}
	}
	if want == "" {
		return platforms[0], nil
	}
	const most = 20
	seen, names, more := map[string]bool{}, make([]string, 0, most), ""
	for _, d := range platforms {
		name := d.Platform.name()
		if !seen[name] && len(names) < most {
			names = append(names, d.Platform.quoted())
		}
		seen[name] = true
	}
	if len(seen) > most {
		more = fmt.Sprintf(" and %d more", len(seen)-most)
	}
	return descriptor{}, view.Errorf(codePlatform, "%s is not published for %s", full, want).
		WithHint(sf.InputName("platform") + " takes one it is published for: " + strings.Join(names, ", ") + more).
		WithInput("platform")
}

func (f found) view() view.View {
	// On the line of its key: a label with a line break in it went on below, where it read as
	// the next fact of the page.
	said := func(key, value string) view.Pair {
		line := strings.Join(strings.FieldsFunc(value, func(r rune) bool { return r == '\n' || r == '\r' }), " ")
		return view.Pair{Key: key, Value: format.Clip(line, maxSaid), Status: view.GradePlain}
	}
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "image", Value: f.full}, {Key: "digest", Value: f.digest}}, Numbers: map[string]float64{}}
	add := func(p ...view.Pair) { kv.Pairs = append(kv.Pairs, p...) }

	var size int64
	for _, l := range f.manifest.Layers {
		size += min(max(l.Size, 0), math.MaxInt64-size)
	}
	sized := view.Pair{Key: "size", Figure: "size_bytes", Value: format.Bytes(size)}
	kv.Numbers["size_bytes"] = float64(size)
	if c := f.config; c == nil {
		add(said("type", cmp.Or(f.manifest.ArtifactType, f.manifest.Config.MediaType, "not said")))
		add(sized)
	} else {
		add(f.platform(&kv))
		add(view.Pair{Key: "created", Value: created(c.Created)})
		sized.Value += " compressed, in " + format.CountOf(len(f.manifest.Layers), "layer")
		kv.Numbers["layers"] = float64(len(f.manifest.Layers))
		add(sized)
		switch {
		case c.Config.User != "":
			add(said("user", c.Config.User))
		case strings.EqualFold(cmp.Or(c.OS, "linux"), "linux"):
			add(view.Pair{Key: "user", Value: "root (the image names none)"})
		default:
			// Windows runs one as the user its base image is made for.
			add(view.Pair{Key: "user", Value: "not named by the image"})
		}
		for _, l := range []struct {
			key string
			val []string
		}{{"entrypoint", c.Config.Entrypoint}, {"command", c.Config.Cmd}} {
			if len(l.val) > 0 {
				add(said(l.key, words(l.val)))
			}
		}
		if c.Config.WorkingDir != "" {
			add(said("working-dir", c.Config.WorkingDir))
		}
		if len(c.Config.ExposedPorts) > 0 {
			add(said("ports", strings.Join(slices.Sorted(maps.Keys(c.Config.ExposedPorts)), ", ")))
		}
		if len(c.Config.Volumes) > 0 {
			add(said("volumes", strings.Join(slices.Sorted(maps.Keys(c.Config.Volumes)), ", ")))
		}
	}
	for _, name := range []string{"title", "description", "version", "source", "revision", "url", "documentation", "licenses", "vendor", "base.name"} {
		if v := f.note("org.opencontainers.image." + name); v != "" {
			add(said(strings.TrimSuffix(name, ".name"), v))
		}
	}
	if f.attested > 0 {
		add(view.Pair{Key: "attestations", Value: format.CountOf(f.attested, "build") + ", not checked"})
	}

	t := view.Table{Columns: []view.Column{{Name: "Platform", Kind: view.KindName}, {Name: "Digest"}},
		Empty: "an artifact is published for no platform", Total: len(f.platforms)}
	for _, d := range f.platforms[:min(len(f.platforms), maxPlatforms)] {
		name, digest := view.Name(d.Platform.name()), d.Digest
		if !oci.IsDigest(digest) {
			digest = "not a digest"
		}
		if v := d.Platform.OSVersion; v != "" {
			name.Text += " (" + format.Clip(v, 40) + ")"
		}
		t.Add(name, view.Plain(digest))
	}
	return view.Sections{Items: []view.Section{{ID: "image", Title: "Image", View: kv}, {ID: "platforms", Title: "Platforms", View: t}}}
}

// platform is what the image is for, by its own configuration, which is what a machine
// that runs it goes by. One listed for another platform is an image that was built for the
// wrong one, and what is seen of that where it runs is an exec format error.
func (f found) platform(kv *view.KeyValue) view.Pair {
	out := view.Pair{Key: "platform", Value: "not said by the image", Status: view.GradePlain}
	own := f.config.platform
	switch {
	case own.said():
		out.Value = own.name()
		if f.listed != nil && !own.base().is(f.listed.base().String()) {
			warn := view.Errorf("image.platform.mismatch", "the registry lists this image for %s, and the image itself says it is for %s",
				f.listed.quoted(), own.quoted()).WithHint("it was likely built for the wrong platform: rebuild it for the one it is listed for")
			warn.Advisory = true
			kv.Warnings = append(kv.Warnings, *warn)
		}
	case f.listed != nil:
		out.Value = f.listed.name()
	}
	return out
}

// note is what the image says of itself under key, on the first of the documents that
// says it: its own labels, then its manifest's, then the index's.
func (f found) note(key string) string {
	for _, n := range f.notes {
		if v := strings.TrimSpace(n[key]); v != "" {
			return v
		}
	}
	return ""
}

// created is when the image says it was built. A build that is to give the same bytes
// each time writes the first day of 1970 or no date, which is no age to judge one by.
func created(t *time.Time) string {
	if t == nil || t.Year() <= 1980 {
		return "not said by the image"
	}
	return format.When(*t)
}

// words is an argument list as a Dockerfile writes one, which says where each begins.
func words(args []string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(args) != nil {
		return strings.Join(args, " ")
	}
	return strings.TrimSpace(b.String())
}
