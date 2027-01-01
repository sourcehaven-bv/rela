package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// copyEngine owns the copy operation: planning, authorization, target
// construction, edge planning and audit.
//
// # Why a separate type (Jeroen's call, TKT-WRLDAPI item 5)
//
// It is a decomposition, not a lint workaround. Copies are already a distinct
// operation — deliberately outside the ordinary-CRUD write contract — and this
// makes that boundary structural rather than conventional. Since TKT-IVSJV6
// removed the wide producer-side `EntityManager` interface, that contract is
// no longer one declared type: each consumer narrows to what it calls, and the
// copy path has its own ([CopyReader], [CopyGuard], [CopyReadGate]) rather
// than riding along on the CRUD ones. `Manager` was at 41 methods against a 40 load
// line, almost all of them private helpers; adding the copy-affordance query
// would have pinned it at the line rather than under it, and the load line is
// a ratchet to narrow, not a budget to spend.
//
// # It holds the Manager, and that is deliberate
//
// The engine needs `authorizeAndAudit`, which is Manager's and is shared with
// every other write path. Duplicating it here would be a second authorization
// implementation — the exact defect this feature's design refuses. So the
// engine composes the manager rather than replacing it.
//
// # planCopy and authorizeCopy stay UNEXPORTED
//
// That is load-bearing, not incidental. [CopiesForSource] computes each
// offer's `Allowed` by running those two — the same code the invoke runs — and
// that is the only reason the hint cannot drift from the write (RULING 11).
// Exporting them, or making invocability computable from outside this package,
// would let a caller answer the question a different way and reintroduce the
// two-authorization-sites defect.
type copyEngine struct {
	m *Manager
	// edges gates the edges a copy writes. Only [copyEngine.copyState] reads
	// it; the affordance probe ([copyInvocable]) plans no edges, because a
	// refused edge is skipped and so never changes whether a copy may run.
	edges CopyEdgeGate
	// checks runs `guard.validations`. Nil refuses every copy that names
	// rules; see [copyEngine.runCopyChecks].
	checks CopyChecker
}

// CopyEdgeGate decides which edges a copy may write for the acting
// principal. It is the read gate and the relation affordance gate that a
// hand-made relation write runs, which live above this package: a copy must
// never create or remove an edge the caller could not create or remove by
// hand.
//
// ReadablePeers is asked once per copy, the other methods once per relation
// type, never once per edge.
type CopyEdgeGate interface {
	// ReadablePeers reports which of ids the principal may read at some
	// face. An id missing from the result, or mapped to false, is a peer the
	// copy treats as nonexistent.
	ReadablePeers(ctx context.Context, ids []string) (map[string]bool, error)
	// RelationCreatable reports whether the relation affordance gate lets
	// the principal create a relType edge from target, the face the copy
	// writes.
	RelationCreatable(ctx context.Context, target *entity.Entity, relType string) (bool, error)
	// RelationRemovable reports whether the relation affordance gate lets
	// the principal remove a relType edge from target, the face the copy
	// writes as it is stored before the copy.
	RelationRemovable(ctx context.Context, target *entity.Entity, relType string) (bool, error)
}

// ungatedCopyEdges is the [CopyEdgeGate] of [Manager.CopyState]: every peer
// is readable and every relation type creatable and removable. The ACL check
// in [copyEngine.planCopyEdges] still runs.
type ungatedCopyEdges struct{}

