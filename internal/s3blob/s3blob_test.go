package s3blob

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3cfg"
)

// The integration tests need an S3-compatible server, such as a local MinIO:
//
//	RELA_TEST_S3_ENDPOINT=127.0.0.1:9000 RELA_TEST_S3_ACCESS_KEY_ID=... \
//	RELA_TEST_S3_SECRET_ACCESS_KEY=... go test ./internal/s3blob/
//
// They skip when RELA_TEST_S3_ENDPOINT is unset. Each test creates its own
// bucket and removes it afterwards.
const (
	testEndpointEnv = "RELA_TEST_S3_ENDPOINT"
	testKeyEnv      = "RELA_TEST_S3_ACCESS_KEY_ID"
	testSecretEnv   = "RELA_TEST_S3_SECRET_ACCESS_KEY"
	testSecureEnv   = "RELA_TEST_S3_SECURE"
)

var bucketCounter atomic.Int64

func testConfig(t *testing.T) s3cfg.Config {
	t.Helper()
	endpoint := os.Getenv(testEndpointEnv)
	if endpoint == "" {
		t.Skipf("%s not set; skipping S3 integration tests", testEndpointEnv)
	}
	return s3cfg.Config{
		Endpoint:        endpoint,
		AccessKeyID:     os.Getenv(testKeyEnv),
		SecretAccessKey: os.Getenv(testSecretEnv),
		Insecure:        os.Getenv(testSecureEnv) == "",
		// A local MinIO without a KMS cannot encrypt a bucket by default.
		AllowUnencrypted: true,
	}
}

func adminClient(t *testing.T, cfg s3cfg.Config) *minio.Client {
	t.Helper()
	mc, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure: !cfg.Insecure,
	})
	require.NoError(t, err)
	return mc
}

func newBucket(t *testing.T, cfg s3cfg.Config) string {
	t.Helper()
	ctx := context.Background()
	mc := adminClient(t, cfg)
	name := fmt.Sprintf("rela-test-%d-%d-%d", os.Getpid(), time.Now().UnixNano()%1e6, bucketCounter.Add(1))
	require.NoError(t, mc.MakeBucket(ctx, name, minio.MakeBucketOptions{}))
	t.Cleanup(func() {
		for obj := range mc.ListObjects(ctx, name, minio.ListObjectsOptions{Recursive: true, WithVersions: true}) {
			_ = mc.RemoveObject(ctx, name, obj.Key, minio.RemoveObjectOptions{VersionID: obj.VersionID})
		}
		_ = mc.RemoveBucket(ctx, name)
	})
	return name
}

func collect(t *testing.T, c *Client, prefix string) []string {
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
	cfg := testConfig(t)
	cfg.Bucket = newBucket(t, cfg)
	cfg.Prefix = "rela/test"
	c, err := New(ctx, cfg)
	require.NoError(t, err)

	data := bytes.Repeat([]byte("abc"), 1000)
	require.NoError(t, c.Put(ctx, "s1/sha256/aa", data))
	require.NoError(t, c.Put(ctx, "s1x/sha256/bb", []byte("other")))

	got, err := c.Get(ctx, "s1/sha256/aa", int64(len(data)))
	require.NoError(t, err)
	require.Equal(t, data, got)
	_, err = c.Get(ctx, "s1/sha256/aa", int64(len(data))-1)
	require.ErrorIs(t, err, ErrTooLarge)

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

	_, err = adminClient(t, cfg).StatObject(ctx, cfg.Bucket, "rela/test/s1/sha256/aa", minio.StatObjectOptions{})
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
	cfg := testConfig(t)

	missing := cfg
	missing.Bucket = "rela-test-does-not-exist"
	_, err := New(ctx, missing)
	require.ErrorContains(t, err, "does not exist")

	unencrypted := cfg
	unencrypted.Bucket = newBucket(t, cfg)
	unencrypted.AllowUnencrypted = false
	_, err = New(ctx, unencrypted)
	require.ErrorIs(t, err, ErrUnencryptedBucket)

	versioned := cfg
	versioned.Bucket = newBucket(t, cfg)
	require.NoError(t, adminClient(t, cfg).EnableVersioning(ctx, versioned.Bucket))
	_, err = New(ctx, versioned)
	require.ErrorIs(t, err, ErrVersionedBucket)
}
