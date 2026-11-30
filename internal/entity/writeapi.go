package entity

import (
	"errors"
	"maps"
)

// This file holds the shared write-API vocabulary used by every
// caller that mutates the graph: options, result envelopes, and the
// soft-validation Warning struct. The types live in `entity` rather
// than `entitymanager` because they're consumed by code that has no
// reason to import the entitymanager package — autocascade scripts,
// dataentry handlers, mcp tools, lua bindings, cli helpers — and
// keeping them here keeps the write-API vocabulary in a layer every
// component can already see.

// Write refusals. The entity manager returns them; they live here so that
// a caller holding only a consumer-side writer interface can tell them
// apart without importing the manager.
var (
	// ErrHasRelations refuses a delete without cascade of an entity that
	// has incident relations.
	ErrHasRelations = errors.New("entity has relations; set cascade=true to delete")
	// ErrRelationAlreadyExists refuses a relation create whose (from,
	// type, to) tuple already exists.
	ErrRelationAlreadyExists = errors.New("relation already exists")
	// ErrCardinalityExceeded refuses a relation create that would give an
	// entity more edges of a relation than its `max_outgoing` or
	// `max_incoming` allows (TKT-65LVAK).
	ErrCardinalityExceeded = errors.New("relation cardinality exceeded")
)

// CreateOptions configure entity creation.
type CreateOptions struct {
	// ID is an optional explicit ID. If empty, the manager generates one.
	ID string
	// Prefix overrides the default ID prefix when the entity type declares
	// multiple via `id_prefixes`. Ignored when ID is set or when the entity
	// type uses manual IDs.
	Prefix string
	// Variant selects an entity template variant (empty = default).
	Variant string
	// Face is the content state to create, for a type that declares
	// `faces:`. Required for such a type and rejected for one without
	// (BUG-HC6I2T): a faced type stores no row at the zero coordinate, so
	// there is no default to fall back to and a silently-chosen face would
	// be a write to a row the caller did not name.
	//
	// The value is the face as declared in `faces:`, which IS its stored
	// coordinate. Callers resolve it from the address they were given; they
	// must never derive it from a world, because a world resolves through a
	// chain with a fallback and a write must name its target directly.
	Face Face
	// SkipAutomation suppresses on-create automations. Defaults to false.
	SkipAutomation bool
	// WriteExternalRefs permits setting `external_ref` properties. Only
	// operator-authored script writes set it; every interactive surface
	// leaves it false, so a create naming a ref is refused (TKT-SM20FG).
	WriteExternalRefs bool
}

