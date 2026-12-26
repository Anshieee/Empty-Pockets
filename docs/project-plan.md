# Empty Pockets project plan

Empty Pockets is a local tool that shows the hidden data in a file and saves a clean copy. It is a single Go binary with a command line and a local web page.

## Product

You empty your pockets before you wash your clothes. Empty Pockets does the same for a file before you send it.

The tool does two jobs:

1. **Show:** list the hidden data in a file, in plain words. Example: “This photo contains the GPS position of the place where you took it.”
2. **Empty:** save a clean copy. The original file does not change.

**In scope for v0.1**

- JPEG, PNG and DOCX files
- One file, or a folder of files
- Command line and a local web page
- Windows and Linux, single binary
- A JSON report for scripts

**Out of scope for v0.1**

- Data that people can see in the file, such as a face or a street sign
- Watermarks and camera sensor patterns
- Metadata editing
- Cloud upload, accounts and telemetry
- A native window or tray icon

## Architecture

The engine runs four steps on each file. The format handlers do the detect, inspect and clean work. The engine owns all file writes, so a handler cannot damage an original.

```mermaid
flowchart TB
    A[Command line or web page] --> B[Detect<br/>select a handler]
    B --> C[Inspect<br/>list each hidden item]
    C --> D[Clean<br/>safe parts to a temporary file]
    C --> R[Report<br/>plain words or JSON]
    D --> N[Nested files<br/>images inside a DOCX]
    D --> E[Verify<br/>inspect the temporary file again]
    E -- pass --> F[photo.clean.jpg]
    E -- fail --> G[Delete the temporary file<br/>and return an error]
```

The command line and the web page call the same engine. The web page has no logic of its own.

## Handler contract

Each file format is one Go package that implements one interface. A contributor can add a format and never touch the engine.

```go
// Source is a read-only file. Handlers read only the parts they need.
type Source struct {
	io.ReaderAt
	Size int64
	Name string
}

type Handler interface {
	Name() string
	Detect(src Source) bool
	Inspect(ctx context.Context, src Source, env Env) ([]Finding, error)
	Clean(ctx context.Context, src Source, dst io.Writer, env Env) error
}

type Finding struct {
	ID     string // "jpeg.exif.gps"
	Group  Group  // Location, Identity, Time, Device, History, Hidden
	Risk   Risk   // High, Medium, Low
	Value  string // "19.2183, 72.9781"
	Where  string // "APP1 segment, offset 20"
	Action Action // Remove or Keep
	Reason string // why a kept item stays
}
```

- `Detect` reads the file content. It does not trust the file extension.
- `Env` holds the limits and a function that inspects or cleans a nested file. The DOCX handler uses it for the images inside a document.
- `ID` is stable. The plain-word text for each ID lives in one file, so translators do not edit Go code.
- Each handler registers itself in `internal/formats/all.go` with one line.

## Formats

The maintainers build JPEG, PNG and DOCX. These three are the reference for all other handlers.

| Format | What it can hide | How to clean it | Main trap | Level | Release |
| --- | --- | --- | --- | --- | --- |
| JPEG | GPS, camera model, serial number, dates, thumbnail | Copy known-safe segments. Drop the others. | If you drop the orientation tag, the photo turns on its side | Medium | v0.1 |
| PNG | Text chunks, EXIF, last-modified time | Copy known-safe chunks. Drop the others. | Data after the final IEND chunk | Easy | v0.1 |
| DOCX | Author, company, comments, tracked changes, image metadata | Rewrite the ZIP. Edit only the XML parts that hold metadata. | Tracked changes are part of the text, so the user must choose | Hard | v0.1 |
| XLSX, PPTX | Same as DOCX, plus hidden sheets and speaker notes | Reuse the DOCX package code | Hidden sheets can feed formulas | Medium | Contributor |
| MP3 | ID3 tags, cover art | Drop the tag blocks at the start and the end | Several tag types can exist in one file | Easy | Contributor |
| WebP | EXIF, XMP | Copy known-safe chunks and correct the header flags | The size field in the header must match | Easy | Contributor |
| GIF | Comment blocks, XMP | Drop comment and application blocks | The loop count is also an application block | Easy | Contributor |
| MP4, MOV | GPS, device model, dates | Overwrite metadata boxes with `free` boxes of the same size | If the file size changes, the media offsets break | Hard | Contributor |
| PDF | Author, software, dates, old versions of the text | Rewrite the full file | A normal save can keep the old versions inside the file | Hard | v0.2 |
| HEIC | Same as JPEG | Edit the item tables | Metadata and image data share one index | Hard | Later |

