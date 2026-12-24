package sqlitestore

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Sequences implements [store.SequenceProvider].
func (s *Store) Sequences() store.SequenceCounter { return sequenceCounter{q: s.q()} }

// sequenceCounter keeps the counters in sequence_counters (see sqlitedb).
type sequenceCounter struct{ q querier }

func (c sequenceCounter) Last(ctx context.Context, key store.SequenceKey) (last int64, found bool, err error) {
	err = c.q.QueryRowContext(ctx,
		`SELECT last FROM sequence_counters WHERE type = ?1 AND property = ?2 AND period = ?3`,
		key.Type, key.Property, key.Period).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return last, err == nil, err
}

//archplan:sink=write
func (c sequenceCounter) Advance(ctx context.Context, key store.SequenceKey, n int64) error {
	_, err := c.q.ExecContext(ctx,
		`INSERT INTO sequence_counters (type, property, period, last) VALUES (?1, ?2, ?3, ?4)
		 ON CONFLICT (type, property, period) DO UPDATE SET last = max(last, excluded.last)`,
		key.Type, key.Property, key.Period, n)
	return err
}

// These select the string values of property ?2 on the rows of type ?1.
// json_each takes the name as a parameter, which a JSON path cannot.
const (
	markedSequenceValuesSQL = `
	SELECT p.value AS v FROM marked_entities m, json_each(m.properties) p
	 WHERE m.type = ?1 AND p.key = ?2 AND p.type = 'text'`
	sequenceValuesSQL = `
	SELECT p.value AS v FROM entities e, json_each(e.properties) p
	 WHERE e.type = ?1 AND p.key = ?2 AND p.type = 'text'
	UNION ALL` + markedSequenceValuesSQL
)

func (c sequenceCounter) MarkedHolds(ctx context.Context, typ, property, value string) (bool, error) {
	var held bool
	err := c.q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM (`+markedSequenceValuesSQL+`) WHERE v = ?3)`,
		typ, property, value).Scan(&held)
	return held, err
}

// Highest limits the digits before the cast, because SQLite casts a number
// that is too large to a wrong one instead of failing.
func (c sequenceCounter) Highest(
	ctx context.Context, typ, property string, text store.SequenceText,
) (int64, error) {
	var highest int64
	err := c.q.QueryRowContext(ctx,
		`WITH digits AS (
		   SELECT substr(v, length(?3) + 1, max(length(v) - length(?3) - length(?4), 0)) AS d
		     FROM (`+sequenceValuesSQL+`)
		    WHERE substr(v, 1, length(?3)) = ?3
		      AND substr(v, length(v) - length(?4) + 1) = ?4
		 ), numbers AS (
		   SELECT ltrim(d, '0') AS n FROM digits
		    WHERE d <> '' AND d NOT GLOB '*[^0-9]*' AND length(d) <= ?5
		 )
		 SELECT COALESCE(max(CAST(n AS INTEGER)), 0) FROM numbers WHERE length(n) <= ?6`,
		typ, property, text.Prefix, text.Suffix,
		store.MaxSequenceDigits, store.MaxSequenceSignificantDigits).Scan(&highest)
	return highest, err
}

//archplan:sink=write
func (c sequenceCounter) RenameProperty(ctx context.Context, typ, from, to string) error {
	if from == to {
		return nil
	}
	if _, err := c.q.ExecContext(ctx,
		`INSERT INTO sequence_counters (type, property, period, last)
		 SELECT type, ?3, period, last FROM sequence_counters WHERE type = ?1 AND property = ?2
		 ON CONFLICT (type, property, period) DO UPDATE SET last = max(last, excluded.last)`,
		typ, from, to); err != nil {
		return err
	}
	_, err := c.q.ExecContext(ctx,
		`DELETE FROM sequence_counters WHERE type = ?1 AND property = ?2`, typ, from)
	return err
}

//archplan:sink=write
func (c sequenceCounter) RenameType(ctx context.Context, from, to string, keep bool) error {
	if from == to {
		return nil
	}
	if _, err := c.q.ExecContext(ctx,
		`INSERT INTO sequence_counters (type, property, period, last)
		 SELECT ?2, property, period, last FROM sequence_counters WHERE type = ?1
		 ON CONFLICT (type, property, period) DO UPDATE SET last = max(last, excluded.last)`,
		from, to); err != nil {
		return err
	}
	if keep {
		return nil
	}
	_, err := c.q.ExecContext(ctx, `DELETE FROM sequence_counters WHERE type = ?1`, from)
	return err
}
