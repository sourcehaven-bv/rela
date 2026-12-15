package pgstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/bgloop"
)

// BlobMaintenance moves attachment bytes between the attachments table and
// object storage, and deletes objects no row names. It is the engine of
// `rela db blobs`. Every operation is per row and conditional on the row
// still holding what was read, so a run interrupted or racing live writes
// can be repeated; a row changed under it is skipped and counted.
type BlobMaintenance struct {
	db    DBTX
	blobs BlobCollector
}

// NewBlobMaintenance builds the engine over db, which must be a pool: moving
// bytes commits a reservation before each upload.
//
// Nil: db is rejected. blobs may be nil, and then only [BlobMaintenance.Status]
// works; the other methods return [ErrObjectStorageNotConfigured].
func NewBlobMaintenance(db DBTX, blobs BlobCollector) (*BlobMaintenance, error) {
	if db == nil {
		return nil, errors.New("pgstore: nil DBTX")
	}
	if _, ok := db.(pgx.Tx); ok {
		return nil, errors.New("pgstore: blob maintenance needs a pool, not a transaction")
	}
	return &BlobMaintenance{db: db, blobs: blobs}, nil
}

// WithBlobMaintenanceDSN opens a short-lived pool over dsn and runs fn with
// an engine on it. Entry point for the CLI, which keeps pgx out of its
// imports. blobs may be nil, as for [NewBlobMaintenance].
func WithBlobMaintenanceDSN(
	ctx context.Context, dsn string, blobs BlobCollector, fn func(*BlobMaintenance) error,
) error {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()
	m, err := NewBlobMaintenance(pool, blobs)
	if err != nil {
		return err
	}
	return fn(m)
}

// BlobStatus counts attachment rows and bytes by where the bytes live.
type BlobStatus struct {
	Schema      string
	DBRows      int64
	DBBytes     int64
	ObjectRows  int64
	ObjectBytes int64
}

// Status counts the schema's attachments by location. It reads no object.
func (m *BlobMaintenance) Status(ctx context.Context) (BlobStatus, error) {
	var st BlobStatus
	err := m.db.QueryRow(ctx, `
		SELECT current_schema(),
		       count(*) FILTER (WHERE bytes IS NOT NULL),
		       COALESCE(sum(octet_length(bytes)), 0),
		       count(*) FILTER (WHERE bytes IS NULL),
		       COALESCE(sum(object_size), 0)
		FROM attachments`).Scan(&st.Schema, &st.DBRows, &st.DBBytes, &st.ObjectRows, &st.ObjectBytes)
	return st, err
}

// BlobMoveResult reports one migration run.
type BlobMoveResult struct {
	Moved   int
	Skipped int
	Bytes   int64
}

// BlobProgress is called after each row a migration handles.
type BlobProgress func(done int, res BlobMoveResult)

type attachmentKey struct {
	entityID, property, fileName string
}

const blobBatch = 500

// MoveToObjects moves every row whose bytes are in the table to object
// storage. Each object is uploaded, then the row is flipped under the shared
// object lock after checking the object is still there, as a writer does.
func (m *BlobMaintenance) MoveToObjects(ctx context.Context, progress BlobProgress) (BlobMoveResult, error) {
	var res BlobMoveResult
	if m.blobs == nil {
		return res, ErrObjectStorageNotConfigured
	}
	scope, err := blobScope(ctx, m.db)
	if err != nil {
		return res, err
	}
	err = m.eachRow(ctx, `bytes IS NOT NULL`, func(k attachmentKey) error {
		moved, n, rowErr := m.rowToObject(ctx, scope, k)
		if rowErr != nil {
			return rowErr
		}
		res.count(moved, n)
		if progress != nil {
			progress(res.Moved+res.Skipped, res)
		}
		return nil
	})
	return res, err
}

