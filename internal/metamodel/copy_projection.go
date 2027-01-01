package metamodel

import "slices"

type CopyProjection struct {
	Source   string            `yaml:"source"`
	Draft    string            `yaml:"draft"`
	Sequence string            `yaml:"sequence"`
	Baseline string            `yaml:"baseline"`
	Fields   []ProjectionField `yaml:"fields"`
	Links    []ProjectionLink  `yaml:"links"`
	Record   string            `yaml:"record"`
	Prefix   string            `yaml:"prefix"`
	Number   string            `yaml:"number"`
	Payload  string            `yaml:"payload"`
}

type ProjectionLink struct {
	Relation    string            `yaml:"relation"`
	Target      string            `yaml:"target"`
	Face        string            `yaml:"face"`
	Index       string            `yaml:"index"`
	Available   string            `yaml:"available"`
	Unavailable string            `yaml:"on_unavailable"`
	Fields      []ProjectionField `yaml:"fields"`
}

type ProjectionField struct {
	Property string `yaml:"property"`
	Label    string `yaml:"label"`
	Required bool   `yaml:"required"`
	Default  bool   `yaml:"default"`
	Mode     string `yaml:"mode"`
	Review   bool   `yaml:"requires_review"`
}

func checkProjection(m *Metamodel, def CopyDef, to CopyTarget, bad func(string, ...any)) {
	s := def.Snapshot
	if s.Projection == nil {
		if s.Stage != "" {
			bad("snapshot stage requires a projection")
		}
		return
	}
	p := s.Projection
	source, err := ParseCopyTarget(p.Source)
	if err != nil || source.Face == "" || source.IsNew {
		bad("invalid projection source")
		return
	}
	root := m.Entities[source.Type]
	if _, ok := root.Faces[source.Face]; !ok {
		bad("unknown projection face")
	}
	if root.Properties[p.Baseline].Type != "string" || root.Properties[p.Sequence].Type != "integer" {
		bad("invalid baseline or sequence")
	}
	switch s.Stage {
	case SnapshotCapture, SnapshotVerify:
		if source.Type != to.Type {
			bad("projection must use source type")
		}
	case SnapshotRender:
		target := m.Entities[to.Type]
		if p.Prefix == "" || target.Properties[p.Payload].Type != "string" || target.Properties[p.Record].Type != "string" || target.Properties[p.Number].Type != "integer" {
			bad("invalid projection target")
		}
	default:
		bad("expected capture, verify or render")
	}
	checkProjectionFields(m, def, source, to, bad)
}
func checkProjectionFields(m *Metamodel, def CopyDef, source, to CopyTarget, bad func(string, ...any)) {
	s := def.Snapshot
	p := s.Projection
	root := m.Entities[source.Type]
	checkFields := func(entity EntityDef, fields []ProjectionField) {
		seen := map[string]bool{}
		for _, f := range fields {
			if _, ok := entity.Properties[f.Property]; !ok || seen[f.Property] || f.Label == "" {
				bad("unknown, duplicate or unlabelled field %q", f.Property)
			}
			seen[f.Property] = true
			if !slices.Contains([]string{"", "tracked", "snapshot", "live"}, f.Mode) || f.Mode == "live" && f.Review {
				bad("invalid update policy for %s", f.Property)
			}
		}
	}
	checkFields(root, p.Fields)
	for _, l := range p.Links {
		linked := m.Entities[l.Target]
		if _, ok := linked.Faces[l.Face]; !ok {
			bad("unknown linked face")
		}
		if l.Available != "" && linked.Properties[l.Available].Type != "boolean" {
			bad("invalid availability flag")
		}
		if !slices.Contains([]string{"", "withdraw", "omit", "block", "retain"}, l.Unavailable) {
			bad("unknown unavailability policy")
		}
		r := m.Relations[l.Relation]
		if r.Scope.IsIdentity() || !slices.Contains(r.From, source.Type) || !slices.Contains(r.To, l.Target) {
			bad("invalid projection relation %s", l.Relation)
		}
		if s.Stage == SnapshotRender {
			idx := m.Relations[l.Index]
			if idx.Scope.IsIdentity() || !slices.Contains(idx.From, to.Type) || !slices.Contains(idx.To, l.Target) || def.Relations[l.Index] != "replace" {
				bad("invalid dependency index %s", l.Index)
			}
		} else if def.Relations[l.Relation] != "replace" {
			bad("projection must replace %s", l.Relation)
		}
		checkFields(linked, l.Fields)
	}
}
