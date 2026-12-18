package aclmap

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// Expectation is an `rela acl map --expect` file, also asserted by
// `t.expect_access` in `rela test`: the access one
// principal is meant to have on the axes acl map reports: read, create,
// update and delete per type, named permissions and relation writes. Rename
// (TKT-4APGVF), field-level access, entity-local face grants and per-face
// relation writes are not compared; docs/webhooks.md lists them. Anything the principal
// holds on those axes that the file does not list is a difference, and so is
// anything listed that it does not hold. An empty file expects no access.
//
//	types:
//	  incident: [read, create, update]  # held on every incident
//	  ticket: [read:some]               # held on some tickets only
//	  beleid@concept: [update]          # held on that face only
//	permissions: [comment.add]
//	relations:
//	  affects:
//	    create: [incident]              # source types
type Expectation struct {
	Types       map[string][]string            `yaml:"types"`
	Permissions []string                       `yaml:"permissions"`
	Relations   map[string]map[string][]string `yaml:"relations"`
}

// someSuffix marks a verb held on some entities of a type, not type-wide.
const someSuffix = ":some"

// Capability sections, in report order.
const (
	sectionTypes       = "types"
	sectionPermissions = "permissions"
	sectionRelations   = "relations"
)

var sectionOrder = map[string]int{sectionTypes: 0, sectionPermissions: 1, sectionRelations: 2}

// ParseExpectation parses and validates an expectations file; source names
// it in errors. Names are checked against the schema, so a typo is an error
// rather than a permanent difference that reads like a missing grant.
func ParseExpectation(data []byte, source string, meta *metamodel.Metamodel) (*Expectation, error) {
	var exp Expectation
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&exp); err != nil && !errors.Is(err, io.EOF) {
		// io.EOF is a file that is empty or only comments: it expects no
		// access, which is a legitimate thing to assert.
		return nil, fmt.Errorf("parse expectations file %s: %w", source, err)
	}
	// A second YAML document would otherwise be ignored without a word.
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse expectations file %s: it must hold one YAML document", source)
	}
	if err := exp.Validate(meta); err != nil {
		return nil, fmt.Errorf("expectations file %s: %w", source, err)
	}
	return &exp, nil
}

