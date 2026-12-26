# Add a file format

This guide shows how to add a format to Empty Pockets. You write one Go package and one test. You do not change the engine.

The example is PPM, a very simple image format that nobody needs to clean. The code below is complete. You can copy it, run it and then change it for your format.

## What a handler does

A handler answers three questions about one file:

| Method | Question | Rule |
| --- | --- | --- |
| `Detect` | Is this my format? | Look at the content. Do not trust the file extension. |
| `Inspect` | What does the file hide? | Return one `Finding` for each hidden item. |
| `Clean` | What does a clean copy look like? | Write only the parts that you know are safe. |

The engine does the rest. It opens the file, writes the clean copy to a temporary file, inspects that copy again, and deletes it when something is still there. Your handler never opens, renames or deletes a file.

The interface is in [`internal/handler/handler.go`](../internal/handler/handler.go). Read it first. It is short.

## Step 1: write a test file generator

We do not commit real photos, songs or documents. Code makes every test file.

Create `testdata/gen/ppm.go`:

```go
package gen

// PlainPPM is an image with two pixels: one red and one green.
func PlainPPM() []byte { return []byte("P6\n2 1\n255\n\xff\x00\x00\x00\xff\x00") }

// SecretPPM has a comment in its header.
func SecretPPM() []byte {
	return []byte("P6\n# made by Asha Rao CANARY\n2 1\n255\n\xff\x00\x00\x00\xff\x00")
}
```

Put the word `CANARY` in every secret value. A test then searches the clean copy for this word. This finds mistakes that `Inspect` does not see.

Add the file to the list in `testdata/gen/samples.go`:

```go
"image.ppm": SecretPPM(),
```

Two engine tests read this list. One fails when an ID has no text. The other cuts each file at many places and fails when a cut file does not give an error.

## Step 2: write the handler

Create `internal/formats/ppm/ppm.go`:

```go
// Package ppm shows and removes comments in PPM images.
package ppm

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
)

type Handler struct{}

func (Handler) Name() string { return "PPM" }

func (Handler) Detect(src handler.Source) bool {
	b, err := handler.ReadAt(src, 0, 3)
	return err == nil && string(b) == "P6\n"
}

func (Handler) Inspect(ctx context.Context, src handler.Source, _ handler.Env) ([]finding.Finding, error) {
	return walk(src, io.Discard)
}

func (Handler) Clean(ctx context.Context, src handler.Source, dst io.Writer, _ handler.Env) error {
	_, err := walk(src, dst)
	return err
}

// walk reads the file once. It writes the safe parts to dst and reports everything else.
func walk(src handler.Source, dst io.Writer) ([]finding.Finding, error) {
	var found []finding.Finding
	r := bufio.NewReader(io.NewSectionReader(src, 0, src.Size))
	pos := 0
	var width, height int64
	for lines := 0; lines < 3; { // "P6", the size and the largest colour value
		line, err := r.ReadSlice('\n')
		if err != nil {
			return found, handler.Damaged("the header is wrong at offset %d", pos)
		}
		if line[0] == '#' {
			found = append(found, finding.Finding{
				ID:     "ppm.comment",
				Group:  finding.Identity,
				Risk:   finding.Medium,
				Value:  finding.Clip(strings.TrimPrefix(string(line), "#")),
				Where:  fmt.Sprintf("header, offset %d", pos),
				Action: finding.Remove,
			})
		} else {
			lines++
			if lines == 2 {
				fmt.Sscan(string(line), &width, &height)
			}
			if _, err := dst.Write(line); err != nil {
				return found, err
			}
		}
		pos += len(line)
	}
	n, err := io.Copy(dst, r)
	if err == nil && (width < 1 || height < 1 || n%3 != 0 || n/3/width != height || n/3%width != 0) {
		err = handler.Damaged("the picture data has the wrong size")
	}
	return found, err
}
```

The last check is important. A file that is cut in the middle must give an error.

`Inspect` and `Clean` use the same `walk` function. This is the pattern in the JPEG handler too. The report and the clean copy then always agree.

## Step 3: register it

