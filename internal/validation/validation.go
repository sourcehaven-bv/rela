// Package validation provides custom validation rule checking for entities.
// It encapsulates the logic for evaluating metamodel validation rules against
// entity sets, supporting scoped validation for view-based analysis.
package validation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// Violation represents a custom validation rule violation.
type Violation struct {
	RuleName    string
	Description string
	Severity    string // "error" or "warning"
	EntityID    string
	EntityTitle string

	// Message is the per-entity explanation a Lua rule returned for THIS
	// entity: which of the rule's several possible defects this one has,
	// and what to do about it. Description stays the rule's own text, the
	// same for every violation of the rule, so the two are not
	// interchangeable and neither may overwrite the other.
	//
	// Empty for every non-Lua rule, and for a Lua rule that returns no
	// message: the rule description alone is then the whole finding, and
	// renderers must omit the message rather than print an empty line.
	Message string

	// Face names the content state this violation is about, as the
	// operator DECLARED it — so the bare face reports its declared name
	// rather than the empty string it is stored under.
	//
	// Empty for a type that declares no faces, where there is no state to
	// name. Load-bearing for a faced type: an entity's states are separate
	// rows validated separately, so an id alone cannot say which one is
	// wrong (TKT-4Y6CMV).
	Face string

	// Detail carries optional structured specifics about *why* this
	// violation fired, for surfacing beyond the flat Description and
	// Message. For
	// content required-headers rules it holds the missing exact
	// headers (see MissingRequiredHeaders). Nil for violations with no
	// structured detail (Lua, then-filter, property rules).
	Detail []string
}

// Result aggregates the outputs of a validation pass: rule findings,
// Lua failures, and load-time failures. The three slices are
// semantically distinct:
//
//   - Violations: rule ran successfully and found a problem with an
//     entity.
//   - ScriptErrors: a Lua rule failed to run (compile, runtime,
//     timeout, or contract violation like wrong return type) — the
//     rule did NOT report on entities.
//   - LoadErrors: a `lua_file:` rule's script could not be opened
//     (config-level failure, no Lua VM ever ran).
//
// Splitting these prevents the CLI from conflating "entity violated
// rule" (a finding) with "rule did not run" (an environment problem).
type Result struct {
	Violations []Violation
	RuleFailures

	scriptRules map[*lua.ScriptError]string

	// nilSelector is set when a `when_condition:` stopped at an absent value,
	// which reads as "the rule does not apply". [Service.CheckGuard] is
	// stricter.
	nilSelector bool
}

// RuleFailures is what a run did not judge: rules that failed to run, and
// rows a rule applies to but could not read.
type RuleFailures struct {
	// ScriptErrors describe Lua failures (compile, runtime, timeout,
	// contract), each with the path, line and source slice to render.
	ScriptErrors []*lua.ScriptError
	// LoadErrors describe rules whose config or script could not be loaded,
	// or whose condition could not be evaluated on an entity.
	LoadErrors []LoadError
	// Unread lists the rows a rule applies to but could not read, such as
	// git-crypt files without the key (TKT-C9CCC13).
	Unread []UnreadRow
}

// LoadError records a `lua_file:` rule whose script could not be
// loaded. Message is already sanitized by loadLuaScript (no system
// paths leaked).
type LoadError struct {
	RuleName string
	Message  string
}

// HasErrors reports whether any rule failed to execute (Lua failure
// or script-load failure) or left a row unread. Unrelated to whether Violations were
// found — a clean run with violations still has HasErrors() == false.
func (r RuleFailures) HasErrors() bool {
	return len(r.ScriptErrors) > 0 || len(r.LoadErrors) > 0 || len(r.Unread) > 0
}

// UnreadRow is a row a rule applies to but did not judge, because its stored
// content could not be read.
type UnreadRow struct {
	RuleName string
	EntityID string
	Face     string
}

func loadFailure(rule, msg string) Result {
	return Result{RuleFailures: RuleFailures{LoadErrors: []LoadError{{RuleName: rule, Message: msg}}}}
}

// errRelationsUnread means a relation read failed, so a count is unknown. It
// carries no cause: checkRelationConstraint logs that.
var errRelationsUnread = errors.New("relations could not be read")

// relationsUnread is the whole result of a rule whose read of relType failed
// on some entity. It names no entity and drops what other entities gave. An
// access check fails only where a hidden neighbor may exist, so either one
// would show the caller which entity has such an edge.
func relationsUnread(rule, relType string, locked []*entity.Entity) Result {
	res := loadFailure(rule, fmt.Sprintf("relations %q: %v", relType, errRelationsUnread))
	res.Unread = unreadRows(rule, locked)
	return res
}

func unreadRows(rule string, locked []*entity.Entity) []UnreadRow {
	if len(locked) == 0 {
		return nil
	}
	out := make([]UnreadRow, len(locked))
	for i, e := range locked {
		out[i] = UnreadRow{RuleName: rule, EntityID: e.ID, Face: string(e.Face)}
	}
	return out
}

