// Package s3blob stores opaque byte objects in an S3-compatible bucket.
//
// It is the one package that imports the S3 client. Callers pass keys
// relative to the configured prefix and get relative keys back, so the
// prefix is applied in one place. The package knows nothing about
// attachments, schemas or tenants; pgstore decides the keys.
//
// The configuration and its credential rules live in package s3cfg.
package s3blob

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // Content-MD5 is the transport check S3 defines, not a security hash
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3cfg"
)

// ErrNotFound reports that no object exists under the key. It wraps
// [fs.ErrNotExist], so a caller can test for it without importing this
// package.
var ErrNotFound = fmt.Errorf("s3blob: object not found: %w", fs.ErrNotExist)

// ErrTooLarge reports an object larger than the read limit the caller set.
var ErrTooLarge = errors.New("s3blob: object larger than the read limit")

// ErrVersionedBucket reports a bucket with versioning enabled or suspended.
// A DELETE there only adds a delete marker, so erased data would stay in
// older versions.
var ErrVersionedBucket = errors.New("s3blob: bucket versioning is enabled or suspended; " +
	"rela needs an unversioned bucket so that a delete removes the bytes")

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*/?$`)

// ErrUnencryptedBucket reports a bucket without default encryption at rest.
var ErrUnencryptedBucket = errors.New("s3blob: bucket has no default encryption; turn on server-side " +
	"encryption for the bucket (or set RELA_S3_ALLOW_UNENCRYPTED=true for a local MinIO only)")

// deleteBatch is the most keys one S3 DeleteObjects request may name.
const deleteBatch = 1000

// Client reads and writes objects under one bucket and prefix.
type Client struct {
	mc     *minio.Client
	bucket string
	prefix string
	desc   string
}

// New connects to the bucket and checks that it exists, is not versioned,
// and encrypts at rest unless the configuration allows otherwise.
func New(ctx context.Context, cfg s3cfg.Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = s3cfg.DefaultEndpoint
	}
	creds := credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, "")
	if cfg.AccessKeyID == "" {
		creds = credentials.NewChainCredentials([]credentials.Provider{
			&credentials.EnvAWS{},
			&credentials.FileAWSCredentials{},
			&credentials.IAM{Client: &http.Client{Transport: http.DefaultTransport}},
		})
	}
	mc, err := minio.New(endpoint, &minio.Options{
		Creds:  creds,
		Secure: !cfg.Insecure,
		Region: cfg.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("s3blob: %s: %w", cfg, err)
	}
	c := &Client{mc: mc, bucket: cfg.Bucket, prefix: cfg.Prefix, desc: cfg.String()}
	exists, err := mc.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("s3blob: %s: check bucket: %w", c.desc, err)
	}
	if !exists {
		return nil, fmt.Errorf("s3blob: %s: bucket does not exist", c.desc)
	}
	v, err := mc.GetBucketVersioning(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("s3blob: %s: check versioning: %w", c.desc, err)
	}
	if v.Enabled() || v.Suspended() {
		return nil, fmt.Errorf("%s: %w", c.desc, ErrVersionedBucket)
	}
	if !cfg.AllowUnencrypted {
		if err := c.requireEncryption(ctx); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// requireEncryption fails unless the bucket has a default encryption rule.
func (c *Client) requireEncryption(ctx context.Context) error {
	enc, err := c.mc.GetBucketEncryption(ctx, c.bucket)
	switch {
	case err != nil && minio.ToErrorResponse(err).Code != "ServerSideEncryptionConfigurationNotFoundError":
		return fmt.Errorf("s3blob: %s: check encryption: %w", c.desc, err)
	case err != nil || enc == nil || len(enc.Rules) == 0:
		return fmt.Errorf("%s: %w", c.desc, ErrUnencryptedBucket)
	}
	return nil
}

// String describes the target without credentials.
func (c *Client) String() string { return c.desc }

func (c *Client) fullKey(key string) (string, error) {
	if !keyPattern.MatchString(key) || s3cfg.HasDotSegment(key) {
		return "", fmt.Errorf("s3blob: invalid key %q", key)
	}
	if c.prefix == "" {
		return key, nil
	}
	return c.prefix + "/" + key, nil
}

// Put stores data under key, replacing any object there. The request carries
// the bytes' MD5 and, as the signed payload hash, their SHA-256, so the
// bucket rejects bytes damaged in transit.
func (c *Client) Put(ctx context.Context, key string, data []byte) error {
	sum := sha256.Sum256(data)
	return c.put(ctx, key, data, hex.EncodeToString(sum[:]))
}

// put uploads data with sha256Hex as the payload hash. The hash is signed
// on HTTPS and plain HTTP alike: DisableContentSha256 turns off the
// streaming signature, which would hash the body itself.
func (c *Client) put(ctx context.Context, key string, data []byte, sha256Hex string) error {
	full, err := c.fullKey(key)
	if err != nil {
		return err
	}
	md5Sum := md5.Sum(data) //nolint:gosec // see the import
	core := minio.Core{Client: c.mc}
	_, err = core.PutObject(ctx, c.bucket, full, bytes.NewReader(data), int64(len(data)),
		base64.StdEncoding.EncodeToString(md5Sum[:]), sha256Hex,
		minio.PutObjectOptions{ContentType: "application/octet-stream", DisableContentSha256: true})
	if err != nil {
		return fmt.Errorf("s3blob: put %s: %w", key, err)
	}
	return nil
}

// Get reads the whole object under key. It fails with [ErrTooLarge] when the
// object holds more than limit bytes, and with [ErrNotFound] when none exists.
func (c *Client) Get(ctx context.Context, key string, limit int64) ([]byte, error) {
	full, err := c.fullKey(key)
	if err != nil {
		return nil, err
	}
	obj, err := c.mc.GetObject(ctx, c.bucket, full, minio.GetObjectOptions{})
	if err != nil {
		return nil, c.mapErr("get", key, err)
	}
	defer func() { _ = obj.Close() }()
	data, err := io.ReadAll(io.LimitReader(obj, limit+1))
	if err != nil {
		return nil, c.mapErr("get", key, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("s3blob: get %s: %w", key, ErrTooLarge)
	}
	return data, nil
}

// Size returns the size of the object under key, or [ErrNotFound].
func (c *Client) Size(ctx context.Context, key string) (int64, error) {
	full, err := c.fullKey(key)
	if err != nil {
		return 0, err
	}
	info, err := c.mc.StatObject(ctx, c.bucket, full, minio.StatObjectOptions{})
	if err != nil {
		return 0, c.mapErr("stat", key, err)
	}
	return info.Size, nil
}

// Delete removes the object under key. Deleting a missing object succeeds.
func (c *Client) Delete(ctx context.Context, key string) error {
	full, err := c.fullKey(key)
	if err != nil {
		return err
	}
	if err := c.mc.RemoveObject(ctx, c.bucket, full, minio.RemoveObjectOptions{}); err != nil {
		return c.mapErr("delete", key, err)
	}
	return nil
}

// DeleteMany removes the objects under keys, up to 1000 per request.
// Missing objects are not an error. Every key is checked before any request
// is sent. On failure it reports the first key the bucket refused, or the
// context's error, and the other keys may or may not be gone.
func (c *Client) DeleteMany(ctx context.Context, keys []string) error {
	full := make([]string, len(keys))
	for i, key := range keys {
		k, err := c.fullKey(key)
		if err != nil {
			return err
		}
		full[i] = k
	}
	for batch := range slices.Chunk(full, deleteBatch) {
		objects := make(chan minio.ObjectInfo, len(batch))
		for _, k := range batch {
			objects <- minio.ObjectInfo{Key: k}
		}
		close(objects)
		var first error
		for e := range c.mc.RemoveObjects(ctx, c.bucket, objects, minio.RemoveObjectsOptions{}) {
			if first == nil {
				first = fmt.Errorf("s3blob: delete %s: %w", e.ObjectName, e.Err)
			}
		}
		if first != nil {
			return first
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("s3blob: delete: %w", err)
	}
	return nil
}

// List yields the keys under prefix, relative to the configured prefix. The
// prefix must end in "/", so a listing of "a/" never reaches "ab/". A
// non-zero before keeps only objects last modified earlier, by the bucket's
// clock.
func (c *Client) List(ctx context.Context, prefix string, before time.Time) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		if !strings.HasSuffix(prefix, "/") {
			yield("", fmt.Errorf("s3blob: list prefix %q must end in '/'", prefix))
			return
		}
		full, err := c.fullKey(prefix)
		if err != nil {
			yield("", err)
			return
		}
		listCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		trim := ""
		if c.prefix != "" {
			trim = c.prefix + "/"
		}
		for obj := range c.mc.ListObjects(listCtx, c.bucket, minio.ListObjectsOptions{Prefix: full, Recursive: true}) {
			if obj.Err != nil {
				yield("", fmt.Errorf("s3blob: list %s: %w", prefix, obj.Err))
				return
			}
			rel, found := strings.CutPrefix(obj.Key, trim)
			if !found || !strings.HasPrefix(rel, prefix) {
				yield("", fmt.Errorf("s3blob: list %s returned key %q outside the prefix", prefix, obj.Key))
				return
			}
			if !before.IsZero() && !obj.LastModified.Before(before) {
				continue
			}
			if !yield(rel, nil) {
				return
			}
		}
	}
}

func (c *Client) mapErr(op, key string, err error) error {
	if code := minio.ToErrorResponse(err).Code; code == minio.NoSuchKey || code == "NotFound" {
		return fmt.Errorf("s3blob: %s %s: %w", op, key, ErrNotFound)
	}
	return fmt.Errorf("s3blob: %s %s: %w", op, key, err)
}