Add the import and one line in [`internal/formats/all.go`](../internal/formats/all.go):

```go
ppm.Handler{},
```

## Step 4: write the text

Add one text for each new ID to [`internal/messages/en.json`](../internal/messages/en.json):

```json
"ppm.comment": "This image contains a hidden comment.",
```

Write for a person who does not know the word "metadata". Say what the file reveals.

If your handler keeps an item, set `Action: finding.Keep` and also add a text for `<id>.reason`. It says why the item stays.

IDs from the shared parsers `internal/exif` and `internal/xmp` have texts already. You pass the name of your format, for example `exif.Findings(data, "webp", where)`, and the text for `exif.gps` is used for `webp.exif.gps`.

## Step 5: write the test

Create `internal/formats/ppm/ppm_test.go`:

```go
package ppm

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

func source(b []byte) handler.Source {
	return handler.Source{ReaderAt: bytes.NewReader(b), Size: int64(len(b)), Name: "image.ppm"}
}

func TestClean(t *testing.T) {
	ctx := context.Background()
	fs, err := Handler{}.Inspect(ctx, source(gen.SecretPPM()), handler.Env{})
	if err != nil || len(fs) != 1 || fs[0].ID != "ppm.comment" {
		t.Fatalf("findings = %v, %v", fs, err)
	}
	var out bytes.Buffer
	if err := (Handler{}).Clean(ctx, source(gen.SecretPPM()), &out, handler.Env{}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out.Bytes(), []byte(gen.Canary)) {
		t.Fatal("a secret is still in the clean copy")
	}
	if !bytes.Equal(out.Bytes(), gen.PlainPPM()) {
		t.Fatal("the picture changed")
	}
	if fs, _ := (Handler{}).Inspect(ctx, source(out.Bytes()), handler.Env{}); finding.Leaks(fs) {
		t.Fatalf("still reported: %v", fs)
	}
}

func TestDamagedFile(t *testing.T) {
	err := Handler{}.Clean(context.Background(), source([]byte("P6\n2")), &bytes.Buffer{}, handler.Env{})
	if !errors.Is(err, handler.ErrDamaged) {
		t.Fatalf("error = %v, want ErrDamaged", err)
	}
}
```

## Step 6: run it

```sh
gofmt -l .
go vet ./... ./testdata/gen/...
go test ./...
```

Then try the real program:

```sh
go run ./testdata/gen/write samples
go run ./cmd/pockets show samples/image.ppm
go run ./cmd/pockets empty samples/image.ppm
```

Do not commit the `samples` folder.

## Rules for every handler

Reviewers look for these points:

- **Keep a list of safe parts, not a list of bad parts.** Drop a part that you do not know, and report it with an ID such as `gif.unknown`.
- **Report everything that you drop.** The verify step can only find what `Inspect` reports.
- **Do not decode and encode the picture, sound or video.** Copy the bytes.
- **Refuse what you cannot clean.** Return `handler.Damaged(...)` or `handler.Refused(...)`. A clear error is better than a file that is not clean.
- **Keep values out of errors.** An error can name an offset, but never text from the file. Values go only in `Finding.Value`, and through `finding.Clip`.
- **Do not trust any number in the file.** Compare each length with `src.Size` before you use it. `handler.ReadAt` does this for you.
- **Do not read a large file into memory.** Read the headers, and copy the rest in blocks.
- **Look at `ctx.Err()` in long loops**, so that Ctrl+C works.

## Which handler to read

| Your format | Read this first |
| --- | --- |
| A list of blocks, such as GIF or WebP | [`internal/formats/png/png.go`](../internal/formats/png/png.go) |
| Data at the start and end, such as MP3 | [`internal/formats/jpeg/jpeg.go`](../internal/formats/jpeg/jpeg.go), the function `run` |
| Office files, such as XLSX or PPTX | [`internal/formats/docx/docx.go`](../internal/formats/docx/docx.go) |
| Files inside your file | `env.InspectNested` and `env.CleanNested`, as the function `image` in the DOCX handler uses them |

If a step in this guide does not work, open an issue. That is a bug too.
