// Package s3cfg holds the object storage configuration, apart from the S3
// client in package s3blob, so that a build without object storage can carry
// the configuration without linking the client.
//
// Credentials come from the environment only, through [FromEnv]. A
// credential never appears on a command line, and [Config.LogValue] and
// [Config.String] omit the secret.
package s3cfg

import (
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
)

// DefaultEndpoint is used when [Config.Endpoint] is empty.
const DefaultEndpoint = "s3.amazonaws.com"

// Config names a bucket and how to reach it.
type Config struct {
	// Endpoint is host[:port] without a scheme. Empty means AWS S3.
	Endpoint string
	Region   string
	Bucket   string
	// Prefix is prepended to every key with a "/" separator. Empty means
	// keys start at the bucket root.
	Prefix string
	// AccessKeyID and SecretAccessKey are static credentials. When both are
	// empty the AWS environment, shared credentials file and IAM role are
	// tried in that order.
	AccessKeyID     string
	SecretAccessKey string
	// Insecure uses plain HTTP. Meant for a local MinIO only.
	Insecure bool
}

// Environment variable names read by [FromEnv].
const (
	EnvBucket          = "RELA_S3_BUCKET"
	EnvEndpoint        = "RELA_S3_ENDPOINT"
	EnvRegion          = "RELA_S3_REGION"
	EnvPrefix          = "RELA_S3_PREFIX"
	EnvAccessKeyID     = "RELA_S3_ACCESS_KEY_ID"
	EnvSecretAccessKey = "RELA_S3_SECRET_ACCESS_KEY" //nolint:gosec // an env var name, not a credential
	EnvInsecure        = "RELA_S3_INSECURE"
)

// FromEnv reads the configuration through getenv. ok is false when
// RELA_S3_BUCKET is unset, which means object storage is off.
func FromEnv(getenv func(string) string) (cfg Config, ok bool, err error) {
	cfg = Config{
		Bucket:          strings.TrimSpace(getenv(EnvBucket)),
		Endpoint:        strings.TrimSpace(getenv(EnvEndpoint)),
		Region:          strings.TrimSpace(getenv(EnvRegion)),
		Prefix:          strings.TrimSpace(getenv(EnvPrefix)),
		AccessKeyID:     getenv(EnvAccessKeyID),
		SecretAccessKey: getenv(EnvSecretAccessKey),
	}
	if cfg.Bucket == "" {
		return Config{}, false, nil
	}
	if v := strings.TrimSpace(getenv(EnvInsecure)); v != "" {
		cfg.Insecure, err = strconv.ParseBool(v)
		if err != nil {
			return Config{}, false, fmt.Errorf("s3cfg: %s: %w", EnvInsecure, err)
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, false, err
	}
	return cfg, true, nil
}

var prefixPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)

// Validate checks the configuration without contacting the bucket.
func (c Config) Validate() error {
	if c.Bucket == "" {
		return fmt.Errorf("s3cfg: %s is required", EnvBucket)
	}
	if c.Prefix != "" && (!prefixPattern.MatchString(c.Prefix) || HasDotSegment(c.Prefix)) {
		return fmt.Errorf("s3cfg: %s %q must be segments of letters, digits, '.', '_' or '-' "+
			"joined by '/', with no leading or trailing '/' and no '.' or '..' segment", EnvPrefix, c.Prefix)
	}
	if strings.Contains(c.Endpoint, "://") {
		return fmt.Errorf("s3cfg: %s must be host[:port] without a scheme; use %s for plain HTTP",
			EnvEndpoint, EnvInsecure)
	}
	if (c.AccessKeyID == "") != (c.SecretAccessKey == "") {
		return fmt.Errorf("s3cfg: set both %s and %s, or neither", EnvAccessKeyID, EnvSecretAccessKey)
	}
	return nil
}

// String describes the target without credentials.
func (c Config) String() string {
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	return fmt.Sprintf("s3://%s/%s (endpoint %s)", c.Bucket, c.Prefix, endpoint)
}

// LogValue keeps the secret out of structured logs.
func (c Config) LogValue() slog.Value { return slog.StringValue(c.String()) }

// HasDotSegment reports whether a '/'-separated path has a "." or ".."
// segment, which some S3-compatible servers resolve instead of storing
// literally.
func HasDotSegment(path string) bool {
	for seg := range strings.SplitSeq(strings.TrimSuffix(path, "/"), "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}
