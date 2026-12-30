package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

type ConfigReferencesCmd struct {
	Target string `arg:"" help:"Declared property, e.g. task.status."`
}

const referenceScope = "Selected app fields and conditions, ACL grants, trigger inputs and set outputs. " +
	"Scripts, tests, other outputs and indirect uses require separate review."

type referenceReport struct {
	Unknown   []string         `json:"unknown,omitempty"`
	Locations referenceSources `json:"locations"`
	Target    string           `json:"target"`
	Scope     string           `json:"scope,omitempty"`
	Paths     []string         `json:"paths"`
}

func (c *ConfigReferencesCmd) Run(ctx context.Context, svc *readServices) error {
	typ, prop, err := referenceTarget(svc.Meta, c.Target)
	if err != nil {
		return err
	}
	report, err := collectReferences(ctx, svc, typ, prop)
	if err != nil {
		return err
	}
	report.Target = c.Target
	if out.Format == output.FormatJSON {
		return writeReferenceJSON(report)
	}
	writeReferenceScope(report.Unknown)
	writeFieldImpact(report)
	return nil
}

func writeReferenceScope(unknown []string) {
	out.WriteMessage("%s", referenceScope)
	for _, path := range unknown {
		out.WriteMessage("  unresolved: %s", printable(path))
	}
}

func writeFieldImpact(report referenceReport) {
	out.WriteMessage("%s has %d direct references.", printable(report.Target), len(report.Paths))
	for _, path := range report.Paths {
		if loc, ok := report.Locations[path]; ok {
			out.WriteMessage("  %s (line %d, column %d)", printable(path), loc.Line, loc.Column)
		} else {
			out.WriteMessage("  %s", printable(path))
		}
	}
}

func referenceTarget(mm *metamodel.Metamodel, target string) (entityType, property string, err error) {
	i := strings.LastIndexByte(target, '.')
	if i < 1 || i == len(target)-1 {
		return "", "", fmt.Errorf("expected TYPE.PROPERTY, got %q", target)
	}
	typ, prop := target[:i], target[i+1:]
	def, ok := mm.GetEntityDef(typ)
	if !ok {
		return "", "", fmt.Errorf("unknown entity type %q", typ)
	}
	if _, ok := def.Properties[prop]; !ok {
		return "", "", fmt.Errorf("unknown property %q on %q", prop, typ)
	}
	return mm.ResolveAlias(typ), prop, nil
}

func referenceConfig(data []byte) (*dataentryconfig.Config, error) {
	migrated, _, err := projectsetup.MigrateDataEntry(data)
	if err != nil {
		return nil, err
	}
	var cfg dataentryconfig.Config
	if err := yaml.Unmarshal(migrated, &cfg); err != nil {
		return nil, fmt.Errorf("read app.yaml: %w", err)
	}
	return &cfg, nil
}

type fieldUses struct {
	paths     map[string][]string
	unknown   []string
	values    map[string]string
	positions referenceSources
	typ       string
	ev        *predicatefns.Evaluator
}

func (u *fieldUses) record(property, path string) {
	if property != "" {
		u.add(property, "app.yaml:"+path, property)
		if strings.HasSuffix(path, ".group_by") {
			u.values["app.yaml:"+path+".property"] = property
		}
	}
}

func (u *fieldUses) add(property, path, raw string) {
	u.paths[property] = append(u.paths[property], path)
	if prev, ok := u.values[path]; ok && prev != raw {
		u.values[path] = ""
	} else {
		u.values[path] = raw
	}
}

type compileCondition func(string, string) (*predicate.Program, error)

func (u *fieldUses) condition(path, source string, compile compileCondition) {
	if source == "" {
		return
	}
	prog, err := compile(u.typ, source)
	if err != nil {
		u.unknown = append(u.unknown, path)
		return
	}
	u.reads(path, source, prog.Attributes("entity"), prog.UsesWhole("entity"))
}

func (u *fieldUses) reads(path, source string, fields []string, whole bool) {
	for _, field := range fields {
		u.add(field, path, source)
	}
	if whole {
		u.unknown = append(u.unknown, path)
	}
}

func (u *fieldUses) filters(
	base string, filters []dataentryconfig.FilterConfig, controls []dataentryconfig.FilterControl,
) {
	for i, f := range filters {
		u.record(f.Property, fmt.Sprintf("%s.filters.%d.property", base, i))
	}
	for i, f := range controls {
		u.record(f.Property, fmt.Sprintf("%s.filter_controls.%d.property", base, i))
	}
}

func (u *fieldUses) formFields(base string, fields []dataentryconfig.FormField) {
	for i, f := range fields {
		u.record(f.Property, fmt.Sprintf("%s.fields.%d.property", base, i))
	}
}

