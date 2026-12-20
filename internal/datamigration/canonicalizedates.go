package datamigration

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// canonicalizeDatesStep rewrites every stored value of a `date` property in
// the default format as [metamodel.CanonicalDate] stores it (TKT-4Z2BIRG),
// so the store can compare it. Entity limits it to one type; empty means
// every type. A value it cannot read is left in place with a note.
type canonicalizeDatesStep struct {
	Entity string `yaml:"entity,omitempty"`

	// targets maps each entity type to its date properties, resolved from
	// the to-schema at Validate time.
	targets map[string][]string
}

func (s *canonicalizeDatesStep) Kind() string { return "canonicalize_dates" }
func (s *canonicalizeDatesStep) Target() string {
	if s.Entity == "" {
		return "every date property"
	}
	return s.Entity + " date properties"
}

func (s *canonicalizeDatesStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Entity != "" {
		if _, ok := to.Entities[s.Entity]; !ok {
			return fmt.Errorf("entity type %q is not in the to-schema", s.Entity)
		}
	}
	s.targets = map[string][]string{}
	for typ, es := range to.Entities {
		if s.Entity != "" && typ != s.Entity {
			continue
		}
		for name, ps := range es.Properties {
			if isoDateShape(ps) {
				s.targets[typ] = append(s.targets[typ], name)
			}
		}
		slices.Sort(s.targets[typ])
	}
	if len(s.targets) == 0 {
		return errors.New("no date property in the default YYYY-MM-DD format in the to-schema")
	}
	return nil
}

// isoDateShape reports whether ps is a date in the default format.
func isoDateShape(ps metamodel.PropertyShape) bool {
	return ps.Type == metamodel.PropertyTypeDate && (ps.Format == "" || ps.Format == metamodel.DefaultDateFormat)
}

func (s *canonicalizeDatesStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	pd := metamodel.PropertyDef{Type: metamodel.PropertyTypeDate}
	types := make([]string, 0, len(s.targets))
	for typ := range s.targets {
		types = append(types, typ)
	}
	slices.Sort(types)
	for _, typ := range types {
		props := s.targets[typ]
		err := x.forEachEntity(ctx, typ, func(e *entity.Entity) (bool, error) {
			changed := false
			for _, name := range props {
				v, has := e.Properties[name]
				if !has || v == nil {
					continue
				}
				out, rewrote, unread := canonicalDateValue(pd, v)
				for _, u := range unread {
					res.Notes = append(res.Notes, fmt.Sprintf("%s: %s.%s: cannot read %s as a date — left unchanged",
						e.ID, typ, name, x.valueText(u)))
				}
				if rewrote {
					e.Properties[name] = out
					changed = true
				}
			}
			return changed, nil
		}, &res)
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// canonicalDateValue canonicalizes a scalar or each element of a list, and
// lists the non-empty elements it cannot read.
func canonicalDateValue(pd metamodel.PropertyDef, v any) (out any, changed bool, unread []any) {
	one := func(item any) any {
		c, did := metamodel.CanonicalDate(pd, item)
		if did {
			changed = true
			return c
		}
		if s, isStr := item.(string); item != nil && (!isStr || (s != "" && !store.IsCalendarDate(s))) {
			unread = append(unread, item)
		}
		return item
	}
	list, isList := v.([]any)
	if !isList {
		return one(v), changed, unread
	}
	res := make([]any, len(list))
	for i, item := range list {
		res[i] = one(item)
	}
	return res, changed, unread
}
