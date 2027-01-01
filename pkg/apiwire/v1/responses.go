package v1

import (
	"github.com/Sourcehaven-BV/rela/internal/actionproposal"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// Warning is the wire alias for a domain soft-validation warning, surfaced on
// mutation responses (DEC-HWZHA write-with-warnings).
type Warning = entity.Warning

// EntityLinks says where a client links for an entity. [Entity] embeds it, so
// its fields stay top-level on the wire.
type EntityLinks struct {
	// Self is the API address of the entity.
	Self string `json:"_self,omitempty"`
	// Owner names the entity this one is shown as part of, when it is owned
	// through an `owning:` relation (TKT-QO14GB). A client links to the
	// owner's page, anchored at this entity, instead of to its own page.
	// Set on detail views, list rows and search rows only; omitted
	// elsewhere and when there is no readable owner.
	Owner *EntityOwner `json:"_owner,omitempty"`
}

// Entity is the JSON representation of an entity for API v1.
//
// Conversion offers are part of the per-entity affordances the detail page
// needs, so they remain top-level alongside the other `_` metadata.
type Entity struct {
	EntityLinks
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"_title,omitempty"`
	EntityData
	Actions      map[string]bool     `json:"_actions,omitempty"`
	Inaccessible []InaccessibleField `json:"inaccessible,omitempty"`
	EditState
	Activity
	// Redacted names the properties withheld from `Properties` by
	// field-level ACL (`visible:`) on THIS response (DEC-T0XIWQ). It is the
	// field-level sibling of Inaccessible, which says the same thing
	// ("exists, value unreadable") for git-crypt-locked content.
	//
	// It exists because absence from `Properties` is ambiguous — a key can be
	// missing because it was redacted OR because it was never set — and a
	// WRITE surface has to tell those apart to know which inputs it may
	// offer. Read-out surfaces are happy to conflate them; an edit form is
	// not. Clients MUST NOT infer redaction from absence: consult this list.
	//
	// Disclosure boundary: this leaks property NAMES, never VALUES. That is
	// not a new disclosure — the metamodel endpoint already serves the
	// declared property names per type, and `visible:` redaction is defined
	// as hiding values only, making no claim to conceal which properties
	// exist. Row-level ACL is unaffected: whether an ENTITY exists remains a
	// genuine secret, and this list only ever rides a response the caller was
	// already authorized to read.
	//
	// Same face / closed-world semantics as FieldAffordances: present
	// (possibly empty) on per-entity responses — `[]` meaning "evaluated,
	// nothing redacted" — and nil on list rows and other non-per-entity
	// shapes, which carry no write affordances. Names are sorted for a
	// deterministic wire.
	Redacted *[]string `json:"_redacted,omitempty"`
	// Attachments maps a `file`-type property name to the LIST of files
	// currently attached to it (a property may hold several when its
	// metamodel `max` > 1). The value is always an array — even a
	// single-attachment property reports a 1-element list — matching how
	// rela's `list:` properties and `_relations` are always arrays. Only
	// properties that actually carry a file appear. Same face /
	// closed-world semantics as FieldAffordances: present (possibly empty)
	// on every per-entity response (GET, PATCH, POST create, clone — the
	// ones that run serializeEntityForWire), nil on list rows and other
	// non-per-entity shapes. The SPA's file widget reads this to render the
	// download links / previews instead of the raw stored path string(s).
	Attachments *map[string][]Attachment `json:"_attachments,omitempty"`
	// World carries the PROVENANCE of the face in this response: which world
	// resolved it, which coordinate it was stored at, and which resolution
	// rule chose it (TKT-WRLDAPI item 2).
	//
	// It exists because the bytes alone do not say. Under a world with a
	// fallback chain, "the Dutch face" and "the English face, because no
	// Dutch face exists" arrive byte-identically — same id, same type, same
	// shape — and a client rendering a publication badge, offering a
	// translate affordance, or deciding whether an edit is safe has to tell
	// them apart. Re-deriving it client-side would require the chain, the
	// per-type overrides and the fallback policy, which is a second
	// implementation of the semantics that decide which face a reader sees.
	//
	// Present on the single-entity GET ONLY — deliberately NOT on every
	// per-entity response the way FieldAffordances is. The distinction is
	// worth stating because a client will otherwise look for it on a PATCH:
	//
	//   - Writes are refused a `?world=` outright (worlds are read-only on
	//     this API; a write names its face by id instead), so a create /
	//     update / clone response answers for the face that was addressed
	//     and never for a world — a provenance block would be noise.
	//   - A history snapshot is rebuilt from a stored version and carries no
	//     face, so labeling it would state a coordinate the code cannot
	//     back — the "affordance map that lies" failure, one layer down.
	//   - Views, attachments and restore are not world-capable routes.
	//
	// The single-entity GET is the only response whose face is the
	// store's actual answer to a world query, which is why it is the only
	// one that carries this.
	World *EntityWorld `json:"_world,omitempty"`
	// Transitions maps a state-machine-typed property name to the LIST of its
	// outgoing transitions resolved for the requesting principal on this entity
	// (TKT-3G93B8): each carries the target value, an optional action label,
	// the guard permission (if any), whether the principal may perform it right
	// now, and — when not — which gate blocked it. Only properties whose type is
	// a state machine appear; a plain enum field has no entry, and the SPA falls
	// back to the ordinary enum control. Same face / closed-world semantics as
	// FieldAffordances: present (possibly empty) on every per-entity response
	// (GET / PATCH / POST create / clone) when the resolver can answer
	// transitions, nil on list rows and when no state machines are wired. It is a
	// UI hint, never authorization — the write path re-enforces every transition.
	Transitions *map[string][]Transition `json:"_transitions,omitempty"`
	// Mentions resolves the entity-ID code spans in `Content` to their
	// titles, so an EDIT surface can render them the way the read surface
	// already does. Same map shape and same semantics as
	// [ViewResponse.Mentions], produced by the same collectMentions call:
	// the two must not diverge, because a title that appears in the editor
	// and not in the rendered view (or the reverse) is a bug the user sees.
	//
	// It rides the single-entity GET only. A list row carries no content to
	// scan, and a write response is not a surface that renders references.
	//
	// Per-principal, like every mention map: an entity the caller may not
	// read has NO entry here (the code span stays plain), and one whose
	// display title is redacted arrives with `inaccessible` set and its ID
	// as the title. Deriving a title any other way would defeat the read
	// gate — see BUG-R9EHKV.
	Mentions map[string]Mention `json:"mentions,omitempty"`
	EntityAlternatives
	// Warnings lists soft-condition findings surfaced by the write
	// path. Populated only by mutation responses (PATCH); read paths
	// leave it nil. Each warning has a stable `code`, an RFC 6901
	// JSON Pointer `path`, and a human-readable `detail`.
	Warnings []Warning `json:"warnings,omitempty"`
}

// EntityData groups the stored content of an entity: its property values, its
// body, and its related entities. [Entity] embeds it, so its fields stay
// top-level on the wire.
type EntityData struct {
	Properties map[string]any      `json:"properties"`
	Content    string              `json:"content,omitempty"`
	Relations  map[string][]string `json:"relations,omitempty"`
	Included   map[string]Entity   `json:"included,omitempty"`
}

// EntityAlternatives groups what else the entity can be: the copies and type
// conversions a user may make of it, and its other faces. [Entity] embeds it,
// so its fields stay top-level on the wire.
type EntityAlternatives struct {
	// Copies lists the declared copy definitions available FROM this entity's
	// current face — the promote / translate affordances (RULING 9). See
	// [CopyOffer] for the per-entry contract (a UI hint, never a boundary).
	//
	// It rides the entity response alongside [Entity.Actions] because that is
	// how every other affordance in this app is delivered: computed at read
	// time from data the client already fetched, rather than requiring a
	// second request keyed on (type, face, id). An earlier revision shipped
	// a `GET /_copies` list endpoint; it was removed for exactly that reason.
	//
	// Same pointer semantics as FieldAffordances: present (possibly empty) on
	// per-entity responses, nil on list rows — and nil when the server has no
	// copy capability wired at all, so a wiring gap never reads as "this face
	// declares no copies".
	Copies *[]CopyOffer `json:"_copies,omitempty"`
	// Conversions are operator-declared type changes. Allowed is advisory;
	// the conversion endpoint rechecks the dedicated convert ACL.
	Conversions *[]ConversionOffer `json:"_conversions,omitempty"`
	// Faces lists the OTHER content states this entity actually has, so a
	// draft can link to its published face and vice versa.
	//
	// Existence only — no readability flag. Whether a principal may read a
	// world is a GLOBAL, role-level grant (acl.Request.PermitsWorld takes a
	// world name and nothing else), already served by `/_schema`.worlds; a
	// per-face flag here would re-answer a question the client has already
	// asked once for the whole session.
	//
	// The CURRENT face is excluded: this answers "where else can I go", and
	// the face you are on is not somewhere else.
	//
	// Face names are operator-authored config and public. WHICH faces a
	// given entity has is DATA, so this rides the entity's own read gate —
	// it appears only on a response the caller was already cleared to read.
	// Do not add a bulk endpoint that answers it outside that gate.
	//
	// Same face / closed-world semantics as the other affordance maps:
	// present (possibly empty) on per-entity responses, nil on list rows.
	Faces *[]Face `json:"_faces,omitempty"`
}

// Activity groups what people are doing around an entity, computed per
// request: its comment count, its lease and its busy channels. It is
// embedded in [Entity], so its fields stay top-level on the wire.
type Activity struct {
	// CommentCount is the number of comments on this row's face, present only
	// when the list request asked for it (`?comment_counts=1`), commenting is
	// enabled for the type, and the principal holds `comment:read` across the
	// project. Absent means "not served", never zero comments; zero is 0.
	CommentCount *int `json:"_comment_count,omitempty"`
	// Lease is the live advisory lease on the entity. It is set only on the
	// single-entity GET and on list rows, after the read gate, and is absent
	// when nobody holds the entity.
	Lease *EntityLease `json:"_lease,omitempty"`
	// Busy lists the row's busy channels of the type the list request named
	// (`?busy=<channel type>`): channels whose session is in a state with
	// status working, which the caller may read. Nil is absent ("not
	// served"); an empty slice is `[]` ("none busy that you may see").
	Busy []BusyChannel `json:"_busy,omitzero"`
	// Group is the id of the computed group (TKT-QS024L0) the row falls in,
	// set on list rows when the request names a list whose group_by is
	// computed. Empty means the row matched no group.
	Group string `json:"_group,omitempty"`
	// Updated is when the row last changed, in RFC 3339, set on the
	// per-entity responses only. It is absent when any property of the row
	// is hidden from or inaccessible to the caller, because the time says
	// when any field changed, a hidden one included; and absent when the
	// backend keeps no time.
	Updated string `json:"_updated,omitempty"`
}

// BusyChannel is one busy channel of a list row. Since is when the session
// entered its state, in RFC 3339; a client computes the time in the state
// from it.
type BusyChannel struct {
	Type      string `json:"type"`
	TypeLabel string `json:"type_label,omitempty"`
	Name      string `json:"name,omitempty"`
	State     string `json:"state"`
	Label     string `json:"label,omitempty"`
	Since     string `json:"since"`
}

// EditState groups the per-entity fields an edit surface needs and a read
// surface ignores. It is embedded in [Entity], so its fields serialize flat
// beside the others. An edit-only field belongs here, not on Entity.
type EditState struct {
	// FieldAffordances carries per-field write affordances on per-entity
	// GET responses. Sparse: only fields whose verdict deviates from the
	// permissive default appear. Hidden fields are omitted from
	// `Properties` AND from this map entirely. Pointer semantics
	// distinguish "absent on the wire" (nil pointer; list / mutation
	// responses) from "present and empty" (`{}`; per-entity GET with no
	// deviations under nop resolver — closed-world signal matching the
	// `_actions` precedent).
	FieldAffordances *map[string]FieldAffordance `json:"_fields,omitempty"`
	// RelationAffordances carries per-relation-type affordances on
	// per-entity GET responses. Same face / closed-world semantics
	// as FieldAffordances.
	RelationAffordances *map[string]RelationAffordance `json:"_relations,omitempty"`
	// Versions carries one opaque token per visible field, so an autosave can
	// state which value it last saw (TKT-2VDVHF). The client echoes a token in
	// [Preconditions]; the server recomputes it from the stored row and
	// answers 412 when they differ. Tokens exist only for fields the caller
	// can read: a redacted property has no token, because a token of a hidden
	// value would let a caller test guesses against it. Present on the
	// single-entity GET and PATCH responses, on a view's entry and on list
	// rows (TKT-JOD7Y24), nil elsewhere.
	Versions *FieldVersions `json:"_versions,omitempty"`
	// TaskItemConversions lists the recipes that turn a task item in this
	// entity's body into a new linked entity. Allowed is advisory; the
	// endpoint checks again. Present on per-entity responses when the
	// capability is wired, nil on list rows.
	TaskItemConversions *[]TaskItemConversionOffer `json:"_task_item_conversions,omitempty"`
}

// FieldVersions holds one version token per field of an entity. A token is
// opaque: clients compare it for equality and echo it back, nothing else.
type FieldVersions struct {
	Properties map[string]string `json:"properties"`
	// Content is empty on a list row served without its body.
	Content string `json:"content,omitempty"`
	// Relations covers the entity's visible outgoing edges on its face as one
	// set, because a PATCH replaces relation lists rather than single edges.
	// Empty on a view's entry and a list row, whose edges are not the set a PATCH checks.
	Relations string `json:"relations,omitempty"`
}

// RelationCreated answers a per-edge relation POST. Meta is the caller's view
// of the edge's meta. Warnings name the soft meta conditions at /meta/<key>.
// RelationsVersion is the path entity's _versions.relations after the write,
// for a following PATCH's preconditions.relations. It covers outgoing edges,
// so an incoming create leaves it unchanged, and it is empty when it could not
// be read. An outgoing edge's own ETag is in the ETag header.
type RelationCreated struct {
	From             string         `json:"from"`
	Type             string         `json:"type"`
	To               string         `json:"to"`
	Meta             map[string]any `json:"meta,omitempty"`
	Warnings         []Warning      `json:"warnings,omitempty"`
	RelationsVersion string         `json:"relations_version,omitempty"`
}

// Preconditions names, per field a PATCH writes, the version token the client
// based its edit on. A field the PATCH does not write may not appear. Absent
// fields are unchecked, so a PATCH without preconditions behaves as before.
type Preconditions struct {
	Properties map[string]string `json:"properties,omitempty"`
	Content    *string           `json:"content,omitempty"`
	Relations  *string           `json:"relations,omitempty"`
}

// FieldConflicts lists the preconditions that failed, per field.
type FieldConflicts struct {
	Properties map[string]Conflict `json:"properties,omitempty"`
	Content    *Conflict           `json:"content,omitempty"`
	Relations  *Conflict           `json:"relations,omitempty"`
}

// Conflict is one failed precondition: the token the client sent and the
// token of the stored value.
type Conflict struct {
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// FieldAffordance describes per-field write / option affordances on
// the wire. Sparse: `Writable` is nil when the default (writable)
// holds; `Options` lists only the false entries (allowed options are
// implicit via the metamodel). See the closed-world contract in
// docs/data-entry/api-reference.md.
type FieldAffordance struct {
	Writable *bool           `json:"writable,omitempty"`
	Options  map[string]bool `json:"options,omitempty"`
}

// RelationAffordance describes per-relation-type affordances on the
// wire. Sparse: `Creatable` and `Removable` are nil when the default
// (true) holds. `Fields` lists meta-field writability overrides, also
// sparse.
type RelationAffordance struct {
	Creatable *bool                      `json:"creatable,omitempty"`
	Removable *bool                      `json:"removable,omitempty"`
	Fields    map[string]FieldAffordance `json:"fields,omitempty"`
}

// Transition is one resolved outgoing move of a state-machine-typed property
// on a per-entity response (TKT-3G93B8). It is the wire projection of
// transitions.TransitionVerdict.
//
// To is the target value. Label is optional display text for the MOVE (the
// action, e.g. "Start progress"); when empty the SPA falls back to the target
// value's display label. Guard is the ACL permission the move requires (empty
// when unguarded). Allowed reports whether the requesting principal may perform
// it now (guard held, precondition met and the field writable). Reason names
// the blocking gate when Allowed is false ("guard", "precondition" or
// "read-only"); empty when Allowed is true. The SPA shows only Allowed
// transitions, so Reason is advisory (tooltip/CLI), not a rendering gate.
type Transition struct {
	To      string `json:"to"`
	Label   string `json:"label,omitempty"`
	Guard   string `json:"guard,omitempty"`
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

// Attachment describes one file attached to a `file`-type property, as
// surfaced on a per-entity GET response. ID is the file's identifier
// within the property (its normalized file name) — used to build the
// per-file download/delete URL. Href is the download URL for the bytes (an
// ACL-gated endpoint that inherits the owning entity's read permission).
// ContentType is inferred from the filename — the store does not persist
// it on every backend. SHA256 is the lowercase hex SHA-256 of the stored
// bytes; it is omitted only when the backend could not read them.
type Attachment struct {
	ID          string `json:"id"`
	FileName    string `json:"filename"`
	Size        int64  `json:"size"`
	ContentType string `json:"contentType"`
	SHA256      string `json:"sha256,omitempty"`
	Href        string `json:"href"`
}

// InaccessibleField describes a property that is known to exist but
// whose value is unreadable by the holder of the entity (e.g. the file
// is git-crypt encrypted and the key is not present locally).
type InaccessibleField struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// EntityWorld is the provenance of a resolved face — see [Entity.World] for
// why a client needs it.
//
// It describes the RESOLUTION that produced this response, never the entity's
// other faces. A client learns which coordinate it is looking at; it learns
// nothing about which coordinates exist for this id. That distinction is the
// existence oracle the read gate closes, and this shape stays on the safe
// side of it deliberately.
type EntityWorld struct {
	// Name is the world this response was resolved in — `default` for the
	// implicit total world. Matches a key of [Schema.Worlds].
	Name string `json:"name"`
	// Face is the coordinate the served state was stored at. EMPTY means
	// the default state, which is not the same claim as "the default world":
	// a fallback under `otherwise: default` also serves the default state.
	// Via is what separates those, which is why Face alone is not enough.
	Face string `json:"face"`
	// Via names the resolution rule that chose this face:
	//
	//   - "unscoped"         — this world applies no per-type resolution, so
	//                          the entity contributes its default state.
	//                          Covers BOTH a type that declares no content
	//                          states and the total default world, which
	//                          resolves everything this way — the default
	//                          world is exactly "no resolution applied", and
	//                          worldreader.Rule reports it identically.
	//   - "chain"            — a coordinate the world SELECTS exists; this is
	//                          the face the world asked for.
	//   - "fallback-default" — no selected coordinate exists, and the world's
	//                          `otherwise: default` stood the default state
	//                          in. The reader is seeing a substitute.
	//
	// The third value is the load-bearing one: it is the difference between
	// "published" and "not published, showing you the draft".
	//
	// There is deliberately no "excluded" value. A world that excludes an
	// entity produces no response to carry provenance on — it is a 404,
	// indistinguishable from a genuine miss, because existence in a world IS
	// the publication bit.
	//
	// Via alone does NOT tell a reader whether they got the world's FIRST
	// choice — see [EntityWorld.ChainPosition], which is the field for that.
	Via string `json:"via"`

	// ChainPosition is the 0-based index, within the world's candidate chain
	// for this entity type, of the coordinate actually served. It is present
	// only when Via is "chain"; the other rules did not resolve through the
	// chain at all.
	//
	// # Why Via is not enough on its own
	//
	// "chain" means SOME coordinate the world selects exists — never which.
	// Under `select: [published, draft]` a genuine published hit and a
	// fallback to the draft both report "chain" identically, so a reader
	// shown draft bytes under a `published` world had no way to know. That
	// was the leak content states exist to prevent, reported on a live demo:
	// the page said "read-only" and offered "Go to draft" while already
	// showing the draft.
	//
	// Position 0 is the world's first choice — what it asked for. Any
	// position > 0 is a WITHIN-CHAIN FALLBACK: a later candidate stood in
	// because every earlier one is absent. That is a substitute exactly as
	// "fallback-default" is, and clients must label it as one.
	//
	// # Why a position and not a boolean
	//
	// A chain is a ranked preference, not a pair. `select: [nl, en, de]`
	// serving `de` is a different statement from serving `en`, and the
	// operator vocabulary a UI needs ("showing German, no Dutch or English
	// available") needs the rank, not just "not first". A boolean would have
	// to be widened the first time a chain has three entries.
	//
	// It is a pointer so that ABSENT and 0 stay distinguishable: 0 is the
	// strongest claim this field makes (the world got exactly what it asked
	// for), and a plain int would make every non-chain rule report it by
	// default. Omitted from the wire when nil.
	ChainPosition *int `json:"chain_position,omitempty"`
}

// EntityOwner is the owner an [Entity] is shown as part of. Title is the
// owner's title as this principal may read it.
type EntityOwner struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Relation string `json:"relation"`
}

// ListResponse is the response for listing entities.
type ListResponse struct {
	Data    []Entity        `json:"data"`
	Meta    ListMeta        `json:"meta"`
	Actions map[string]bool `json:"_actions,omitempty"`
}

// LinkListResponse is a collection response whose rows may carry a
// relation-context answer: always the shape of `/_search`, and the shape of
// `GET /{plural}` when that request names a relation context. Otherwise it
// matches [ListResponse].
type LinkListResponse struct {
	Data     []LinkRow         `json:"data"`
	Meta     ListMeta          `json:"meta"`
	Included map[string]Entity `json:"included,omitempty"`
	Actions  map[string]bool   `json:"_actions,omitempty"`
}

// LinkRow is one row of a [LinkListResponse].
//
// Linkable is present only when the request named a relation context
// (`relation` and `direction=incoming`). It answers whether the principal
// may create that relation from this row's face to the entity being edited,
// computed by the gates the write runs. It is a hint; the write
// re-authorizes. Nil on a request without relation context.
type LinkRow struct {
	Entity
	Linkable *bool `json:"linkable,omitempty"`
}

// ListMeta contains pagination metadata.
type ListMeta struct {
	Total   int  `json:"total"`
	Page    int  `json:"page"`
	PerPage int  `json:"per_page"`
	HasMore bool `json:"has_more"`
	// Capped says a free-text /_search matched more hits than its
	// relevance cap of 1000: Total counts the hits within the cap, and no
	// page reaches the rest. Only /_search sets it.
	Capped bool `json:"capped,omitempty"`
	// RelationOrder is set when the rows are shown in relation order.
	//
	// Nil: the rows follow the request's sort, or no sort at all.
	RelationOrder *RelationOrder `json:"relation_order,omitempty"`
	// ManualOrder says the rows are in the caller's own order of a list
	// with `order: manual` (TKT-AVNEX5T), so the reader may drag them.
	ManualOrder bool `json:"manual_order,omitempty"`
	// SortIgnored names the properties of a named query's own sort that are
	// hidden from the caller. The rows are then in order of their id. A sort
	// the request asks for is refused instead.
	SortIgnored []string `json:"sort_ignored,omitempty"`
	// Groups is set on a grouped read (`group_by`): one entry per group in
	// group order, each with its total and the ids of its first rows, which
	// Data holds in the same order. Total is then the sum of the group
	// totals, and HasMore says that some group has more rows than it lists.
	Groups []ListGroup `json:"groups,omitempty"`
	// GroupsTruncated says more groups matched than a grouped read returns;
	// Total then leaves out the rows of the groups it does not return.
	GroupsTruncated bool `json:"groups_truncated,omitempty"`
	// GroupsPartial says that the group property of a grouped search count
	// was hidden from the principal on some rows. Those rows count in Total
	// but in no group.
	GroupsPartial bool `json:"groups_partial,omitempty"`
}

// ListGroup is one group of a grouped list read. Key maps each `group_by`
// property to the group's value, null for rows without the property.
type ListGroup struct {
	Key   map[string]*string `json:"key"`
	Total int                `json:"total"`
	IDs   []string           `json:"ids"`
	// Summaries holds one entry per `summary` the request asked for, in
	// request order, computed over every row of the group the principal
	// reads, not only the rows IDs lists.
	Summaries []GroupSummary `json:"summaries,omitempty"`
}

// GroupSummary is one aggregate over the rows of a group, such as the sum of
// their amounts. Value is the aggregate as text: a count or a sum is a
// number written plainly, such as "12" or "14.50", an average is decimal
// text, and a min or max is the property's own value. Value is empty when no
// row has one. Partial is true when the property was hidden from the
// principal on at least one row of the group; those rows are left out of the
// value.
type GroupSummary struct {
	Function string `json:"function"`
	Property string `json:"property,omitempty"`
	Value    string `json:"value,omitempty"`
	Partial  bool   `json:"partial,omitempty"`
}

// RelationOrder says that a collection lists the peers of one anchor's
// edges over one relation, in the order those edges hold on one side of the
// anchor: the targets in `_order_out` order, or, when Direction is
// "incoming", the sources in `_order_in` order. Movable reports whether this
// principal may move them: a relation PATCH with a `position` body on
// /{plural of AnchorType}/{Anchor}/relations/{Relation}/{row}, with
// `direction: "incoming"` on the incoming side.
//
// Addresses, on the incoming side, maps a row id to the address that names
// the row in that PATCH, in the path and in `before`/`after`: `id@face` when
// the row's place comes from an edge on that face of the source. A row
// absent from it is named by its id.
type RelationOrder struct {
	Relation   string `json:"relation"`
	Anchor     string `json:"anchor"`
	AnchorType string `json:"anchor_type"`
	Movable    bool   `json:"movable"`
	// Direction is "incoming" on the incoming side, and absent on the
	// outgoing side.
	Direction string            `json:"direction,omitempty"`
	Addresses map[string]string `json:"addresses,omitempty"`
}

// Schema is the JSON representation of the metamodel.
type Schema struct {
	Entities  map[string]EntityType   `json:"entities"`
	Relations map[string]RelationType `json:"relations"`
	Types     map[string]CustomType   `json:"types,omitempty"`
	// Worlds enumerates the declared worlds a client may pass to `?world=`,
	// keyed by world name, plus the implicit `default` world (TKT-WRLDAPI).
	//
	// Present even for a project declaring no `worlds:` block, where it holds
	// the single `default` entry: a client needs to distinguish "this server
	// has no other worlds" from "this server is too old to tell me", and an
	// omitted key cannot say the first.
	Worlds map[string]World `json:"worlds,omitempty"`
	// WorldOrder lists the declared worlds in schema.yaml order, which a JSON
	// object cannot carry. A world switcher lists them in this order. Absent
	// when the schema declares no worlds.
	WorldOrder []string `json:"world_order,omitempty"`
	// Capabilities lists what this deployment's storage supports. Always
	// present.
	Capabilities Capabilities `json:"capabilities"`
	// Abstract lists the schema's abstract types, keyed by name. An abstract
	// type is a shared shape that stores no entities; each concrete type
	// whose `extends` names it is a variant. rela itself expands abstract
	// names at load, so this is for integrators that want to treat the
	// variants as one kind. Absent when the schema declares none.
	Abstract map[string]AbstractType `json:"abstract,omitempty"`
}

// AbstractType is the JSON representation of an abstract entity type: the
// shape its variants share, and the variants themselves.
type AbstractType struct {
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	// Variants lists the concrete types that extend this one, sorted. Each
	// appears in [Schema.Entities] with `extends` set to this type's name.
	Variants []string `json:"variants"`
	// Properties are the properties every variant inherits.
	Properties map[string]PropertyDef `json:"properties"`
}

// Capabilities lists optional API surfaces whose availability depends on
// the deployment, decided once when the server is wired.
type Capabilities struct {
	// AtomicBatch reports that POST /api/v1/_batch is served: the store
	// rolls a failed transaction back. False on the markdown-file and
	// memory stores, where that endpoint answers 501.
	AtomicBatch bool `json:"atomic_batch"`
	// AsOf reports that reads take `?as_of=<RFC 3339 instant>` and answer
	// with the state at that instant. False on the markdown-file and memory
	// stores, which keep no version history and answer such a read with 501.
	AsOf bool `json:"as_of"`
	// Git reports that the server keeps the project in git and serves
	// GET /api/v1/_git/status with a status. False on a deployment without
	// git, such as a database backend, where the SPA then skips the call.
	Git bool `json:"git"`
	// Flows reports that the project declares flows and serves the routes
	// under /api/v1/_flows. False on a project without flows.yaml, where
	// those routes answer 404 and the SPA then skips them.
	Flows bool `json:"flows"`
}

// World is the JSON representation of one declared world — a named
// resolution function picking at most one content state per entity (design
// doc §4.1).
//
// # The declared set is NOT filtered per principal
//
// Every world the schema declares appears here for every caller. World names
// are operator-authored config living in `schema.yaml`, routinely a public
// repo, so their contents are already disclosed and AGENTS.md is explicit
// that code must not contort to conceal a config name. What IS per-principal
// is [World.Readable] — which says whether this caller may SELECT the world,
// never whether it exists.
//
// The distinction is load-bearing: what a world CONTAINS is secret (a denied
// world serves an empty result, never a 403, precisely so it cannot be told
// apart from a world holding nothing), while the fact that the operator
// declared a world named `published` is not.
//
// This carries no per-ENTITY information. Which faces a given entity has is
// exactly the existence oracle the read gate closes, and nothing here
// narrows it: a type's declared coordinates ([EntityType.Faces]) say what
// the schema permits, never what any row holds.
// Note the field set is deliberately incomplete: a world's `edits:` key
// (which state edits made from it land in) is NOT surfaced. It is a
// write-side concept, and the affordance a client actually needs — "which
// faces can I create from here" — is a separate gated query over the
// declared copy definitions (Ruling 9), not something derivable from a world.
type World struct {
	// Select is the ordered candidate chain: the first coordinate that
	// EXISTS for an entity is the face served. Empty for the default world,
	// which resolves every entity to its default state by construction.
	Select []string `json:"select,omitempty"`
	// Overrides replaces Select for the named entity types, keyed by type.
	Overrides map[string][]string `json:"overrides,omitempty"`
	// Otherwise is the rule-3 policy for a type that declares faces but
	// none this world selects: `exclude` (contributes nothing) or `default`
	// (falls back to the type's default state). Empty for the default world,
	// which never reaches rule 3.
	Otherwise string `json:"otherwise,omitempty"`
	// PrimaryFor names the faces this world is the canonical home of — the
	// operator's tie-break when several worlds head the same face for a type
	// (TKT-MFVH03). Absent for every unambiguous schema, which is all of them
	// until a second world leads a face someone already leads.
	//
	// A client resolving "which world serves this face" infers it from the
	// chains and consults this only to break a tie. It cannot CONTRADICT the
	// chains — the server refuses such a schema at load — so a client may
	// trust that a claimed face is one this world actually heads.
	//
	// Config, not data: like Select and Banner, this is operator-authored and
	// public, served identically to every principal.
	PrimaryFor []string `json:"primary_for,omitempty"`
	// Label is the operator's display name for this world, shown in the
	// world switcher and substituted for `{world}` in Messages. Empty means
	// the client shows the declared name. Mirrors metamodel.WorldDef.Label.
	Label string `json:"label,omitempty"`
	// Hidden asks a client to leave this world out of its world switcher.
	// Presentation only: the world is still selectable with `?world=`, and
	// Readable still says whether this caller may select it. Never true on
	// the default world (refused at load).
	Hidden bool `json:"hidden,omitempty"`
	// Banner is operator-authored text announcing this world to a reader
	// ("DRAFT — not in force"). Empty means announce nothing — a language
	// world needs no banner, an editorial one does.
	//
	// Display-only, and it gates ONLY the announcement: a non-default world
	// is read-only on this API regardless, so the read-only note and the way
	// back to the default face are not suppressible by config.
	//
	// Config, not data: world names and their banners are operator-authored
	// and public, so this is served identically to every principal.
	Banner string `json:"banner,omitempty"`
	// Messages is the operator's wording for what this world changes on a
	// screen (TKT-5SZG2L). Each entry is optional and an absent one renders
	// nothing: the web app has no sentence of its own for any of them.
	// Placeholders `{face}`, `{world}` and `{title}` are substituted by the
	// client. Mirrors metamodel.WorldMessages.
	Messages *WorldMessages `json:"messages,omitempty"`
	// OnAbsent is the behavior for an entity with no face in this world.
	// Mirrors metamodel.WorldOnAbsent.
	OnAbsent *WorldOnAbsent `json:"on_absent,omitempty"`
	// Create is the face a create issued from this world lands on
	// (`worlds.<name>.create`). Empty when the world declares none; a create
	// form on a faced type then asks for a face.
	Create string `json:"create,omitempty"`
	// Readable reports whether THIS caller may select the world via
	// `?world=`. False means a request naming it is served an empty result
	// rather than a 403 — so a client that respects this flag shows the user
	// an honest selector instead of a world that silently returns nothing.
	//
	// A UI hint, never a boundary: the server re-checks the grant on every
	// request (`resolveWorld`), so a client ignoring this learns nothing it
	// could not learn by asking.
	//
	// NO omitempty, unlike Default below, and the asymmetry is deliberate:
	// `false` is the load-bearing answer here — it is precisely what a
	// selector needs — and an omitted key would be indistinguishable from a
	// server too old to compute it. `default: false`, by contrast, is noise
	// on every declared world.
	Readable bool `json:"readable"`
	// Default marks the default world: schema.yaml's `default_world:`, else
	// the first declared world, else the generated `default` world. A
	// request that names no world reads in it, and it is always selectable.
	// Spelled as a flag so a selector can label it without knowing the
	// name.
	Default bool `json:"default,omitempty"`
}

// EntityType is the JSON representation of an entity type.
type EntityType struct {
	Label string `json:"label"`
	// LabelPlural is the schema's `label_plural:`, the plural display name
	// ("People"). Absent when the schema sets none: the SPA then uses a
	// wording without the type rather than a guessed plural such as
	// "Persons".
	LabelPlural string `json:"label_plural,omitempty"`
	Plural      string `json:"plural"`
	Description string `json:"description,omitempty"`
	// Notice is the schema's `notice:`, the operator's sentence about every
	// entity of the type ("This type is deprecated; use X instead."). Plain
	// text on one line. A client shows it on the entity's page, before the
	// face notes, and on its create and edit forms. Absent when unset.
	Notice     string                 `json:"notice,omitempty"`
	Primary    string                 `json:"primary,omitempty"`
	IDType     string                 `json:"id_type,omitempty"`
	IDPrefix   string                 `json:"id_prefix,omitempty"`
	IDPrefixes []string               `json:"id_prefixes,omitempty"`
	Properties map[string]PropertyDef `json:"properties"`
	// Faces declares this type's content-state coordinates, keyed by
	// coordinate name ("draft", "published", "en", "nl"). ABSENT for the
	// common case of a type with no content states, which contributes its
	// single default state to every world.
	//
	// This is SCHEMA, not data: it says which coordinates the operator
	// declared for the type, never which faces any particular entity holds.
	// Two entities of the same type report identical faces whether one has
	// a published face and the other does not.
	//
	// DO NOT add the per-entity variant here — "which faces does THIS id
	// have" is the existence oracle the row gate exists to close, since
	// existence in a world IS the publication bit. An "other faces" indicator
	// is a real product need (Ruling 9 item 8), but it has to omit faces the
	// viewer may not read, which makes it a gated per-entity query rather
	// than a field on the type's schema.
	Faces map[string]FaceDef `json:"faces,omitempty"`

	// Commentable reports that this type accepts comments (TKT-FIO205), so the
	// SPA knows whether to offer a comment affordance at all. Policy, not
	// permission: it says commenting is POSSIBLE here, never that the current
	// principal may do it — the `comment:*` grants answer that, and the server
	// re-authorizes every call regardless of what this flag says.
	//
	// Omitted when false, so a project with no `comments:` block serves a
	// schema byte-identical to one built before the feature existed.
	Commentable bool `json:"commentable,omitempty"`

	// Namespace is the namespace the type was declared in (`isms` for
	// `isms.task`). Absent for a type declared in the root schema.
	Namespace string `json:"namespace,omitempty"`
	// Extends names the abstract type this type is a variant of; see
	// [Schema.Abstract]. Absent for a type that is not a variant.
	Extends string `json:"extends,omitempty"`
}

// WorldMessages is the operator's chrome text for one world. See
// [World.Messages].
type WorldMessages struct {
	// Absent is the detail-page note for an entity with no face in the world.
	Absent string `json:"absent,omitempty"`
	// Projection is the list/board note for a type that declares faces.
	Projection string `json:"projection,omitempty"`
	// StandIn is the badge text for a stand-in row or card; empty means no
	// badge.
	StandIn string `json:"stand_in,omitempty"`
}

// WorldOnAbsent is the behavior for an entity with no face in a world.
type WorldOnAbsent struct {
	// Redirect names the world the client navigates to instead of rendering
	// the absent page. Validated at schema load.
	Redirect string `json:"redirect,omitempty"`
}

// FaceMessages is the operator's chrome text for one face. See
// [FaceDef.Messages].
type FaceMessages struct {
	// ReadOnly is the note for a page or form showing this face while the
	// reader may not write it. Empty renders nothing.
	ReadOnly string `json:"read_only,omitempty"`
	// Notice is the note for a page showing this face whatever the reader
	// may do with it — a draft is not in force even for the editor
	// rewriting it. Empty renders nothing. Independent of ReadOnly; both
	// may be set, and the detail page renders Notice first.
	Notice string `json:"notice,omitempty"`
}

// Face is the JSON representation of one declared content state,
// mirroring metamodel.FaceDef.
//
// Near-empty by design: a state is IDENTIFIED by its coordinate, and the only
// knob beyond identity is display text. Per-state ACL hints and retention are
// not added speculatively.
type FaceDef struct {
	// Label is the operator's display text for this face, omitted when
	// undeclared so a client falls back to the coordinate name (which is
	// itself operator-authored config).
	//
	// Display-only. This is the TYPE's vocabulary, so a client can name a
	// face it has not fetched — a "return to the default face" button must
	// say "Go to English" before it has loaded anything English.
	Label string `json:"label,omitempty"`
	// Messages is the operator's chrome text about this face (TKT-5SZG2L).
	// Nil when none is declared. Mirrors metamodel.FaceMessages.
	Messages *FaceMessages `json:"messages,omitempty"`
}

// PropertyDef is the JSON representation of a property definition.
type PropertyDef struct {
	Label       string            `json:"label,omitempty"`
	Type        string            `json:"type"`
	Required    bool              `json:"required"`
	Default     string            `json:"default,omitempty"`
	Values      []string          `json:"values,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"` // Display labels keyed by value; value stays the wire identity
	Description string            `json:"description,omitempty"`
	List        bool              `json:"list,omitempty"`
	// Min and Max mirror the schema keys, whose meaning depends on Type.
	// Nil: accepted — omitted when the schema does not set the key.
	//
	// On an `integer` or `decimal` property they are the inclusive value
	// bounds (TKT-BRAM1A); the SPA puts them on the number input. On a `file`
	// property Max is the attachment cap (default 1), which the file widget
	// reads to switch between replace-mode and multi-file add-mode.
	Min *int `json:"min,omitempty"`
	Max *int `json:"max,omitempty"`
	// Scale is a `decimal` property's cap on digits after the point
	// (TKT-DTUAG3U); the SPA sets the number input's step from it. Nil:
	// accepted — omitted when the schema does not set it.
	Scale *int `json:"scale,omitempty"`
	// System names the external system of an `external_ref` property
	// (TKT-SM20FG). The value is read-only on every interactive surface.
	System string `json:"system,omitempty"`
	// IsSequence marks a number that the server assigns on create
	// (TKT-YGCBXGR). A create leaves it out and the value is read-only.
	IsSequence bool `json:"sequence,omitempty"`
	// Display is the property's display format, such as a currency
	// (TKT-SVLQQ6) or a link (TKT-0101IO4). The SPA applies it wherever it
	// renders the value. Omitted when unset.
	Display *PropertyDisplay `json:"display,omitempty"`
	// Rows is the row shape of a `rows` property (TKT-0VGEGH3): the most
	// rows and the typed fields of a row. Omitted on other types.
	Rows *RowsDef `json:"rows,omitempty"`
}

// RowsDef is the wire form of metamodel.RowsDef.
type RowsDef struct {
	Max    int                    `json:"max"`
	Fields map[string]PropertyDef `json:"fields"`
}

// PropertyDisplay is the wire form of metamodel.PropertyDisplay.
type PropertyDisplay struct {
	Currency string `json:"currency,omitempty"`
	// Image marks a file property as an image (TKT-WG1410D).
	Image bool `json:"image,omitempty"`
	// LinkDisplay carries the link format; its fields sit at the top level
	// of the JSON object.
	LinkDisplay
}

// LinkDisplay is the link part of a property display (TKT-0101IO4).
type LinkDisplay struct {
	Link bool `json:"link,omitempty"`
	// LinkText replaces the URL as the text of a link (TKT-IO9PTLD).
	LinkText string `json:"link_text,omitempty"`
}

// RelationType is the JSON representation of a relation type.
type RelationType struct {
	Label       string      `json:"label"`
	Description string      `json:"description,omitempty"`
	From        []string    `json:"from"`
	To          []string    `json:"to"`
	Inverse     *InverseDef `json:"inverse,omitempty"`
	Symmetric   bool        `json:"symmetric,omitempty"`
	// Owning marks a relation whose targets are shown as part of their
	// source (TKT-QO14GB).
	Owning bool `json:"owning,omitempty"`
	// Within names the scope relation of a scoped relation; OnChange is
	// "clear" or "reject". ScopeOwners maps each target type to the owning
	// relation whose source is its owner (TKT-5GK80Q9).
	Within      string                 `json:"within,omitempty"`
	OnChange    string                 `json:"on_change,omitempty"`
	ScopeOwners map[string]string      `json:"scope_owners,omitempty"`
	MinOutgoing *int                   `json:"min_outgoing,omitempty"`
	MaxOutgoing *int                   `json:"max_outgoing,omitempty"`
	MinIncoming *int                   `json:"min_incoming,omitempty"`
	MaxIncoming *int                   `json:"max_incoming,omitempty"`
	Properties  map[string]PropertyDef `json:"properties,omitempty"`
	// Scope is "content" for a relation type whose edges belong to one face
	// of their source, and omitted for an identity-scoped one.
	Scope string `json:"scope,omitempty"`
	// Orderable, when set, declares that the frontend may offer drag-to-reorder
	// controls on the corresponding side. The managed property names are
	// always the reserved `_order_out` (outgoing) and `_order_in` (incoming).
	Orderable *RelationOrderable `json:"orderable,omitempty"`
}

// RelationOrderable describes per-side orderability for a relation type.
type RelationOrderable struct {
	Outgoing bool `json:"outgoing,omitempty"`
	Incoming bool `json:"incoming,omitempty"`
}

// InverseDef mirrors metamodel.InverseDef on the wire. The SPA reads
// `inverse.id` to find the inverse body key for incoming-direction
// edits routed through the unified PATCH (TKT-GFQK).
type InverseDef struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

// CustomType is the JSON representation of a custom type.
type CustomType struct {
	Values  []string          `json:"values"`
	Labels  map[string]string `json:"labels,omitempty"` // Display labels keyed by value; value stays the wire identity
	Default string            `json:"default,omitempty"`
	// Moves maps each value to the values a declared transition may move it
	// to (TKT-M0AT73B), for a type that is a state machine. Edges only: the
	// labels, help, guards and preconditions stay off the wire. A UI hint;
	// the write path enforces the machine.
	Moves map[string][]string `json:"moves,omitempty"`
}

// Config is the JSON representation of the UI config.
// It mirrors the top-level keys of app.yaml.
type Config struct {
	App AppConfig `json:"app"`
	// AboutDescription is the deployment description shown by the SPA's global
	// "About" help (TKT-DUQBD0): the app.yaml `app.description`, falling
	// back to the metamodel's top-level `description`. Distinct from
	// AppConfig.Description (which SettingsView renders as a plain one-liner) so
	// a multi-paragraph markdown metamodel description doesn't leak into that
	// view. Empty → the About button is hidden.
	AboutDescription string                          `json:"about_description,omitempty"`
	Styles           map[string]map[string]string    `json:"styles"`
	Forms            map[string]dataentryconfig.Form `json:"forms"`
	// Channels is the app.yaml `channels:` block: the field order,
	// labels and widgets of each channel message type, keyed by channel
	// type. The structure comes from `GET /api/v1/_schema/channels`.
	Channels map[string]dataentryconfig.ChannelPresentation `json:"channels,omitempty"`
	ConfigViews
	Actions map[string]dataentryconfig.Action `json:"actions,omitempty"`
	ConfigNavigation
	Documents map[string]dataentryconfig.DocumentConfig `json:"documents,omitempty"`
	Apps      map[string]App                            `json:"apps,omitempty"`
	Palette   *dataentryconfig.ResolvedPalette          `json:"palette,omitempty"`

	// NextActionBands is the operator's ordered priority vocabulary, so the
	// SPA can label a suggestion's band ("Someone is waiting") rather than
	// echoing a raw id.
	//
	// The SOURCES are deliberately NOT here. A suggestion arrives fully
	// resolved from /_next_action — message already interpolated, affordances
	// attached — so the SPA never needs the rules, and shipping them would
	// invite a client-side re-implementation of the engine. Same reasoning as
	// "no useACL() composable": the SPA renders what the server computed.
	NextActionBands []dataentryconfig.NextActionBand `json:"next_action_bands,omitempty"`

	// Piles is the app.yaml `piles:` block (TKT-K3RJLH): the actions
	// and transforms a pile panel offers. Null when the block is absent.
	// Whether THIS principal may use piles is on `_sidebar`
	// ([SidebarResponse.PilesAvailable]).
	Piles *dataentryconfig.PilesConfig `json:"piles"`

	// RelationToggles are the app.yaml `relation_toggles:` buttons,
	// sorted by name, each with the relation resolved as stored. Never
	// null.
	RelationToggles []RelationToggle `json:"relation_toggles"`
}

// ConfigViews groups the configured screens that show entities, keyed by the
// id a navigation entry or a route names. [Config] embeds it, so its fields
// stay top-level on the wire.
type ConfigViews struct {
	Lists       map[string]List                             `json:"lists"`
	Views       map[string]dataentryconfig.ViewConfig       `json:"views"`
	EntityViews map[string]dataentryconfig.EntityViewConfig `json:"entity_views,omitempty"`
	Kanbans     map[string]dataentryconfig.Kanban           `json:"kanbans"`
	Calendars   map[string]dataentryconfig.Calendar         `json:"calendars,omitempty"`
	Gantts      map[string]dataentryconfig.Gantt            `json:"gantts,omitempty"`
	Sankeys     map[string]dataentryconfig.Sankey           `json:"sankeys,omitempty"`
	Grids       map[string]dataentryconfig.Grid             `json:"grids,omitempty"`
	Dashboard   *dataentryconfig.DashboardConfig            `json:"dashboard,omitempty"`
	Dashboards  map[string]dataentryconfig.DashboardConfig  `json:"dashboards,omitempty"`
}

// ConfigNavigation groups the keys that place the screens: the sidebar, the
// spaces that split it, its built-in rows, and the tabbed pages. [Config]
// embeds it, so its fields stay top-level on the wire.
type ConfigNavigation struct {
	Navigation []dataentryconfig.NavigationEntry `json:"navigation"`
	Spaces     []dataentryconfig.Space           `json:"spaces,omitempty"`
	Builtins   dataentryconfig.Builtins          `json:"builtins,omitempty"`
	Pages      map[string]dataentryconfig.Page   `json:"pages,omitempty"`
}

// RelationToggle is one `relation_toggles:` button as `_config` serves it
// (TKT-OQQ48UH). The SPA shows it pressed while the entity has
// StoredRelation with the user's person entity at the other end, and
// creates or deletes that relation through the relation endpoints.
type RelationToggle struct {
	Name string `json:"name"`
	// Relation is the relation as configured, named from the entity's side.
	Relation    string   `json:"relation"`
	Label       string   `json:"label"`
	LabelActive string   `json:"label_active,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	IconActive  string   `json:"icon_active,omitempty"`
	EntityTypes []string `json:"entity_types"`
	// StoredRelation is the relation type as stored; EntityIsSource says
	// whether the entity is its source (else the user is).
	StoredRelation string `json:"stored_relation"`
	EntityIsSource bool   `json:"entity_is_source"`
}

// List is a list of app.yaml as served to the SPA: the operator's
// config plus what the server derives for it.
type List struct {
	dataentryconfig.List
	// RefreshTypes is every entity type a change to which can change a
	// roll-up of the list's type, nested roll-ups included, sorted. The SPA
	// refetches the list on a change to any of them.
	RefreshTypes []string `json:"refresh_types,omitempty"`
}

// App is the client-facing view of a custom app. It deliberately omits the
// on-disk File path and the csp_origins allow-list — the SPA only needs enough
// to render a sidebar entry and route to /app/{id}; the HTML is fetched from
// GET /api/v1/_apps/{id}.
type App struct {
	Title       string `json:"title,omitempty"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
}

// AppConfig is the JSON representation of the app config.
type AppConfig struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Language is the project's default interface language (app.language),
	// a BCP 47 tag, or empty to follow the browser. The SPA uses it when
	// the user has chosen no language of their own.
	Language string `json:"language,omitempty"`
	// Languages are the interface languages a user may pick (app.languages),
	// base languages such as "en". Empty means every language the SPA has.
	Languages []string `json:"languages,omitempty"`
	// TimeZone is the project's time zone (app.time_zone), an IANA name
	// such as "Europe/Amsterdam", or empty to use the device's.
	TimeZone string `json:"time_zone,omitempty"`
	// PlantUMLServerURL is the configured PlantUML server base URL, or empty
	// when PlantUML rendering is disabled. The SPA treats a non-empty value as
	// the on switch for ```plantuml diagram rendering.
	PlantUMLServerURL string `json:"plantuml_server_url,omitempty"`
	// DefaultWorld names the world a request lands in when no `?world=` is
	// given: schema.yaml's `default_world:`, else the first declared world.
	// Empty when the schema declares no worlds, so the generated default
	// world, which ranks nothing, serves every request.
	//
	// The default world needs no world grant; the per-entity and per-face
	// gates still decide what it shows.
	DefaultWorld string `json:"default_world,omitempty"`
	// WorldSwitcher is `app.world_switcher`: `header` shows the world
	// switcher in the sidebar header, `none` shows none. Empty means
	// `header`. Presentation only; worlds stay selectable with `?world=`.
	WorldSwitcher string `json:"world_switcher,omitempty"`
	// HistoryEnabled reports whether THIS DEPLOYMENT can serve version
	// history. Content versioning is a postgres-only, OPTIONAL store
	// capability (TKT-9INY0Y): fsstore and memstore do not implement
	// store.HistoryReader, and `/_history/...` answers them with a named
	// 501 (`history_unsupported`).
	//
	// It rides `/_config` because the capability is per-DEPLOYMENT, not
	// per-entity — putting it on every entity response would repeat one
	// constant on every row, and the SPA loads this config once.
	//
	// It exists so a client can render the affordance ABSENT rather than
	// present-and-broken. An ungated History button on an fs deployment can
	// only 501, which is the affordance-that-lies shape this app refuses
	// elsewhere (a denied copy is absent, not disabled). Not a permission —
	// history is still ACL-gated per entity when the capability exists.
	HistoryEnabled bool `json:"history_enabled"`
	// CollabEnabled reports whether this server relays real-time co-editing
	// of entity bodies (TKT-CJL604). Only rela-server enables it; the desktop
	// app edits alone. Per deployment for the same reason as HistoryEnabled.
	CollabEnabled bool `json:"collab_enabled"`
	// CollabEpoch names the relay process's rooms. The SPA joins with it, so
	// a client served by an earlier process is refused rather than refilling
	// a room with its old document.
	CollabEpoch string `json:"collab_epoch,omitempty"`
	// About is app.yaml's `ui.deck.about:`: the version and links the About dialog shows
	// below the description. Absent when neither is configured. A link the
	// server cannot serve safely is left out.
	About *AppAbout `json:"about,omitempty"`
	// QuickEntry is app.yaml's `ui.deck.quick_entry:` block
	// (TKT-24L1H36). It rides in `app` because it configures the whole app,
	// not one view.
	QuickEntry *QuickEntry `json:"quick_entry,omitempty"`
}

// QuickEntry is [AppConfig.QuickEntry]: the form a quick capture opens, an
// optional list whose `assign:` fills its defaults, and the desktop hotkey.
//
// Targets holds every form of a project with several, the default first. Form
// and List then repeat the first one, for a client that does not read Targets.
type QuickEntry struct {
	Form     string             `json:"form"`
	List     string             `json:"list,omitempty"`
	Shortcut string             `json:"shortcut,omitempty"`
	Targets  []QuickEntryTarget `json:"targets,omitempty"`
}

// QuickEntryTarget is one form of [QuickEntry.Targets]. The user picks it by
// typing Prefix and a colon before the text.
type QuickEntryTarget struct {
	Prefix string `json:"prefix"`
	Form   string `json:"form"`
	List   string `json:"list,omitempty"`
}

// AppAbout is [AppConfig.About].
type AppAbout struct {
	Version string         `json:"version,omitempty"`
	Links   []AppAboutLink `json:"links,omitempty"`
}

// AppAboutLink is one link of [AppAbout]: a path on this host or an https
// URL.
type AppAboutLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Error is an RFC 7807 Problem Details response.
type Error struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	Errors   []FieldError `json:"errors,omitempty"`
	// Conflicts and Versions are set on the 412 a PATCH with preconditions
	// receives (TKT-2VDVHF). Conflicts lists the fields whose stored token
	// differs from the precondition; it may be empty when another write won
	// the race without touching those fields. Versions carries the current
	// tokens of every visible field, so the client can retry without a GET.
	Conflicts *FieldConflicts `json:"conflicts,omitempty"`
	Versions  *FieldVersions  `json:"versions,omitempty"`
	// Faces lists the addresses (`ID@face`) a `face_required` refusal of a
	// bare id offers: the faces of the entity the caller may read, in
	// declaration order. A client retries with one of them.
	Faces []string `json:"faces,omitempty"`
	// Use and Property are set on a 400 property_not_visible (BUG-WJSYQT):
	// Use is how the list request used the property ("filter" or "sort"),
	// and Property names it. A client may drop a refused sort and read
	// again; a refused filter must stand, because dropping it widens the
	// list.
	Use      string `json:"use,omitempty"`
	Property string `json:"property,omitempty"`
	// EntityID is set on a 500 conversion_incomplete: it names the entity a
	// conversion created before a later step failed, so a client can point
	// at it instead of converting again into a duplicate.
	EntityID string `json:"entity_id,omitempty"`
	// Operation names the operation of a POST /api/v1/_batch request the
	// error is about. Absent for an error about the request as a whole.
	Operation *ErrorOperation `json:"operation,omitempty"`
	// RuleKind and RuleID are set on a 403 forbidden: the kind of
	// gate that refused (acl, affordance, ...) and the rule's id.
	RuleKind string `json:"rule_kind,omitempty"`
	RuleID   string `json:"rule_id,omitempty"`
}

