package pgstore_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// fakeBlobs is an in-memory pgstore.BlobCollector. afterPut, when set, runs
// after every Put with the key. Every object is stamped with the time it was
// written; backdate moves a stamp.
type fakeBlobs struct {
	mu          sync.Mutex
	objects     map[string][]byte
	modified    map[string]time.Time
	puts        int
	putKeys     []string
	deleteCalls int
	afterPut    func(key string)
	// failDelete, when set, makes DeleteMany remove only the first key and
	// return it.
	failDelete error
	// delayDelete makes DeleteMany time out without deleting; the keys are
	// kept in pending until landLateDeletes removes them.
	delayDelete bool
	pending     []string
}

func newFakeBlobs() *fakeBlobs {
	return &fakeBlobs{objects: map[string][]byte{}, modified: map[string]time.Time{}}
}

func (f *fakeBlobs) Put(_ context.Context, key string, data []byte) error {
	f.mu.Lock()
	f.objects[key] = bytes.Clone(data)
	f.modified[key] = time.Now()
	f.puts++
	f.putKeys = append(f.putKeys, key)
	hook := f.afterPut
	f.mu.Unlock()
	if hook != nil {
		hook(key)
	}
	return nil
}

func (f *fakeBlobs) Get(_ context.Context, key string, limit int64) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return nil, fmt.Errorf("fake: %s: %w", key, fs.ErrNotExist)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("fake: %s too large", key)
	}
	return bytes.Clone(data), nil
}

func (f *fakeBlobs) Size(_ context.Context, key string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return 0, fmt.Errorf("fake: %s: %w", key, fs.ErrNotExist)
	}
	return int64(len(data)), nil
}

func (f *fakeBlobs) List(_ context.Context, prefix string, before time.Time) iter.Seq2[string, error] {
	f.mu.Lock()
	var keys []string
	for _, k := range slices.Sorted(maps.Keys(f.objects)) {
		if before.IsZero() || f.modified[k].Before(before) {
			keys = append(keys, k)
		}
	}
	f.mu.Unlock()
	return func(yield func(string, error) bool) {
		for _, k := range keys {
			if strings.HasPrefix(k, prefix) && !yield(k, nil) {
				return
			}
		}
	}
}

func (f *fakeBlobs) DeleteMany(_ context.Context, keys []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls++
	if f.delayDelete {
		f.pending = append(f.pending, keys...)
		return context.DeadlineExceeded
	}
	if f.failDelete != nil {
		keys = keys[:min(1, len(keys))]
	}
	for _, key := range keys {
		delete(f.objects, key)
		delete(f.modified, key)
	}
	return f.failDelete
}

// landLateDeletes carries out the deletes DeleteMany held back.
func (f *fakeBlobs) landLateDeletes() {
	f.mu.Lock()
	pending := f.pending
	f.pending = nil
	f.mu.Unlock()
	for _, key := range pending {
		f.delete(key)
	}
}

// keysWith returns the keys that start with prefix.
func (f *fakeBlobs) keysWith(prefix string) []string {
	var out []string
	for _, k := range f.keys() {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out
}

func (f *fakeBlobs) delete(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
	delete(f.modified, key)
}

func (f *fakeBlobs) backdate(key string, age time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modified[key] = time.Now().Add(-age)
}

func (f *fakeBlobs) deletes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deleteCalls
}

func (f *fakeBlobs) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.objects))
}

func (f *fakeBlobs) set(key string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = data
	f.modified[key] = time.Now()
}

