package picture

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// taken is img as a camera writes it that was held as orientation says: the pixels as they
// are and, in front of them, an EXIF block with an entry before the one that says so.
func taken(t testing.TB, img image.Image, orientation uint16, order binary.AppendByteOrder) []byte {
	t.Helper()
	mark := "MM\x00*"
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		mark = "II*\x00"
	}
	exif := []byte("Exif\x00\x00" + mark)
	exif = order.AppendUint32(exif, 10) // two bytes past the header
	exif = append(exif, 0, 0)
	exif = order.AppendUint16(exif, 2)
	for _, e := range []struct{ tag, value uint16 }{{0x0100, 3}, {0x0112, orientation}} {
		exif = order.AppendUint16(exif, e.tag)
		exif = order.AppendUint16(exif, 3)
		exif = order.AppendUint32(exif, 1)
		exif = append(order.AppendUint16(exif, e.value), 0, 0)
	}
	return withSegment(t, img, 0xe1, exif)
}

// withSegment is img as a JPEG with a segment of body after one that is somebody else's.
func withSegment(t testing.TB, img image.Image, marker byte, body []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	out := append(bytes.Clone(b.Bytes()[:2]), 0xff, 0xe2, 0, 6, 'a', 'b', 'c', 'd')
	out = append(out, 0xff, marker)
	out = binary.BigEndian.AppendUint16(out, uint16(len(body)+2)) //nolint:gosec // a few bytes
	return append(append(out, body...), b.Bytes()[2:]...)
}

func corners(img *image.RGBA) string {
	names := map[color.RGBA]string{red: "red", green: "green", blue: "blue", yellow: "yellow"}
	size, out := img.Rect.Size(), ""
	for _, at := range []image.Point{{1, 1}, {3, 1}, {1, 3}, {3, 3}} {
		for c, name := range names {
			if near(img.RGBAAt(at.X*size.X/4, at.Y*size.Y/4), c, 60) {
				out += name + " "
			}
		}
	}
	return out
}

// The eight ways round are as EXIF has them: which side of what was seen the first row of
// the file is, and which its first column.
func TestAPhotographStandsAsItWasTaken(t *testing.T) {
	for orientation, want := range map[uint16]string{
		1: "red green blue yellow ", // top, left
		2: "green red yellow blue ", // top, right
		3: "yellow blue green red ", // bottom, right
		4: "blue yellow red green ", // bottom, left
		5: "red blue green yellow ", // left, top
		6: "blue red yellow green ", // right, top
		7: "yellow green blue red ", // right, bottom
		8: "green yellow red blue ", // left, bottom
		0: "red green blue yellow ", // and none of them
		9: "red green blue yellow ",
	} {
		for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			img := only(t, taken(t, quarters(64, 48), orientation, order)).pixels
			size := image.Pt(64, 48)
			if orientation >= 5 && orientation <= 8 {
				size = image.Pt(48, 64)
			}
			if got := corners(img); got != want || img.Rect.Size() != size {
				t.Errorf("%d, %v: %v of %sand want %v of %s", orientation, order, img.Rect.Size(), got, size, want)
			}
		}
	}
}

// What says nothing, or is cut short, leaves the picture as its pixels are.
func TestAnOrientationNobodyCanReadIsNone(t *testing.T) {
	whole := taken(t, quarters(64, 48), 6, binary.BigEndian)
	if orientation(whole) != 6 {
		t.Fatal("the block these are cut from is not read")
	}
	const from = 2 + 8 + 4 // the start of it, after another segment and its own head
	exif := bytes.Clone(whole[from : from+6+8+2+2+24])
	for n := range exif {
		data := withSegment(t, quarters(64, 48), 0xe1, exif[:n])
		if got := orientation(data); got != 0 {
			t.Errorf("cut to %d bytes it says %d", n, got)
		}
		only(t, data)
	}
	for n := range from + len(exif) {
		if got := orientation(whole[:n]); got != 0 {
			t.Errorf("a file cut to %d bytes says %d", n, got)
		}
	}
	past := bytes.Clone(exif)
	copy(past[10:], "\xff\xff\xff\xff")
	other := append([]byte("Exif\x00\x00XX\x00*"), exif[10:]...)
	for name, data := range map[string][]byte{
		"a list past the end":  withSegment(t, quarters(64, 48), 0xe1, past),
		"another header":       withSegment(t, quarters(64, 48), 0xe1, other),
		"another segment":      withSegment(t, quarters(64, 48), 0xe3, exif),
		"no segment at all":    []byte("\xff\xd8"),
		"one that says no end": []byte("\xff\xd8\xff\xe1\x00\x00"),
	} {
		if got := orientation(data); got != 0 {
			t.Errorf("%s says %d", name, got)
		}
	}
	if fmt.Sprint(only(t, withSegment(t, quarters(64, 48), 0xe1, past)).pixels.Rect.Size()) != "(64,48)" {
		t.Error("a photograph with a block nobody can read was turned")
	}
}
