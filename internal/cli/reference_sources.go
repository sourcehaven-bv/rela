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
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

type referencePosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type referenceSources map[string]referencePosition

func (locations referenceSources) index(file string, data []byte, prop string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if len(doc.Content) > 0 {
		locations.visit(file+":", doc.Content[0], prop)
	}
	return nil
}

// visit indexes literal property names, never following an alias into another path.
// A dotted path may have multiple spellings. Ambiguous positions stay unknown.
func (locations referenceSources) visit(path string, node *yaml.Node, prop string) {
	switch node.Kind {
	case yaml.DocumentNode, yaml.AliasNode:
		return
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			locations.visit(path+node.Content[i].Value+".", node.Content[i+1], prop)
		}
	case yaml.SequenceNode:
		for i, child := range node.Content {
			locations.visit(path+strconv.Itoa(i)+".", child, prop)
		}
	case yaml.ScalarNode:
		if node.Value == prop {
			key := path[:len(path)-1]
			if _, exists := locations[key]; exists {
				locations[key] = referencePosition{}
				return
			}
			locations[key] = referencePosition{Line: node.Line, Column: node.Column}
		}
	}
}

func collectReferences(ctx context.Context, svc *readServices, typ, prop string) (referenceReport, error) {
	report := referenceReport{Scope: referenceScope, Paths: []string{}, Locations: referenceSources{}}
	positions := referenceSources{}
	for _, name := range []string{"app.yaml", "acl.yaml", "flows.yaml"} {
		data, err := svc.Config.Load(ctx, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return referenceReport{}, err
		}
		paths, err := fileReferences(name, data, svc.Meta, typ, prop)
		if err != nil {
			return referenceReport{}, err
		}
		if len(paths) == 0 {
			continue
		}
		if indexErr := positions.index(name, data, prop); indexErr != nil {
			return referenceReport{}, indexErr
		}
		report.Paths = append(report.Paths, paths...)
	}
	slices.Sort(report.Paths)
	for _, path := range report.Paths {
		loc, exists := positions[path]
		if !exists && strings.HasSuffix(path, ".group_by") {
			loc = positions[path+".property"]
		}
		if loc.Line > 0 {
			report.Locations[path] = loc
		}
	}
	return report, nil
}

func fileReferences(name string, data []byte, mm *metamodel.Metamodel, typ, prop string) ([]string, error) {
	switch name {
	case "app.yaml":
		cfg, err := referenceConfig(data)
		if err != nil {
			return nil, err
		}
		return directReferences(cfg, mm, typ, prop), nil
	case "acl.yaml":
		policy, err := acl.ParsePolicy(data, name)
		if err != nil {
			return nil, err
		}
		return policyReferences(policy, mm, typ, prop), nil
	case "flows.yaml":
		rules, err := triggers.Parse(data, mm)
		if err != nil {
			return nil, err
		}
		var paths []string
		for _, rule := range rules {
			if rule.On.Property == prop && slices.Contains(rule.On.Entity, typ) {
				paths = append(paths, "flows.yaml:triggers."+rule.Name+".on.property")
			}
		}
		return paths, nil
	}
	return nil, fmt.Errorf("unknown reference source %q", name)
}

func policyReferences(policy *acl.Policy, mm *metamodel.Metamodel, typ, prop string) []string {
	var paths []string
	abstracts := metamodel.AbstractTypes(mm)
	for role, def := range policy.Roles {
		add := func(block, key string, i int, field string) {
			if field == prop {
				paths = append(paths, fmt.Sprintf("acl.yaml:roles.%s.%s.%s.%d.field", role, block, key, i))
			}
		}
		fieldsKey := grantKey(def.Fields, abstracts, typ)
		for i, g := range def.Fields[fieldsKey] {
			add("fields", fieldsKey, i, g.Field)
		}
		visibleKey := grantKey(def.Visible, abstracts, typ)
		for i, g := range def.Visible[visibleKey] {
			add("visible", visibleKey, i, g.Field)
		}
		optionsKey := grantKey(def.Options, abstracts, typ)
		for i, g := range def.Options[optionsKey] {
			add("options", optionsKey, i, g.Field)
		}
	}
	return paths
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
