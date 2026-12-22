package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// checkUniqueProperties enforces the `unique: true` natural-key
// constraint on e: for every property of e.Type declared unique, no other
// entity of the same type may carry the same non-empty value.
//
// It is called at every entity-write choke point right after
// [metamodel.Validator.ValidateEntity] — createCore (create), UpdateEntity
// (update), and RecreateEntity (history restore). excludeSelfID names the
// entity's own ID so a re-save of an unchanged value does not collide with
// itself or with its own sibling faces. Pass "" when the create mints a new
// id; RecreateEntity keeps its id and passes it.
//
// The check queries other entities and so cannot live in the pure,
// per-entity ValidateEntity. Violations are returned as
// [metamodel.ValidationError] values of type [metamodel.ValidationErrorUnique]
// (a HARD error) so the caller folds them into the same
// [newValidationError] → 422 path as structural validation failures.
//
// Semantics and limits:
//
//   - Empty values are exempt — a property is unique among the entities
//     that set it, matching the "email is unique for the people who have
//     one" intent. `list` properties are skipped (a natural key is a
//     scalar).
//   - Comparison is on the string value (identity keys — email, UPN — are
//     strings). Non-string property values are compared via their string
//     form and in practice only strings carry unique keys.
//   - The scan alone is a check-then-write. Callers make it atomic by running
//     the scan and the durable write through [writeWithUniqueCheck], which puts
//     both in one [store.Transactor.Tx] on the transaction's view. That
//     serializes against every other manager write that sets a unique property
//     on every backend: single-process backends' writes all take the Tx mutex,
//     and on the multi-process database backend every such write goes through
//     this same Tx. That backend additionally backstops the write with a
//     derived partial unique index (TKT-3Q0GP1) whose violation surfaces as
//     [store.UniquePropertyError], mapped to the SAME 422 this scan produces.
//     See docs/acl-security.md and docs/postgres-backend.md.
//
// st is the store to scan: the Tx view when called from inside a
// transaction, never the outer store (an outer-store call inside a Tx
// callback bypasses the transaction on pg and can deadlock on fs).
func checkUniqueProperties(
	ctx context.Context, meta *metamodel.Metamodel, st store.Store, e *entity.Entity, excludeSelfID string,
) error {
	// Skip the scan entirely when e sets no unique value — the common case
	// for types without a natural key pays nothing.
	toCheck := uniqueValues(meta, e)
	if len(toCheck) == 0 {
		return nil
	}

	// AllFaces, then filtered to THIS face. Without it the scan sees only
	// zero-coordinate rows, which a type declaring faces has none of — so
	// `unique:` silently enforced nothing on exactly the types most likely
	// to want it (BUG-HC6I2T).
	//
	// PER-FACE is the rule: two ENTITIES may not share the value within one
	// face, and two faces of ONE entity never collide, because they are the
	// same entity. Excluding by bare id rather than by row is what makes the
	// second half true. Whether an operator can ask for the stronger
	// per-entity reading is TKT-HXT2P9.
	scan := uniqueScan{meta: meta, e: e, excludeSelfID: excludeSelfID}
	for _, up := range toCheck {
		if up.system != "" {
			scan.refs = append(scan.refs, up)
		} else {
			scan.scalar = append(scan.scalar, up)
		}
	}
	for _, up := range scan.scalar {
		if err := scan.lookup(ctx, st, up); err != nil {
			return err
		}
	}
	for _, ref := range scan.refs {
		v, err := checkExternalRefUnique(ctx, meta, st, e, excludeSelfID, ref)
		if err != nil {
			return err
		}
		scan.violations = append(scan.violations, v...)
	}
	// A soft-deleted entity keeps its values reserved, so an undo cannot be
	// refused because someone took the value in the meantime.
	if sd, ok := st.(store.SoftDeleteProvider); ok {
		marked, err := sd.SoftDelete().ListMarked(ctx)
		if err != nil {
			return fmt.Errorf("entitymanager: unique check for %s: %w", e.ID, err)
		}
		for _, me := range marked {
			for _, other := range me.Entities {
				scan.compareMarked(other)
			}
		}
	}
	if len(scan.violations) > 0 {
		return newValidationError(scan.violations)
	}
	return nil
}

