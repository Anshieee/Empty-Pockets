// Package gen makes every test file from code. The names, places and numbers are invented.
// Each secret text contains the word Canary, so a test can search a clean copy for it.
//
// Go skips folders with the name testdata in ./... patterns, so name this package in full:
// go vet ./testdata/gen/...
package gen

import (
	"bytes"
	"encoding/binary"
	"slices"
	"unicode/utf16"
)

// Canary is a part of every secret in the test files.
const Canary = "CANARY"

// Tag is one EXIF entry.
type Tag struct {
	ID    uint16
	Type  uint16
	Count uint32
	Data  []byte
}

func ASCII(id uint16, s string) Tag {
	return Tag{id, 2, uint32(len(s) + 1), append([]byte(s), 0)}
}

func Short(o binary.AppendByteOrder, id, v uint16) Tag {
	return Tag{id, 3, 1, o.AppendUint16(nil, v)}
}

func Long(o binary.AppendByteOrder, id uint16, v uint32) Tag {
	return Tag{id, 4, 1, o.AppendUint32(nil, v)}
}

func Rational(o binary.AppendByteOrder, id uint16, v ...uint32) Tag {
	var b []byte
	for _, n := range v {
		b = o.AppendUint32(b, n)
	}
	return Tag{id, 5, uint32(len(v) / 2), b}
}

// Order can read and add numbers in one byte order.
type Order interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

// TIFF builds an EXIF block. thumb is a small JPEG, or nil.
func TIFF(o Order, main, exif, gps []Tag, thumb []byte) []byte {
	b := []byte("MM\x00*")
	if o.Uint16([]byte{1, 0}) == 1 {
		b = []byte("II*\x00")
	}
	b = o.AppendUint32(b, 0)
	next := 4 // where the offset of the next directory goes

	dir := func(tags []Tag) (offset uint32, linkAt int) {
		tags = slices.Clone(tags)
		slices.SortFunc(tags, func(a, b Tag) int { return int(a.ID) - int(b.ID) })
		var refs []uint32
		for _, t := range tags {
			refs = append(refs, uint32(len(b)))
			if len(t.Data) > 4 {
				b = append(b, t.Data...)
				if len(b)%2 == 1 {
					b = append(b, 0)
				}
			}
		}
		offset = uint32(len(b))
		b = o.AppendUint16(b, uint16(len(tags)))
		for i, t := range tags {
			b = o.AppendUint16(b, t.ID)
			b = o.AppendUint16(b, t.Type)
			b = o.AppendUint32(b, t.Count)
			if len(t.Data) > 4 {
				b = o.AppendUint32(b, refs[i])
			} else {
				b = append(b, append(bytes.Clone(t.Data), 0, 0, 0, 0)[:4]...)
			}
		}
		linkAt = len(b)
		b = o.AppendUint32(b, 0)
		return offset, linkAt
	}

	if exif != nil {
		at, _ := dir(exif)
		main = append(slices.Clone(main), Long(o, 0x8769, at))
	}
	if gps != nil {
		at, _ := dir(gps)
		main = append(slices.Clone(main), Long(o, 0x8825, at))
	}
	at, link := dir(main)
	o.PutUint32(b[next:], at)
	if thumb != nil {
		pos := uint32(len(b))
		b = append(b, thumb...)
		if len(b)%2 == 1 {
			b = append(b, 0)
		}
		at, _ := dir([]Tag{Long(o, 0x0201, pos), Long(o, 0x0202, uint32(len(thumb)))})
		o.PutUint32(b[link:], at)
	}
	return b
}

// SecretEXIF has one entry of every kind that Empty Pockets reports.
func SecretEXIF(o Order, orientation uint16) []byte {
	xp := []byte{}
	for _, u := range utf16.Encode([]rune("Asha " + Canary)) {
		xp = binary.LittleEndian.AppendUint16(xp, u)
	}
	main := []Tag{
		ASCII(0x010E, "Birthday at home "+Canary),
		ASCII(0x010F, "Examplecam "+Canary),
		ASCII(0x0110, "Model X "+Canary),
		Short(o, 0x0112, orientation),
		ASCII(0x0131, "Editor 9 "+Canary),
		ASCII(0x0132, "2026:01:14 10:15:00 "+Canary),
		ASCII(0x013B, "Asha Rao "+Canary),
		ASCII(0x8298, "Copyright Asha Rao "+Canary),
		{0x9C9D, 1, uint32(len(xp)), xp},
	}
	exif := []Tag{
		Rational(o, 0x829A, 1, 125),
		ASCII(0x9003, "2026:01:14 10:15:00 "+Canary),
		{0x927C, 7, 24, []byte("MakerNote " + Canary + "--------")},
		{0x9286, 7, 8 + 12, []byte("ASCII\x00\x00\x00note " + Canary + " ")},
		ASCII(0xA420, "0123456789 "+Canary),
		ASCII(0xA430, "Asha Rao "+Canary),
		ASCII(0xA431, "SN-0001 "+Canary),
		ASCII(0xA434, "Lens 35mm "+Canary),
	}
	gps := []Tag{
		ASCII(1, "N"), Rational(o, 2, 19, 1, 13, 1, 588, 100),
		ASCII(3, "E"), Rational(o, 4, 72, 1, 58, 1, 4116, 100),
		ASCII(0x1D, "2026:01:14 "+Canary),
	}
	return TIFF(o, main, exif, gps, append(TinyJPEG(), Canary...))
}

// SecretXMP is an XMP block with a value of every kind.
const SecretXMP = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/" x:xmptk="Toolkit CANARY"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:xmp="http://ns.adobe.com/xap/1.0/"
 xmlns:exif="http://ns.adobe.com/exif/1.0/" xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" xmlns:aux="http://ns.adobe.com/exif/1.0/aux/"
 xmlns:xmpMM="http://ns.adobe.com/xap/1.0/mm/" xmlns:stEvt="http://ns.adobe.com/xap/1.0/sType/ResourceEvent#"
 xmp:CreatorTool="Editor 9 CANARY" xmp:CreateDate="2026-01-14T10:15:00 CANARY" exif:GPSLatitude="19,13.1N CANARY" photoshop:City="Thane CANARY" aux:SerialNumber="SN-0001 CANARY">
<dc:creator><rdf:Seq><rdf:li>Asha Rao CANARY</rdf:li></rdf:Seq></dc:creator>
<xmpMM:History><rdf:Seq><rdf:li stEvt:action="saved" stEvt:softwareAgent="Editor 9 CANARY"/></rdf:Seq></xmpMM:History>
</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`
