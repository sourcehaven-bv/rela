package s3blob_test

import (
	"bytes"
	"context"
	"io/fs"
	"slices"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/s3blob"
	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3blobtest"
)

func collect(t *testing.T, c *s3blob.Client, prefix string) []string {
	t.Helper()
	var keys []string
	for k, err := range c.List(context.Background(), prefix) {
		require.NoError(t, err)
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestClientObjects(t *testing.T) {
	ctx := context.Background()
	cfg := s3blobtest.Config(t)
	cfg.Bucket = s3blobtest.NewBucket(t, cfg)
	cfg.Prefix = "rela/test"
	c, err := s3blob.New(ctx, cfg)
	require.NoError(t, err)

	data := bytes.Repeat([]byte("abc"), 1000)
	require.NoError(t, c.Put(ctx, "s1/sha256/aa", data))
	require.NoError(t, c.Put(ctx, "s1x/sha256/bb", []byte("other")))

	got, err := c.Get(ctx, "s1/sha256/aa", int64(len(data)))
	require.NoError(t, err)
	require.Equal(t, data, got)
	_, err = c.Get(ctx, "s1/sha256/aa", int64(len(data))-1)
	require.ErrorIs(t, err, s3blob.ErrTooLarge)

	size, err := c.Size(ctx, "s1/sha256/aa")
	require.NoError(t, err)
	require.Equal(t, int64(len(data)), size)

	_, err = c.Size(ctx, "s1/sha256/missing")
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = c.Get(ctx, "s1/sha256/missing", 10)
	require.ErrorIs(t, err, fs.ErrNotExist)

	require.Equal(t, []string{"s1/sha256/aa"}, collect(t, c, "s1/"), "s1/ does not reach s1x/")
	for _, err := range c.List(ctx, "s1") {
		require.ErrorContains(t, err, "must end in '/'")
	}

	_, err = s3blobtest.Admin(t, cfg).StatObject(ctx, cfg.Bucket, "rela/test/s1/sha256/aa", minio.StatObjectOptions{})
	require.NoError(t, err, "keys are stored under the configured prefix")

	require.NoError(t, c.Delete(ctx, "s1/sha256/aa"))
	require.NoError(t, c.Delete(ctx, "s1/sha256/aa"), "deleting a missing object succeeds")
	require.Empty(t, collect(t, c, "s1/"))

	for _, bad := range []string{"../x", "a/./b", "/abs", "a b", ""} {
		require.Error(t, c.Put(ctx, bad, nil), bad)
	}
}

func TestNewRefusesMissingUnencryptedAndVersionedBuckets(t *testing.T) {
	ctx := context.Background()
	cfg := s3blobtest.Config(t)

	missing := cfg
	missing.Bucket = "rela-test-does-not-exist"
	_, err := s3blob.New(ctx, missing)
	require.ErrorContains(t, err, "does not exist")

	unencrypted := cfg
	unencrypted.Bucket = s3blobtest.NewBucket(t, cfg)
	unencrypted.AllowUnencrypted = false
	_, err = s3blob.New(ctx, unencrypted)
	require.ErrorIs(t, err, s3blob.ErrUnencryptedBucket)

	versioned := cfg
	versioned.Bucket = s3blobtest.NewBucket(t, cfg)
	require.NoError(t, s3blobtest.Admin(t, cfg).EnableVersioning(ctx, versioned.Bucket))
	_, err = s3blob.New(ctx, versioned)
	require.ErrorIs(t, err, s3blob.ErrVersionedBucket)
}