// uniqueScan collects the violations of one [checkUniqueProperties] call:
// scalar are the `unique:` values e sets, refs its external refs.
type uniqueScan struct {
	meta          *metamodel.Metamodel
	e             *entity.Entity
	excludeSelfID string
	scalar, refs  []uniqueProp
	violations    []*metamodel.ValidationError
}

// lookup reads the rows of e's type, at e's face, whose property up.name
// holds the string value e writes, and compares them. One equality query per
// unique property, so the check reads the rows that hold the value, not the
// type (TKT-FED6FMM). The scalar spelling is what the derived unique index
// serves on pgstore.
//
// [uniqueScan.compareProps] stays the judge; the store equality only selects
// candidates. A failed or partial read fails the write rather than admit a
// possible duplicate. The query does not set SkipUnreadable, so an
// unreadable row fails it too.
func (s *uniqueScan) lookup(ctx context.Context, st store.Store, up uniqueProp) error {
	if !storableText(up.value) {
		return nil
	}
	q := store.GraphQuery{
		EntityType: s.e.Type,
		Props: []store.PropPredicate{
			{Property: up.name, Op: store.PropEqual, Value: up.value, Scalar: true},
		},
		Faces: store.AtFaces(s.e.Face),
	}
	for h, err := range store.GraphQueryHeaders(ctx, st, q) {
		if err != nil {
			return fmt.Errorf("entitymanager: unique check for %s: %w", s.e.ID, err)
		}
		s.compareProps(h.ID, h.Face, h.Properties, []uniqueProp{up})
	}
	return nil
}

// storableText reports whether a store can hold s. No row holds other text,
// so it has no duplicate to look up, and Postgres fails on it as a query
// argument. The write itself refuses it with [store.InvalidTextError].
func storableText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// compare records the scalar values other shares with e at e's face.
func (s *uniqueScan) compare(other *entity.Entity) {
	s.compareProps(other.ID, other.Face, other.Properties, s.scalar)
}

// compareProps records the values of props that the row (id, face, values)
// shares with e at e's face.
func (s *uniqueScan) compareProps(id string, face entity.Face, values map[string]any, props []uniqueProp) {
	e := s.e
	if face != e.Face || id == s.excludeSelfID || id == e.ID {
		return
	}
	other := &entity.Entity{ID: id, Face: face, Properties: values}
	for _, up := range props {
		if other.GetString(up.name) != up.value {
			continue
		}
		// Client-facing message names only the property + type — NOT
		// the colliding entity's ID or the value. For an identity key
		// (e.g. persoon.email) leaking "PERS-X already has alice@corp"
		// to whoever attempted the write is an enumeration oracle
		// (confirms an entity/value is registered). The full detail is
		// logged server-side instead, mirroring the RR-372L discipline.
		slog.Warn("entitymanager: unique constraint violated",
			"type", e.Type, "property", up.name,
			"attempted_by", e.ID, "conflicts_with", other.ID)
		s.violations = append(s.violations, &metamodel.ValidationError{
			Type:     metamodel.ValidationErrorUnique,
			Property: up.name,
			Message: fmt.Sprintf(
				"property %q must be unique for type %q; another entity already has this value",
				up.name, e.Type),
		})
	}
}

// compareMarked is [uniqueScan.compare] for a soft-deleted entity: scalar
// values within e's type, and (D9) external ids of ANY type declaring the
// system.
func (s *uniqueScan) compareMarked(other *entity.Entity) {
	if other.Type == s.e.Type {
		s.compare(other)
	}
	for _, ref := range s.refs {
		if v := markedRefViolation(s.meta, s.e, s.excludeSelfID, ref, other); v != nil {
			s.violations = append(s.violations, v)
		}
	}
}

// uniqueProp is one unique, non-list property e sets to a non-empty value,
// or one external ref e sets, with system its system and value its id.
type uniqueProp struct {
	name   string
	value  string
	system string
}

