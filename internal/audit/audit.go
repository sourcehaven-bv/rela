// Package audit records every entity and relation write performed by
// the project as an append-only JSONL stream. It is *forensic*, not
// authoritative — the store is the source of truth. Audit records
// answer "what changed, when, and (best-effort) on whose behalf".
//
// The package exposes a single-method [Audit] interface plus three
// backends ([Nop], [Memory], [Filesystem]). Manager calls
// [Audit.Record] on every successful write; the per-call attribution
// ([principal.Principal] for "who", [WithTriggeredBy] for "what
// engine path") is carried via [context.Context] and read here.
//
// See [PLAN-XKMJ] in the tickets tree for the full design and the
// acceptance criteria each constructor / helper here satisfies.
package audit

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// Op constants — the values that appear in Record.Op. Stable wire
// contract; downstream readers (jq, tail) match on these literals.
const (
	OpCreateEntity   = "create-entity"
	OpUpdateEntity   = "update-entity"
	OpDeleteEntity   = "delete-entity"
	OpRenameEntity   = "rename-entity"
	OpConvertEntity  = "convert-entity"
	OpCreateRelation = "create-relation"
	OpUpdateRelation = "update-relation"
	OpDeleteRelation = "delete-relation"
	// OpAppendRecords is one append of record rows, a ledger reversal
	// included. Subject has Kind "record", the record type and the id of the
	// first row; Summary names the row count, the last row id, the owners
	// and any ledger transactions. One line covers the whole batch.
	OpAppendRecords = "append-records"
	// OpUpdateRecord and OpDeleteRecord are changes to a row of a mutable
	// record type (TKT-ERO2X5G). Subject has Kind "record", the record type
	// and the row id.
	OpUpdateRecord = "update-record"
	OpDeleteRecord = "delete-record"

	// OpDeniedWrite records a write attempt that the ACL refused.
	// Subject names the would-be target (entity type or relation type);
	// Summary carries the deny rule_kind / rule_id / reason and the
	// attempted op (one of the Op* above). Forensic: denials answer
	// "what did this user try to do that they weren't allowed to?"
	// A record of [WriteModeRefusal] has no Subject, only the operation in
	// Summary.
	OpDeniedWrite = "denied-write"

	// OpACLBypass records a write that skipped the ACL deny because it ran
	// through an elevated automation handle (rela.bypass_acl — TKT-D8T148).
	// Subject names the target; Summary carries acl_bypass=true + the genuine
	// write op. The Principal is the REAL triggering identity (not a system
	// user) so "who caused this elevated write" stays answerable; TriggeredBy
	// carries automation:<name>. Forensic: isolate every elevated write with
	// `op == "acl-bypass"`.
	OpACLBypass = "acl-bypass"

	// OpACLBypassRead records that an elevated automation closure
	// (rela.bypass_acl) performed at least one RAW READ — TKT-ACSBSA.
	//
	// Separate from OpACLBypass because the two answer different questions
	// and have different blast radii: a bypass WRITE changed the graph and
	// names its subject; a bypass READ changed nothing but may have
	// disclosed anything. Folding reads into "acl-bypass" would silently
	// change what every existing `op == "acl-bypass"` query means.
	//
	// Emitted ONCE PER CLOSURE, not per read: one admin.list_entities can
	// traverse the entire graph, so a per-row record would be an unbounded
	// synchronous write on a read path. Subject is deliberately EMPTY and no
	// entity data is recorded — the read set is unbounded, and logging it
	// would copy ACL-protected content into the audit log, a wider
	// disclosure than the read itself. Summary carries acl_bypass_read=true
	// plus the admin bindings used. The Principal is the REAL triggering
	// identity; TriggeredBy carries automation:<name>. Isolate elevated
	// reads with `op == "acl-bypass-read"`.
	//
	//nolint:gosec // G101 false positive: an audit op name, not a credential.
	OpACLBypassRead = "acl-bypass-read"

	// OpACLQuery records an execution of an effective-access query
	// (`rela acl who-can`) — a read that produces a confidentiality
	// attestation: who may act on an entity, and by which roles, groups and
	// graph edges (TKT-M86UY8, CONTROL-8-15).
	//
	// Subject names the entity queried; Summary carries the verb. The RESULT
	// is deliberately NOT recorded: the answer is a list of principals and
	// the routes by which they hold access, and copying that into the audit
	// log would duplicate the disclosure rather than record it — the same
	// rule OpACLBypassRead applies to elevated reads.
	//
	// Worth logging because the output is exactly the reconnaissance an
	// attacker with shell access wants before choosing a target, and exactly
	// the question an investigator asks afterwards. Isolate with
	// `op == "acl-query"`.
	OpACLQuery = "acl-query"

	// OpHistoryReveal records that a holder of acl.PermHistoryReadRedacted
	// read a historical entity version with the redaction OVERRIDDEN --
	// TKT-LVSPSB. The permission exists so a small audited group can see
	// frozen field values (salary/PII class, TKT-73C6B2) that are hidden from
	// ordinary readers; without this record, "who saw which hidden historical
	// values, and when" was unanswerable, since internal/audit otherwise logs
	// only writes.
	//
	// Separate op rather than a flag on an existing one, for the same reason
	// OpACLBypassRead is separate from OpACLBypass: folding a read into an
	// existing op silently changes what every stored query for that op means.
	//
	// Distinct from OpACLBypassRead despite the family resemblance -- no
	// bypass_acl closure is involved, and reusing that op would pollute a
	// forensic query about elevated automation with ordinary auditor traffic.
	// Unlike OpACLBypassRead this record DOES carry a Subject: a bypass
	// closure's read set is unbounded (one admin.list_entities can walk the
	// graph), while a reveal is one entity at one version -- bounded, known,
	// and worth naming.
	//
	// Recorded ONLY on the reveal arm: an ordinary, redacted history read
	// emits nothing. A record that appeared for every read would bury the
	// privileged ones it exists to surface.
	//
	// Subject names the entity (Type from the stored SNAPSHOT, never the
	// caller-supplied URL segment, so the recorded type cannot be spoofed);
	// Summary carries the version. The revealed VALUES are never recorded, and
	// neither are the revealed field NAMES -- that list is a map of what the
	// policy hides, which is close to the thing being protected. Isolate with
	// `op == "history-reveal"`.
	OpHistoryReveal = "history-reveal"

	// OpPurgeVersion records an operator hard-delete of version snapshot rows
	// (TKT-BW6UUL) — the deliberate, irreversible exception to append-only
	// history, for compliance redaction. Subject names the entity/relation whose
	// lineage was purged; Summary carries the count, the vseq(s) or content-hash
	// targeted, and the operator's --reason. The purged CONTENT is never recorded
	// (that would defeat the purge); this record is the surviving forensic trail
	// showing who purged what and why. Isolate with `op == "purge-version"`.
	OpPurgeVersion = "purge-version"

	// OpTagVersion records setting or moving a version tag (TKT-VO6VG9): a
	// name that points at one entity version, kept beside the history.
	// Subject names the entity; Summary is `tag="<name>" version=<n>`, where
	// n is the ordinal the tag now points at. Tagging the current state and
	// tagging a numbered version record the same shape. Isolate with
	// `op == "version-tag"`.
	OpTagVersion = "version-tag"

	// OpUntagVersion records deleting a version tag. Subject names the
	// entity; Summary is `tag="<name>"`. Isolate with
	// `op == "version-untag"`.
	OpUntagVersion = "version-untag"

	// OpAttachRender records a rendered document or list attached to a file
	// property by rela.attach_render (TKT-1TS55R). Subject names the entity;
	// Summary carries the property, the stored file name, its SHA-256, size
	// and what was rendered. The property write itself is recorded as usual
	// by the entitymanager; this record is the one that ties the stored
	// bytes to their source, and it is append-only, unlike the stored hash.
	// Isolate with `op == "attach-render"`.
	OpAttachRender = "attach-render"

	// OpCopyState records one invocation of a declared COPY DEFINITION —
	// a mapped write of one entity content state (face) into another
	// (TKT-C1XUA8). Subject names the TARGET face; Summary carries the
	// definition name, the source and target faces, and whether the target
	// was created.
	//
	// Shaped after OpPurgeVersion: it records WHAT was done to WHICH
	// subject and never the copied content. Unlike purge, it does NOT
	// bypass the Manager — a copy IS an entity write, so it goes through
	// the same audit hook that reads attribution from ctx and cannot be
	// forged by a caller.
	OpCopyState = "copy-state"

	// OpDataMigration records one applied data-migration file (TKT-0C57FS):
	// a bulk store-level rewrite that deliberately bypasses the
	// entitymanager (so no per-entity audit records exist for it). Summary
	// carries the file name, the from→to shape hashes and per-step counts;
	// migrated CONTENT is never recorded. Isolate with
	// `op == "data-migration"`.
	OpDataMigration = "data-migration"

	// OpConfigEdit records one save from the in-app Configure space
	// (TKT-F5NGMG), or one it refused: a rewrite of schema.yaml and/or
	// app.yaml by a principal holding config:edit. Summary carries
	// the sha256 of each file before and after, the changed key paths and
	// the migration file name, never file content. Isolate with
	// `op == "config-edit"`.
	OpConfigEdit = "config-edit"

	// OpDataGC records one garbage-collection pass (TKT-0C57FS) that
	// deleted schema-orphaned data after the drift grace period — deleted
	// property values, entities or relations of types the schema no longer
	// declares. Summary carries the ledger keys and counts, never content.
	// Isolate with `op == "data-gc"`.
	OpDataGC = "data-gc"

	// OpDataAdoptFace records one `rela migrate adopt-face` run (TKT-FTOENU):
	// a raw-store repair that moves stranded zero-coordinate rows onto a
	// declared face for a type that already has faces. Distinct from
	// OpDataMigration because no schema change is involved and no marker
	// moves — an audit reader must be able to tell the repair from the
	// migration. Summary carries the type, keying property, mapping and
	// count, never content.
	OpDataAdoptFace = "data-adopt-face"

	// OpRestoreEntity records the undo of a soft delete from the data-entry
	// Undo toast: the entity and its relations are back unchanged. The
	// matching delete is the earlier delete-entity record whose summary says
	// "deleted (undoable)".
	OpRestoreEntity = "restore-entity"

	// OpPurgeDeletedEntity records the garbage-collection job removing a
	// soft-deleted entity for real once the undo window has passed. The
	// Principal is the user who deleted it, with Tool "soft-delete-gc".
	OpPurgeDeletedEntity = "purge-deleted-entity"

	// OpPerfSeed records a `rela dev seed` run: a raw-store bulk load of
	// generated data (internal/perfseed). One record per run with the
	// profile, scale, seed and counts — never the content, which is
	// reproducible from those anyway.
	OpPerfSeed = "perf-seed"

	// OpFSImport records an import of a markdown project into a database:
	// `rela db load --data` into the project's own database, or
	// `rela db import-fs` into a new project (internal/fsimport). One record
	// per run with the counts, never the content, which is still in the
	// source files.
	OpFSImport = "fs-import"

	// OpConfigImport records a `rela db load` run storing a project's config
	// files in its project database, replacing the set it carried. One record
	// per run with the source and the file count, never file names or
	// contents.
	OpConfigImport = "config-import"

	// OpTokenSet and OpTokenDelete record `rela token set` and
	// `rela token delete` (TKT-01KZSO): which connection, never the token.
	// A refresh rela makes itself is not audited; it changes no grant.
	OpTokenSet    = "token-set"
	OpTokenDelete = "token-delete"

	// OpIDPRolesSet records the IdP webhook storing or clearing the asserted
	// roles of one principal (TKT-IZL6NX8), or the stored roles being erased
	// with the person: a delete, a rename, or `rela acl forget-idp-roles`
	// (summary roles=0). The subject is the bound user entity, when there is
	// one; the summary gives the role count, never the IdP subject or the
	// role names.
	OpIDPRolesSet = "idp-roles-set"

	// OpCloseProposal records a reviewer closing every pending op.
	OpCloseProposal = "close-proposal"

	// OpEraseProposals records that open or kept proposals lost what they held
	// of an entity, one face of it or a relation, or that the proposals of one
	// user were removed (TKT-K5NDTA8). The subject is that entity or relation,
	// and absent for a user. The summary gives the number of changesets and the
	// cause: delete, purge, sweep or forget-user. It never holds a value.
	OpEraseProposals = "erase-proposals"

	// OpRemoteResolve, OpRemoteDismiss and OpRemoteLink record a change to
	// a remote's conflict list (TKT-0FMYPEZ): a resolve to one side, a
	// dismiss of the entries the latest rule left, and the link of an
	// uncertain create to a remote row. The subject is the local row; the
	// summary names the remote, the field, the side or the remote address,
	// and never a value.
	// OpAuditPrune records a `rela audit prune` run on a SQL audit log: the
	// rows older than the retention cutoff were deleted. Summary carries the
	// cutoff, the count and the last pruned sequence number. The log keeps
	// that row's hash as its anchor, so the chain still verifies from there.
	OpAuditPrune = "audit-prune"

	// OpAuditImport records a `rela audit import` run: records from JSONL
	// files were appended to a SQL audit log. Summary carries the file and
	// record counts. The imported records keep their own time, op and
	// principal; they enter the chain at the time of the import.
	OpAuditImport = "audit-import"

	// OpAuditRead records a read of the global audit view, the
	// data-entry /api/v1/_audit endpoint behind the audit:read permission.
	// Summary carries the cursor and the number of records served, never
	// their content. A holder of audit:read sees every entity's records, so
	// each such read is itself on the record.
	OpAuditRead = "audit-read"

	OpRemoteResolve = "remote-resolve"
	OpRemoteDismiss = "remote-dismiss"
	OpRemoteLink    = "remote-link"
)