// Service validates entities against custom metamodel rules.
type Service struct {
	deps  lua.ReadDeps
	cache *lua.Cache

	// graph serves relation-cardinality constraints. Nil until WithGraph
	// supplies one; see that method for why nil denies rather than passes.
	graph Graph

	// ev is the predicate condition engine for `When:`/`Then:` rules
	// (TKT-J4IR1G): filter clauses are transpiled + compiled once (cached
	// in the Evaluator) and evaluated per entity. Built lazily against
	// deps.Meta.
	evOnce sync.Once
	ev     *predicatefns.Evaluator

	// traversals answers `related(...)` in when/then conditions
	// (TKT-205V2N). Nil until WithTraversals supplies one; a rule using
	// related() then reports a LoadError rather than evaluating.
	traversals TraversalBinder

	// rows picks the row a `per: entity` rule judges for each entity. Nil
	// until WithEntityRows supplies one; such a rule then reports a
	// LoadError rather than falling back to a per-face run.
	rows EntityRowPicker
}

// EntityRowPicker keeps one row per entity of rows: the face the default
// world serves, or the entity's first declared face when that world excludes
// it (store.EntityRows). rows are the candidates of one rule, whole families
// of the rows the caller could read. The wiring site supplies it because
// only it holds the compiled worlds (BUG-8KDJRFP).
type EntityRowPicker func(rows []*entity.Entity) []*entity.Entity

// WithEntityRows wires the picker `per: entity` rules judge through.
func (s *Service) WithEntityRows(p EntityRowPicker) *Service {
	s.rows = p
	return s
}

// TraversalBinder answers the `related(...)` traversals of condition
// programs for a batch of candidates. The wiring site decides what it may
// see: the operator-trust paths bind the raw store, a run under a principal
// binds that principal's gate, so a violation list never reveals an entity
// the requester cannot read.
type TraversalBinder interface {
	Bind(ctx context.Context, entityType string, ids []string, progs ...*predicate.Program) (
		func(rowID string) predicate.TraversalFunc, error)
}

// WithTraversals wires the binder that answers `related(...)` in conditions.
func (s *Service) WithTraversals(b TraversalBinder) *Service {
	s.traversals = b
	return s
}

// evaluator returns the predicate Evaluator bound to the service's
// metamodel, built once.
func (s *Service) evaluator() *predicatefns.Evaluator {
	s.evOnce.Do(func() {
		// The deps' clock, so today() in a rule agrees with rela.today in
		// its Lua and with the rest of the world (lua.Seams).
		if now := s.deps.Seams.Clock; now != nil {
			s.ev = predicatefns.NewEvaluatorWithClock(s.deps.Meta, now)
			return
		}
		s.ev = predicatefns.NewEvaluator(s.deps.Meta)
	})
	return s.ev
}

// readTime is the operation's read time, the one today() in a rule sees.
func (s *Service) readTime(ctx context.Context) time.Time {
	return s.evaluator().ReadTime(ctx)
}

// compileRuleConditions compiles the rule's condition expressions against
// every entity type it could apply to, returning a LoadError per failure.
//
// Compiling here (once per rule) rather than per entity is what makes a
// malformed expression visible: per-entity it would surface as "no
// match", which for `when_condition:` is indistinguishable from "no
// entity qualified".
func (s *Service) compileRuleConditions(
	rule metamodel.ValidationRule, candidates []*entity.Entity,
) []LoadError {
	// A malformed `where:` on a relation constraint is the same class of
	// operator mistake as a malformed condition, and needs the same
	// treatment: parsed per-entity it would fail silently and the
	// constraint would count nothing, so a `max:` gate would report
	// "satisfied" forever. Checked once per rule, before any entity.
	var errs []LoadError
	for relType, c := range rule.Relations {
		if _, err := filter.ParseAll(c.Where); err != nil {
			errs = append(errs, LoadError{
				RuleName: rule.Name,
				Message: fmt.Sprintf("relations %q: invalid where filter: %v",
					relType, err),
			})
		}
	}

	sources := make([]string, 0, 2)
	if rule.WhenCondition != "" {
		sources = append(sources, rule.WhenCondition)
	}
	if rule.ThenCondition != "" {
		sources = append(sources, rule.ThenCondition)
	}
	if len(sources) == 0 {
		return errs
	}

	// The env is per entity type, so compile against each type present in
	// the candidate set. [CheckRules] has already compiled every type the
	// rule applies to at load; this catches a metamodel that skipped it.
	seen := make(map[string]bool, len(candidates))
	for _, e := range candidates {
		if seen[e.Type] {
			continue
		}
		seen[e.Type] = true
		for _, src := range sources {
			prog, err := s.evaluator().Compile(e.Type, src)
			if err == nil {
				err = s.checkTraversals(e.Type, prog)
			}
			if err = withConditionHint(err); err != nil {
				errs = append(errs, LoadError{
					RuleName: rule.Name,
					Message: fmt.Sprintf("condition %q on %q: %v",
						src, e.Type, err),
				})
			}
		}
	}
	return errs
}

// checkTraversals refuses a `related(...)` the service cannot answer: one
// that does not resolve against the metamodel, or any at all when no binder
// is wired.
func (s *Service) checkTraversals(entityType string, prog *predicate.Program) error {
	if len(prog.Traversals()) == 0 {
		return nil
	}
	if s.traversals == nil {
		return fmt.Errorf("%s(...) is not available: no store is wired to answer it", predicate.FuncRelated)
	}
	return predicatefns.ValidateTraversals(s.deps.Meta, entityType, prog)
}

