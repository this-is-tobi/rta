package image

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/oci"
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

// is reports whether p is what want names: all of it, or all but a variant that want
// leaves out, linux/arm64 for linux/arm64/v8.
func (p platform) is(want string) bool {
	full := strings.ToLower(p.String())
	want = strings.ToLower(want)
	return full == want || p.Variant != "" && strings.TrimSuffix(full, "/"+strings.ToLower(p.Variant)) == want
}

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
	manifest  manifest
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
			return nil, view.Errorf(codeManifest, "%s: the registry gives %s a digest rta cannot read: %q", full, one.Platform, one.Digest)
		}
		at.Name, own = one.Digest, one.Digest
		if doc, _, verr = client.Manifest(ctx, at); verr != nil {
			return nil, verr
		}
		if m, verr = read(full, doc); verr != nil {
			return nil, verr
		}
		if len(m.Manifests) > 0 {
			return nil, view.Errorf(codeManifest, "%s: what it holds for %s is an index again, and not an image", full, one.Platform)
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
			return nil, view.Errorf(codeManifest, "%s: its configuration is not JSON rta understands: %v", full, err)
		}
		out.notes = append([]map[string]string{out.config.Config.Labels, m.Annotations}, out.notes...)
		// An image for one platform is held to the one asked for as well: shown for
		// linux/amd64, it was the answer to a question about linux/arm64.
		if len(out.platforms) == 0 && out.config.OS != "" {
			out.platforms = []descriptor{{Digest: own, Platform: &out.config.platform}}
			if _, verr := pick(req.Surface(), full, out.platforms, want); verr != nil {
				return nil, verr
			}
		}
	} else {
		out.notes = append([]map[string]string{m.Annotations}, out.notes...)
	}
	return out.view(), nil
}

func read(full string, doc []byte) (manifest, *view.Error) {
	var m manifest
	if err := json.Unmarshal(doc, &m); err != nil {
		return m, view.Errorf(codeManifest, "%s: the registry's manifest is not JSON rta understands: %v", full, err)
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
	for _, d := range platforms {
		if d.Platform.is(cmp.Or(want, "linux/amd64")) {
			return d, nil
		}
	}
	if want == "" {
		return platforms[0], nil
	}
	names := make([]string, 0, len(platforms))
	for _, d := range platforms {
		if name := d.Platform.String(); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	const most = 20
	more := ""
	if len(names) > most {
		names, more = names[:most], fmt.Sprintf(" and %d more", len(names)-most)
	}
	return descriptor{}, view.Errorf(codePlatform, "%s is not published for %s", full, want).
		WithHint(sf.InputName("platform") + " takes one it is published for: " + strings.Join(names, ", ") + more).
		WithInput("platform")
}

func (f found) view() view.View {
	said := func(key, value string) view.Pair {
		return view.Pair{Key: key, Value: format.Clip(value, maxSaid), Status: view.GradePlain}
	}
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "image", Value: f.full}, {Key: "digest", Value: f.digest}}, Numbers: map[string]float64{}}
	add := func(p ...view.Pair) { kv.Pairs = append(kv.Pairs, p...) }

	var size int64
	for _, l := range f.manifest.Layers {
		size += max(l.Size, 0)
	}
	sized := view.Pair{Key: "size", Figure: "size_bytes", Value: format.Bytes(size)}
	kv.Numbers["size_bytes"] = float64(size)
	if c := f.config; c == nil {
		add(said("type", cmp.Or(f.manifest.ArtifactType, f.manifest.Config.MediaType, "not said")))
		add(sized)
	} else {
		if c.OS != "" {
			add(said("platform", c.String()))
		}
		add(view.Pair{Key: "created", Value: created(c.Created)})
		sized.Value += " compressed, in " + format.CountOf(len(f.manifest.Layers), "layer")
		kv.Numbers["layers"] = float64(len(f.manifest.Layers))
		add(sized)
		if c.Config.User == "" {
			add(view.Pair{Key: "user", Value: "root (the image names none)"})
		} else {
			add(said("user", c.Config.User))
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
		name := view.Name(d.Platform.String())
		if v := d.Platform.OSVersion; v != "" {
			name.Text += " (" + format.Clip(v, 40) + ")"
		}
		t.Add(name, view.Plain(d.Digest))
	}
	return view.Sections{Items: []view.Section{{ID: "image", Title: "Image", View: kv}, {ID: "platforms", Title: "Platforms", View: t}}}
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
