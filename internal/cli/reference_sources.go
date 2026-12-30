package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

type referencePosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type referenceSources map[string]referencePosition

func (locations referenceSources) index(file string, data []byte, values map[string]string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if len(doc.Content) > 0 {
		locations.visit(file+":", doc.Content[0], values)
	}
	return nil
}

// visit indexes literal property names, never following an alias into another path.
// A dotted path may have multiple spellings. Ambiguous positions stay unknown.
func (locations referenceSources) visit(path string, node *yaml.Node, values map[string]string) {
	switch node.Kind {
	case yaml.DocumentNode, yaml.AliasNode:
		return
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			locations.visit(path+node.Content[i].Value+".", node.Content[i+1], values)
		}
	case yaml.SequenceNode:
		for i, child := range node.Content {
			locations.visit(path+strconv.Itoa(i)+".", child, values)
		}
	case yaml.ScalarNode:
		key := path[:len(path)-1]
		if value, ok := values[key]; ok && value != "" && node.Value == value {
			if _, exists := locations[key]; exists {
				locations[key] = referencePosition{}
				return
			}
			locations[key] = referencePosition{Line: node.Line, Column: node.Column}
		}
	}
}

func collectReferences(ctx context.Context, svc *readServices, typ, prop string) (referenceReport, error) {
	uses, err := collectFieldUses(ctx, svc, typ)
	if err != nil {
		return referenceReport{}, err
	}
	return uses.report(prop), nil
}