// ruleTraversals answers the rule's `related(...)` traversals for every
// candidate, once per entity type over all of that type's candidates, before
// any entity is evaluated, so a traversal failure is reported once per type.
//
// A row on a named face is answered by its id like any other. A condition
// follows identity-scoped relations only, whose edges belong to the whole
// entity, so every face of an id has the same answer (BUG-8KDJRFP). The
// returned map has no entry for a type without traversals.
func (s *Service) ruleTraversals(
	ctx context.Context, rule metamodel.ValidationRule, candidates []*entity.Entity,
) (map[string]func(string) predicate.TraversalFunc, []LoadError) {
	progsByType := map[string][]*predicate.Program{}
	idsByType := map[string][]string{}
	type typedID struct{ typ, id string }
	asked := map[typedID]bool{}
	var errs []LoadError
	for _, e := range candidates {
		progs, seen := progsByType[e.Type]
		if !seen {
			for _, src := range []string{rule.WhenCondition, rule.ThenCondition} {
				if src == "" {
					continue
				}
				// Compiled (and cached) by compileRuleConditions already.
				if prog, err := s.evaluator().Compile(e.Type, src); err == nil && len(prog.Traversals()) > 0 {
					progs = append(progs, prog)
				}
			}
			progsByType[e.Type] = progs
		}
		if len(progs) == 0 {
			continue
		}
		if k := (typedID{e.Type, e.ID}); !asked[k] {
			asked[k] = true
			idsByType[e.Type] = append(idsByType[e.Type], e.ID)
		}
	}
	out := map[string]func(string) predicate.TraversalFunc{}
	for typ, progs := range progsByType {
		if len(progs) == 0 {
			continue
		}
		bound, err := s.traversals.Bind(ctx, typ, idsByType[typ], progs...)
		if err != nil {
			return nil, append(errs, LoadError{RuleName: rule.Name, Message: fmt.Sprintf(
				"%s(...) on %q could not be answered: %v", predicate.FuncRelated, typ, err)})
		}
		out[typ] = bound
	}
	return out, errs
}

// matchCondition compiles and evaluates a predicate expression against
// one entity. Unlike matchFilters there is no legacy fallback: an
// expression has only ever had one meaning, so a compile failure is a
// real error rather than a dialect mismatch. traversal answers any
// `related(...)`; nil is fine for an expression without one.
func (s *Service) matchCondition(
	ctx context.Context, e *entity.Entity, source string, traversal predicate.TraversalFunc,
) (bool, error) {
	prog, err := s.evaluator().Compile(e.Type, source)
	if err != nil {
		return false, err
	}
	return s.evaluator().MatchesWithTraversals(ctx, prog, e.Type, e.ID, e.Properties, traversal)
}

// matchFilters evaluates an ANDed set of filter clauses against an
// entity through the predicate condition engine. A clause predicate cannot
// express ([predicatefns.ErrNotTranspilable], e.g. fuzzy-with-wildcard)
// falls back to the exact legacy filter.MatchAll evaluation for the whole
// set (RR-FI4DYL). Any other compile error is returned: [CheckRules]
// refuses such a clause at load, except an unknown property in the
// `when:` of an untyped rule, which excludes the type.
func (s *Service) matchFilters(ctx context.Context, e *entity.Entity, filters []*filter.Filter) (bool, error) {
	prog, err := s.evaluator().CompileFilter(e.Type, filters)
	if err != nil {
		if !errors.Is(err, predicatefns.ErrNotTranspilable) {
			return false, err
		}
		entityDef, ok := s.deps.Meta.GetEntityDef(e.Type)
		if !ok {
			return false, nil
		}
		rec := filter.Record{ID: e.ID, Type: e.Type, Properties: e.Properties}
		return filter.MatchAll(rec, filter.BindDateVariables(filters, s.readTime(ctx)), entityDef, s.deps.Meta)
	}
	return s.evaluator().Matches(ctx, prog, e.Type, e.ID, e.Properties)
}

// New creates a validation service for the given metamodel.
// deps provides read-only lua access for rules that use Lua scripts.
// The ProjectRoot field of deps is used to resolve lua_file paths from
// validations/. The supplied metamodel is authoritative — it overwrites
// deps.Meta so the Go-side rule evaluator and the Lua-side filter helpers
// cannot disagree about which schema is in effect.
func New(meta *metamodel.Metamodel, deps lua.ReadDeps) *Service {
	deps.Meta = meta
	return &Service{deps: deps}
}

// WithCache wires a shared Lua cache into validation runs so
// rela.cache.* inside validation scripts is functional and namespaced
// per-rule. Zero-or-nil cache leaves validation runtimes un-cached.
func (s *Service) WithCache(c *lua.Cache) *Service {
	s.cache = c
	return s
}

// WithGraph wires the graph-read surface relation-cardinality constraints
// (`relations:`) evaluate against. A Service without one reports every such
// constraint as unevaluable rather than satisfied, so a forgotten wiring is
// loud instead of turning a gate into a no-op.
//
// Rules that use no `relations:` block need no graph.
func (s *Service) WithGraph(g Graph) *Service {
	s.graph = g
	return s
}

// Rules returns the validation rules from the metamodel.
func (s *Service) Rules() []metamodel.ValidationRule {
	return s.deps.Meta.Validations
}

