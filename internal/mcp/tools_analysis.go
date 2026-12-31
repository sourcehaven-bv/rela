// coverage-ignore: MCP tool handlers - tested via integration tests
package mcp

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/schema"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/tracer"
	"github.com/Sourcehaven-BV/rela/internal/validator"
)

// Values of the analyze tool's check argument.
const (
	checkCardinality = "cardinality"
	checkProperties  = "properties"
	checkValidations = "validations"
	checkUnique      = "unique"
	checkOrphans     = "orphans"
	checkSchema      = "schema"
)

// analyzeChecks lists the checks in the order the tool schema presents them.
var analyzeChecks = []string{
	checkCardinality, checkProperties, checkValidations, checkUnique, checkOrphans, checkSchema,
}

// handleAnalyze serves the analyze tool by dispatching on its check argument.
// The per-check handlers read their own optional arguments (type, threshold)
// from the same request.
func (s *Server) handleAnalyze(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	check, err := newToolRequest(request).RequireString("check")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	handlers := map[string]func(context.Context, *mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error){
		checkCardinality: s.handleAnalyzeCardinality,
		checkProperties:  s.handleAnalyzeProperties,
		checkValidations: s.handleAnalyzeValidations,
		checkUnique:      s.handleAnalyzeUnique,
		checkOrphans:     s.handleAnalyzeOrphans,
		checkSchema:      s.handleAnalyzeSchema,
	}
	h, ok := handlers[check]
	if !ok {
		return errorResult(fmt.Sprintf("unknown check %q (use one of: %s)",
			check, strings.Join(analyzeChecks, ", "))), nil
	}
	return h(ctx, request)
}

// findingsResult renders the findings of one analyze check. Every check that
// finds something answers in this one shape, so a caller parses a single
// format: {"check":…,"count":…,"results":…}. A clean check answers with a
// one-line sentence instead.
func findingsResult(check string, count int, results any) *mcpgo.CallToolResult {
	text, err := marshalJSON(struct {
		Check   string `json:"check"`
		Count   int    `json:"count"`
		Results any    `json:"results"`
	}{check, count, results})
	if err != nil { // coverage-ignore: defensive: every caller passes string/int DTOs; json.Marshal cannot fail.
		return unexpectedErrorResult(err)
	}
	return textResult(text)
}

func (s *Server) handleAnalyzeOrphans(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	entityType := args.GetString("type", "")

	d := snap.deps
	resolved := ""
	if entityType != "" {
		r, _, err := snap.handlers.types.resolveEntityType(entityType)
		if err != nil {
			return toolErrorResult(ctx, err), nil
		}
		resolved = r
	}

	orphans, err := orphanSummaries(ctx, d.Reads.Tracer, d.Reads.Store, d.Meta, resolved)
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	if len(orphans) == 0 {
		return textResult("No orphan entities found"), nil
	}
	return coveredFindingsResult(checkOrphans, coverageFamily, len(orphans), orphans), nil
}

// orphanSummaries lists the orphan families of type typ (every type when
// empty). tr must be the gated tracer: it folds only the edges and faces the
// principal may read, so Faces lists readable faces only (RR-VN71BT). Titles
// come from one batch header read through rd.
func orphanSummaries(
	ctx context.Context, tr orphanFinder, rd GraphReader, meta *metamodel.Metamodel, typ string,
) ([]orphanSummary, error) {
	found, err := tr.FindOrphans(ctx)
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(o tracer.Orphan) bool { return typ != "" && o.Type != typ })
	refs := make([]entity.Ref, 0, len(found))
	for _, o := range found {
		refs = append(refs, entity.Ref{ID: o.ID})
	}
	served := rd.ResolveHeaders(ctx, refs)

	out := make([]orphanSummary, 0, len(found))
	for _, o := range found {
		sum := orphanSummary{ID: o.ID, Type: o.Type, URL: familyURL(ctx, o.Type, o.ID), Faces: o.Faces}
		// A faced family has no title until its world serves a face
		// (TKT-7IZHP0); it is reported by id and faces.
		if h, ok := served[entity.Ref{ID: o.ID}]; ok && h.Served() {
			e := &entity.Entity{ID: o.ID, Type: h.Header.Type, Face: h.Header.Face, Properties: h.Header.Properties}
			sum.Title = displayTitle(meta, e)
			sum.Status = e.Status()
			sum.URL = entityURL(ctx, e.Type, e.Ref())
		}
		out = append(out, sum)
	}
	return out, nil
}

