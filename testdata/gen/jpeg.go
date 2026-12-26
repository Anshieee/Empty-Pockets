package gen

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
)

// Picture draws a pattern with many colours.
func Picture(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, color.RGBA{uint8(x * 7), uint8(y * 5), uint8(x*y + x), 255})
		}
	}
	return m
}

func encodeJPEG(m image.Image) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// PlainJPEG has no hidden data.
func PlainJPEG() []byte { return encodeJPEG(Picture(64, 48)) }

func TinyJPEG() []byte { return encodeJPEG(Picture(8, 8)) }

// Segment builds one JPEG segment.
func Segment(marker byte, body string) []byte {
	b := binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(body)+2))
	return append(b, body...)
}

// SecretJPEG has hidden data in every place where Empty Pockets looks for it.
func SecretJPEG(orientation uint16) []byte {
	return JPEGWith(PlainJPEG(),
		Segment(0xE0, "JFIF\x00\x01\x02\x01\x00\x48\x00\x48\x02\x02CANARY-thumb"),
		Segment(0xE0, "JFXX\x00\x10 CANARY"),
		Segment(0xE1, "Exif\x00\x00"+string(SecretEXIF(binary.LittleEndian, orientation))),
		Segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00"+SecretXMP),
		Segment(0xE1, "http://ns.adobe.com/xmp/extension/\x00 CANARY"),
		Segment(0xE2, "ICC_PROFILE\x00\x01\x01 invented profile"),
		Segment(0xE2, "MPF\x00 CANARY"),
		Segment(0xEB, "unknown CANARY"),
		Segment(0xED, "Photoshop 3.0\x008BIM\x04\x04\x00\x00\x00\x00\x00\x14\x1c\x02\x50\x00\x0fAsha Rao CANARY"),
		Segment(0xFE, "a comment CANARY"),
	)
}

// JPEGWith puts segments after the start marker and extra data after the end marker.
func JPEGWith(plain []byte, segments ...[]byte) []byte {
	b := slices.Clone(plain[:2])
	for _, s := range segments {
		b = append(b, s...)
	}
	b = append(b, plain[2:]...)
	return append(b, "a file behind the picture CANARY"...)
}

// MultiScanJPEG has three scans, one for each colour, with a comment before each of them.
// Progressive photos have the same structure. The picture is 8 x 8 and has one colour.
func MultiScanJPEG() []byte {
	b := []byte{0xFF, 0xD8}
	b = append(b, Segment(0xDB, "\x00"+string(bytes.Repeat([]byte{1}, 64)))...)
	b = append(b, Segment(0xC0, "\x08\x00\x08\x00\x08\x03\x01\x11\x00\x02\x11\x00\x03\x11\x00")...)
	table := "\x01" + string(make([]byte, 15)) + "\x00" // one code, 0, that means "no change" and "end of block"
	b = append(b, Segment(0xC4, "\x00"+table)...)
	b = append(b, Segment(0xC4, "\x10"+table)...)
	for c := byte(1); c <= 3; c++ {
		b = append(b, Segment(0xFE, "between two scans CANARY")...)
		b = append(b, Segment(0xDA, string([]byte{1, c, 0, 0, 63, 0}))...)
		b = append(b, 0x3F) // code 0, code 0, then padding with ones
	}
	return append(b, 0xFF, 0xD9)
}

// BigJPEG has about size bytes of picture data and a full set of hidden data before it. The
// data has the byte mix of a real photo but shows only noise, so do not decode it.
func BigJPEG(size int) []byte {
	b := []byte{0xFF, 0xD8}
	b = append(b, Segment(0xE1, "Exif\x00\x00"+string(SecretEXIF(binary.BigEndian, 6)))...)
	b = append(b, Segment(0xC0, "\x08\x10\x00\x10\x00\x03\x01\x22\x00\x02\x11\x00\x03\x11\x00")...)
	b = append(b, Segment(0xDA, "\x03\x01\x00\x02\x00\x03\x00\x00\x3f\x00")...)
	b = slices.Grow(b, size+2)
	x := uint32(1)
	for range size {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		c := byte(x)
		if b[len(b)-1] == 0xFF {
			c = 0
		}
		b = append(b, c)
	}
	return append(b, 0, 0xFF, 0xD9)
}
