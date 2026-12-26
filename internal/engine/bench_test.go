package engine_test

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/engine"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats/jpeg"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

const photoSize = 5 << 20

func BenchmarkInspectJPEG(b *testing.B) {
	path := filepath.Join(b.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, gen.BigJPEG(photoSize), 0o644); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(photoSize)
	b.ReportAllocs()
	for b.Loop() {
		if r := newEngine().Show(ctx, path); r.Err != nil {
			b.Fatal(r.Err)
		}
	}
}

// BenchmarkEmptyFolder cleans a folder with 20 photos of 5 MB. It replaces the photos, so
// that the folder does not grow. The first round removes data, and later rounds find none.
func BenchmarkEmptyFolder(b *testing.B) {
	dir := b.TempDir()
	photo := gen.BigJPEG(photoSize)
	const files = 20
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.jpg", i)), photo, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	e := newEngine()
	e.InPlace = true
	b.SetBytes(files * photoSize)
	b.ReportAllocs()
	for b.Loop() {
		engine.Run(ctx, engine.Files([]string{dir}, false), e.Empty, func(r engine.Report) {
			if r.Err != nil {
				b.Fatal(r.Err)
			}
		})
	}
}

// hugePhoto is a photo of any size that is not in memory: a start, the same block again and
// again, and an end marker.
type hugePhoto struct {
	start, block []byte
	size         int64
}

func (h hugePhoto) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) && off < h.size {
		var c int
		switch end := h.size - 2; {
		case off < int64(len(h.start)):
			c = copy(p[n:], h.start[off:])
		case off < end:
			part := h.block[(off-int64(len(h.start)))%int64(len(h.block)):]
			c = copy(p[n:], part[:min(int64(len(part)), end-off)])
		default:
			c = copy(p[n:], []byte{0xFF, 0xD9}[off-end:])
		}
		n, off = n+c, off+int64(c)
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

type counter int64

func (c *counter) Write(b []byte) (int, error) {
	*c += counter(len(b))
	return len(b), nil
}

// The memory target: under 64 MB for one file of 4 GB.
func TestMemoryForA4GBFile(t *testing.T) {
	if testing.Short() {
		t.Skip("reads 4 GB")
	}
	small := gen.BigJPEG(1 << 20)
	start := small[:len(small)-(1<<20)]
	block := bytes.ReplaceAll(small[len(start):len(small)-2], []byte{0xFF}, []byte{0xFE})
	photo := hugePhoto{start: start, block: block, size: 4 << 30}
	small = nil

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	src := handler.Source{ReaderAt: photo, Size: photo.size, Name: "huge.jpg"}
	var written counter
	if err := (jpeg.Handler{}).Clean(ctx, src, &written, handler.Env{}); err != nil {
		t.Fatal(err)
	}
	if int64(written) < photo.size-1<<20 {
		t.Fatalf("wrote only %d bytes", written)
	}
	runtime.ReadMemStats(&after)
	// Sys is all memory that Go took from the system. It includes what other tests used before.
	t.Logf("memory from the system: %d MB, new for this file: %d KB", after.Sys>>20, (after.TotalAlloc-before.TotalAlloc)>>10)
	if used := after.TotalAlloc - before.TotalAlloc; used > 8<<20 {
		t.Errorf("one file used %d MB", used>>20)
	}
	if after.Sys > 64<<20 {
		t.Errorf("the process used %d MB, want under 64 MB", after.Sys>>20)
	}
}
