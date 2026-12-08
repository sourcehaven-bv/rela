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
	"time"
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
	// AllowUnencrypted accepts a bucket without default encryption. Meant
	// for a local MinIO only; every other bucket must encrypt at rest.
	AllowUnencrypted bool
	// GCInterval is how often a server deletes objects no row names.
	GCInterval time.Duration
	// GCMinAge is how old an unreferenced object must be before a server
	// deletes it.
	GCMinAge time.Duration
}

// DefaultGCInterval is how often a server collects when [EnvGCInterval] is
// unset. The bytes of a deleted attachment stay in the bucket for at most
// the interval plus the minimum age ([EnvGCMinAge]).
const DefaultGCInterval = 24 * time.Hour

// DefaultGCMinAge is the age below which garbage collection leaves an
// object alone when [EnvGCMinAge] is unset. A writer uploads before it
// commits the row that names the object; the age keeps the collector clear
// of uploads in flight and of clock skew between the bucket and rela.
const DefaultGCMinAge = time.Hour

// Environment variable names read by [FromEnv].
const (
	EnvBucket          = "RELA_S3_BUCKET"
	EnvEndpoint        = "RELA_S3_ENDPOINT"
	EnvRegion          = "RELA_S3_REGION"
	EnvPrefix          = "RELA_S3_PREFIX"
	EnvAccessKeyID     = "RELA_S3_ACCESS_KEY_ID"
	EnvSecretAccessKey = "RELA_S3_SECRET_ACCESS_KEY" //nolint:gosec // an env var name, not a credential
	EnvInsecure        = "RELA_S3_INSECURE"
	EnvUnencrypted     = "RELA_S3_ALLOW_UNENCRYPTED"
	EnvGCInterval      = "RELA_S3_GC_INTERVAL"
	EnvGCMinAge        = "RELA_S3_GC_MIN_AGE"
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
	if cfg.Insecure, err = envBool(getenv, EnvInsecure); err != nil {
		return Config{}, false, err
	}
	if cfg.AllowUnencrypted, err = envBool(getenv, EnvUnencrypted); err != nil {
		return Config{}, false, err
	}
	cfg.GCInterval = DefaultGCInterval
	if v := strings.TrimSpace(getenv(EnvGCInterval)); v != "" {
		cfg.GCInterval, err = time.ParseDuration(v)
		if err != nil || cfg.GCInterval < time.Minute {
			return Config{}, false, fmt.Errorf("s3cfg: %s %q must be a duration of at least 1m", EnvGCInterval, v)
		}
	}
	cfg.GCMinAge = DefaultGCMinAge
	if v := strings.TrimSpace(getenv(EnvGCMinAge)); v != "" {
		cfg.GCMinAge, err = time.ParseDuration(v)
		if err != nil || cfg.GCMinAge < 0 {
			return Config{}, false, fmt.Errorf("s3cfg: %s %q must be a duration of 0s or more", EnvGCMinAge, v)
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, false, err
	}
	return cfg, true, nil
}

var prefixPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)

func envBool(getenv func(string) string, name string) (bool, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("s3cfg: %s: %w", name, err)
	}
	return b, nil
}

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