func (ungatedCopyEdges) ReadablePeers(_ context.Context, ids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (ungatedCopyEdges) RelationCreatable(context.Context, *entity.Entity, string) (bool, error) {
	return true, nil
}

func (ungatedCopyEdges) RelationRemovable(context.Context, *entity.Entity, string) (bool, error) {
	return true, nil
}

// Copy errors. ErrUnknownCopy is caller input (4xx); the guard errors map to
// 403/422 exactly as the transition enforcer's do, because they ARE the
// transition enforcer's vocabulary (design doc §9.1: shared guard machinery,
// separate declaration).
var (
	// ErrUnknownCopy names a definition the metamodel does not declare. A
	// request may only invoke a definition BY NAME, so this is the whole of
	// "that copy does not exist" — never a hint that some other mapping
	// might work.
	ErrUnknownCopy = errors.New("entitymanager: no such copy definition")

	// ErrCopySourceMissing means the source face does not exist. Distinct
	// from a denial: the caller asked to copy something that is not there.
	ErrCopySourceMissing = errors.New("entitymanager: copy source face does not exist")

	// ErrCopyFileReference: a copy would give the target face a file
	// reference the source face does not hold (see confineFileValues).
	ErrCopyFileReference = errors.New("entitymanager: copy would mint a file reference")

	// ErrCopyTargetRequired: a cross-entity copy names its target id.
	ErrCopyTargetRequired = errors.New("entitymanager: cross-entity copy requires a target id")
	// ErrCopyTargetNotAllowed: a same-entity copy's target IS the source, so
	// a request that names one is asking for a copy the definition cannot do.
	ErrCopyTargetNotAllowed = errors.New("entitymanager: same-entity copy takes no target id")
	// ErrCopyTargetTypeMismatch: the named cross-entity target exists with a
	// different type. Writing it would re-type a stored entity — the
	// corruption [ErrTypeImmutable] exists to prevent.
	ErrCopyTargetTypeMismatch = errors.New("entitymanager: copy target exists with a different type")
)

// CopyRequest invokes a declared copy definition. There is deliberately no
// field for the mapping: a request chooses a NAME, never a shape.
//
// This is the transforms-registry precedent (`?transform=<name>`, never a
// command), and it is what keeps the guard system meaningful — a caller who
// could describe an arbitrary copy could describe one whose guard is
// convenient.
type CopyRequest struct {
	ExpectedProjection string
	RefreshSnapshots   bool
	Preview            bool
	ExpectedPayload    *string
	ExpectedSequence   *int
	// Definition is the key in the metamodel's `copies:` block.
	Definition string

	// SourceID is the entity the copy reads from. For a same-entity copy it
	// is also the target; for a cross-entity copy the target is created.
	SourceID string

	// TargetID is the cross-entity target's id. Ignored (and must be empty)
	// for a same-entity copy, whose target is SourceID by construction.
	TargetID string
}

// CopyResult reports what a copy produced, in the vocabulary a UI would
// need without deciding anything about presentation.
type CopyResult struct {
	Preview  string
	Version  int
	Sequence int
	// Definition is the name that was invoked.
	Definition string
	// Entity is the resulting target face, as stored.
	Entity *entity.Entity
	// Created is true when the copy brought the target face into existence
	// rather than overwriting one.
	Created bool
	// AutomationWarnings and AutomationErrors report the automations the
	// copy ran on the target face, as on an ordinary create or update.
	AutomationWarnings []string
	AutomationErrors   []string
	// FollowUpErr is the failure of the automations' side effects, which run
	// after the copy is written. It is not returned as an error, because the
	// copy is durable and a caller that saw an error would run it again.
	//
	// Nil: accepted — the side effects ran, or there were none.
	FollowUpErr error
}

// CopyState executes a declared copy definition: write a mapped subset of one
// content state (face) into another, in ONE store transaction, audited.
//
// # The kernel is dumb; the definition carries the policy
//
// Everything policy-shaped — which fields, merge vs replace, the guard —
// lives in the compiled definition. This function writes what it is told.
// That split is what lets the security tests aim at one small function
// rather than at a mapping language.
//
// # store.Tx, and a note for reviewers
//
// entitymanager had NEVER called store.Tx before this (the only non-store
// caller in the tree was internal/datamigration). That is deliberate here,
// not an oversight: a copy writes fields, body and edges, and a half-applied
// copy is a face that claims to be a promotion of something it is not.
//
// Two consequences the contract forces:
//
//   - Every store call inside the transaction goes through the VIEW, never
//     ce.m.deps.Store. A write on the outer store from inside deadlocks on
//     fs/mem and silently bypasses the transaction on pg.
//   - fs/mem have NO ROLLBACK — store.Tx there is a write mutex. A mid-copy
//     failure leaves a partially written target face on those backends. That
//     is the accepted best-effort stance for fsstore (§6.1); pgstore gives
//     real atomicity.
//
// # Audit lands with the commit
//
// A rollback that left an audit record would make the log claim a write that
// never happened, which is worse than a missing record: the log's whole
// value is that it does not lie. With a database sink ([TxAudit]) the record
// is appended in the copy's own transaction, so the two commit or roll back
// together (DEC-U78WD7Y). The best-effort sink of the fs tier receives it
// from inside the closure too.
//
// # Automations
//
// The target face's `created` automations run when the copy creates the
// face, and its `updated` automations otherwise. Their properties are folded
// into the copy's own write ([copyEngine.applyCopyAutomations]); their side
// effects run once the copy has committed and the attachment lock is released
// ([copyEngine.runCopyCascade]). A failure there leaves the copy written and
// is reported as [CopyResult.FollowUpErr], as a batch reports its follow-ups.
//
// # What this does NOT do
//
// It does not validate the DESTINATION WORLD. §9.2 says a copy into a state
// a world selects is valid iff that world remains a valid graph, but
// `must_hold_in` is TKT-9KZGJO's declared seam and shipping half of it here
// would fork it. That is a boundary, not an omission.
func (ce *copyEngine) copyState(ctx context.Context, req CopyRequest) (*CopyResult, error) {
	if req.Preview {
		return ce.preview(ctx, req)
	}
	ctx = withStoreAttribution(ctx)
	plan, autoResult, result, err := ce.writeCopy(ctx, req)
	if err != nil {
		return nil, err
	}
	// After writeCopy released the attachment lock: an automation's script
	// may write the same entity, and that write takes the lock again.
	result.FollowUpErr = ce.runCopyCascade(ctx, plan, autoResult, result)
	return result, nil
}

// applyNumberedCopy gives a created target its sequence numbers and applies
// the plan. The write rules see the numbers, so they are checked here.
func (ce *copyEngine) applyNumberedCopy(
	ctx context.Context, view store.Store, plan *copyPlan,
) (*CopyResult, error) {
	var numbers assignedSequences
	if plan.created {
		var err error
		if numbers, _, err = assignSequences(ctx, ce.m.deps, view, plan.entity); err != nil {
			return nil, err
		}
	}
	if len(numbers) > 0 {
		if err := checkWriteRules(ctx, ce.m.deps, plan.entity); err != nil {
			return nil, err
		}
	}
	res, err := applyCopy(ctx, ce.m.deps.Meta, ce.m.deps.scopes, view, plan)
	if err != nil {
		return nil, err
	}
	return res, numbers.advance(ctx, view)
}

// writeCopy is the write half of [copyEngine.copyState]: it plans the copy,
// folds the automations' properties into it, and writes, audits and sweeps
// it under the target's attachment lock. It returns the automation result
// for the cascade.
func (ce *copyEngine) writeCopy(
	ctx context.Context, req CopyRequest,
) (*copyPlan, *triggers.Result, *CopyResult, error) {
	def, ok := ce.m.deps.Meta.Copies[req.Definition]
	if !ok {
		return nil, nil, nil, fmt.Errorf("%w: %q", ErrUnknownCopy, req.Definition)
	}

	// A copy writes the target face's file values, so it holds the target
	// entity's attachment lock from the reads to the sweep after the write
	// (RR-0SD5ER). Taken before planning: a same-entity copy reads the
	// source face's references, which a delete landing before the write
	// could release; a cross-entity copy writes back the target's own value,
	// which an upload landing before the write would otherwise revert.
	release, err := ce.lockCopyTarget(ctx, req, def)
	if err != nil {
		return nil, nil, nil, err
	}
	defer release()

	plan, err := ce.planCopy(ctx, req, def)
	if err != nil {
		return nil, nil, nil, err
	}
	if req.ExpectedPayload != nil && !plan.matches(*req.ExpectedPayload) {
		return nil, nil, nil, ErrSnapshotConflict
	}
	if projectErr := ce.project(ctx, plan); projectErr != nil {
		return nil, nil, nil, projectErr
	}
	if checkErr := ce.runCopyChecks(ctx, plan); checkErr != nil {
		return nil, nil, nil, checkErr
	}
	if edgeErr := ce.planCopyEdges(ctx, plan); edgeErr != nil {
		return nil, nil, nil, edgeErr
	}
	autoResult, err := ce.applyCopyAutomations(ctx, plan)
	if err != nil {
		return nil, nil, nil, err
	}

	// Provenance is attached AFTER planning, so it scopes exactly the writes
	// this copy performs and nothing the planner read. The store stamps it on
	// the target row; the version sweep copies it onto the version it later
	// captures (migration 0013). It is not on the plan struct: the plan
	// describes WHAT to write, and provenance is a property of the write
	// context, carried the same boundary-populated way as attribution.
	// sourceTail is both the coordinate and the name a reader reads: a face
	// has one spelling (BUG-HC6I2T). This used to resolve a separate declared
	// name, because `bare_face` made one face's stored coordinate the empty
	// string and recording it would have dropped the `@draft` from a copy
	// declared `from: policy@draft`. See withCopyOrigin.
	writeCtx := withCopyOrigin(
		ctx, plan.name, plan.sourceID, plan.from.Type, string(plan.sourceTail))

	var result CopyResult
	var refused error
	err = auditTx(writeCtx, ce.m.deps, true, func(txCtx context.Context, view store.Store) error {
		if checkErr := plan.checkSnapshot(txCtx, view); checkErr != nil {
			return checkErr
		}
		if plan.fieldRecheck != nil {
			refused = plan.fieldRecheck(txCtx)
			if refused != nil {
				return refused
			}
		}
		res, cerr := ce.applyNumberedCopy(txCtx, view, plan)
		if plan.def.Snapshot != nil && errors.Is(cerr, store.ErrConflict) {
			return ErrSnapshotConflict
		}
		if cerr != nil {
			return cerr
		}
		result = *res
		if captureErr := plan.capture(txCtx, view, ce.m.deps.Meta, &result); captureErr != nil {
			return captureErr
		}
		return ce.recordCopyAudit(txCtx, view, plan, result)
	})
	if refused != nil {
		_ = recordFieldDenial(ctx, ce.m, plan.existing, refused)
	}
	if err != nil {
		return nil, nil, nil, err
	}

	if result.Created && result.Entity != nil {
		ce.m.deps.Observers.created(ctx, result.Entity.ID, result.Entity.Face)
	}

	// Still under the lock taken above: names the target face no longer
	// references lose their bytes when no other face references them.
	if len(metamodel.FileProperties(ce.m.deps.Meta, plan.to.Type)) > 0 {
		cctx, cancel := cleanupContext(ctx)
		defer cancel()
		if derr := sweepUnreferencedFiles(cctx, ce.m.deps.Store, plan.targetID); derr != nil {
			slog.Warn("entitymanager: unreferenced attachment bytes left behind",
				"entity", plan.targetID, "err", derr)
		}
	}
	return plan, autoResult, &result, nil
}

// lockCopyTarget takes the attachment lock of the entity a copy writes, when
// its type has a file property. A malformed target or id takes no lock:
// planning refuses it with its own error, which a lock error would
// otherwise mask.
func (ce *copyEngine) lockCopyTarget(ctx context.Context, req CopyRequest, def metamodel.CopyDef) (func(), error) {
	noLock := func() {}
	to, perr := metamodel.ParseCopyTarget(def.To)
	if perr != nil || len(metamodel.FileProperties(ce.m.deps.Meta, to.Type)) == 0 {
		return noLock, nil //nolint:nilerr // planning reports the malformed target
	}
	targetID := req.SourceID
	if !def.IsSameEntity() {
		targetID = req.TargetID
	}
	if entity.ValidateID(targetID) != nil {
		return noLock, nil //nolint:nilerr // planning reports the malformed id
	}
	return acquireAttachmentLock(ctx, ce.m.deps.AttachmentLocker, targetID)
}

// copyPlan is a resolved, authorized copy: the exact bytes to write and where.
// Producing it is where every read, guard and authorization happens, so the
// transaction body stays a pure write.
type copyPlan struct {
	request    CopyRequest
	projection *projectionSet
	expected   *int
	sequence   int
	name       string
	def        metamodel.CopyDef
	from       metamodel.CopyTarget
	to         metamodel.CopyTarget
	sourceID   string
	targetID   string

	// sourceTail and targetTail are the faces this copy reads and writes.
	// A face's declared name IS its stored coordinate (BUG-HC6I2T removed
	// the `bare_face` mapping), so these are the `copies:` spelling taken
	// literally.
	sourceTail entity.Face
	targetTail entity.Face

	// existing is the target face as stored BEFORE the copy, nil when the
	// copy creates it. Probed in planCopy before authorization, because the
	// verdict depends on it: overwriting a stored face is an UPDATE, not a
	// create, and an existing target of another type is refused outright.
	existing *entity.Entity
	// entity is the target face to write, already merged against any existing
	// target (mapped fields written, unmapped untouched — §9.1).
	entity *entity.Entity
	// created records whether the target face existed before.
	created bool
	// source is the face the copy reads from, and sourceRaw records that it
	// is the unredacted store row. The copy's validations check this value,
	// so they judge what is written, not a second read.
	source    *entity.Entity
	sourceRaw bool
	// guardAuthorizes records that the definition's guard stands in for the
	// write check on the target (see [copyEngine.authorizeCopy]). The
	// per-edge ACL check is skipped then too, for the same reason.
	guardAuthorizes bool

	// fieldRecheck is the field gate's verdict to ask again inside the
	// write transaction ([FieldWriteGate.WriteRecheck]); nil when none.
	fieldRecheck func(context.Context) error
	// edges are the copied relations, already authorized.
	edges []copyEdge
	// removable holds the target face's edges, of a `replace` type, that
	// the copy may remove: those the principal could remove by hand. Any
	// other edge of that type stays.
	removable map[copyEdgeKey]bool
}

type copyEdge struct {
	relType string
	to      string
	// replace means the target face's edges of this type are removed first.
	replace bool
}

// copyEdgeKey names an edge from the copy target face.
type copyEdgeKey struct{ relType, to string }

// planCopy resolves the definition against the request: reads the source
// face, evaluates the guard, authorizes the write, and merges the target.
//
// # The elevation split lives here (§9.2)
//
//   - SAME-ENTITY copies read the source RAW. Hidden fields travel with the
//     entity, the principal never sees them, and the same policy governs them
//     on the target face — identity preserved, so policy follows. This is the
//     positive form of the never-redact-a-write-prep rule.
//   - CROSS-ENTITY copies read through the CALLER'S visibility gate, so only
//     fields they may read carry. An elevated cross-entity copy would launder
//     fields the principal cannot read into an entity with a different
//     audience — a redaction bypass, and the reason `fields: all` is a load
//     error on that form.
func (ce *copyEngine) planCopy(
	ctx context.Context, req CopyRequest, def metamodel.CopyDef,
) (*copyPlan, error) {
	from, err := metamodel.ParseCopyTarget(def.From)
	if err != nil {
		return nil, fmt.Errorf("entitymanager: copy %q: from: %w", req.Definition, err)
	}
	to, err := metamodel.ParseCopyTarget(def.To)
	if err != nil {
		return nil, fmt.Errorf("entitymanager: copy %q: to: %w", req.Definition, err)
	}

	plan := &copyPlan{
		request:  req,
		expected: req.ExpectedSequence,
		name:     req.Definition, def: def, from: from, to: to,
		sourceID: req.SourceID, targetID: req.SourceID,
		sourceTail: entity.Face(from.Face),
		targetTail: entity.Face(to.Face),
	}
	if def.IsSameEntity() {
		if req.TargetID != "" {
			return nil, fmt.Errorf("%w: %q", ErrCopyTargetNotAllowed, req.Definition)
		}
	} else {
		if req.TargetID == "" {
			return nil, fmt.Errorf("%w: %q", ErrCopyTargetRequired, req.Definition)
		}
		plan.targetID = req.TargetID
	}

	src, raw, err := ce.readCopySource(ctx, def, plan)
	if err != nil {
		return nil, err
	}
	if meta := ce.m.deps.Meta; meta.ResolveAlias(src.Type) != meta.ResolveAlias(from.Type) {
		return nil, fmt.Errorf("%w: %s", ErrCopySourceMissing, plan.sourceID)
	}
	if err := ce.probeCopyTarget(ctx, plan); err != nil {
		return nil, err
	}
	if err := ce.authorizeCopy(ctx, plan); err != nil {
		return nil, err
	}
	if err := ce.buildCopyTarget(ctx, plan, src); err != nil {
		return nil, err
	}
	plan.source = src
	plan.sourceRaw = raw
	return plan, nil
}

// probeCopyTarget records whether the target face already exists, and refuses
// a cross-entity target stored under another type.
//
// It runs BEFORE authorizeCopy because the write verdict depends on the
// answer: a stored target is UPDATED, so the principal needs `update` on it,
// where a fresh one needs `create`. Authorizing create and then discovering
// the row exists (the earlier order) let a create-only principal overwrite
// any entity by naming it as the target.
//
// A stored target the caller cannot read is refused as an id that is already
// taken, the answer a plain create with that id gets. Its type is not
// compared, so the refusal does not disclose it.
//
// Reading "does the target exist" must not fold a backend failure into "no":
// a transient read error would otherwise become a CreateEntity over a live
// face — a silent full overwrite whose audit record cheerfully says
// created=true. Only ErrNotFound means absent.
func (ce *copyEngine) probeCopyTarget(ctx context.Context, plan *copyPlan) error {
	existing, err := ce.m.deps.Store.GetEntity(ctx, entity.Ref{ID: plan.targetID, Face: plan.targetTail})
	switch {
	case err == nil:
		if gate := faceGateOf(ce.m); gate != nil {
			readable, rErr := readableRows(ctx, gate, []*entity.Entity{existing})
			if rErr != nil {
				return fmt.Errorf("entitymanager: copy %q: target: %w", plan.name, rErr)
			}
			if len(readable) == 0 {
				return fmt.Errorf("%w: %s", ErrEntityAlreadyExists, plan.targetID)
			}
		}
		if existing.Type != plan.to.Type {
			return fmt.Errorf("%w: %s is %q, definition targets %q",
				ErrCopyTargetTypeMismatch, plan.targetID, existing.Type, plan.to.Type)
		}
		plan.existing = existing
	case errors.Is(err, store.ErrNotFound):
		plan.created = true
	default:
		return fmt.Errorf("entitymanager: copy %q: probe target face: %w", plan.name, err)
	}
	return nil
}

// readCopySource performs the elevation split's read half. raw reports that
// the entity is the unredacted store row rather than a gated read.
func (ce *copyEngine) readCopySource(
	ctx context.Context, def metamodel.CopyDef, plan *copyPlan,
) (src *entity.Entity, raw bool, err error) {
	ptr := plan.sourceTail

	if def.IsSameEntity() {
		// RAW and elevated. The read feeds a write, and a redacted read that
		// feeds a write destroys the hidden fields it could not see — the
		// precise bug the never-redact-a-write-prep rule pins.
		e, gerr := ce.m.deps.Store.GetEntity(ctx, entity.Ref{ID: plan.sourceID, Face: ptr})
		if gerr != nil {
			return nil, false, fmt.Errorf("%w: %s", ErrCopySourceMissing, plan.sourceID)
		}
		// Raw for the fields, gated for existence (see requireReadableSource).
		if rerr := ce.requireReadableSource(ctx, plan); rerr != nil {
			return nil, false, rerr
		}
		return e, true, nil
	}

	// Cross-entity: through the caller's gate. A nil gate means no ACL is
	// wired, which is the CLI/no-policy case — the raw read is then what
	// every other read on that deployment already does.
	if ce.m.deps.Copies.Visibility == nil {
		e, gerr := ce.m.deps.Store.GetEntity(ctx, entity.Ref{ID: plan.sourceID, Face: ptr})
		if gerr != nil {
			return nil, false, fmt.Errorf("%w: %s", ErrCopySourceMissing, plan.sourceID)
		}
		return e, true, nil
	}
	e, ok, err := ce.m.deps.Copies.Visibility.Get(ctx, plan.from.Type, plan.sourceID, ptr)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		// Denied and absent are indistinguishable, by design: whether an
		// entity exists is a genuine secret.
		return nil, false, fmt.Errorf("%w: %s", ErrCopySourceMissing, plan.sourceID)
	}
	return e, false, nil
}

