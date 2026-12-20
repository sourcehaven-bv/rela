// Package analysis exposes the read-only analysis facades the CLI
// uses to surface graph health: orphans, duplicates, gaps, cardinality
// violations, custom Lua validations, and orphan temp files left by
// interrupted writes. The service depends only on the focused
// primitives it needs (Store, Meta, Tracer, FS, Paths, Lua deps) so it
// can be constructed at any wiring site.
package analysis

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/schema"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/tracer"
	"github.com/Sourcehaven-BV/rela/internal/validation"
	"github.com/Sourcehaven-BV/rela/internal/validationgraph"
)

// ValidationFilter specifies which validation rules to run. Multiple
// filters union (OR).
type ValidationFilter struct {
	RuleName   string
	EntityType string
}

// Options configures analysis scope. Scope (when non-nil)
// limits analysis to specific entity IDs; nil means all entities.
type Options struct {
	Scope map[string]bool
}

// Coverage states what one finding of a check stands for (BUG-95W7MV). Each
// report prints it in its header, so a reader knows whether a faced type was
// judged per face or per family.
const (
	// CoverageFamily: one finding per id, judged over all of its faces.
	CoverageFamily = "families (one finding per id, over every face)"
	// CoverageEveryFace: every face row is compared, but rows of one id
	// never match each other.
	CoverageEveryFace = "every face (rows of different ids)"
	// CoveragePerFace: rows are compared only with rows of the same face.
	CoveragePerFace = "per face (ids sharing a value within one face)"
	// CoverageEachRow: every face row is checked on its own.
	CoverageEachRow = "every face (each row checked on its own)"
	// CoverageCardinality: see [schema.CardinalityViolation].
	CoverageCardinality = "per face for outgoing content-scoped bounds, otherwise families"
)

// Orphan is a family no edge connects, on any of its faces. Title is set
// for a faceless entity only: a faced family has no row at the bare id, so
// it is reported by id and faces.
type Orphan struct {
	ID    string        `json:"id"`
	Type  string        `json:"type"`
	Title string        `json:"title,omitempty"`
	Faces []entity.Face `json:"faces,omitempty"`
}

// DuplicateGroup represents entity rows with the same normalized title. Each
// row carries its Face, so a faced row is reported by its ref. A group always
// spans at least two ids.
type DuplicateGroup struct {
	Title    string
	Entities []*entity.Entity
}

// UniqueViolation represents a group of entities of the same type that
// share a value for a property declared `unique: true` in the metamodel
// — i.e. a natural-key collision the write path would reject today, but
// which may already exist in data that predates the constraint. Reported
// by [Service.FindUniqueViolations] so an operator can find and fix
// pre-existing duplicates before (or after) enabling `unique: true`.
//
// A violation is judged within one face: Face names it, and every entity
// in Entities is a row of that face.
//
// System is set for an external ref (TKT-SM20FG): the (system, id) pair is
// unique across every type declaring the system, so EntityType and Property
// are empty and Value is the shared id.
type UniqueViolation struct {
	EntityType string
	Property   string
	System     string
	Face       entity.Face
	Value      string
	Entities   []*entity.Entity
}

// GapResult contains gaps in an ID sequence.
type GapResult struct {
	Prefix  string
	Missing []string
}

// CardinalityViolation re-exports schema.CardinalityViolation so CLI
// consumers don't need to import internal/schema directly.
type CardinalityViolation = schema.CardinalityViolation

// ValidationViolation re-exports validation.Violation so CLI
// consumers don't need to import internal/validation directly.
type ValidationViolation = validation.Violation

// ValidationResult re-exports validation.Result.
type ValidationResult = validation.Result

// ValidationLoadError re-exports validation.LoadError.
type ValidationLoadError = validation.LoadError

