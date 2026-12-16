package pgstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/canonical"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// WriteVersion implements store.VersionWriter: it persists one synchronously
// captured version (rename/delete). The schema-dedup INSERT and the
// entity_versions INSERT run in one transaction so the version row is
// all-or-nothing (no orphaned schema_versions row, no half-write across a
// crash). The content hash is computed here from the snapshot.
func (v *VersionStore) WriteVersion(ctx context.Context, in store.VersionInput) error {
	tx, err := v.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	if _, err := insertVersion(ctx, tx, in, contentHashOf(in)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ensureSchemaVersion inserts the render-schema projection if its hash is not
// already present. Deduped by the schema_versions PK, so an unchanged
// (render-relevant) metamodel across many captures stores exactly one row.
func ensureSchemaVersion(ctx context.Context, q DBTX, hash string, projection []byte) error {
	const ins = `INSERT INTO schema_versions (hash, projection) VALUES ($1, $2)
	             ON CONFLICT (hash) DO NOTHING`
	_, err := q.Exec(ctx, ins, hash, projection)
	return err
}

// contentAtArg is the content_at argument of a version insert: NULL for a zero
// time, which the insert replaces with the capture time.
func contentAtArg(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// insertVersion writes one entity_versions row within q (a pool conn or tx)
// and returns its vseq. The caller supplies the content hash; vseq/created_at
// default in SQL.
func insertVersion(ctx context.Context, q DBTX, in store.VersionInput, contentHash string) (int64, error) {
	props, err := marshalProps(in.Properties)
	if err != nil {
		return 0, err
	}
	if err = ensureSchemaVersion(ctx, q, in.SchemaHash, in.Projection); err != nil {
		return 0, fmt.Errorf("pgstore: ensure schema_version: %w", err)
	}
	var prev *string
	if in.Op == store.VersionOpRename && in.PrevID != "" {
		prev = &in.PrevID
	}
	var prevFace *string
	if in.Op == store.VersionOpRename && in.PrevID != "" && in.HasPrevFace {
		value := string(in.PrevFace)
		prevFace = &value
	}
	o := originColumns(in.Origin)
	o.proposal = in.Proposal.Column()
	const ins = `
		INSERT INTO entity_versions
		    (entity_id, face, op, prev_id, prev_face, type, content, properties, content_hash,
		     schema_hash, principal_user, principal_tool, triggered_by,
		     origin_kind, origin_source, origin_source_face, origin_source_type,
		     origin_definition, proposal, content_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19,
		        COALESCE($20::timestamptz, now()))
		RETURNING vseq`
	var vseq int64
	err = q.QueryRow(ctx, ins,
		in.EntityID, string(in.Face), string(in.Op), prev, prevFace, in.Type, in.Content,
		props, contentHash,
		in.SchemaHash, in.PrincipalUser, in.PrincipalTool, in.TriggeredBy,
		o.kind, o.source, o.sourceFace, o.sourceType, o.definition, o.proposal, contentAtArg(in.ContentAt)).Scan(&vseq)
	return vseq, err
}

// originCols is a store.Origin as nullable SQL values. Grouped in a struct
// rather than returned as five bare *string results: five same-typed returns
// at a call site are a swap waiting to happen, and the columns travel together
// through every query in this package.
type originCols struct {
	kind       *string
	source     *string
	sourceFace *string
	sourceType *string
	definition *string
	// proposal is the stored [store.Proposal], the same write's other
	// provenance column. originColumns and scanOrigin leave it alone.
	proposal *string
}

// originColumns splits a store.Origin into its nullable SQL values. A zero
// Origin is all-NULL — the "direct edit" encoding (see migration 0013). An
// empty component of a NON-zero origin also stays NULL, so "not applicable"
// and "empty string" do not collide.
func originColumns(o store.Origin) originCols {
	if o.IsZero() {
		return originCols{}
	}
	var c originCols
	k := string(o.Kind)
	c.kind = &k
	if o.Source != "" {
		c.source = &o.Source
	}
	if o.SourceFace != "" {
		c.sourceFace = &o.SourceFace
	}
	if o.SourceType != "" {
		c.sourceType = &o.SourceType
	}
	if o.Definition != "" {
		c.definition = &o.Definition
	}
	return c
}

// scanOrigin assembles a store.Origin from its nullable columns. All-NULL
// yields the zero Origin, i.e. a direct edit.
func scanOrigin(c originCols) store.Origin {
	var o store.Origin
	if c.kind != nil {
		o.Kind = store.OriginKind(*c.kind)
	}
	if c.source != nil {
		o.Source = *c.source
	}
	if c.sourceFace != nil {
		o.SourceFace = *c.sourceFace
	}
	if c.sourceType != nil {
		o.SourceType = *c.sourceType
	}
	if c.definition != nil {
		o.Definition = *c.definition
	}
	return o
}

// originColumnCount is how many SQL columns an originCols occupies, so callers
// can size a scan-target slice without calling scanTargets twice.
const originColumnCount = 6

// scanTargets returns the address list for scanning origin columns, in
// the column order every SELECT in this package uses.
func (c *originCols) scanTargets() []any {
	return []any{&c.kind, &c.source, &c.sourceFace, &c.sourceType, &c.definition, &c.proposal}
}

// contentHashOf hashes a version's content the same way the live entity is
// hashed, so the sweep's dedup and purge's live-row check compare like with
// like.
//
// The FACE IS PART OF THE HASH, and that is load-bearing (TKT-C1XUA8).
// canonical.HashEntity folds it in when non-zero, so two faces holding
// byte-identical content hash DIFFERENTLY. Dropping it here — as this
// function did while only the default face was versioned, where it made no
// difference — would silently defeat that: the sweep's dedup would compare a
// published capture against the draft's identical hash and skip it, producing
// a MISSING version rather than a duplicate, and a purge ForceLive tombstone
// on one face would suppress a legitimate capture on its sibling.
func contentHashOf(in store.VersionInput) string {
	return canonical.HashEntity(entity.Entity{
		ID:         in.EntityID,
		Face:       in.Face,
		Type:       in.Type,
		Properties: in.Properties,
		Content:    in.Content,
	})
}

// --- store.HistoryReader ---

// lineage returns the ordered list of entity ids that make up an id's history,
// oldest first, by walking op=rename rows backward. The result always ends with
// the queried id. A rename records a row for the NEW id carrying prev_id=oldID,
// so we follow prev_id links from the newest known id back to the origin.
//
// # ID reuse and vseq fencing
//
// rela permits id reuse: a rename A→B frees id A, which a later, unrelated
// entity may reclaim. So "all rows with entity_id = A" is NOT a lineage — it can
// mix the pre-rename A (which became B) with a brand-new A. Every segment is
// therefore fenced by a vseq upper bound: a rename row (entity_id=B, prev_id=A,
// vseq=V) means A belonged to THIS lineage only for vseq < V (strictly: A's rows
// up to but not including the rename that renamed a value INTO B; the rename row
// itself lives under B). The recursive walk carries that bound down each hop, so
// a reclaimed id contributes only its in-window rows.
//
// lineageCTE is the shared recursive term producing (entity_id, face, lo, hi)
// rows. hi is the exclusive vseq upper bound for that id/face in this lineage
// (NULL = no upper bound, i.e. the head). $1/$2 are the queried ID and face.
// Ordinary renames keep the face coordinate; conversions can change it and
// carry that edge explicitly in prev_face. NULL prev_face means a legacy
// same-face rename. Both lifecycle fences follow the predecessor coordinate,
// so reused IDs or faces cannot merge unrelated histories.
const lineageCTE = `
	WITH RECURSIVE lin(entity_id, face, lo, hi) AS (
	    -- Head: the queried ID/face. Its CURRENT lifecycle starts strictly after
	    -- the most recent rename that moved this coordinate AWAY — before
	    -- that, the id belonged to an earlier, unrelated entity that has since
	    -- been renamed off it. lo is that boundary (0 if the id was never renamed
	    -- away). Unbounded above (hi = NULL). COLLATE "C" matches
	    -- entity_versions.entity_id (both recursive terms must agree, else 42P21).
	    SELECT CAST($1 AS text) COLLATE "C",
	           CAST($2 AS text) COLLATE "C",
	           COALESCE((SELECT max(vseq) FROM entity_versions
	                     WHERE prev_id = $1 AND op = 'rename'
	                       AND COALESCE(prev_face, face) = CAST($2 AS text) COLLATE "C"), 0),
	           CAST(NULL AS bigint)
	    UNION
	    -- Each hop: the rename row that renamed some predecessor INTO the current
	    -- id. The predecessor's rows belong to this lineage in [its own
	    -- rename-away boundary, this rename's vseq). hi = r.vseq (exclusive upper);
	    -- lo = the predecessor's most-recent earlier rename-away, so a
	    -- doubly-reused predecessor id is also fenced. Guard cycles via hi.
	    SELECT r.prev_id,
	           COALESCE(r.prev_face, r.face),
	           COALESCE((SELECT max(vseq) FROM entity_versions
	                     WHERE prev_id = r.prev_id AND op = 'rename' AND vseq < r.vseq
	                       AND COALESCE(prev_face, face) = COALESCE(r.prev_face, r.face)), 0),
	           r.vseq
	    FROM lin
	    JOIN entity_versions r
	      ON r.entity_id = lin.entity_id
	     AND r.face = lin.face
	     AND r.op = 'rename'
	     AND r.prev_id IS NOT NULL
	     AND (lin.hi IS NULL OR r.vseq < lin.hi)
	)`

// lineageWhere joins entity_versions rows to their fenced lineage segment: a row
// belongs if its entity_id is a segment and its vseq is within that segment's
// [lo, hi) window (lo exclusive lower, hi exclusive upper / NULL = unbounded).
// DISTINCT at the call site because a rename diamond could match a row twice.
func lineageWhere() string {
	return `
		JOIN lin ON lin.entity_id = ev.entity_id
		         AND ev.face = lin.face
		         AND ev.vseq > lin.lo
		         AND (lin.hi IS NULL OR ev.vseq < lin.hi)`
}

// ListVersions implements store.HistoryReader: the fenced lineage walk of
// one face. Ref{ID: id} is the implicit face of a faceless type. Each row
// carries the current lifecycle's version tags.
func (v *VersionStore) ListVersions(ctx context.Context, ref entity.Ref) ([]store.VersionMeta, error) {
	rows, err := listLineage(ctx, v.db, ref)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	tags, err := readTags(ctx, v.db, storeutil.LineageVseqs(rows))
	if err != nil {
		return nil, err
	}
	storeutil.ApplyTags(rows, tags)
	return storeutil.Metas(rows), nil
}

// listLineage reads the fenced lineage of one face through q, oldest first,
// with ordinals assigned. Each row also carries its vseq, the id it was
// captured under and its segment's upper fence, which the tag lifecycle rule
// needs.
func listLineage(ctx context.Context, q DBTX, ref entity.Ref) ([]storeutil.LineageRow, error) {
	// seg dedups the rename diamond by row identity. A row matched by two
	// segments gets the smaller fence; DISTINCT over (vseq, hi) would return
	// it twice with different fences and leave the choice to sort order.
	sel := lineageCTE + `,
		seg AS (
		    SELECT ev.vseq, min(lin.hi) AS hi
		    FROM entity_versions ev` + lineageWhere() + `
		    GROUP BY ev.vseq
		)
		SELECT ev.vseq, ev.op, ev.prev_id, ev.prev_face, ev.type, ev.content_hash, ev.schema_hash,
		       ev.principal_user, ev.principal_tool, ev.triggered_by, ev.face,
		       ev.origin_kind, ev.origin_source, ev.origin_source_face,
		       ev.origin_source_type, ev.origin_definition, ev.proposal,
		       ev.created_at, ev.entity_id, seg.hi
		FROM seg JOIN entity_versions ev ON ev.vseq = seg.vseq
		ORDER BY ev.vseq ASC`
	rows, err := q.Query(ctx, sel, ref.ID, string(ref.Face))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []storeutil.LineageRow
	for rows.Next() {
		r, err := scanLineageRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return storeutil.FinishLineage(out), nil
}

// readTags returns the tag rows on any of vseqs.
func readTags(ctx context.Context, q DBTX, vseqs []int64) ([]storeutil.TagRow, error) {
	if len(vseqs) == 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx,
		`SELECT vseq, name FROM version_tags WHERE vseq = ANY($1) ORDER BY vseq, name`, vseqs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storeutil.TagRow
	for rows.Next() {
		var t storeutil.TagRow
		if err := rows.Scan(&t.Vseq, &t.Name); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetVersion implements store.HistoryReader. version is a 1-based ordinal over
// the face's fenced lineage ordered by vseq, so version 1 of draft and
// version 1 of published are different snapshots. NOTE: the ordinal is only
// meaningful relative to a ListVersions read taken at the same time — the
// lineage is append-only, so an ordinal a caller already holds stays valid,
// but callers should treat it as a cursor into a specific ListVersions
// result.
func (v *VersionStore) GetVersion(
	ctx context.Context, ref entity.Ref, version int,
) (*store.VersionSnapshot, error) {
	id, p := ref.ID, ref.Face
	if version < 1 {
		return nil, store.ErrNotFound
	}
	sel := lineageCTE + `
		SELECT ev.op, ev.prev_id, ev.prev_face, ev.type, ev.content_hash, ev.schema_hash,
		       ev.principal_user, ev.principal_tool, ev.triggered_by, ev.face,
		       ev.origin_kind, ev.origin_source, ev.origin_source_face,
		       ev.origin_source_type, ev.origin_definition, ev.proposal,
		       ev.created_at,
		       ev.content, ev.properties, sv.projection
		FROM entity_versions ev` + lineageWhere() + `
		JOIN schema_versions sv ON sv.hash = ev.schema_hash
		ORDER BY ev.vseq ASC
		OFFSET $3 LIMIT 1`
	row := v.db.QueryRow(ctx, sel, id, string(p), version-1)

	var (
		snap     store.VersionSnapshot
		op       string
		prev     *string
		prevFace *string
		face     string
		props    []byte
		oc       originCols
	)
	scanArgs := make([]any, 0, 13+originColumnCount)
	scanArgs = append(scanArgs, &op, &prev, &prevFace, &snap.Type, &snap.ContentHash, &snap.SchemaHash,
		&snap.PrincipalUser, &snap.PrincipalTool, &snap.TriggeredBy, &face)
	scanArgs = append(scanArgs, oc.scanTargets()...)
	scanArgs = append(scanArgs, &snap.CreatedAt, &snap.Content, &props, &snap.Projection)
	err := row.Scan(scanArgs...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	snap.Version = version
	snap.Face = entity.Face(face)
	snap.Op = store.VersionOp(op)
	snap.Origin = scanOrigin(oc)
	snap.Proposal = store.ParseProposal(oc.proposal)
	if prev != nil {
		snap.PrevID = *prev
	}
	if prevFace != nil {
		snap.PrevFace = entity.Face(*prevFace)
		snap.HasPrevFace = true
	} else if prev != nil {
		snap.PrevFace = snap.Face
	}
	if snap.Properties, err = unmarshalProps(props); err != nil {
		return nil, err
	}
	return &snap, nil
}

// scanLineageRow scans one row of listLineage: the version metadata, then the
// row's entity id and its segment's upper fence (NULL for the head).
func scanLineageRow(row scanner) (storeutil.LineageRow, error) {
	var (
		r        storeutil.LineageRow
		op       string
		prev     *string
		prevFace *string
		face     string
		oc       originCols
		created  time.Time
		hi       *int64
	)
	m := &r.Meta
	scanArgs := make([]any, 0, 13+originColumnCount)
	scanArgs = append(scanArgs, &r.Vseq, &op, &prev, &prevFace, &m.Type, &m.ContentHash, &m.SchemaHash,
		&m.PrincipalUser, &m.PrincipalTool, &m.TriggeredBy, &face)
	scanArgs = append(scanArgs, oc.scanTargets()...)
	scanArgs = append(scanArgs, &created, &r.EntityID, &hi)
	if err := row.Scan(scanArgs...); err != nil {
		return storeutil.LineageRow{}, err
	}
	m.Op = store.VersionOp(op)
	m.Face = entity.Face(face)
	m.Origin = scanOrigin(oc)
	m.Proposal = store.ParseProposal(oc.proposal)
	if prev != nil {
		m.PrevID = *prev
	}
	if prevFace != nil {
		m.PrevFace = entity.Face(*prevFace)
		m.HasPrevFace = true
	} else if prev != nil {
		m.PrevFace = m.Face
	}
	m.CreatedAt = created
	if hi != nil {
		r.Hi = *hi
	}
	return r, nil
}
