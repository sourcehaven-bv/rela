package appbuild

import (
	"context"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/savehook"
)

// loadHooks compiles the flows.yaml `hooks:` in data at boot, reading the
// hook files through files, and logs its warnings. A hook that does not
// load fails the boot, and so a reload keeps the previous generation.
func loadHooks(data []byte, meta *metamodel.Metamodel, policy *acl.Policy, files configReader) (*savehook.Set, error) {
	set, warnings, err := savehook.Parse(context.Background(), data, meta, policy, files)
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		slog.Warn("flows.yaml: hooks", "warning", w)
	}
	return set, nil
}

// loadTriggersAndHooks parses the triggers and compiles the hooks of the
// flows.yaml in data.
func loadTriggersAndHooks(data []byte, meta *metamodel.Metamodel, policy *acl.Policy,
	files configReader) ([]triggers.Rule, *savehook.Set, error) {
	rules, err := triggers.Parse(data, meta)
	if err != nil {
		return nil, nil, err
	}
	hooks, err := loadHooks(data, meta, policy, files)
	if err != nil {
		return nil, nil, err
	}
	return rules, hooks, nil
}

// CheckHookData compiles the flows.yaml `hooks:` in data as a server build
// does, reading the hook files through files, and returns its warnings. data
// is nil when the file is absent. policy may be nil (no acl.yaml). The error
// text starts with the file name.
func CheckHookData(
	ctx context.Context, data []byte, meta *metamodel.Metamodel, policy *acl.Policy, files configReader,
) ([]string, error) {
	_, warnings, err := savehook.Parse(ctx, data, meta, policy, files)
	return warnings, err
}

// CheckHooks is [CheckHookData] over the flows.yaml r reads.
func CheckHooks(
	ctx context.Context, r configReader, meta *metamodel.Metamodel, policy *acl.Policy, files configReader,
) ([]string, error) {
	data, err := readFlowsFile(ctx, r)
	if err != nil {
		return nil, err
	}
	return CheckHookData(ctx, data, meta, policy, files)
}

// saveHooks adapts a [savehook.Set] to [entitymanager.SaveHooks].
type saveHooks struct{ set *savehook.Set }

// saveHooksFor returns the manager's hooks over set, nil when set is nil.
func saveHooksFor(set *savehook.Set) entitymanager.SaveHooks {
	if set == nil {
		return nil
	}
	return saveHooks{set: set}
}

func (h saveHooks) Has(entityType string) bool { return h.set.Has(entityType) }

func (h saveHooks) BeforeSave(
	ctx context.Context, entityType string, props, old map[string]any,
) (entitymanager.SaveHookChange, error) {
	res, err := h.set.BeforeSave(ctx, entityType, props, old)
	return entitymanager.SaveHookChange{Name: res.Name, Patch: res.Patch}, err
}