// Summary contains counts from all analysis types.
type Summary struct {
	Orphans                int
	Duplicates             int
	UniqueViolations       int
	Gaps                   int
	Cardinality            int
	States                 int
	PropertyErrors         int
	ValidationErrors       int
	ValidationWarnings     int
	ValidationScriptErrors int
	ValidationLoadErrors   int
	// ValidationUnread counts the rows a rule applies to but could not read,
	// once per rule.
	ValidationUnread int
}

// NotValidated counts what the validation rules did not judge: rules that
// failed to run and rows they could not read. Above zero, the run is not a
// pass, as with [validation.RuleFailures.HasErrors].
func (s *Summary) NotValidated() int {
	return s.ValidationScriptErrors + s.ValidationLoadErrors + s.ValidationUnread
}

// Deps is the dependency bundle [New] requires.
//
// Store, Meta, Tracer, LuaReadDeps are mandatory.
// LuaCache is optional (nil disables shared rela.cache.* between
// validation rules).
// FS and Paths are optional: when nil, [Service.FindOrphanedTempFiles]
// returns (nil, nil) — analyses that don't touch the filesystem still
// work.
type Deps struct {
	Store       store.Store
	Meta        *metamodel.Metamodel
	Tracer      tracer.Tracer
	LuaReadDeps lua.ReadDeps
	LuaCache    *lua.Cache
	FS          storage.FS
	Paths       *project.Context
	// EntityRows picks the row a `per: entity` validation rule judges:
	// store.EntityRows over the default world and the families scope.
	// Nil: rejected.
	EntityRows validation.EntityRowPicker
}

// Service is the read-only analysis facade.
type Service struct {
	deps Deps
}

// New constructs a Service. Returns an error if any required
// dependency is nil — AGENTS.md "constructors reject nil required
// fields". FS and Paths and LuaCache are optional (see Deps).
func New(d Deps) (*Service, error) {
	switch {
	case d.Store == nil:
		return nil, errors.New("analysis: Store is required")
	case d.Meta == nil:
		return nil, errors.New("analysis: Meta is required")
	case d.Tracer == nil:
		return nil, errors.New("analysis: Tracer is required")
	case d.EntityRows == nil:
		return nil, errors.New("analysis: EntityRows is required")
	}
	return &Service{deps: d}, nil
}

// --- Orphan analysis ---

// FindOrphansWithScope returns entities with no relations, filtered
// by scope.
//
// A non-nil error is an [IncompleteScanError]: either the tracer could
// not enumerate orphans, or one of the orphans it named could not be
// read. The entities that WERE read are still returned, so a caller
// rendering a summary can show them, but a caller making a pass/fail
// claim must not treat the result as complete.
//
// The warn-and-skip this replaces was documented as a known follow-up
// (BUG-4KPN2M why4); a skipped orphan silently lowered the count.
//
// Coverage is [CoverageFamily]: a family is an orphan when no edge touches
// it on any face. The result is sorted by id. A title is the tracer's: the
// title of the face its world serves, as `rela trace` shows it.
func (s *Service) FindOrphansWithScope(ctx context.Context, opts Options) ([]Orphan, error) {
	found, err := s.deps.Tracer.FindOrphans(ctx)
	if err != nil {
		return nil, &IncompleteScanError{Op: "find orphans", Err: err}
	}
	out := make([]Orphan, 0, len(found))
	for _, o := range found {
		if inScope(o.ID, opts.Scope) {
			out = append(out, Orphan{ID: o.ID, Type: o.Type, Title: o.Title, Faces: o.Faces})
		}
	}
	return out, nil
}

// --- Duplicate analysis ---

