package metamodel

import (
	"encoding/json"
	"maps"
	"slices"
)

// ShapeProjection is the data-shape slice of a metamodel: exactly the schema
// facts that determine whether STORED CONTENT conforms to the schema —
// entity properties (type, required, list, format, inline values, default),
// named enum value lists, and relation types (endpoints, cardinality,
// symmetry, content flag, relation properties).
//
// It is the identity unit of the data-migration system (TKT-0C57FS): the
// hash of the projection in force is the "schema version" a store's content
// conforms to, recorded in the state.KV marker and referenced by migration
// files. Cosmetic schema edits (labels, descriptions, colors, views,
// automations, validations, display configuration, id prefixes) do not move
// the hash, so they never demand a migration.
//
// This is a SIBLING of RenderProjection, not a replacement. The two answer
// different questions — "how does a stored version render?" versus "does the
// stored data still fit the schema?" — and have independent stability
// contracts: RenderProjection's hash content-addresses schema_versions rows
// for the pgstore versioning feature and must not churn, while
// ShapeProjection deliberately includes relation shape and property defaults
// that rendering never needs. Do not merge them.
//
// id prefixes are deliberately EXCLUDED (TKT-0C57FS amendment A5): no v1
// migration step can rewrite entity IDs, so including prefixes would let a
// prefix edit create a needs-migration state no migration could resolve.
//
// Faces are INCLUDED, and A5 does not argue against them (TKT-O0A8FO). A face
// is not part of the id: entity.Entity.Face is its own field, addressed as a
// separate field of entity.Ref (store.GetEntity(ctx, ref)); the `GUIDE-1@nl`
// spelling is a display and URL convention. So a face rename is an in-place
// field rewrite of the kind rename_entity_type already performs, not the id
// rewrite A5 says no step can do.
type ShapeProjection struct {
	// Entities maps each entity type name to its property shapes.
	Entities map[string]EntityShape `json:"entities"`
	// Relations maps each relation type name to its shape.
	Relations map[string]RelationShape `json:"relations"`
	// Types maps each named custom (enum) type to its ordered value list.
	Types map[string][]string `json:"types"`
	// RelationScopes records that this projection carries RelationShape.Scope.
	// A projection recorded before Scope joined the shape decodes every
	// relation as identity-scoped, which is wrong for a content-scoped one, so
	// CompareShapes compares scopes only when both sides record them. Not
	// hashed: it describes the record's format, not the data.
	RelationScopes bool `json:"relation_scopes,omitempty"`
}

// EntityShape is the data-shape projection of one entity type.
type EntityShape struct {
	Properties map[string]PropertyShape `json:"properties"`

	// Faces are the type's declared content-state names, sorted. Part of the
	// shape because a face is a stored COORDINATE (entity.Entity.Face), so
	// renaming or removing one moves rows exactly as a property rename moves
	// values — and, before this, moved them with no change to the hash, so the
	// gate adopted silently and the rows were orphaned (TKT-O0A8FO).
	//
	// Sorted rather than declaration-ordered: unlike an enum's values, whose
	// order the operator can mean something by, faces are addressed by name and
	// their declaration order is not observable in stored data.
	Faces []string `json:"faces,omitempty"`
}

// PropertyShape is the data-shape projection of one property definition:
// the fields that determine whether a stored value conforms and how it would
// be coerced. Display labels, descriptions, uniqueness and attachment/scan
// config are omitted — they constrain writes or presentation, not the shape
// of values already stored.
type PropertyShape struct {
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	List     bool     `json:"list,omitempty"`
	Format   string   `json:"format,omitempty"`
	Values   []string `json:"values,omitempty"` // inline enum value list
	// Default is included even though it only affects future creates:
	// the generator offers backfill steps from it, and the classifier
	// tiers default-only changes additive (amendment A7).
	Default string `json:"default,omitempty"`
	// Computed changes affect already-materialized values and therefore take
	// part in shape identity even though bulk recomputation is operator-driven.
	Computed string `json:"computed,omitempty"`
	// Sequence is the declaration of a sequence property (TKT-YGCBXGR).
	// Stored numbers keep the format they were given.
	Sequence *SequenceDef `json:"sequence,omitempty"`
	// System is an external ref's system (TKT-SM20FG). Stored ids belong to
	// one system, so moving a property to another system re-means every
	// stored value: a needs-migration change.
	System string `json:"system,omitempty"`
	// Rows is the row shape of a rows property (TKT-0VGEGH3). A changed or
	// removed field, or a lower max, re-means stored rows.
	Rows *RowsShape `json:"rows,omitempty"`
}