func blobStoreOn(t *testing.T, pool *pgxpool.Pool, blobs *fakeBlobs) *pgstore.Store {
	t.Helper()
	var opts []pgstore.Option
	if blobs != nil {
		opts = append(opts, pgstore.WithBlobStore(blobs))
	}
	s, err := pgstore.New(pool, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func currentSchema(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var schema string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT current_schema()`).Scan(&schema))
	return schema
}

// scopePrefix returns the object key prefix of the pool's schema.
func scopePrefix(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	schema := currentSchema(t, pool)
	id, err := pgstore.ObjectScopeID(t.Context(), pool, schema)
	require.NoError(t, err)
	require.NotEmpty(t, id)
	return id + "/" + schema + "/sha256/"
}

// rowKey returns the object key the attachment row names.
func rowKey(t *testing.T, pool *pgxpool.Pool, id, name string) string {
	t.Helper()
	var sum string
	var gen *string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT object_sha256, object_gen FROM attachments
		WHERE entity_id = $1 AND file_name = $2`, id, name).Scan(&sum, &gen))
	key := scopePrefix(t, pool) + sum
	if gen != nil {
		key += "." + *gen
	}
	return key
}

func readAll(t *testing.T, s store.Store, id, name string) []byte {
	t.Helper()
	rc, err := s.ReadFamilyAttachment(t.Context(), id, "file", name)
	require.NoError(t, err)
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(rc)
	require.NoError(t, err)
	return data
}

// TestConformanceAttachmentsInObjectStorage runs the shared attachment
// contract with every byte in object storage.
func TestConformanceAttachmentsInObjectStorage(t *testing.T) {
	storetest.RunAttachmentTests(t, func(t *testing.T) store.Store {
		t.Helper()
		return blobStoreOn(t, newScopedPool(t), newFakeBlobs())
	})
}

func TestObjectStorageRoundTrip(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-2", "ticket")))

	payload := []byte("hello object storage")
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", bytes.NewReader(payload)))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-2", "file", "b.txt", bytes.NewReader(payload)))

	sum := store.HashAttachment(payload)
	key := rowKey(t, pool, "E-1", "a.txt")
	require.Regexp(t, `^`+regexp.QuoteMeta(scopePrefix(t, pool)+sum)+`\.[0-9a-f]{32}$`, key)
	other := rowKey(t, pool, "E-2", "b.txt")
	require.NotEqual(t, key, other, "every upload has its own key")
	require.ElementsMatch(t, []string{key, other}, blobs.keys())

	var inRow int
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT count(*) FROM attachments WHERE bytes IS NOT NULL`).Scan(&inRow))
	require.Zero(t, inRow)

	require.Equal(t, payload, readAll(t, s, "E-1", "a.txt"))
	require.Equal(t, payload, readAll(t, s, "E-2", "b.txt"))
	infos, err := s.ListFamilyAttachments(ctx, "E-1")
	require.NoError(t, err)
	require.Len(t, infos, 1)
	require.Equal(t, int64(len(payload)), infos[0].Size)
	require.Equal(t, sum, infos[0].SHA256)
}

func TestObjectRowWithoutObjectStorage(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	withBlobs := blobStoreOn(t, pool, newFakeBlobs())
	require.NoError(t, withBlobs.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, withBlobs.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("x")))

	plain := blobStoreOn(t, pool, nil)
	_, err := plain.ReadFamilyAttachment(ctx, "E-1", "file", "a.txt")
	require.ErrorIs(t, err, pgstore.ErrObjectStorageNotConfigured)
}

func TestObjectIntegrityMismatchIsNotServed(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("original")))

	key := blobs.keys()[0]
	blobs.set(key, []byte("tampered"))
	rc, err := s.ReadFamilyAttachment(ctx, "E-1", "file", "a.txt")
	require.ErrorIs(t, err, pgstore.ErrObjectIntegrity)
	require.Nil(t, rc)
}

// TestWriterNeverRewritesAKey stores the same bytes again after their
// object went missing: the writer uploads under a new key and never writes
// an old one.
func TestWriterNeverRewritesAKey(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("survivor")))
	first := rowKey(t, pool, "E-1", "a.txt")
	blobs.delete(first)

	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("survivor")))
	second := rowKey(t, pool, "E-1", "a.txt")
	require.NotEqual(t, first, second)
	require.Equal(t, []string{first, second}, blobs.putKeys, "each key is written once")
	require.Equal(t, []byte("survivor"), readAll(t, s, "E-1", "a.txt"))
}

// TestReservationNamesKeyDuringUpload runs garbage collection while an
// upload is in flight: the reserved key stays, and the reservation is gone
// once the row is written.
func TestReservationNamesKeyDuringUpload(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	var gcErr error
	var gc pgstore.BlobGCResult
	blobs.afterPut = func(string) { gc, gcErr = m.CollectGarbage(ctx, pgstore.BlobGCOptions{}) }
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("busy")))
	require.NoError(t, gcErr)
	require.Equal(t, pgstore.BlobGCResult{Scanned: 1}, gc, "a reserved key is not garbage")
	require.Equal(t, []byte("busy"), readAll(t, s, "E-1", "a.txt"))
	var left int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM attachment_object_reservations`).Scan(&left))
	require.Zero(t, left)
}