// FindDuplicates returns groups of entity rows with similar titles,
// filtered by scope.
//
// Coverage is [CoverageEveryFace]: every face row takes part, because a
// faced type has no row at the bare id and would otherwise be absent
// (BUG-95W7MV). An entity's faces are not duplicates of each other, so a
// group counts only when it spans at least two ids.
func (s *Service) FindDuplicates(ctx context.Context, opts Options) ([]DuplicateGroup, error) {
	collected, scanErr := collectEntities(ctx, s.deps.Store, allStatesQuery())
	entities := filterByScope(collected, opts.Scope)

	titleGroups := make(map[string][]*entity.Entity)
	for _, e := range entities {
		title := normalizeTitle(e.Title())
		if title != "" {
			titleGroups[title] = append(titleGroups[title], e)
		}
	}

	var duplicates []DuplicateGroup
	for _, group := range titleGroups {
		if distinctIDs(group) > 1 {
			sortRows(group)
			duplicates = append(duplicates, DuplicateGroup{
				Title:    group[0].Title(),
				Entities: group,
			})
		}
	}
	// One id can lead two groups, one per face title, so the order breaks
	// ties on face and then title to stay deterministic.
	slices.SortFunc(duplicates, func(a, b DuplicateGroup) int {
		x, y := a.Entities[0], b.Entities[0]
		return cmp.Or(cmp.Compare(x.ID, y.ID), cmp.Compare(x.Face, y.Face), cmp.Compare(a.Title, b.Title))
	})
	return duplicates, scanErr
}

// FindUniqueViolations returns groups of same-type entities that share a
// non-empty value for a property declared `unique: true`, filtered by
// scope. Each returned group has at least two entities. Results are
// sorted by (entity type, property, value) for stable output.
//
// This is the read-side companion to the write-path unique constraint
// (see internal/entitymanager checkUniqueProperties): the write path
// rejects NEW duplicates, this surfaces ones that already exist — e.g.
// after an operator adds `unique: true` to a property whose data already
// contains collisions, which the constraint does not retroactively clean.
// List properties are skipped (a natural key is a scalar), matching the
// write-path check.
//
// Coverage is [CoveragePerFace], the write path's rule: two ids may not share
// a value within one face, and two faces of one id never collide.
func (s *Service) FindUniqueViolations(ctx context.Context, opts Options) ([]UniqueViolation, error) {
	// (type, property) pairs the metamodel declares unique + non-list.
	type uniqueProp struct{ entityType, property string }
	var uniqueProps []uniqueProp
	for typeName, def := range s.deps.Meta.Entities {
		for propName, pd := range def.PropertyDefs() {
			if pd.Unique && !pd.List {
				uniqueProps = append(uniqueProps, uniqueProp{typeName, propName})
			}
		}
	}
	if len(uniqueProps) == 0 && !hasExternalRefs(s.deps.Meta) {
		return nil, nil
	}

	collected, scanErr := collectEntities(ctx, s.deps.Store, allStatesQuery())
	entities := filterByScope(collected, opts.Scope)

	// Group by (type, property, face, value); a group spanning >1 id is a
	// violation. valueGroups keyed on the uniqueProp and face, then the value.
	type groupKey struct {
		up   uniqueProp
		face entity.Face
	}
	valueGroups := make(map[groupKey]map[string][]*entity.Entity)
	for _, e := range entities {
		for _, up := range uniqueProps {
			if e.Type != up.entityType {
				continue
			}
			v := e.GetString(up.property)
			if v == "" {
				continue // empty values are exempt, per the write-path check
			}
			k := groupKey{up, e.Face}
			if valueGroups[k] == nil {
				valueGroups[k] = make(map[string][]*entity.Entity)
			}
			valueGroups[k][v] = append(valueGroups[k][v], e)
		}
	}

	var violations []UniqueViolation
	for k, byValue := range valueGroups {
		for value, group := range byValue {
			if distinctIDs(group) > 1 {
				sortRows(group)
				violations = append(violations, UniqueViolation{
					EntityType: k.up.entityType,
					Property:   k.up.property,
					Face:       k.face,
					Value:      value,
					Entities:   group,
				})
			}
		}
	}
	violations = append(violations, externalRefViolations(s.deps.Meta, entities)...)
	slices.SortFunc(violations, func(a, b UniqueViolation) int {
		return cmp.Or(
			cmp.Compare(a.EntityType, b.EntityType),
			cmp.Compare(a.Property, b.Property),
			cmp.Compare(a.System, b.System),
			cmp.Compare(a.Face, b.Face),
			cmp.Compare(a.Value, b.Value),
		)
	})
	return violations, scanErr
}

