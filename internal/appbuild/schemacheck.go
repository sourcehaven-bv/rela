package appbuild

import (
	"context"
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/acl"

	"github.com/Sourcehaven-BV/rela/internal/computed"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/scopes"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/worlds"
	"github.com/Sourcehaven-BV/rela/internal/writerule"
)

// CheckSchemaCompiles compiles every expression in meta and returns one
// message per failure. It runs the compilers a server build runs (worlds,
// computed properties, query scopes, transitions, rules enforced on write).
// It also compiles the validation rules' conditions and filters, which
// otherwise compile only when validation runs and would then fail per rule
// rather than on save.
//
// The flows.yaml triggers are checked by [CheckTriggers].
//
// st answers nothing here: the transition compiler accepts
// related(...) only when a binder is wired, and a binder needs a store.
func CheckSchemaCompiles(meta *metamodel.Metamodel, st store.Store) []string {
	var problems []string
	add := func(what string, err error) {
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", what, err))
		}
	}
	_, err := worlds.Compile(meta)
	add("worlds", err)
	_, err = computed.Compile(meta)
	add("computed properties", err)
	_, err = rollup.Compile(meta)
	add("roll-up properties", err)
	_, err = scopes.Compile(meta)
	add("query scopes", err)
	_, err = CompileHeadlessFlows(meta, st)
	add("transitions", err)
	_, err = writerule.NewSet(meta)
	add("validations enforced on write", err)
	problems = append(problems, validator.CheckRules(meta)...)
	return append(problems, validator.CopyGuardProblems(meta)...)
}

// LoadTriggers reads flows.yaml through r and decodes its `triggers:` against
// meta. It returns nil when the file is absent or declares no triggers.
func LoadTriggers(ctx context.Context, r configReader, meta *metamodel.Metamodel) ([]triggers.Rule, error) {
	data, err := readFlowsFile(ctx, r)
	if err != nil {
		return nil, err
	}
	return triggers.Parse(data, meta)
}

// CheckTriggers decodes and compiles the flows.yaml triggers against meta,
// as a server build does. A schema change can break a trigger that names a
// type, property or relation the change removes. The error text starts with
// the file name.
//
// Compiling a `related(...)` condition checks it against the schema and
// queries nothing, so `rela validate`, which opens no store, passes nil.
// policy is acl.yaml, or nil; its user_entity_type is the type notify
// recipients found without a property must have, as at server build.
func CheckTriggers(
	ctx context.Context, r configReader, meta *metamodel.Metamodel, st store.Store, policy *acl.Policy,
) error {
	data, err := readFlowsFile(ctx, r)
	if err != nil {
		return err
	}
	return CheckTriggerData(data, meta, st, policy) //nolint:contextcheck // New takes no ctx; git lookup has a timeout
}

// CheckTriggerData is [CheckTriggers] over flows.yaml content that need not
// be on disk yet, such as a Configure draft. data is nil when the file is
// absent.
func CheckTriggerData(data []byte, meta *metamodel.Metamodel, st store.Store, policy *acl.Policy) error {
	rules, err := triggers.Parse(data, meta)
	if err != nil || len(rules) == 0 {
		return err
	}
	match := func(context.Context, store.GraphQuery, []string) (map[string]bool, error) {
		return nil, errors.New("appbuild: CheckTriggers answers no traversal")
	}
	if st != nil {
		match = store.IDMatcher(st)
	}
	binder, err := relresolve.NewBinder(meta, relresolve.Ungated, match)
	if err != nil { // coverage-ignore: defensive: meta, gate and match are all non-nil here
		return err
	}
	opts := []triggers.Option{triggers.WithTraversals(binder), triggers.WithPersonType(PersonType(policy))}
	if _, err := triggers.New(meta, rules, opts...); err != nil {
		return fmt.Errorf("flows.yaml: triggers: %w", err)
	}
	return nil
}