// requireReadableSource reports [ErrCopySourceMissing] for a source face the
// caller cannot read. It runs before the target probe, so no later refusal
// tells a hidden source apart from an absent one. authorizeCopy repeats this
// check; it stays as the guard of record.
func (ce *copyEngine) requireReadableSource(ctx context.Context, plan *copyPlan) error {
	if ce.m.deps.Copies.ReadGate == nil {
		return nil
	}
	permitted, err := ce.m.deps.Copies.ReadGate.PermitsReadFace(ctx, plan.from.Type, plan.sourceID, plan.sourceTail)
	if err != nil {
		return err
	}
	if !permitted {
		return fmt.Errorf("%w: %s", ErrCopySourceMissing, plan.sourceID)
	}
	return nil
}

// authorizeCopy authorizes the copy.
//
// # Three checks, and why none of them is redundant
//
// §9.2 says a guarded state is writable ONLY by copy definitions naming it as
// target, "each carrying its own guard". That sentence is CONDITIONED on the
// guard existing — it is not a license to skip authorization when a
// definition happens to omit one, which is the hole an earlier cut of this
// function shipped: a principal holding nothing could promote a stranger's
// draft, including fields they could not read.
//
//  1. READ on the source, always. A copy is a read followed by a write, and
//     the elevation split is about which FIELDS travel, not about whether
//     the principal may touch the entity at all. Without this, elevation
//     becomes a way to read what you cannot read.
//  2. The definition's `guard:`, resolved per-entity via
//     HoldsPermissionForEntity, so "the owner of THIS doc may publish it"
//     works without a global grant. Mandatory at LOAD for any definition
//     targeting a non-default face, so the sentence above always applies.
//  3. WRITE on the target, as the ordinary verb the copy performs: `create`
//     when the target face does not exist yet, `update` when it does. A
//     cross-entity copy creates or overwrites an entity with its own
//     audience, so it must not become a way to write entities the principal
//     could not write by hand — and "by hand" includes overwriting an
//     existing one, which is why the probe precedes this function.
//
// A GUARDED copy BETWEEN TWO FACES OF ONE ENTITY is exempt from (3): (2)
// stands in its place. Three conditions, each load-bearing:
//
//   - `Guard.Permission != ""`, not "the target is a non-bare face". Those
//     coincide in one direction only (a non-bare target makes a guard
//     mandatory at LOAD), and keying on the face inverted the rule: a promote
//     into the BARE face demanded `update` on the target type, which is the
//     very grant that makes the face editable by hand — what the guard exists
//     to prevent. Nobody holds `update` on a guarded face by design, so
//     requiring (3) made the shape unexpressible in BOTH directions.
//   - `IsSameEntity()`, so the caller chooses no target: planCopy pins
//     targetID to the source and refuses a caller-supplied one.
//   - `sourceTail != targetTail`, because the whole argument above is about
//     MOVING content between two declared faces. `IsSameEntity()` compares
//     types, not faces, so it also admits `from: t` / `to: t` — a definition
//     whose endpoints coincide, on a type that may declare no faces at all.
//     There is no guarded face there and no promote; the target is the
//     ordinary row `update` governs, so exempting it would hand out
//     "mutate this entity in place, authorized by a permission noun".
//
// Everything else keeps (3). An UNGUARDED same-entity copy is not exempt
// whichever face it targets: an unguarded `revert` into the bare face is
// declarable, and without (3) it was a write anyone who could read the
// published face could perform under a read-only ACL. Reverting the draft is
// editing the draft. A CROSS-entity copy is never exempt, guard or not —
// there the caller picks the target, so a guard-overrules rule would let one
// guard permission write entities the principal could not write by hand; it
// keeps (3) plus the per-edge authorization below.
//
// ELEVATION is not a supported copy path, and the exemption assumes so. A
// bypassACL Manager would neuter only (3) — (1) and (2) go through
// Copies.ReadGate and Copies.Guard, which never consult it — so an elevated copy
// would be authorized in a way nobody designed. No elevated handle carries
// CopyState today: Manager.Elevated returns an autocascade.Mutator, which is
// six write methods without it. Before widening that, decide what elevation
// MEANS for (1) and (2) — waiving (3) alone is not an answer.
//
// A guarded `fields: all` copy writes every property of the target, including
// ones the caller cannot see, and (1) does NOT bound that: PermitsReadFace is
// a row-and-face verdict, not a field one. Publishing the whole document IS
// the operation, so this is intended — but note it is a full-record replace
// (buildCopyTarget discards the existing properties under AllFields), so a
// property living only on the target face does not survive. What (1) does
// bound is coarser and still worth having: the guard says "you may perform
// this promotion", never "you may read this document".
func (ce *copyEngine) authorizeCopy(ctx context.Context, plan *copyPlan) error {
	// (1) READ on the source, at the SOURCE FACE. Same-entity copies read RAW
	// afterwards, which is about hidden FIELDS traveling with the entity — it
	// is not a license to read an entity, or a face of it, the principal has
	// no access to.
	if ce.m.deps.Copies.ReadGate != nil {
		permitted, err := ce.m.deps.Copies.ReadGate.PermitsReadFace(
			ctx, plan.from.Type, plan.sourceID, plan.sourceTail)
		if err != nil {
			return err
		}
		if !permitted {
			// Indistinguishable from absent, matching every other read gate.
			return fmt.Errorf("%w: %s", ErrCopySourceMissing, plan.sourceID)
		}
	}

	op := acl.OpUpdate
	if plan.created {
		op = acl.OpCreate
	}
	write := acl.WriteRequest{
		Op:      op,
		Subject: acl.NewEntitySubject(plan.to.Type, plan.targetID, plan.targetTail),
	}
	if err := refuseLiveWrite(ctx, ce.m, write); err != nil {
		return err
	}

	// Computed ONCE and reused by the exemption below: the exemption is only
	// safe because the guard above already ran, and two textually separated
	// spellings of the same condition could drift apart under a later edit.
	perm := plan.def.Guard.Permission
	guarded := perm != ""
	if guarded {
		if ce.m.deps.Copies.Guard == nil {
			// A guarded copy with no guard implementation fails CLOSED,
			// matching the transition enforcer's nil-guard rule: a guarded edge with
			// no guard is denied, never waved through.
			return &acl.ForbiddenError{Decision: acl.Decision{
				RuleKind: "copy-guard", RuleID: perm,
				Reason: fmt.Sprintf(
					"copy %q requires permission %q but no guard is wired",
					plan.name, perm),
			}}
		}
		if !ce.m.deps.Copies.Guard.HoldsPermission(ctx, plan.sourceID, perm) {
			return &acl.ForbiddenError{Decision: acl.Decision{
				RuleKind: "copy-guard", RuleID: perm,
				Reason: fmt.Sprintf(
					"copy %q requires permission %q on %q",
					plan.name, perm, plan.sourceID),
			}}
		}
	}

	if guarded && plan.def.IsSameEntity() && plan.sourceTail != plan.targetTail {
		// (3) does not apply to a guarded face-to-face copy — see above. The
		// guard checked just now IS the authorization for this write.
		plan.guardAuthorizes = true
		return nil
	}
	return ce.m.authorizeAndAudit(ctx, write)
}

