package visibility

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// WithHistory returns a copy of s that serves version history from h, the
// store's history handle (a backend keeps it beside the store), and version
// tags through tags. A nil h, or never calling it, leaves s without history:
// every history and tag read answers [store.ErrHistoryUnsupported]. A nil
// tags leaves s without tags only; a backend keeps both in one version
// store. schema, the metamodel the reader's policy was built from, serves
// versions of a type it no longer declares (see [snapshotEntity]); a nil
// schema refuses them.
func (s *ScriptReader) WithHistory(h store.HistoryReader, tags VersionTagReader, schema EntitySchema) *ScriptReader {
	c := *s
	c.history = h
	c.tags = tags
	c.schema = schema
	return &c
}

// EntitySchema is the part of the current schema that decides whether a
// version written under another type may be served. *metamodel.Metamodel
// satisfies it.
type EntitySchema interface {
	HasEntityType(name string) bool
	HasEntityProperty(entityType, property string) bool
}

// ErrVersionUnreadable is a version that exists in the lineage of an entity
// the caller may read, but cannot be served: a purge row, which keeps no
// content, or a version the gate on the live row does not cover (another
// face, a type the schema still declares, or a lifecycle before a delete).
// [store.ErrNotFound] stays the answer for a missing or hidden entity and
// for a version number the lineage does not have. The timeline lists every
// version's op, type and face to the same caller, so telling the two apart
// discloses nothing it does not.
var ErrVersionUnreadable = errors.New("version_unreadable")

// WithHistory is [ScriptReader.WithHistory] for the ungated reader.
func (r *UnrestrictedReader) WithHistory(
	h store.HistoryReader, tags VersionTagReader, schema EntitySchema,
) *UnrestrictedReader {
	c := *r
	c.history = h
	c.tags = tags
	c.schema = schema
	return &c
}

// EntityVersions returns the version timeline of the entity face addr names,
// oldest first, for a caller who may read that face now (TKT-EC7F65).
//
// The face is resolved by the same gated read as [ScriptReader.GetAddress],
// so a hidden, missing or deleted entity is [store.ErrNotFound], and the
// timeline is the lineage of the face that read served. A store that keeps no
// history answers [store.ErrHistoryUnsupported] before the address is looked
// at, so the answer does not depend on whether the entity exists.
func (s *ScriptReader) EntityVersions(ctx context.Context, addr string) ([]store.VersionMeta, error) {
	ctx = s.bind(ctx)
	return entityVersions(ctx, s.history, func() (*entity.Entity, error) {
		return s.res.addressAny(ctx, worldIn(ctx, s.world), addr)
	})
}

// EntityVersion returns the entity face addr names as it was at version n,
// with that version's metadata and the type it was written under. Gating is
// that of [ScriptReader.EntityVersions]; the snapshot is then redacted for
// the caller as the live type with the historical-subject marker
// (TKT-73C6B2), so a conditional `visible:` grant whose inputs the live graph
// cannot vouch for hides its field. A version that does not exist is
// [store.ErrNotFound]; one that exists but cannot be served is
// [ErrVersionUnreadable] (see [snapshotEntity]).
func (s *ScriptReader) EntityVersion(
	ctx context.Context, addr string, n int,
) (*entity.Entity, store.VersionMeta, error) {
	ctx = s.bind(ctx)
	v, err := entityVersion(ctx, s.history, s.schema, n, func() (*entity.Entity, error) {
		return s.res.addressAny(ctx, worldIn(ctx, s.world), addr)
	})
	if err != nil {
		return nil, store.VersionMeta{}, err
	}
	return s.redactVersion(ctx, v)
}

// redactVersion redacts v for the caller as a historical subject of the live
// type: the gate judged the live row, so the live type's `visible:` grants
// are the ones that apply, also to a version written under a former type.
// The served entity keeps the type the version was written with, and lists
// both the redacted properties and those [formerTypeSnapshot] dropped.
func (s *ScriptReader) redactVersion(ctx context.Context, v servedVersion) (*entity.Entity, store.VersionMeta, error) {
	red, ok := s.reader.(rowRedactor)
	if !ok {
		// Every Reader this package builds can redact a row. One that cannot
		// serves no snapshot, rather than an unredacted one.
		return nil, store.VersionMeta{}, store.ErrNotFound
	}
	asLive := *v.entity
	asLive.Type = v.liveType
	out := *red.RedactRow(affordances.WithHistoricalSubject(ctx), &asLive)
	out.Type = v.entity.Type
	merged := append(slices.Clone(out.Redacted), v.entity.Redacted...)
	slices.Sort(merged)
	out.Redacted = slices.Compact(merged)
	return &out, v.meta, nil
}

// EntityVersions is [ScriptReader.EntityVersions] without the gate.
func (r *UnrestrictedReader) EntityVersions(ctx context.Context, addr string) ([]store.VersionMeta, error) {
	return entityVersions(ctx, r.history, func() (*entity.Entity, error) {
		return r.GetAddress(ctx, addr)
	})
}

