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
	inorder.By(tags, newestFirst)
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
// end. What is no tag by the registry's own grammar is not listed: it could be neither
// asked for nor written after a colon.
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
		tags = append(tags, page...)
		on := next(resp.Header.Get("Link"))
		if on == "" || on == query {
			whole = true
			break
		}
		if len(tags) > maxTags {
			break
		}
		query = on
	}
	tags = slices.DeleteFunc(tags, func(tag string) bool { return !oci.IsTag(tag) })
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
	return regexp.MustCompile(`^v?([0-9]+(?:\.[0-9]+)+(?:[-.]?(?:alpha|beta|preview|pre|rc|dev|a|b|c)[-.]?[0-9]*)?|[0-9]+(?:-(?:alpha|beta|preview|pre|rc|dev)[-.]?[0-9]*)?)(?:$|[-_.+])`)
})

// newestFirst is the order of a list of tags: versions, the newest at the top; then the
// ones that are a date or a build's number, since 20250108 is no version above 3.21; then
// every other by name. Of one version, the plain tag is before its variants.
func newestFirst(a, b string) int {
	ka, va := kind(a)
	kb, vb := kind(b)
	switch {
	case ka != kb:
		return cmp.Compare(ka, kb)
	case ka != word && versions.Less(vb, va):
		return -1
	case ka != word && versions.Less(va, vb):
		return 1
	}
	return strings.Compare(a, b)
}

type tagKind int

const (
	release tagKind = iota
	numbered
	word
)

func kind(tag string) (tagKind, string) {
	m := releaseRe().FindStringSubmatch(tag)
	if m == nil {
		return word, ""
	}
	if first, _, _ := strings.Cut(m[1], "."); len(strings.TrimLeft(first, "0")) > 5 {
		return numbered, m[1]
	}
	return release, m[1]
}
