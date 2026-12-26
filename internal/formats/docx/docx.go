// Package docx shows and removes the hidden data in Word documents.
//
// A DOCX file is a ZIP file with XML parts and images. Small .rels files link the parts: they
// say which part uses which other part. This package starts at the main document and follows the
// links. It copies the parts that it knows and drops all others. If the visible document needs a
// part that it does not know, such as a chart, it refuses the file.
//
// The files: docx.go follows the links, scrub.go cleans the XML, and xml.go reads and writes it.
package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/zipx"
)

type Handler struct{}

func (Handler) Name() string { return "DOCX" }

const (
	contentTypes = "[Content_Types].xml"
	wml          = "application/vnd.openxmlformats-officedocument.wordprocessingml."
	mainType     = wml + "document.main+xml"
	relsType     = "application/vnd.openxmlformats-package.relationships+xml"

	maxTree = 16 << 20 // a part that is read completely, in bytes
)

// These parts are linked from the document but not by an ID in its text.
var alwaysKept = map[string]bool{
	wml + "styles+xml": true, wml + "settings+xml": true, wml + "webSettings+xml": true, wml + "fontTable+xml": true,
	wml + "numbering+xml": true, wml + "footnotes+xml": true, wml + "endnotes+xml": true,
	"application/vnd.openxmlformats-officedocument.theme+xml": true, "application/vnd.ms-word.stylesWithEffects+xml": true,
}

// These parts stay only when an ID in the text uses them.
var keptWhenUsed = map[string]bool{wml + "header+xml": true, wml + "footer+xml": true}

func (Handler) Detect(src handler.Source) bool {
	head, err := handler.ReadAt(src, 0, 4)
	if err != nil {
		return false
	}
	if string(head) == "\xD0\xCF\x11\xE0" {
		return encrypted(src)
	}
	if string(head[:2]) != "PK" {
		return false
	}
	z, err := zipx.Open(src, handler.DefaultLimits)
	if err != nil {
		return looksLikeWord(src)
	}
	if z.Find(contentTypes) == nil {
		return z.Find("word/document.xml") != nil
	}
	b, err := z.Read(z.Find(contentTypes), maxTree)
	if err != nil {
		return looksLikeWord(src)
	}
	return bytes.Contains(b, []byte("wordprocessingml.")) || bytes.Contains(b, []byte("application/vnd.ms-word."))
}

// looksLikeWord finds a Word document that is damaged or goes over a limit. Without this, the
// file has no known format, and pockets check skips it instead of reporting an error.
func looksLikeWord(src handler.Source) bool {
	const part = 64 << 10
	b := make([]byte, part)
	for _, off := range []int64{0, max(0, src.Size-part)} { // the names are at the start and the end
		n, _ := src.ReadAt(b, off)
		if bytes.Contains(b[:n], []byte("word/")) || bytes.Contains(b[:n], []byte(contentTypes)) {
			return true
		}
	}
	return false
}

// encrypted finds a password-protected Office file. It is not a ZIP file but an older kind of
// container, with an entry that has this name.
func encrypted(src handler.Source) bool {
	head, err := handler.ReadAt(src, 48, 4)
	if err != nil {
		return false
	}
	dir := (int64(binary.LittleEndian.Uint32(head)) + 1) * 512
	b := make([]byte, 4096)
	n, _ := src.ReadAt(b, dir)
	var name []byte
	for _, c := range "EncryptedPackage" {
		name = append(name, byte(c), 0)
	}
	return bytes.Contains(b[:n], name)
}

func (Handler) Inspect(ctx context.Context, src handler.Source, env handler.Env) ([]finding.Finding, error) {
	p := &pkg{ctx: ctx, env: env}
	err := p.run(src)
	if err == nil {
		err = p.refusal
	}
	return p.findings(), err
}

func (Handler) Clean(ctx context.Context, src handler.Source, dst io.Writer, env handler.Env) error {
	p := &pkg{ctx: ctx, env: env, out: zipx.NewWriter(dst)}
	if err := p.run(src); err != nil {
		return err
	}
	if p.changes && env.Changes == handler.AskChanges {
		return handler.ErrChanges
	}
	return p.out.Close()
}

