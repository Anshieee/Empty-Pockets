// Package zipx reads and writes ZIP files with limits. DOCX and other Office files are ZIP files.
package zipx

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
)

// maxDirectory limits the list of entries, which Go holds in memory.
const maxDirectory = 16 << 20

// Reader is an open ZIP file. It counts the bytes that all entries unpack to.
type Reader struct {
	Files []*zip.File
	Note  string // the comment of the ZIP file

	byName map[string]*zip.File
	left   int64 // bytes that may still be unpacked
}

// Open reads the list of entries and refuses a file that a ZIP program can read in two ways.
func Open(src handler.Source, limits handler.Limits) (*Reader, error) {
	budget := &budgetReader{r: src, left: maxDirectory}
	z, err := zip.NewReader(budget, src.Size)
	if budget.empty {
		return nil, fmt.Errorf("%w: the ZIP file has too many entries", handler.ErrLimit)
	}
	if err != nil {
		return nil, handler.Damaged("the ZIP structure is wrong")
	}
	budget.open = true
	if len(z.File) > limits.Files {
		return nil, fmt.Errorf("%w: the ZIP file has more than %d entries", handler.ErrLimit, limits.Files)
	}
	r := &Reader{Note: z.Comment, byName: map[string]*zip.File{}, left: limits.Unpacked}
	for i, f := range z.File {
		if strings.HasSuffix(f.Name, "/") {
			continue // a folder has no data
		}
		key := strings.ToLower(f.Name)
		switch {
		case f.Flags&1 != 0:
			return nil, handler.Refused("it is protected with a password")
		case f.Method != zip.Store && f.Method != zip.Deflate:
			return nil, handler.Refused("entry %d of the ZIP file uses an unknown compression", i)
		case strings.Contains(f.Name, "\\") || path.IsAbs(f.Name) || path.Clean(f.Name) != f.Name || strings.HasPrefix(f.Name, "../"):
			return nil, handler.Damaged("entry %d of the ZIP file has a bad name", i)
		case r.byName[key] != nil:
			return nil, handler.Damaged("two entries of the ZIP file have the same name (entry %d)", i)
		}
		r.byName[key] = f
		r.Files = append(r.Files, f)
	}
	return r, nil
}

// Find returns the entry with this name, or nil. Office ignores upper and lower case.
func (r *Reader) Find(name string) *zip.File { return r.byName[strings.ToLower(name)] }

// Entry opens an entry. Reading fails with ErrLimit when the file unpacks to too much data.
func (r *Reader) Entry(f *zip.File) (io.ReadCloser, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, handler.Damaged("an entry of the ZIP file cannot be read")
	}
	return &limited{rc, r}, nil
}

// Read returns the full data of an entry with at most max bytes.
func (r *Reader) Read(f *zip.File, max int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(max) {
		return nil, fmt.Errorf("%w: a part is larger than %d MB", handler.ErrLimit, max>>20)
	}
	rc, err := r.Entry(f)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	// The stored size can be a lie, so this trusts it only for the first guess, up to max.
	b := make([]byte, 0, f.UncompressedSize64+1)
	for {
		if int64(len(b)) > max {
			return nil, fmt.Errorf("%w: a part is larger than %d MB", handler.ErrLimit, max>>20)
		}
		if len(b) == cap(b) {
			b = append(b, 0)[:len(b)]
		}
		n, err := rc.Read(b[len(b):cap(b)])
		b = b[:len(b)+n]
		if err == io.EOF {
			return b, nil
		} else if err != nil {
			return nil, err
		}
	}
}

type limited struct {
	io.ReadCloser
	r *Reader
}

func (l *limited) Read(p []byte) (int, error) {
	n, err := l.ReadCloser.Read(p)
	if l.r.left -= int64(n); l.r.left < 0 {
		return 0, fmt.Errorf("%w: it unpacks to too much data", handler.ErrLimit)
	}
	if err != nil && err != io.EOF {
		return n, handler.Damaged("an entry of the ZIP file cannot be unpacked")
	}
	return n, err
}

// budgetReader stops zip.NewReader when the list of entries is too long.
type budgetReader struct {
	r     io.ReaderAt
	left  int
	open  bool
	empty bool
}

func (b *budgetReader) ReadAt(p []byte, off int64) (int, error) {
	if !b.open {
		if b.left -= len(p); b.left < 0 {
			b.empty = true
			return 0, errors.New("too many entries")
		}
	}
	return b.r.ReadAt(p, off)
}

// Writer writes entries that hold only a name and data: no dates, comments or extra fields.
type Writer struct{ z *zip.Writer }

func NewWriter(w io.Writer) *Writer { return &Writer{zip.NewWriter(w)} }

// Create starts an entry. Use pack for text and not for images, which are packed already.
func (w *Writer) Create(name string, pack bool) (io.Writer, error) {
	h := &zip.FileHeader{Name: name, Method: zip.Store, ModifiedDate: noDate}
	if pack {
		h.Method = zip.Deflate
	}
	return w.z.CreateHeader(h)
}

func (w *Writer) Close() error { return w.z.Close() }

// noDate is 1 January 1980, the first date that a ZIP file can hold. Word uses it too.
const noDate = 1<<5 | 1

// HasDate reports whether the entry stores a real date.
func HasDate(f *zip.File) bool { return f.Modified.Year() > 1980 }