// orphanFinder is the tracer capability [orphanSummaries] needs.
type orphanFinder interface {
	FindOrphans(ctx context.Context) ([]tracer.Orphan, error)
}

// orphanSummary is one orphan family: its id, type, readable faces, and the
// title of the face the world serves, when it serves one.
type orphanSummary struct {
	ID     string        `json:"id"`
	Type   string        `json:"type"`
	Title  string        `json:"title,omitempty"`
	Status string        `json:"status,omitempty"`
	URL    string        `json:"url,omitempty"`
	Faces  []entity.Face `json:"faces,omitempty"`
}

// Coverage of the checks whose findings on a faced type need it stated
// (BUG-95W7MV). The wording matches `rela analyze`.
const (
	coverageFamily      = "families (one finding per id, over every face)"
	coveragePerFace     = "per face (ids sharing a value within one face)"
	coverageEachRow     = "every face (each row checked on its own)"
	coverageCardinality = "per face for outgoing content-scoped bounds, otherwise families"
)

// coveredFindingsResult is [findingsResult] with the check's coverage.
func coveredFindingsResult(check, coverage string, count int, results any) *mcpgo.CallToolResult {
	text, err := marshalJSON(struct {
		Check    string `json:"check"`
		Coverage string `json:"coverage"`
		Count    int    `json:"count"`
		Results  any    `json:"results"`
	}{check, coverage, count, results})
	if err != nil { // coverage-ignore: defensive: every caller passes string/int DTOs; json.Marshal cannot fail.
		return unexpectedErrorResult(err)
	}
	return textResult(text)
}

type cardinalityViolation struct {
	EntityID string      `json:"entity_id"`
	Face     entity.Face `json:"face,omitempty"`
	Relation string      `json:"relation"`
	Inverse  string      `json:"inverse,omitempty"`
	Message  string      `json:"message"`
}