// Validate checks every name in the file against the schema.
func (x *Expectation) Validate(meta *metamodel.Metamodel) error {
	var errs []error
	for key, verbs := range x.Types {
		errs = append(errs, validateTypeKey(meta, key, verbs)...)
	}
	for _, perm := range x.Permissions {
		if strings.TrimSpace(perm) == "" || perm == "*" {
			errs = append(errs, fmt.Errorf("permissions: %q is not a permission name", perm))
		}
	}
	for rel, byVerb := range x.Relations {
		def, ok := meta.GetRelationDef(rel)
		if !ok {
			errs = append(errs, fmt.Errorf("relations: unknown relation type %q", rel))
			continue
		}
		for verb, froms := range byVerb {
			if !slices.Contains([]string{"create", "update", "delete"}, strings.TrimSuffix(verb, someSuffix)) {
				errs = append(errs, fmt.Errorf("relations.%s: verb %q is not one of create, update, delete", rel, verb))
			}
			for _, from := range froms {
				if !slices.Contains(def.From, from) {
					errs = append(errs, fmt.Errorf("relations.%s.%s: %q is not a source type of %s", rel, verb, from, rel))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// validateTypeKey checks one `types:` entry: `type` or `type@face`, with verbs
// from the map's verb set.
func validateTypeKey(meta *metamodel.Metamodel, key string, verbs []string) []error {
	typ, face, faced := strings.Cut(key, "@")
	if !meta.HasEntityType(typ) {
		return []error{fmt.Errorf("types: unknown entity type %q", typ)}
	}
	var errs []error
	if faced && !slices.Contains(metamodel.FaceOrderOf(meta, typ), face) {
		errs = append(errs, fmt.Errorf("types: %s declares no face %q", typ, face))
	}
	for _, v := range verbs {
		verb, some := strings.CutSuffix(v, someSuffix)
		if verb == string(acl.VerbRename) {
			errs = append(errs, fmt.Errorf("types.%s: rename is not reported by acl map yet (TKT-4APGVF); leave it out", key))
			continue
		}
		if !slices.Contains(Verbs(), acl.Verb(verb)) {
			errs = append(errs, fmt.Errorf("types.%s: verb %q is not one of read, create, update, delete", key, v))
			continue
		}
		if some && faced {
			errs = append(errs, fmt.Errorf("types.%s: %q cannot be combined with a face", key, v))
		}
	}
	return errs
}

// Capability is one unit of access in the comparison: a verb on a type, a
// permission, or a relation write from one source type.
type Capability struct {
	Section string `json:"section"`
	Key     string `json:"key,omitempty"`
	Value   string `json:"value"`
	// Why says what grants it, on a capability the principal holds.
	Why string `json:"why,omitempty"`
}

func (c Capability) id() string { return c.Section + "\x00" + c.Key + "\x00" + c.Value }

// String renders the capability as a diff line body.
func (c Capability) String() string {
	s := c.Section
	if c.Key != "" {
		s += "." + c.Key
	}
	s += ": " + c.Value
	if c.Why != "" {
		s += " (" + c.Why + ")"
	}
	return s
}

// ExpectationResult is the outcome of comparing a map with an expectations
// file. Unexpected is held but not listed; Missing is listed but not held.
type ExpectationResult struct {
	File       string       `json:"file"`
	Match      bool         `json:"match"`
	Unexpected []Capability `json:"unexpected"`
	Missing    []Capability `json:"missing"`
}

// Compare diffs the map against the expectation.
func (x *Expectation) Compare(file string, res *MapPrincipalResult) *ExpectationResult {
	actual := actualCapabilities(res)
	expected := x.capabilities()
	has := func(set []Capability, c Capability) bool {
		return slices.ContainsFunc(set, func(o Capability) bool { return o.id() == c.id() })
	}
	out := &ExpectationResult{File: file, Unexpected: []Capability{}, Missing: []Capability{}}
	for _, c := range actual {
		if !has(expected, c) {
			out.Unexpected = append(out.Unexpected, c)
		}
	}
	for _, c := range expected {
		if !has(actual, c) {
			out.Missing = append(out.Missing, c)
		}
	}
	sortCapabilities(out.Unexpected)
	sortCapabilities(out.Missing)
	out.Match = len(out.Unexpected) == 0 && len(out.Missing) == 0
	return out
}

// capabilities flattens the file into comparable units.
func (x *Expectation) capabilities() []Capability {
	var out []Capability
	for key, verbs := range x.Types {
		for _, v := range verbs {
			out = append(out, Capability{Section: sectionTypes, Key: key, Value: v})
		}
	}
	for _, perm := range x.Permissions {
		out = append(out, Capability{Section: sectionPermissions, Value: perm})
	}
	for rel, byVerb := range x.Relations {
		for verb, froms := range byVerb {
			for _, from := range froms {
				out = append(out, Capability{Section: sectionRelations, Key: rel, Value: verb + " from " + from})
			}
		}
	}
	return dedupeCapabilities(out)
}

// actualCapabilities flattens a map result into comparable units. A verb held
// type-wide is `verb`; one held only through per-entity exceptions is
// `verb:some`, so a grant that widens from some entities to the whole type
// shows as a difference.
func actualCapabilities(res *MapPrincipalResult) []Capability {
	var out []Capability
	for _, ta := range res.Types {
		out = append(out, typeCapabilities(ta)...)
	}
	for _, perm := range res.Permissions {
		out = append(out, Capability{Section: sectionPermissions, Value: perm})
	}
	for _, ra := range res.Relations {
		for verb, froms := range ra.Verbs {
			for _, from := range froms {
				out = append(out, Capability{Section: sectionRelations, Key: ra.Relation, Value: verb + " from " + from})
			}
		}
		for verb, froms := range ra.Conditional {
			for _, from := range froms {
				out = append(out, Capability{
					Section: sectionRelations, Key: ra.Relation, Value: verb + someSuffix + " from " + from,
				})
			}
		}
	}
	return out
}

// typeCapabilities is [actualCapabilities] for one type.
func typeCapabilities(ta TypeAccess) []Capability {
	var out []Capability
	for verb, routes := range ta.Baseline {
		out = append(out, Capability{Section: sectionTypes, Key: ta.Type, Value: verb, Why: JoinRoutes(routes)})
	}
	some := map[string]int{}
	for _, ex := range ta.Exceptions {
		for verb := range ex.Extra {
			if _, typeWide := ta.Baseline[verb]; !typeWide {
				some[verb]++
			}
		}
	}
	for verb, grants := range ta.Conditional {
		whens := make([]string, 0, len(grants))
		for _, g := range grants {
			whens = append(whens, "role "+g.Role+" when "+g.When)
		}
		delete(some, verb)
		if _, typeWide := ta.Baseline[verb]; typeWide {
			continue
		}
		out = append(out, Capability{
			Section: sectionTypes, Key: ta.Type, Value: verb + someSuffix, Why: strings.Join(whens, "; "),
		})
	}
	for verb, n := range some {
		out = append(out, Capability{
			Section: sectionTypes, Key: ta.Type, Value: verb + someSuffix,
			Why: fmt.Sprintf("on %d %s entit%s", n, ta.Type, plural(n, "y", "ies")),
		})
	}
	for face, verbs := range ta.Faces {
		for _, verb := range verbs {
			out = append(out, Capability{Section: sectionTypes, Key: ta.Type + "@" + face, Value: verb})
		}
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func dedupeCapabilities(in []Capability) []Capability {
	sortCapabilities(in)
	return slices.CompactFunc(in, func(a, b Capability) bool { return a.id() == b.id() })
}

// sortCapabilities orders by section, then key, then value, so a diff is
// stable from run to run.
func sortCapabilities(cs []Capability) {
	sort.Slice(cs, func(i, j int) bool {
		a, b := cs[i], cs[j]
		if a.Section != b.Section {
			return sectionOrder[a.Section] < sectionOrder[b.Section]
		}
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		return a.Value < b.Value
	})
}

// JoinRoutes renders routes as one "; "-separated string.
func JoinRoutes(routes []Route) string {
	parts := make([]string, len(routes))
	for i, rt := range routes {
		parts[i] = rt.String()
	}
	return strings.Join(parts, "; ")
}