// EntityVersion is [ScriptReader.EntityVersion] without the gate or the
// redaction.
func (r *UnrestrictedReader) EntityVersion(
	ctx context.Context, addr string, n int,
) (*entity.Entity, store.VersionMeta, error) {
	v, err := entityVersion(ctx, r.history, r.schema, n, func() (*entity.Entity, error) {
		return r.GetAddress(ctx, addr)
	})
	if err != nil {
		return nil, store.VersionMeta{}, err
	}
	return v.entity, v.meta, nil
}

// EntityVersions denies, like every DenyReader read. A miss rather than
// [store.ErrHistoryUnsupported]: the refusal must look like the reads beside
// it, and a miss is never mistaken for an empty timeline.
func (DenyReader) EntityVersions(context.Context, string) ([]store.VersionMeta, error) {
	return nil, store.ErrNotFound
}

// EntityVersion denies, like every DenyReader read.
func (DenyReader) EntityVersion(context.Context, string, int) (*entity.Entity, store.VersionMeta, error) {
	return nil, store.VersionMeta{}, store.ErrNotFound
}

// entityVersions reads the timeline of the live face live returns.
func entityVersions(
	ctx context.Context, hr store.HistoryReader, live func() (*entity.Entity, error),
) ([]store.VersionMeta, error) {
	if hr == nil {
		return nil, store.ErrHistoryUnsupported
	}
	e, err := live()
	if err != nil {
		return nil, err
	}
	return hr.ListVersions(ctx, e.Ref())
}

// servedVersion is a version ready to serve, unredacted, with the type of
// the live row the gate judged.
type servedVersion struct {
	entity   *entity.Entity
	meta     store.VersionMeta
	liveType string
}

// entityVersion reads version n of the live face live returns, unredacted,
// through [snapshotEntity].
func entityVersion(
	ctx context.Context, hr store.HistoryReader, schema EntitySchema, n int, live func() (*entity.Entity, error),
) (servedVersion, error) {
	if hr == nil {
		return servedVersion{}, store.ErrHistoryUnsupported
	}
	cur, err := live()
	if err != nil {
		return servedVersion{}, err
	}
	snap, err := hr.GetVersion(ctx, cur.Ref(), n)
	if err != nil {
		return servedVersion{}, err
	}
	return snapshotEntity(ctx, hr, cur, snap, schema)
}

// snapshotEntity serves snap as the entity cur was at that version,
// unredacted, with the type it was written under.
//
// The gate ran for the live row, so a snapshot it does not cover is refused:
// another face, or another type the schema still declares (the cross-type
// leak the HTTP history API refuses too, RR-2S0ZP8). A type the schema no
// longer declares, renamed away or removed by a data migration, has no ACL
// of its own any more. The live type's ACL is the only one that covers the
// lineage, and history is read with today's ACL (DEC-TDEF3GD), so such a
// version is served, as the live type, by [formerTypeSnapshot].
func snapshotEntity(
	ctx context.Context, hr store.HistoryReader, cur *entity.Entity, snap *store.VersionSnapshot, schema EntitySchema,
) (servedVersion, error) {
	if snap.Face != cur.Face {
		return servedVersion{}, unreadable(snap, "it is of another face")
	}
	// A purge row keeps no content. Served, it would read as an entity whose
	// every field is empty, which a caller comparing against it would take
	// for real values.
	if snap.Op == store.VersionOpPurge {
		return servedVersion{}, unreadable(snap, "it was purged")
	}
	e := entity.New(cur.ID, snap.Type)
	e.Face = snap.Face
	e.Content = snap.Content
	e.UpdatedAt = snap.CreatedAt
	maps.Copy(e.Properties, snap.Properties)
	if snap.Type != cur.Type {
		if err := formerTypeSnapshot(ctx, hr, cur, snap, schema, e); err != nil {
			return servedVersion{}, err
		}
	}
	return servedVersion{entity: e, meta: snap.VersionMeta, liveType: cur.Type}, nil
}

// formerTypeSnapshot admits e, the snapshot of a type other than the live
// row's, or refuses it. The schema must no longer declare that type, and
// [migratedType] must find that a data migration changed it. The properties
// the live type does not declare are dropped and listed in e.Redacted,
// because the live type's `visible:` grants cannot judge them.
func formerTypeSnapshot(
	ctx context.Context, hr store.HistoryReader, cur *entity.Entity, snap *store.VersionSnapshot,
	schema EntitySchema, e *entity.Entity,
) error {
	if schema == nil {
		return unreadable(snap, fmt.Sprintf("it is of type %q and no schema is wired to check it", snap.Type))
	}
	if schema.HasEntityType(snap.Type) {
		return unreadable(snap, fmt.Sprintf("it is of type %q, which the schema declares", snap.Type))
	}
	metas, err := hr.ListVersions(ctx, cur.Ref())
	if err != nil {
		return err
	}
	if why := migratedType(snap, metas); why != "" {
		return unreadable(snap, why)
	}
	for name := range e.Properties {
		if !schema.HasEntityProperty(cur.Type, name) {
			delete(e.Properties, name)
			e.Redacted = append(e.Redacted, name)
		}
	}
	slices.Sort(e.Redacted)
	return nil
}