func (m *BlobMaintenance) rowToObject(
	ctx context.Context, scope objectScope, k attachmentKey,
) (moved bool, size int64, err error) {
	var data []byte
	err = m.db.QueryRow(ctx, `SELECT bytes FROM attachments
		WHERE entity_id = $1 AND property = $2 AND file_name = $3 AND bytes IS NOT NULL`,
		k.entityID, k.property, k.fileName).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	sum := store.HashAttachment(data)
	gen, err := reserveObject(ctx, m.db, m.blobs, scope, sum, data)
	if err != nil {
		return false, 0, fmt.Errorf("pgstore: upload %s/%s/%s: %w", k.entityID, k.property, k.fileName, err)
	}
	tx, err := m.db.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	err = claimReservation(ctx, tx, sum, gen)
	if err != nil {
		return false, 0, err
	}
	tag, err := tx.Exec(ctx, `UPDATE attachments
		SET bytes = NULL, object_sha256 = $4, object_size = $5, object_gen = $6
		WHERE entity_id = $1 AND property = $2 AND file_name = $3 AND bytes IS NOT NULL AND sha256 = $4`,
		k.entityID, k.property, k.fileName, sum, int64(len(data)), gen)
	if err != nil {
		return false, 0, err
	}
	err = tx.Commit(ctx)
	if err != nil {
		return false, 0, err
	}
	return tag.RowsAffected() == 1, int64(len(data)), nil
}

// MoveToDatabase moves every row whose bytes are in object storage back into
// the table, verifying each object's hash first. Objects are left in place;
// [BlobMaintenance.CollectGarbage] deletes them once no row names them.
func (m *BlobMaintenance) MoveToDatabase(ctx context.Context, progress BlobProgress) (BlobMoveResult, error) {
	var res BlobMoveResult
	if m.blobs == nil {
		return res, ErrObjectStorageNotConfigured
	}
	binding := &blobBinding{store: m.blobs}
	err := m.eachRow(ctx, `bytes IS NULL`, func(k attachmentKey) error {
		moved, n, rowErr := m.rowToDatabase(ctx, binding, k)
		if rowErr != nil {
			return rowErr
		}
		res.count(moved, n)
		if progress != nil {
			progress(res.Moved+res.Skipped, res)
		}
		return nil
	})
	return res, err
}

func (m *BlobMaintenance) rowToDatabase(
	ctx context.Context, b *blobBinding, k attachmentKey,
) (moved bool, size int64, err error) {
	var sum string
	var gen *string
	err = m.db.QueryRow(ctx, `SELECT object_sha256, object_gen FROM attachments
		WHERE entity_id = $1 AND property = $2 AND file_name = $3 AND bytes IS NULL`,
		k.entityID, k.property, k.fileName).Scan(&sum, &gen)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	data, err := readObject(ctx, b, m.db, sum, gen)
	if err != nil {
		return false, 0, fmt.Errorf("pgstore: %s/%s/%s: %w", k.entityID, k.property, k.fileName, err)
	}
	tag, err := m.db.Exec(ctx, `UPDATE attachments
		SET bytes = $4, object_sha256 = NULL, object_size = NULL, object_gen = NULL
		WHERE entity_id = $1 AND property = $2 AND file_name = $3 AND object_sha256 = $5
		  AND object_gen IS NOT DISTINCT FROM $6`,
		k.entityID, k.property, k.fileName, data, sum, gen)
	if err != nil {
		return false, 0, err
	}
	return tag.RowsAffected() == 1, int64(len(data)), nil
}

func (r *BlobMoveResult) count(moved bool, n int64) {
	if moved {
		r.Moved++
		r.Bytes += n
		return
	}
	r.Skipped++
}

// eachRow calls fn for the key of every attachment matching where, in
// primary-key order, reading keys in batches and never bytes.
func (m *BlobMaintenance) eachRow(ctx context.Context, where string, fn func(attachmentKey) error) error {
	var last attachmentKey
	first := true
	for {
		keys, err := m.keyBatch(ctx, where, last, first)
		if err != nil {
			return err
		}
		for _, k := range keys {
			if err := fn(k); err != nil {
				return err
			}
		}
		if len(keys) < blobBatch {
			return nil
		}
		last, first = keys[len(keys)-1], false
	}
}

func (m *BlobMaintenance) keyBatch(
	ctx context.Context, where string, after attachmentKey, first bool,
) ([]attachmentKey, error) {
	rows, err := m.db.Query(ctx, `SELECT entity_id, property, file_name FROM attachments
		WHERE `+where+` AND ($4 OR (entity_id, property, file_name) > ($1, $2, $3))
		ORDER BY entity_id, property, file_name LIMIT `+strconv.Itoa(blobBatch),
		after.entityID, after.property, after.fileName, first)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (attachmentKey, error) {
		var k attachmentKey
		err := r.Scan(&k.entityID, &k.property, &k.fileName)
		return k, err
	})
}

