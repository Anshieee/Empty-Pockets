// Package gif shows and removes the hidden data in GIF images.
//
// A GIF file is a header, a screen description, then a list of blocks. The clean step copies
// the blocks that make the picture and drops the rest. The picture data is copied byte for
// byte and never decoded.
package gif

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/xmp"
)

type Handler struct{}

const (
	header87a = "GIF87a"
	header89a = "GIF89a"

	extIntroducer = 0x21
	imgIntroducer = 0x2C
	trailer       = 0x3B

	labelGCE     = 0xF9
	labelComment = 0xFE
	labelApp     = 0xFF
	labelPlain   = 0x01

	maxFindings = 1000
	maxMeta     = 4 << 20
	maxText     = 64 << 10
	bufSize     = 256 << 10
)

var xmpTrailer = func() []byte {
	b := make([]byte, 0, 257)
	b = append(b, 0x01)
	for i := 0xFF; i >= 0x01; i-- {
		b = append(b, byte(i))
	}
	b = append(b, 0x00)
	return b
}()

func (Handler) Name() string { return "GIF" }

func (Handler) Detect(src handler.Source) bool {
	b, err := handler.ReadAt(src, 0, 6)
	if err != nil {
		return false
	}
	s := string(b)
	return s == header87a || s == header89a
}

func (Handler) Inspect(ctx context.Context, src handler.Source, _ handler.Env) ([]finding.Finding, error) {
	w := walker{src: src}
	err := w.run(ctx)
	return w.findings, err
}

func (Handler) Clean(ctx context.Context, src handler.Source, dst io.Writer, _ handler.Env) error {
	w := walker{src: src, dst: dst}
	return w.run(ctx)
}

type walker struct {
	src      handler.Source
	dst      io.Writer
	buf      []byte
	findings []finding.Finding
}

func (w *walker) run(ctx context.Context) error {
	hdr, err := handler.ReadAt(w.src, 0, 6)
	if err != nil {
		return err
	}
	hs := string(hdr)
	if hs != header87a && hs != header89a {
		return handler.Damaged("the start of the file is wrong")
	}
	lsd, err := handler.ReadAt(w.src, 6, 7)
	if err != nil {
		return err
	}
	if err := w.write(hdr); err != nil {
		return err
	}
	if err := w.write(lsd); err != nil {
		return err
	}
	pos := int64(13)
	packed := lsd[4]
	if packed&0x80 != 0 {
		gct := 3 * (1 << ((packed & 0x07) + 1))
		if err := w.copyN(ctx, pos, int64(gct)); err != nil {
			return err
		}
		pos += int64(gct)
	}

	sawImage := false
	for pos < w.src.Size {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, err := handler.ReadAt(w.src, pos, 1)
		if err != nil {
			return err
		}
		switch b[0] {
		case trailer:
			if !sawImage {
				return handler.Damaged("there is no picture data")
			}
			if err := w.write([]byte{trailer}); err != nil {
				return err
			}
			pos++
			if pos < w.src.Size {
				w.add("gif.trailing", finding.Hidden, finding.High, "", "after the end of the picture", pos, finding.Remove)
			}
			return nil
		case imgIntroducer:
			n, err := w.imageBlock(ctx, pos)
			if err != nil {
				return err
			}
			sawImage = true
			pos += n
		case extIntroducer:
			n, err := w.extension(ctx, pos)
			if err != nil {
				return err
			}
			pos += n
		default:
			return handler.Damaged("unknown block at offset %d", pos)
		}
	}
	return handler.Damaged("the file ends before the trailer")
}

func (w *walker) imageBlock(ctx context.Context, pos int64) (int64, error) {
	h, err := handler.ReadAt(w.src, pos, 10) // 0x2C + 9-byte descriptor
	if err != nil {
		return 0, err
	}
	n := int64(10)
	packed := h[9]
	if packed&0x80 != 0 {
		lct := int64(3 * (1 << ((packed & 0x07) + 1)))
		if pos+n+lct > w.src.Size {
			return 0, handler.Damaged("the image block ends too early, at offset %d", pos)
		}
		n += lct
	}
	// LZW minimum code size
	if pos+n >= w.src.Size {
		return 0, handler.Damaged("the image block ends too early, at offset %d", pos)
	}
	n++ // min code size byte
	sb, err := w.subBlocksSize(pos + n)
	if err != nil {
		return 0, err
	}
	n += sb
	if err := w.copyN(ctx, pos, n); err != nil {
		return 0, err
	}
	return n, nil
}

