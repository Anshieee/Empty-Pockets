package gen

import (
	"archive/zip"
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	xmlHead  = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	relBase  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	wmlTypes = "application/vnd.openxmlformats-officedocument.wordprocessingml."

	// Namespaces is what Word puts in the first tag of each part.
	Namespaces = ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"` +
		` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"` +
		` xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"` +
		` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
		` xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"` +
		` xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"` +
		` xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml"` +
		` xmlns:w15="http://schemas.microsoft.com/office/word/2012/wordml" mc:Ignorable="w14 w15"`
)

// Zip packs files. With a time, each entry stores it.
func Zip(files map[string]string, when time.Time) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	names := slices.Sorted(maps.Keys(files))
	for _, n := range names {
		w, err := z.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate, Modified: when})
		if err != nil {
			panic(err)
		}
		w.Write([]byte(files[n]))
	}
	z.Close()
	return b.Bytes()
}

// Rel is one link line of a .rels file. A target with :// or starting with file: is external.
func Rel(id, kind, target string) string {
	mode := ""
	if strings.Contains(target, ":") {
		mode = ` TargetMode="External"`
	}
	if !strings.Contains(kind, "/") {
		kind = relBase + kind
	}
	return fmt.Sprintf(`<Relationship Id="%s" Type="%s" Target="%s"%s/>`, id, kind, target, mode)
}

func Rels(lines ...string) string {
	return xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + strings.Join(lines, "") + `</Relationships>`
}