// buildCopyTarget merges the source into the target face.
//
// Mapped fields are WRITTEN, unmapped fields are UNTOUCHED on an existing
// target (§9.1's partial-copy semantics); `fields: all` is the full-replace
// promote case, and is only reachable on a same-entity copy because the
// cross-entity form rejects it at load.
//
// The merged target then passes the same structural checks a hand-written
// create or update would: metamodel validation (hard errors only — the
// DEC-HWZHA split, moved by the deployment's mode), write-enforced
// validation rules and `unique:` natural keys. The kernel writes straight to
// the store view, so without this a copy was the one entry point that could
// persist a duplicate slug or an out-of-range enum.
func (ce *copyEngine) buildCopyTarget(
	ctx context.Context, plan *copyPlan, src *entity.Entity,
) error {
	target := &entity.Entity{
		ID: plan.targetID, Type: plan.to.Type, Face: plan.targetTail,
		Properties: map[string]any{},
	}
	if plan.existing != nil {
		target.Properties = maps.Clone(plan.existing.Properties)
		if target.Properties == nil {
			target.Properties = map[string]any{}
		}
		target.Content = plan.existing.Content
	}

	if plan.def.AllFields {
		target.Properties = maps.Clone(src.Properties)
		if target.Properties == nil {
			target.Properties = map[string]any{}
		}
		target.Content = src.Content
	}
	// `set:` is only legal beside `fields: all` and `fields:` only without
	// it, so at most one of the two maps is non-empty. Both write the same
	// way, over the values copied above.
	for _, mapping := range []map[string]string{plan.def.Fields, plan.def.Set} {
		for field, tmpl := range mapping {
			if v, ok := copyFieldValue(tmpl, src, ce.m.deps.Clock); ok {
				target.Properties[field] = v
			} else {
				// The source has no such property: unset rather than write the
				// empty string a string interpolation would produce, which for
				// an integer or list property is a type violation.
				delete(target.Properties, field)
			}
		}
	}
	keepTargetValues(plan, target, plan.def.Keep)
	if err := plan.assignSnapshot(src, target); err != nil {
		return err
	}
	if err := ce.confineFileValues(plan, src, target); err != nil {
		return err
	}
	keepTargetExternalRefs(ce.m.deps.Meta, plan, target)
	keepTargetValues(plan, target, metamodel.SequencePropertyNames(ce.m.deps.Meta, target.Type))
	if err := ce.checkCopyFieldWrites(ctx, plan, target); err != nil {
		return err
	}

	hard, _ := partitionValidationErrors(ce.m.deps.ValidationMode,
		metamodel.NewValidator(ce.m.deps.Meta).ValidateEntity(target.ID, target.Type, target.Properties))
	if len(hard) > 0 {
		return newValidationError(hard)
	}
	// A write-enforced rule reads only the target. When an automation
	// changes the target, applyCopyAutomations checks again.
	if err := checkPlannedWriteRules(ctx, ce.m.deps, plan, target); err != nil {
		return err
	}
	// Checked again inside the copy's transaction (applyCopy); this early
	// pass fails the copy before any edge planning when it cannot succeed.
	if err := checkUniqueProperties(ctx, ce.m.deps.Meta, ce.m.deps.Store, target, target.ID); err != nil {
		return err
	}

	plan.entity = target
	return nil
}