// RowsShape is the data-shape projection of a [RowsDef].
type RowsShape struct {
	Max    int                      `json:"max"`
	Fields map[string]PropertyShape `json:"fields"`
}

// RelationShape is the data-shape projection of one relation type.
type RelationShape struct {
	From        []string `json:"from,omitempty"`
	To          []string `json:"to,omitempty"`
	Symmetric   bool     `json:"symmetric,omitempty"`
	MinOutgoing *int     `json:"min_outgoing,omitempty"`
	MaxOutgoing *int     `json:"max_outgoing,omitempty"`
	MinIncoming *int     `json:"min_incoming,omitempty"`
	MaxIncoming *int     `json:"max_incoming,omitempty"`
	Content     bool     `json:"content,omitempty"`
	// Scope is ScopeContent or empty. Both identity spellings project to
	// empty, so writing out `scope: identity` is not a shape change. A
	// stored edge's tail is a coordinate like an entity's face: a
	// content-scoped edge hangs from one face, an identity-scoped edge from
	// the entity. Scope is therefore part of the shape.
	Scope      RelationScope            `json:"scope,omitempty"`
	Properties map[string]PropertyShape `json:"properties,omitempty"`
}

// NewShapeProjection returns the data-shape projection of m.
// The result is deterministic: all output is keyed maps plus slices copied
// in declaration order, and the hash sorts every map key.
func NewShapeProjection(m *Metamodel) ShapeProjection {
	proj := ShapeProjection{
		Entities:  make(map[string]EntityShape, len(m.Entities)),
		Relations: make(map[string]RelationShape, len(m.Relations)),
		Types:     make(map[string][]string, len(m.Types)),

		RelationScopes: true,
	}
	for name, def := range m.Entities {
		es := EntityShape{
			Properties: make(map[string]PropertyShape, len(def.Properties)),
			Faces:      slices.Sorted(maps.Keys(def.Faces)),
		}
		for pname, pdef := range def.Properties {
			es.Properties[pname] = propertyShape(pdef)
		}
		proj.Entities[name] = es
	}
	for name, def := range m.Relations {
		rs := RelationShape{
			From:        append([]string(nil), def.From...),
			To:          append([]string(nil), def.To...),
			Symmetric:   def.Symmetric,
			MinOutgoing: cloneIntPtr(def.MinOutgoing),
			MaxOutgoing: cloneIntPtr(def.MaxOutgoing),
			MinIncoming: cloneIntPtr(def.MinIncoming),
			MaxIncoming: cloneIntPtr(def.MaxIncoming),
			Content:     def.Content,
		}
		if def.Scope.IsContent() {
			rs.Scope = ScopeContent
		}
		if len(def.Properties) > 0 {
			rs.Properties = make(map[string]PropertyShape, len(def.Properties))
			for pname, pdef := range def.Properties {
				rs.Properties[pname] = propertyShape(pdef)
			}
		}
		proj.Relations[name] = rs
	}
	for name, ct := range m.Types {
		if len(ct.Values) > 0 {
			proj.Types[name] = append([]string(nil), ct.Values...)
		} else {
			proj.Types[name] = nil
		}
	}
	return proj
}