// TestExpiredReservationFailsTheWrite lets an upload outlive its
// reservation: garbage collection reaps it and deletes the object, and the
// writer fails instead of committing a row that names a missing object.
func TestExpiredReservationFailsTheWrite(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	var gcErr error
	blobs.afterPut = func(string) {
		if _, gcErr = pool.Exec(ctx, `UPDATE attachment_object_reservations
			SET created_at = now() - interval '2 hours'`); gcErr != nil {
			return
		}
		_, gcErr = m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	}
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	err = s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("slow"))
	require.ErrorContains(t, err, "reservation")
	require.NoError(t, gcErr)
	require.Empty(t, blobs.keys())
	_, err = s.ReadFamilyAttachment(ctx, "E-1", "file", "a.txt")
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestConcurrentLateDeleteRemovesOnlyDeadKeys plays a delete request that
// times out and is carried out after the collector released its locks,
// while a writer stores the same bytes in between.
func TestConcurrentLateDeleteRemovesOnlyDeadKeys(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "old.txt", strings.NewReader("same")))
	dead := rowKey(t, pool, "E-1", "old.txt")
	require.NoError(t, s.DeleteFamilyAttachment(ctx, "E-1", "file", "old.txt"))

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	blobs.delayDelete = true
	_, err = m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Contains(t, blobs.keys(), dead, "the delete has not landed yet")

	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "new.txt", strings.NewReader("same")))
	require.NotEqual(t, dead, rowKey(t, pool, "E-1", "new.txt"), "a key the collector judged dead is not reused")
	blobs.landLateDeletes()
	require.Equal(t, []byte("same"), readAll(t, s, "E-1", "new.txt"))
}

// TestCollectGarbageJudgesEachKey keeps exactly the keys rows name, per gen,
// and leaves keys in no form this package writes.
func TestCollectGarbageJudgesEachKey(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	prefix := scopePrefix(t, pool)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("data")))
	live := rowKey(t, pool, "E-1", "a.txt")
	sum := store.HashAttachment([]byte("data"))
	deadGen := prefix + sum + "." + strings.Repeat("0", 32)
	legacy := prefix + sum
	foreign := []string{prefix + sum + ".", prefix + sum + "." + strings.Repeat("A", 32),
		prefix + sum + "." + strings.Repeat("0", 32) + ".x"}
	for _, k := range append([]string{deadGen, legacy}, foreign...) {
		blobs.set(k, []byte("data"))
	}

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	res, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, pgstore.BlobGCResult{Scanned: 6, Deleted: 2, Foreign: 3}, res)
	require.ElementsMatch(t, append([]string{live}, foreign...), blobs.keys())

	_, err = pool.Exec(ctx, `UPDATE attachments SET object_gen = NULL`)
	require.NoError(t, err)
	blobs.set(legacy, []byte("data"))
	require.Equal(t, legacy, rowKey(t, pool, "E-1", "a.txt"))
	res, err = m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, 1, res.Deleted)
	require.ElementsMatch(t, append([]string{legacy}, foreign...), blobs.keys())
	require.Equal(t, []byte("data"), readAll(t, s, "E-1", "a.txt"), "a row without a gen reads the legacy key")
}

