package datamigration

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// assignSequenceStep gives a number to every record that has none, for a
// type that gains a sequence property (TKT-YGCBXGR). It numbers in the order
// of a date property and then of the id, each record in the period of its
// date. A record that has a value keeps it, so a second run changes nothing.
type assignSequenceStep struct {
	Entity       string `yaml:"entity"`
	Property     string `yaml:"property"`
	DateProperty string `yaml:"date_property,omitempty"`

	// sequence and date come from the to-schema, in Validate.
	sequence metamodel.SequenceDef
	date     metamodel.PropertyDef
}

func (s *assignSequenceStep) Kind() string   { return "assign_sequence" }
func (s *assignSequenceStep) Target() string { return s.Entity + "." + s.Property }

func (s *assignSequenceStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.Property == "" {
		return errors.New("entity and property are required")
	}
	if !entityPropInShape(to, s.Entity, s.Property) {
		return fmt.Errorf("property %s.%s is not in the to-schema", s.Entity, s.Property)
	}
	props := to.Entities[s.Entity].Properties
	def := props[s.Property].Sequence
	if def == nil {
		return fmt.Errorf("property %s.%s has no sequence in the to-schema", s.Entity, s.Property)
	}
	s.sequence = *def
	if s.DateProperty == "" {
		if def.HasDate() {
			return fmt.Errorf("date_property is required: the format %q has a date", def.Format)
		}
		return nil
	}
	date, ok := props[s.DateProperty]
	if !ok || !isDateShape(date) {
		return fmt.Errorf("date_property %s.%s is not a date or datetime property in the to-schema",
			s.Entity, s.DateProperty)
	}
	s.date = metamodel.PropertyDef{Type: date.Type, Format: date.Format}
	return nil
}

// isDateShape reports whether p holds one date or one point in time.
func isDateShape(p metamodel.PropertyShape) bool {
	return !p.List && (p.Type == metamodel.PropertyTypeDate || p.Type == metamodel.PropertyTypeDatetime)
}

// unnumbered is one record that needs a number, and when it was made.
type unnumbered struct {
	row *entity.Entity
	at  time.Time
}

func (s *assignSequenceStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	var rows []unnumbered
	err := x.forEachEntity(ctx, s.Entity, func(e *entity.Entity) (bool, error) {
		if !isEmptyValue(e.Properties[s.Property]) {
			return false, nil
		}
		at, note := s.dateOf(x, e)
		if note != "" {
			res.Notes = append(res.Notes, fmt.Sprintf("%s: %s, so it gets no number", e.ID, note))
			return false, nil
		}
		rows = append(rows, unnumbered{row: e, at: at})
		return false, nil
	}, &res)
	if err != nil {
		return res, err
	}
	slices.SortFunc(rows, func(a, b unnumbered) int {
		return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.row.ID, b.row.ID))
	})
	res.Affected = len(rows)
	if !x.Apply {
		return res, nil
	}
	for batch := range slices.Chunk(rows, updateBatchSize) {
		if err := x.Store.Tx(ctx, func(view store.Store) error {
			return s.assign(store.ContextInTx(ctx), x, view, batch)
		}); err != nil {
			return res, err
		}
	}
	return res, nil
}

// dateOf returns the date of e, or a note when it has none that can be read.
func (s *assignSequenceStep) dateOf(x *Exec, e *entity.Entity) (at time.Time, note string) {
	if s.DateProperty == "" {
		return time.Time{}, ""
	}
	v := e.Properties[s.DateProperty]
	if isEmptyValue(v) {
		return time.Time{}, s.DateProperty + " is empty"
	}
	if t, ok := v.(time.Time); ok {
		return t, ""
	}
	at, err := metamodel.ParseDateValue(fmt.Sprint(v), &s.date)
	if err != nil {
		return time.Time{}, fmt.Sprintf("cannot read %s %s as a date", s.DateProperty, x.valueText(v))
	}
	return at, ""
}

// assign numbers one batch and records the last number of each period, all
// on view.
func (s *assignSequenceStep) assign(ctx context.Context, x *Exec, view store.Store, batch []unnumbered) error {
	def := s.sequence
	if s.date.Type == metamodel.PropertyTypeDate {
		def.TimeZone = ""
	}
	next := map[store.SequenceKey]int64{}
	for _, u := range batch {
		series, err := def.Series(u.at)
		if err != nil {
			return err
		}
		key := store.SequenceKey{Type: s.Entity, Property: s.Property, Period: series.Period}
		n, started := next[key]
		if !started {
			text := store.SequenceText{Prefix: series.Prefix, Suffix: series.Suffix}
			if n, err = store.NextFreeSequenceNumber(ctx, view, key, text); err != nil {
				return err
			}
		}
		if n <= 0 {
			return fmt.Errorf("%s: sequence %s has no numbers left", u.row.ID, s.Target())
		}
		u.row.SetString(s.Property, series.Value(n))
		if x.Computed != nil {
			if err := x.Computed.Evaluate(ctx, u.row); err != nil {
				return fmt.Errorf("%s: %w", u.row.ID, x.computedError(ctx, err))
			}
		}
		if err := view.UpdateEntity(ctx, u.row); err != nil {
			return fmt.Errorf("%s: %w", u.row.ID, err)
		}
		next[key] = n + 1
	}
	for key, n := range next {
		if err := store.AdvanceSequence(ctx, view, key, n-1); err != nil {
			return err
		}
	}
	return nil
}

// moveSequences runs a rename of sequence counters in its own transaction.
// It does nothing in a dry run or on a store without counters.
func (x *Exec) moveSequences(
	ctx context.Context, rename func(context.Context, store.SequenceCounter) error,
) error {
	if !x.Apply {
		return nil
	}
	return x.Store.Tx(ctx, func(view store.Store) error {
		p, ok := view.(store.SequenceProvider)
		if !ok {
			return nil
		}
		return rename(store.ContextInTx(ctx), p.Sequences())
	})
}