// Check runs all validation rules against the given entities.
// If scope is non-nil, only entities in scope are checked.
//
// ctx is propagated into Lua execution: canceling it interrupts an
// in-flight rule. Pass cmd.Context() (cobra) or r.Context() (HTTP) for
// real cancellation; tests use context.Background.
func (s *Service) Check(ctx context.Context, entities []*entity.Entity, scope map[string]bool) Result {
	return s.CheckRules(ctx, entities, scope, nil)
}

// CheckRules runs validation rules against the given entities.
// If ruleNames is nil, all rules are run. Otherwise, only rules in the set are run.
// If scope is non-nil, only entities in scope are checked.
func (s *Service) CheckRules(
	ctx context.Context,
	entities []*entity.Entity,
	scope, ruleNames map[string]bool,
) Result {
	var result Result

	for _, rule := range s.deps.Meta.Validations {
		// Bail out early on parent ctx cancellation so we don't
		// construct N more runtimes that would all fail-fast on the
		// already-dead context. Cheap: ctx.Err() is a single load.
		if ctx.Err() != nil {
			break
		}
		// Skip rules not in the filter set (if filter is specified)
		if ruleNames != nil && !ruleNames[rule.Name] {
			continue
		}

		result.merge(s.CheckRule(ctx, rule, entities, scope))
	}

	return result
}

// CountBySeverity returns counts of errors and warnings from violations.
func CountBySeverity(violations []Violation) (errors, warnings int) {
	for _, v := range violations {
		if v.Severity == "error" {
			errors++
		} else {
			warnings++
		}
	}
	return
}

// CheckRule checks a single rule against entities.
//
// Lua is hoisted to one runtime per rule (not per (rule, entity)) so
// module-local Lua memoization persists across entities and the
// rule's `*lua.Cache` namespace is reused. The runtime is constructed
// at most once per CheckRule invocation; rules without Lua never
// build one.
func (s *Service) CheckRule(
	ctx context.Context,
	rule metamodel.ValidationRule,
	entities []*entity.Entity,
	scope map[string]bool,
) Result {
	// Parse filters
	whenFilters, err := filter.ParseAll(rule.When)
	if err != nil {
		return loadFailure(rule.Name, "when: "+err.Error())
	}
	thenFilters, err := filter.ParseAll(rule.Then)
	if err != nil {
		return loadFailure(rule.Name, "then: "+err.Error())
	}

	candidates, locked := s.filterCandidates(entities, scope, rule, whenFilters)
	if rule.IsPerEntity() {
		if s.rows == nil {
			return loadFailure(rule.Name, "per: entity: this surface cannot pick the row the default world serves")
		}
		candidates = s.rows(candidates)
	}

	// If the rule uses Lua, build a single runtime and reuse it across
	// every entity. luaCtx is nil when the rule has no Lua at all.
	var luaCtx *luaRuleContext
	result := Result{RuleFailures: RuleFailures{Unread: unreadRows(rule.Name, locked)}}

	// Compile the condition expressions once per rule, before touching
	// any entity. A malformed expression is an operator mistake that must
	// be REPORTED: `when_condition:` failing per-entity would silently
	// select nothing, so the rule would check nothing and pass — the
	// silent-skip this key exists to eliminate. Reported as a LoadError,
	// the same channel a broken `lua_file:` uses, and the rule is
	// abandoned rather than run in a half-understood state.
	if loadErrs := s.compileRuleConditions(rule, candidates); len(loadErrs) > 0 {
		result.LoadErrors = append(result.LoadErrors, loadErrs...)
		return result
	}
	traversals, travErrs := s.ruleTraversals(ctx, rule, candidates)
	if traversals == nil {
		result.LoadErrors = append(result.LoadErrors, travErrs...)
		return result
	}
	result.LoadErrors = append(result.LoadErrors, travErrs...)

	hasLua := rule.Lua != "" || rule.LuaFile != ""
	if hasLua {
		built, loadErr := s.buildLuaRuleContext(ctx, rule)
		if loadErr != nil {
			result.LoadErrors = append(result.LoadErrors, *loadErr)
			// Lua won't run for this rule; non-Lua checks still apply
			// (when/then/content) so candidates are still iterated below.
		} else if built != nil {
			luaCtx = built
		}
	}
	// Close the active runtime (if any) on exit. Reassigned below when
	// the runtime is rebuilt after a ScriptError to flush any partial
	// state (half-built coroutines, leaked locals) the rule may have
	// left behind.
	defer func() {
		if luaCtx != nil {
			luaCtx.runtime.Close()
		}
	}()

	evaluate := func(e *entity.Entity) entityResult {
		var traversal predicate.TraversalFunc
		if bound, ok := traversals[e.Type]; ok {
			traversal = bound(e.ID)
		}
		return s.checkEntityAgainstRule(ctx, e, rule, whenFilters, thenFilters, luaCtx, traversal)
	}
	if batch, ok := s.graph.(candidateGraph); ok && len(rule.Relations) > 0 && len(candidates) > 1 && !hasLua {
		return s.checkBatch(ctx, rule, batch, candidates, locked, evaluate, result)
	}
	for _, e := range candidates {
		out := evaluate(e)
		if out.checkRelations {
			out = s.checkRelations(ctx, s.graph, e, rule, out)
		}
		if out.unreadRelation != "" {
			return relationsUnread(rule.Name, out.unreadRelation, locked)
		}
		result.addEntityResult(rule.Name, out)

		// If Lua errored on this entity, the runtime may be in an
		// undefined state (partial coroutines, half-mutated globals).
		// Close it and rebuild a fresh one for the next entity so the
		// next rule invocation cannot observe leaked state. Cost is
		// bounded — only paid when errors actually occur.
		if hasLua && luaCtx != nil && len(out.ScriptErrors) > 0 {
			luaCtx.runtime.Close()
			luaCtx = nil
			rebuilt, loadErr := s.buildLuaRuleContext(ctx, rule)
			// coverage-ignore-start: os-fs-event: rebuild LoadError only fires if the lua_file is deleted between the
			// initial load and the mid-loop
			// rebuild; inline rules never produce a LoadError and there is no test seam to remove the file between
			// rebuild calls
			if loadErr != nil {
				// Script vanished mid-iteration — surface as LoadError
				// and skip Lua for remaining entities.
				result.LoadErrors = append(result.LoadErrors, *loadErr)
			} else if rebuilt != nil {
				// coverage-ignore-end
				luaCtx = rebuilt
			}
		}
	}
	return result
}