// Warning is a non-blocking finding surfaced to the caller alongside
// a successful write per DEC-HWZHA — a state the storage layer
// tolerated but that an analyze tool would also flag. Code values are
// stable and match the corresponding `analyze_*` finding codes where
// applicable. Path is an RFC 6901 JSON Pointer to the offending field.
//
// Warnings are NOT errors. The write succeeded; the warning is
// advisory. Consumers should surface them non-blockingly (HTTP body,
// MCP result text, CLI stderr, Lua second return).
type Warning struct {
	Code   string `json:"code"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Direction is "outgoing" by default. When the warning was emitted
	// under an inverse body key in the unified PATCH, it's "incoming".
	// Lets UIs disambiguate same-edge warnings without parsing the
	// (free-form) JSON Pointer path. See TKT-GFQK.
	Direction string `json:"direction,omitempty"`
}

// CreateResult describes the outcome of a create, including automation
// side-effects.
type CreateResult struct {
	Entity             *Entity
	RelationsCreated   []*Relation
	EntitiesCreated    []*Entity
	AutomationWarnings []string
	AutomationErrors   []string
	// Warnings collects DEC-HWZHA soft validation findings on the
	// post-write entity. Nil when there are none. Sorted by Path for
	// stable client-facing ordering.
	Warnings []Warning `json:"warnings,omitempty"`
}

// UpdateResult describes the outcome of an update.
type UpdateResult struct {
	Entity             *Entity
	RelationsCreated   []*Relation
	EntitiesCreated    []*Entity
	AutomationWarnings []string
	AutomationErrors   []string
	// Warnings collects DEC-HWZHA soft validation findings on the
	// post-write entity. Nil when there are none. Sorted by Path for
	// stable client-facing ordering.
	Warnings []Warning `json:"warnings,omitempty"`
}

// DeleteResult describes entities and relations removed by a delete.
type DeleteResult struct {
	DeletedEntities  []*Entity
	DeletedRelations []*Relation
}

// RenameOptions configure entity renames.
type RenameOptions struct {
	// DryRun plans the rename without applying changes.
	DryRun bool
}

// RenameResult describes what was changed during a rename.
type RenameResult struct {
	OldID            string
	NewID            string
	RelationsUpdated int
	// MentionsRewritten lists the bodies whose mentions of OldID the store
	// rewrote to NewID. Only a store without retired ids rewrites text.
	MentionsRewritten []MentionRewrite
}

// MentionRewrite names one entity row whose body a rename rewrote.
type MentionRewrite struct {
	ID   string
	Type string
	Face Face
}

// RelationOptions configure relation creation and updates.
//
// CreateRelation: Properties is the initial property map. MetaUnset is
// ignored (no existing values to clear). If Content is non-nil, the body
// is set to *Content (including the empty string); if nil, the body is
// empty.
//
// UpdateRelation: Properties MERGES into the existing relation's
// properties (an Update with empty Properties does NOT clear existing
// keys — use MetaUnset for that). After the merge, MetaUnset removes
// the named keys. If Content is non-nil, the body is replaced with
// *Content (including the empty string clears the body); if nil, the
// existing body is left untouched.
//
// The pointer-vs-string distinction on Content is the only way to
// express "leave the body alone" vs "set the body to empty"; callers
// that want to clear must pass a pointer to "".
//
// UpdateRelation with Position moves the edge on its source's outgoing
// order side instead of writing values; the engine computes the order value
// (and densifies the side when it must) in the same transaction. A Position
// excludes Properties, MetaUnset and Content.
//
// Nil Position: accepted — the ordinary property update.
type RelationOptions struct {
	Properties map[string]any
	MetaUnset  []string
	Content    *string
	Position   *OrderPosition
	// ExpectedVersion, when non-empty, makes the update a compare-and-swap:
	// it applies only if the stored relation still has this version
	// (store.RelationVersionOf), otherwise it fails with a
	// *store.VersionConflictError and writes nothing. A move ignores it.
	ExpectedVersion string
}

// OrderPosition names where an edge moves among its siblings on one order
// side. Exactly one of Before, After and Step is set.
//
// On the outgoing side (Incoming false) the siblings are the source's
// edges of the type on the moved edge's own tail, and Before and After name
// a sibling by its TARGET id. On the incoming side the siblings are every
// edge of the type into the target, and Before and After name a sibling by
// its SOURCE address: a bare id names the source's first place in the
// order, `id@face` the edge from that face. Step moves one place up (-1) or
// down (1) in the full order, so a client showing one page of it needs no
// neighbor it cannot see.
//
// The move reads and writes only the siblings the caller can read: the
// write path drops every edge whose other endpoint (the source on the
// incoming side, the target on the outgoing one) the caller's read gate
// refuses. A step skips the others, the new value comes from readable
// neighbors, a densify renumbers only readable edges, and a Before or After
// naming an unreadable sibling fails as one naming no sibling. So a move
// neither reveals nor rewrites an edge the caller cannot see.
//
// Among, when not nil, narrows the siblings further, to the edges it names.
// Nil: accepted, and safe for a gated caller — every readable sibling.
type OrderPosition struct {
	Before   string
	After    string
	Step     int
	Incoming bool
	Among    []RelationKey
}

// Patch describes a TARGETED entity write: apply exactly these
// property changes and leave everything else alone. It is the entity-side
// analog of [RelationOptions] on the update path, and deliberately shares
// its vocabulary (Properties merges, MetaUnset removes, Content is a
// face tri-state).
//
// The contract that makes it worth having: **properties not named are
// preserved as-is, regardless of whether the caller could read them.** A
// caller who can see 3 of an entity's 10 properties can patch those 3
// without touching the other 7 — so forgetting a property yields a no-op,
// not an erasure. Contrast a whole-entity save, where every property the
// caller failed to supply is silently destroyed.
//
// Semantics:
//
//   - Properties MERGES into the stored entity's properties. An empty or
//     nil map changes nothing; it does NOT clear existing keys.
//   - MetaUnset removes the named keys and is applied AFTER the merge, so
//     a patch naming the same key in both ends with it removed. Unsetting
//     an absent key is a no-op, not an error.
//   - Content non-nil replaces the body with *Content (including the empty
//     string, which clears it); nil leaves the body untouched.
//
// The pointer-vs-string distinction on Content is the only way to express
// "leave the body alone" vs "set the body to empty" — same rationale as
// [RelationOptions.Content].
type Patch struct {
	Properties map[string]any
	MetaUnset  []string
	Content    *string

	// ExpectedVersion, when non-empty, makes the patch a COMPARE-AND-SWAP:
	// it applies only if the stored entity still matches the token the caller
	// last observed, and otherwise fails with a conflict the caller can
	// distinguish and retry on (TKT-34XS2R).
	//
	// The token is produced by the store (`store.VersionOf`) and is opaque
	// here. This field is deliberately a plain string rather than a
	// `store.EntityVersion`: `entity` is the domain package and must not
	// import `store`, which depends on it.
	//
	// Empty means "apply on top of whatever is stored". The manager still
	// writes it as a compare-and-swap against the row it merges into and
	// retries on a conflict, so a concurrent patch to another property is
	// never lost. ExpectedVersion adds the caller's own precondition: the
	// patch fails if the entity changed since the caller read it, which is
	// what a Content replacement computed from a base read, or an edit of
	// the same property, needs.
	ExpectedVersion string

	// WriteExternalRefs permits changing `external_ref` properties; see
	// [CreateOptions.WriteExternalRefs].
	WriteExternalRefs bool

	// Rows changes single rows of rows properties, keyed by property name
	// (TKT-U0M2FS1). The manager applies the ops, in order, to the value it
	// reads for each attempt, so two patches that change different rows
	// both land. A property named here may not also be named in Properties
	// or MetaUnset.
	Rows map[string][]RowOp
}

// RowOpKind names what a [RowOp] does.
type RowOpKind string

// The row operations.
const (
	// RowInsert adds Values as a new row before the row keyed Before, or at
	// the end when Before is empty. Key is optional; the manager picks one.
	RowInsert RowOpKind = "insert"
	// RowUpdate merges Values into the row keyed Key. A nil value removes
	// the cell; cells not named are kept.
	RowUpdate RowOpKind = "update"
	// RowRemove drops the row keyed Key.
	RowRemove RowOpKind = "remove"
)

// RowOp is one change to one row of a rows property. Values never names the
// reserved `key` cell; Key names the row.
type RowOp struct {
	Op     RowOpKind      `json:"op"`
	Key    string         `json:"key,omitempty"`
	Before string         `json:"before,omitempty"`
	Values map[string]any `json:"values,omitempty"`
}

// IsEmpty reports whether the patch would change nothing: no property
// upserts, no unsets, and no body replacement. Callers that treat a
// no-op patch specially (skipping the write entirely) can check this
// before dispatching.
func (p Patch) IsEmpty() bool {
	return len(p.Properties) == 0 && len(p.MetaUnset) == 0 && p.Content == nil && len(p.Rows) == 0
}

// Apply merges the patch into e, mutating it in place. Order is
// upserts-then-unset (see [Patch]); the body is replaced only when
// Content is non-nil.
//
// Values are assigned directly rather than through [Entity.SetString] so
// non-string property types (lists, numbers, bools) survive the round trip
// with their declared shape intact.
func (p Patch) Apply(e *Entity) {
	if e == nil {
		return
	}
	if len(p.Properties) > 0 && e.Properties == nil {
		e.Properties = make(map[string]any, len(p.Properties))
	}
	maps.Copy(e.Properties, p.Properties)
	for _, k := range p.MetaUnset {
		delete(e.Properties, k)
	}
	if p.Content != nil {
		e.Content = *p.Content
	}
}