// handleAnalyzeCardinality reports every relation whose declared min/max
// bounds the graph does not satisfy.
//
// The check itself is [schema.CheckCardinality] — the SAME implementation
// `rela analyze cardinality` and `rela validate --check cardinality` run, so
// the MCP surface cannot report a different set of violations than the CLI
// (TKT-CICJSN). It is reached as a free function over ReadDeps.Store rather than
// through an analysis.Service because MCP reads through a gated GraphReader,
// not a store.Store, and must not depend on `internal/analysis`.
//
// Counts cover only the edges ReadDeps.Store yields, and the gated reader yields
// an edge only when the caller may read both endpoints, so a count cannot
// reveal a hidden neighbor (TKT-5LW875).
//
// A store error fails the TOOL CALL rather than being reported as an empty
// or partial result: a failed read counts as 0, which for a min bound is
// indistinguishable from genuinely missing relations, so reporting around
// one would invent violations out of a backend outage.
//
// An incoming bound on a relation with an inverse id carries that id in
// `inverse`; `relation` is always the relation that declares the bound, and
// the message names both (BUG-XWNYBPO). The subject scan asks for AllFaces,
// so a faced entity is checked per face (TKT-4Y6CMV) and a content-scoped
// edge on the draft no longer satisfies the published face's bound.
//
// The scan widening is visible on its own, separate from faces: the deleted
// copy scanned the default state only. On a project with stranded or
// undeclared face rows — the condition `rela analyze states` exists to find
// (TKT-DOFYR1, BUG-UA3BK3) — a violation can now name a storage row that no
// ordinary read path surfaces, so an agent may see an id it cannot
// show_entity. That is the detector working, not a leak: the rows are the
// operator's own data and the remedy is a data migration.
//
// An ACL-gated reader that composes a `store.GraphQuery`
// (visibility.listPushdown's Query branch) carries the AllFaces selection
// into it, so a gated caller is checked per face too, over the faces its
// grant admits (RR-16R183, closed by TKT-KQXVF7).
func (s *Server) handleAnalyzeCardinality(
	ctx context.Context, _ *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	// One snapshot for the whole operation (AGENTS.md "capture state once"):
	// ReloadDeps republishes the bundle atomically on a schema.yaml edit, so
	// two separate deps() loads could pair a new store with an old metamodel.
	d := snap.deps
	found, err := schema.CheckCardinality(ctx, d.Reads.Store, d.Meta, nil)
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}

	violations := make([]cardinalityViolation, 0, len(found))
	for _, v := range found {
		violations = append(violations, cardinalityViolation{
			EntityID: v.EntityID,
			Face:     v.Face,
			Relation: v.RelationType,
			Inverse:  v.Inverse,
			Message:  v.Message(),
		})
	}

	if len(violations) == 0 {
		return textResult("All cardinality constraints satisfied"), nil
	}

	return coveredFindingsResult(checkCardinality, coverageCardinality, len(violations), violations), nil
}

type uniqueViolation struct {
	EntityType string      `json:"entity_type"`
	Property   string      `json:"property"`
	Face       entity.Face `json:"face,omitempty"`
	Value      string      `json:"value"`
	EntityIDs  []string    `json:"entity_ids"`
}

// handleAnalyzeUnique reports same-type entities that share a value for a
// property declared `unique: true` — collisions the write path rejects on
// new writes but which may already exist in older data. Mirrors the
// read-side analysis.Service.FindUniqueViolations; kept here against
// Store+Meta because the MCP server has no analysis.Service dependency.
//
// The rule is per face, as on the write path: two ids may not share a value
// within one face, and faces of one id never collide. Every face is scanned,
// so a faced type is never absent (BUG-95W7MV).
func (s *Server) handleAnalyzeUnique(
	ctx context.Context, _ *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	violations := make([]uniqueViolation, 0)

	type faceValue struct {
		face  entity.Face
		value string
	}
	for _, typeName := range slices.Sorted(maps.Keys(snap.deps.Meta.Entities)) {
		def := snap.deps.Meta.Entities[typeName]
		props := def.PropertyDefs()
		for _, propName := range slices.Sorted(maps.Keys(props)) {
			if pd := props[propName]; !pd.Unique || pd.List {
				continue
			}
			byValue := map[faceValue][]string{}
			q := store.EntityQuery{Type: typeName, Faces: store.AllFaces()}
			for e, err := range snap.deps.Reads.Store.ListEntities(ctx, q) {
				if err != nil {
					return toolErrorResult(ctx, err), nil
				}
				if v := e.GetString(propName); v != "" {
					k := faceValue{e.Face, v}
					byValue[k] = append(byValue[k], e.ID)
				}
			}
			for k, ids := range byValue {
				if len(ids) > 1 {
					slices.Sort(ids)
					violations = append(violations, uniqueViolation{
						EntityType: typeName, Property: propName, Face: k.face, Value: k.value, EntityIDs: ids,
					})
				}
			}
		}
	}

	if len(violations) == 0 {
		return textResult("No unique constraint violations found"), nil
	}
	// byValue is a map, so order the groups for a stable report.
	slices.SortStableFunc(violations, func(a, b uniqueViolation) int {
		return cmp.Or(cmp.Compare(a.EntityType, b.EntityType), cmp.Compare(a.Property, b.Property),
			cmp.Compare(a.Face, b.Face), cmp.Compare(a.Value, b.Value))
	})
	return coveredFindingsResult(checkUnique, coveragePerFace, len(violations), violations), nil
}