// Subject identifies what an op acted on. Exactly one of {Type, ID}
// or {RelationType, FromID, ToID} is populated per record; readers
// switch on Kind.
//
//   - entity:   Kind="entity",   Type and ID populated, and Face for a
//     faced row.
//   - relation: Kind="relation", RelationType, FromID, ToID populated, and
//     FromFace for an edge whose tail is one face.
//
// Face and FromFace let a per-entity read show one face its own records:
// a record without them belongs to every face of the id.
//
// Rename ops leave Subject zero and populate [Record.Before] /
// [Record.After] instead — the schema needs to carry both identities
// because the entity's ID is the thing changing.
type Subject struct {
	Kind         string `json:"kind"`
	Type         string `json:"type,omitempty"`
	ID           string `json:"id,omitempty"`
	Face         string `json:"face,omitempty"`
	RelationType string `json:"relation_type,omitempty"`
	FromID       string `json:"from_id,omitempty"`
	FromFace     string `json:"from_face,omitempty"`
	ToID         string `json:"to_id,omitempty"`
}

// IsEntity reports whether s names an entity.
func (s *Subject) IsEntity() bool { return s.Kind == "entity" }

// IsRelation reports whether s names a relation.
func (s *Subject) IsRelation() bool { return s.Kind == "relation" }