func (u *fieldUses) appReferences(cfg *dataentryconfig.Config, mm *metamodel.Metamodel) {
	typ := u.typ
	matches := func(row string) bool { return mm.ResolveAlias(row) == typ }
	for name, list := range cfg.Lists {
		rows := list.RowTypes()
		if list.EntityTypes != nil {
			rows = metamodel.ExpandTypeNames(mm, list.EntityTypes)
		}
		if !slices.ContainsFunc(rows, matches) {
			continue
		}
		base := "lists." + name
		u.condition("app.yaml:"+base+".condition", list.Condition, u.ev.CompileWithRollups)
		for i, col := range list.Columns {
			u.record(col.Property, fmt.Sprintf("%s.columns.%d.property", base, i))
		}
		for i, sort := range list.Sort {
			u.record(sort.Property, fmt.Sprintf("%s.sort.%d.property", base, i))
		}
		u.filters(base, list.Filters, list.FilterControls)
		if list.GroupBy != nil {
			u.record(list.GroupBy.Property, base+".group_by")
		}
	}
	for name, form := range cfg.Forms {
		if !matches(form.EntityType) {
			continue
		}
		base := "forms." + name
		u.formFields(base, form.Fields)
		for i, step := range form.Steps {
			u.formFields(fmt.Sprintf("%s.steps.%d", base, i), step.Fields)
		}
	}
	for name, board := range cfg.Kanbans {
		if !matches(board.EntityType) {
			continue
		}
		base := "kanbans." + name
		u.condition("app.yaml:"+base+".condition", board.Condition, u.ev.CompileWithCurrentUser)
		u.record(board.ColumnProperty, base+".column_property")
		u.record(board.SwimlaneProperty, base+".swimlane_property")
		u.filters(base, board.Filters, board.FilterControls)
		for i, f := range board.ColumnSummary {
			u.record(f.Property, fmt.Sprintf("%s.column_summary.%d.property", base, i))
		}
		for i, f := range board.Card.Fields {
			u.record(f.Property, fmt.Sprintf("%s.card.fields.%d.property", base, i))
		}
	}
	for name, view := range cfg.Views {
		u.viewFields(name, view, mm, typ)
	}
	u.queryReferences(cfg, mm, matches)
}

func (u *fieldUses) queryReferences(cfg *dataentryconfig.Config, mm *metamodel.Metamodel, matches func(string) bool) {
	for id, q := range cfg.Queries {
		rows := q.RowTypes()
		if q.EntityTypes != nil {
			rows = metamodel.ExpandTypeNames(mm, q.EntityTypes)
		}
		if !slices.ContainsFunc(rows, matches) {
			continue
		}
		u.filters("queries."+id, q.Filters, nil)
		base := "app.yaml:queries." + id
		u.condition(base+".where", q.Where, u.ev.CompileWithCurrentUser)
		for mark, source := range q.Marks {
			u.condition(base+".marks."+mark, source, u.ev.CompileWithCurrentUser)
		}
	}
	for id, action := range cfg.Actions {
		if action.AvailableOn == nil {
			continue
		}
		rows := metamodel.ExpandTypeNames(mm, action.AvailableOn.EntityTypes)
		if slices.ContainsFunc(rows, matches) {
			u.condition("app.yaml:actions."+id+".when", action.When, u.ev.CompileWithCurrentUser)
		}
	}
}

func (u *fieldUses) viewFields(name string, view dataentryconfig.ViewConfig, mm *metamodel.Metamodel, typ string) {
	sources := map[string]bool{"entry": mm.ResolveAlias(view.Entry.Type) == typ}
	for i, tr := range view.Traverse {
		types := dataentryconfig.TraverseConditionTypes(tr, mm)
		if tr.CollectAs != "" && slices.Contains(types, typ) {
			u.condition(fmt.Sprintf("app.yaml:views.%s.traverse.%d.condition", name, i), tr.Condition,
				func(t, src string) (*predicate.Program, error) { return u.ev.CompileForCollection(t, types, src) })
			sources[tr.CollectAs] = true
		}
	}
	for i, sec := range view.Sections {
		if !sources[sec.Source] {
			continue
		}
		base := fmt.Sprintf("views.%s.sections.%d", name, i)
		for j, f := range sec.Fields {
			u.record(f.Property, fmt.Sprintf("%s.fields.%d.property", base, j))
		}
		for j, c := range sec.Columns {
			u.record(c.Property, fmt.Sprintf("%s.columns.%d.property", base, j))
		}
		u.record(sec.GroupBy, base+".group_by")
	}
}

type ConfigImpactCmd struct {
	Type string `arg:"" help:"Declared entity type."`
}

type ConfigUnusedCmd struct {
	Type string `arg:"" help:"Declared entity type."`
}

type impactReport struct {
	Type    string            `json:"type"`
	Scope   string            `json:"scope,omitempty"`
	Unknown []string          `json:"unknown,omitempty"`
	Fields  []referenceReport `json:"fields"`
}

func (c *ConfigImpactCmd) Run(ctx context.Context, svc *readServices) error {
	return showImpact(ctx, svc, c.Type, false)
}

func (c *ConfigUnusedCmd) Run(ctx context.Context, svc *readServices) error {
	return showImpact(ctx, svc, c.Type, true)
}

func showImpact(ctx context.Context, svc *readServices, name string, unused bool) error {
	def, ok := svc.Meta.GetEntityDef(name)
	if !ok {
		return fmt.Errorf("unknown entity type %q", name)
	}
	typ := svc.Meta.ResolveAlias(name)
	uses, err := collectFieldUses(ctx, svc, typ)
	if err != nil {
		return err
	}
	report := impactReport{Type: typ, Scope: referenceScope, Unknown: uses.unknown, Fields: []referenceReport{}}
	for _, prop := range slices.Sorted(maps.Keys(def.Properties)) {
		if unused && len(uses.paths[prop]) != 0 {
			continue
		}
		field := uses.report(prop)
		field.Unknown = nil
		field.Scope = ""
		report.Fields = append(report.Fields, field)
	}
	if out.Format == output.FormatJSON {
		return writeReferenceJSON(report)
	}
	writeReferenceScope(report.Unknown)
	if unused {
		out.WriteMessage("Review candidates only. Absence of known references does not establish safe removal.")
	}
	for _, field := range report.Fields {
		writeFieldImpact(field)
	}
	return nil
}

func writeReferenceJSON[T referenceReport | impactReport](report T) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return writeJSONLine(data)
}
