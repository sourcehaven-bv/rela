package pgstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

// NewBlobMaintenance builds the engine over db.
//
// Nil: db is rejected. blobs may be nil, and then only [BlobMaintenance.Status]
// works; the other methods return [ErrObjectStorageNotConfigured].
func NewBlobMaintenance(db DBTX, blobs BlobCollector) (*BlobMaintenance, error) {
	if db == nil {
		return nil, errors.New("pgstore: nil DBTX")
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
	key := scope.key(sum)
	err = ensureObject(ctx, m.blobs, key, data)
	if err != nil {
		return false, 0, fmt.Errorf("pgstore: upload %s/%s/%s: %w", k.entityID, k.property, k.fileName, err)
	}
	tx, err := m.db.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	err = lockObject(ctx, tx, scope.schema, sum, true)
	if err != nil {
		return false, 0, err
	}
	err = ensureObject(ctx, m.blobs, key, data)
	if err != nil {
		return false, 0, err
	}
	tag, err := tx.Exec(ctx, `UPDATE attachments
		SET bytes = NULL, object_sha256 = $4, object_size = $5
		WHERE entity_id = $1 AND property = $2 AND file_name = $3 AND bytes IS NOT NULL AND sha256 = $4`,
		k.entityID, k.property, k.fileName, sum, int64(len(data)))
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
	err = m.db.QueryRow(ctx, `SELECT object_sha256 FROM attachments
		WHERE entity_id = $1 AND property = $2 AND file_name = $3 AND bytes IS NULL`,
		k.entityID, k.property, k.fileName).Scan(&sum)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	data, err := readObject(ctx, b, m.db, sum)
	if err != nil {
		return false, 0, fmt.Errorf("pgstore: %s/%s/%s: %w", k.entityID, k.property, k.fileName, err)
	}
	tag, err := m.db.Exec(ctx, `UPDATE attachments
		SET bytes = $4, object_sha256 = NULL, object_size = NULL
		WHERE entity_id = $1 AND property = $2 AND file_name = $3 AND object_sha256 = $5`,
		k.entityID, k.property, k.fileName, data, sum)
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

// BlobGCResult reports one garbage collection run.
type BlobGCResult struct {
	Scanned int
	Deleted int
	// Foreign counts keys under the schema's prefix that are not an object
	// key. They are left alone.
	Foreign int
}

// CollectGarbage deletes the schema's objects that no attachment row names.
// With dryRun it only counts them. Each object is checked and deleted under
// the exclusive object lock, so a concurrent writer either commits first and
// keeps the object, or finds it gone and uploads it again.
func (m *BlobMaintenance) CollectGarbage(ctx context.Context, dryRun bool) (BlobGCResult, error) {
	var res BlobGCResult
	if m.blobs == nil {
		return res, ErrObjectStorageNotConfigured
	}
	scope, err := blobScope(ctx, m.db)
	if err != nil {
		return res, err
	}
	prefix := scope.prefix()
	var sums []string
	for key, err := range m.blobs.List(ctx, prefix) {
		if err != nil {
			return res, err
		}
		res.Scanned++
		sum, ok := parseObjectKey(prefix, key)
		if !ok {
			res.Foreign++
			continue
		}
		sums = append(sums, sum)
	}
	for _, sum := range sums {
		deleted, err := m.collectOne(ctx, scope, sum, dryRun)
		if err != nil {
			return res, err
		}
		if deleted {
			res.Deleted++
		}
	}
	return res, nil
}

func (m *BlobMaintenance) collectOne(ctx context.Context, scope objectScope, sum string, dryRun bool) (bool, error) {
	tx, err := m.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	if err := lockObject(ctx, tx, scope.schema, sum, false); err != nil {
		return false, err
	}
	var used bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM attachments WHERE object_sha256 = $1)`, sum).Scan(&used); err != nil {
		return false, err
	}
	if used {
		return false, nil
	}
	if !dryRun {
		dctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
		defer cancel()
		if err := m.blobs.Delete(dctx, scope.key(sum)); err != nil {
			return false, fmt.Errorf("pgstore: delete object: %w", err)
		}
	}
	return true, tx.Commit(ctx)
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
	for key, err := range blobs.List(ctx, prefix) {
		if err != nil {
			return 0, err
		}
		keys = append(keys, key)
	}
	for i, key := range keys {
		if err := blobs.Delete(ctx, key); err != nil {
			return i, fmt.Errorf("pgstore: erase object: %w", err)
		}
	}
	return len(keys), nil
}

// BlobSweep runs [BlobMaintenance.CollectGarbage] on a fixed interval, so the
// bytes of a deleted or replaced attachment leave the bucket within one
// interval without an operator job. Several processes on one database may
// each run one: the object lock makes their runs safe together.
type BlobSweep struct {
	loop *bgloop.Loop
}

// NewBlobSweep builds, but does not start, a sweep over m.
//
// Nil: m is rejected. A non-positive interval is rejected.
func NewBlobSweep(m *BlobMaintenance, interval time.Duration, log *slog.Logger) (*BlobSweep, error) {
	if m == nil {
		return nil, errors.New("pgstore: nil BlobMaintenance")
	}
	if interval <= 0 {
		return nil, errors.New("pgstore: blob sweep interval must be positive")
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
			res, err := m.CollectGarbage(ctx, false)
			if err != nil && ctx.Err() == nil {
				log.Warn("pgstore: attachment object sweep failed", "error", err)
				continue
			}
			if res.Deleted > 0 {
				log.Info("pgstore: deleted unreferenced attachment objects", "deleted", res.Deleted)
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