// FieldError represents a validation error on a specific field.
type FieldError struct {
	Source ErrorSource `json:"source"`
	Code   string      `json:"code"`
	Detail string      `json:"detail"`
	// Fields and Message are set for a failed validation rule, which names
	// no one property: the properties the rule reads, so a form can show
	// it at one, and the rule's description without its name.
	Fields  []string `json:"fields,omitempty"`
	Message string   `json:"message,omitempty"`
}

// ErrorSource points to the location of an error: an RFC 6901 JSON pointer
// into the request body.
type ErrorSource struct {
	Pointer string `json:"pointer"`
}

// SidePanelSection represents a section in the side panel response.
type SidePanelSection struct {
	Heading      string            `json:"heading"`
	SectionID    string            `json:"sectionId"`
	Display      string            `json:"display"`
	IsEmpty      bool              `json:"isEmpty"`
	EmptyMessage string            `json:"emptyMessage,omitempty"`
	Fields       []SectionField    `json:"fields,omitempty"`
	Entities     []SidePanelEntity `json:"entities,omitempty"`
	AddInfo      *ViewAddInfo      `json:"addInfo,omitempty"`
	LinkInfo     *ViewLinkInfo     `json:"linkInfo,omitempty"`
}

// SectionField represents a field in a side panel section.
// Values is always an array so that list-typed properties retain per-item
// structure; scalar properties become a one-element array. Empty fields emit
// an empty array (omitted via omitempty when nil).
//
// Property carries the raw property name so consumers can correlate the
// field with metamodel data (e.g. inaccessibility lookup); Label is the
// human-readable rendering. Inaccessible is true when the underlying entity
// is git-crypt encrypted — the field is known to exist in the schema but
// its value cannot be read.
// Span is the field's width on the 12-column layout grid (0 = full width).
//
// Render is the already-resolved render mode ("display" | "input", TKT-HOIX1),
// set server-side from the section + field config. View sections and cards/list
// rows honor it; the side-panel renderer does not implement inline edit today
// and ignores it.
//
// Field order and types must stay in lockstep with httpapi.SectionFieldData:
// the handlers convert between them with a direct struct conversion, so the
// compiler is what keeps the wire surface and the internal DTO from drifting.
type SectionField struct {
	Property     string   `json:"property,omitempty"`
	Label        string   `json:"label"`
	Values       []string `json:"values,omitempty"`
	PropType     string   `json:"propType,omitempty"`
	Inaccessible bool     `json:"inaccessible,omitempty"`
	Span         int      `json:"span,omitempty"`
	Render       string   `json:"render,omitempty"`
	Widget       string   `json:"widget,omitempty"`
	// Relation names the relation a relation field shows (TKT-CADCFX); then
	// Property is empty and Targets holds the readable entities at the other
	// end of the entry's edges.
	Relation string               `json:"relation,omitempty"`
	Targets  []SectionFieldTarget `json:"targets,omitempty"`
	// StyleFrom is the target property whose enum styles color each target.
	StyleFrom string `json:"styleFrom,omitempty"`
	// Direction is "incoming" on a relation field that shows the edges ending
	// at the entry; Targets then holds their readable sources. It is absent on
	// an outgoing field (TKT-ROK3IMR).
	Direction string `json:"direction,omitempty"`
	// Creatable and Removable report whether the caller may add and remove
	// edges of an incoming relation field, which `_relations` does not cover.
	// Both are always present on such a field, and false when the server
	// cannot decide. They are absent on every other field. The write names the
	// relation by its inverse id and is authorized again.
	Creatable *bool `json:"creatable,omitempty"`
	Removable *bool `json:"removable,omitempty"`
}