// Types is the list of content types. The arguments are pairs of a part name and its type. A
// type that starts with + is short for a Word type.
func Types(pairs ...string) string {
	b := xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/><Default Extension="jpeg" ContentType="image/jpeg"/><Default Extension="emf" ContentType="image/x-emf"/>`
	for i := 0; i < len(pairs); i += 2 {
		t := pairs[i+1]
		if t[0] == '+' {
			t = wmlTypes + t[1:] + "+xml"
		}
		b += fmt.Sprintf(`<Override PartName="/%s" ContentType="%s"/>`, pairs[i], t)
	}
	return b + `</Types>`
}

func part(tag, body string) string {
	return xmlHead + "<w:" + tag + Namespaces + ">" + body + "</w:" + tag + ">"
}

const page = `<w:sectPr w:rsidR="00CA0001"><w:pgSz w:w="11906" w:h="16838"/></w:sectPr>`

// Files returns the parts of a small document with this body, so a test can change them.
func Files(body string) map[string]string {
	return map[string]string{
		"[Content_Types].xml":          Types("word/document.xml", "+document.main"),
		"_rels/.rels":                  Rels(Rel("rId1", "officeDocument", "word/document.xml")),
		"word/document.xml":            part("document", "<w:body>"+body+"</w:body>"),
		"word/_rels/document.xml.rels": Rels(),
	}
}

// DOCX packs a small document with this body.
func DOCX(body string) []byte { return Zip(Files(body), time.Time{}) }

// PlainDOCX has no hidden data.
func PlainDOCX() []byte { return DOCX(`<w:p><w:r><w:t>Hello</w:t></w:r></w:p>`) }

// Image is a picture in the text.
func Image(id, name, description string) string {
	return `<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="609600" cy="457200"/><wp:docPr id="1" name="` + name + `" descr="` + description + `"/>` +
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="1" name="` + name + `"/><pic:cNvPicPr/></pic:nvPicPr>` +
		`<pic:blipFill><a:blip r:embed="` + id + `"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>` +
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="609600" cy="457200"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`
}

// By is the author and date of a tracked change.
const By = ` w:id="1" w:author="Asha Rao CANARY" w:date="2026-01-14T10:15:00Z"`

// SecretFiles has hidden data in every place where Empty Pockets looks for it, but no tracked changes.
func SecretFiles() map[string]string {
	f := Files(`<w:p w:rsidR="00CA0001" w14:paraId="1A2B3C4D"><w:commentRangeStart w:id="0"/><w:r><w:t>Hello</w:t></w:r><w:commentRangeEnd w:id="0"/>` +
		`<w:r><w:commentReference w:id="0"/></w:r><w:r><w:footnoteReference w:id="2"/></w:r></w:p>` +
		`<w:p><w:permStart w:id="5" w:ed="asha-CANARY@example.com"/><w:r><w:t xml:space="preserve">visible </w:t></w:r><w:permEnd w:id="5"/>` +
		Image("rId10", "Asha at home CANARY.jpg", "a colour pattern") +
		`<w:r><w:fldChar w:fldCharType="begin"><w:fldData>Q0FOQVJZ</w:fldData></w:fldChar></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>` +
		`<a16:creationId xmlns:a16="http://schemas.microsoft.com/office/drawing/2014/main" id="{CANARY-ID}"/></w:p>` +
		`<w:p><w:hyperlink r:id="rId11"><w:r><w:t>a link</w:t></w:r></w:hyperlink></w:p>` +
		`<w:sdt><w:sdtPr><w:dataBinding w:xpath="/x/CANARY" w:storeItemID="{1}"/></w:sdtPr><w:sdtContent><w:p><w:r><w:t>form text</w:t></w:r></w:p></w:sdtContent></w:sdt>` +
		`<v:other xmlns:v="http://example.com/other-program">CANARY</v:other>` +
		`<w:sectPr><w:headerReference w:type="default" r:id="rId12"/><w:pgSz w:w="11906" w:h="16838"/></w:sectPr>`)
	f["[Content_Types].xml"] = Types(
		"word/document.xml", "+document.main", "word/settings.xml", "+settings", "word/styles.xml", "+styles",
		"word/comments.xml", "+comments", "word/footnotes.xml", "+footnotes", "word/header1.xml", "+header", "word/header2.xml", "+header",
		"word/people.xml", wmlTypes+"people+xml",
		"docProps/core.xml", "application/vnd.openxmlformats-package.core-properties+xml",
		"docProps/app.xml", "application/vnd.openxmlformats-officedocument.extended-properties+xml",
		"docProps/custom.xml", "application/vnd.openxmlformats-officedocument.custom-properties+xml")
	f["_rels/.rels"] = Rels(
		Rel("rId1", "officeDocument", "word/document.xml"),
		Rel("rId2", "http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties", "docProps/core.xml"),
		Rel("rId3", "extended-properties", "docProps/app.xml"), Rel("rId4", "custom-properties", "docProps/custom.xml"),
		Rel("rId5", "http://schemas.openxmlformats.org/package/2006/relationships/metadata/thumbnail", "docProps/thumbnail.jpeg"))
	f["word/_rels/document.xml.rels"] = Rels(
		Rel("rId1", "settings", "settings.xml"), Rel("rId2", "styles", "styles.xml"), Rel("rId3", "comments", "comments.xml"),
		Rel("rId4", "footnotes", "footnotes.xml"), Rel("rId5", "http://schemas.microsoft.com/office/2011/relationships/people", "people.xml"),
		Rel("rId6", "customXml", "../customXml/item1.xml"), Rel("rId7", "image", "media/unused-CANARY.jpeg"), Rel("rId8", "header", "header2.xml"),
		Rel("rId9", "hyperlink", "https://example.com/CANARY"),
		Rel("rId10", "image", "media/image1.jpeg"), Rel("rId11", "hyperlink", "https://example.com/"), Rel("rId12", "header", "header1.xml"))
	f["word/_rels/settings.xml.rels"] = Rels(Rel("rId1", "attachedTemplate", "file:///C:/Users/asha-CANARY/letter.dotx"))
	f["word/settings.xml"] = part("settings", `<w:zoom w:percent="100"/><w:attachedTemplate r:id="rId1"/><w:defaultTabStop w:val="720"/><w:footnotePr><w:footnote w:id="-1"/></w:footnotePr>`+
		`<w:docVars><w:docVar w:name="x" w:val="CANARY"/></w:docVars><w:rsids><w:rsidRoot w:val="00CA0001"/></w:rsids><w14:docId w14:val="5E6F7A8B"/>`)
	f["word/styles.xml"] = part("styles", `<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:rsid w:val="00CA0001"/></w:style>`)
	f["word/comments.xml"] = part("comments", `<w:comment w:id="0" w:author="Asha Rao CANARY" w:initials="AR"><w:p><w:r><w:t>Is this salary correct? CANARY</w:t></w:r></w:p></w:comment>`)
	f["word/people.xml"] = xmlHead + `<w15:people` + Namespaces + `><w15:person w15:author="Asha Rao CANARY"/></w15:people>`
	f["word/footnotes.xml"] = part("footnotes", `<w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote>`+
		`<w:footnote w:id="2"><w:p><w:r><w:t>a visible note</w:t></w:r></w:p></w:footnote><w:footnote w:id="3"><w:p><w:r><w:t>an old note CANARY</w:t></w:r></w:p></w:footnote>`)
	f["word/header1.xml"] = part("hdr", `<w:p w:rsidR="00CA0001"><w:r><w:t>a visible header</w:t></w:r></w:p>`)
	f["word/header2.xml"] = part("hdr", `<w:p><w:r><w:t>an old header CANARY</w:t></w:r></w:p>`)
	f["word/media/image1.jpeg"] = string(SecretJPEG(6))
	f["word/media/unused-CANARY.jpeg"] = string(SecretJPEG(1))
	f["customXml/item1.xml"] = `<form>CANARY</form>`
	f["docProps/thumbnail.jpeg"] = string(SecretJPEG(1))
	f["docProps/core.xml"] = xmlHead + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dc:title>Offer CANARY</dc:title><dc:creator>Asha Rao CANARY</dc:creator><cp:lastModifiedBy>Ravi CANARY</cp:lastModifiedBy><cp:revision>7</cp:revision><dcterms:created xsi:type="dcterms:W3CDTF">2026-01-14T10:15:00Z</dcterms:created></cp:coreProperties>`
	f["docProps/app.xml"] = xmlHead + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Template>Letter CANARY</Template><TotalTime>95</TotalTime><Application>Word</Application><Company>Example Ltd CANARY</Company></Properties>`
	f["docProps/custom.xml"] = xmlHead + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/custom-properties" xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes"><property fmtid="{D5CDD505-2E9C-101B-9397-08002B2CF9AE}" pid="2" name="Client"><vt:lpwstr>CANARY</vt:lpwstr></property></Properties>`
	f["word/no-link.xml"] = `<x>CANARY</x>`
	return f
}

