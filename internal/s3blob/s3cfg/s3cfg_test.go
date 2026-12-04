package s3cfg_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3cfg"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		ok      bool
		wantErr string
	}{
		{name: "unset bucket means off", env: map[string]string{s3cfg.EnvEndpoint: "x"}},
		{name: "bucket only", env: map[string]string{s3cfg.EnvBucket: "b"}, ok: true},
		{name: "full", ok: true, env: map[string]string{
			s3cfg.EnvBucket: "b", s3cfg.EnvEndpoint: "minio:9000", s3cfg.EnvPrefix: "rela/prod",
			s3cfg.EnvAccessKeyID: "id", s3cfg.EnvSecretAccessKey: "secret", s3cfg.EnvInsecure: "true",
		}},
		{name: "scheme in endpoint", env: map[string]string{s3cfg.EnvBucket: "b", s3cfg.EnvEndpoint: "https://x"},
			wantErr: "without a scheme"},
		{name: "leading slash prefix", env: map[string]string{s3cfg.EnvBucket: "b", s3cfg.EnvPrefix: "/a"},
			wantErr: s3cfg.EnvPrefix},
		{name: "traversal prefix", env: map[string]string{s3cfg.EnvBucket: "b", s3cfg.EnvPrefix: "a/../b"},
			wantErr: s3cfg.EnvPrefix},
		{name: "half credentials", env: map[string]string{s3cfg.EnvBucket: "b", s3cfg.EnvAccessKeyID: "id"},
			wantErr: "both"},
		{name: "bad insecure", env: map[string]string{s3cfg.EnvBucket: "b", s3cfg.EnvInsecure: "maybe"},
			wantErr: s3cfg.EnvInsecure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, ok, err := s3cfg.FromEnv(env(tc.env))
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.ok, ok)
			if ok {
				require.Equal(t, tc.env[s3cfg.EnvBucket], cfg.Bucket)
			}
		})
	}
}

func TestStringOmitsSecret(t *testing.T) {
	cfg, ok, err := s3cfg.FromEnv(env(map[string]string{
		s3cfg.EnvBucket: "b", s3cfg.EnvAccessKeyID: "AKIDEXAMPLE", s3cfg.EnvSecretAccessKey: "s3cr3t-value",
	}))
	require.NoError(t, err)
	require.True(t, ok)
	for _, s := range []string{cfg.String(), cfg.LogValue().String()} {
		require.NotContains(t, s, "s3cr3t-value")
		require.NotContains(t, s, "AKIDEXAMPLE")
	}
}