// checkBatch collects exactly the rows that reach relation checks after
// selectors and assertions. Replay in candidate order so issues and failures
// retain their order. Lua rules stay serial to preserve script execution order.
func (s *Service) checkBatch(ctx context.Context, rule metamodel.ValidationRule, batch candidateGraph,
	candidates, locked []*entity.Entity, evaluate func(*entity.Entity) entityResult, result Result) Result {
	pending := make([]entityResult, len(candidates))
	var selected []*entity.Entity
	for i, e := range candidates {
		pending[i] = evaluate(e)
		if pending[i].checkRelations {
			selected = append(selected, e)
		}
	}
	if len(selected) > 0 {
		graph := batch.ForCandidates(selected)
		for i, out := range pending {
			if out.checkRelations {
				pending[i] = s.checkRelations(ctx, graph, candidates[i], rule, out)
				if rel := pending[i].unreadRelation; rel != "" {
					return relationsUnread(rule.Name, rel, locked)
				}
			}
		}
	}
	for _, out := range pending {
		result.addEntityResult(rule.Name, out)
	}
	return result
}

func (r *Result) addEntityResult(name string, out entityResult) {
	r.Violations = append(r.Violations, out.Violations...)
	r.addScriptErrors(name, out.ScriptErrors...)
	r.LoadErrors = append(r.LoadErrors, out.LoadErrors...)
	r.nilSelector = r.nilSelector || out.nilSelector
}

// filterCandidates filters entities by scope and entity type. A locked
// (encrypted) row the rule applies to is returned apart, not as a candidate:
// its properties cannot be read, so it is reported as not checked rather than
// judged (TKT-C9CCC13).
func (s *Service) filterCandidates(
	entities []*entity.Entity,
	scope map[string]bool,
	rule metamodel.ValidationRule,
	when []*filter.Filter,
) (candidates, locked []*entity.Entity) {
	applies := map[string]bool{}
	for _, e := range entities {
		if scope != nil {
			if _, ok := scope[e.ID]; !ok {
				continue
			}
		}
		ok, seen := applies[e.Type]
		if !seen {
			ok = rule.AppliesToType(e.Type) && !whenExcludes(s.evaluator(), &rule, e.Type, when)
			applies[e.Type] = ok
		}
		switch {
		case !ok:
		case e.IsLocked():
			locked = append(locked, e)
		default:
			candidates = append(candidates, e)
		}
	}
	return candidates, locked
}

// entityResult is the per-entity outcome of CheckRule. LoadErrors holds a
// selector or relation constraint that could not be evaluated. unreadRelation names a
// relation type whose read failed, which discards the whole rule's result
// (see [relationsUnread]).
type entityResult struct {
	Violations     []Violation
	ScriptErrors   []*lua.ScriptError
	LoadErrors     []LoadError
	unreadRelation string
	checkRelations bool
	nilSelector    bool
}

const keyWhenCondition = "when_condition"

// selectorFailed is the result for an entity on which the rule's selector key
// (`when` or `when_condition`) failed with err. An absent value means the
// rule does not apply ([predicate.ErrNilOperand]). After any other failure it
// is unknown whether the rule applies, so the rule is reported as not run:
// read as "does not apply", it would let a guarded copy through.
func selectorFailed(rule, key string, e *entity.Entity, err error) entityResult {
	if errors.Is(err, predicate.ErrNilOperand) {
		return entityResult{nilSelector: key == keyWhenCondition}
	}
	return entityResult{LoadErrors: []LoadError{{
		RuleName: rule,
		Message:  fmt.Sprintf("%s on %q: %v", key, e.ID, err),
	}}}
}

// selects reports whether rule's `when:` clauses and `when_condition:` both
// match e. When one fails, the result says so and the rule does not apply.
//
// `when_condition:` is compiled as written. Parsed as a filter clause, it
// would name a property that does not exist and select nothing.
func (s *Service) selects(
	ctx context.Context, e *entity.Entity, rule metamodel.ValidationRule,
	whenFilters []*filter.Filter, traversal predicate.TraversalFunc,
) (bool, entityResult) {
	if len(whenFilters) > 0 {
		matches, err := s.matchFilters(ctx, e, whenFilters)
		if err != nil {
			return false, selectorFailed(rule.Name, "when", e, err)
		}
		if !matches {
			return false, entityResult{}
		}
	}
	if rule.WhenCondition == "" {
		return true, entityResult{}
	}
	matches, err := s.matchCondition(ctx, e, rule.WhenCondition, traversal)
	if err != nil {
		return false, selectorFailed(rule.Name, keyWhenCondition, e, err)
	}
	return matches, entityResult{}
}