// uniqueValues returns the unique, non-list properties e sets to a non-empty
// value; empty when e sets none.
func uniqueValues(meta *metamodel.Metamodel, e *entity.Entity) []uniqueProp {
	def, ok := meta.GetEntityDef(e.Type)
	if !ok { // coverage-ignore: defensive: every caller runs ValidateEntity first, which hard-rejects an unknown type
		// (ValidationErrorUnknownType is not soft), so an unknown type here needs a metamodel reload race
		return nil // unknown type is caught by ValidateEntity's own path
	}
	var out []uniqueProp
	for name, pd := range def.PropertyDefs() {
		if pd.Type == metamodel.PropertyTypeExternalRef {
			if id, ok := metamodel.ExternalRefID(e.Properties[name]); ok {
				out = append(out, uniqueProp{name: name, value: id, system: pd.System})
			}
			continue
		}
		if !pd.Unique || pd.List {
			continue
		}
		if v := e.GetString(name); v != "" {
			out = append(out, uniqueProp{name: name, value: v})
		}
	}
	return out
}

// writeWithUniqueCheck runs write with e's `unique:` constraint enforced
// atomically against it (see [checkUniqueProperties] for the semantics).
// It first refuses e when e violates a write-enforced validation rule, so
// every entity write that persists through it is held to those rules.
//
// When e sets no unique value, write runs directly against deps.Store and no
// transaction is opened. Otherwise the scan and write run inside one
// [store.Transactor.Tx], both against the transaction's view: write receives
// that view and must issue every store call through it.
//
// The callback holds a schema-wide lock on the multi-process database backend
// and the write mutex on single-process backends, so write must be a plain
// store write — never a public Manager call (automations, cascades and
// version capture stay outside), and never slow external I/O. The one
// exception is the audit record of the write, which write appends on the
// same view ([emitWrite]) when the sink is a [TxAudit]; a transaction is
// then always opened.
func writeWithUniqueCheck(
	ctx context.Context, deps Deps, e *entity.Entity, excludeSelfID string,
	write func(ctx context.Context, st store.Store) error,
) error {
	return writeChecked(ctx, deps, e, excludeSelfID, nil, write)
}

// writeChecked is [writeWithUniqueCheck] with txCheck, a check that must
// hold at the moment of the write. When txCheck is set, the write always
// runs in a [store.Transactor.Tx] and txCheck runs first inside it, on a ctx
// marked by [store.ContextInTx]. A writer that changes what txCheck reads
// under the same Tx (the flow run store, TKT-XI7IDBS) then lands either
// before the check or after the write, never in between.
//
// A write on a ctx that carries a transaction view always writes on that
// view, so a write nested in another write's transaction joins it.
//
// Nil: txCheck accepted (no check, and a Tx only when unique values or a
// write capture need one).
func writeChecked(
	ctx context.Context, deps Deps, e *entity.Entity, excludeSelfID string,
	txCheck func(context.Context) error, write func(ctx context.Context, st store.Store) error,
) error {
	// The write-enforced rules go first: they read only e, the exact value
	// written below, so no transaction is needed to make them atomic with
	// the write, and a refusal costs no store round trip.
	if err := checkWriteRules(ctx, deps, e); err != nil {
		return err
	}
	capture := writeCaptureFor(ctx, e)
	if txCheck == nil && capture == nil && len(uniqueValues(deps.Meta, e)) == 0 && !auditsInTx(deps) &&
		store.TxView(ctx) == nil {

		return write(ctx, deps.Store)
	}
	return auditTx(ctx, deps, true, func(txCtx context.Context, view store.Store) error {
		if txCheck != nil {
			if err := txCheck(txCtx); err != nil {
				return err
			}
		}
		if err := checkUniqueProperties(txCtx, deps.Meta, view, e, excludeSelfID); err != nil {
			return err
		}
		if err := write(txCtx, view); err != nil {
			return err
		}
		if capture == nil {
			return nil
		}
		return capture.record(txCtx, view, e)
	})
}

