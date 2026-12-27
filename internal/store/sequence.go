package store

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// MaxSequenceDigits is the longest run of digits read back as a sequence
// number, leading zeros included.
const MaxSequenceDigits = 30

// MaxSequenceSignificantDigits is the most digits, after leading zeros, of a
// stored number that a sequence continues after. A larger one is no number
// that a sequence reached, and following it could use up the numbers.
const MaxSequenceSignificantDigits = 15

// SequenceKey names one run of numbers: a sequence property of an entity
// type, within one period. Period is empty for a sequence that never resets.
type SequenceKey struct{ Type, Property, Period string }

// SequenceText is the text a sequence puts around its numbers.
type SequenceText struct{ Prefix, Suffix string }

// SequenceCounter remembers the last number each sequence gave out
// (TKT-YGCBXGR), so a number does not return after its entity is gone. Every
// method runs on the store it came from: on a transaction view it joins the
// transaction, and an advance rolls back with it.
type SequenceCounter interface {
	// Last returns the last number given out, and false when there is none.
	Last(ctx context.Context, key SequenceKey) (int64, bool, error)

	// Advance records n as given out. It never lowers the counter.
	Advance(ctx context.Context, key SequenceKey, n int64) error

	// MarkedHolds reports whether a soft-deleted entity of typ has value in
	// property. A live one is found with a [GraphQuery], which a unique
	// index serves.
	MarkedHolds(ctx context.Context, typ, property, value string) (bool, error)

	// Highest returns the highest number that a live or soft-deleted entity
	// of typ has in property, as [SequenceText.Number] reads it, or 0.
	Highest(ctx context.Context, typ, property string, text SequenceText) (int64, error)

	// RenameProperty merges the counters of one property into another: each
	// target counter becomes the higher of the two.
	RenameProperty(ctx context.Context, typ, from, to string) error

	// RenameType merges the counters of every property of one type into
	// another. With keep, the source type also keeps its counters.
	RenameType(ctx context.Context, from, to string, keep bool) error
}

// SequenceProvider is a store that keeps [SequenceCounter] values. Type-asserted at
// the call site, like [SoftDeleteProvider]. The database backends have it;
// fsstore and memstore do not, and number from the stored values alone.
type SequenceProvider interface {
	Sequences() SequenceCounter
}

// Number returns the number between the prefix and the suffix of value, and
// false when value has another form or more digits than a sequence follows.
func (t SequenceText) Number(value string) (int64, bool) {
	digits, ok := strings.CutPrefix(value, t.Prefix)
	if !ok {
		return 0, false
	}
	if digits, ok = strings.CutSuffix(digits, t.Suffix); !ok {
		return 0, false
	}
	if digits == "" || len(digits) > MaxSequenceDigits || strings.Trim(digits, "0123456789") != "" {
		return 0, false
	}
	if len(strings.TrimLeft(digits, "0")) > MaxSequenceSignificantDigits {
		return 0, false
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	return n, err == nil
}

// HighestSequenceNumber is [SequenceCounter.Highest] on any store. A store
// without a counter answers it by reading every row of the type.
func HighestSequenceNumber(
	ctx context.Context, st Store, typ, property string, text SequenceText,
) (int64, error) {
	if p, ok := st.(SequenceProvider); ok {
		return p.Sequences().Highest(ctx, typ, property, text)
	}
	var highest int64
	consider := func(e *entity.Entity) {
		if n, ok := text.Number(e.GetString(property)); ok {
			highest = max(highest, n)
		}
	}
	for h, err := range GraphQueryHeaders(ctx, st, GraphQuery{EntityType: typ, Faces: AllFaces()}) {
		if err != nil {
			return 0, err
		}
		consider(&entity.Entity{Properties: h.Properties})
	}
	sd, ok := st.(SoftDeleteProvider)
	if !ok {
		return highest, nil
	}
	marked, err := sd.SoftDelete().ListMarked(ctx)
	if err != nil {
		return 0, err
	}
	for _, family := range marked {
		for _, e := range family.Entities {
			if e.Type == typ {
				consider(e)
			}
		}
	}
	return highest, nil
}

// NextSequenceNumber returns the number to give out after the last one of
// key. value renders a number as it is stored. A number that a stored entity
// already holds, such as an imported one, is passed over with all below it.
// It returns 0 when the numbers have run out.
func NextSequenceNumber(
	ctx context.Context, st Store, key SequenceKey, text SequenceText, value func(int64) string,
) (int64, error) {
	var last int64
	if p, ok := st.(SequenceProvider); ok {
		counter := p.Sequences()
		n, free, err := nextCounted(ctx, st, counter, key, value)
		if err != nil || free {
			return numberAfter(n), err
		}
		last = n
	}
	highest, err := HighestSequenceNumber(ctx, st, key.Type, key.Property, text)
	if err != nil {
		return 0, err
	}
	return numberAfter(max(last, highest)), nil
}

// nextCounted returns the last number that counter gave out for key, and
// whether the number after it is known to be free.
func nextCounted(
	ctx context.Context, st Store, counter SequenceCounter, key SequenceKey, value func(int64) string,
) (last int64, free bool, err error) {
	last, found, err := counter.Last(ctx, key)
	if err != nil || !found || last == math.MaxInt64 {
		return last, false, err
	}
	taken, err := sequenceValueTaken(ctx, st, counter, key, value(last+1))
	return last, err == nil && !taken, err
}

// NextFreeSequenceNumber returns a number of key above which every number is
// free, for a caller that gives out many at once. It returns 0 when the
// numbers have run out.
func NextFreeSequenceNumber(
	ctx context.Context, st Store, key SequenceKey, text SequenceText,
) (int64, error) {
	last, err := HighestSequenceNumber(ctx, st, key.Type, key.Property, text)
	if err != nil {
		return 0, err
	}
	if p, ok := st.(SequenceProvider); ok {
		n, _, err := p.Sequences().Last(ctx, key)
		if err != nil {
			return 0, err
		}
		last = max(last, n)
	}
	return numberAfter(last), nil
}

// numberAfter returns n+1, or 0 when that does not fit.
func numberAfter(n int64) int64 {
	if n == math.MaxInt64 {
		return 0
	}
	return n + 1
}

// sequenceValueTaken reports whether a live or soft-deleted entity holds
// value in the property of key.
func sequenceValueTaken(
	ctx context.Context, st Store, counter SequenceCounter, key SequenceKey, value string,
) (bool, error) {
	q := GraphQuery{
		EntityType: key.Type,
		Props:      []PropPredicate{{Property: key.Property, Op: PropEqual, Value: value, Scalar: true}},
		Faces:      AllFaces(),
	}
	for _, err := range GraphQueryHeaders(ctx, st, q) {
		return err == nil, err
	}
	return counter.MarkedHolds(ctx, key.Type, key.Property, value)
}

// AdvanceSequence records n as the last number of key. It does nothing on a
// store without counters.
func AdvanceSequence(ctx context.Context, st Store, key SequenceKey, n int64) error {
	if p, ok := st.(SequenceProvider); ok {
		return p.Sequences().Advance(ctx, key, n)
	}
	return nil
}
