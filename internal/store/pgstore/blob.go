package pgstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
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
// gen and a key without the suffix. Every upload has its own object, even
// for bytes another row already holds.
//
// A key is written once: every upload gets a new gen, and no writer ever
// reuses a key. A late delete, after a timeout or a killed session, can
// therefore remove only a key that no row names.
//
// A key is named by a row or by a reservation. A writer commits a
// reservation, uploads with no transaction open, then deletes the
// reservation and writes the row in one transaction. The collector deletes
// a listed key only when neither names it; the reservation is committed
// before the object exists, so the collector never lists a key without
// seeing its name. Reservations older than reservationTTL are reaped.
//
// A writer inside a [Store.Tx] cannot commit a reservation. It takes a
// transaction-level advisory lock keyed by schema and hash, shared, before
// it uploads, and holds it until the outer commit. The collector takes the
// same lock exclusive, without waiting, before it checks for names, and
// skips a key whose lock is held.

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

// blobTxIOTimeout bounds each object storage call of a write, a read or a
// delete batch. It must stay well below reservationTTL.
const blobTxIOTimeout = 2 * time.Minute

var (
	sha256Hex    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	objectGenHex = regexp.MustCompile(`^[0-9a-f]{32}$`)
	objectName   = regexp.MustCompile(`^[0-9a-f]{64}(\.[0-9a-f]{32})?$`) // sha256Hex, optionally "." objectGenHex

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

// reservationTTL is how long a reservation keeps its key from garbage
// collection. It bounds an upload with room to spare; a writer whose
// reservation was reaped fails instead of committing its row.
const reservationTTL = time.Hour

// errReservationLost reports an upload that outlived its reservation.
var errReservationLost = errors.New("pgstore: attachment upload took longer than its reservation; retry")

// putObject uploads data under a new gen and returns the gen.
func putObject(ctx context.Context, b BlobStore, scope objectScope, sum string, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
	defer cancel()
	gen := newObjectGen()
	if err := b.Put(ctx, scope.key(sum, gen), data); err != nil {
		return "", fmt.Errorf("pgstore: store attachment object: %w", err)
	}
	return gen, nil
}

// reserveObject commits a reservation for a new key, then uploads data to
// it with no transaction open. The reservation names the key until
// claimReservation turns it into a row.
func reserveObject(
	ctx context.Context, db DBTX, b BlobStore, scope objectScope, sum string, data []byte,
) (string, error) {
	gen := newObjectGen()
	if _, err := db.Exec(ctx, `INSERT INTO attachment_object_reservations (object_sha256, object_gen)
		VALUES ($1, $2)`, sum, gen); err != nil {
		return "", fmt.Errorf("pgstore: reserve attachment object: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, blobTxIOTimeout)
	defer cancel()
	if err := b.Put(ctx, scope.key(sum, gen), data); err != nil {
		return "", fmt.Errorf("pgstore: store attachment object: %w", err)
	}
	return gen, nil
}

// claimReservation removes the reservation for sum and gen in tx, which
// also writes the row that names the key, so the collector always sees one
// of the two.
func claimReservation(ctx context.Context, tx pgx.Tx, sum, gen string) error {
	tag, err := tx.Exec(ctx, `DELETE FROM attachment_object_reservations
		WHERE object_sha256 = $1 AND object_gen = $2`, sum, gen)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errReservationLost
	}
	return nil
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