// Record is one audit row in the JSONL stream.
//
// Subject / Before / After are pointers so encoding/json can honor
// omitempty — non-face struct fields would marshal as
// `"subject":{}` even when zero. Rename ops populate Before/After
// and leave Subject nil; every other op populates Subject and
// leaves Before/After nil.
type Record struct {
	Time        time.Time           `json:"time"`
	Op          string              `json:"op"`
	Subject     *Subject            `json:"subject,omitempty"`
	Before      *Subject            `json:"before,omitempty"`
	After       *Subject            `json:"after,omitempty"`
	Principal   principal.Principal `json:"principal"`
	TriggeredBy string              `json:"triggered_by,omitempty"`
	// AssertedBy is the OS user who asserted Principal with `--run-as`
	// (see [WithAssertedBy]); empty for a principal that was not
	// self-asserted.
	AssertedBy string `json:"asserted_by,omitempty"`
	Summary    string `json:"summary,omitempty"`
	// Flow, Run and Step name the flow step the write ran in (see
	// [WithFlowStep] and [Stamp]); empty outside a flow.
	Flow string `json:"flow,omitempty"`
	Run  string `json:"run,omitempty"`
	Step string `json:"step,omitempty"`
	// By is the principal who started or cancelled the run by hand, for a
	// write the flow engine makes on that request (see [FlowStep]).
	By string `json:"by,omitempty"`
	// Source is the kind of actor that produced the record ([SourceOf]).
	// The sinks fill it in when it is empty.
	Source string `json:"source,omitempty"`
	// ProposedBy names the accepted changeset the write comes from (see
	// [WithProposal]); nil for a direct write.
	ProposedBy *Proposal `json:"proposed_by,omitempty"`
	// Values are the old and new values of the properties an
	// update_entity record names (TKT-60J7BMC). They are never part of the
	// record's JSON, so they reach neither the hash chain, the JSONL sink
	// nor the audit read: a database log keeps them beside the row, and
	// only the gated change list reads them.
	Values []FieldChange `json:"-"`
}