// checkCopyFieldWrites passes the properties and body a copy
// changes on its target through the field write gate, as a create or a patch
// of those values would (BUG-KABQT1). Only a field-gated handle asks, like
// every other write. A copy whose guard stands in for the write check
// (guardAuthorizes) skips it: the guard authorizes the declared mapping.
func (ce *copyEngine) checkCopyFieldWrites(ctx context.Context, plan *copyPlan, target *entity.Entity) error {
	if plan.guardAuthorizes || !fieldGated(ce.m) {
		return nil
	}
	var before map[string]any
	if plan.existing != nil {
		before = plan.existing.Properties
	}
	set, unset := changedProperties(before, target.Properties, func(name string) bool {
		return readOnly(ce.m.deps, target.Type, name)
	})
	if plan.existing == nil {
		return checkCreateFieldWrite(ctx, ce.m, target, set)
	}
	if err := checkFieldWrite(ctx, ce.m, plan.existing, set, unset); err != nil {
		return err
	}
	if err := checkContentWrite(ctx, ce.m, plan.existing, &target.Content, false); err != nil {
		return err
	}
	plan.fieldRecheck = ce.m.deps.FieldGate.WriteRecheck(ctx, plan.existing, set, unset)
	return nil
}

// changedProperties returns the properties after sets that differ from
// before, and the names before holds that after drops, sorted. It leaves out
// the names skip reports: values the caller cannot write, such as computed
// ones, which a copy carries along but nobody authors.
func changedProperties(
	before, after map[string]any, skip func(string) bool,
) (set map[string]any, unset []string) {
	set = map[string]any{}
	for k, v := range after {
		if old, ok := before[k]; (!ok || !reflect.DeepEqual(old, v)) && !skip(k) {
			set[k] = v
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok && !skip(k) {
			unset = append(unset, k)
		}
	}
	slices.Sort(unset)
	return set, unset
}

// keepTargetExternalRefs makes a copy leave external refs alone
// (TKT-SM20FG): each ref keeps the target's own value, or stays absent on a
// new target. A ref names one remote object, so copying it would either fail
// the (system, id) unique check or, across faces, give a second face a
// mapping only a sync connector may write.
func keepTargetExternalRefs(meta *metamodel.Metamodel, plan *copyPlan, target *entity.Entity) {
	keepTargetValues(plan, target, metamodel.ExternalRefPropertyNames(meta, target.Type))
}

// keepTargetValues gives each of props the value the existing target holds,
// or removes it when the target holds none or does not exist yet. A copy
// therefore never writes these properties.
func keepTargetValues(plan *copyPlan, target *entity.Entity, props []string) {
	for _, prop := range props {
		delete(target.Properties, prop)
		if plan.existing != nil {
			if v, ok := plan.existing.Properties[prop]; ok {
				target.Properties[prop] = v
			}
		}
	}
}

// confineFileValues applies the file-property rule (see attachments.go) to a
// copy target. A file value is the capability to download the named bytes,
// which the entity's faces share, so a copy may only move a reference the
// source face already holds:
//
//   - Same entity: each file property the copy writes (`fields: all`, or a
//     mapped field) must name a subset of the SOURCE face's files (name and
//     storage key) for the SAME property. A template mapping another
//     property into a file property would otherwise mint a reference to any
//     bytes. The carried entries keep their keys, so the faces share the
//     bytes. A property the
//     copy does not write keeps the target's own value, whatever it holds.
//   - Cross entity: bytes are keyed per entity, so a copied name would point
//     at the target's bytes, not the source's. File properties keep the
//     target's own value.
//
// A property under `keep:` is skipped: it already holds the target's own
// value (keepTargetValues), so its references stay the target face's and the
// bytes they name stay referenced. The skip is required, not an
// optimization: the check below would refuse the target's own references
// because the source face does not hold them.
func (ce *copyEngine) confineFileValues(plan *copyPlan, src, target *entity.Entity) error {
	for _, prop := range metamodel.FileProperties(ce.m.deps.Meta, target.Type) {
		if slices.Contains(plan.def.Keep, prop) {
			continue
		}
		if _, mapped := plan.def.Fields[prop]; plan.def.IsSameEntity() && !plan.def.AllFields && !mapped {
			continue
		}
		if !plan.def.IsSameEntity() {
			delete(target.Properties, prop)
			if plan.existing != nil {
				if v, ok := plan.existing.Properties[prop]; ok {
					target.Properties[prop] = v
				}
			}
			continue
		}
		// Compare storage keys, not only names: a mapped value could keep a
		// source name and forge the token of another face's bytes.
		have := metamodel.FileRefs(src.Properties[prop])
		for _, ref := range metamodel.FileRefs(target.Properties[prop]) {
			held := func(h metamodel.FileRef) bool { return h.Name == ref.Name && h.Key == ref.Key }
			if !slices.ContainsFunc(have, held) {
				return fmt.Errorf("%w: copy %q: file property %q may only carry the source face's own %q files",
					ErrCopyFileReference, plan.name, prop, prop)
			}
		}
	}
	return nil
}

// planCopyEdges resolves which edges the definition copies, reading the
// SOURCE face's outgoing relations, and which edges of the target face a
// `replace` may remove.
//
// An omitted relation type is NOT copied, and that default is load-bearing:
// copying a role-conferring edge grants roles on the target, so a definition
// must name a type before its edges travel (§9.2's first mitigation).
//
// A copy never creates or removes an edge the principal could not create or
// remove by hand. An edge is SKIPPED (not created, or under `replace` not
// removed), and the copy goes on without it, when:
//
//   - its peer is one the principal cannot read ([CopyEdgeGate.ReadablePeers]).
//     A hidden peer is nonexistent to the caller, so the copy neither links
//     it nor says that it did not;
//   - the relation affordance gate refuses the type on the target face
//     ([CopyEdgeGate.RelationCreatable], [CopyEdgeGate.RelationRemovable]);
//   - the ACL refuses the edge, through the request CreateRelation or
//     DeleteRelation asks. A guarded face-to-face copy skips this check,
//     because its guard stands in for the write check on the target (see
//     [copyEngine.authorizeCopy]). An unguarded or cross-entity copy keeps it.
//
// Skipping rather than refusing keeps a copy usable by a caller who sees part
// of the graph, and refusing would tell the caller that a hidden edge exists.
// A skip leaves no trace in the response or in the audit log: no write was
// attempted.
//
// Cost: one source edge read, one target edge read when a `replace` type
// meets an existing target, one ReadablePeers call, and one affordance and
// ACL verdict per relation type and operation.
func (ce *copyEngine) planCopyEdges(ctx context.Context, plan *copyPlan) error {
	if len(plan.def.Relations) == 0 {
		return nil
	}
	candidates, err := ce.namedEdges(ctx, plan, plan.sourceID, plan.sourceTail, "")
	if err != nil {
		return fmt.Errorf("entitymanager: copy %q: read source edges: %w", plan.name, err)
	}
	if plan.projection != nil {
		candidates = plan.projection.candidates(plan, candidates)
	}
	var existing []*entity.Relation
	if !plan.created {
		if existing, err = ce.namedEdges(ctx, plan, plan.targetID, plan.targetTail, "replace"); err != nil {
			return fmt.Errorf("entitymanager: copy %q: read target edges: %w", plan.name, err)
		}
	}
	peers := make([]string, 0, len(candidates)+len(existing))
	for _, rel := range slices.Concat(candidates, existing) {
		peers = append(peers, rel.To)
	}
	slices.Sort(peers)
	readable, err := ce.edges.ReadablePeers(ctx, slices.Compact(peers))
	if err != nil {
		return fmt.Errorf("entitymanager: copy %q: read edge peers: %w", plan.name, err)
	}

	creatable := map[string]bool{}
	if createErr := ce.planEdgeCreates(ctx, plan, candidates, readable, creatable); createErr != nil {
		return createErr
	}

	// A `replace` type makes the target's edges equal the source's, so a
	// type with no readable source edge empties the target (BUG-FCQBONH).
	// A type whose source edges the principal may not create is left alone:
	// removing the target's edges without adding the source's would leave
	// neither set.
	plan.removable = map[copyEdgeKey]bool{}
	removableType := map[string]bool{}
	for _, rel := range existing {
		if ok, seen := creatable[rel.Type]; !readable[rel.To] || (seen && !ok) {
			continue
		}
		ok, seen := removableType[rel.Type]
		if !seen {
			if ok, err = ce.edgeTypeAllowed(ctx, plan, rel.Type, acl.OpDelete); err != nil {
				return err
			}
			removableType[rel.Type] = ok
		}
		if ok {
			plan.removable[copyEdgeKey{rel.Type, rel.To}] = true
		}
	}
	return nil
}

// namedEdges lists the edges from id at face whose type the definition
// names, with the given mode when mode is not empty.
func (ce *copyEngine) namedEdges(
	ctx context.Context, plan *copyPlan, id string, face entity.Face, mode string,
) ([]*entity.Relation, error) {
	var out []*entity.Relation
	for rel, err := range ce.m.deps.Store.ListRelations(ctx, store.RelationQuery{From: id, FromFace: &face}) {
		if err != nil {
			return nil, err
		}
		if m, named := plan.def.Relations[rel.Type]; named && (mode == "" || m == mode) {
			out = append(out, rel)
		}
	}
	return out, nil
}

// edgeTypeAllowed reports whether the principal may create (op OpCreate) or
// remove (op OpDelete) a relType edge at the copy's target face: the relation
// affordance gate, then the ACL question CreateRelation or DeleteRelation
// asks, at the face applyCopyEdges writes these edges to (BUG-64MU2Q).
//
// A create is judged on the merged target, a removal on the target as stored,
// which is the row a hand-made DELETE is judged on.
//
// An ACL denial is a verdict, not an error, and it is NOT audited: the copy
// skips the edge rather than attempting the write, so a `denied-write` record
// would claim a write the caller never asked for. The ACL request and its
// verdict are unchanged; [withAffordanceProbe] suppresses only the record.
func (ce *copyEngine) edgeTypeAllowed(ctx context.Context, plan *copyPlan, relType string, op acl.Op) (bool, error) {
	var (
		ok  bool
		err error
		req acl.WriteRequest
	)
	if op == acl.OpDelete {
		ok, err = ce.edges.RelationRemovable(ctx, plan.existing, relType)
		req = RelationDeleteRequest(ce.m.deps.Meta, relType, plan.to.Type, plan.targetID, plan.targetTail)
	} else {
		ok, err = ce.edges.RelationCreatable(ctx, plan.entity, relType)
		req = RelationCreateRequest(ce.m.deps.Meta, relType, plan.to.Type, plan.targetID, plan.targetTail)
	}
	if err != nil {
		return false, fmt.Errorf("entitymanager: copy %q: relation gate: %w", plan.name, err)
	}
	if !ok || plan.guardAuthorizes {
		return ok, nil
	}
	aerr := ce.m.authorizeAndAudit(withAffordanceProbe(ctx), req)
	if _, denied := errors.AsType[*acl.ForbiddenError](aerr); denied {
		return false, nil
	}
	return aerr == nil, aerr
}

// recordCopyAudit emits one record per definition invocation, naming the
// definition, source, target and principal — modeled on OpPurgeVersion's
// shape (§9.1), which records WHAT was done to WHICH subject and never the
// content.
//
// It does NOT reuse purge's Manager bypass: purge is a store-level
// destructive op with no entity write, whereas a copy IS an entity write and
// must not have weaker authorization or attribution than a property edit.
//
// It is written on st, the view of the copy's transaction, so the record
// commits with the copy ([emitWrite]).
func (ce *copyEngine) recordCopyAudit(ctx context.Context, st store.Store, plan *copyPlan, res CopyResult) error {
	p := principal.From(ctx)
	return emitWrite(ctx, ce.m.deps, st, audit.Stamp(ctx, audit.Record{
		Op: audit.OpCopyState,
		Subject: &audit.Subject{
			Kind: "entity", Type: plan.to.Type, ID: plan.targetID, Face: plan.to.Face,
		},
		Principal:   p,
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary: audit.CopyStateSummary(plan.name, copyFaceLabel(plan.sourceID, plan.from),
			copyFaceLabel(plan.targetID, plan.to), res.Created),
	}))
}

func copyFaceLabel(id string, t metamodel.CopyTarget) string {
	if t.Face == "" {
		return id
	}
	return id + "@" + t.Face
}

// CopyState executes a declared copy definition. See [copyEngine.copyState]
// for the full contract; this is the Manager-facing entry point and delegates
// without deciding anything.
//
// It gates edges by the ACL alone: every peer counts as readable and every
// relation type as creatable by the affordance gate, which this package
// cannot see. A surface acting for a principal invokes copies through
// [CopyAffordances] instead, which carries the full [CopyEdgeGate] and the
// [CopyChecker]. Without a checker, a definition that names
// `guard.validations` is refused.
//
//archplan:guard=authz reason="gates the source read, the copy guard and the target create"
func (m *Manager) CopyState(ctx context.Context, req CopyRequest) (*CopyResult, error) {
	return (&copyEngine{m: m, edges: ungatedCopyEdges{}}).copyState(ctx, req)
}

func (ce *copyEngine) planEdgeCreates(
	ctx context.Context, plan *copyPlan, candidates []*entity.Relation, readable, creatable map[string]bool,
) error {
	var err error
	for _, rel := range candidates {
		if !readable[rel.To] {
			if plan.projection != nil {
				return ErrProjection
			}
			continue
		}
		ok, seen := creatable[rel.Type]
		if !seen {
			if ok, err = ce.edgeTypeAllowed(ctx, plan, rel.Type, acl.OpCreate); err != nil {
				return err
			}
			creatable[rel.Type] = ok
		}
		if !ok && plan.projection != nil {
			return ErrProjection
		}
		if ok {
			plan.edges = append(plan.edges, copyEdge{
				relType: rel.Type, to: rel.To, replace: plan.def.Relations[rel.Type] == "replace",
			})
		}
	}

	return nil
}
