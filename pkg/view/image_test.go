package view

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"reflect"
	"strings"
	"testing"
)

// drawnAs is a small picture in one of the formats, as a file holds it.
func drawnAs(t *testing.T, format string, w, h int) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black, color.White})
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, nil)
	case "gif":
		err = gif.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// claiming is a PNG whose header says it is w by h pixels, and which holds none.
func claiming(w, h uint32) []byte {
	head := binary.BigEndian.AppendUint32([]byte("IHDR"), w)
	head = append(binary.BigEndian.AppendUint32(head, h), 8, 2, 0, 0, 0)
	out := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), uint32(len(head)-4))
	return binary.BigEndian.AppendUint32(append(out, head...), crc32.ChecksumIEEE(head))
}

func TestAPictureIsReadFromItsBytes(t *testing.T) {
	for _, format := range []string{"png", "jpeg", "gif"} {
		data := drawnAs(t, format, 7, 3)
		got, err := Image{Data: data, Alt: "a"}.Info()
		if want := (ImageInfo{Format: format, Width: 7, Height: 3, Bytes: len(data)}); err != nil || got != want {
			t.Errorf("a %s reads as %+v, %v; want %+v", format, got, err, want)
		}
	}
}

// What is no picture is said, by a code a caller can tell apart, and its weight is
// known whatever it is.
func TestBytesThatAreNoPictureAreSaidToBeNone(t *testing.T) {
	whole := drawnAs(t, "png", 7, 3)
	for _, c := range []struct {
		name string
		data []byte
		code string
		says string
	}{
		{"nothing", nil, "core.image.empty", "no bytes"},
		{"a page", []byte("<html>"), "core.image.format", "not a PNG, a JPEG or a GIF"},
		{"a WebP", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "core.image.format", "not a PNG, a JPEG or a GIF"},
		{"a header cut short", whole[:20], "core.image.unreadable", "cut short"},
		{"a start and no more", whole[:8], "core.image.unreadable", "cut short"},
		{"a damaged header", append(append([]byte(nil), whole[:12]...), bytes.Repeat([]byte{0xff}, 40)...), "core.image.unreadable", "cannot be read"},
		{"no pixels", append([]byte("GIF89a"), 0, 0, 0, 0, 0, 0, 0), "core.image.unreadable", "no pixels"},
	} {
		info, err := Image{Data: c.data}.Info()
		if err == nil {
			t.Errorf("%s: read as %+v", c.name, info)
			continue
		}
		if err.Code != c.code || !strings.Contains(err.Message, c.says) || err.Hint == "" {
			t.Errorf("%s: %q %q, hint %q; want %s saying %q", c.name, err.Code, err.Message, err.Hint, c.code, c.says)
		}
		if info.Bytes != len(c.data) || info.Format != "" || info.Width != 0 {
			t.Errorf("%s: read as %+v, want its weight and nothing else", c.name, info)
		}
	}
}

// The size a header claims is handed on as claimed. Making room for it is for
// whoever decodes, who has a bound to hold it to.
func TestAClaimedSizeIsReadWithoutMakingRoomForIt(t *testing.T) {
	got, err := Image{Data: claiming(50_000, 50_000)}.Info()
	if err != nil || got.Width != 50_000 || got.Height != 50_000 {
		t.Fatalf("read as %+v, %v", got, err)
	}
}

// A program has the size of a picture without decoding it, and the bytes as the
// string every JSON reader knows how to turn back into them.
func TestAPicturesEncodingSaysWhatItsBytesAre(t *testing.T) {
	data := drawnAs(t, "png", 7, 3)
	want := map[string]any{
		"type": "image", "alt": "a cat", "format": "png", "width": 7.0, "height": 3.0,
		"bytes": float64(len(data)), "data": base64.StdEncoding.EncodeToString(data),
	}
	if got := encoded(t, Image{Data: data, Alt: "a cat"}); !reflect.DeepEqual(got, want) {
		t.Errorf("encoded as %v\nwant %v", got, want)
	}
	// Bytes that are no picture have no format, rather than an empty one.
	want = map[string]any{"type": "image", "alt": "", "data": "", "bytes": 0.0}
	if got := encoded(t, Image{}); !reflect.DeepEqual(got, want) {
		t.Errorf("a picture of nothing encoded as %v\nwant %v", got, want)
	}
}

func TestAPictureWithoutItsBytesStillSaysWhatTheyWere(t *testing.T) {
	data := drawnAs(t, "gif", 7, 3)
	page := Sections{Items: []Section{
		{ID: "text", View: Text{Body: "b"}},
		{ID: "nested", View: Sections{Items: []Section{{ID: "deep", View: Image{Data: data, Alt: "a cat"}}}}},
	}}
	got := WithoutImageData(page).(Sections)
	bare := got.Items[1].View.(Sections).Items[0].View.(Image)
	want := map[string]any{"type": "image", "alt": "a cat", "format": "gif", "width": 7.0, "height": 3.0, "bytes": float64(len(data))}
	if m := encoded(t, bare); !reflect.DeepEqual(m, want) {
		t.Errorf("without its bytes it encodes as %v\nwant %v", m, want)
	}
	// Twice is once: the second time there are no bytes left to read.
	if m := encoded(t, WithoutImageData(bare)); !reflect.DeepEqual(m, want) {
		t.Errorf("without its bytes twice it encodes as %v\nwant %v", m, want)
	}
	if kept := page.Items[1].View.(Sections).Items[0].View.(Image); !bytes.Equal(kept.Data, data) {
		t.Error("leaving the bytes out took them from the answer it was given")
	}
	if WithoutImageData(nil) != nil {
		t.Error("nothing became something")
	}
	// What was wrong with the bytes is still known once they are gone.
	if _, err := WithoutImageData(Image{Data: []byte("<html>")}).(Image).Info(); err == nil || err.Code != "core.image.format" {
		t.Errorf("bytes that were no picture read as %v once left out", err)
	}
}