// pkg is the work on one document.
type pkg struct {
	ctx context.Context
	env handler.Env
	in  *zipx.Reader
	out *zipx.Writer // nil for Inspect

	defaults, overrides map[string]string // content types by extension and by part name
	done                map[string]bool   // parts that are copied
	explained           map[string]bool   // dropped parts that have a finding of their own
	notes               map[string]bool   // footnotes and endnotes with a link in the text
	changes             bool              // there are tracked changes
	refusal             error             // the first reason why Clean refuses the file

	seen   map[string]*seen
	nested []finding.Finding
	where  string // the part that is read now
}

type link struct {
	id, kind, target, mode string
}

type job struct{ name, contentType string }

func (p *pkg) run(src handler.Source) error {
	if head, err := handler.ReadAt(src, 0, 2); err != nil || string(head) != "PK" {
		return handler.Refused("it is protected with a password")
	}
	var err error
	if p.in, err = zipx.Open(src, p.env.Limits); err != nil {
		return err
	}
	p.done, p.explained, p.notes, p.seen = map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]*seen{}
	if err := p.readTypes(); err != nil {
		return err
	}
	p.zipData()

	queue, err := p.links("", nil)
	if err != nil {
		return err
	}
	if len(queue) != 1 {
		return handler.Damaged("the main document is missing")
	}
	for len(queue) > 0 {
		j := queue[0]
		queue = queue[1:]
		if p.done[strings.ToLower(j.name)] {
			continue
		}
		p.done[strings.ToLower(j.name)] = true
		used, err := p.copyPart(j)
		if err != nil {
			return err
		}
		more, err := p.links(j.name, used)
		if err != nil {
			return err
		}
		queue = append(queue, more...)
	}
	p.leftovers()
	return p.writeTypes()
}

// refuse stops Clean. Inspect continues, so that the report still lists what it can find.
func (p *pkg) refuse(format string, args ...any) error {
	err := handler.Refused(format, args...)
	if p.out != nil {
		return err
	}
	if p.refusal == nil {
		p.refusal = err
	}
	return nil
}

func (p *pkg) accept() bool { return p.env.Changes != handler.RejectChanges }

func (p *pkg) readTypes() error {
	f := p.in.Find(contentTypes)
	if f == nil {
		return handler.Damaged("the list of content types is missing")
	}
	root, err := p.tree(f)
	if err != nil {
		return err
	}
	p.defaults, p.overrides = map[string]string{}, map[string]string{}
	for _, k := range root.kids {
		switch k.local {
		case "Default":
			p.defaults[strings.ToLower(k.attr("", "Extension"))] = k.attr("", "ContentType")
		case "Override":
			p.overrides[strings.ToLower(strings.TrimPrefix(k.attr("", "PartName"), "/"))] = k.attr("", "ContentType")
		}
	}
	return nil
}

func (p *pkg) contentType(name string) string {
	name = strings.ToLower(name)
	if t, ok := p.overrides[name]; ok {
		return t
	}
	return p.defaults[strings.TrimPrefix(path.Ext(name), ".")]
}

func (p *pkg) tree(f *zip.File) (*node, error) {
	r, err := p.in.Entry(f)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return readTree(r)
}

func relsName(part string) string {
	dir, file := path.Split(part)
	return dir + "_rels/" + file + ".rels"
}