## Safety rules

A privacy tool that says “clean” when the file is not clean is worse than no tool. Each rule below gets a test before release.

1. **Keep a list of safe parts.** A handler copies only the parts that it knows are safe. It drops unknown parts and reports them.
2. **Check the result.** The engine inspects the clean copy again. If a removed item is still there, the engine deletes the copy and returns an error.
3. **Keep the original.** The tool writes to a temporary file, then renames it to `photo.clean.jpg`. It never overwrites a file unless the user passes `--in-place`.
4. **Keep the picture the same.** JPEG and PNG pixels must be identical before and after. The tool does not re-encode images.
5. **Say what stays.** The report lists each kept item and the reason, such as image orientation or colour profile.
6. **Refuse what it cannot clean.** Encrypted, signed or damaged files give a clear error and no output file.
7. **Set limits on input.** ZIP-based files have a maximum unpacked size, file count and nesting depth. This stops ZIP bombs.
8. **Protect the web page.** The server listens only on `127.0.0.1`, checks the `Host` header and needs a session token. API Cupboard already has this code.
9. **Keep private values out of logs.** Errors show the finding ID and offset, and never the value.
10. **Use synthetic test files only.** A script makes each fixture. Contributors do not commit real photos or documents.

The file name can also leak data, for example `Offer letter Priya Sharma.docx`. The report shows a warning, and the user decides.

## Performance

The numbers below are targets. The measured numbers are in [`benchmarks.md`](benchmarks.md).

| Test | Target |
| --- | --- |
| Peak memory, one file of any size up to 4 GB | Under 64 MB |
| Clean 1,000 JPEG files of 5 MB each | Under 20 seconds on an SSD |
| Inspect a 5 MB JPEG | Under 5 ms |
| Start the program and print the version | Under 50 ms |
| Binary size | Under 15 MB |

Optimisation work for contributors:

- Read only the file headers during `Inspect`
- Copy image data in large blocks and reuse the buffers
- Run a worker pool with a limit for slow disks
- Copy unchanged ZIP entries without unpacking them
- Skip files that did not change since the last scan

CI runs `go test -bench` on each optimisation PR and compares it with `main`. The PR must show the two numbers.

## Repo layout and commands

The layout follows API Cupboard, so existing contributors know where things are.

```text
Empty-Pockets/
  cmd/pockets/          CLI entry point
  internal/
    engine/             detect, inspect, clean, verify, worker pool
    finding/            Finding type, groups, risk levels
    handler/            the contract between the engine and the formats
    formats/
      all.go            one line per handler
      jpeg/  png/  docx/
    exif/  xmp/  zipx/  shared parsers
    messages/           plain-word text for each finding ID
    ui/                 local web server
  web/                  HTML, CSS and JS, embedded in the binary
  testdata/gen/         script that makes the test files
  docs/
    add-a-format.md     guide for contributors
    how-it-works.md     the code in small steps
    benchmarks.md       measured speed and memory
    threat-model.md
```

| Command | What it does |
| --- | --- |
| `pockets show photo.jpg` | Print what the file reveals |
| `pockets empty photo.jpg` | Save `photo.clean.jpg` |
| `pockets empty ./album` | Clean a folder |
| `pockets show --json photo.jpg` | Print a report for scripts |
| `pockets check ./public` | Return exit code 1 if a file leaks data. For CI and Git hooks. |
| `pockets open` | Start the web page in the browser |
| `pockets formats` | List the supported formats |

Use the Go standard library first. Add a dependency only when the PR gives a strong reason.

## Build plan

The stages are in order. They have no fixed dates.

| Stage | Work | Done when |
| --- | --- | --- |
| 1 | Engine, verify step, JPEG handler, test file generator | `show` and `empty` work on a JPEG and the pixels are identical |
| 2 | PNG handler, folder mode, JSON report, benchmarks in CI | The memory target passes in CI |
| 3 | DOCX handler, web page | A DOCX with an image inside comes out clean |
| 4 | `add-a-format.md`, threat model, release, open the issues | A new person adds a small format with the guide alone |

