package autocascade

import (
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
)

// MaxDepth is the cascade depth limit. When [Runner.Process] reaches
// this many BFS iterations with queue items still pending, it stops
// and emits a warning naming the depth and the count of unprocessed
// items. The constant is exported so callers can verify against it
// in tests and observability.
//
// 50 was chosen empirically: deep enough that no realistic
// project-level automation chain hits it, shallow enough that
// pathological loops fail loudly rather than hanging.
const MaxDepth = 50

// Request is the per-invocation payload Runner.Process needs.
// Grouped into a struct to keep the Process signature readable as
// more fields are added (audit context, principal, etc.).
type Request struct {
	// Trigger is the entity whose write initiated the cascade.
	Trigger *entity.Entity

	// OldTrigger is the trigger's prior state (nil for creates).
	//
	// Note: OldTrigger is passed through to scripts for every queue
	// item, not just the initial one. Cascaded entities (created
	// later in the cascade) therefore see the *original* trigger's
	// old state, not their own (which would be nil anyway). This is
	// pre-existing behavior preserved from
	// workspace.applyAutomationSideEffects.
	OldTrigger *entity.Entity

	// Result is the triggers.Result produced by
	// [triggers.Engine.Process] for the initiating event.
	Result *triggers.Result

	// Scripts is the script execution adapter. Built once per
	// wiring scope (no per-request state) — the per-request mutation
	// handle is supplied via Mutator below.
	//
	// Optional: when nil, scripted automation actions are recorded
	// as errors in the Outcome (rather than silently skipped) —
	// production callers always supply one.
	Scripts ScriptRunner

	// Mutator is the per-cascade graph-write handle Runner passes to
	// Scripts.Run so script actions can create/update/delete
	// entities and relations from within the cascade. Manager
	// populates this with itself when dispatching. The production
	// Lua adapter ([script.LuaScriptRunner]) rejects a nil mutator
	// with an explicit error; engines that don't expose mutation to
	// scripts may ignore the argument.
	Mutator Mutator
}

// Outcome is the cumulative result of a cascade.
//
// Errors is []string for wire-format symmetry with the existing
// EntityManager result types (UpdateResult.AutomationErrors etc.),
// which the API layer reads as text. A typed []error variant
// preserving *lua.ScriptError will arrive when a consumer needs
// structured access; until then, accept the stringification.
type Outcome struct {
	FatalErr         error
	RelationsCreated []*entity.Relation
	EntitiesCreated  []*entity.Entity
	Errors           []string
	Warnings         []string
}