func collectFieldUses(ctx context.Context, svc *readServices, typ string) (*fieldUses, error) {
	u := &fieldUses{typ: typ, ev: predicatefns.NewEvaluator(svc.Meta), paths: map[string][]string{},
		values: map[string]string{}, positions: referenceSources{}}
	for _, name := range []string{"app.yaml", "acl.yaml", "flows.yaml"} {
		data, err := svc.Config.Load(ctx, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := u.readFile(name, data, svc.Meta); err != nil {
			return nil, err
		}
		if err := u.positions.index(name, data, u.values); err != nil {
			return nil, err
		}
	}
	slices.Sort(u.unknown)
	u.unknown = slices.Compact(u.unknown)
	return u, nil
}

func (u *fieldUses) report(prop string) referenceReport {
	paths := append([]string{}, u.paths[prop]...)
	slices.Sort(paths)
	r := referenceReport{Scope: referenceScope, Target: u.typ + "." + prop, Paths: slices.Compact(paths),
		Locations: referenceSources{}, Unknown: u.unknown}
	for _, path := range r.Paths {
		loc, exists := u.positions[path]
		if !exists && strings.HasSuffix(path, ".group_by") {
			loc = u.positions[path+".property"]
		}
		if loc.Line > 0 {
			r.Locations[path] = loc
		}
	}
	return r
}

func (u *fieldUses) readFile(name string, data []byte, mm *metamodel.Metamodel) error {
	switch name {
	case "app.yaml":
		cfg, err := referenceConfig(data)
		if err != nil {
			return err
		}
		u.appReferences(cfg, mm)
	case "acl.yaml":
		policy, err := acl.ParsePolicy(data, name)
		if err != nil {
			return err
		}
		u.policyReferences(policy, mm)
		return u.rowReferences(data, policy)
	case "flows.yaml":
		return u.triggerReferences(data, mm)
	}
	return nil
}

func (u *fieldUses) policyReferences(policy *acl.Policy, mm *metamodel.Metamodel) {
	abstracts := metamodel.AbstractTypes(mm)
	for role, def := range policy.Roles {
		add := func(block, key string, i int, field, when string) {
			base := fmt.Sprintf("acl.yaml:roles.%s.%s.%s.%d.", role, block, key, i)
			u.add(field, base+"field", field)
			if when != "" {
				fields, whole, err := affordances.FieldConditionReads(mm, u.typ, when)
				u.reads(base+"when", when, fields, whole || err != nil)
			}
		}
		fieldsKey := grantKey(def.Fields, abstracts, u.typ)
		for i, g := range def.Fields[fieldsKey] {
			add("fields", fieldsKey, i, g.Field, g.When)
		}
		visibleKey := grantKey(def.Visible, abstracts, u.typ)
		for i, g := range def.Visible[visibleKey] {
			add("visible", visibleKey, i, g.Field, g.When)
		}
		optionsKey := grantKey(def.Options, abstracts, u.typ)
		for i, g := range def.Options[optionsKey] {
			add("options", optionsKey, i, g.Field, g.When)
		}
	}
}

// grantKey follows the per-block concrete overrides in acl.expandOverride.
func grantKey[T any](grants map[string][]T, abstracts []metamodel.AbstractType, typ string) string {
	if _, own := grants[typ]; own {
		return typ
	}
	key := typ
	for _, a := range abstracts {
		if _, ok := grants[a.Name]; ok && slices.Contains(a.Variants, typ) {
			key = a.Name
		}
	}
	return key
}

// rowReferences matches conditional entries back to the original verb list.
// Plain grants and conditional grants are stored separately by acl.ParsePolicy.
func (u *fieldUses) rowReferences(data []byte, policy *acl.Policy) error {
	var raw struct {
		Roles map[string]map[string]yaml.Node `yaml:"roles"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("acl.yaml: %w", err)
	}
	for name, role := range policy.Roles {
		for _, grant := range role.Rows {
			if grant.Type() != u.typ || grant.When == "" {
				continue
			}
			base := fmt.Sprintf("acl.yaml:roles.%s.%s", name, grant.Verb)
			verb := raw.Roles[name][string(grant.Verb)]
			path := rowConditionPath(base, &verb, grant)
			u.condition(path, grant.When, u.ev.Compile)
		}
	}
	return nil
}

func rowConditionPath(base string, verb *yaml.Node, grant acl.RowGrant) string {
	for i, node := range verb.Content {
		var row struct {
			Type string
			When string
		}
		if node.Kind != yaml.MappingNode || node.Decode(&row) != nil {
			continue
		}
		if row.Type == grant.Entry && row.When == grant.When {
			return fmt.Sprintf("%s.%d.when", base, i)
		}
	}
	return base + "[" + grant.Entry + "].when"
}

// triggerSource retains the YAML locations lost when one set output
// expands into several actions. The trigger parser checks the syntax first.
type triggerSource struct {
	On      struct{ Where []string }
	Outputs []struct {
		Set struct {
			Properties yaml.Node
			Unset      []string
		}
	}
}

func (u *fieldUses) triggerReferences(data []byte, mm *metamodel.Metamodel) error {
	rules, err := triggers.Parse(data, mm)
	if err != nil {
		return err
	}
	var raw struct{ Triggers map[string]triggerSource }
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("flows.yaml: %w", err)
	}
	for _, rule := range rules {
		if !slices.Contains(rule.On.Entity, u.typ) {
			continue
		}
		source := raw.Triggers[rule.Name]
		base := "flows.yaml:triggers." + rule.Name + "."
		if field := rule.On.Property; field != "" {
			u.add(field, base+"on.property", field)
		}
		u.condition(base+"on.when", rule.On.Condition, u.ev.Compile)
		for i, f := range rule.On.When {
			if i < len(source.On.Where) {
				u.add(f.Property, fmt.Sprintf("%son.where.%d", base, i), source.On.Where[i])
			}
		}
		u.setOutputs(base, source)
	}
	return nil
}

func (u *fieldUses) setOutputs(base string, src triggerSource) {
	for i, out := range src.Outputs {
		prefix := fmt.Sprintf("%soutputs.%d.set.", base, i)
		for j, name := range out.Set.Unset {
			u.add(strings.TrimSpace(name), fmt.Sprintf("%sunset.%d", prefix, j), name)
		}
		props := out.Set.Properties
		if props.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j < len(props.Content); j += 2 {
			key := props.Content[j]
			path := prefix + "properties." + key.Value
			u.add(key.Value, path, "")
			u.positions[path] = referencePosition{Line: key.Line, Column: key.Column}
		}
	}
}