## First issues

The full text of each issue is in the GitHub issues.

| Issue | Area | Level |
| --- | --- | --- |
| Add the GIF handler | Format | Easy |
| Add the MP3 handler | Format | Easy |
| Add the WebP handler | Format | Easy |
| Report personal names in the file name | Rules | Easy |
| Translate the messages to Hindi | Text | Easy |
| Translate the messages to Kannada | Text | Easy |
| Add shell completion for `pockets` | CLI | Easy |
| Add a pre-commit hook example with `pockets check` | CLI | Easy |
| Add the XLSX handler | Format | Medium |
| Add the PPTX handler | Format | Medium |
| Report Content Credentials (C2PA) in JPEG | Format | Medium |
| Find data after the end of a JPEG or PNG | Rules | Medium |
| Add fuzz tests for the EXIF parser | Tests | Medium |
| Reuse copy buffers and show the benchmark | Speed | Medium |
| Tune the worker pool for hard disks and SSDs | Speed | Medium |
| Skip unchanged files on a second folder scan | Speed | Medium |
| Add a right-click menu entry on Windows | Desktop | Medium |
| Add the MP4 handler | Format | Hard |

## Decisions

Settled on 26 December 2026.

| Topic | Decision | Reason |
| --- | --- | --- |
| Name | Empty Pockets. The command is `pockets`. | “LeakCheck” is a [breach search service](https://alternativeto.net/software/leakcheck/about). The other tool with the command [pockets](https://github.com/ebullient/pockets-cli) is small and has a different use. |
| Logo | The pocket with a map pin, a name tag and a note | It stays easy to recognise at 32 px |
| Tracked changes in DOCX | Stop and ask. Scripts must pass `--accept-changes` or `--reject-changes`. | Both choices change the text of the document, so the tool must not guess |
| PDF in v0.2 | Use [pdfcpu](https://github.com/pdfcpu/pdfcpu) | A PDF parser is too large for this project. pdfcpu is written in Go, is active and has the Apache-2.0 licence, which an MIT project can use. |
| macOS | Build and test it in CI from v0.1. Mark it as experimental. | The tool needs no OS keychain, and the PulseEngine Go workflow already runs on macOS |

Added while v0.1 was built, on 26 December 2026.

| Topic | Decision | Reason |
| --- | --- | --- |
| Dates | The build plan has stages and no dates. The v0.2 milestone has no due date. | The maintainer asked for this |
| Handler package | `Handler`, `Source` and `Env` are in `internal/handler` | The engine and all formats use them. In Go, two packages cannot import each other. |
| `Inspect` result | `Inspect` can return findings together with an error | `show` can list the hidden data of a file that `empty` refuses |
| Message texts | `exif.gps` is the text for `jpeg.exif.gps`, `png.exif.gps` and so on. The reason of a kept item is in the same file as `<id>.reason`. | Translators write each text once |
| Data after the image | v0.1 reports that it exists. The offset, the size and the type are left for the issue about it. | Without a report, `check` would call such a file clean. Safety rule 1 says that dropped data is reported. |
| Unknown parts in a DOCX | The tool drops a part that the visible text does not use, and reports it. If the visible text uses it (chart, SmartArt, embedded file, font, EMF, SVG or GIF image), the tool refuses the file. | Rule 1 says drop, but that can damage the visible document. Rule 6 says refuse. Refusing is the safer option. |
| Hidden text, picture descriptions and links to local files in a DOCX | The tool keeps and reports them | They are part of the document, so the user decides |
| Tags inside the text of a DOCX | The tool removes or reports known private tags, removes tags of other programs, and copies the other Office tags | A full list of safe tags has many hundreds of entries, and a missing one breaks a document. The threat model names this limit. |
| Unused headers, footnotes and images in a DOCX | The tool removes them | Nobody can see them in the document |
| Tracked changes of single table cells | The tool refuses the file | Word has special rules for these, and a wrong guess changes the text |
| Existing clean copy | `empty` stops with an error when `photo.clean.jpg` exists | Rule 3 says that the tool never overwrites a file |
| Large nested images | An image inside a DOCX can have 32 MB at most | It is held in memory |

Before the PDF work starts, test that pdfcpu removes old versions of the text. If it does not, the handler must refuse those files.