// checkEntityAgainstRule checks if an entity violates the given rule.
// luaCtx, when non-nil, supplies the per-rule runtime + envelope path
// for Lua execution; passing nil disables the Lua path even when the
// rule defines lua/lua_file (used when the script failed to load).
func (s *Service) checkEntityAgainstRule(
	ctx context.Context,
	e *entity.Entity,
	rule metamodel.ValidationRule,
	whenFilters, thenFilters []*filter.Filter,
	luaCtx *luaRuleContext,
	traversal predicate.TraversalFunc,
) entityResult {
	// An unknown entity type has no rules to apply.
	if _, ok := s.deps.Meta.GetEntityDef(e.Type); !ok {
		return entityResult{}
	}

	// `faces:` narrows the rule to specific content states. Checked before any
	// condition runs: a rule scoped away from this row is not "a rule that
	// found nothing", it is a rule that does not apply, and evaluating its
	// conditions would waste work and muddy the distinction.
	if !ruleAppliesToFace(rule, s.declaredFaceOf(e)) {
		return entityResult{}
	}

	if applies, failed := s.selects(ctx, e, rule, whenFilters, traversal); !applies {
		return failed
	}

	// Check 'then' conditions - if they don't satisfy, it's a violation.
	if len(thenFilters) > 0 {
		if satisfies, err := s.matchFilters(ctx, e, thenFilters); err != nil || !satisfies {
			return entityResult{Violations: []Violation{s.newViolation(rule, e, rule.Description)}}
		}
	}
	if rule.ThenCondition != "" {
		// An eval error means the assertion could not be shown to hold,
		// so it is a violation — the same direction as a `then:` clause
		// that fails to match. A malformed expression never reaches
		// here: compileRuleConditions abandons the rule first.
		if satisfies, err := s.matchCondition(ctx, e, rule.ThenCondition, traversal); err != nil || !satisfies {
			return entityResult{Violations: []Violation{s.newViolation(rule, e, rule.Description)}}
		}
	}

	// Check Lua validation rules. A Lua failure (scriptErr) is
	// surfaced but does NOT suppress the content check that follows,
	// so a rule defining both `lua:` and `content:` still flags
	// content violations even when the Lua portion errored. Lua
	// violations short-circuit content, matching pre-change
	// behavior where the rule reported once per entity.
	var out entityResult
	if luaCtx != nil {
		// The Lua path runs through luaCtx.runtime, built with
		// lua.WithContext(ctx); applyTimeout derives the per-entity budget
		// from that cached parent ctx. contextcheck can't follow that flow
		// across the gopher-lua SetContext boundary.
		//nolint:contextcheck // ctx threaded via WithContext on luaCtx.runtime
		luaViolations, scriptErr := s.runLuaForEntity(e, rule, luaCtx)
		if scriptErr != nil {
			out.ScriptErrors = append(out.ScriptErrors, scriptErr)
		} else if len(luaViolations) > 0 {
			out.Violations = append(out.Violations, luaViolations...)
			return out
		}
	}

	// Check content rules. On failure, attach the missing exact
	// headers as structured Detail (nil when the failure is a pattern
	// or checklist miss, which carry no actionable literal detail).
	if rule.Content != nil && !CheckContentRule(e.Content, rule.Content) {
		v := s.newViolation(rule, e, rule.Description)
		if missing := MissingRequiredHeaders(e.Content, rule.Content); len(missing) > 0 {
			v.Detail = missing
		}
		out.Violations = append(out.Violations, v)
	}

	out.checkRelations = len(rule.Relations) > 0
	return out
}

func (s *Service) checkRelations(
	ctx context.Context, graph Graph, e *entity.Entity, rule metamodel.ValidationRule, out entityResult,
) entityResult {
	for _, relType := range slices.Sorted(maps.Keys(rule.Relations)) {
		detail, ok, err := s.checkRelationConstraint(ctx, graph, e, relType, rule.Relations[relType])
		switch {
		case errors.Is(err, errRelationsUnread):
			return entityResult{unreadRelation: relType}
		case err != nil:
			// The check could not run. Reported rather than swallowed:
			// a gate that silently "passes" because it never ran is
			// indistinguishable from a gate that verified something.
			out.LoadErrors = append(out.LoadErrors, LoadError{
				RuleName: rule.Name,
				Message:  fmt.Sprintf("relations %q on %q: %v", relType, e.ID, err),
			})
		case !ok:
			v := s.newViolation(rule, e, rule.Description)
			v.Detail = []string{detail}
			out.Violations = append(out.Violations, v)
		}
	}

	return out
}