// TestOlderBinaryWritesClearObjectGen runs the upserts of a binary that
// predates object_gen against a row that has one.
func TestOlderBinaryWritesClearObjectGen(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("one")))
	two := store.HashAttachment([]byte("two"))

	_, err := pool.Exec(ctx, `INSERT INTO attachments
		(entity_id, property, file_name, bytes, object_sha256, object_size, updated_at)
		VALUES ('E-1', 'file', 'a.txt', NULL, $1, 3, now())
		ON CONFLICT (entity_id, property, file_name)
		DO UPDATE SET bytes = NULL, object_sha256 = excluded.object_sha256,
		             object_size = excluded.object_size, updated_at = now()`, two)
	require.NoError(t, err)
	require.Equal(t, scopePrefix(t, pool)+two, rowKey(t, pool, "E-1", "a.txt"))

	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("two")))
	withGen := rowKey(t, pool, "E-1", "a.txt")
	_, err = pool.Exec(ctx, `UPDATE attachments SET bytes = NULL, object_sha256 = $1, object_size = 3,
		updated_at = now()`, two)
	require.NoError(t, err)
	require.Equal(t, withGen, rowKey(t, pool, "E-1", "a.txt"), "the same bytes keep the row's gen")

	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("one")))
	_, err = pool.Exec(ctx, `INSERT INTO attachments (entity_id, property, file_name, bytes, updated_at)
		VALUES ('E-1', 'file', 'a.txt', 'x', now())
		ON CONFLICT (entity_id, property, file_name)
		DO UPDATE SET bytes = excluded.bytes, object_sha256 = NULL, object_size = NULL, updated_at = now()`)
	require.NoError(t, err, "the check constraint accepts the row once the trigger cleared object_gen")

	_, err = pool.Exec(ctx, `UPDATE attachments SET bytes = NULL, object_sha256 = $1, object_size = 3,
		object_gen = 'not-a-gen'`, two)
	require.ErrorContains(t, err, "attachments_object_gen")
}

func TestBlobMigrationBothWays(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	plain := blobStoreOn(t, pool, nil)
	require.NoError(t, plain.CreateEntity(ctx, entity.New("E-1", "ticket")))
	files := map[string]string{"a.txt": "alpha", "b.txt": "beta", "c.txt": "alpha"}
	for name, body := range files {
		require.NoError(t, plain.AttachFamilyFile(ctx, "E-1", "file", name, strings.NewReader(body)))
	}
	blobs := newFakeBlobs()
	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)

	res, err := m.MoveToObjects(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 3, res.Moved)
	require.ElementsMatch(t, []string{
		rowKey(t, pool, "E-1", "a.txt"), rowKey(t, pool, "E-1", "b.txt"), rowKey(t, pool, "E-1", "c.txt"),
	}, blobs.keys(), "every moved file has its own object")
	st, err := m.Status(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(0), st.DBRows)
	require.Equal(t, int64(3), st.ObjectRows)

	again, err := m.MoveToObjects(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, pgstore.BlobMoveResult{}, again, "a rerun finds nothing to move")

	withBlobs := blobStoreOn(t, pool, blobs)
	for name, body := range files {
		require.Equal(t, []byte(body), readAll(t, withBlobs, "E-1", name))
	}

	back, err := m.MoveToDatabase(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 3, back.Moved)
	for name, body := range files {
		require.Equal(t, []byte(body), readAll(t, plain, "E-1", name))
	}

	gc, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, 3, gc.Deleted)
	require.Empty(t, blobs.keys())
}

func TestMoveToDatabaseRefusesTamperedObject(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("original")))
	blobs.set(blobs.keys()[0], []byte("tampered"))

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	_, err = m.MoveToDatabase(ctx, nil)
	require.ErrorIs(t, err, pgstore.ErrObjectIntegrity)
	st, err := m.Status(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(1), st.ObjectRows, "the row still names the object")
}

