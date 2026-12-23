package view

import (
	"bytes"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
)

// Image is a picture: a photograph, a diagram, a page of a document.
//
// The file's own bytes and what they show in words, and nothing about them. What
// they are — a PNG, how many pixels, how much they weigh — is read from the bytes
// (Info), because a producer who declared it could be wrong, or lie, and a host
// that believed a size would make room for it before finding out.
//
// Not every reader has eyes on a screen that draws. A pipe is handed the bytes,
// which is the file, and an agent, a log and a terminal without colour are told in
// Alt what the picture shows, so Alt is part of the answer and not a courtesy:
// "page 2 of invoice.pdf", never "image".
type Image struct {
	// Data is the file: PNG, JPEG or GIF, of which the first frame is drawn. A
	// host never writes them to a terminal. It draws the pixels it decoded from
	// them, after measuring how many there are.
	Data []byte `json:"data"`
	// Alt is what the picture shows, in words, for every surface that shows none.
	Alt string `json:"alt"`
	// Page says the picture is one to read, a page of a document or a scan of one, and
	// not one to look at: a screen draws it as wide as it can and scrolls it, where a
	// photograph is drawn whole. The person can turn either into the other.
	//
	// Declared because it cannot be read from the bytes: a tall photograph and a page
	// have the same shape.
	Page bool `json:"page,omitempty"`
	// Warnings carries what the picture could not show, as Table.Warnings does: a
	// page drawn without the font it asks for.
	Warnings []Error `json:"warnings,omitempty"`

	// told is what the bytes were, of a picture handed on without them
	// (WithoutImageData). Not the producer's to set, or it would be the
	// declaration the comment above does without.
	told *imageRead
}

type imageRead struct {
	info ImageInfo
	err  *Error
}

func (Image) isView() {}

// ImageInfo is what a picture's bytes say it is.
type ImageInfo struct {
	// Format is "png", "jpeg" or "gif".
	Format string
	// Width and Height are in pixels, and Bytes is what the file weighs.
	Width, Height, Bytes int
}

// Info reads what the picture is from the start of its bytes, and decodes none of
// it. The error says what is wrong with bytes that are no picture; Bytes is set
// either way.
//
// Reading is not believing: a header can claim any size, and a decoder makes room
// for what it claims. So whoever decodes holds the size to a bound first, and a
// host does.
func (i Image) Info() (ImageInfo, *Error) {
	if i.told != nil && len(i.Data) == 0 {
		return i.told.info, i.told.err
	}
	info := ImageInfo{Bytes: len(i.Data)}
	if len(i.Data) == 0 {
		return info, Errorf("core.image.empty", "the picture has no bytes").
			WithHint("whoever made it answered with nothing to draw; that is theirs to fix")
	}
	format, measure := "", (func(io.Reader) (image.Config, error))(nil)
	for _, f := range imageFormats {
		if bytes.HasPrefix(i.Data, []byte(f.start)) {
			format, measure = f.name, f.measure
			break
		}
	}
	if measure == nil {
		return info, Errorf("core.image.format", "the picture is not a PNG, a JPEG or a GIF").
			WithHint("those are the three rta draws; whoever made it can write it as one of them")
	}
	config, err := measure(bytes.NewReader(i.Data))
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return info, unreadableImage("it is cut short")
	case err != nil:
		return info, unreadableImage(err.Error())
	case config.Width <= 0 || config.Height <= 0:
		return info, unreadableImage("it says it has no pixels")
	}
	info.Format, info.Width, info.Height = format, config.Width, config.Height
	return info, nil
}

func unreadableImage(why string) *Error {
	return Errorf("core.image.unreadable", "the picture cannot be read: %s", why).
		WithHint("its bytes are damaged, or are not what they start as; ask for it again, or tell whoever made it")
}

// imageFormats is each format by what its files start with. The decoders are called
// by name rather than through image.DecodeConfig, whose registry any package linked
// into the program adds to: what a picture may be is this table, whatever else a
// program imports.
var imageFormats = []struct {
	name, start string
	measure     func(io.Reader) (image.Config, error)
}{
	{"png", "\x89PNG\r\n\x1a\n", png.DecodeConfig},
	{"jpeg", "\xff\xd8", jpeg.DecodeConfig},
	{"gif", "GIF87a", gif.DecodeConfig},
	{"gif", "GIF89a", gif.DecodeConfig},
}

// WithoutImageData is v with the bytes of every picture in it left out, at whatever
// depth a page holds one, and what they were kept: Info says the same of it, and its
// encoding has the format, the size and Alt, and no data.
//
// For a reader the bytes are of no use to. In base64 they are a wall of text to an
// agent, a cell of a spreadsheet and a clipboard alike, and to an agent they are also
// the whole of its context.
//
// Of the rest nothing is copied: what holds no picture is returned as itself.
func WithoutImageData(v View) View {
	switch t := v.(type) {
	case Image:
		info, err := t.Info()
		t.Data, t.told = nil, &imageRead{info, err}
		return t
	case Sections:
		var items []Section
		for i, s := range t.Items {
			if !holdsImage(s.View) {
				continue
			}
			if items == nil {
				items = append([]Section(nil), t.Items...)
			}
			items[i].View = WithoutImageData(s.View)
		}
		if items != nil {
			t.Items = items
			return t
		}
	}
	return v
}

func holdsImage(v View) bool {
	switch t := v.(type) {
	case Image:
		return true
	case Sections:
		for _, s := range t.Items {
			if holdsImage(s.View) {
				return true
			}
		}
	}
	return false
}

// addImageInfo puts what a picture's bytes are beside them in its encoding, so a
// program has the size without decoding anything. A picture whose bytes say nothing
// has its weight alone.
func addImageInfo(m map[string]any, i Image) {
	info, err := i.Info()
	if err == nil {
		m["format"], m["width"], m["height"] = info.Format, info.Width, info.Height
	}
	m["bytes"] = info.Bytes
	if i.told != nil && len(i.Data) == 0 {
		delete(m, "data")
	}
}
