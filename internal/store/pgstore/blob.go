package pgstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
// An object's key is scoped to the database and the schema:
// "<scope id>/<schema>/sha256/<hex>.<gen>". The scope id is a random UUID
// each schema gets from migration 0054, so two databases that share a bucket
// and prefix never list or collect each other's objects. gen is random per
// upload and stored in object_gen; rows from before migration 0055 have no
// gen and a key without the suffix. Two rows in one schema with the same
// bytes usually share one object; no object is shared across schemas.
//
// A key is written once. A writer reuses a key only when a committed row
// names it, and otherwise uploads under a new gen. Once the collector has
// found a key that no row names, no row can name it again, so a delete that
// lands late, after a timeout or a killed session, removes only a dead key.
//
// Writer and collector serialize per hash on a transaction-level advisory
// lock keyed by schema and hash: the writer holds it shared while it picks
// or uploads the object and commits its row, the collector holds it
// exclusive while it checks for rows and deletes. Whichever goes second sees
// the other's work: the collector finds the row, or the writer finds no row
// to reuse and uploads a new key. Both check for rows in a statement after
// the lock, under read committed. The upload runs inside the writer's
// transaction, which holds a pool connection for the length of the upload.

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
	// List yields the keys under prefix, which ends in "/". A non-zero
	// before keeps only objects last modified earlier.
	List(ctx context.Context, prefix string, before time.Time) iter.Seq2[string, error]
	// DeleteMany removes the objects, many per request; a missing object
	// is not an error.
	DeleteMany(ctx context.Context, keys []string) error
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
	objectGenHex  = regexp.MustCompile(`^[0-9a-f]{32}$`)
	objectName    = regexp.MustCompile(`^[0-9a-f]{64}(\.[0-9a-f]{32})?$`)
	schemaKeySafe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	scopeIDSafe   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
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

// blobBinding carries the object store and the scope its keys use. The
// scope is resolved on first use, on the store's own handle, and kept once
// a lookup succeeds; a failed lookup is retried on the next call.
type blobBinding struct {
	store BlobStore
	mu    sync.Mutex
	scope objectScope
}