// --- Gap analysis ---

// FindGaps returns gaps in ID sequences, filtered by scope. Excludes
// entity types with manual (string) IDs.
//
// Coverage is [CoverageFamily]: every face is scanned, so a faced type is
// never absent, and each id counts once however many faces it has.
func (s *Service) FindGaps(ctx context.Context, opts Options) ([]GapResult, error) {
	meta := s.deps.Meta
	stringIDPrefixes := make(map[string]bool)
	for _, entityDef := range meta.Entities {
		if entityDef.IsManualID() {
			for _, idPrefix := range entityDef.GetIDPrefixes() {
				prefix := strings.TrimSuffix(strings.ToUpper(idPrefix), "-")
				stringIDPrefixes[prefix] = true
			}
		}
	}

	collected, scanErr := collectEntities(ctx, s.deps.Store, allStatesQuery())
	prefixGroups := make(map[string][]int)
	seen := make(map[string]bool, len(collected))
	for _, e := range collected {
		if seen[e.ID] || !inScope(e.ID, opts.Scope) {
			continue
		}
		seen[e.ID] = true
		parsed, err := entity.ParseEntityID(e.ID)
		if err != nil || parsed.Prefix == "" {
			continue
		}
		prefix := strings.ToUpper(parsed.Prefix)
		if stringIDPrefixes[strings.TrimSuffix(prefix, "-")] {
			continue
		}
		prefixGroups[prefix] = append(prefixGroups[prefix], parsed.Number)
	}

	var allGaps []GapResult
	for prefix, numbers := range prefixGroups {
		slices.Sort(numbers)
		var gaps []int
		for i := 1; i < len(numbers); i++ {
			expected := numbers[i-1] + 1
			if numbers[i] != expected {
				for j := expected; j < numbers[i]; j++ {
					gaps = append(gaps, j)
				}
			}
		}
		if len(gaps) > 0 {
			gapStrs := make([]string, len(gaps))
			for i, n := range gaps {
				gapStrs[i] = fmt.Sprintf("%s%03d", prefix, n)
			}
			allGaps = append(allGaps, GapResult{
				Prefix:  prefix,
				Missing: gapStrs,
			})
		}
	}
	return allGaps, scanErr
}

// --- Cardinality analysis ---

// CheckCardinality checks all cardinality constraints, filtered by
// scope.
//
// The check itself lives in [schema.CheckCardinality]: `internal/mcp`
// serves the same analysis over a gated reader and may not import this
// package, so the one implementation sits in a package both consumers
// already depend on (TKT-CICJSN). This method stays the CLI's entry
// point — `rela analyze cardinality`, `rela validate --check
// cardinality` and `analyze all` all reach it — and re-exports the
// result type, so those surfaces need no schema import.
//
// A store error fails the run loudly: the first failing count aborts
// with a wrapped error and NO violations. Reporting around a failed
// count would fabricate violations — a backend outage reads as count 0,
// which for a min bound looks exactly like missing relations
// (TKT-RNBLAC). This deliberately diverges from the under-count logging
// of the other analyses (see [Service.FindOrphansWithScope]): those can
// only miss findings, a failed count invents them.
//
// # Scope of its incomplete-scan reporting
//
// This check scans only the entity TYPES that declare a bound, so it
// detects an unreadable file only for those types. An unreadable file
// of a type with no cardinality constraints is invisible here, and
// correctly so: every constraint this check has WAS evaluated over
// every subject it governs.
//
// That means `--check cardinality` alone is not a whole-corpus
// readability gate. `--check properties` and `--check validations` both
// scan all types and do report such a file, which is why the CI
// invocation runs all three.
func (s *Service) CheckCardinality(ctx context.Context, opts Options) ([]CardinalityViolation, error) {
	// Operator trust: the CLI counts every edge, through the same code path
	// a gated surface uses (TKT-5LW875).
	return schema.CheckCardinality(ctx, schema.Ungated(s.deps.Store), s.deps.Meta, opts.Scope)
}