func (s *Server) handleAnalyzeProperties(
	ctx context.Context, _ *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	type entityErrors struct {
		EntityID   string      `json:"entity_id"`
		EntityType string      `json:"entity_type"`
		Face       entity.Face `json:"face,omitempty"`
		Errors     []string    `json:"errors"`
	}

	type relationErrors struct {
		RelationKey  string   `json:"relation_key"`
		RelationType string   `json:"relation_type"`
		Errors       []string `json:"errors"`
	}

	meta := snap.deps.Meta
	st := snap.deps.Reads.Store
	var allEntityErrors []entityErrors

	// Validate entity properties, every face: each holds its own values, and
	// a faced type has no default row (BUG-95W7MV).
	metaValidator := metamodel.NewValidator(meta)
	for e, err := range st.ListEntities(ctx, store.EntityQuery{Faces: store.AllFaces()}) {
		if err != nil {
			break
		}
		// Under a policy the store is gated: findings on hidden fields are
		// dropped.
		errs := metaValidator.ValidateReadable(e.ID, e.Type, e.Properties, e.Redacted)
		if len(errs) > 0 {
			errStrings := make([]string, len(errs))
			for i, ve := range errs {
				errStrings[i] = ve.Error()
			}
			allEntityErrors = append(allEntityErrors, entityErrors{
				EntityID:   e.ID,
				EntityType: e.Type,
				Face:       e.Face,
				Errors:     errStrings,
			})
		}
	}

	// Validate relation properties
	relErrors := schema.ValidateRelationProperties(ctx, snap.deps.Reads.Store, snap.deps.Meta)
	allRelationErrors := make([]relationErrors, 0, len(relErrors))
	for _, rpe := range relErrors {
		errStrings := make([]string, len(rpe.Errors))
		for i, e := range rpe.Errors {
			errStrings[i] = e.Error()
		}
		allRelationErrors = append(allRelationErrors, relationErrors{
			RelationKey:  rpe.RelationKey,
			RelationType: rpe.RelationType,
			Errors:       errStrings,
		})
	}

	totalEntityErrors := len(allEntityErrors)
	totalRelationErrors := len(allRelationErrors)

	if totalEntityErrors == 0 && totalRelationErrors == 0 {
		return textResult("All entity and relation properties are valid"), nil
	}

	result := make(map[string]any)
	errorCount := 0

	if totalEntityErrors > 0 {
		result["entities"] = allEntityErrors
		for _, ee := range allEntityErrors {
			errorCount += len(ee.Errors)
		}
	}

	if totalRelationErrors > 0 {
		result["relations"] = allRelationErrors
		for _, re := range allRelationErrors {
			errorCount += len(re.Errors)
		}
	}

	return coveredFindingsResult(checkProperties, coverageEachRow, errorCount, result), nil
}

