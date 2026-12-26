package docx

import (
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
)

// Go can read XML, but its writer changes the name prefixes and Word then rejects the file. So
// this file keeps the original bytes of each tag next to the parsed names, and writes the
// original bytes back.

const (
	maxBlock = 16 << 20 // one paragraph or table, in bytes
	maxDepth = 256      // tags inside tags
)

// node is one element with everything in it, or a piece of text.
type node struct {
	space, local string // the full namespace and the name; both empty for text
	tag          string // the name in the file, for example "w:p"
	attrs        []attr
	kids         []*node
	text         []byte // original bytes, for text only
	markGone     bool   // for a paragraph: its end mark is deleted, so it joins the next one
}

type attr struct {
	space, local, value string
	raw                 string // original bytes, for example `w:val="1"`
}

func (n *node) is(space, local string) bool { return n.space == space && n.local == local }

func (n *node) child(space, local string) *node {
	for _, k := range n.kids {
		if k.is(space, local) {
			return k
		}
	}
	return nil
}

func (n *node) attr(space, local string) string {
	for _, a := range n.attrs {
		if a.space == space && a.local == local {
			return a.value
		}
	}
	return ""
}

// plain returns all text inside n, for the report.
func (n *node) plain() string {
	if n.local == "" {
		var s string
		if xml.Unmarshal([]byte("<t>"+string(n.text)+"</t>"), &s) != nil {
			return ""
		}
		return s
	}
	var b strings.Builder
	for _, k := range n.kids {
		b.WriteString(k.plain())
	}
	return b.String()
}

func (n *node) writeStart(w io.Writer, end string) error {
	var b strings.Builder
	b.WriteString("<" + n.tag)
	for _, a := range n.attrs {
		b.WriteString(" " + a.raw)
	}
	b.WriteString(end)
	_, err := io.WriteString(w, b.String())
	return err
}

func (n *node) writeEnd(w io.Writer) error {
	_, err := io.WriteString(w, "</"+n.tag+">")
	return err
}

func (n *node) write(w io.Writer) error {
	if n.local == "" {
		_, err := w.Write(n.text)
		return err
	}
	if len(n.kids) == 0 {
		return n.writeStart(w, "/>")
	}
	if err := n.writeStart(w, ">"); err != nil {
		return err
	}
	for _, k := range n.kids {
		if err := k.write(w); err != nil {
			return err
		}
	}
	return n.writeEnd(w)
}

// xmlReader gives each token together with its original bytes.
type xmlReader struct {
	in   *recorder
	dec  *xml.Decoder
	done int64 // offset after the last token
}

func newXMLReader(r io.Reader) *xmlReader {
	in := &recorder{r: bufio.NewReaderSize(r, 64<<10)}
	return &xmlReader{in: in, dec: xml.NewDecoder(in)}
}

func (x *xmlReader) next() (xml.Token, []byte, error) {
	tok, err := x.dec.Token()
	if err == io.EOF {
		return nil, nil, io.EOF
	}
	if err != nil {
		if x.in.err != nil && x.in.err != io.EOF {
			return nil, nil, x.in.err
		}
		// The text of an XML error can quote the document, so it is not used.
		return nil, nil, handler.Damaged("an XML part is not valid, at offset %d", x.dec.InputOffset())
	}
	n := x.dec.InputOffset() - x.done
	x.done += n
	raw := append([]byte(nil), x.in.buf[:n]...)
	x.in.buf = x.in.buf[:copy(x.in.buf, x.in.buf[n:])]
	return tok, raw, nil
}

// element reads the rest of an element after its start tag.
func (x *xmlReader) element(start *node, depth int, size *int) error {
	if depth > maxDepth {
		return fmt.Errorf("%w: too many XML tags inside each other", handler.ErrLimit)
	}
	for {
		tok, raw, err := x.next()
		if err == io.EOF {
			return handler.Damaged("an XML part ends too early")
		} else if err != nil {
			return err
		}
		if *size += len(raw); *size > maxBlock {
			return fmt.Errorf("%w: one table or paragraph is larger than %d MB", handler.ErrLimit, maxBlock>>20)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := newNode(t, raw)
			if err := x.element(n, depth+1, size); err != nil {
				return err
			}
			start.kids = append(start.kids, n)
		case xml.EndElement:
			return nil
		case xml.CharData:
			start.kids = append(start.kids, &node{text: raw})
		}
		// Comments and processing instructions are not a part of the document, so they go.
	}
}

// readTree reads a small XML part completely.
func readTree(r io.Reader) (*node, error) {
	x := newXMLReader(r)
	for {
		tok, raw, err := x.next()
		if err == io.EOF {
			return nil, handler.Damaged("an XML part is empty")
		} else if err != nil {
			return nil, err
		}
		if t, ok := tok.(xml.StartElement); ok {
			n, size := newNode(t, raw), len(raw)
			return n, x.element(n, 1, &size)
		}
	}
}

func newNode(t xml.StartElement, raw []byte) *node {
	n := &node{space: t.Name.Space, local: t.Name.Local}
	// Go accepted the tag, so its form is known: name, then name="value" pairs.
	s := strings.TrimRight(strings.TrimPrefix(string(raw), "<"), "/>")
	i := strings.IndexAny(s, " \t\r\n")
	if len(t.Attr) == 0 || i < 0 {
		n.tag = strings.TrimSpace(s)
		return n
	}
	n.tag, s = s[:i], string(raw)[i+1:]
	for _, a := range t.Attr {
		eq := strings.IndexByte(s, '=')
		name := strings.TrimSpace(s[:eq])
		s = strings.TrimLeft(s[eq+1:], " \t\r\n")
		end := 1 + strings.IndexByte(s[1:], s[0]) // s[0] is the quote
		n.attrs = append(n.attrs, attr{a.Name.Space, a.Name.Local, a.Value, name + "=" + s[:end+1]})
		s = s[end+1:]
	}
	return n
}

// set changes the value of an attribute and keeps its name.
func (a *attr) set(value string) {
	name, _, _ := strings.Cut(a.raw, "=")
	a.value, a.raw = value, name+`="`+escape(value)+`"`
}

func escape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// recorder keeps the bytes that the XML decoder read since the last token.
type recorder struct {
	r   *bufio.Reader
	buf []byte
	err error
}

func (r *recorder) ReadByte() (byte, error) {
	if len(r.buf) > maxBlock {
		r.err = fmt.Errorf("%w: one piece of XML is larger than %d MB", handler.ErrLimit, maxBlock>>20)
		return 0, r.err
	}
	c, err := r.r.ReadByte()
	if err != nil {
		r.err = err
		return 0, err
	}
	r.buf = append(r.buf, c)
	return c, nil
}

func (r *recorder) Read([]byte) (int, error) {
	return 0, errors.New("not used: the decoder reads single bytes")
}
