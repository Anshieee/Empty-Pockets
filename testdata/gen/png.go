package gen

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image/png"
	"slices"
)

// PlainPNG has no hidden data.
func PlainPNG() []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, Picture(64, 48)); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// Chunk builds one PNG chunk with a correct checksum.
func Chunk(name, body string) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	b = append(append(b, name...), body...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

// Deflate packs s in the zlib format.
func Deflate(s string) string {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write([]byte(s))
	z.Close()
	return b.String()
}

// PNGWith puts chunks after the header chunk and extra data after the end.
func PNGWith(extra string, chunks ...[]byte) []byte {
	const afterHeader = 8 + 25
	b := PlainPNG()
	return append(slices.Insert(b, afterHeader, slices.Concat(chunks...)...), extra...)
}

// SecretPNG has hidden data in every place where Empty Pockets looks for it.
func SecretPNG() []byte {
	return PNGWith("a file behind the picture CANARY",
		Chunk("gAMA", "\x00\x00\xb1\x8f"),
		Chunk("iCCP", "profile\x00\x00"+Deflate("invented profile")),
		Chunk("eXIf", string(SecretEXIF(binary.BigEndian, 6))),
		Chunk("tIME", "\x07\xea\x01\x0e\x0a\x0f\x00"),
		Chunk("tEXt", "Author\x00Asha Rao CANARY"),
		Chunk("zTXt", "Comment\x00\x00"+Deflate("packed CANARY")),
		Chunk("iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00"+SecretXMP),
		Chunk("iTXt", "Title\x00\x01\x00en\x00\x00"+Deflate("Birthday CANARY")),
		Chunk("prVt", "unknown CANARY"),
	)
}