// MaxFieldValueBytes caps the JSON of one kept value. A longer value is
// kept as [FieldChange.Elided], so a large text property cannot swell the
// log.
const MaxFieldValueBytes = 2048

// FieldChange is one property's change in a write. Old and New are JSON,
// "null" for an unset property. Elided reports that a value was too large
// to keep, and then neither is set.
type FieldChange struct {
	Name   string          `json:"name"`
	Old    json.RawMessage `json:"old,omitempty"`
	New    json.RawMessage `json:"new,omitempty"`
	Elided bool            `json:"elided,omitempty"`
}

// FieldChanges returns the changes between two property maps for names,
// in the order given. A value that does not encode or is larger than
// [MaxFieldValueBytes] makes its change elided.
func FieldChanges(oldProps, newProps map[string]any, names []string) []FieldChange {
	out := make([]FieldChange, 0, len(names))
	for _, n := range names {
		oldJSON, oerr := json.Marshal(oldProps[n])
		newJSON, nerr := json.Marshal(newProps[n])
		if oerr != nil || nerr != nil || len(oldJSON) > MaxFieldValueBytes || len(newJSON) > MaxFieldValueBytes {
			out = append(out, FieldChange{Name: n, Elided: true})
			continue
		}
		out = append(out, FieldChange{Name: n, Old: oldJSON, New: newJSON})
	}
	return out
}