// --- Custom validations ---

// newValidationService wires a validation service against the
// service's Lua deps + cache. Construction is cheap (rules come from
// Meta on every Check call); the per-call instance avoids cache
// aliasing if a future caller passes a different LuaCache.
func (s *Service) newValidationService() *validation.Service {
	svc := validation.New(s.deps.Meta, s.deps.LuaReadDeps).WithEntityRows(s.deps.EntityRows)
	// Relation gates read through the SAME reader the rest of the rule
	// evaluation uses, so a constraint counts exactly what this caller can
	// see. internal/validator wires the identical thing; the two entry
	// points into a Service must not differ here, or a gate would mean
	// something different depending on which one ran it.
	if g, err := validationgraph.New(s.deps.LuaReadDeps.VisibleReader); err != nil {
		slog.Warn("analysis: relation-cardinality gates unavailable; they will report as unevaluable",
			"error", err)
	} else {
		svc = svc.WithGraph(g)
	}
	// Analysis runs at operator trust over the raw store (its entity reads
	// are raw too), so rule traversals are answered ungated.
	if b, err := relresolve.NewStoreBinder(s.deps.Meta, relresolve.Ungated, s.deps.Store); err == nil {
		svc = svc.WithTraversals(b)
	} else {
		// Rules using related() then report a load error when they run.
		slog.Warn("analysis: related() in validation rules unavailable", "error", err)
	}
	if s.deps.LuaCache != nil {
		return svc.WithCache(s.deps.LuaCache)
	}
	return svc
}

// RunValidations executes all custom validation rules from the
// metamodel, filtered by scope.
//
// A non-nil error is an [IncompleteScanError]: the rules ran over the
// entities that could be read, so the result is usable but does not
// cover the whole project. A rule cannot have passed on an entity it
// never saw (BUG-4KPN2M).
func (s *Service) RunValidations(ctx context.Context, opts Options) (ValidationResult, error) {
	entities, scanErr := collectEntities(ctx, s.deps.Store, allStatesQuery())
	return s.newValidationService().Check(ctx, entities, opts.Scope), scanErr
}

// RunValidationsFiltered executes custom validation rules matching
// the given filters. Multiple filters union (OR). An empty
// ValidationFilter matches all rules.
// A non-nil error is an [IncompleteScanError] — see [Service.RunValidations].
func (s *Service) RunValidationsFiltered(
	ctx context.Context,
	opts Options,
	filters []ValidationFilter,
) (ValidationResult, error) {
	svc := s.newValidationService()

	ruleNames := make(map[string]bool)
	for _, filter := range filters {
		for _, rule := range svc.Rules() {
			if matchesFilter(rule, filter) {
				ruleNames[rule.Name] = true
			}
		}
	}

	entities, scanErr := collectEntities(ctx, s.deps.Store, allStatesQuery())
	return svc.CheckRules(ctx, entities, opts.Scope, ruleNames), scanErr
}

// matchesFilter returns true if the rule matches the filter criteria.
func matchesFilter(rule metamodel.ValidationRule, filter ValidationFilter) bool {
	if filter.RuleName != "" {
		return rule.Name == filter.RuleName
	}
	if filter.EntityType != "" {
		return rule.TargetTypes() != nil && rule.AppliesToType(filter.EntityType)
	}
	return true
}

// CountValidationsBySeverity returns counts of errors and warnings
// from violations.
func CountValidationsBySeverity(violations []ValidationViolation) (errors, warnings int) {
	return validation.CountBySeverity(violations)
}

// --- Summary ---

