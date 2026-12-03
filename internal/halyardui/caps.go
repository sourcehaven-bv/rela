package halyardui

import (
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

// restrict makes p hold only types in caps or the baseline. A block of
// another type becomes an empty entry@1 that keeps its id and label; markup
// becomes section@1 and a link related@1, without props. A lens outside caps
// is dropped with its props, and so is every decoration outside caps.
func restrict(p *halyard.Page, caps manifest.Caps) {
	if p.Lens != "" && !caps.Has(p.Lens) {
		p.Lens, p.Props = "", nil
	}
	for i := range p.Blocks {
		b := &p.Blocks[i]
		if !caps.Has(b.Type) {
			*b = halyard.Block{
				ID: b.ID, Type: baseline.TypeEntryV1, Label: b.Label,
				Props: baseline.EntryV1{Fields: []baseline.Field{}}.Encode(),
			}
		}
	}
	for i := range p.Markup {
		if !caps.Has(p.Markup[i].Kind) {
			p.Markup[i].Kind, p.Markup[i].Props = baseline.TypeSectionV1, nil
		}
	}
	for i := range p.Links {
		if !caps.Has(p.Links[i].Kind) {
			p.Links[i].Kind, p.Links[i].Props = baseline.TypeRelatedV1, nil
		}
	}
	halyard.TrimDecor(p, manifest.BaselineCatalog(), caps)
}
