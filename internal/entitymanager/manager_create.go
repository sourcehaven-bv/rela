package entitymanager

import (
	"context"
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// CreateEntity builds and stores a new entity, runs create automation and
// dispatches the cascade. Read the resulting entity from entity.CreateResult.
// The input carries properties and content. The face comes from opts.
// The store enforces uniqueness at creation. A later automation write can
// fail after the initial entity and its audit record have been committed.
func (m *Manager) CreateEntity(
	ctx context.Context, e *entity.Entity, opts entity.CreateOptions,
) (*entity.CreateResult, error) {
	ctx = withStoreAttribution(ctx)
	if e == nil {
		return nil, errors.New("entitymanager: CreateEntity: entity is nil")
	}
	if err := prepareCreate(ctx, m, e, opts, e.Properties); err != nil {
		return nil, err
	}
	args := createCoreArgs(m, e, opts)
	if err := hookCreate(ctx, m, e.Type, &args); err != nil {
		return nil, err
	}
	opCtx, op, err := beginCreate(ctx, m.deps, e.Type)
	if err != nil {
		return nil, err
	}
	created, warnings, err := createCore(opCtx, m.deps, e.Type, args)
	if err != nil {
		kept := created != nil && !store.TxRollsBack(m.deps.Store) &&
			finishKept(ctx, m, created, warnings, opts.SkipAutomation)
		op.finish(ctx, m.deps, err)
		if kept {
			return nil, &KeptEntityError{Entity: created, Err: err}
		}
		return nil, err
	}
	result, err := finishCreate(ctx, m, created, warnings, opts.SkipAutomation)
	op.finish(ctx, m.deps, nil)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// createCoreArgs are the createCore options of a create of e with opts.
func createCoreArgs(m *Manager, e *entity.Entity, opts entity.CreateOptions) createCoreOpts {
	return createCoreOpts{
		record:          auditCreate(m),
		ID:              opts.ID,
		IDPrefix:        opts.Prefix,
		TemplateVariant: opts.Variant,
		Properties:      e.Properties,
		Content:         e.Content,
		Face:            opts.Face,
	}
}

// prepareCreate runs every check [Manager.CreateEntity] makes before it
// writes: the face, the create ACL, the field gate, the file and external
// ref refusals and the custom id. gated names the properties the caller
// authored; only those pass the field gate. A plain function: Manager is at
// its method cap.
func prepareCreate(
	ctx context.Context, m *Manager, e *entity.Entity, opts entity.CreateOptions, gated map[string]any,
) error {
	if err := m.deps.requireCreateFaceFor(e.Type, opts.Face); err != nil {
		return err
	}
	if err := m.authorizeAndAudit(ctx, acl.WriteRequest{
		Op:      acl.OpCreate,
		Subject: acl.NewEntitySubject(e.Type, opts.ID, opts.Face),
	}); err != nil {
		return err
	}
	if fieldGated(m) {
		candidate := &entity.Entity{ID: opts.ID, Type: e.Type, Face: opts.Face, Properties: e.Properties}
		if err := checkCreateFieldWrite(ctx, m, candidate, gated); err != nil {
			return err
		}
	}
	if err := checkNewRowRefs(ctx, m, e, opts); err != nil {
		return err
	}
	if err := rejectFileCreate(m.deps.Meta, e.Type, e.Properties); err != nil {
		return err
	}
	if err := rejectExternalRefCreate(m.deps.Meta, e.Type, e.Properties, opts.WriteExternalRefs); err != nil {
		return err
	}
	if opts.ID != "" {
		if def, ok := m.deps.Meta.GetEntityDef(e.Type); ok && !def.IsManualID() {
			return customIDNotAllowedError(e.Type, def, opts.ID)
		}
	}
	return nil
}

// finishCreate runs what [Manager.CreateEntity] does once created is
// durable: the audit record, the alias notification, the on-create
// automations and the cascade. On an error the entity stays written, and
// the returned result holds what was done before the error. A plain
// function: Manager is at its method cap.
func finishCreate(
	ctx context.Context, m *Manager, created *entity.Entity, warnings []entity.Warning, skipAutomation bool,
) (*entity.CreateResult, error) {
	result := &entity.CreateResult{Entity: created, Warnings: warnings}

	recordCreate(ctx, m, created)
	return createFollowUps(ctx, m, result, skipAutomation)
}

// recordCreate notifies the aliases of the durable create of created: the
// part of [finishCreate] that must follow every committed create. The audit
// record was written with the entity ([auditCreate]).
func recordCreate(ctx context.Context, m *Manager, created *entity.Entity) {
	m.deps.Observers.created(ctx, created.ID, created.Face)
}

// auditCreate is the createCoreOpts.record of a create through the manager.
func auditCreate(m *Manager) func(context.Context, store.Store, *entity.Entity) error {
	return auditCreateSummary(m, "created")
}

// auditCreateSummary is [auditCreate] with its own summary.
func auditCreateSummary(m *Manager, summary string) func(context.Context, store.Store, *entity.Entity) error {
	return func(ctx context.Context, st store.Store, e *entity.Entity) error {
		return m.recordEntityAudit(ctx, st, audit.OpCreateEntity, e, summary)
	}
}

// createFollowUps runs the on-create automations and the cascade of
// result.Entity, after [recordCreate]: the part of [finishCreate] whose
// failure leaves the entity written. On an error, result holds what was
// done before it.
func createFollowUps(
	ctx context.Context, m *Manager, result *entity.CreateResult, skipAutomation bool,
) (*entity.CreateResult, error) {
	created := result.Entity
	if err := syncRowRefs(ctx, m, created, nil); err != nil {
		result.AutomationErrors = append(result.AutomationErrors, err.Error())
	}
	runAutomation := m.deps.Automation.Engine != nil && !skipAutomation
	if !runAutomation {
		return result, nil
	}

	autoResult := m.deps.Automation.Engine.Process(ctx, triggers.Event{
		Type:   triggers.EventEntityCreated,
		Entity: created,
	})
	if autoResult.HasWrites() {
		if err := writeCreateAutomation(ctx, m.deps, result, autoResult); err != nil {
			return result, &KeptEntityError{Entity: created, Err: err}
		}
	}
	return cascadeCreate(ctx, m, result, autoResult)
}

// writeCreateAutomation stores the values of auto, the on-create automations
// of result.Entity, and reports the warnings on the new state (DEC-HWZHA). They
// are reported on every deployment, never refused. It compares and swaps onto
// the stored row, so a concurrent patch survives, and checks unique values
// again in the same write (BUG-ZWTDH9).
func writeCreateAutomation(
	ctx context.Context, deps Deps, result *entity.CreateResult, auto *triggers.Result,
) error {
	written, err := writeAutomationProperties(ctx, deps, result.Entity, auto.Writes(), nil)
	if err != nil {
		return err
	}
	result.Entity = written
	errs := metamodel.NewValidator(deps.Meta).ValidateEntity(written.ID, written.Type, written.Properties)
	if len(errs) > 0 {
		_, result.Warnings = partitionValidationErrors(ValidationAdvisory, errs)
	}
	return nil
}

// cascadeCreate runs the cascade of auto, the on-create automations of
// result.Entity whose values are already stored.
// The nested cascade always uses a gated handle so it cannot inherit elevation (TKT-D8T148).
func cascadeCreate(
	ctx context.Context, m *Manager, result *entity.CreateResult, auto *triggers.Result,
) (*entity.CreateResult, error) {
	created := result.Entity
	result.AutomationWarnings = append(result.AutomationWarnings, auto.Warnings...)
	result.AutomationErrors = append(result.AutomationErrors, auto.Errors...)

	outcome, cascadeErr := m.deps.Automation.Cascade.Process(ctx, &cascadeHost{deps: m.deps}, autocascade.Request{
		Trigger:    created,
		OldTrigger: nil,
		Result:     auto,
		Scripts:    m.deps.Automation.Scripts,
		Mutator:    m.gated(),
	})
	if cascadeErr != nil {
		return result, fmt.Errorf("cascade: %w", cascadeErr)
	}
	result.RelationsCreated = outcome.RelationsCreated
	result.EntitiesCreated = outcome.EntitiesCreated
	result.AutomationErrors = append(result.AutomationErrors, outcome.Errors...)
	result.AutomationWarnings = append(result.AutomationWarnings, outcome.Warnings...)

	return result, nil
}

// ValidateCreate applies templates, defaults and advisory validation without
// writing, authorizing, auditing or running automation. Structural failures
// are errors. Soft conditions are warnings in every validation mode.
// The generated ID is provisional. Write-enforced rules and authorization
// still run at commit.
func (m *Manager) ValidateCreate(
	ctx context.Context, e *entity.Entity, opts entity.CreateOptions,
) (*entity.Entity, []entity.Warning, error) {
	if e == nil {
		return nil, nil, errors.New("entitymanager: ValidateCreate: entity is nil")
	}
	if err := m.deps.requireCreateFaceFor(e.Type, opts.Face); err != nil {
		return nil, nil, err
	}
	if err := rejectFileCreate(m.deps.Meta, e.Type, e.Properties); err != nil {
		return nil, nil, err
	}
	if err := rejectExternalRefCreate(m.deps.Meta, e.Type, e.Properties, opts.WriteExternalRefs); err != nil {
		return nil, nil, err
	}
	return buildCandidateEntity(ctx, m.deps.advisory(), e.Type, createCoreOpts{
		ID:               opts.ID,
		IDPrefix:         opts.Prefix,
		TemplateVariant:  opts.Variant,
		Properties:       e.Properties,
		Content:          e.Content,
		Face:             opts.Face,
		SkipIDGeneration: true,
	})
}
