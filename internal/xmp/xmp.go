// Package xmp reads the XMP block that JPEG, PNG and other formats share.
package xmp

import (
	"bytes"
	"encoding/xml"
	"slices"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
)

type kind struct {
	id    string
	group finding.Group
	risk  finding.Risk
}

var (
	kGPS      = kind{"gps", finding.Location, finding.High}
	kPlace    = kind{"place", finding.Location, finding.High}
	kPerson   = kind{"person", finding.Identity, finding.High}
	kSerial   = kind{"serial", finding.Device, finding.High}
	kHistory  = kind{"history", finding.History, finding.Medium}
	kTime     = kind{"time", finding.Time, finding.Medium}
	kSoftware = kind{"software", finding.Device, finding.Low}
	kOther    = kind{"other", finding.Hidden, finding.Low}

	kinds = []kind{kGPS, kPlace, kPerson, kSerial, kHistory, kTime, kSoftware, kOther} // report order
)

// Property names without their namespace. A wrong guess only changes the text of the
// report, because the clean step always removes the whole block.
var names = map[string]kind{
	"GPSLatitude": kGPS, "GPSLongitude": kGPS, "GPSAltitude": kGPS,
	"City": kPlace, "State": kPlace, "Country": kPlace, "Location": kPlace,
	"creator": kPerson, "Author": kPerson, "rights": kPerson, "Owner": kPerson, "OwnerName": kPerson, "CameraOwnerName": kPerson,
	"PersonInImage": kPerson, "PersonDisplayName": kPerson, "Credit": kPerson,
	"SerialNumber": kSerial, "BodySerialNumber": kSerial, "LensSerialNumber": kSerial,
	"History": kHistory, "DerivedFrom": kHistory, "Ingredients": kHistory, "DocumentID": kHistory, "OriginalDocumentID": kHistory, "InstanceID": kHistory,
	"CreateDate": kTime, "ModifyDate": kTime, "MetadataDate": kTime, "DateCreated": kTime, "DateTimeOriginal": kTime,
	"CreatorTool": kSoftware, "Toolkit": kSoftware,
}

// Findings lists what the block reveals. The IDs start with format, for example "jpeg.xmp.gps".
func Findings(b []byte, format, where string) []finding.Finding {
	values := map[kind][]string{}
	add := func(k kind, v string) {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(values[k], v) && len(values[k]) < 10 {
			values[k] = append(values[k], v)
		}
	}
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = false
	var open []kind // for each open element, the kind that it or its parent has
	for {
		tok, err := dec.RawToken()
		if err != nil {
			break // damaged or done: the block goes in both cases
		}
		switch t := tok.(type) {
		case xml.StartElement:
			k := kOther
			if len(open) > 0 {
				k = open[len(open)-1]
			}
			if named, ok := names[t.Name.Local]; ok {
				k = named
			}
			open = append(open, k)
			for _, a := range t.Attr {
				if named, ok := names[a.Name.Local]; ok {
					add(named, a.Value)
				} else if k == kHistory && a.Name.Space != "xmlns" && a.Name.Space != "rdf" {
					add(k, a.Value)
				}
			}
		case xml.EndElement:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		case xml.CharData:
			if len(open) > 0 && open[len(open)-1] != kOther {
				add(open[len(open)-1], string(t))
			}
		}
	}

	var out []finding.Finding
	for _, k := range kinds {
		if v := values[k]; len(v) > 0 {
			out = append(out, finding.Finding{ID: format + ".xmp." + k.id, Group: k.group, Risk: k.risk,
				Value: finding.Clip(strings.Join(v, ", ")), Where: where, Action: finding.Remove})
		}
	}
	if out == nil {
		// Even a block with nothing we know is reported, because it goes.
		out = append(out, finding.Finding{ID: format + ".xmp.other", Group: kOther.group, Risk: kOther.risk, Where: where, Action: finding.Remove})
	}
	return out
}
