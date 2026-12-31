package pgstore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Sequences implements [store.SequenceProvider].
func (s *Store) Sequences() store.SequenceCounter { return sequenceCounter{db: s.db} }

// sequenceCounter keeps the counters in sequence_counters (migration 0064).
type sequenceCounter struct{ db DBTX }

func (c sequenceCounter) Last(ctx context.Context, key store.SequenceKey) (last int64, found bool, err error) {
	err = c.db.QueryRow(ctx,
		`SELECT last FROM sequence_counters WHERE type = $1 AND property = $2 AND period = $3`,
		key.Type, key.Property, key.Period).Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return last, err == nil, err
}

//archplan:sink=write
func (c sequenceCounter) Advance(ctx context.Context, key store.SequenceKey, n int64) error {
	_, err := c.db.Exec(ctx,
		`INSERT INTO sequence_counters (type, property, period, last) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (type, property, period)
		 DO UPDATE SET last = GREATEST(sequence_counters.last, EXCLUDED.last)`,
		key.Type, key.Property, key.Period, n)
	return err
}

func (c sequenceCounter) MarkedHolds(ctx context.Context, typ, property, value string) (bool, error) {
	var held bool
	err := c.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM marked_entities
		                 WHERE "row"->>'type' = $1 AND "row"->'properties'->>$2 = $3)`,
		typ, property, value).Scan(&held)
	return held, err
}

// Highest casts only a digit run of bounded length, inside a CASE, so a
// stored value of another form can never fail the cast.
func (c sequenceCounter) Highest(
	ctx context.Context, typ, property string, text store.SequenceText,
) (int64, error) {
	var highest int64
	err := c.db.QueryRow(ctx,
		`WITH vals AS (
		   SELECT properties->>$2 AS v FROM entities
		    WHERE type = $1 AND jsonb_typeof(properties->$2) = 'string'
		   UNION ALL
		   SELECT "row"->'properties'->>$2 FROM marked_entities
		    WHERE "row"->>'type' = $1 AND jsonb_typeof("row"->'properties'->$2) = 'string'
		 ), digits AS (
		   SELECT substr(v, length($3::text) + 1,
		                 greatest(length(v) - length($3::text) - length($4::text), 0)) AS d
		     FROM vals
		    WHERE starts_with(v, $3::text) AND right(v, length($4::text)) = $4::text
		 ), numbers AS (
		   SELECT CASE WHEN d ~ '^[0123456789]+$' AND length(d) <= $5 AND length(ltrim(d, '0')) <= $6
		               THEN d::bigint END AS n FROM digits
		 )
		 SELECT COALESCE(max(n), 0) FROM numbers`,
		typ, property, text.Prefix, text.Suffix,
		store.MaxSequenceDigits, store.MaxSequenceSignificantDigits).Scan(&highest)
	return highest, err
}

//archplan:sink=write
func (c sequenceCounter) RenameProperty(ctx context.Context, typ, from, to string) error {
	_, err := c.db.Exec(ctx,
		`WITH moved AS (
		   DELETE FROM sequence_counters WHERE type = $1 AND property = $2 AND $2 <> $3
		   RETURNING period, last
		 )
		 INSERT INTO sequence_counters (type, property, period, last)
		 SELECT $1, $3, period, last FROM moved
		 ON CONFLICT (type, property, period)
		 DO UPDATE SET last = GREATEST(sequence_counters.last, EXCLUDED.last)`,
		typ, from, to)
	return err
}

//archplan:sink=write
func (c sequenceCounter) RenameType(ctx context.Context, from, to string, keep bool) error {
	if from == to {
		return nil
	}
	if _, err := c.db.Exec(ctx,
		`INSERT INTO sequence_counters (type, property, period, last)
		 SELECT $2, property, period, last FROM sequence_counters WHERE type = $1
		 ON CONFLICT (type, property, period)
		 DO UPDATE SET last = GREATEST(sequence_counters.last, EXCLUDED.last)`,
		from, to); err != nil {
		return err
	}
	if keep {
		return nil
	}
	_, err := c.db.Exec(ctx, `DELETE FROM sequence_counters WHERE type = $1`, from)
	return err
}
