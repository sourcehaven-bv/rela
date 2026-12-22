package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// SaveHooks runs the before-save hooks of flows.yaml `hooks:` (TKT-ELLWKUM).
// The Manager calls it on a create or update a caller makes, outside any
// store transaction. Cascade writes, attachment stamps, copies, type
// conversions, restores and recreates do not call it: they write values
// rela produced, not a caller's.
type SaveHooks interface {
	Has(entityType string) bool
	BeforeSave(ctx context.Context, entityType string, props, old map[string]any) (SaveHookChange, error)
}

// SaveHookChange is what one hook changed.
type SaveHookChange struct {
	// Name labels the hook in the audit summary as hook:<Name>.
	Name  string
	Patch entity.Patch
}

// ErrHookFailed is a before-save hook that raised a runtime error or ran
// past its deadline. The details go to the server log only; a transport
// maps this error to a generic 500.
var ErrHookFailed = errors.New("before-save hook failed")

// errHookInTx is a hook asked to run inside a store transaction. A hook
// may take up to its deadline, which must not hold the write lock.
var errHookInTx = errors.New("entitymanager: a before-save hook may not run inside a store transaction")

// hookRetryAttempts bounds the attempts of a write a hook ran on: the hook
// reruns once on the newer row, then the conflict is returned.
const hookRetryAttempts = 2

// hookedConflictError marks a lost compare-and-swap of a write a hook ran on, so
// [patchWithRetry] stops after [hookRetryAttempts].
type hookedConflictError struct{ err error }

func (c *hookedConflictError) Error() string { return c.err.Error() }
func (c *hookedConflictError) Unwrap() error { return c.err }

// retryLimit is the attempt bound of a write that failed with err.
func retryLimit(err error) int {
	var hc *hookedConflictError
	if errors.As(err, &hc) {
		return hookRetryAttempts
	}
	return casRetryAttempts
}

// hookApplied records a hook that changed a write, for its audit summary.
type hookApplied struct {
	name    string
	changed []string
	patch   entity.Patch
}

func (h hookApplied) ran() bool { return h.name != "" }

// hookNameLimit is the longest hook name an audit summary holds in full.
const hookNameLimit = 200

// label starts the audit summary part of the hook, before the names of the
// properties it changed. It is empty when the hook changed nothing.
func (h hookApplied) label() string {
	if !h.ran() || len(h.changed) == 0 {
		return ""
	}
	name := []rune(h.name)
	if len(name) > hookNameLimit {
		name = append(name[:hookNameLimit:hookNameLimit], []rune("….lua")...)
	}
	return "hook:" + string(name) + ": "
}

// runSaveHook runs the hook of e's type on e, against old (nil on create),
// and applies what it changed to e. A Manager without hooks, a cascade
// write and a type without a hook return a zero hookApplied.
func runSaveHook(ctx context.Context, m *Manager, e, old *entity.Entity) (hookApplied, error) {
	hooks := m.deps.TxHooks.Save
	if hooks == nil || m.cascadeWrite || !hooks.Has(e.Type) {
		return hookApplied{}, nil
	}
	if store.TxView(ctx) != nil {
		return hookApplied{}, hookError(ctx, e, errHookInTx)
	}
	var oldProps map[string]any
	if old != nil {
		oldProps = old.Properties
	}
	ch, err := hooks.BeforeSave(ctx, e.Type, e.Properties, oldProps)
	if err != nil {
		return hookApplied{}, hookError(ctx, e, err)
	}
	if err := rejectComputedPatch(m.deps, e.Type, ch.Patch.Properties, ch.Patch.MetaUnset); err != nil {
		return hookApplied{}, hookError(ctx, e, err)
	}
	ch.Patch.Apply(e)
	changed := slices.Sorted(slices.Values(append(slices.Collect(maps.Keys(ch.Patch.Properties)),
		ch.Patch.MetaUnset...)))
	return hookApplied{name: ch.Name, changed: changed, patch: ch.Patch}, nil
}

// hookError maps a hook's error: a refusal is a validation error, anything
// else is logged and returned as [ErrHookFailed].
func hookError(ctx context.Context, e *entity.Entity, err error) error {
	var verr *metamodel.ValidationError
	if errors.As(err, &verr) {
		return newValidationError([]*metamodel.ValidationError{verr})
	}
	slog.ErrorContext(ctx, "before-save hook failed", "type", e.Type, "id", e.ID, "error", err)
	return fmt.Errorf("%w for %s", ErrHookFailed, e.Type)
}

// updateSummary is the audit summary of an update from old to e. pre holds
// e's values before the hook ran; a name only the hook changed is listed
// under the hook, not as the caller's.
func updateSummary(old, e *entity.Entity, pre map[string]any, h hookApplied) string {
	if h.label() == "" {
		return updateEntitySummary(old, e)
	}
	var oldProps map[string]any
	if old != nil {
		oldProps = old.Properties
	}
	callerNames := changedNames(oldProps, pre)
	var own []string
	for _, n := range changedNames(oldProps, e.Properties) {
		if slices.Contains(callerNames, n) || !slices.Contains(h.changed, n) {
			own = append(own, n)
		}
	}
	return hookedSummary(own, contentPart(old, e), h)
}

// hookedSummary is the summary of an update whose hook changed properties.
// When the names do not all fit, each of the two lists gets at least half of
// the room.
func hookedSummary(own []string, content string, h hookApplied) string {
	tail := content + "; " + h.label()
	room := summaryLimit - utf8.RuneCountInString(updatedPrefix+tail)
	free := room - utf8.RuneCountInString(joinNames(own, room))
	hookNames := joinNames(h.changed, max(room/2, free))
	return updatedNames(own, summaryLimit-utf8.RuneCountInString(tail+hookNames)) + tail + hookNames
}

// createdByHook is the summary of a create whose hook changed properties.
func createdByHook(h hookApplied) string {
	head := "created; " + h.label()
	return head + joinNames(h.changed, summaryLimit-utf8.RuneCountInString(head))
}

// hookCreate runs the hook on the values a create of opts would store, and
// carries what it changed in opts. It runs before the create opens a store
// transaction; [buildCandidateEntity] applies the change.
func hookCreate(ctx context.Context, m *Manager, entityType string, opts *createCoreOpts) error {
	hooks := m.deps.TxHooks.Save
	if hooks == nil || m.cascadeWrite || !hooks.Has(entityType) {
		return nil
	}
	def, ok := m.deps.Meta.GetEntityDef(entityType)
	if !ok {
		return metamodel.UnknownEntityTypeError(m.deps.Meta, entityType)
	}
	e := entity.New(opts.ID, entityType)
	if err := proposeCreate(ctx, m.deps, def, e, *opts); err != nil {
		return err
	}
	h, err := runSaveHook(ctx, m, e, nil)
	if err != nil || !h.ran() {
		return err
	}
	opts.hookPatch = &h.patch
	if h.label() != "" {
		opts.record = auditCreateSummary(m, createdByHook(h))
	}
	return nil
}

// hookFirst runs the hook on e when run is set, and returns e's values from
// before it ran, for the audit summary.
func hookFirst(ctx context.Context, m *Manager, e, old *entity.Entity, run bool) (map[string]any, hookApplied, error) {
	pre := maps.Clone(e.Properties)
	if !run {
		return pre, hookApplied{}, nil
	}
	h, err := runSaveHook(ctx, m, e, old)
	return pre, h, err
}
