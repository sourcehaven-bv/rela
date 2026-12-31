package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Sequence properties (TKT-YGCBXGR) get their number inside the transaction
// that creates the entity. Every path that creates one calls assignSequences
// on the transaction view before its last checks, and advance after the write.
// On a database backend the transaction holds the write lock and rolls back,
// so a create that fails leaves no gap.

// assignedSequences are the numbers given to one entity.
type assignedSequences []assignedSequence

type assignedSequence struct {
	key    store.SequenceKey
	number int64
}

// advance records the numbers as given out.
func (a assignedSequences) advance(ctx context.Context, view store.Store) error {
	for _, s := range a {
		if err := store.AdvanceSequence(ctx, view, s.key, s.number); err != nil {
			return fmt.Errorf("entitymanager: advance sequence %s.%s: %w", s.key.Type, s.key.Property, err)
		}
	}
	return nil
}

// assignSequences sets the next number of every sequence property on e, a
// row about to be created, then evaluates the computed properties and
// validates e again. The warnings replace those of an earlier validation;
// they are nil when e's type has no sequence.
func assignSequences(
	ctx context.Context, deps Deps, view store.Store, e *entity.Entity,
) (assignedSequences, []entity.Warning, error) {
	names := metamodel.SequencePropertyNames(deps.Meta, e.Type)
	if len(names) == 0 {
		return nil, nil, nil
	}
	def, _ := deps.Meta.GetEntityDef(e.Type)
	at := deps.Clock()
	var assigned assignedSequences
	for _, name := range names {
		next, value, err := nextSequenceValue(ctx, view, *def.Properties[name].Sequence, e.Type, name, at)
		if err != nil {
			return nil, nil, err
		}
		e.SetString(name, value)
		assigned = append(assigned, next)
	}
	if err := deps.Computed.Evaluate(ctx, e); err != nil {
		return nil, nil, err
	}
	hard, soft := partitionValidationErrors(deps.ValidationMode,
		metamodel.NewValidator(deps.Meta).ValidateEntity(e.ID, e.Type, e.Properties))
	if len(hard) > 0 {
		return nil, nil, newValidationError(hard)
	}
	return assigned, soft, nil
}

// checkPlannedWriteRules is [checkWriteRules] on the target of a copy that is
// not written yet. A target that will get a number is judged in the
// transaction instead, because a rule may read the number.
func checkPlannedWriteRules(ctx context.Context, deps Deps, plan *copyPlan, target *entity.Entity) error {
	if plan.existing == nil && len(metamodel.SequencePropertyNames(deps.Meta, target.Type)) > 0 {
		return nil
	}
	return checkWriteRules(ctx, deps, target)
}

// nextSequenceValue returns the next number of one property and its text.
func nextSequenceValue(
	ctx context.Context, view store.Store, def metamodel.SequenceDef, typ, property string, at time.Time,
) (assignedSequence, string, error) {
	series, err := def.Series(at)
	if err != nil {
		return assignedSequence{}, "", fmt.Errorf("entitymanager: sequence %s.%s: %w", typ, property, err)
	}
	key := store.SequenceKey{Type: typ, Property: property, Period: series.Period}
	text := store.SequenceText{Prefix: series.Prefix, Suffix: series.Suffix}
	n, err := store.NextSequenceNumber(ctx, view, key, text, series.Value)
	if err != nil {
		return assignedSequence{}, "", fmt.Errorf("entitymanager: next number of %s.%s: %w", typ, property, err)
	}
	if n == 0 {
		return assignedSequence{}, "", fmt.Errorf("entitymanager: sequence %s.%s has no numbers left", typ, property)
	}
	return assignedSequence{key: key, number: n}, series.Value(n), nil
}

// writeNumbered is [writeChecked] for the create of e. For a type with a
// sequence it assigns the numbers first, in the same transaction, and
// returns the warnings that replace those of the candidate. write must
// advance the numbers it receives directly after the store create.
//
// Nil: txCheck accepted, as in writeChecked. The result is nil when the type
// has no sequence, and the candidate's warnings then stand.
func writeNumbered(
	ctx context.Context, deps Deps, e *entity.Entity, txCheck func(context.Context) error,
	write func(context.Context, store.Store, assignedSequences) error,
) (*[]entity.Warning, error) {
	if len(metamodel.SequencePropertyNames(deps.Meta, e.Type)) == 0 {
		return nil, writeChecked(ctx, deps, e, "", txCheck, func(ctx context.Context, st store.Store) error {
			return write(ctx, st, nil)
		})
	}
	var warnings []entity.Warning
	err := auditTx(ctx, deps, true, func(txCtx context.Context, view store.Store) error {
		numbers, soft, err := assignSequences(txCtx, deps, view, e)
		if err != nil {
			return err
		}
		warnings = soft
		return writeChecked(txCtx, deps, e, "", txCheck, func(ctx context.Context, st store.Store) error {
			return write(ctx, st, numbers)
		})
	})
	return &warnings, err
}

// isSequenceConflict reports whether err refuses a create only because the
// number of a sequence property of entityType was taken.
func isSequenceConflict(meta *metamodel.Metamodel, entityType string, err error) bool {
	var invalid *ValidationError
	if !errors.As(err, &invalid) || len(invalid.Errors) == 0 {
		return false
	}
	names := metamodel.SequencePropertyNames(meta, entityType)
	for _, v := range invalid.Errors {
		if v.Type != metamodel.ValidationErrorUnique || !slices.Contains(names, v.Property) {
			return false
		}
	}
	return true
}
