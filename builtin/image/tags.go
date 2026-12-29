package image

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/builtin/internal/versions"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/oci"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxPages bounds how much of a list is read. A registry gives its tags by name, so the
// newest version is as likely on the last page as on the first, and the whole of it is
// read to answer; the longest lists there are take fewer than this.
const (
	maxPages = 100
	pageSize = 1000
	pageCap  = 4 << 20
)

// maxTags is where a list ends that has no end. A variable for its test, whose list is short.
var maxTags = 200_000

func runTags(ctx context.Context, req plugin.Request, src source) (view.View, error) {
	ref, full, verr := parse(req.String("ref"))
	if verr != nil {
		return nil, verr
	}
	ref.Name = ""
	ctx, cancel, client := src.client(ctx, req)
	defer cancel()
	tags, whole, verr := allTags(ctx, client, ref)
	if verr != nil {
		return nil, verr
	}

	t := view.Table{Columns: []view.Column{{Name: "Tag", Kind: view.KindName}}, Empty: "the registry lists no tag for it"}
	match := strings.TrimSpace(req.String("match"))
	if match != "" {
		t.Empty = "no tag contains " + strconv.Quote(match) + " — " + req.Surface().CapabilityName("image.tags") + " without a match lists them all"
		tags = slices.DeleteFunc(tags, func(tag string) bool { return !strings.Contains(strings.ToLower(tag), strings.ToLower(match)) })
	}
	tags = newestFirst(tags)
	t.Total = len(tags)
	for _, tag := range tags[:min(len(tags), req.Int("limit"))] {
		t.Add(view.Name(tag))
	}
	if !whole {
		t.More = true
		t.Warnings = append(t.Warnings, *view.Errorf("image.tags.partial", "the registry has more tags of %s than were read, so a newer one may be missing",
			strings.TrimSuffix(full, ":latest")))
	}
	return t, nil
}

// allTags is every tag of the repository, once each, and whether the list was read to its
// end. What is no tag by the registry's own grammar is dropped as it comes: it could be
// neither asked for nor written after a colon, and a page of it is megabytes to hold.
func allTags(ctx context.Context, client *oci.Client, ref oci.Ref) (tags []string, whole bool, verr *view.Error) {
	query := "n=" + strconv.Itoa(pageSize)
	for range maxPages {
		resp, verr := client.Get(ctx, ref, "/tags/list?"+query, "application/json")
		if verr != nil {
			return nil, false, verr
		}
		page, err := readPage(resp)
		if err != nil {
			return nil, false, view.Errorf(codeRegistry, "reading the tags of %s/%s: %v", ref.Host, ref.Repo, err)
		}
		for _, tag := range page {
			if oci.IsTag(tag) {
				tags = append(tags, tag)
			}
		}
		on, more := next(resp.Header.Values("Link"))
		if len(tags) > maxTags {
			tags = tags[:maxTags]
			break
		}
		if whole = !more; whole || on == "" || on == query {
			break
		}
		query = on
	}
	slices.Sort(tags)
	return slices.Compact(tags), whole, nil
}

func readPage(resp *http.Response) ([]string, error) {
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, pageCap+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > pageCap {
		return nil, errors.New("a page of them is over the 4 MB cap")
	}
	var page struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	return page.Tags, nil
}

// releaseRe is a tag that begins with a version, and the version in it with what marks it
// as leading up to one. The digits have to end where a version's do, and a letter may
// follow at once only where a dot has shown them to be one: a commit's hash begins with a
// digit as often as not, and 21172b3 is no beta of version 21172.
var releaseRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^v?([0-9]+(?:\.[0-9]+)+(?i:[-.]?(?:alpha|beta|preview|pre|rc|dev|snapshot|canary|nightly|next|a|b|c)[-.]?[0-9]*)?|[0-9]+(?i:-(?:alpha|beta|preview|pre|rc|dev|snapshot|canary|nightly|next)[-.]?[0-9]*)?)(?:$|[-_.+])`)
})

// newestFirst puts a list of tags in order: versions, the newest at the top; then the ones
// that are a date or a build's number, since 20250108 is no version above 3.21; then every
// other by name, and at the end what is attached to an image. Of one version, the plain tag
// is before its variants.
//
// Each tag is read once and not at every comparison, which a list of the longest there may
// be spent seconds on, past the time the call has.
func newestFirst(tags []string) []string {
	read, leads := make([]ranked, len(tags)), map[string]bool{}
	for i, tag := range tags {
		read[i] = rank(tag)
		if first := read[i].first; read[i].kind == release && !read[i].alone {
			leads[first] = true
		}
	}
	// A number of its own is a version where a longer one begins with it, 22 beside 22.4.1.
	// Where the others are longer and none does, one of three digits is a pipeline's.
	for i, r := range read {
		if r.kind == release && r.alone && len(leads) > 0 && len(r.first) > 2 && !leads[r.first] {
			read[i].kind = numbered
		}
	}
	inorder.By(read, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), b.version.Compare(a.version), a.suffix.Newest(b.suffix), strings.Compare(a.tag, b.tag))
	})
	out := make([]string, len(read))
	for i, r := range read {
		out[i] = r.tag
	}
	return out
}

type tagKind int

const (
	release tagKind = iota
	numbered
	word
	attached
)

// attachedRe is a tag that holds what somebody says of another image, by that one's digest:
// a signature or an attestation, which cosign keeps beside the images. A repository may
// have more of these than of the others, and its images were not on the page for them.
var attachedRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^sha256-[0-9a-f]{64}`) })

// ranked is a tag and what it is put in order by.
type ranked struct {
	tag  string
	kind tagKind
	// first is the number its version begins with, and alone is whether that is all of it.
	first   string
	alone   bool
	version versions.Version
	suffix  versions.Suffix
}

func rank(tag string) ranked {
	m := releaseRe().FindStringSubmatchIndex(tag)
	switch {
	case m == nil && attachedRe().MatchString(tag):
		return ranked{tag: tag, kind: attached}
	case m == nil:
		return ranked{tag: tag, kind: word}
	}
	version := tag[m[2]:m[3]]
	first, _, dotted := strings.Cut(version, ".")
	first, _, _ = strings.Cut(first, "-")
	r := ranked{tag: tag, first: strings.TrimLeft(first, "0"), alone: !dotted,
		version: versions.Parse(version), suffix: versions.SuffixOf(tag[m[3]:])}
	if len(r.first) > 5 {
		r.kind = numbered
	}
	return r
}