// checkRelationConstraint evaluates a single relation-cardinality
// constraint against an entity. It counts outgoing relations of relType
// whose target entity matches every `where` filter, then checks the count
// against the constraint's Min/Max bounds. Returns (detail, false) with a
// human-readable summary when the constraint is violated, ("", true) when
// satisfied.
//
// A failure that prevents the count from being trusted — no graph wired,
// or the relation read itself failing — is returned as an error rather
// than reported as "satisfied". Silently satisfying the gate is the worst
// available outcome: these constraints are the workflow gates standing
// between a broken ticket and `status=done`, so a check that could not run
// must say so rather than wave the entity through.
//
// Counting is per EDGE of the judged row, not per distinct target. An outgoing
// edge of another face does not count. See [Related] and [Graph].
func (s *Service) checkRelationConstraint(
	ctx context.Context, graph Graph,
	e *entity.Entity,
	relType string,
	c metamodel.RelationConstraint,
) (detail string, satisfied bool, err error) {
	if c.Min == nil && c.Max == nil {
		return "", true, nil
	}
	// A missing graph is a wiring error, not a reason to pass. Denying a
	// read and satisfying a validation gate are opposite outcomes, so this
	// reports instead (same reasoning as RR-X9NVHI's nil-reader denial).
	if graph == nil {
		return "", false, errors.New("no graph wired")
	}

	// Parsed again here (compileRuleConditions already reported a bad
	// filter as a LoadError and abandoned the rule) so this function is
	// safe to call directly.
	whereFilters, err := filter.ParseAll(c.Where)
	if err != nil {
		return "", false, fmt.Errorf("invalid where filter: %w", err)
	}
	whereFilters = filter.BindDateVariables(whereFilters, s.readTime(ctx))

	dir := DirectionOutgoing
	if c.IsIncoming() {
		dir = DirectionIncoming
	}
	// Only read far entities when something will actually look at one. A
	// bare `min:`/`max:` with no filters counts edges, and resolving each
	// far end anyway would be a per-row lookup on a whole-graph scan.
	resolveFar := len(whereFilters) > 0 || c.TargetType != ""
	related, err := graph.RelatedEntities(ctx, e.Ref(), relType, dir, resolveFar)
	if err != nil {
		slog.WarnContext(ctx, "validation: relations could not be read; the rule is not checked",
			"relation", relType, "entity", e.ID, "err", err)
		return "", false, errRelationsUnread
	}

	known, unknown := 0, 0
	for _, rel := range related {
		switch s.judgeEdge(rel, c, whereFilters, resolveFar) {
		case edgeMatches:
			known++
		case edgeUnknown:
			unknown++
		case edgeExcluded:
		}
	}

	constraintDesc := describeRelationConstraint(relType, c)
	if c.Min != nil && known < *c.Min {
		return fmt.Sprintf("requires at least %d %s relation(s), has %d",
			*c.Min, constraintDesc, known), false, nil
	}
	if c.Max != nil && known+unknown > *c.Max {
		return fmt.Sprintf("must have at most %d %s relation(s), has %d",
			*c.Max, constraintDesc, known+unknown), false, nil
	}
	return "", true, nil
}

// edgeVerdict says whether one edge matches a relation constraint's filters.
type edgeVerdict int

const (
	edgeExcluded edgeVerdict = iota
	edgeMatches
	// edgeUnknown is an edge whose far entity could not be judged.
	edgeUnknown
)

// judgeEdge decides whether one edge matches c's type and property filters.
//
// Each bound fails closed on an unknown edge: it counts against `max:` and
// does not count toward `min:`. Either way around, a gate would report
// "satisfied" because the edges it is about could not be checked.
//
// That covers the edges that REACH here: dangling references and `where`
// clauses the far type cannot answer. Edges whose endpoints the acting
// identity may not see are already gone — the gated reader drops them
// upstream — which is deliberate and documented on
// [metamodel.RelationConstraint]: a gate speaks about the visible graph, not
// the whole one.
func (s *Service) judgeEdge(
	rel Related, c metamodel.RelationConstraint, whereFilters []*filter.Filter, resolveFar bool,
) edgeVerdict {
	// Nothing was read, so there is nothing to filter on: every edge counts,
	// exactly as before this seam existed.
	if !resolveFar {
		return edgeMatches
	}

	// A type filter is answered from the edge's own far type. An UNRESOLVED
	// edge has none, so it cannot be shown to be excluded and falls through
	// to the fail-closed decision rather than being dropped here — dropping
	// it would be the undercount a `max:` bound reads as success.
	if !rel.Resolved {
		return edgeUnknown
	}
	if c.TargetType != "" && !s.sameEntityType(rel.Type, c.TargetType) {
		return edgeExcluded
	}
	if len(whereFilters) == 0 {
		return edgeMatches
	}

	targetDef, ok := s.deps.Meta.GetEntityDef(rel.Type)
	if !ok {
		return edgeUnknown
	}
	return s.judgeWhere(rel, targetDef, whereFilters)
}

// judgeWhere ANDs the `where` clauses on the far entity. A clause that does
// not match excludes the edge, whatever the others say. Otherwise the edge is
// unknown when a clause could not be judged.
func (s *Service) judgeWhere(rel Related, def *metamodel.EntityDef, where []*filter.Filter) edgeVerdict {
	verdict := edgeMatches
	for _, f := range where {
		switch s.judgeClause(rel, def, f) {
		case edgeExcluded:
			return edgeExcluded
		case edgeUnknown:
			verdict = edgeUnknown
		case edgeMatches:
		}
	}
	return verdict
}