func TestCollectGarbageKeepsReferencedAndForeignObjects(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	prefix := scopePrefix(t, pool)
	scopeID, rest, _ := strings.Cut(prefix, "/")
	schema, _, _ := strings.Cut(rest, "/")
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "keep.txt", strings.NewReader("keep")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "drop.txt", strings.NewReader("drop")))
	require.NoError(t, s.DeleteFamilyAttachment(ctx, "E-1", "file", "drop.txt"))

	otherTenant := scopeID + "/" + schema + "x/sha256/" + store.HashAttachment([]byte("other"))
	otherDatabase := otherScope + "/" + schema + "/sha256/" + store.HashAttachment([]byte("other"))
	foreign := prefix + "not-a-hash"
	blobs.set(otherTenant, []byte("other"))
	blobs.set(otherDatabase, []byte("other"))
	blobs.set(foreign, []byte("?"))

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	dry, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{DryRun: true})
	require.NoError(t, err)
	require.Equal(t, 1, dry.Deleted)
	require.Len(t, blobs.keys(), 5, "a dry run deletes nothing")

	res, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, pgstore.BlobGCResult{Scanned: 3, Deleted: 1, Foreign: 1}, res)
	require.ElementsMatch(t, []string{
		rowKey(t, pool, "E-1", "keep.txt"), otherTenant, otherDatabase, foreign,
	}, blobs.keys(), "another schema's and another database's objects are never collected")
	require.Equal(t, []byte("keep"), readAll(t, s, "E-1", "keep.txt"))
}

// otherScope is the scope id of another database sharing the bucket.
const otherScope = "00000000-0000-4000-8000-000000000000"

func TestEraseSchemaObjects(t *testing.T) {
	ctx := context.Background()
	blobs := newFakeBlobs()
	const scope = "11111111-1111-4111-8111-111111111111"
	blobs.set(scope+"/acme/sha256/"+store.HashAttachment([]byte("a")), []byte("a"))
	blobs.set(scope+"/acme/sha256/junk", []byte("j"))
	keep := []string{
		scope + "/acme_eu/sha256/" + store.HashAttachment([]byte("b")),
		otherScope + "/acme/sha256/" + store.HashAttachment([]byte("c")),
	}
	for _, k := range keep {
		blobs.set(k, []byte("k"))
	}

	n, err := pgstore.EraseSchemaObjects(ctx, blobs, scope, "acme")
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.ElementsMatch(t, keep, blobs.keys(), "another schema's and another database's objects stay")

	_, err = pgstore.EraseSchemaObjects(ctx, blobs, scope, "../acme")
	require.Error(t, err)
	_, err = pgstore.EraseSchemaObjects(ctx, blobs, "../x", "acme")
	require.Error(t, err)
}

func TestObjectStorageInsideTx(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.Tx(ctx, func(tx store.Store) error {
		return tx.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("in tx"))
	}))
	require.Len(t, blobs.keys(), 1)
	require.Equal(t, []byte("in tx"), readAll(t, s, "E-1", "a.txt"))

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	var gc pgstore.BlobGCResult
	var gcErr error
	blobs.afterPut = func(string) { gc, gcErr = m.CollectGarbage(ctx, pgstore.BlobGCOptions{}) }
	require.NoError(t, s.Tx(ctx, func(tx store.Store) error {
		return tx.AttachFamilyFile(ctx, "E-1", "file", "b.txt", strings.NewReader("held"))
	}))
	require.NoError(t, gcErr)
	require.Equal(t, 1, gc.Busy, "the collector skips an upload the transaction holds locked")
	require.Equal(t, []byte("held"), readAll(t, s, "E-1", "b.txt"))
}