func (w *walker) extension(ctx context.Context, pos int64) (int64, error) {
	h, err := handler.ReadAt(w.src, pos, 2)
	if err != nil {
		return 0, err
	}
	label := h[1]
	switch label {
	case labelGCE, labelPlain:
		// Graphic/rendering extensions are kept.
		n, err := w.blockSize(pos)
		if err != nil {
			return 0, err
		}
		if err := w.copyN(ctx, pos, n); err != nil {
			return 0, err
		}
		return n, nil
	case labelComment:
		return w.comment(pos)
	case labelApp:
		return w.application(ctx, pos)
	default:
		// Unknown extension: drop and report.
		n, err := w.blockSize(pos)
		if err != nil {
			return 0, err
		}
		w.add("gif.unknown", finding.Hidden, finding.Medium, fmt.Sprintf("extension label 0x%02X, %d bytes", label, n), fmt.Sprintf("extension, offset %d", pos), pos, finding.Remove)
		return n, nil
	}
}

func (w *walker) comment(pos int64) (int64, error) {
	// 0x21 0xFE <sub-blocks>
	payload, n, err := w.readSubBlocks(pos+2, maxText)
	if err != nil {
		return 0, err
	}
	text := string(bytes.TrimRight(payload, "\x00"))
	w.add("gif.comment", finding.Identity, finding.Medium, text, fmt.Sprintf("comment extension, offset %d", pos), pos, finding.Remove)
	return 2 + n, nil
}

func (w *walker) application(ctx context.Context, pos int64) (int64, error) {
	// 0x21 0xFF <size=11> <11 bytes> <sub-blocks>
	b, err := handler.ReadAt(w.src, pos+2, 1)
	if err != nil {
		return 0, err
	}
	if b[0] != 11 {
		// Malformed app extension; treat as unknown extension block.
		n, err := w.blockSize(pos)
		if err != nil {
			return 0, err
		}
		w.add("gif.unknown", finding.Hidden, finding.Medium, fmt.Sprintf("application extension, %d bytes", n), fmt.Sprintf("application extension, offset %d", pos), pos, finding.Remove)
		return n, nil
	}
	id, err := handler.ReadAt(w.src, pos+3, 11)
	if err != nil {
		return 0, err
	}
	name := string(id)
	where := fmt.Sprintf("application extension, offset %d", pos)
	switch name {
	case "NETSCAPE2.0", "ANIMEXTS1.0":
		n, err := w.blockSize(pos)
		if err != nil {
			return 0, err
		}
		if err := w.copyN(ctx, pos, n); err != nil {
			return 0, err
		}
		return n, nil
	case "XMP DataXMP":
		return w.xmpExtension(pos, where)
	default:
		n, err := w.blockSize(pos)
		if err != nil {
			return 0, err
		}
		w.add("gif.application", finding.Hidden, finding.Medium, name, where, pos, finding.Remove)
		return n, nil
	}
}

func (w *walker) xmpExtension(pos int64, where string) (int64, error) {
	// XMP in GIF is stored as an application extension whose payload is the XMP packet
	// followed by a 257-byte magic trailer. The payload is not sub-block framed.
	// We scan for the magic trailer to find the end.
	end, err := w.findXMPEnd(pos + 14)
	if err == nil {
		payloadLen := end - (pos + 14) - int64(len(xmpTrailer))
		if payloadLen < 0 {
			payloadLen = 0
		}
		payload := []byte{}
		if payloadLen > 0 && payloadLen <= maxMeta {
			payload, err = handler.ReadAt(w.src, pos+14, int(payloadLen))
			if err != nil {
				return 0, err
			}
		}
		w.addAll(xmp.Findings(payload, "gif", where))
		return end - pos, nil
	}
	// Fallback: normal sub-block framed extension.
	payload, n, err2 := w.readSubBlocks(pos+14, maxMeta)
	if err2 != nil {
		return 0, err
	}
	w.addAll(xmp.Findings(payload, "gif", where))
	return 2 + 1 + 11 + n, nil
}

