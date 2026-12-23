package picture

import (
	"bytes"
	"encoding/binary"
	"image"
)

// A camera held on its side writes its pixels as the sensor has them and says beside them
// how to turn the picture (EXIF), which a decoder leaves to whoever draws it. Most
// photographs taken upright on a phone are such a file.

// upright is a JPEG's pixels turned the way its file says it was taken. One that does not
// say, or says what is no way to hold a camera, is left as it is.
func upright(pixels *image.RGBA, data []byte) *image.RGBA {
	size := pixels.Rect.Size()
	last := size.Sub(image.Pt(1, 1))
	to := size
	var from func(x, y int) (int, int)
	switch orientation(data) {
	case 2:
		from = func(x, y int) (int, int) { return last.X - x, y }
	case 3:
		from = func(x, y int) (int, int) { return last.X - x, last.Y - y }
	case 4:
		from = func(x, y int) (int, int) { return x, last.Y - y }
	case 5:
		to, from = image.Pt(size.Y, size.X), func(x, y int) (int, int) { return y, x }
	case 6:
		to, from = image.Pt(size.Y, size.X), func(x, y int) (int, int) { return y, last.Y - x }
	case 7:
		to, from = image.Pt(size.Y, size.X), func(x, y int) (int, int) { return last.X - y, last.Y - x }
	case 8:
		to, from = image.Pt(size.Y, size.X), func(x, y int) (int, int) { return last.X - y, x }
	default:
		return pixels
	}
	out := image.NewRGBA(image.Rectangle{Max: to})
	for y := range to.Y {
		for x := range to.X {
			out.SetRGBA(x, y, pixels.RGBAAt(from(x, y)))
		}
	}
	return out
}

// orientation is what the file of a JPEG says of how it was held, 1 to 8 as EXIF counts
// them, and 0 where it says nothing. It is read off the segments in front of the
// pixels, each of which says how long it is.
func orientation(data []byte) uint16 {
	const scan, app1 = 0xda, 0xe1
	for at := 2; at+4 <= len(data) && data[at] == 0xff && data[at+1] != scan; {
		size := int(binary.BigEndian.Uint16(data[at+2:]))
		end := at + 2 + size
		if size < 2 || end > len(data) {
			return 0
		}
		if exif, is := bytes.CutPrefix(data[at+4:end], []byte("Exif\x00\x00")); is && data[at+1] == app1 {
			return orientationIn(exif)
		}
		at = end
	}
	return 0
}

// orientationIn is orientation's, out of an EXIF block: a TIFF header that says which way
// round its numbers are, and where in it the first list of entries of twelve bytes is.
func orientationIn(exif []byte) uint16 {
	const tag, entry = 0x0112, 12
	if len(exif) < 8 {
		return 0
	}
	var order binary.ByteOrder = binary.BigEndian
	switch string(exif[:4]) {
	case "MM\x00*":
	case "II*\x00":
		order = binary.LittleEndian
	default:
		return 0
	}
	list := int(order.Uint32(exif[4:]))
	if list > len(exif)-2 {
		return 0
	}
	entries := exif[list+2:]
	for range order.Uint16(exif[list:]) {
		if len(entries) < entry {
			return 0
		}
		if order.Uint16(entries) == tag {
			return order.Uint16(entries[8:])
		}
		entries = entries[entry:]
	}
	return 0
}