// TestReattachSwitchesLocation re-attaches one file name across modes: a
// row written to the table, then to object storage, then to the table again.
func TestReattachSwitchesLocation(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	plain := blobStoreOn(t, pool, nil)
	withBlobs := blobStoreOn(t, pool, blobs)
	require.NoError(t, plain.CreateEntity(ctx, entity.New("E-1", "ticket")))

	require.NoError(t, plain.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("one")))
	require.NoError(t, withBlobs.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("two")))
	require.Equal(t, []byte("two"), readAll(t, withBlobs, "E-1", "a.txt"))
	require.NoError(t, plain.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("three")))
	require.Equal(t, []byte("three"), readAll(t, plain, "E-1", "a.txt"))

	infos, err := plain.ListFamilyAttachments(ctx, "E-1")
	require.NoError(t, err)
	require.Len(t, infos, 1)
	require.Equal(t, int64(5), infos[0].Size)
	require.Equal(t, store.HashAttachment([]byte("three")), infos[0].SHA256)
}

// TestMoveToObjectsSkipsRowChangedDuringMove replaces a row's bytes after
// the migration read them, so the conditional flip must leave it alone.
func TestMoveToObjectsSkipsRowChangedDuringMove(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	plain := blobStoreOn(t, pool, nil)
	require.NoError(t, plain.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, plain.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("old")))

	blobs := newFakeBlobs()
	var once sync.Once
	blobs.afterPut = func(string) {
		once.Do(func() {
			require.NoError(t, plain.AttachFamilyFile(ctx, "E-1", "file", "a.txt", strings.NewReader("new")))
		})
	}
	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	res, err := m.MoveToObjects(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 0, res.Moved)
	require.Equal(t, 1, res.Skipped)
	require.Equal(t, []byte("new"), readAll(t, plain, "E-1", "a.txt"))
}

// TestBlobGCConcurrentWriters runs writers that keep re-attaching the same
// bytes while the collector runs, and checks that a committed row's object
// exists after each write and at the end. Each upload pauses briefly, so the
// collector often runs between a writer's upload and its transaction.
func TestBlobGCConcurrentWriters(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPoolSized(t, 8)
	blobs := newFakeBlobs()
	blobs.afterPut = func(string) { time.Sleep(2 * time.Millisecond) }
	s := blobStoreOn(t, pool, blobs)
	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	const writers, rounds = 4, 25
	for i := range writers {
		require.NoError(t, s.CreateEntity(ctx, entity.New(fmt.Sprintf("E-%d", i), "ticket")))
	}

	var wg sync.WaitGroup
	errs := make(chan error, writers+1)
	stop := make(chan struct{})
	for i := range writers {
		wg.Go(func() {
			id := fmt.Sprintf("E-%d", i)
			for r := range rounds {
				body := fmt.Sprintf("shared-%d", r%3)
				if err := s.AttachFamilyFile(ctx, id, "file", "a.txt", strings.NewReader(body)); err != nil {
					errs <- err
					return
				}
				rc, err := s.ReadFamilyAttachment(ctx, id, "file", "a.txt")
				if err != nil {
					errs <- fmt.Errorf("%s round %d: committed row names a missing object: %w", id, r, err)
					return
				}
				_ = rc.Close()
				if r%2 == 1 {
					if err := s.DeleteFamilyAttachment(ctx, id, "file", "a.txt"); err != nil {
						errs <- err
						return
					}
				}
			}
		})
	}
	var gcWG sync.WaitGroup
	gcWG.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{}); err != nil {
				errs <- err
				return
			}
		}
	})
	wg.Wait()
	close(stop)
	gcWG.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	for i := range writers {
		id := fmt.Sprintf("E-%d", i)
		infos, err := s.ListFamilyAttachments(ctx, id)
		require.NoError(t, err)
		for _, info := range infos {
			data := readAll(t, s, id, info.FileName)
			require.Equal(t, info.SHA256, store.HashAttachment(data))
		}
	}
}

