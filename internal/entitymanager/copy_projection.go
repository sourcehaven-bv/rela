package entitymanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

var ErrProjection = errors.New("invalid or outdated projection")

type projectionValue struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// projectionSet holds the values and the read set needed to reject stale copies.
type projectionSet struct {
	items    []projectionValue
	fields   map[string]metamodel.ProjectionField
	peers    map[string]copyEdgeKey
	reads    map[entity.Ref]map[string]any
	links    map[entity.Ref]map[string][]string
	indexes  map[string]bool
	selected map[copyEdgeKey]bool
}

func members(ctx context.Context, v store.Store, r entity.Ref, name string) ([]string, error) {
	var ids []string
	for edge, err := range v.ListRelations(ctx, store.RelationQuery{From: r.ID, FromFace: &r.Face, Type: name}) {
		if err != nil {
			return nil, err
		}
		ids = append(ids, edge.To)
	}
	slices.Sort(ids)
	return ids, nil
}

func (s *projectionSet) check(ctx context.Context, v store.Store) error {
	for ref, props := range s.reads {
		row, err := v.GetEntity(ctx, ref)
		if err != nil {
			return ErrSnapshotConflict
		}
		for k, val := range props {
			if fmt.Sprint(row.Properties[k]) != fmt.Sprint(val) {
				return ErrSnapshotConflict
			}
		}
	}
	for ref, links := range s.links {
		for name, ids := range links {
			current, err := members(ctx, v, ref, name)
			if err != nil || !slices.Equal(current, ids) {
				return ErrSnapshotConflict
			}
		}
	}
	return nil
}

func (ce *copyEngine) projectionRow(ctx context.Context,
	s *projectionSet, typ string, ref entity.Ref) (*entity.Entity, error) {
	var row *entity.Entity
	var err error
	if vis := ce.m.deps.Copies.Visibility; vis != nil {
		var ok bool
		row, ok, err = vis.Get(ctx, typ, ref.ID, ref.Face)
		if !ok {
			return nil, ErrProjection
		}
	} else {
		row, err = ce.m.deps.Store.GetEntity(ctx, ref)
	}
	if err != nil || row == nil || row.Type != typ || row.Ref() != ref {
		return nil, ErrProjection
	}
	s.reads[ref] = maps.Clone(row.Properties)
	return row, nil
}

func (s *projectionSet) add(prefix string,
	row *entity.Entity, fields []metamodel.ProjectionField, peer copyEdgeKey) error {
	for _, field := range fields {
		key := prefix + field.Property
		if _, dup := s.fields[key]; dup {
			return ErrProjection
		}
		value := ""
		if v := row.Properties[field.Property]; v != nil {
			value = strings.TrimSuffix(fmt.Sprint(v), "T00:00:00Z")
		}
		if field.Required && strings.TrimSpace(value) == "" {
			return ErrProjection
		}
		s.items = append(s.items, projectionValue{key, field.Label, value})
		s.fields[key] = field
		if prefix != "" {
			s.peers[key] = peer
		}
	}
	return nil
}

func (ce *copyEngine) project(ctx context.Context, p *copyPlan) error {
	snap := p.def.Snapshot
	if snap == nil || snap.Projection == nil {
		return nil
	}
	cfg := snap.Projection
	s := &projectionSet{
		items:    []projectionValue{},
		fields:   map[string]metamodel.ProjectionField{},
		peers:    map[string]copyEdgeKey{},
		reads:    map[entity.Ref]map[string]any{},
		links:    map[entity.Ref]map[string][]string{},
		indexes:  map[string]bool{},
		selected: map[copyEdgeKey]bool{},
	}
	p.projection = s
	root := p.source
	if snap.Stage == metamodel.SnapshotRender {
		source, err := metamodel.ParseCopyTarget(cfg.Source)
		if err != nil {
			return ErrProjection
		}
		id := p.source.GetString(cfg.Record)
		if id == "" || p.sourceID != cfg.Prefix+id {
			return ErrProjection
		}
		root, err = ce.projectionRow(ctx, s, source.Type, entity.Ref{ID: id, Face: entity.Face(source.Face)})
		if err != nil || fmt.Sprint(root.Properties[cfg.Sequence]) != fmt.Sprint(p.source.Properties[cfg.Number]) {
			return ErrProjection
		}
	}
	if err := ce.projectLinks(ctx, s, root, snap); err != nil {
		return err
	}
	if snap.Stage == metamodel.SnapshotCapture {
		data, err := json.Marshal(s.items)
		if err != nil {
			return err
		}
		p.entity.SetString(cfg.Baseline, string(data))
		return nil
	}
	var base []projectionValue
	if json.Unmarshal([]byte(root.GetString(cfg.Baseline)), &base) != nil || len(base) != len(s.items) {
		return ErrProjection
	}
	for i, item := range s.items {
		if base[i].Key != item.Key || s.fields[item.Key].Review && base[i].Value != item.Value {
			return ErrProjection
		}
	}
	if snap.Stage == metamodel.SnapshotVerify {
		return nil
	}
	if err := s.add("", root, cfg.Fields, copyEdgeKey{}); err != nil {
		return err
	}
	return s.render(p, cfg)
}