// SectionFieldTarget is one target of a relation field: an entity the
// principal may read, with its display title.
type SectionFieldTarget struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Style is the target's value of the field's `style_from` property, an
	// enum value the SPA colors with that enum's `styles`. Empty when the
	// field sets no style_from or the target has no (readable) value.
	Style string `json:"style,omitempty"`
}

// SidePanelEntity represents an entity in a side panel section.
type SidePanelEntity struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Type       string         `json:"type"`
	EditFormID string         `json:"editFormId,omitempty"`
	Fields     []SectionField `json:"fields,omitempty"`
	Content    string         `json:"content,omitempty"`
	HasContent bool           `json:"hasContent"`
}

// SidebarItem represents a navigation item.
type SidebarItem struct {
	Label string `json:"label"`
	Href  string `json:"href"`

	// Icon is the glyph to render, or the reserved "none" when the author asked
	// for no glyph at all. "none" travels as itself rather than as "" because
	// this field is omitempty: an empty string vanishes from the payload and
	// becomes indistinguishable from an entry that simply never had an icon.
	Icon string `json:"icon,omitempty"`

	// DerivedIcon carries the glyph this entry's KIND would have produced, and
	// is populated only when Icon suppresses it.
	//
	// The collapsed sidebar hides every label, so a row with no icon and no
	// label would be invisible yet still clickable. It falls back to this glyph
	// instead — which the client cannot reconstruct on its own, since the
	// suppression already happened by the time the payload is built.
	DerivedIcon string `json:"derivedIcon,omitempty"`

	Action string `json:"action,omitempty"`

	// Entities is set on an `entities:` entry (TKT-PEKL8L): the query the SPA
	// runs against the list endpoint, one sidebar link per row. Href and
	// Label stay empty; the rows supply both.
	//
	// Only the query definition travels here, never the rows. They are
	// entity content, so they come from the ACL-scoped list endpoint, and
	// this payload stays free of per-principal data beyond the permission
	// filter.
	Entities *SidebarEntities `json:"entities,omitempty"`

	// Pile is set on a `pile:` entry: the name of the principal's pile the
	// row opens. Href stays empty. The SPA matches the name against the
	// principal's piles, so this payload carries no per-principal data.
	Pile string `json:"pile,omitempty"`

	// Flyout is set when the entry opens its view in a panel that slides out
	// of the sidebar instead of navigating. Href still names the full page,
	// for a modified click and for the panel's expand control.
	Flyout *SidebarFlyout `json:"flyout,omitempty"`

	// StatusKey is set when the entry declares `status:` rules. It names the
	// entry in the /api/v1/_nav_status response, which carries the
	// per-principal counts; the sidebar itself carries none, so it stays the
	// same for every principal.
	StatusKey string `json:"status_key,omitempty"`

	// Weight is "main" on an entry the user needs in reach at all times,
	// such as a phone tab (`weight: main`). Absent on an ordinary entry.
	Weight string `json:"weight,omitempty"`
}