func (b *blobBinding) scopeFor(ctx context.Context, db rowQuerier) (objectScope, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.scope.schema != "" {
		return b.scope, nil
	}
	scope, err := blobScope(ctx, db)
	if err != nil {
		return objectScope{}, err
	}
	b.scope = scope
	return scope, nil
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// objectScope names where one schema's objects live: the schema, which
// also keys the object locks, and the schema's scope id.
type objectScope struct {
	schema string
	id     string
}

func (s objectScope) prefix() string { return s.id + "/" + s.schema + "/sha256/" }

// key returns the key of the object for sum and gen; an empty gen gives the
// key of a row written before migration 0055.
func (s objectScope) key(sum, gen string) string {
	if gen == "" {
		return s.prefix() + sum
	}
	return s.prefix() + sum + "." + gen
}

// newObjectGen returns a fresh random gen for an upload.
func newObjectGen() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// rowObjectKey returns the key a row names, refusing a hash or gen that is
// not in the form this package writes.
func (s objectScope) rowObjectKey(sum string, gen *string) (string, error) {
	if !sha256Hex.MatchString(sum) {
		return "", fmt.Errorf("pgstore: %q is not an object hash", sum)
	}
	if gen == nil {
		return s.key(sum, ""), nil
	}
	if !objectGenHex.MatchString(*gen) {
		return "", fmt.Errorf("pgstore: %q is not an object generation", *gen)
	}
	return s.key(sum, *gen), nil
}

// blobScope returns the scope of the schema that holds the attachments
// table this handle resolves. The schema is not current_schema(): a
// search_path with an empty schema first would give a prefix that differs
// from role to role.
func blobScope(ctx context.Context, db rowQuerier) (objectScope, error) {
	var schema string
	if err := db.QueryRow(ctx, `SELECT n.nspname FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.oid = 'attachments'::regclass`).Scan(&schema); err != nil {
		return objectScope{}, fmt.Errorf("pgstore: resolve schema for object keys: %w", err)
	}
	return schemaScope(ctx, db, schema)
}

// schemaScope reads schema's scope id.
func schemaScope(ctx context.Context, db rowQuerier, schema string) (objectScope, error) {
	if !schemaKeySafe.MatchString(schema) {
		return objectScope{}, fmt.Errorf("pgstore: schema %q cannot name object keys", schema)
	}
	scope := objectScope{schema: schema}
	if err := db.QueryRow(ctx, "SELECT id::text FROM "+
		pgx.Identifier{schema, "attachment_object_scope"}.Sanitize()).Scan(&scope.id); err != nil {
		return objectScope{}, fmt.Errorf("pgstore: read object scope id: %w", err)
	}
	if !scopeIDSafe.MatchString(scope.id) {
		return objectScope{}, fmt.Errorf("pgstore: %q is not an object scope id", scope.id)
	}
	return scope, nil
}

// objectLockArgs is the argument list of every per-object advisory lock
// call: $1 is [blobAdvisoryLockKey], $2 the schema, and sumExpr the SQL
// expression for the hash. Writer and collector must build the same key.
func objectLockArgs(sumExpr string) string {
	return `$1::int, hashtext($2::text || '/blob/' || ` + sumExpr + `)`
}

// lockObject takes the per-object advisory lock for sum in schema, shared
// for a writer and exclusive otherwise.
func lockObject(ctx context.Context, tx pgx.Tx, schema, sum string, shared bool) error {
	fn := "pg_advisory_xact_lock"
	if shared {
		fn = "pg_advisory_xact_lock_shared"
	}
	_, err := tx.Exec(ctx, `SELECT `+fn+`(`+objectLockArgs("$3::text")+`)`, blobAdvisoryLockKey, schema, sum)
	return err
}

// placeObject returns the gen of an object that holds data, for a row the
// caller is about to write in tx under the shared object lock. It reuses the
// newest row's object for sum when that object is there with the right size,
// and otherwise uploads under a new gen; it never writes a key that existed
// before. It reuses only under read committed, where the row check sees
// every commit made before the lock was granted.
func placeObject(
	ctx context.Context, tx pgx.Tx, b BlobStore, scope objectScope, sum string, data []byte,
) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
	defer cancel()
	if _, err := tx.Exec(ctx, `SET LOCAL idle_in_transaction_session_timeout = 0`); err != nil {
		return "", err
	}
	var gen *string
	err := tx.QueryRow(ctx, `SELECT object_gen FROM attachments WHERE object_sha256 = $1
		AND current_setting('transaction_isolation') = 'read committed'
		ORDER BY seq DESC LIMIT 1`, sum).Scan(&gen)
	switch {
	case err == nil:
		reused, reuse := reusableObject(ctx, b, scope, sum, gen, int64(len(data)))
		if reuse != nil {
			return "", reuse
		}
		if reused {
			return derefGen(gen), nil
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return "", err
	}
	fresh := newObjectGen()
	if err := b.Put(ctx, scope.key(sum, fresh), data); err != nil {
		return "", fmt.Errorf("pgstore: store attachment object: %w", err)
	}
	return fresh, nil
}

// reusableObject reports whether the object a row names for sum is there
// with size bytes.
func reusableObject(
	ctx context.Context, b BlobStore, scope objectScope, sum string, gen *string, size int64,
) (bool, error) {
	key, err := scope.rowObjectKey(sum, gen)
	if err != nil {
		return false, err
	}
	got, err := b.Size(ctx, key)
	switch {
	case err == nil:
		return got == size, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, fmt.Errorf("pgstore: check attachment object: %w", err)
	}
}

func derefGen(gen *string) string {
	if gen == nil {
		return ""
	}
	return *gen
}

// readObject reads and verifies the object a row names by sum and gen. The
// whole object is read before anything is returned, so a mismatch is never
// served.
func readObject(ctx context.Context, b *blobBinding, db DBTX, sum string, gen *string) ([]byte, error) {
	if b == nil {
		return nil, ErrObjectStorageNotConfigured
	}
	scope, err := b.scopeFor(ctx, db)
	if err != nil {
		return nil, err
	}
	key, err := scope.rowObjectKey(sum, gen)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
	defer cancel()
	data, err := b.store.Get(ctx, key, store.MaxAttachmentBytes)
	if err != nil {
		return nil, fmt.Errorf("pgstore: read attachment object: %w", err)
	}
	if store.HashAttachment(data) != sum {
		return nil, ErrObjectIntegrity
	}
	return data, nil
}

// parseObjectKey returns the object name a key under prefix carries: the
// hash, followed by "." and the gen for a key written since migration 0055.
// ok is false for any other key.
func parseObjectKey(prefix, key string) (name string, ok bool) {
	name, found := strings.CutPrefix(key, prefix)
	if !found || !objectName.MatchString(name) {
		return "", false
	}
	return name, true
}