func (w *walker) findXMPEnd(dataStart int64) (int64, error) {
	// Scan for the XMP magic trailer. Limit scan to maxMeta + trailer size.
	limit := dataStart + int64(maxMeta) + int64(len(xmpTrailer))
	if limit > w.src.Size {
		limit = w.src.Size
	}
	const chunk = 32 << 10
	overlap := len(xmpTrailer) - 1
	buf := make([]byte, chunk+overlap)
	carry := 0
	for off := dataStart; off < limit; {
		want := chunk
		if off+int64(want) > limit {
			want = int(limit - off)
		}
		b, err := handler.ReadAt(w.src, off, want)
		if err != nil {
			return 0, err
		}
		copy(buf[carry:], b)
		n := carry + len(b)
		hay := buf[:n]
		if idx := bytes.Index(hay, xmpTrailer); idx >= 0 {
			return off - int64(carry) + int64(idx) + int64(len(xmpTrailer)), nil
		}
		if n >= overlap {
			copy(buf[:overlap], hay[n-overlap:n])
			carry = overlap
		} else {
			carry = n
		}
		off += int64(len(b))
	}
	return 0, handler.Damaged("the XMP application extension does not end, at offset %d", dataStart-14)
}

// blockSize returns the total size of a generic extension block starting at pos (pointing to 0x21).
func (w *walker) blockSize(pos int64) (int64, error) {
	// 0x21, label, then sub-blocks
	if pos+2 > w.src.Size {
		return 0, handler.Damaged("the extension ends too early, at offset %d", pos)
	}
	n, err := w.subBlocksSize(pos + 2)
	if err != nil {
		return 0, err
	}
	return 2 + n, nil
}

// subBlocksSize returns the number of bytes consumed by sub-blocks starting at pos,
// including the terminating 0 byte.
func (w *walker) subBlocksSize(pos int64) (int64, error) {
	cur := pos
	for {
		if cur >= w.src.Size {
			return 0, handler.Damaged("a sub-block ends too early, at offset %d", pos)
		}
		b, err := handler.ReadAt(w.src, cur, 1)
		if err != nil {
			return 0, err
		}
		sz := int64(b[0])
		cur++
		if sz == 0 {
			return cur - pos, nil
		}
		cur += sz
		if cur > w.src.Size {
			return 0, handler.Damaged("a sub-block ends too early, at offset %d", pos)
		}
	}
}

// readSubBlocks reads sub-block payload (concatenated) starting at pos (pointing to first size byte).
// Returns payload, total bytes consumed (including terminator), error.
func (w *walker) readSubBlocks(pos int64, limit int) ([]byte, int64, error) {
	cur := pos
	var out []byte
	for {
		if cur >= w.src.Size {
			return nil, 0, handler.Damaged("a sub-block ends too early, at offset %d", pos)
		}
		b, err := handler.ReadAt(w.src, cur, 1)
		if err != nil {
			return nil, 0, err
		}
		sz := int(b[0])
		cur++
		if sz == 0 {
			return out, cur - pos, nil
		}
		if cur+int64(sz) > w.src.Size {
			return nil, 0, handler.Damaged("a sub-block ends too early, at offset %d", pos)
		}
		if len(out) < limit {
			chunk, err := handler.ReadAt(w.src, cur, sz)
			if err != nil {
				return nil, 0, err
			}
			remain := limit - len(out)
			if remain < len(chunk) {
				chunk = chunk[:remain]
			}
			out = append(out, chunk...)
		}
		cur += int64(sz)
	}
}

// copyN copies n bytes from src at pos to dst.
func (w *walker) copyN(ctx context.Context, pos, n int64) error {
	if w.dst == nil {
		return nil
	}
	if w.buf == nil {
		w.buf = make([]byte, bufSize)
	}
	end := pos + n
	for off := pos; off < end; {
		if err := ctx.Err(); err != nil {
			return err
		}
		want := len(w.buf)
		if remain := int(end - off); want > remain {
			want = remain
		}
		chunk, err := handler.ReadAt(w.src, off, want)
		if err != nil {
			return err
		}
		if err := w.write(chunk); err != nil {
			return err
		}
		off += int64(len(chunk))
	}
	return nil
}

func (w *walker) write(b []byte) error {
	if w.dst == nil {
		return nil
	}
	_, err := w.dst.Write(b)
	return err
}

func (w *walker) add(id string, g finding.Group, r finding.Risk, value, where string, _ int64, a finding.Action) {
	w.addAll([]finding.Finding{{ID: id, Group: g, Risk: r, Value: finding.Clip(value), Where: where, Action: a}})
}

func (w *walker) addAll(fs []finding.Finding) {
	for _, f := range fs {
		if len(w.findings) >= maxFindings {
			return
		}
		w.findings = append(w.findings, f)
	}
}