// AnalyzeAll runs all analyses and returns a summary of counts. A
// cardinality store error fails the whole run — see the
// [Service.CheckCardinality] error policy.
//
// When the returned error satisfies [IsIncompleteScan] the summary is
// non-nil and usable, but its counts are lower bounds: some input could
// not be read. Any other error means no summary at all.
func (s *Service) AnalyzeAll(ctx context.Context, opts Options) (*Summary, error) {
	cardinality, err := s.CheckCardinality(ctx, opts)
	if err != nil {
		return nil, err
	}

	// Each analysis rescans, so each can independently report an
	// incomplete read; join them so the caller learns about every file it
	// could not read rather than only the first.
	var scanErrs []error
	states, err := s.CheckStates(ctx, opts)
	scanErrs = append(scanErrs, err)
	orphans, err := s.FindOrphansWithScope(ctx, opts)
	scanErrs = append(scanErrs, err)
	duplicates, err := s.FindDuplicates(ctx, opts)
	scanErrs = append(scanErrs, err)
	uniqueViolations, err := s.FindUniqueViolations(ctx, opts)
	scanErrs = append(scanErrs, err)
	gaps, err := s.FindGaps(ctx, opts)
	scanErrs = append(scanErrs, err)

	summary := &Summary{
		Orphans:          len(orphans),
		Duplicates:       len(duplicates),
		UniqueViolations: len(uniqueViolations),
		Gaps:             len(gaps),
		Cardinality:      len(cardinality),
		States:           len(states),
	}

	propErrors, err := schema.ValidateEntityProperties(ctx, s.deps.Store, s.deps.Meta)
	if err != nil {
		scanErrs = append(scanErrs, &IncompleteScanError{Op: "validate entity properties", Err: err})
	}
	for _, pe := range propErrors {
		if !inScope(pe.EntityID, opts.Scope) {
			continue
		}
		summary.PropertyErrors += len(pe.Errors)
	}
	for _, re := range schema.ValidateRelationProperties(ctx, s.deps.Store, s.deps.Meta) {
		summary.PropertyErrors += len(re.Errors)
	}

	result, err := s.RunValidations(ctx, opts)
	scanErrs = append(scanErrs, err)
	summary.ValidationErrors, summary.ValidationWarnings = validation.CountBySeverity(result.Violations)
	summary.ValidationScriptErrors = len(result.ScriptErrors)
	summary.ValidationLoadErrors = len(result.LoadErrors)
	summary.ValidationUnread = len(result.Unread)

	return summary, errors.Join(scanErrs...)
}

// --- Orphan temp files ---

// FindOrphanedTempFiles returns paths of stale temp files left by
// interrupted writes of the file tier's data: atomic-write temp files
// ([storage.IsTempName]) under entities/ and relations/, and unfinished
// uploads ([storage.IsAttachTempName]) under attachments/. Only stale
// files count ([storage.IsStaleTemp]); a fresh one may be another
// process's write in flight. Temp files elsewhere, such as under .rela/,
// are not scanned. Returns (nil, nil) when the service was constructed
// without FS + Paths.
func (s *Service) FindOrphanedTempFiles() ([]string, error) {
	if s.deps.FS == nil || s.deps.Paths == nil {
		return nil, nil
	}
	now := time.Now()
	orphaned := make([]string, 0)
	orphaned = append(orphaned, findTempFilesInDir(s.deps.FS, s.deps.Paths.EntitiesDir, storage.IsTempName, now)...)
	orphaned = append(orphaned, findTempFilesInDir(s.deps.FS, s.deps.Paths.RelationsDir, storage.IsTempName, now)...)
	if root := s.deps.Paths.Root; root != "" {
		attachDir := root + "/" + project.AttachmentsDir
		orphaned = append(orphaned, findTempFilesInDir(s.deps.FS, attachDir, storage.IsAttachTempName, now)...)
	}
	return orphaned, nil
}

