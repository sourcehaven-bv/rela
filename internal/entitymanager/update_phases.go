package entitymanager

import (
	"context"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// updateWork is one authorized update of old to e, split into phases so that
// a caller can run the phases of several writes together. They run in order:
// compute, judgeFinal, saveUpdate, followUp. See Manager.updateCore.
type updateWork struct {
	m *Manager
	// old is the stored row. Nil: accepted, for an update of a row that was
	// not read.
	old *entity.Entity
	// e is the new state. compute changes it in place.
	e *entity.Entity
	// expectedVersion makes the write conditional. Empty writes always.
	expectedVersion string

	result        *entity.UpdateResult
	auto          *triggers.Result
	ranAutomation bool
	// authored holds the values of e before the hook, for the audit summary.
	authored map[string]any
	hook     hookApplied
	// rulesJudged reports that the caller judged the relation rules, together
	// with other writes.
	rulesJudged bool
}

// compute runs the save hook when runHook is set, then the normalization,
// the computed values, the update automations that set values, and the
// validation. The hook may take long and refuses to run inside a transaction.
//
// Structural errors refuse before the automations run. The mode of the
// deployment (DEC-OYV2AK) applies once, to the values after the automations:
// those are stored, and an automation may fill or break a required property.
func (u *updateWork) compute(ctx context.Context, runHook bool) error {
	if err := u.requireSameType(); err != nil {
		return err
	}
	var err error
	if u.authored, u.hook, err = hookFirst(ctx, u.m, u.e, u.old, runHook); err != nil {
		return err
	}
	normalizeStoredProps(u.m.deps.Meta, u.e.Type, u.e.Properties, u.old)
	if cErr := u.m.deps.Computed.Evaluate(ctx, u.e); cErr != nil {
		return cErr
	}
	found := u.validate()
	if hard := structuralErrors(found); len(hard) > 0 {
		return newValidationError(hard)
	}
	u.result = &entity.UpdateResult{Entity: u.e}
	if u.auto, u.ranAutomation, err = u.m.processUpdateAutomation(ctx, u.e, u.old); err != nil {
		return err
	}
	if u.ranAutomation {
		if u.auto.HasWrites() {
			assignRowKeys(u.m.deps.Meta, u.e.Type, u.e.Properties, u.old)
			found = u.validate()
		}
		u.result.AutomationWarnings = u.auto.Warnings
		u.result.AutomationErrors = u.auto.Errors
	}
	hard, soft := partitionValidationErrors(u.m.deps.ValidationMode, found)
	if len(hard) > 0 {
		return newValidationError(hard)
	}
	u.result.Warnings = soft
	return nil
}

// requireSameType refuses an update that changes the type. The store compares
// a named face with its family but not the bare row, so a change here would
// give one entity two types (see [ErrTypeImmutable]).
func (u *updateWork) requireSameType() error {
	if u.old == nil || u.e.Type == u.old.Type {
		return nil
	}
	return fmt.Errorf("entitymanager: %s: %w (stored %q, body %q)",
		u.e.ID, ErrTypeImmutable, u.old.Type, u.e.Type)
}

func (u *updateWork) validate() []*metamodel.ValidationError {
	found := metamodel.NewValidator(u.m.deps.Meta).ValidateEntity(u.e.ID, u.e.Type, u.e.Properties)
	return rowsShapeAsWarning(found, u.old, u.e.Properties)
}

// judgeFinal checks the transitions from old to e and the row references of e, on
// the values after the automations. Every update through updateCore passes
// here, so none can skip a guard or a precondition (TKT-E4LW2).
func (u *updateWork) judgeFinal(ctx context.Context) error {
	if err := u.enforce(ctx); err != nil {
		return err
	}
	return checkRowRefs(ctx, u.m, u.e, u.old, nil)
}

// enforce checks the transitions from old to e.
func (u *updateWork) enforce(ctx context.Context) error {
	deps := u.m.deps
	err := deps.Transitions.EnforceUpdate(ctx, u.old, u.e, deps.TransitionChecks.Guard, deps.TransitionChecks.Graph)
	return u.m.mapTransitionError(ctx, acl.NewEntitySubject(u.e.Type, u.e.ID, u.e.Face), err)
}

// saveUpdate stores e with its unique check, relation rules, audit record and
// update hook, in one transaction where there is one. The unique check leaves
// out e itself, so saving an unchanged value is no conflict. A replace joined to this update
// ([PatchWithRelations]) is checked and written in the same transaction; its
// check goes first, so that the update's relation rules see the edges that
// its scope check clears ([afterEdges]).
//
// The caller runs followUp and then op.finish on the returned ctx, which
// carries what the update hook prepared. After an error it runs op.finish only.
// Nil: never returned for the operation, also on an error.
func (u *updateWork) saveUpdate(
	ctx context.Context, txCheck func(context.Context) error,
) (context.Context, *createOp, error) {
	if !u.rulesJudged {
		txCheck = chainTxChecks(txCheck, relationRuleCheck(u.m.deps, u.old, u.e))
	}
	prepared, op, txCheck, err := beginUpdate(ctx, u.m.deps, u.old, u.e, txCheck)
	if err != nil {
		return ctx, &createOp{}, err
	}
	txCheck, settle := withRowGrantCheck(prepared, u.m, u.e.Type, entityUpdateRequest(u.e.Type, u.e.Ref()), txCheck)
	summary := updateSummary(u.old, u.e, u.authored, u.hook)
	save := updateWrite(u.m, u.e, u.old, u.expectedVersion, summary)
	joined := joinedFor(prepared, u.e.ID)
	if joined != nil {
		txCheck = chainTxChecks(joined.check, txCheck)
		save = joined.after(save)
	}
	if err := settle(writeChecked(prepared, u.m.deps, u.e, u.e.ID, txCheck, save)); err != nil {
		return prepared, op, updateWriteError(err, u.hook)
	}
	if joined != nil {
		joined.committed = true
	}
	return prepared, op, nil
}

// followUp syncs the relations of the row references and runs the cascade of
// the automations, after saveUpdate. When the update joined the transaction of its
// caller, that one has not committed yet. The cascade writes as Manager.gated,
// so elevation never reaches a nested cascade (TKT-D8T148).
func (u *updateWork) followUp(ctx context.Context) (*entity.UpdateResult, error) {
	if err := syncRowRefs(ctx, u.m, u.e, u.old); err != nil {
		u.result.AutomationErrors = append(u.result.AutomationErrors, err.Error())
	}
	if !u.ranAutomation {
		return u.result, nil
	}
	deps := u.m.deps
	outcome, err := deps.Automation.Cascade.Process(ctx, &cascadeHost{deps: deps}, autocascade.Request{
		Trigger:    u.e,
		OldTrigger: u.old,
		Result:     u.auto,
		Scripts:    deps.Automation.Scripts,
		Mutator:    u.m.gated(),
	})
	if err != nil {
		return nil, fmt.Errorf("cascade: %w", err)
	}
	u.result.RelationsCreated = outcome.RelationsCreated
	u.result.EntitiesCreated = outcome.EntitiesCreated
	u.result.AutomationErrors = append(u.result.AutomationErrors, outcome.Errors...)
	u.result.AutomationWarnings = append(u.result.AutomationWarnings, outcome.Warnings...)
	return u.result, nil
}