// migratedType returns why the versions after snap do not show a data
// migration changing its type, or "" when they do. A migration updates the
// row in place, so the sweep records the type change as an update. Before
// it, nothing but updates may follow snap: a rename may be a conversion,
// which moves content to another type with its own ACL. After it, a rename
// row may not change the type either, and the lifecycle must not end: a
// create, delete or purge row means the lineage may hold a reused id.
func migratedType(snap *store.VersionSnapshot, metas []store.VersionMeta) string {
	if snap.Op == store.VersionOpDelete {
		return "it is the last version of a deleted lifecycle"
	}
	changed, prev := false, snap.Type
	for _, m := range metas {
		switch {
		case m.Version <= snap.Version:
			continue
		case m.Op == store.VersionOpCreate, m.Op == store.VersionOpDelete, m.Op == store.VersionOpPurge:
			return fmt.Sprintf("version %d is a %s, so the lifecycle may not be this entity's", m.Version, m.Op)
		case m.Op == store.VersionOpRename && m.Type != prev:
			return fmt.Sprintf("version %d converted the entity to %s", m.Version, m.Type)
		case changed:
		case m.Op != store.VersionOpUpdate:
			return fmt.Sprintf("version %d is a %s before the type changed", m.Version, m.Op)
		case m.Type != snap.Type:
			changed = true
		}
		prev = m.Type
	}
	if !changed {
		return "no captured version shows its type change yet"
	}
	return ""
}

// unreadable is [ErrVersionUnreadable] for snap, with the reason.
func unreadable(snap *store.VersionSnapshot, why string) error {
	return fmt.Errorf("%w: version %d cannot be served: %s", ErrVersionUnreadable, snap.Version, why)
}

// VersionTagReader resolves a version tag to the tagged version's snapshot
// (TKT-VO6VG9), in one consistent read, and lists the entities a tag names
// (TKT-7LRUPB). The database backends' version stores satisfy it ([store.VersionTagLookup]
// and [store.VersionTagIndex]); absent tags are [store.ErrNotFound].
type VersionTagReader interface {
	VersionByTag(ctx context.Context, ref entity.Ref, name store.VersionTagName) (*store.VersionSnapshot, error)
	TaggedEntities(ctx context.Context, name store.VersionTagName, entityType string) ([]store.TaggedEntity, error)
}

// VersionByTag returns the entity face addr names as it was at the version
// tagged name, with that version's metadata. It is [ScriptReader.EntityVersion]
// at the tagged ordinal: the same gated read resolves the face, so a hidden
// entity is [store.ErrNotFound] exactly like a missing one, and the snapshot
// is redacted the same way. An absent tag is [store.ErrNotFound] too; a tag
// whose version cannot be served is [ErrVersionUnreadable].
func (s *ScriptReader) VersionByTag(
	ctx context.Context, addr string, name store.VersionTagName,
) (*entity.Entity, store.VersionMeta, error) {
	ctx = s.bind(ctx)
	v, err := versionByTag(ctx, s.history, s.tags, s.schema, name, func() (*entity.Entity, error) {
		return s.res.addressAny(ctx, worldIn(ctx, s.world), addr)
	})
	if err != nil {
		return nil, store.VersionMeta{}, err
	}
	return s.redactVersion(ctx, v)
}

// VersionByTag is [ScriptReader.VersionByTag] without the gate or the
// redaction.
func (r *UnrestrictedReader) VersionByTag(
	ctx context.Context, addr string, name store.VersionTagName,
) (*entity.Entity, store.VersionMeta, error) {
	v, err := versionByTag(ctx, r.history, r.tags, r.schema, name, func() (*entity.Entity, error) {
		return r.GetAddress(ctx, addr)
	})
	if err != nil {
		return nil, store.VersionMeta{}, err
	}
	return v.entity, v.meta, nil
}

// VersionByTag denies, like every DenyReader read.
func (DenyReader) VersionByTag(context.Context, string, store.VersionTagName) (
	*entity.Entity, store.VersionMeta, error,
) {
	return nil, store.VersionMeta{}, store.ErrNotFound
}

// versionByTag resolves the live face once, looks the tag up in its lineage,
// and serves that version through [entityVersion]. The live read runs first,
// so the tag lookup never touches a face the gate refused.
func versionByTag(
	ctx context.Context, hr store.HistoryReader, tags VersionTagReader, schema EntitySchema,
	name store.VersionTagName, live func() (*entity.Entity, error),
) (servedVersion, error) {
	if hr == nil || tags == nil {
		return servedVersion{}, store.ErrHistoryUnsupported
	}
	cur, err := live()
	if err != nil {
		return servedVersion{}, err
	}
	snap, err := tags.VersionByTag(ctx, cur.Ref(), name)
	if err != nil {
		return servedVersion{}, err
	}
	return snapshotEntity(ctx, hr, cur, snap, schema)
}
