package docx

import (
	"fmt"
	"slices"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
)

// A document can hold thousands of edit marks. The report has one finding for each ID, with the
// different values and a count.

const (
	maxNested = 1000 // findings of all images together
	maxValues = 20
)

type seen struct {
	count  int
	values []string
	where  string
}

type kind struct {
	id     string
	group  finding.Group
	risk   finding.Risk
	action finding.Action
}

// kinds is in report order.
var kinds = []kind{
	{"docx.author", finding.Identity, finding.High, finding.Remove},
	{"docx.company", finding.Identity, finding.High, finding.Remove},
	{"docx.people", finding.Identity, finding.High, finding.Remove},
	{"docx.comment", finding.History, finding.High, finding.Remove},
	{"docx.change", finding.History, finding.High, finding.Remove},
	{"docx.thumbnail", finding.Hidden, finding.High, finding.Remove},
	{"docx.unusedimage", finding.Hidden, finding.High, finding.Remove},
	{"docx.unusednote", finding.Hidden, finding.High, finding.Remove},
	{"docx.permission", finding.Identity, finding.Medium, finding.Remove},
	{"docx.properties", finding.Identity, finding.Medium, finding.Remove},
	{"docx.time", finding.Time, finding.Medium, finding.Remove},
	{"docx.edittime", finding.History, finding.Medium, finding.Remove},
	{"docx.template", finding.Device, finding.Medium, finding.Remove},
	{"docx.imagename", finding.Identity, finding.Medium, finding.Remove},
	{"docx.customxml", finding.Hidden, finding.Medium, finding.Remove},
	{"docx.unusedlink", finding.Hidden, finding.Medium, finding.Remove},
	{"docx.fielddata", finding.Hidden, finding.Medium, finding.Remove},
	{"docx.unknown", finding.Hidden, finding.Medium, finding.Remove},
	{"docx.app", finding.Device, finding.Low, finding.Remove},
	{"docx.rsid", finding.History, finding.Low, finding.Remove},
	{"docx.commentmark", finding.History, finding.Low, finding.Remove},
	{"docx.setting", finding.Hidden, finding.Low, finding.Remove},
	{"docx.hiddentext", finding.Hidden, finding.High, finding.Keep},
	{"docx.localpath", finding.Device, finding.Medium, finding.Keep},
	{"docx.addin", finding.Hidden, finding.Medium, finding.Keep},
	{"docx.label", finding.Hidden, finding.Low, finding.Keep},
	{"docx.alttext", finding.Identity, finding.Low, finding.Keep},
}

// note adds a value to the finding with this ID. An empty value only counts.
func (p *pkg) note(id, value string) {
	s := p.seen[id]
	if s == nil {
		s = &seen{where: p.where}
		p.seen[id] = s
	}
	s.count++
	if value = finding.Clip(value); value != "" && len(s.values) < maxValues && !slices.Contains(s.values, value) {
		s.values = append(s.values, value)
	}
}

// change reports a tracked change.
func (p *pkg) change(n *node) {
	p.changes = true
	p.note("docx.change", strings.TrimSpace(n.attr(nsW, "author")+" "+n.attr(nsW, "date")))
}

func (p *pkg) findings() []finding.Finding {
	var out []finding.Finding
	for _, k := range kinds {
		s := p.seen[k.id]
		if s == nil {
			continue
		}
		v := strings.Join(s.values, ", ")
		if v == "" && s.count > 1 {
			v = fmt.Sprintf("%d places", s.count)
		}
		out = append(out, finding.Finding{ID: k.id, Group: k.group, Risk: k.risk, Value: finding.Clip(v), Where: finding.Clip(s.where), Action: k.action})
	}
	return append(out, p.nested...)
}