// KeptDOCX has the hidden data that is a part of the document and stays.
func KeptDOCX() []byte {
	f := Files(`<w:p><w:bookmarkStart w:id="0" w:name="_GoBack"/><w:bookmarkStart w:id="1" w:name="salary_table"/><w:r><w:rPr><w:vanish/></w:rPr><w:t>hidden</w:t></w:r>` +
		`<w:hyperlink r:id="rId1"><w:r><w:t>file</w:t></w:r></w:hyperlink><w:r><w:instrText xml:space="preserve"> ADDIN CITATION {"library":"asha"} </w:instrText></w:r>` + Image("rId2", "Object", "a colour pattern") + `</w:p>`)
	f["word/_rels/document.xml.rels"] = Rels(Rel("rId1", "hyperlink", "file:///C:/Users/asha/plan.docx"), Rel("rId2", "image", "media/image1.jpeg"))
	f["word/media/image1.jpeg"] = string(PlainJPEG())
	return Zip(f, time.Time{})
}

func SecretDOCX() []byte {
	return Zip(SecretFiles(), time.Date(2026, 1, 14, 10, 15, 0, 0, time.UTC))
}

// ChangedDOCX has one tracked change of each kind.
func ChangedDOCX() []byte {
	return DOCX(ChangedBody)
}

// ChangedBody shows "one", "two NEW", "joined", a table row and a moved text when accepted.
const ChangedBody = `<w:p><w:pPr><w:jc w:val="center"/><w:rPr><w:b/></w:rPr><w:pPrChange` + By + `><w:pPr><w:jc w:val="left"/></w:pPr></w:pPrChange></w:pPr>` +
	`<w:r><w:rPr><w:b/><w:rPrChange` + By + `><w:rPr><w:i/></w:rPr></w:rPrChange></w:rPr><w:t>one</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t xml:space="preserve">two </w:t></w:r><w:ins` + By + `><w:r><w:t>NEW</w:t></w:r></w:ins><w:del` + By + `><w:r><w:delText>OLD</w:delText></w:r></w:del></w:p>` +
	`<w:p><w:pPr><w:rPr><w:del` + By + `/></w:rPr></w:pPr><w:r><w:t>joi</w:t></w:r></w:p><w:p><w:pPr><w:keepNext/></w:pPr><w:r><w:t>ned</w:t></w:r></w:p>` +
	`<w:p><w:pPr><w:rPr><w:ins` + By + `/></w:rPr></w:pPr><w:ins` + By + `><w:r><w:t>added line</w:t></w:r></w:ins></w:p>` +
	`<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="2000"/></w:tblGrid>` +
	`<w:tr><w:tc><w:p><w:r><w:t>row</w:t></w:r></w:p></w:tc></w:tr>` +
	`<w:tr><w:trPr><w:ins` + By + `/></w:trPr><w:tc><w:p><w:r><w:t>added row</w:t></w:r></w:p></w:tc></w:tr>` +
	`<w:tr><w:trPr><w:del` + By + `/></w:trPr><w:tc><w:p><w:r><w:t>deleted row</w:t></w:r></w:p></w:tc></w:tr></w:tbl>` +
	`<w:p><w:moveFrom` + By + `><w:r><w:t>moved</w:t></w:r></w:moveFrom><w:r><w:t xml:space="preserve"> end </w:t></w:r><w:moveTo` + By + `><w:r><w:t>moved</w:t></w:r></w:moveTo></w:p>` + page