// SubjectQuery names the records a database log's ForEntity reads: those of one face
// of an entity, with one of the listed ops.
type SubjectQuery struct {
	ID string
	// Face is the face to read; '' for an unfaced type. Records stored
	// without a face belong to every face and are read too.
	Face string
	// Ops lists the ops to read. Empty reads nothing.
	Ops []string
}

// Entry is one stored record and its seq, the position a database log gave
// it. A reader pages by seq.
type Entry struct {
	Seq    int64
	Record Record
}

// Audit is the package's published sink shape — not a consumer-side
// abstraction. Three sibling backends ([Nop], [Memory], [Filesystem])
// implement it; consumers (today: entitymanager.Deps.Audit) take it
// by value. This is the io.Writer pattern, not the Repository
// pattern: the interface IS the contract, and moving it
// consumer-side would force every consumer to redeclare the same
// single method.
//
// The no-return-value signature reflects the project rule that
// audit failure must never block an entity write — backends
// self-log via slog.Error when a record cannot be persisted.
type Audit interface {
	Record(rec Record)
}

// copyCreatedSuffix ends the summary of a copy-state record whose copy
// created its target face.
const copyCreatedSuffix = " (created=true)"

// CopyStateSummary is the summary of a copy-state record: the copy's name,
// its source and target labels, and whether it created the target face.
// [StartsLifecycle] reads the last part back.
func CopyStateSummary(name, from, to string, created bool) string {
	return fmt.Sprintf("copy %q: %s -> %s (created=%t)", name, from, to, created)
}

// StartsLifecycle reports whether rec begins a lifecycle of the entity
// subject s it names: a create of it, a copy that created that face, or a
// rename or conversion into it (s is the After).
func StartsLifecycle(rec Record, s *Subject) bool {
	if s == nil {
		return false
	}
	switch s {
	case rec.Subject:
		return rec.Op == OpCreateEntity ||
			(rec.Op == OpCopyState && strings.HasSuffix(rec.Summary, copyCreatedSuffix))
	case rec.After:
		return rec.Op == OpRenameEntity || rec.Op == OpConvertEntity
	}
	return false
}
