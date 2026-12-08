package s3blob

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFullKey(t *testing.T) {
	tests := []struct {
		name, prefix, key, want string
		wantErr                 bool
	}{
		{name: "no prefix", key: "s/sha256/ab", want: "s/sha256/ab"},
		{name: "prefix", prefix: "rela/prod", key: "s/sha256/ab", want: "rela/prod/s/sha256/ab"},
		{name: "list prefix keeps slash", prefix: "p", key: "s/sha256/", want: "p/s/sha256/"},
		{name: "empty", key: "", wantErr: true},
		{name: "absolute", key: "/s/a", wantErr: true},
		{name: "dot-dot", key: "s/../t", wantErr: true},
		{name: "dot", key: "./s", wantErr: true},
		{name: "space", key: "s a", wantErr: true},
		{name: "double slash", key: "s//a", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{prefix: tc.prefix}
			got, err := c.fullKey(tc.key)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestListRequiresTrailingSlash(t *testing.T) {
	c := &Client{}
	for _, err := range c.List(t.Context(), "s/sha256", time.Time{}) {
		require.ErrorContains(t, err, "must end in '/'")
	}
}