// judgeClause judges one `where` clause. A value that is not of the declared
// type settles it only when the clause tests for an empty value, or when some
// element of a list matches. `!=` is settled by no element matching, which a
// malformed element leaves open.
func (s *Service) judgeClause(rel Related, def *metamodel.EntityDef, f *filter.Filter) edgeVerdict {
	prop, ok := def.Properties[f.Property]
	if !ok {
		return edgeUnknown
	}
	rec := filter.Record{ID: rel.ID, Type: rel.Type, Properties: rel.Properties}
	matches, err := filter.Match(rec, f, &prop, s.deps.Meta)
	if err != nil {
		return edgeUnknown
	}
	found := matches != (f.Operator == filter.OpNotEqual)
	if !found && f.Value != "" && predicatefns.OffType(s.deps.Meta, &prop, rel.Properties[f.Property]) {
		return edgeUnknown
	}
	if matches {
		return edgeMatches
	}
	return edgeExcluded
}

// sameEntityType reports whether two type names denote the same declared
// type, resolving aliases on both sides.
//
// A `target_type` may legitimately be written as an alias, and the stored
// entity carries whichever spelling it was created with. Comparing the raw
// strings would make an aliased constraint match nothing — and a constraint
// that matches nothing passes forever.
func (s *Service) sameEntityType(got, want string) bool {
	if got == want {
		return true
	}
	return s.deps.Meta.ResolveAlias(got) == s.deps.Meta.ResolveAlias(want)
}

// describeRelationConstraint renders a relation type plus its target
// filters into a compact human string, e.g. `has-review (status=done)`.
func describeRelationConstraint(relType string, c metamodel.RelationConstraint) string {
	desc := "'" + relType + "'"
	// Direction is named only when it is not the default, so the message for
	// every rule written before this key existed is unchanged.
	if c.IsIncoming() {
		desc += " incoming"
	}
	var parts []string
	if c.TargetType != "" {
		parts = append(parts, "type="+c.TargetType)
	}
	parts = append(parts, c.Where...)
	if len(parts) > 0 {
		desc += " (" + strings.Join(parts, ", ") + ")"
	}
	return desc
}

// newViolation constructs a Violation tagged with the rule's metadata.
// description is the rule text to report under; Lua-sourced violations are
// built directly in runLuaForEntity, which additionally sets Message.
//
// A method rather than a free function so it can resolve the entity's stored
// face back to the name the operator declared — see declaredFaceOf.
func (s *Service) newViolation(rule metamodel.ValidationRule, e *entity.Entity, description string) Violation {
	return Violation{
		Face:        s.declaredFaceOf(e),
		RuleName:    rule.Name,
		Description: description,
		Severity:    rule.GetSeverity(),
		EntityID:    e.ID,
		EntityTitle: e.Title(),
	}
}

// runLuaForEntity runs the per-rule Lua against a single entity, using
// the runtime built once in CheckRule. Returns the violations parsed
// from the Lua return value, or a *lua.ScriptError if the Lua failed
// (compile, runtime, timeout, contract violation).
func (s *Service) runLuaForEntity(
	e *entity.Entity, rule metamodel.ValidationRule, luaCtx *luaRuleContext,
) ([]Violation, *lua.ScriptError) {
	luaViolations, scriptErr := s.validateLuaWithRuntime(e, rule, luaCtx)
	if scriptErr != nil {
		return nil, scriptErr
	}
	if len(luaViolations) == 0 {
		return nil, nil
	}
	violations := make([]Violation, len(luaViolations))
	for i, lv := range luaViolations {
		// Description stays the rule's text and Message carries what the
		// script said about THIS entity. Folding the script message into
		// Description (as this once did) loses the rule text wherever a
		// renderer groups violations under their rule.
		violations[i] = Violation{
			Face:        s.declaredFaceOf(e),
			RuleName:    rule.Name,
			Description: rule.Description,
			Message:     lv.Message,
			Severity:    lv.Severity,
			EntityID:    e.ID,
			EntityTitle: e.Title(),
		}
	}
	return violations, nil
}

// declaredFaceOf names the content state a row belongs to, as the operator
// wrote it in `faces:`.
//
// The bare face is STORED as the empty coordinate, so reporting e.Face
// verbatim would leave a violation on the bare row indistinguishable from one
// on a type that has no faces at all — and both from each other when an entity
// has several states. Mapping back to the declared name is what makes a
// violation actionable (TKT-4Y6CMV).
//
// Returns "" for a type that declares no faces: there is no state to name, and
// an invented one would be noise on every unfaced project.
func (s *Service) declaredFaceOf(e *entity.Entity) string {
	if e == nil || s.deps.Meta == nil {
		return ""
	}
	def, ok := s.deps.Meta.GetEntityDef(e.Type)
	if !ok || len(def.Faces) == 0 {
		return ""
	}
	return e.Face.String()
}

// ruleAppliesToFace reports whether a rule scoped with `faces:` covers the
// given declared face.
//
// An empty scope means every state — see ValidationRule.Faces for why that is
// the default. An unfaced type reports an empty face and is matched only by an
// unscoped rule, which is right: a rule naming states cannot be about a type
// that has none.
func ruleAppliesToFace(rule metamodel.ValidationRule, declared string) bool {
	if len(rule.Faces) == 0 {
		return true
	}
	return slices.Contains(rule.Faces, declared)
}