// mapUniquePropertyConflict translates a store-level derived-unique-index
// violation ([store.UniquePropertyError], raised atomically by a pgstore partial
// unique index — TKT-3Q0GP1) into the SAME [ValidationError] the pre-write
// [checkUniqueProperties] scan produces, so a client cannot tell which
// enforcement path caught the duplicate: both yield a 422 naming the property
// and withholding the colliding value. It returns the original error unchanged
// when it is not an UniquePropertyError.
//
// This is the second-line backstop to the scan: the scan wins the common case
// (and is the only mechanism on fs/mem), but a concurrent writer that passed
// the scan is stopped atomically by the index and lands here. When the store
// could not attribute the violation to a property (empty Property — e.g. a
// rolling deploy against a peer-created index), it degrades to a generic
// property-less unique error rather than inventing a property name.
//
// ok reports whether err was a UniquePropertyError (and thus mapped); when
// false the returned error is err unchanged, so callers write
// `if ok, v := mapUniquePropertyConflict(err); ok { return v }`.
func mapUniquePropertyConflict(err error) (ok bool, mapped error) {
	var up store.UniquePropertyError
	if !errors.As(err, &up) {
		return false, err
	}
	msg := "a property that must be unique already has this value"
	if up.Property != "" {
		msg = fmt.Sprintf(
			"property %q must be unique; another entity already has this value", up.Property)
	}
	return true, newValidationError([]*metamodel.ValidationError{{
		Type:     metamodel.ValidationErrorUnique,
		Property: up.Property,
		Message:  msg,
	}})
}

// checkExternalRefUnique enforces (system, id) uniqueness for one external
// ref of e (TKT-SM20FG): no other entity of ANY type declaring the system
// holds the id at e's face. One [store.PropKeyEqual] header query per
// declaring (type, property), so the scan is a lookup, not a type scan.
// Faces of e's own family never collide, like `unique:`.
func checkExternalRefUnique(
	ctx context.Context, meta *metamodel.Metamodel, st store.Store, e *entity.Entity,
	excludeSelfID string, ref uniqueProp,
) ([]*metamodel.ValidationError, error) {
	for _, holder := range metamodel.ExternalRefProps(meta, ref.system) {
		q := store.GraphQuery{
			EntityType: holder.Type,
			Props: []store.PropPredicate{{
				Property: holder.Property, Op: store.PropKeyEqual, Key: "id", Value: ref.value,
			}},
			Faces: store.AllFaces(),
		}
		for h, err := range store.GraphQueryHeaders(ctx, st, q) {
			if err != nil {
				return nil, fmt.Errorf("entitymanager: external ref check for %s: %w", e.ID, err)
			}
			if h.Face != e.Face || h.ID == excludeSelfID || h.ID == e.ID {
				continue
			}
			return []*metamodel.ValidationError{externalRefViolation(e, ref, h.ID)}, nil
		}
	}
	return nil, nil
}

// markedRefViolation reports a soft-deleted entity other that holds ref's
// id at e's face, in any property declaring ref's system.
func markedRefViolation(
	meta *metamodel.Metamodel, e *entity.Entity, excludeSelfID string, ref uniqueProp, other *entity.Entity,
) *metamodel.ValidationError {
	if other.Face != e.Face || other.ID == excludeSelfID || other.ID == e.ID {
		return nil
	}
	for _, holder := range metamodel.ExternalRefProps(meta, ref.system) {
		if holder.Type != other.Type {
			continue
		}
		if id, ok := metamodel.ExternalRefID(other.Properties[holder.Property]); ok && id == ref.value {
			return externalRefViolation(e, ref, other.ID)
		}
	}
	return nil
}

// externalRefViolation is the 422 for a taken (system, id). It names the
// property only; the holder and the id go to the server log, because the
// holder may be an entity the writer cannot read.
func externalRefViolation(e *entity.Entity, ref uniqueProp, holderID string) *metamodel.ValidationError {
	slog.Warn("entitymanager: external ref already linked",
		"type", e.Type, "property", ref.name, "system", ref.system,
		"attempted_by", e.ID, "conflicts_with", holderID)
	return &metamodel.ValidationError{
		Type:     metamodel.ValidationErrorUnique,
		Property: ref.name,
		Message: fmt.Sprintf(
			"property %q must be unique; another entity is already linked to this external id", ref.name),
	}
}