// CleanupOrphanedTempFiles removes every orphaned temp file.
// Returns the number of files cleaned up. Returns (0, nil) when the
// service was constructed without FS + Paths, the same gate as
// [Service.FindOrphanedTempFiles].
func (s *Service) CleanupOrphanedTempFiles() (int, error) {
	orphaned, err := s.FindOrphanedTempFiles()
	if err != nil {
		return 0, err
	}
	for _, path := range orphaned {
		if removeErr := s.deps.FS.Remove(path); removeErr != nil {
			return 0, fmt.Errorf("remove %s: %w", path, removeErr)
		}
	}
	return len(orphaned), nil
}

// findTempFilesInDir walks a directory (recursively) for stale files
// whose name isTemp matches.
func findTempFilesInDir(fs storage.FS, dir string, isTemp func(string) bool, now time.Time) []string {
	var result []string
	entries, err := fs.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		name := entry.Name()
		path := dir + "/" + name
		if entry.IsDir() {
			result = append(result, findTempFilesInDir(fs, path, isTemp, now)...)
			continue
		}
		if !isTemp(name) {
			continue
		}
		if info, infoErr := entry.Info(); infoErr == nil && storage.IsStaleTemp(info.ModTime(), now) {
			result = append(result, path)
		}
	}
	return result
}

// --- helpers ---

// collectEntities iterates the store yielding entities. On iteration
// error it returns the entities read so far AND an
// [IncompleteScanError], so a caller can both render what it has and
// report that the scan was partial.
//
// Returning the partial slice alongside the error is deliberate:
// `rela analyze` still wants to show its summary, while `rela validate`
// must refuse to call the run a pass. Before BUG-4KPN2M this function
// logged a warning and returned only the slice, which made an
// under-count indistinguishable from a clean read.
func collectEntities(ctx context.Context, s store.Store, q store.EntityQuery) ([]*entity.Entity, error) {
	out := make([]*entity.Entity, 0)
	for e, err := range s.ListEntities(ctx, q) {
		if err != nil {
			return out, &IncompleteScanError{Op: "list entities", EntityType: q.Type, Err: err}
		}
		out = append(out, e)
	}
	return out, nil
}

// filterByScope returns only entities present in scope. nil scope is
// a pass-through.
func filterByScope(entities []*entity.Entity, scope map[string]bool) []*entity.Entity {
	if scope == nil {
		return entities
	}
	result := make([]*entity.Entity, 0, len(entities))
	for _, e := range entities {
		if scope[e.ID] {
			result = append(result, e)
		}
	}
	return result
}

// inScope returns true if entityID is in scope (or scope is nil).
func inScope(entityID string, scope map[string]bool) bool {
	if scope == nil {
		return true
	}
	_, exists := scope[entityID]
	return exists
}

// distinctIDs counts the ids among rows.
func distinctIDs(rows []*entity.Entity) int {
	ids := make(map[string]struct{}, len(rows))
	for _, e := range rows {
		ids[e.ID] = struct{}{}
	}
	return len(ids)
}

// sortRows orders rows by id, then face.
func sortRows(rows []*entity.Entity) {
	slices.SortFunc(rows, func(a, b *entity.Entity) int {
		return cmp.Or(
			cmp.Compare(a.ID, b.ID),
			cmp.Compare(a.Face, b.Face),
		)
	})
}

// normalizeTitle normalizes a title for duplicate detection.
func normalizeTitle(s string) string {
	s = strings.ToLower(s)
	s = strings.TrimSpace(s)
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}

// allStatesQuery is the query for an analysis that asks about CONTENT.
//
// Each content state (face) of an entity is a separate stored row holding its
// own property values, so a check about whether content conforms must see all
// of them, so it selects AllFaces. Reading one world instead makes such a
// check report a clean run over data it never loaded, which is
// worse than no check because it is a claim (TKT-4Y6CMV).
//
// An analysis about an entity's IDENTITY (duplicates, unique keys, gaps)
// uses it too, because a faced type has no default-state row and would
// otherwise be absent (BUG-95W7MV). Those checks fold the rows of one id
// themselves so a family is never reported against itself.
func allStatesQuery() store.EntityQuery {
	return store.EntityQuery{Faces: store.AllFaces()}
}
