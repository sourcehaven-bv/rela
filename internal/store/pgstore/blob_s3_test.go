package pgstore_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/s3blob"
	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3blobtest"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// The tests in this file run against a real S3-compatible server through
// s3blob, where the rest of the blob tests use fakeBlobs. They skip unless
// RELA_TEST_S3_ENDPOINT is set; see s3blobtest. Tests share a bucket where
// it saves setup: each schema has its own scope id, so its keys never meet
// another schema's.

func s3StoreOn(t *testing.T, pool *pgxpool.Pool, c *s3blob.Client) *pgstore.Store {
	t.Helper()
	s, err := pgstore.New(pool, pgstore.WithBlobStore(c))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func listAll(t *testing.T, c *s3blob.Client, prefix string) []string {
	t.Helper()
	var keys []string
	for k, err := range c.List(t.Context(), prefix, time.Time{}) {
		require.NoError(t, err)
		keys = append(keys, k)
	}
	return keys
}

func TestS3ConformanceAttachments(t *testing.T) {
	testDSN(t)
	c := s3blobtest.Client(t)
	storetest.RunAttachmentTests(t, func(t *testing.T) store.Store {
		t.Helper()
		return s3StoreOn(t, newScopedPool(t), c)
	})
}

func TestS3MigrationAndGarbageCollection(t *testing.T) {
	ctx := t.Context()
	pool := newScopedPool(t)
	c := s3blobtest.Client(t)
	plain := blobStoreOn(t, pool, nil)
	require.NoError(t, plain.CreateEntity(ctx, entity.New("E-1", "ticket")))
	files := map[string]string{"a.txt": "alpha", "b.txt": "beta", "c.txt": "alpha"}
	for name, body := range files {
		require.NoError(t, plain.AttachFamilyFile(ctx, "E-1", "file", name, strings.NewReader(body)))
	}
	m, err := pgstore.NewBlobMaintenance(pool, c)
	require.NoError(t, err)

	res, err := m.MoveToObjects(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 3, res.Moved)
	prefix := scopePrefix(t, pool)
	require.Equal(t, rowKey(t, pool, "E-1", "a.txt"), rowKey(t, pool, "E-1", "c.txt"))
	require.ElementsMatch(t, []string{
		rowKey(t, pool, "E-1", "a.txt"), rowKey(t, pool, "E-1", "b.txt"),
	}, listAll(t, c, prefix))
	require.True(t, strings.HasPrefix(rowKey(t, pool, "E-1", "b.txt"),
		prefix+store.HashAttachment([]byte("beta"))+"."))

	s := s3StoreOn(t, pool, c)
	for name, body := range files {
		require.Equal(t, []byte(body), readAll(t, s, "E-1", name))
	}
	require.NoError(t, s.DeleteFamilyAttachment(ctx, "E-1", "file", "b.txt"))
	gc, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, pgstore.BlobGCResult{Scanned: 2, Deleted: 1}, gc)

	back, err := m.MoveToDatabase(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 2, back.Moved)
	gc, err = m.CollectGarbage(ctx, pgstore.BlobGCOptions{})
	require.NoError(t, err)
	require.Equal(t, 1, gc.Deleted)
	require.Empty(t, listAll(t, c, prefix))
	require.Equal(t, []byte("alpha"), readAll(t, plain, "E-1", "c.txt"))

	require.NoError(t, s.AttachFamilyFile(ctx, "E-1", "file", "d.txt", strings.NewReader("delta")))
	schema := currentSchema(t, pool)
	scopeID, err := pgstore.ObjectScopeID(ctx, pool, schema)
	require.NoError(t, err)
	n, err := pgstore.EraseSchemaObjects(ctx, c, scopeID, schema)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Empty(t, listAll(t, c, prefix))
}