func (s *projectionSet) render(p *copyPlan, cfg *metamodel.CopyProjection) error {
	var chosen, old []projectionValue
	raw := []byte(p.source.GetString(cfg.Payload))
	var keys []string
	selection := json.Unmarshal(raw, &keys) == nil
	if selection {
		for _, key := range keys {
			chosen = append(chosen, projectionValue{Key: key})
		}
	} else if err := json.Unmarshal(raw, &chosen); err != nil {
		return ErrProjection
	}
	if len(chosen) == 0 {
		return ErrProjection
	}
	if p.existing != nil && json.Unmarshal([]byte(p.existing.GetString(cfg.Payload)), &old) != nil {
		return ErrProjection
	}
	previous := map[string]projectionValue{}
	for _, v := range old {
		previous[v.Key] = v
	}
	values := map[string]projectionValue{}
	for _, v := range s.items {
		values[v.Key] = v
	}
	output := make([]projectionValue, 0, len(chosen))
	for _, entry := range chosen {
		v, ok := values[entry.Key]
		if !ok {
			return ErrProjection
		}
		rule := s.fields[v.Key]
		prior, frozen := previous[v.Key]
		if rule.Mode == "snapshot" && frozen && !p.request.RefreshSnapshots && (selection || entry.Value == prior.Value) {
			if rule.Review && prior.Value != v.Value {
				return ErrProjection
			}
			v.Value = prior.Value
		}
		if strings.TrimSpace(v.Value) == "" || (!selection && entry != v) {
			return ErrProjection
		}
		if peer, found := s.peers[v.Key]; found {
			s.selected[peer] = true
		}
		output = append(output, v)
		delete(values, v.Key)
	}
	if !s.canOmit(values) {
		return ErrProjection
	}
	data, err := json.Marshal(output)
	if err != nil {
		return err
	}
	if !p.request.Preview && selection && p.request.ExpectedProjection != string(data) {
		return ErrSnapshotConflict
	}
	p.entity.SetString(cfg.Payload, string(data))
	return nil
}

func (s *projectionSet) candidates(p *copyPlan, edges []*entity.Relation) []*entity.Relation {
	filtered := slices.DeleteFunc(edges, func(r *entity.Relation) bool { return s.indexes[r.Type] })
	for key := range s.selected {
		edge := entity.NewRelation(p.sourceID, key.relType, key.to)
		edge.FromFace = p.sourceTail
		filtered = append(filtered, edge)
	}
	return filtered
}

func (p *copyPlan) matches(expected string) bool {
	snap := p.def.Snapshot
	return snap != nil && snap.Stage == metamodel.SnapshotRender && snap.Projection != nil &&
		p.source.GetString(snap.Projection.Payload) == expected
}

func (ce *copyEngine) preview(ctx context.Context, req CopyRequest) (*CopyResult, error) {
	def, ok := ce.m.deps.Meta.Copies[req.Definition]
	if !ok || def.Snapshot == nil || def.Snapshot.Stage != metamodel.SnapshotRender || def.Snapshot.Projection == nil {
		return nil, ErrProjection
	}
	plan, err := ce.planCopy(ctx, req, def)
	if err != nil {
		return nil, err
	}
	if req.ExpectedPayload != nil && !plan.matches(*req.ExpectedPayload) {
		return nil, ErrSnapshotConflict
	}
	if checkErr := ce.runCopyChecks(ctx, plan); checkErr != nil {
		return nil, checkErr
	}
	if projectErr := ce.project(ctx, plan); projectErr != nil {
		return nil, projectErr
	}
	if readErr := plan.projection.check(ctx, ce.m.deps.Store); readErr != nil {
		return nil, readErr
	}
	return &CopyResult{Definition: req.Definition, Entity: plan.entity,
		Preview: plan.entity.GetString(def.Snapshot.Projection.Payload)}, nil
}

func (ce *copyEngine) projectLinks(
	ctx context.Context, s *projectionSet, root *entity.Entity, snap *metamodel.CopySnapshot,
) error {
	cfg := snap.Projection
	s.links[root.Ref()] = map[string][]string{}
	for _, link := range cfg.Links {
		ids, err := members(ctx, ce.m.deps.Store, root.Ref(), link.Relation)
		if err != nil {
			return err
		}
		s.links[root.Ref()][link.Relation] = ids
		if snap.Stage == metamodel.SnapshotRender {
			s.indexes[link.Index] = true
			if cfg.Draft != "" {
				draft := entity.Ref{ID: root.ID, Face: entity.Face(cfg.Draft)}
				if s.links[draft] == nil {
					s.links[draft] = map[string][]string{}
				}
				s.links[draft][link.Relation] = ids
			}
		}
		for _, id := range ids {
			row, err := ce.projectionRow(ctx, s, link.Target, entity.Ref{ID: id, Face: entity.Face(link.Face)})
			if err != nil || link.Available != "" && row.Properties[link.Available] != true {
				return ErrProjection
			}
			if addErr := s.add(link.Relation+"/"+id+"/", row, link.Fields, copyEdgeKey{link.Index, id}); addErr != nil {
				return addErr
			}
		}
	}
	return nil
}

func (s *projectionSet) canOmit(values map[string]projectionValue) bool {
	for key := range values {
		if s.fields[key].Required {
			return false
		}
	}
	return true
}