// links reads the links of a part, writes the ones that stay, and returns the parts behind them.
// used has the link IDs in the cleaned text. For the package itself (part ""), it is nil.
func (p *pkg) links(from string, used map[string]bool) ([]job, error) {
	name := relsName(from)
	p.where = name
	f := p.in.Find(name)
	if f == nil {
		if len(used) > 0 {
			return nil, handler.Damaged("a list of links is missing")
		}
		return nil, nil
	}
	root, err := p.tree(f)
	if err != nil {
		return nil, err
	}
	var jobs []job
	var keep []link
	for _, k := range root.kids {
		if k.local != "Relationship" {
			continue
		}
		l := link{k.attr("", "Id"), path.Base(k.attr("", "Type")), k.attr("", "Target"), k.attr("", "TargetMode")}
		full := k.attr("", "Type")
		if strings.Contains(full, "digital-signature") {
			if err := p.refuse("it has a digital signature, and any change breaks the signature"); err != nil {
				return nil, err
			}
			continue
		}
		if l.mode == "External" || l.kind == "hyperlink" {
			if !used[l.id] {
				if l.kind != "attachedTemplate" { // settings.xml reports the template
					p.note("docx.unusedlink", l.target)
				}
				continue
			}
			if l.kind != "hyperlink" {
				if err := p.refuse("it loads a part from outside the document"); err != nil {
					return nil, err
				}
				continue
			}
			(&part{p: p}).path(l.target)
			l.kind = full
			keep = append(keep, l)
			continue
		}

		target := resolve(from, l.target)
		f := p.in.Find(target)
		ct := p.contentType(target)
		stays := false
		switch {
		case from == "":
			if stays = l.kind == "officeDocument"; stays && ct != mainType {
				return nil, handler.Refused("it is a template or has macros")
			}
		case l.kind == "image":
			stays = used[l.id]
		default:
			stays = alwaysKept[ct] || keptWhenUsed[ct] && used[l.id]
		}
		if stays && (f == nil || ct == "") {
			return nil, handler.Damaged("a linked part is missing")
		}
		if stays {
			l.kind = full
			keep = append(keep, l)
			jobs = append(jobs, job{target, ct})
			continue
		}
		if used[l.id] && !keptWhenUsed[ct] {
			if err := p.refuse("the visible document has a part that Empty Pockets cannot check (%s)", kindName(l.kind)); err != nil {
				return nil, err
			}
			continue
		}
		if err := p.dropped(l.kind, target, f); err != nil {
			return nil, err
		}
	}
	if len(keep) == 0 {
		return nil, nil
	}
	return jobs, p.writeLinks(name, keep)
}

// kindName names a part in an error. The kind comes from the file, so only known ones are shown.
func kindName(kind string) string {
	switch kind {
	case "chart", "chartEx", "oleObject", "package", "control", "video", "audio", "font", "aFChunk", "subDocument":
		return kind
	case "diagramData", "diagramLayout", "diagramQuickStyle", "diagramColors", "diagramDrawing":
		return "SmartArt"
	}
	return "unknown type"
}

func resolve(from, target string) string {
	if u, err := url.PathUnescape(target); err == nil {
		target = u
	}
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(path.Clean(target), "/")
	}
	return path.Join(path.Dir(from), target)
}

func (p *pkg) writeLinks(name string, links []link) error {
	return p.write(name, func(w io.Writer) error {
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
		b.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
		for _, l := range links {
			fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s" Target="%s"`, escape(l.id), escape(l.kind), escape(l.target))
			if l.mode != "" {
				fmt.Fprintf(&b, ` TargetMode="%s"`, escape(l.mode))
			}
			b.WriteString("/>")
		}
		b.WriteString("</Relationships>")
		_, err := io.WriteString(w, b.String())
		return err
	})
}

// write adds an entry to the clean copy. For Inspect, the data goes nowhere.
func (p *pkg) write(name string, data func(io.Writer) error) error {
	if p.out == nil {
		return data(io.Discard)
	}
	w, err := p.out.Create(name, true)
	if err != nil {
		return err
	}
	return data(w)
}

func (p *pkg) copyPart(j job) (used map[string]bool, err error) {
	p.where = j.name
	f := p.in.Find(j.name)
	if j.contentType != mainType && !alwaysKept[j.contentType] && !keptWhenUsed[j.contentType] {
		return nil, p.image(j.name, f)
	}
	r, err := p.in.Entry(f)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	s := &part{p: p, used: map[string]bool{}}
	return s.used, p.write(j.name, func(w io.Writer) error { return s.stream(r, w) })
}

// image sends an image back to the engine, which finds the handler for it.
func (p *pkg) image(name string, f *zip.File) error {
	b, err := p.in.Read(f, p.env.Limits.Nested)
	if err != nil {
		return err
	}
	src := handler.Source{ReaderAt: bytes.NewReader(b), Size: int64(len(b)), Name: path.Base(name)}
	if p.out == nil {
		fs, err := p.env.InspectNested(p.ctx, src)
		for _, f := range fs {
			f.Where = finding.Clip(name) + ", " + f.Where
			if len(p.nested) < maxNested {
				p.nested = append(p.nested, f)
			}
		}
		if err != nil && p.refusal == nil {
			p.refusal = imageError(err)
		}
		return p.ctx.Err()
	}
	w, err := p.out.Create(name, false)
	if err != nil {
		return err
	}
	if err := p.env.CleanNested(p.ctx, src, w); err != nil {
		return imageError(err)
	}
	return nil
}

func imageError(err error) error {
	if errors.Is(err, handler.ErrUnsupported) {
		return handler.Refused("it has an image in a format that Empty Pockets does not support yet")
	}
	return fmt.Errorf("an image in the document: %w", err)
}