func (s *Server) handleAnalyzeValidations(
	ctx context.Context, _ *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	rules := snap.deps.Meta.Validations
	if len(rules) == 0 {
		return textResult("No custom validation rules defined in metamodel"), nil
	}

	// A violation is an object rather than a bare id so a Lua rule's
	// per-entity message — which of the rule's several possible defects
	// this entity has — reaches the caller. Rule carries the rule's own
	// description, which is the same for every violation of it; the two
	// are different levels and neither substitutes for the other.
	type ruleViolation struct {
		EntityID string `json:"entity_id"`
		Face     string `json:"face,omitempty"`
		// Message is the per-entity explanation returned by a Lua rule.
		// Omitted for non-Lua rules and for a Lua rule that returned no
		// message: the rule description is then the whole finding.
		Message string `json:"message,omitempty"`
	}
	type ruleResult struct {
		Rule       string          `json:"rule"`
		Severity   string          `json:"severity"`
		Violations []ruleViolation `json:"violations"`
	}

	checker := snap.deps.Reads.Validator
	var results []ruleResult
	var ruleErrors []validator.RuleError
	for _, rule := range rules {
		full, err := checker.CheckRuleFull(ctx, rule)
		if err != nil {
			s.logger.WarnContext(ctx, "mcp: validation rule not checked", "rule", rule.Name, "error", err)
			ruleErrors = append(ruleErrors, validator.RuleError{
				Rule: rule.Name, Kind: validator.ErrorKindNotChecked, Message: "the rule's entities could not be read"})
			continue
		}
		ruleErrors = append(ruleErrors, full.Errors(rule.Name)...)
		if len(full.Violations) == 0 {
			continue
		}
		violations := make([]ruleViolation, 0, len(full.Violations))
		for _, v := range full.Violations {
			violations = append(violations, ruleViolation{
				EntityID: v.EntityID,
				Face:     v.Face,
				Message:  v.Message,
			})
		}
		results = append(results, ruleResult{
			Rule:       rule.Description,
			Severity:   rule.GetSeverity(),
			Violations: violations,
		})
	}

	if len(results) == 0 && len(ruleErrors) == 0 {
		return textResult(
			fmt.Sprintf("All %d validation rules passed", len(rules))), nil
	}

	count := 0
	for _, r := range results {
		count += len(r.Violations)
	}
	return validationsResult(count, results, ruleErrors), nil
}

// validationsResult is [findingsResult] plus the rules that did not run.
func validationsResult(count int, results any, ruleErrors []validator.RuleError) *mcpgo.CallToolResult {
	if len(ruleErrors) == 0 {
		return findingsResult(checkValidations, count, results)
	}
	text, err := marshalJSON(struct {
		Check   string                `json:"check"`
		Count   int                   `json:"count"`
		Results any                   `json:"results"`
		Errors  []validator.RuleError `json:"errors"`
	}{checkValidations, count, results, ruleErrors})
	if err != nil { // coverage-ignore: defensive: string/int DTOs; json.Marshal cannot fail.
		return unexpectedErrorResult(err)
	}
	return textResult(text)
}

func (s *Server) handleAnalyzeSchema(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	threshold := args.GetInt("threshold", 0)

	dataEntry := s.loadDataEntryConfig(ctx)

	counter, err := schema.NewStoreCounter(ctx, snap.deps.Reads.Store, snap.deps.Reads.Families)
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	rules := loadTriggerRules(ctx, snap.deps.Config, snap.deps.Meta)
	analysis := schema.Analyze(snap.deps.Meta, counter, dataEntry, rules, threshold)
	if err := counter.Err(); err != nil {
		return toolErrorResult(ctx, err), nil
	}

	if !analysis.HasIssues() {
		return textResult("All schema types are in use"), nil
	}

	return findingsResult(checkSchema, analysis.TotalUnused()+analysis.TotalLowUsage(), analysis), nil
}

// configLoader reads one project config file.
type configLoader interface {
	Load(ctx context.Context, name string) ([]byte, error)
}

// loadTriggerRules returns the flows.yaml triggers, or nil when the file is
// absent or invalid; the reference report is best effort.
func loadTriggerRules(ctx context.Context, cfg configLoader, meta *metamodel.Metamodel) []triggers.Rule {
	data, err := cfg.Load(ctx, flowcfg.FileName)
	if err != nil {
		return nil
	}
	rules, err := triggers.Parse(data, meta)
	if err != nil {
		return nil
	}
	return rules
}

// loadDataEntryConfig loads app.yaml if it exists.
func (s *Server) loadDataEntryConfig(ctx context.Context) *dataentryconfig.Config {
	data, err := snapshotFor(ctx, s).deps.Config.Load(ctx, dataentryconfig.ConfigFile)
	if err != nil {
		return nil
	}
	var cfg dataentryconfig.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil
	}
	return &cfg
}