// BlobGCOptions controls one garbage collection run.
type BlobGCOptions struct {
	// DryRun counts the objects that would be deleted without deleting them.
	DryRun bool
	// MinAge leaves objects last modified less than this long ago, by the
	// bucket's clock. Zero considers every object.
	MinAge time.Duration
}

// BlobGCResult reports one garbage collection run.
type BlobGCResult struct {
	// Scanned counts the keys old enough to consider.
	Scanned int
	Deleted int
	// Foreign counts keys under the schema's prefix that are not an object
	// key. They are left alone.
	Foreign int
	// Busy counts objects a writer held locked. They are left for the next
	// run.
	Busy int
}

// gcBatch is how many listed objects one collection transaction checks
// and deletes together.
const gcBatch = 100

// CollectGarbage deletes the schema's objects that no attachment row names,
// in batches. A batch finds the unreferenced listed objects, takes their
// exclusive object locks without waiting, checks them again under the locks
// and deletes the rest in one request before it commits. An unreferenced
// object a writer holds is skipped and counted as busy. A run first drops
// reservations older than reservationTTL. MinAge is a margin; names, locks
// and write-once keys are the guarantee (see blob.go).
func (m *BlobMaintenance) CollectGarbage(ctx context.Context, opts BlobGCOptions) (BlobGCResult, error) {
	var res BlobGCResult
	if m.blobs == nil {
		return res, ErrObjectStorageNotConfigured
	}
	if opts.MinAge < 0 {
		return res, errors.New("pgstore: garbage collection minimum age must not be negative")
	}
	scope, err := blobScope(ctx, m.db)
	if err != nil {
		return res, err
	}
	var before time.Time
	if opts.MinAge > 0 {
		before = time.Now().Add(-opts.MinAge)
	}
	if !opts.DryRun {
		_, err = m.db.Exec(ctx, `DELETE FROM attachment_object_reservations
			WHERE created_at < now() - make_interval(secs => $1)`, reservationTTL.Seconds())
		if err != nil {
			return res, fmt.Errorf("pgstore: reap object reservations: %w", err)
		}
	}
	prefix := scope.prefix()
	var names []string
	for key, err := range m.blobs.List(ctx, prefix, before) {
		if err != nil {
			return res, err
		}
		res.Scanned++
		name, ok := parseObjectKey(prefix, key)
		if !ok {
			res.Foreign++
			continue
		}
		names = append(names, name)
	}
	for batch := range slices.Chunk(names, gcBatch) {
		deleted, busy, err := m.collectBatch(ctx, scope, batch, opts.DryRun)
		if err != nil {
			return res, err
		}
		res.Deleted += deleted
		res.Busy += busy
	}
	return res, nil
}

// unreferencedNames selects the object names no row names. A name is the
// hash, or the hash, "." and the gen.
const unreferencedNames = `SELECT s FROM unnest($1::text[]) AS s
	WHERE NOT EXISTS (SELECT 1 FROM attachments WHERE object_sha256 = split_part(s, '.', 1)
		AND object_gen IS NOT DISTINCT FROM nullif(split_part(s, '.', 2), ''))
	AND NOT EXISTS (SELECT 1 FROM attachment_object_reservations WHERE object_sha256 = split_part(s, '.', 1)
		AND object_gen = split_part(s, '.', 2))`

// collectBatch deletes the objects of names that no row names and no writer
// holds. Each step is its own statement, so under read committed the check
// after the lock sees every row committed before the lock was granted.
func (m *BlobMaintenance) collectBatch(
	ctx context.Context, scope objectScope, names []string, dryRun bool,
) (deleted, busy int, err error) {
	candidates, err := collectStrings(ctx, m.db, unreferencedNames, names)
	if err != nil || len(candidates) == 0 {
		return 0, 0, err
	}
	tx, err := m.db.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	_, err = tx.Exec(ctx, `SET TRANSACTION ISOLATION LEVEL READ COMMITTED;
		SET LOCAL idle_in_transaction_session_timeout = 0; SET LOCAL statement_timeout = 0`)
	if err != nil {
		return 0, 0, err
	}
	locked, err := collectStrings(ctx, tx, `SELECT s FROM unnest($3::text[]) AS s
		WHERE pg_try_advisory_xact_lock(`+objectLockArgs("split_part(s, '.', 1)")+`)`,
		blobAdvisoryLockKey, scope.schema, candidates)
	if err != nil {
		return 0, 0, err
	}
	garbage, err := collectStrings(ctx, tx, unreferencedNames, locked)
	if err != nil {
		return 0, 0, err
	}
	busy = len(candidates) - len(locked)
	if len(garbage) == 0 || dryRun {
		return len(garbage), busy, tx.Commit(ctx)
	}
	keys := make([]string, len(garbage))
	for i, name := range garbage {
		keys[i] = scope.prefix() + name
	}
	dctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
	defer cancel()
	if err := m.blobs.DeleteMany(dctx, keys); err != nil {
		return 0, busy, fmt.Errorf("pgstore: delete objects: %w", err)
	}
	return len(garbage), busy, tx.Commit(ctx)
}

type stringQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func collectStrings(ctx context.Context, db stringQuerier, sql string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ObjectScopeID returns schema's scope id, the first segment of its object
// keys, read through db. It is empty when the schema has no scope table and
// so no objects.
func ObjectScopeID(ctx context.Context, db DBTX, schema string) (string, error) {
	if !schemaKeySafe.MatchString(schema) {
		return "", fmt.Errorf("pgstore: schema %q cannot name object keys", schema)
	}
	var hasScope bool
	if err := db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`,
		pgx.Identifier{schema, "attachment_object_scope"}.Sanitize()).Scan(&hasScope); err != nil {
		return "", fmt.Errorf("pgstore: look up object scope: %w", err)
	}
	if !hasScope {
		return "", nil
	}
	scope, err := schemaScope(ctx, db, schema)
	return scope.id, err
}

// EraseSchemaObjects deletes every object under the prefix of schema in
// scope scopeID, referenced or not. Tenant erasure calls it while it holds
// the tenant lock, before it drops the schema; it is safe to repeat.
func EraseSchemaObjects(ctx context.Context, blobs BlobCollector, scopeID, schema string) (int, error) {
	if !schemaKeySafe.MatchString(schema) {
		return 0, fmt.Errorf("pgstore: schema %q cannot name object keys", schema)
	}
	if !scopeIDSafe.MatchString(scopeID) {
		return 0, fmt.Errorf("pgstore: %q is not an object scope id", scopeID)
	}
	prefix := scopeID + "/" + schema + "/"
	var keys []string
	for key, err := range blobs.List(ctx, prefix, time.Time{}) {
		if err != nil {
			return 0, err
		}
		keys = append(keys, key)
	}
	if err := blobs.DeleteMany(ctx, keys); err != nil {
		return 0, fmt.Errorf("pgstore: erase objects: %w", err)
	}
	return len(keys), nil
}

// BlobSweep runs [BlobMaintenance.CollectGarbage] on a fixed interval, so the
// bytes of a deleted or replaced attachment leave the bucket within one
// interval plus the minimum age without an operator job. A failed run or a
// busy object waits for the next run. Several processes on one database may
// each run one: the object lock makes their runs safe together.
type BlobSweep struct {
	loop *bgloop.Loop
}

// NewBlobSweep builds, but does not start, a sweep over m that leaves
// objects younger than minAge.
//
// Nil: m is rejected. A non-positive interval or a negative minAge is
// rejected.
func NewBlobSweep(m *BlobMaintenance, interval, minAge time.Duration, log *slog.Logger) (*BlobSweep, error) {
	if m == nil {
		return nil, errors.New("pgstore: nil BlobMaintenance")
	}
	if interval <= 0 {
		return nil, errors.New("pgstore: blob sweep interval must be positive")
	}
	if minAge < 0 {
		return nil, errors.New("pgstore: blob sweep minimum age must not be negative")
	}
	if log == nil {
		log = slog.Default()
	}
	loop, err := bgloop.New(func(ctx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			res, err := m.CollectGarbage(ctx, BlobGCOptions{MinAge: minAge})
			if err != nil && ctx.Err() == nil {
				log.Warn("pgstore: attachment object sweep failed", "error", err)
				continue
			}
			if res.Deleted > 0 || res.Busy > 0 {
				log.Info("pgstore: deleted unreferenced attachment objects",
					"deleted", res.Deleted, "busy", res.Busy)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return &BlobSweep{loop: loop}, nil
}

// Start launches the sweep; only the first call does anything.
func (s *BlobSweep) Start() { s.loop.Start() }

// Stop ends the sweep and waits for a run in progress to finish.
func (s *BlobSweep) Stop() { s.loop.Stop() }