// dropped reports a linked part that does not go into the clean copy.
func (p *pkg) dropped(kind, name string, f *zip.File) error {
	p.explained[strings.ToLower(name)] = true
	p.where = name
	if f == nil {
		return nil // a link to nothing
	}
	switch kind {
	case "core-properties", "extended-properties", "custom-properties":
		return p.properties(kind, f)
	case "comments":
		return p.comments(f)
	case "people":
		root, err := p.tree(f)
		if err != nil {
			return err
		}
		for _, k := range root.kids {
			if k.local == "person" {
				for _, a := range k.attrs {
					if a.local == "author" {
						p.note("docx.people", a.value)
					}
				}
			}
		}
		p.note("docx.people", "")
	case "commentsExtended", "commentsIds", "commentsExtensible":
		p.note("docx.commentmark", "")
	case "thumbnail":
		p.note("docx.thumbnail", "")
	case "customXml":
		p.note("docx.customxml", "")
	case "image":
		p.note("docx.unusedimage", path.Base(name))
	default:
		p.note("docx.unknown", name)
	}
	return nil
}

func (p *pkg) comments(f *zip.File) error {
	root, err := p.tree(f)
	if err != nil {
		return err
	}
	for _, k := range root.kids {
		if k.local == "comment" {
			p.note("docx.comment", k.attr(nsW, "author")+": "+k.plain())
		}
	}
	p.note("docx.comment", "") // an empty list goes too
	return nil
}

func (p *pkg) properties(kind string, f *zip.File) error {
	root, err := p.tree(f)
	if err != nil {
		return err
	}
	for _, k := range root.kids {
		v := strings.TrimSpace(k.plain())
		if k.local == "" || v == "" {
			continue
		}
		switch {
		case kind == "custom-properties":
			p.note("docx.properties", k.attr("", "name")+": "+v)
		case k.local == "creator", k.local == "lastModifiedBy":
			p.note("docx.author", v)
		case k.local == "created", k.local == "modified", k.local == "lastPrinted":
			p.note("docx.time", k.local+" "+v)
		case k.local == "Company", k.local == "Manager":
			p.note("docx.company", v)
		case k.local == "TotalTime":
			p.note("docx.edittime", v+" minutes of work")
		case k.local == "revision":
			p.note("docx.edittime", "saved "+v+" times")
		case k.local == "Template", k.local == "Application", k.local == "AppVersion":
			p.note("docx.app", v)
		case kind == "core-properties":
			p.note("docx.properties", k.local+": "+v)
		}
	}
	p.note("docx.app", "") // also when every field is empty, because the part goes
	return nil
}

// zipData reports what the ZIP format itself stores next to the parts.
func (p *pkg) zipData() {
	p.where = "ZIP directory"
	if p.in.Note != "" {
		p.note("docx.unknown", "a comment of the ZIP file")
	}
	for _, f := range p.in.Files {
		if zipx.HasDate(f) {
			p.note("docx.time", "saved "+f.Modified.Format("2006-01-02 15:04"))
		}
		if f.Comment != "" {
			p.note("docx.unknown", "a comment of a ZIP entry")
		}
	}
}

// leftovers reports the entries that no link leads to.
func (p *pkg) leftovers() {
	for _, f := range p.in.Files {
		name := strings.ToLower(f.Name)
		if p.done[name] || p.explained[name] || name == strings.ToLower(contentTypes) ||
			strings.HasSuffix(name, ".rels") || strings.HasPrefix(name, "customxml/") {
			continue
		}
		p.where = f.Name
		p.note("docx.unknown", f.Name)
	}
}

func (p *pkg) writeTypes() error {
	return p.write(contentTypes, func(w io.Writer) error {
		var names []string
		for n := range p.done {
			names = append(names, n)
		}
		slices.Sort(names)
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
		b.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
		fmt.Fprintf(&b, `<Default Extension="rels" ContentType="%s"/><Default Extension="xml" ContentType="application/xml"/>`, relsType)
		for _, n := range names {
			fmt.Fprintf(&b, `<Override PartName="/%s" ContentType="%s"/>`, escape(p.in.Find(n).Name), escape(p.contentType(n)))
		}
		b.WriteString("</Types>")
		_, err := io.WriteString(w, b.String())
		return err
	})
}