func propertyShape(p PropertyDef) PropertyShape {
	ps := PropertyShape{
		Type:     p.Type,
		Required: p.Required,
		List:     p.List,
		Format:   p.Format,
		Default:  p.Default,
		Computed: p.Computed,
		System:   p.System,
	}
	if p.Sequence != nil {
		seq := p.Sequence.canonical()
		ps.Sequence = &seq
	}
	if len(p.Values) > 0 {
		ps.Values = append([]string(nil), p.Values...)
	}
	if p.Rows != nil {
		ps.Rows = &RowsShape{Max: p.Rows.Max, Fields: make(map[string]PropertyShape, len(p.Rows.Fields))}
		for name, fd := range p.Rows.Fields {
			ps.Rows.Fields[name] = propertyShape(fd)
		}
	}
	return ps
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Hash returns the content-address of the shape projection: a hex-encoded
// SHA-256 over a length-prefixed, key-sorted encoding of every field — the
// same writer discipline as RenderProjection.Hash and internal/canonical
// (length prefixes make the encoding unambiguous; sorted keys make it
// independent of map iteration order). The leading tag byte differs ('S'
// versus RenderProjection's 'P') so the two hash spaces can never collide
// even on structurally similar input.
func (p ShapeProjection) Hash() string {
	h := newProjectionHasher()
	h.tag('S')

	h.str("entities")
	h.count(len(p.Entities))
	for _, name := range slices.Sorted(maps.Keys(p.Entities)) {
		es := p.Entities[name]
		h.str(name)
		hashPropertyShapes(h, es.Properties)
		h.strList(es.Faces)
	}

	h.str("relations")
	h.count(len(p.Relations))
	for _, name := range slices.Sorted(maps.Keys(p.Relations)) {
		rs := p.Relations[name]
		h.str(name)
		h.strList(rs.From)
		h.strList(rs.To)
		h.boolean(rs.Symmetric)
		h.optInt(rs.MinOutgoing)
		h.optInt(rs.MaxOutgoing)
		h.optInt(rs.MinIncoming)
		h.optInt(rs.MaxIncoming)
		h.boolean(rs.Content)
		// Hashed only when content-scoped, so a schema without content-scoped
		// relations keeps the hash it had before Scope joined the shape. One
		// with them moves its hash once on upgrade; the gate then finds no
		// delta, because CompareShapes skips scopes against an older record,
		// and adopts silently. The
		// tag byte cannot be mistaken for the property count that follows,
		// whose first byte is zero.
		if rs.Scope.IsContent() {
			h.tag('C')
		}
		hashPropertyShapes(h, rs.Properties)
	}

	h.str("types")
	h.count(len(p.Types))
	for _, name := range slices.Sorted(maps.Keys(p.Types)) {
		h.str(name)
		h.strList(p.Types[name])
	}

	return h.sum()
}

func hashPropertyShapes(h *projectionHasher, props map[string]PropertyShape) {
	h.count(len(props))
	for _, pname := range slices.Sorted(maps.Keys(props)) {
		ps := props[pname]
		h.str(pname)
		h.str(ps.Type)
		h.boolean(ps.Required)
		h.boolean(ps.List)
		h.str(ps.Format)
		h.strList(ps.Values)
		h.str(ps.Default)
		h.str(ps.Computed)
		// Hashed only when set, so a schema without external refs keeps the
		// hash it had before System joined the shape. The tag byte cannot be
		// mistaken for what follows, whose first byte is a zero length byte.
		if ps.System != "" {
			h.tag('R')
			h.str(ps.System)
		}
		if ps.Sequence != nil {
			h.tag('Q')
			h.str(ps.Sequence.Format)
			h.str(ps.Sequence.Reset)
			h.str(ps.Sequence.TimeZone)
		}
		if ps.Rows != nil {
			h.tag('W')
			h.count(ps.Rows.Max)
			hashPropertyShapes(h, ps.Rows.Fields)
		}
	}
}

// optInt writes an optional int as a presence byte plus (when present) a
// fixed-width value, keeping absent and zero distinguishable.
func (w *projectionHasher) optInt(p *int) {
	if p == nil {
		w.boolean(false)
		return
	}
	w.boolean(true)
	w.count(*p)
}

// JSON returns the projection serialized as deterministic JSON, for embedding
// in migration files and the state.KV marker. Identity is [ShapeProjection.Hash] (a separate
// length-prefixed digest); this serialization is for storage and re-load.
func (p ShapeProjection) JSON() ([]byte, error) {
	return json.Marshal(p)
}

// ShapeProjectionFromJSON parses a projection previously serialized by
// [ShapeProjection.JSON] (from a migration file or the state marker).
func ShapeProjectionFromJSON(data []byte) (ShapeProjection, error) {
	var p ShapeProjection
	if err := json.Unmarshal(data, &p); err != nil {
		return ShapeProjection{}, err
	}
	return p, nil
}