// SidebarEntities is the list query behind an `entities:` navigation entry,
// in the list endpoint's own parameter grammar.
type SidebarEntities struct {
	// Type is the entity type; the SPA maps it to the endpoint's URL segment.
	Type string `json:"type"`
	// QueryScope is sent as `?query_scope=`; empty applies the type's default.
	QueryScope string `json:"query_scope,omitempty"`
	// Sort is the effective order in `sort=` grammar (`title,-due`), already
	// resolved to the type's default_sort when the entry names none; empty
	// means id order.
	Sort string `json:"sort,omitempty"`
}

// SidebarFlyout names the view a sidebar entry opens as a flyout.
type SidebarFlyout struct {
	List      string `json:"list,omitempty"`
	Dashboard string `json:"dashboard,omitempty"`
}

// NavStatusResponse is the body of GET /api/v1/_nav_status: the status each
// sidebar entry should flag for this principal, keyed by
// [SidebarItem.StatusKey]. An entry with nothing to flag is absent.
type NavStatusResponse struct {
	Items map[string]NavStatus `json:"items"`
}

// NavStatus is the state one sidebar entry flags: the tone of the first of
// its rules with a count above zero, that rule's label with `{count}`
// filled in, and the count.
type NavStatus struct {
	Tone  string `json:"tone"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// SidebarSpace is one entry of the space switcher.
type SidebarSpace struct {
	ShortLabel string   `json:"short_label,omitempty"`
	PrimaryFor []string `json:"primary_for,omitempty"`
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Icon       string   `json:"icon,omitempty"`
	// Home is the SPA href the space opens on, without the space prefix: its
	// `home:` entry, else the first navigation destination this principal can
	// see, else "/dashboard".
	Home string `json:"home"`
}

// SidebarPage is one page of `pages:` with the tabs this principal may see,
// in config order. Tabs is empty when the principal may see none.
//
// EntityType is set on an entity page, which shows one entity of that type
// (the anchor) and is addressed as `/p/<page>/<entity>/<tab>`. Badge names
// the anchor's property the header shows beside its title.
//
// Mode is "steps" when the SPA shows the tabs as numbered steps, and empty
// for a tab bar.
type SidebarPage struct {
	dataentryconfig.PageHeader
	Mode dataentryconfig.PageMode `json:"mode,omitempty"`
	Tabs []SidebarPageTab         `json:"tabs"`
}

// SidebarPageTab is one tab of a [SidebarPage]. View is the kind of view the
// tab shows ("list", "kanban", "calendar", "gantt", "document" or
// "dashboard") and Target the id of that view, empty for the dashboard.
//
// Scope is set on a tab of an entity page: "relation" when the view keeps the
// rows the anchor reaches over Relation in Direction ("outgoing" or
// "incoming", from the anchor's side), "along" when it keeps the rows a walk
// from the anchor reaches (Relation and Direction are then empty), "root"
// when a gantt starts at the anchor. The SPA sends the page scope for
// "relation" and "along" alike, and uses Links to link a new row to the
// anchor; the server narrows the rows from its own config, never from these.
//
// Prompt is the question shown above the view on a steps page.
//
// Walk is true when the step shows the list's rows one at a time. DoneCheck
// is true when the step declares `done_when:`; whether it is done is data,
// so it comes per principal from /api/v1/_page_status, never from here.
//
// Links names, per entity type, the relation a row created while the tab is
// open is linked to the anchor over. The space's Create menu uses it, so a
// row created there lands on the page it was created from.
type SidebarPageTab struct {
	ID        string            `json:"id"`
	Label     string            `json:"label"`
	Icon      string            `json:"icon,omitempty"`
	View      string            `json:"view"`
	Target    string            `json:"target,omitempty"`
	Scope     string            `json:"scope,omitempty"`
	Relation  string            `json:"relation,omitempty"`
	Direction string            `json:"direction,omitempty"`
	Prompt    string            `json:"prompt,omitempty"`
	Walk      bool              `json:"walk,omitempty"`
	DoneCheck bool              `json:"done_check,omitempty"`
	Links     []SidebarPageLink `json:"links,omitempty"`
}

// PageStatusResponse is the body of GET /api/v1/_page_status: for each step
// of a steps page that declares `done_when:` and that this principal sees,
// whether the step is done. Keyed by tab id.
type PageStatusResponse struct {
	Steps map[string]PageStepStatus `json:"steps"`
}

// PageStepStatus says whether one step is done for this principal: the list
// shows at least one row, and every row it shows satisfies `done_when:`.
type PageStepStatus struct {
	Done bool `json:"done"`
}

// SidebarPageLink is one entry of [SidebarPageTab.Links]: a row of Type is
// linked to the page's anchor over Relation, in Direction from the anchor's
// side ("outgoing" or "incoming").
type SidebarPageLink struct {
	Type      string `json:"type"`
	Relation  string `json:"relation"`
	Direction string `json:"direction"`
}

// SidebarCreate is one entry of a space's Create menu.
type SidebarCreate struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	Form  string `json:"form"`
}

// SidebarQuickCreate is one quick create action of a space: a create offer
// with the action's own label. Label is the configured text, empty when the
// config gives none; TypeLabel is the type's label.
type SidebarQuickCreate struct {
	Type      string `json:"type"`
	Label     string `json:"label,omitempty"`
	TypeLabel string `json:"type_label"`
	Form      string `json:"form"`
}

// SidebarGroup represents a navigation group with items.
//
// ItemsKey is set on a group that declares `items_from:`. Its entries are
// entity titles, so the sidebar carries none of them: Items is empty and the
// SPA fills the group from the /api/v1/_nav_items response under this key.
// ItemsPage names the entity page each entry opens, empty when an entry opens
// the entity itself. ItemsList names the list the entries come from, for a
// link to all of its rows.
type SidebarGroup struct {
	Group     string        `json:"group,omitempty"`
	Collapsed bool          `json:"collapsed,omitempty"`
	Items     []SidebarItem `json:"items"`
	ItemsKey  string        `json:"items_key,omitempty"`
	ItemsPage string        `json:"items_page,omitempty"`
	ItemsList string        `json:"items_list,omitempty"`
	// ItemsChildPage names the entity page a child entry opens, empty when
	// a child opens the entity itself or the group has no children.
	ItemsChildPage string `json:"items_child_page,omitempty"`
	// ItemsCreate is the add control on a generated group's heading
	// (`items_from.create`), present only when this principal may create
	// the list's type and a form resolves. A UI hint; the create endpoint
	// re-authorizes.
	ItemsCreate *SidebarCreate `json:"items_create,omitempty"`
}

// NavItemsResponse is the body of GET /api/v1/_nav_items: the entries of
// each generated navigation group for this principal, keyed by
// [SidebarGroup.ItemsKey]. A group whose list could not be read is absent.
type NavItemsResponse struct {
	Items map[string]NavItemList `json:"items"`
}

// NavItemList is the entries of one generated group, in the list's order.
// Truncated is true when the list shows the principal more rows than the
// group's limit.
type NavItemList struct {
	Entries   []NavItem `json:"entries"`
	Truncated bool      `json:"truncated,omitempty"`
}

// NavItem is one entry of a generated group: a row of the list, with its
// title as this principal may see it. Initial is the letter badge, empty
// when there is none to show.
type NavItem struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Label   string `json:"label"`
	Initial string `json:"initial,omitempty"`
	// Status is the entry's count, absent when it is zero or not configured.
	Status *NavStatus `json:"status,omitempty"`
	// Children are the entries one level down, in the child list's order.
	Children []NavItem `json:"children,omitempty"`
	// ChildrenTruncated says the entry has more visible children than the
	// limit.
	ChildrenTruncated bool `json:"children_truncated,omitempty"`
}

// DashboardResponse contains the dashboard page config with the cards this
// principal may see (TKT-53KICM).
//
// This exists as a separate endpoint from `_config` because the card list is
// per-principal while `_config` is deliberately identical for everyone (root
// AGENTS.md, "The configuration is not a secret; the data is"). `_config` still
// carries the full `dashboard:` block; only this response is filtered, and only
// so a user is not offered a card they cannot act on.
//
// Cards is always a non-nil slice: a project with no `dashboard:` configured,
// one with an empty `cards:`, and one where every card was filtered all
// serialize as `[]`, so the SPA has a single "render what you got" path.
type DashboardResponse struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Cards of an entity dashboard each carry a `scope`; a client tells an
	// entity dashboard by that, and passes `?anchor=` on
	// /api/v1/_dashboard/card.
	Cards []DashboardCardEntry `json:"cards"`
	// Validation reports whether this principal is shown the validation
	// card: the dashboard's `validation:` toggle, resolved for the caller
	// (TKT-31822PN). Always false on an entity dashboard, which never shows
	// the card. A UX filter, not access control: `/api/v1/_analyze` keeps
	// its own gate.
	Validation bool `json:"validation"`
}

// DashboardCardEntry is one card of a DashboardResponse: its config plus its
// position in the dashboard's `cards:`, which addresses it on
// /api/v1/_dashboard/card. The index is the config position, so it skips the
// cards this principal is not shown.
type DashboardCardEntry struct {
	dataentryconfig.DashboardCard
	Index int `json:"index"`
}

// DashboardCardValue is the server-computed value of one `list:` dashboard
// card (TKT-2SGPJZ), from GET /api/v1/_dashboard/card.
//
// Title, Display and List echo the card the value was computed for. The
// SPA compares them with the card it asked for and drops a mismatch, which
// a config reload between the two requests can cause.
type DashboardCardValue struct {
	Title   string `json:"title"`
	Display string `json:"display"`
	List    string `json:"list"`
	// Total counts the list's rows this principal sees.
	Total int `json:"total"`
	// Matched counts the rows a ratio card's `match:` scope admits.
	Matched int `json:"matched,omitempty"`
	// Groups is a breakdown, or a ratio's per-group counts, in display
	// order: declared order for an enum, else most rows first.
	Groups []DashboardGroup `json:"groups,omitempty"`
	// Rows is a table card's first rows.
	Rows []DashboardRow `json:"rows,omitempty"`
	// Matrix is a matrix card's cells.
	Matrix *DashboardMatrix `json:"matrix,omitempty"`
	// Property and Value are a sum, avg, min or max card's property and its
	// aggregate over the rows that have a value. An integer sum is a number;
	// a decimal sum and an average are decimal text, such as "14.50"; a min
	// or max is the property's own value. Value is absent when no row has
	// one.
	Property string `json:"property,omitempty"`
	Value    any    `json:"value,omitempty"`
	// Partial is true when a value the card groups, colors or shows was
	// hidden from this principal on at least one row. That row still counts
	// in Total.
	Partial bool `json:"partial,omitempty"`
}

// DashboardGroup is one value of a breakdown or ratio group_by. An empty
// Value collects the rows without one.
type DashboardGroup struct {
	Value   string `json:"value"`
	Label   string `json:"label"`
	Count   int    `json:"count"`
	Matched int    `json:"matched"`
}

// DashboardRow is one row of a table card: the card's column properties as
// this principal may read them.
type DashboardRow struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Title      string         `json:"_title"`
	Properties map[string]any `json:"properties"`
	// Redacted names the column properties hidden from this principal.
	Redacted []string `json:"_redacted,omitempty"`
}

// DashboardMatrix is a matrix card: its axes in display order and its
// non-empty cells.
type DashboardMatrix struct {
	RowProperty    string `json:"row_property"`
	ColumnProperty string `json:"column_property"`
	// RowTitle and ColumnTitle name the axes: the card's `rows_label:` and
	// `columns_label:`, else the property's label, else its name.
	RowTitle    string               `json:"row_title"`
	ColumnTitle string               `json:"column_title"`
	Rows        []DashboardAxisValue `json:"rows"`
	Columns     []DashboardAxisValue `json:"columns"`
	Cells       []DashboardCell      `json:"cells"`
	// Unplaced counts rows with no place on an axis: no value, a value
	// outside an enum or outside an integer's declared range, or a value
	// on an integer axis that is not a whole number.
	Unplaced int `json:"unplaced,omitempty"`
	// Truncated is true when an integer axis had more values than are shown.
	Truncated bool `json:"truncated,omitempty"`
}

// DashboardAxisValue is one row or column of a matrix.
type DashboardAxisValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// DashboardCell is one non-empty matrix cell. Color is a style class (as in
// the `/_config` style map), or empty for a neutral cell.
type DashboardCell struct {
	Row    string `json:"row"`
	Column string `json:"column"`
	Count  int    `json:"count"`
	Color  string `json:"color,omitempty"`
}

// SidebarResponse contains the sidebar data with app info and navigation.
type SidebarResponse struct {
	App AppConfig `json:"app"`
	// Navigation is the top-level navigation, or with `spaces:` configured
	// the navigation of the current space [SidebarResponse.Space].
	Navigation []SidebarGroup `json:"navigation"`

	// Spaces are the spaces this principal may enter, in config order.
	// Absent when the config declares no `spaces:`, and when it does but the
	// principal may enter none of them.
	Spaces []SidebarSpace `json:"spaces,omitempty"`
	// Space is the id of the current space: the requested one when the
	// principal may enter it, else the first of Spaces. Empty when Spaces is.
	Space string `json:"space,omitempty"`
	// Create is the current space's Create menu: its `create:` types that
	// the principal may create and for which a create form resolves. A UI
	// hint, like InlineCreate; the create endpoint re-authorizes.
	Create []SidebarCreate `json:"create,omitempty"`
	// AfterCreate is "stay" when the current space keeps the user on the
	// page after a create from its Create menu or a sidebar group's "+".
	// Empty: the UI opens the new entity.
	AfterCreate string `json:"after_create,omitempty"`
	// QuickCreate is the current space's `quick_create:` actions, filtered
	// as Create is, in config order. A UI hint; the create endpoint
	// re-authorizes.
	QuickCreate []SidebarQuickCreate `json:"quick_create,omitempty"`
	// HiddenBuiltins names the built-in sidebar rows ("search", "inbox",
	// "flow_tasks", "flow_runs", "analysis"), the as-of picker ("as_of") and
	// the footer Shortcuts, Settings and About buttons ("shortcuts",
	// "settings", "about") that the current space, or the
	// top-level sidebar without spaces, leaves out for this principal
	// ([dataentryconfig.Builtins]). Absent when every row is shown. A UX
	// filter: the pages behind the rows stay reachable by URL.
	HiddenBuiltins []dataentryconfig.BuiltinRow `json:"hidden_builtins,omitempty"`
	// PhoneHiddenBuiltins names the rows the same sidebar leaves out on a
	// phone-sized screen (`hidden_on_phone:`). The SPA applies it. Absent
	// when no row sets it.
	PhoneHiddenBuiltins []dataentryconfig.BuiltinRow `json:"phone_hidden_builtins,omitempty"`

	// Pages are the config's `pages:`, keyed by page id, each with the tabs
	// this principal may see. Absent when the config declares no pages.
	Pages map[string]SidebarPage `json:"pages,omitempty"`

	// LogoURL is the cache-busted URL of the user-uploaded sidebar logo,
	// or nil when no logo is set. Included here (rather than in
	// `_settings`) so the SPA can render the logo on first paint without
	// blocking on a settings fetch.
	LogoURL *string `json:"logoUrl,omitempty"`

	// InlineCreate maps an entity type to the form id the SPA should use
	// to create one inline from a relation field (TKT-OMUD56). A type
	// appears ONLY when both conditions hold: the principal may create it,
	// and a create form resolves for it. So presence alone is the offer —
	// the client needs no second lookup and no permission arithmetic.
	//
	// Sending the resolved form id (rather than letting the client find
	// its own) keeps `createFormForType`'s ordering authoritative in one
	// place; the natsort-and-prefer-non-edit rule is not reimplemented
	// client-side where it could silently diverge.
	//
	// It rides on the sidebar because this is the one boot-time payload
	// that is already principal-scoped: `_config` is pinned
	// principal-INDEPENDENT (TestNavPermission_ConfigUnfiltered) and
	// `_schema` is a pure metamodel projection.
	//
	// A UI hint, never authorization: POST /api/v1/{plural} re-authorizes,
	// so a stale or forged map can only surface a button that then 403s.
	InlineCreate map[string]string `json:"inline_create,omitempty"`

	// PilesAvailable reports that piles are wired AND this principal has an
	// owner identity to keep them under (TKT-K3RJLH). False hides the piles
	// UI. It rides here for the reason InlineCreate does: this is the one
	// principal-scoped boot payload. The `piles:` config itself is on
	// `_config` ([Config.Piles]), which is principal-independent.
	PilesAvailable bool `json:"piles_available"`
	// Piles repeats the `piles:` block of `_config`, so the SPA can read
	// both piles fields from this one boot payload. Null when the block is
	// absent.
	Piles *dataentryconfig.PilesConfig `json:"piles"`
	// HeaderButtons says which built-in buttons the entity page header shows
	// this principal: `header_buttons:` of app.yaml, resolved for the
	// caller (TKT-31822PN). It rides here for the reason PilesAvailable
	// does. A UX filter, not access control: the history and pile APIs keep
	// their own ACL.
	HeaderButtons SidebarHeaderButtons `json:"header_buttons"`
	// ListButtons says which built-in buttons lists and search results
	// show this principal: `list_buttons:` of app.yaml, resolved
	// like HeaderButtons.
	ListButtons SidebarListButtons `json:"list_buttons"`
	// Audit says which audit views the SPA offers (TKT-X1ZFO04). A UI hint,
	// never authorization: the audit endpoints check again.
	Audit SidebarAudit `json:"audit"`
}

// SidebarHeaderButtons is [SidebarResponse.HeaderButtons]. Each field is true
// when the button may show. The SPA still applies its own preconditions: the
// History button needs a deployment with version history, and "Add to pile"
// needs piles to be available.
type SidebarHeaderButtons struct {
	History   bool `json:"history"`
	AddToPile bool `json:"add_to_pile"`
}

// SidebarListButtons is [SidebarResponse.ListButtons]. AddToPile is true when
// "Add to pile" may show on lists and search results; the SPA still needs
// piles to be available.
type SidebarListButtons struct {
	AddToPile bool `json:"add_to_pile"`
}

// SidebarAudit is [SidebarResponse.Audit].
type SidebarAudit struct {
	// Changes reports that a database audit log is wired, so an entity
	// page offers its Changes tab.
	Changes bool `json:"changes"`
	// Global reports that the log is wired and this principal may read the
	// global audit view (the audit:read permission).
	Global bool `json:"global"`
}

// ConflictItem represents a conflicted file.
type ConflictItem struct {
	Path        string `json:"path"`
	EntityType  string `json:"entity_type,omitempty"`
	EntityID    string `json:"entity_id,omitempty"`
	MarkerCount int    `json:"marker_count"`
}

// ConflictsResponse contains the list of conflicts.
type ConflictsResponse struct {
	Conflicts []ConflictItem `json:"conflicts"`
	Count     int            `json:"count"`
}

// PropertyDiff represents a property difference.
type PropertyDiff struct {
	Property    string `json:"property"`
	OursValue   string `json:"ours_value"`
	TheirsValue string `json:"theirs_value"`
	IsSame      bool   `json:"is_same"`
}

// ConflictDetail contains detailed info for resolving a conflict.
type ConflictDetail struct {
	Path          string         `json:"path"`
	EntityType    string         `json:"entity_type,omitempty"`
	EntityID      string         `json:"entity_id,omitempty"`
	PropertyDiffs []PropertyDiff `json:"property_diffs"`
	ContentSame   bool           `json:"content_same"`
	ContentOurs   string         `json:"content_ours,omitempty"`
	ContentTheirs string         `json:"content_theirs,omitempty"`
}

// ConflictResolveRequest contains the resolution choices.
type ConflictResolveRequest struct {
	Path            string            `json:"path"`
	PropertyChoices map[string]string `json:"property_choices"`
	ContentChoice   string            `json:"content_choice"`
	ManualContent   string            `json:"manual_content,omitempty"`
}

// DocumentResponse contains the rendered document content.
type DocumentResponse struct {
	// HTML is the rendered document. It is empty when the request asked for
	// `format=markdown`. It is not sanitized: a client sanitizes what it
	// renders.
	HTML string `json:"html"`
	// Markdown is the composed document as Markdown, set only when the
	// request asked for `format=markdown`. Its links are as the renderer
	// wrote them; `return_to` is not applied. Like HTML it is not sanitized
	// and may hold raw HTML. An empty Markdown leaves the key out.
	Markdown  string   `json:"markdown,omitempty"`
	Cached    bool     `json:"cached"`
	EntityIDs []string `json:"entity_ids"` // IDs of entities involved in this document (for SSE filtering)
}

// Command is the JSON representation of an available command.
//
// There is deliberately no auto_open here. TKT-93FUCV removed the server-side
// launcher it selected, so the key would have advertised a capability the
// server no longer has. The YAML key is still parsed (and stripped by the
// `command-auto-open` migration) so existing projects keep loading.
type Command struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Confirm string `json:"confirm,omitempty"`
	Context string `json:"context"`
}

// Template represents a template for API responses.
type Template struct {
	Name       string             `json:"name"`
	Properties map[string]any     `json:"properties"`
	Content    string             `json:"content"`
	Relations  []TemplateRelation `json:"relations"`
}

// TemplateRelation represents a pre-filled relation in a template.
type TemplateRelation struct {
	Relation string `json:"relation"`
	Target   string `json:"target"`
}

// ViewResponse contains the executed view data.
//
// Mentions carries the implicit-relation set discovered by scanning the
// entry and section markdown contents for bare-content entity-ID code
// spans (see collectMentions). The SPA's markdown renderer consumes this
// map to rewrite those code spans into titled in-app links. Mirrors the
// Lua-side `rela.md.entity_refs` shape (TKT-LXYHQ) for SPA consumers
// that don't go through the Lua document path. Each ID resolves in the
// request's world (`?world=`, else the default world), to the face that
// world serves among the faces the caller may read; the title is that
// face's.
//
// Wire stability: `mentions` is part of the public v1 API. The set of
// `inaccessible_reason` values may grow as new locking mechanisms are
// added (today: `git-crypt`); clients must treat unknown reasons as
// opaque rather than enumerating them.
type ViewResponse struct {
	Entry    Entity             `json:"entry"`
	Sections []ViewSection      `json:"sections"`
	Mentions map[string]Mention `json:"mentions,omitempty"`
	// WorldAbsent marks a response for an entity that EXISTS but has no face
	// in the requested world — the ordinary state of an unpublished draft
	// under a filtering world, not an error.
	//
	// It is a 200 rather than a 4xx deliberately. The caller was already
	// cleared to read this entity (the row gate runs before view execution and
	// is world-independent by guard rule 1), and the useful response is not
	// "no" but "not here — here is where it is": `Entry` carries the face that
	// DOES exist, with its `_faces` and `_world`, so the page can offer a way
	// through instead of rendering a dead end. Rendered as an error, the SPA
	// discards the body and the user is told the thing they just created does
	// not exist.
	//
	// Omitted when false, so an ordinary view response is byte-identical to
	// what it was before this field existed.
	WorldAbsent bool `json:"_world_absent,omitempty"`

	// Create is the page-header create menu: the sections that opted into
	// `create.in: [header]`, deduped by relation and in section order
	// (TKT-R4BMJM).
	//
	// Assembled server-side so the SPA renders what it is given rather than
	// re-deriving which section maps to which relation. Omitted when no section
	// opted in — which is every view that predates this field.
	Create []ViewSectionCreate `json:"create,omitempty"`

	// HideMentionedByPanel tells the page to leave out the built-in
	// "Mentioned by" panel (TKT-HF0D5W): the view collects backlinks itself
	// through a `mentioned_by` traverse step, or
	// `entity_views.<type>.mentioned_by_panel` is false. Decided by the server
	// from the view it executed, so the SPA does not re-derive view selection.
	HideMentionedByPanel bool `json:"hideMentionedByPanel,omitempty"`

	// HideMentionedByID tells the panel to leave the entity ID off its rows,
	// from `entity_views.<type>.mentioned_by_hide_id`. Presentation only.
	HideMentionedByID bool `json:"hideMentionedByID,omitempty"`
}

// ViewSection represents a section with resolved data.
type ViewSection struct {
	Heading      string `json:"heading"`
	SectionID    string `json:"sectionId"`
	Display      string `json:"display"`
	IsEmpty      bool   `json:"isEmpty"`
	EmptyMessage string `json:"emptyMessage,omitempty"`
	SectionContent
	// Source is the section's configured `source:`: `entry` for a section
	// that shows the entry itself, else the name of the collection it shows.
	// The SPA places a channel type with `placement: above_relations` before
	// the first section whose source is not `entry` (TKT-VXBE16H). Omitted
	// on sections built without a view config, such as the side panel's.
	Source string `json:"source,omitempty"`

	// RelationOrder is set when the section's rows are the entry's targets
	// over one orderable relation, shown in relation order; see
	// [RelationOrder]. Nil for every other section.
	RelationOrder *RelationOrder `json:"relationOrder,omitempty"`

	// Create is this section's opt-in create affordance (TKT-R4BMJM).
	//
	// Omitted unless the section's config carries a `create:` block AND the
	// principal may create at least one type the relation reaches, so a view that
	// did not opt in is byte-identical to what it was before this field existed.
	// That is what keeps TKT-651W's read-only default intact and lets
	// TestV1Views_NoAddOrLinkInfoOnSections keep asserting absence.
	Create *ViewSectionCreate `json:"create,omitempty"`

	// Totals names the entry properties shown under a table section
	// (TKT-4Q2EIVZ). The values are not repeated here: a client reads them
	// from the entry, which is already gated for the reader.
	Totals []SectionTotal `json:"totals,omitempty"`

	// Hide names what the section leaves off the page: the row parts a
	// list, cards, content or nested section drops ([SectionHideType] for
	// `hide_type`, [SectionHideID] for `hide_id`), and for an entry
	// properties section the fields without a value
	// ([SectionHideEmptyFields] for `hide_empty_fields`). Presentation only;
	// omitted when empty.
	Hide []string `json:"hide,omitempty"`
}

// SectionContent groups the resolved content of a section: the rows, fields or
// text its display mode renders, and whether that is all of it.
// [ViewSection] embeds it, so its fields stay top-level on the wire.
type SectionContent struct {
	Fields     []SectionField `json:"fields,omitempty"`
	Entities   []ViewEntity   `json:"entities,omitempty"`
	Columns    []ViewColumn   `json:"columns,omitempty"`
	Rows       []ViewRow      `json:"rows,omitempty"`
	Groups     []ViewGroup    `json:"groups,omitempty"`
	IsGrouped  bool           `json:"isGrouped"`
	Content    string         `json:"content,omitempty"`
	HasContent bool           `json:"hasContent"`

	// Tree carries the parent rows of a `display: nested` section. Omitted for
	// every other display mode, so a response that has no nested section is
	// byte-identical to one produced before this field existed.
	Tree []ViewTreeNode `json:"tree,omitempty"`
	// Truncated reports that some VISIBLE row in Tree was not emitted — a
	// parent the node budget could not afford, or children past a parent's
	// preview cap. Never set merely because the budget ran out, so it cannot be
	// used to probe how much is being withheld.
	//
	// Coarser than a node's HasMoreChildren and implied by it: a parent over
	// the preview cap sets both. This flag exists for what HasMoreChildren
	// cannot express — a parent dropped entirely has no row to signal on.
	Truncated bool `json:"truncated,omitempty"`
	// Incomplete reports that a flat section's backlinks collection holds
	// only part of the matching sources (TKT-HF0D5W): more exist than a
	// `mentioned_by` step collects, or the backlink scan stopped at its
	// budget. The scan-budget case is the signal docs/acl-security.md
	// accepts for the mentioned-by endpoint.
	Incomplete bool `json:"incomplete,omitempty"`
}

// Values of [ViewSection.Hide].
//
// SectionHideEmptyFields asks the client to leave out the fields of an entry
// properties section that have no value. Every field still travels, so a
// client can offer to show them; one that ignores the value shows them all.
const (
	SectionHideType        = "type"
	SectionHideID          = "id"
	SectionHideEmptyFields = "empty_fields"
)

// SectionTotal is one line of [ViewSection.Totals].
type SectionTotal struct {
	Property string `json:"property"`
	Label    string `json:"label,omitempty"`
	Emphasis bool   `json:"emphasis,omitempty"`
}

// ViewSectionCreate describes a section's create-related affordance.
//
// Deliberately NOT [ViewAddInfo], whose doc comment forbids reuse from a view
// response. The two also differ in substance: this one carries the flow and a
// per-target template, and its targets are ACL-gated.
//
// Relation, LinkAs and PeerID are computed server-side but travel to the client
// and back — in the page flow they land in an editable URL. They are a
// CONVENIENCE, not a trust anchor: the write path re-authorizes the create and
// the edge independently, and cannot verify that a section ever offered this
// particular triple.
type ViewSectionCreate struct {
	Relation string `json:"relation"`
	// LinkAs is the role of the NEW entity: "to" when the section was collected
	// by following outgoing edges from the entry, "from" for incoming.
	LinkAs string `json:"linkAs"`
	// PeerID is the entry entity the new entity gets linked to.
	PeerID string `json:"peerId"`
	// Flow is "modal" or "page".
	Flow string `json:"flow"`
	// Heading labels this entry in the page-header menu. Carried only on
	// ViewResponse.Create, where the section it came from is not otherwise named.
	Heading string                    `json:"heading,omitempty"`
	Targets []ViewSectionCreateTarget `json:"targets"`
}

// ViewSectionCreateTarget is one offerable entity type.
//
// Presence in the list IS the affordance: the server includes a type only when
// a form resolves for it AND the principal may create it, so the client does no
// permission arithmetic (the rule TKT-OMUD56 settled).
type ViewSectionCreateTarget struct {
	EntityType string `json:"entityType"`
	FormID     string `json:"formId"`
	Label      string `json:"label"`
	// Template preselects an entity template variant, or "" for the form's own
	// default.
	Template string `json:"template,omitempty"`
}

// ViewEntity represents an entity in a view section.
//
// Props and FieldAffordances (TKT-IHC7D) carry the typed property
// values and per-cell writability verdict that inline-edit hosts on
// cards/list view sections consume. Both are hidden-property-stripped
// — the consumer can assume:
//
//   - `keys(Props) ∩ hidden(e) == ∅` (hidden properties never leak via
//     this surface)
//   - `keys(FieldAffordances) ∩ hidden(e) == ∅` (same for the verdict)
//   - `FieldAffordances` may have keys absent from `Props` when the
//     property has no stored value but a non-default verdict (e.g.
//     `writable: false` on an unset field)
//
// The pointer-to-map idiom on `FieldAffordances` mirrors
// `Entity.FieldAffordances`: `nil` means "absent on the wire"
// (table rows / non-cards paths), `&{}` means "evaluated, no
// deviations" (closed-world signal matching `_actions`).
//
// `Props` is a plain map with `omitempty`: presence/absence is
// sufficient, no closed-world semantic is needed.
type ViewEntity struct {
	ID               string                      `json:"id"`
	Title            string                      `json:"title"`
	Type             string                      `json:"type"`
	EditFormID       string                      `json:"editFormId,omitempty"`
	Fields           []SectionField              `json:"fields,omitempty"`
	Content          string                      `json:"content,omitempty"`
	HasContent       bool                        `json:"hasContent"`
	Props            map[string]any              `json:"_props,omitempty"`
	FieldAffordances *map[string]FieldAffordance `json:"_fields,omitempty"`
	// World is the PROVENANCE of this collection entity's face — which world
	// resolved it, which coordinate it was stored at, and which rule chose it
	// (TKT-WRLDAPI item 4b).
	//
	// This is the slot the per-neighbor provenance deferred in item 4 belongs
	// in, and the reason 4b exists. A view collection carries whole ENTITIES,
	// unlike the entity GET's `relations` map, which carries bare id strings
	// and so had nowhere to put this without a wire-type change.
	//
	// It lets a client distinguish "the Dutch page" from "the English page,
	// because no Dutch face exists" for each item in a collection — the same
	// question [Entity.World] answers for a single entity, which arrives
	// byte-identically either way and cannot be re-derived client-side without
	// the chain and the fallback policy.
	//
	// Present only under a NON-DEFAULT world. Under the default world every
	// entity resolves to its default state by definition, so a provenance
	// block would be noise on every row of every existing view.
	World *EntityWorld `json:"_world,omitempty"`
	// Self addresses the ROW this collection entity is, face included — the
	// same contract as [EntityLinks.Self]. Under a world a collection entity is a
	// neighbour's RESOLVED face, so a client that edits it in place (a row's
	// inline edit, its Edit button) must write to this address and not to
	// the bare id, or it edits a state the page is not showing.
	Self string `json:"_self,omitempty"`
	// Owner is the entity this row is shown as part of (TKT-QO14GB), set on
	// the rows of a `display: related` section only. A client links the row
	// to its owner's page, anchored at the row; see [EntityLinks.Owner].
	Owner *EntityOwner `json:"_owner,omitempty"`
}

// ViewColumn represents a column definition.
type ViewColumn struct {
	Property string `json:"property,omitempty"`
	Label    string `json:"label,omitempty"`
	Relation string `json:"relation,omitempty"`
	Link     string `json:"link,omitempty"`
	// Render is "input" on a table column that may be edited in place
	// (TKT-4Q2EIVZ), empty otherwise. A cell is an input only when its row's
	// `_fields` verdict also allows the write.
	Render string `json:"render,omitempty"`
	// Primary is the column's `primary:` (BUG-6WQ1U8S). A table section
	// stacks its rows on a phone and leaves out a column set to false there.
	// Nil when the config does not set it.
	Primary *bool `json:"primary,omitempty"`
}

// ViewRow represents a table row.
type ViewRow struct {
	EntityID   string     `json:"entityId"`
	EntityType string     `json:"entityType"`
	EditFormID string     `json:"editFormId,omitempty"`
	Cells      []ViewCell `json:"cells"`
	Content    string     `json:"content,omitempty"`
	// Self addresses the ROW this entry describes, face included — the same
	// contract as [EntityLinks.Self]. See [ViewEntity.Self].
	Self string `json:"_self,omitempty"`
	// Props and FieldAffordances carry the row's typed property values and
	// per-field write verdicts, with the same contract as on [ViewEntity].
	// Set only on a row whose columns include an editable one (TKT-4Q2EIVZ),
	// so a read-only table is byte-identical to what it was before.
	Props            map[string]any              `json:"_props,omitempty"`
	FieldAffordances *map[string]FieldAffordance `json:"_fields,omitempty"`
}

// ViewTreeNode is one row of a `display: nested` section: an entity, its
// configured cells, and the rows nested under it.
//
// Always exactly two levels deep in practice — a nested section renders
// parent → child — but the type is recursive so the wire shape does not have
// to change if a later ticket lifts that.
type ViewTreeNode struct {
	Entity ViewEntity `json:"entity"`
	// Columns are the columns declared for this node's LEVEL and entity type
	// (`parent_columns` / `child_columns`, both keyed by type).
	//
	// Per node rather than per section because a nested section has no single
	// column list: the two levels differ, and each may reach several entity
	// types. Absent when the node's type declares none.
	Columns []ViewColumn `json:"columns,omitempty"`
	// Cells are this node's values, positional over Columns above.
	Cells []ViewCell `json:"cells,omitempty"`
	// Children are the nodes nested under this one, omitted when there are
	// none — which is why HasMoreChildren below has to exist.
	Children []ViewTreeNode `json:"children,omitempty"`
	// ChildCount is how many children this node HAS, which exceeds
	// len(Children) once the node budget truncates. Counts only children the
	// caller may read.
	ChildCount int `json:"childCount,omitempty"`
	// HasMoreChildren reports children this response does not carry. Without
	// it a truncated node is byte-identical to a childless one, since Children
	// is omitempty — so a consumer could not tell a complete subtree from a
	// withheld one. Computed on the gated tree: it never reflects entities the
	// caller cannot read.
	HasMoreChildren bool `json:"hasMoreChildren,omitempty"`
}

// ViewCell represents a table cell.
type ViewCell struct {
	Values     []string `json:"values"`
	PropType   string   `json:"propType,omitempty"`
	Widget     string   `json:"widget,omitempty"`
	Link       string   `json:"link,omitempty"`
	EntityID   string   `json:"entityId,omitempty"`
	EntityType string   `json:"entityType,omitempty"`
}

// ViewGroup represents a group of rows.
type ViewGroup struct {
	GroupName string       `json:"groupName"`
	Rows      []ViewRow    `json:"rows,omitempty"`
	Entities  []ViewEntity `json:"entities,omitempty"`
	// EntityType and Columns are set on the per-type groups of a
	// `columns_by_type` table (TKT-HF0D5W). Rows' cells are positional over
	// Columns. Both are omitted on a `group_by` group, whose rows use the
	// section's columns.
	EntityType string       `json:"entityType,omitempty"`
	Columns    []ViewColumn `json:"columns,omitempty"`
}

// ViewAddInfo describes an add button configuration. Despite the "View"
// prefix this is now used only by SidePanelSection — see TKT-6ETQ for
// the rename to V1SidePanelAddInfo. Do not reach for this type from a new
// view-related response: the read-only-view invariant established by
// TKT-651W means no view section should carry add affordances.
//
// That invariant was narrowed, not lifted, by TKT-R4BMJM: a view section may
// carry a create affordance when its config explicitly opts in, and that rides
// [ViewSectionCreate] — a separate type. This one stays side-panel-only. The
// distinction is not pedantry: this type's targets are not ACL-gated in the
// same way, it carries a link-existing sibling the view path must not have, and
// RR-R8X6 predicted that the misleading "View" prefix would tempt exactly the
// reuse this sentence forbids.
type ViewAddInfo struct {
	Relation string          `json:"relation"`
	LinkAs   string          `json:"linkAs"`
	PeerID   string          `json:"peerId"`
	Targets  []ViewAddTarget `json:"targets"`
}

// ViewAddTarget represents a possible target for add action.
// Side-panel-only post TKT-651W; see TKT-6ETQ for the rename plan.
type ViewAddTarget struct {
	EntityType string `json:"entityType"`
	FormID     string `json:"formId"`
	Label      string `json:"label"`
}

// ViewLinkInfo describes a link existing button configuration.
// Side-panel-only post TKT-651W; see TKT-6ETQ for the rename plan.
type ViewLinkInfo struct {
	Relation    string   `json:"relation"`
	LinkAs      string   `json:"linkAs"`
	PeerID      string   `json:"peerId"`
	EntityTypes []string `json:"entityTypes"`
}

// PositionRef identifies a neighboring entity in a scope. Type is included
// because a scope (notably a search scope) can span entity types, so the SPA
// must build the target's detail route from *its* type, not the current
// entity's. ID alone would break cross-type prev/next.
//
// Address is what the SPA links to: `ID@face` for a pile item that names a
// face, because a pile holds that face and stepping must open it; the bare
// `ID` otherwise, which the request's world resolves exactly as the list or
// search page that produced the scope did.
type PositionRef struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Address string `json:"address"`
}

// Position is the scope-navigator payload: the neighbors plus the counter
// the SPA needs, with no entity bodies shipped. current is 1-based; prev/next
// are nil at the ends of the set.
type Position struct {
	Prev    *PositionRef `json:"prev"`
	Next    *PositionRef `json:"next"`
	Current int          `json:"current"`
	Total   int          `json:"total"`
}

// ActionResponse mirrors script.ActionResponse for API JSON output.
// Has both successful response fields and error fields with correlation ID.
type ActionResponse struct {
	Redirect      string `json:"redirect,omitempty"`
	Message       string `json:"message,omitempty"`
	MessageType   string `json:"message_type,omitempty"`
	Error         string `json:"error,omitempty"`
	CorrelationID string `json:"correlation_id,omitempty"`
	// Proposal is the reply of an `llm:` action. It is a proposal only:
	// the action wrote nothing.
	Proposal *actionproposal.Proposal `json:"proposal,omitempty"`
	// Batch is the reply of a batch run of an `llm:` action. Like
	// Proposal, it wrote nothing.
	Batch *actionproposal.Batch `json:"batch,omitempty"`
}

// Mention is the resolved target of an entity-ID code span found in
// markdown content. Mirrors the Lua-side `rela.md.entity_refs`/`resolve_refs`
// semantics (TKT-LXYHQ): only bare-content code spans whose entire text is
// an entity ID are collected; the data-entry SPA uses this map to rewrite
// those code spans into titled in-app links.
//
// `Inaccessible` is true when the entity's display title is unreadable
// (e.g. the file is git-crypt encrypted) — the SPA renders such links
// with a lock affordance using the same tooltip copy as inaccessible
// properties. `InaccessibleReason` carries the matching
// `entity.InaccessibleReason` value as a string so the wire shape stays
// stable across reason-enum additions.
type Mention struct {
	// ID is the id the entity carries now, set only when the mention names
	// an id a rename retired (TKT-J6GISC3). The SPA links to it.
	ID                 string `json:"id,omitempty"`
	Type               string `json:"type"`
	Title              string `json:"title"`
	Inaccessible       bool   `json:"inaccessible,omitempty"`
	InaccessibleReason string `json:"inaccessible_reason,omitempty"`
}

// MentionedByResponse is GET /api/v1/{plural}/{id}/mentioned-by
// (TKT-Q6AKUN): the entities whose body mentions the addressed one, one page
// at a time, in id order.
type MentionedByResponse struct {
	Items []MentionSource `json:"items"`
	// NextCursor is passed back as ?cursor= for the following page: the id
	// of the last item. Absent when there is none. A page may be short and
	// still carry one: the server bounds the work one request does.
	NextCursor string `json:"next_cursor,omitempty"`
	// Truncated reports that the server stopped scanning with nothing more
	// to show, so further sources may exist that no cursor reaches.
	Truncated bool `json:"truncated,omitempty"`
}

// MentionSource is one entity that mentions the addressed one, at the face
// the request's world serves. Title and the inaccessible flags follow
// [Mention].
type MentionSource struct {
	ID   string `json:"id"`
	Face string `json:"face,omitempty"`
	Mention
}

// Face is one content state an entity has, other than the one being served.
// See [EntityAlternatives.Faces] for why it carries no readability flag.
type Face struct {
	// Face is the face's name, which is also the coordinate its row is
	// stored at (BUG-HC6I2T) — so what a client reads here is what it sends
	// back when addressing the row. Empty only for a type declaring no
	// faces, whose single state has no name.
	Face string `json:"face"`
	// Label is the display text for this face: the operator's
	// `faces.<name>.label:` when declared, else the declared face name
	// itself. Empty only when the coordinate has no declared name at all.
	//
	// Display-only, like [CopyOffer.Label] — a client addresses the face by
	// Face and never by this string.
	Label string `json:"label,omitempty"`
	// Ref is the face's ADDRESS: the path segment that reads this row
	// literally under any world — `POL-1@published`.
	//
	// It exists so a client can offer "view the published face" as a plain
	// link, without deriving which declared world happens to lead with that
	// face — a derivation that needs the chain, the per-type overrides and a
	// tie-break rule, and that produced a dead control for any face no world
	// headed. A type declaring no faces has one nameless state and falls back
	// to the bare id, which is literal only in the default world.
	Ref string `json:"ref,omitempty"`
}

// CopyOffer is one declared copy definition offered for a source face
// (TKT-WRLDAPI item 5), as the SPA needs it to render RULING 9's affordances.
type CopyOffer struct {
	// Name is the `copies:` key and the ONLY thing a client may send back to
	// invoke it. A request names a definition; it never supplies one.
	Name string `json:"name"`
	// Label is the operator-configured display text, falling back to Name.
	// Display-only.
	Label string `json:"label"`
	// TargetFace is the declared target (`policy@published`), for a UI that
	// wants to say what the action will produce. Always another face of the
	// SAME entity: cross-entity definitions are not offered (see
	// entitymanager.CopiesForSource), so an invoke needs no target id.
	TargetFace string `json:"targetFace"`
	// Allowed reports whether the requesting principal may invoke this copy on
	// this source right now.
	//
	// A HINT, never a boundary — the same contract as `_actions`. The invoke
	// endpoint re-authorizes through the kernel, so a client that ignores this
	// and POSTs anyway receives the same 403 it would have received regardless.
	// It is computed by running the kernel's own authorization path, not a
	// parallel implementation, so it cannot drift from what the write does.
	Allowed bool `json:"allowed"`
	// Reason names why Allowed is false, for a tooltip. Empty when allowed.
	// Advisory, and never carries content from an entity the caller cannot
	// read.
	Reason string `json:"reason,omitempty"`
	// OnSuccess is the operator's follow-through for this copy: the toast
	// and where the client lands (TKT-5SZG2L). Nil when nothing is declared,
	// in which case the client shows the copy's label and lands on the face
	// written. Mirrors metamodel.CopyOnSuccess.
	OnSuccess *CopyOnSuccess `json:"onSuccess,omitempty"`
	// Checks reports that the copy runs validation rules on the source when
	// invoked (`guard.validations`). Allowed does not cover them, so an
	// allowed copy may still be refused with 422 `copy_guard_failed`, whose
	// `errors[]` carry one message per violation for the client to show.
	Checks bool `json:"checks,omitempty"`
}

// ConversionOffer describes an operator-declared conversion from this entity.
type ConversionOffer struct {
	Name          string              `json:"name"`
	Label         string              `json:"label"`
	To            string              `json:"to"`
	Allowed       bool                `json:"allowed"`
	Reason        string              `json:"reason,omitempty"`
	MappedFields  []string            `json:"mapped_fields,omitempty"`
	ContentMapped bool                `json:"content_mapped,omitempty"`
	FaceChoices   map[string][]string `json:"face_choices,omitempty"`
}

// ConversionResult reports the identity created by a type conversion.
type ConversionResult struct {
	Definition       string `json:"definition"`
	OldID            string `json:"old_id"`
	EntityID         string `json:"entity_id"`
	Face             string `json:"face"`
	RelationsDropped int    `json:"relations_dropped"`
}

// ConversionPreview reports the mapping consequences before conversion.
type ConversionPreview struct {
	TargetType       string   `json:"target_type"`
	Required         []string `json:"required"`
	RequiredFaces    []string `json:"required_faces,omitempty"`
	RelationsToDrop  []string `json:"relations_to_drop"`
	InvalidRelations []string `json:"invalid_relations"`
	TargetFaces      []string `json:"target_faces"`
	InvalidFaces     []string `json:"invalid_faces,omitempty"`
	// Moves says where each source face's comments and version history go.
	// Readers of the target face can see them after the conversion.
	Moves []ConversionMove `json:"moves"`
}

// ConversionMove is one source face and the target face it becomes.
type ConversionMove struct {
	SourceFace string `json:"source_face"`
	TargetFace string `json:"target_face"`
}

// CopyOnSuccess is the operator's follow-through for a successful copy.
type CopyOnSuccess struct {
	// Message is the confirmation toast; empty means the copy's label.
	Message string `json:"message,omitempty"`
	// Landing is where the client goes afterwards.
	Landing CopyLanding `json:"landing"`
}

// CopyLanding is a copy's landing target, mirroring metamodel.CopyLanding
// with the default spelled out so a client never has to infer it.
type CopyLanding struct {
	// Mode is "written" (the face the copy wrote), "stay" (reload in
	// place), "world" or "face" (see the field of that name).
	Mode  string `json:"mode"`
	World string `json:"world,omitempty"`
	Face  string `json:"face,omitempty"`
}

// CopyResult reports what an invoked copy produced.
type CopyResult struct {
	Reference string `json:"reference,omitempty"`
	Preview   string `json:"preview,omitempty"`
	Version   int    `json:"version,omitempty"`
	Sequence  int    `json:"sequence,omitempty"`
	// Definition is the name that was invoked.
	Definition string `json:"definition"`
	// EntityID is the entity whose face was written.
	EntityID string `json:"entityId"`
	// Face is the coordinate of the face that was written. Empty means the
	// default state.
	Face string `json:"face"`
	// Created is true when the copy brought the target face into existence
	// rather than overwriting one — the difference between "published for the
	// first time" and "re-published".
	Created bool `json:"created"`
	// Warnings reports a step after the copy that failed, such as an
	// automation's side effect (`follow_up_failed`). The copy itself was
	// written.
	Warnings []Warning `json:"warnings,omitempty"`
}

// GanttResponse is the payload of GET /api/v1/_gantts/{id}: the gated,
// folded containment forest. Truncated is true when the node cap cut the
// emission short; it is computed on the ACL-filtered tree only, so it can
// never disclose that hidden nodes exist.
type GanttResponse struct {
	Roots     []GanttNode `json:"roots"`
	Truncated bool        `json:"truncated,omitempty"`
}

// GanttNode is one entity in the gantt tree. Planned (the entity's own
// declared window) and Rolled (the envelope of its descendants) are separate
// on purpose: merged, a child escaping its parent's window — the breach the
// view exists to show — would be silently absorbed. Nodes carry no relation
// properties: edge meta has no redaction on this path.
type GanttNode struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Face is the content state the node was read at, absent for a faceless
	// type. A client writing the node's dates addresses `id@face`, so the
	// write lands on the face the chart showed.
	Face  string `json:"face,omitempty"`
	Title string `json:"title,omitempty"`
	Color string `json:"color,omitempty"`
	// Planned is the entity's own start/end, absent when it declares none.
	Planned *GanttSpan `json:"planned,omitempty"`
	// Rolled is the descendants' envelope, absent for a childless node.
	Rolled *GanttSpan `json:"rolled,omitempty"`
	// Committed is an externally promised deadline (date string), or "".
	Committed string      `json:"committed,omitempty"`
	Breach    GanttBreach `json:"breach,omitzero"`
	// InCycle marks a node a containment loop closes back onto, under
	// on_cycle:"mark". The node renders in place with its first parent; the
	// edge that returned to it is cut, and HasMoreChildren reports that
	// withholding. Set only under that policy — "error" never returns a body
	// and "prune" omits the component entirely. Computed on the gated tree,
	// so it never signals a loop running through entities the principal
	// cannot see.
	InCycle  bool        `json:"in_cycle,omitempty"`
	Children []GanttNode `json:"children,omitempty"`
	// HasMoreChildren is true when this node has children the response does
	// not carry (the depth cap or node budget withheld them). Without it a
	// depth-capped node is byte-identical to a genuine leaf — Children is
	// omitempty — so a consumer could not tell a complete subtree from a
	// withheld one. Computed on the gated tree: it never reflects hidden
	// entities. Distinct from Truncated, which is the budget-cut signal for
	// the response as a whole.
	HasMoreChildren bool `json:"has_more_children,omitempty"`
	// Props carries the values of the gantt's configured tooltip properties,
	// keyed by property name. Values are read from the REDACTED entity, so a
	// `visible:`-hidden property is simply absent — never blank-but-present.
	Props map[string]string `json:"props,omitempty"`
}

// GanttSpan is a date interval; either bound may be empty.
type GanttSpan struct {
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// GanttBreach flags a rolled span escaping the planned window, per direction.
type GanttBreach struct {
	Before bool `json:"before,omitempty"`
	After  bool `json:"after,omitempty"`
}

// IsZero lets omitzero keep an empty breach off the wire.
func (b GanttBreach) IsZero() bool { return !b.Before && !b.After }

// TaskItemConversionOffer is one task-item recipe offered from an entity.
// Item is what the editor does with the item afterwards: `link` or `remove`.
type TaskItemConversionOffer struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	To      string `json:"to"`
	Item    string `json:"item"`
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

// TaskItemConversionPreview names the required target fields a task-item
// recipe leaves empty.
type TaskItemConversionPreview struct {
	TargetType string   `json:"target_type"`
	Required   []string `json:"required"`
}

// TaskItemConversionResult identifies the entity a task-item conversion
// created, so the editor can link or remove the item.
type TaskItemConversionResult struct {
	Definition string `json:"definition"`
	EntityID   string `json:"entity_id"`
	EntityType string `json:"entity_type"`
	Face       string `json:"face,omitempty"`
	Title      string `json:"title"`
	Item       string `json:"item"`
	// Warnings are the create's soft conditions, and a failure of a step
	// after the commit. The entity exists either way.
	Warnings []Warning `json:"warnings,omitempty"`
}

// SankeyResponse is the payload of GET /api/v1/_sankeys/{id}: the gated nodes
// of the diagram's columns and the links among them. Truncated is true when
// the node cap cut the list short; it is computed on the ACL-filtered set
// only, so it never discloses that hidden nodes exist.
type SankeyResponse struct {
	Nodes     []SankeyNode `json:"nodes"`
	Links     []SankeyLink `json:"links"`
	Truncated bool         `json:"truncated,omitempty"`
}

// SankeyNode is one entity in the diagram, read through the row gate and
// redacted before any property is read.
type SankeyNode struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Face is the content state the node was read at, absent for a faceless type.
	Face  string `json:"face,omitempty"`
	Title string `json:"title,omitempty"`
	// Tone is the value of the type's color_by property, or "".
	Tone string `json:"tone,omitempty"`
	// SortKey is the value of the type's order property, or "".
	SortKey string `json:"sort_key,omitempty"`
	// Pips are the related entities the principal may read, up to the type's
	// pips max, ordered by id.
	Pips []SankeyPip `json:"pips,omitempty"`
	// PipsMore counts the readable related entities beyond Pips.
	PipsMore int `json:"pips_more,omitempty"`
}

// SankeyPip is one related entity drawn as a dot beside a node. It is read
// through the row gate and redacted like a node.
type SankeyPip struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Face  string `json:"face,omitempty"`
	Title string `json:"title,omitempty"`
	// Tone is the value of the pips' color_by property, or "".
	Tone string `json:"tone,omitempty"`
}

// SankeyLink is one relation between two nodes of the response. Source is the
// relation's tail, whichever column it sits in.
type SankeyLink struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	Relation string `json:"relation"`
}
