// Package s3blobtest gives integration tests a fresh bucket on the
// S3-compatible server that RELA_TEST_S3_ENDPOINT names, such as a local
// MinIO:
//
//	RELA_TEST_S3_ENDPOINT=127.0.0.1:9000 RELA_TEST_S3_ACCESS_KEY_ID=... \
//	RELA_TEST_S3_SECRET_ACCESS_KEY=... go test ./internal/s3blob/...
//
// Tests skip when the endpoint is unset. With RELA_TEST_S3_REQUIRED=1 they
// fail instead, so CI cannot pass by skipping. Each bucket is emptied and
// removed when its test ends.
package s3blobtest

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/Sourcehaven-BV/rela/internal/s3blob"
	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3cfg"
)

// The environment variables that name the test server.
const (
	EndpointEnv = "RELA_TEST_S3_ENDPOINT"
	KeyEnv      = "RELA_TEST_S3_ACCESS_KEY_ID"
	SecretEnv   = "RELA_TEST_S3_SECRET_ACCESS_KEY" //nolint:gosec // an environment variable name, not a credential
	SecureEnv   = "RELA_TEST_S3_SECURE"
	RequiredEnv = "RELA_TEST_S3_REQUIRED"
)

// bucketSuffixMod keeps the time part of a bucket name short; S3 bucket
// names have at most 63 characters.
const bucketSuffixMod = 1_000_000

var bucketCounter atomic.Int64

// Config returns the test server's configuration without a bucket. A local
// MinIO without a KMS cannot encrypt a bucket by default, so it allows
// unencrypted buckets.
func Config(tb testing.TB) s3cfg.Config {
	tb.Helper()
	endpoint := os.Getenv(EndpointEnv)
	if endpoint == "" {
		if os.Getenv(RequiredEnv) != "" {
			tb.Fatalf("%s is set but %s is not", RequiredEnv, EndpointEnv)
		}
		tb.Skipf("%s not set; skipping S3 integration tests", EndpointEnv)
	}
	return s3cfg.Config{
		Endpoint:         endpoint,
		AccessKeyID:      os.Getenv(KeyEnv),
		SecretAccessKey:  os.Getenv(SecretEnv),
		Insecure:         os.Getenv(SecureEnv) == "",
		AllowUnencrypted: true,
	}
}

// Admin returns a raw client for setting up buckets.
func Admin(tb testing.TB, cfg s3cfg.Config) *minio.Client {
	tb.Helper()
	mc, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure: !cfg.Insecure,
	})
	if err != nil {
		tb.Fatalf("s3 admin client: %v", err)
	}
	return mc
}

// NewBucket creates an empty bucket that is removed when the test ends.
func NewBucket(tb testing.TB, cfg s3cfg.Config) string {
	tb.Helper()
	ctx := context.Background()
	mc := Admin(tb, cfg)
	name := fmt.Sprintf("rela-test-%d-%d-%d", os.Getpid(), time.Now().UnixNano()%bucketSuffixMod, bucketCounter.Add(1))
	if err := mc.MakeBucket(ctx, name, minio.MakeBucketOptions{}); err != nil {
		tb.Fatalf("make bucket: %v", err)
	}
	tb.Cleanup(func() {
		opts := minio.ListObjectsOptions{Recursive: true, WithVersions: true}
		for obj := range mc.ListObjects(ctx, name, opts) {
			_ = mc.RemoveObject(ctx, name, obj.Key, minio.RemoveObjectOptions{VersionID: obj.VersionID})
		}
		_ = mc.RemoveBucket(ctx, name)
	})
	return name
}

// Client returns a client on a fresh bucket, with keys under "rela/test".
func Client(tb testing.TB) *s3blob.Client {
	tb.Helper()
	cfg := Config(tb)
	cfg.Bucket = NewBucket(tb, cfg)
	cfg.Prefix = "rela/test"
	c, err := s3blob.New(context.Background(), cfg)
	if err != nil {
		tb.Fatalf("s3blob.New: %v", err)
	}
	return c
}
