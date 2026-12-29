package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

type ConfigReferencesCmd struct {
	Target string `arg:"" help:"Declared property, e.g. task.status."`
}

const referenceScope = "Selected app fields, ACL grants and trigger properties. Expressions and scripts excluded."

type referenceReport struct {
	Locations referenceSources `json:"locations"`
	Target    string           `json:"target"`
	Scope     string           `json:"scope"`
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
		data, marshalErr := json.MarshalIndent(report, "", "  ")
		if marshalErr != nil {
			return marshalErr
		}
		return writeJSONLine(data)
	}
	out.WriteMessage("%s", referenceScope)
	out.WriteMessage("%s has %d direct references.", printable(c.Target), len(report.Paths))
	for _, path := range report.Paths {
		if loc, ok := report.Locations[path]; ok {
			out.WriteMessage("  %s (line %d, column %d)", printable(path), loc.Line, loc.Column)
		} else {
			out.WriteMessage("  %s", printable(path))
		}
	}
	return nil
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
	property string
	paths    []string
}

func (u *fieldUses) record(property, path string) {
	if property == u.property {
		u.paths = append(u.paths, "app.yaml:"+path)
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

func directReferences(cfg *dataentryconfig.Config, mm *metamodel.Metamodel, typ, prop string) []string {
	uses := fieldUses{property: prop, paths: []string{}}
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
		for i, col := range list.Columns {
			uses.record(col.Property, fmt.Sprintf("%s.columns.%d.property", base, i))
		}
		for i, sort := range list.Sort {
			uses.record(sort.Property, fmt.Sprintf("%s.sort.%d.property", base, i))
		}
		uses.filters(base, list.Filters, list.FilterControls)
		if list.GroupBy != nil {
			uses.record(list.GroupBy.Property, base+".group_by")
		}
	}
	for name, form := range cfg.Forms {
		if !matches(form.EntityType) {
			continue
		}
		base := "forms." + name
		uses.formFields(base, form.Fields)
		for i, step := range form.Steps {
			uses.formFields(fmt.Sprintf("%s.steps.%d", base, i), step.Fields)
		}
	}
	for name, board := range cfg.Kanbans {
		if !matches(board.EntityType) {
			continue
		}
		base := "kanbans." + name
		uses.record(board.ColumnProperty, base+".column_property")
		uses.record(board.SwimlaneProperty, base+".swimlane_property")
		uses.filters(base, board.Filters, board.FilterControls)
		for i, f := range board.ColumnSummary {
			uses.record(f.Property, fmt.Sprintf("%s.column_summary.%d.property", base, i))
		}
		for i, f := range board.Card.Fields {
			uses.record(f.Property, fmt.Sprintf("%s.card.fields.%d.property", base, i))
		}
	}
	for name, view := range cfg.Views {
		uses.viewFields(name, view, mm, typ)
	}
	slices.Sort(uses.paths)
	return uses.paths
}

func (u *fieldUses) viewFields(name string, view dataentryconfig.ViewConfig, mm *metamodel.Metamodel, typ string) {
	sources := map[string]bool{"entry": mm.ResolveAlias(view.Entry.Type) == typ}
	for _, tr := range view.Traverse {
		if tr.CollectAs != "" && slices.Contains(dataentryconfig.TraverseConditionTypes(tr, mm), typ) {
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