func TestBlobSweepDeletesOrphans(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "keep.txt", strings.NewReader("keep")))
	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "drop.txt", strings.NewReader("drop")))
	require.NoError(t, s.DeleteFamilyAttachment(ctx, "E-1", "file", "drop.txt"))

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	sweep, err := pgstore.NewBlobSweep(m, 10*time.Millisecond, 0, nil)
	require.NoError(t, err)
	sweep.Start()
	t.Cleanup(sweep.Stop)

	keep := rowKey(t, pool, "E-1", "keep.txt")
	require.Eventually(t, func() bool {
		return slices.Equal(blobs.keys(), []string{keep})
	}, 5*time.Second, 10*time.Millisecond)

	_, err = pgstore.NewBlobSweep(m, 0, 0, nil)
	require.Error(t, err)
	_, err = pgstore.NewBlobSweep(m, time.Minute, -time.Second, nil)
	require.Error(t, err)
	_, err = pgstore.NewBlobSweep(nil, time.Minute, 0, nil)
	require.Error(t, err)
}

func TestCollectGarbageLeavesRecentObjects(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	for _, name := range []string{"old", "new"} {
		require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", name, strings.NewReader(name)))
		require.NoError(t, s.DeleteFamilyAttachment(ctx, "E-1", "file", name))
	}
	prefix := scopePrefix(t, pool)
	old := blobs.keysWith(prefix + store.HashAttachment([]byte("old")))[0]
	recent := blobs.keysWith(prefix + store.HashAttachment([]byte("new")))[0]
	blobs.backdate(old, 2*time.Hour)

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	_, err = m.CollectGarbage(ctx, pgstore.BlobGCOptions{MinAge: -time.Second})
	require.Error(t, err)

	res, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{MinAge: time.Hour})
	require.NoError(t, err)
	require.Equal(t, pgstore.BlobGCResult{Scanned: 1, Deleted: 1}, res)
	require.Equal(t, []string{recent}, blobs.keys(), "an object younger than the minimum age stays")

	res, err = m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, 1, res.Deleted, "without a minimum age every unreferenced object goes")
	require.Empty(t, blobs.keys())
}

func TestCollectGarbageBatchesAndSkipsLockedObjects(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	blobStoreOn(t, pool, blobs)
	prefix := scopePrefix(t, pool)
	_, rest, _ := strings.Cut(prefix, "/")
	schema, _, _ := strings.Cut(rest, "/")
	const n = 250
	sums := make([]string, n)
	for i := range sums {
		sums[i] = store.HashAttachment(fmt.Appendf(nil, "orphan %d", i))
		blobs.set(prefix+sums[i], []byte("x"))
	}

	writer, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = writer.Rollback(context.Background()) })
	require.NoError(t, pgstore.LockObjectShared(ctx, writer, schema, sums[7]))

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	res, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, pgstore.BlobGCResult{Scanned: n, Deleted: n - 1, Busy: 1}, res)
	require.Equal(t, 3, blobs.deletes(), "one delete request per batch")
	require.Equal(t, []string{prefix + sums[7]}, blobs.keys(), "the object a writer holds stays")

	require.NoError(t, writer.Rollback(ctx))
	res, err = m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, pgstore.BlobGCResult{Scanned: 1, Deleted: 1}, res)
	require.Empty(t, blobs.keys())
}

func TestCollectGarbageFailedDeleteKeepsWritersSafe(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	blobs := newFakeBlobs()
	s := blobStoreOn(t, pool, blobs)
	require.NoError(t, s.CreateEntity(ctx, entity.New("E-1", "ticket")))
	for _, name := range []string{"a", "b"} {
		require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", name, strings.NewReader(name)))
		require.NoError(t, s.DeleteFamilyAttachment(ctx, "E-1", "file", name))
	}
	blobs.failDelete = errors.New("bucket unavailable")

	m, err := pgstore.NewBlobMaintenance(pool, blobs)
	require.NoError(t, err)
	_, err = m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.ErrorContains(t, err, "bucket unavailable")
	require.Len(t, blobs.keys(), 1, "the request removed one object before it failed")

	blobs.failDelete = nil
	for _, name := range []string{"a", "b"} {
		require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", name, strings.NewReader(name)))
		require.Equal(t, []byte(name), readAll(t, s, "E-1", name), "a writer uploads a collected object again")
	}
}
