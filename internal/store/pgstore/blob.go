package pgstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Attachment bytes live in the attachments row (bytes set) or in an object
// store (bytes NULL, object_sha256 and object_size set). The row is the
// source of truth for which files exist, so deletes, renames and purges touch
// rows only and leave objects to [BlobMaintenance.CollectGarbage].
//
// An object's key is content-addressed and scoped to the schema:
// "<schema>/sha256/<hex>". Two rows in one schema with the same bytes share
// one object; no object is shared across schemas, so one tenant's garbage
// collection never reads another tenant's rows.
//
// Writer and collector serialize per object on a transaction-level advisory
// lock keyed by schema and hash: the writer holds it shared while it checks
// the object exists and commits its row, the collector holds it exclusive
// while it checks for rows and deletes. Whichever goes second sees the
// other's work: the collector finds the row, or the writer finds the object
// gone and uploads it again.

// BlobStore is the object storage pgstore writes attachment bytes to. Keys
// are relative paths of letters, digits, '.', '_', '-' and '/'.
type BlobStore interface {
	// Put stores data under key, replacing any object there.
	Put(ctx context.Context, key string, data []byte) error
	// Get reads the whole object. It fails when the object is larger than
	// limit, and with an error wrapping [fs.ErrNotExist] when none exists.
	Get(ctx context.Context, key string, limit int64) ([]byte, error)
	// Size returns the object's size, or an error wrapping [fs.ErrNotExist].
	Size(ctx context.Context, key string) (int64, error)
}

// BlobCollector adds what garbage collection and tenant erasure need.
type BlobCollector interface {
	BlobStore
	// List yields the keys under prefix, which ends in "/".
	List(ctx context.Context, prefix string) iter.Seq2[string, error]
	// Delete removes the object; a missing object is not an error.
	Delete(ctx context.Context, key string) error
}

// ErrObjectStorageNotConfigured reports an attachment row that names an
// object on a store that has no object storage.
var ErrObjectStorageNotConfigured = errors.New(
	"pgstore: attachment bytes are in object storage, but none is configured (set RELA_S3_BUCKET)")

// ErrObjectIntegrity reports an object whose bytes do not match the hash its
// row records. The bytes are never returned.
var ErrObjectIntegrity = errors.New("pgstore: attachment object does not match its recorded SHA-256")

// blobAdvisoryLockKey namespaces the per-object advisory locks ("RLBL"),
// apart from writeAdvisoryLockKey and keyedLockClassKey.
const blobAdvisoryLockKey int32 = 0x524c_424c

// blobTxIOTimeout bounds the object storage calls made while a transaction
// is open: the existence check and the rare re-upload after a collector won
// the race. They run inside the transaction because the lock protocol needs
// them there.
const blobTxIOTimeout = 2 * time.Minute

var (
	sha256Hex     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	schemaKeySafe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
)

// WithBlobStore makes the store write new attachment bytes to b instead of
// the attachments table. Rows already in the table stay readable. Without it,
// a row that names an object fails to read with
// [ErrObjectStorageNotConfigured].
//
// An attachment written inside a [Store.Tx] callback uploads while the
// transaction holds the write lock. No caller does that on this backend
// today; a bulk import that does stalls other writers for the upload.
func WithBlobStore(b BlobStore) Option {
	return func(s *Store) {
		if b != nil {
			s.blobs = &blobBinding{store: b}
		}
	}
}

// blobBinding carries the object store and the schema its keys use. The
// schema is resolved on first use, on the store's own handle, and kept once
// a lookup succeeds; a failed lookup is retried on the next call.
type blobBinding struct {
	store  BlobStore
	mu     sync.Mutex
	schema string
}

func (b *blobBinding) schemaFor(ctx context.Context, db DBTX) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.schema != "" {
		return b.schema, nil
	}
	schema, err := blobSchema(ctx, db)
	if err != nil {
		return "", err
	}
	b.schema = schema
	return schema, nil
}

// blobSchema returns the schema that holds the attachments table this
// handle resolves, which is what scopes object keys and locks. It is not
// current_schema(): a search_path with an empty schema first would give a
// prefix that differs from role to role.
func blobSchema(ctx context.Context, db DBTX) (string, error) {
	var schema string
	if err := db.QueryRow(ctx, `SELECT n.nspname FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.oid = 'attachments'::regclass`).Scan(&schema); err != nil {
		return "", fmt.Errorf("pgstore: resolve schema for object keys: %w", err)
	}
	if !schemaKeySafe.MatchString(schema) {
		return "", fmt.Errorf("pgstore: schema %q cannot name object keys", schema)
	}
	return schema, nil
}

func objectPrefix(schema string) string { return schema + "/sha256/" }

func objectKey(schema, sum string) string { return objectPrefix(schema) + sum }

// lockObject takes the per-object advisory lock for sum in schema, shared
// for a writer and exclusive for the collector.
func lockObject(ctx context.Context, tx pgx.Tx, schema, sum string, shared bool) error {
	fn := "pg_advisory_xact_lock"
	if shared {
		fn = "pg_advisory_xact_lock_shared"
	}
	_, err := tx.Exec(ctx,
		`SELECT `+fn+`($1::int, hashtext($3::text || '/blob/' || $2::text))`,
		blobAdvisoryLockKey, sum, schema)
	return err
}

// ensureObject makes sure key holds data, uploading it again when it is
// missing or has the wrong size. Called under the shared object lock.
func ensureObject(ctx context.Context, b BlobStore, key string, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
	defer cancel()
	size, err := b.Size(ctx, key)
	switch {
	case err == nil && size == int64(len(data)):
		return nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("pgstore: check attachment object: %w", err)
	}
	if err := b.Put(ctx, key, data); err != nil {
		return fmt.Errorf("pgstore: store attachment object: %w", err)
	}
	return nil
}

// readObject reads and verifies the object for sum. The whole object is
// read before anything is returned, so a mismatch is never served.
func readObject(ctx context.Context, b *blobBinding, db DBTX, sum string) ([]byte, error) {
	if b == nil {
		return nil, ErrObjectStorageNotConfigured
	}
	schema, err := b.schemaFor(ctx, db)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
	defer cancel()
	data, err := b.store.Get(ctx, objectKey(schema, sum), store.MaxAttachmentBytes)
	if err != nil {
		return nil, fmt.Errorf("pgstore: read attachment object: %w", err)
	}
	if store.HashAttachment(data) != sum {
		return nil, ErrObjectIntegrity
	}
	return data, nil
}

// parseObjectKey returns the hash a key under prefix names. ok is false for
// any key that is not exactly prefix followed by a SHA-256 in hex.
func parseObjectKey(prefix, key string) (sum string, ok bool) {
	sum, found := strings.CutPrefix(key, prefix)
	if !found || !sha256Hex.MatchString(sum) {
		return "", false
	}
	return sum, true
}
