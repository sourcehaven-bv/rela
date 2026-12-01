package relaserver

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// TestServer_RefusesRunAsEnv pins that rela-server exits non-zero at startup
// when RELA_RUN_AS is set, before it opens the project.
func TestServer_RefusesRunAsEnv(t *testing.T) {
	t.Setenv(principal.RunAsEnv, "system:ci")
	assert.Equal(t, 1, Main(context.Background(), []string{"rela-server", "-project", t.TempDir()}))
}

// TestMain_UsageErrors pins the exit codes of -h, an unknown flag, a stray
// argument and a refused option.
func TestMain_UsageErrors(t *testing.T) {
	ctx := context.Background()
	assert.Equal(t, 0, Main(ctx, []string{"rela-server", "-h"}))
	assert.Equal(t, 2, Main(ctx, []string{"rela-server", "-no-such-flag"}))
	assert.Equal(t, 2, Main(ctx, []string{"rela-server", "stray"}))
	assert.Equal(t, 2, Main(ctx, []string{"rela-server"}, WithUI(nil)))
}

// TestNewUIOptions pins which option combinations Main refuses.
func TestNewUIOptions(t *testing.T) {
	build := func(uihost.Host) uihost.UI { return nil }
	shell := func([]byte) http.Handler { return http.NotFoundHandler() }
	tests := []struct {
		name string
		opts []Option
		ok   bool
	}{
		{"none", nil, true},
		{"ui", []Option{WithUI(build)}, true},
		{"full", []Option{WithUI(build), WithCollab("b1"), WithTenantShell(shell)}, true},
		{"nil ui", []Option{WithUI(nil)}, false},
		{"empty build id", []Option{WithUI(build), WithCollab("")}, false},
		{"collab without ui", []Option{WithCollab("b1")}, false},
		{"nil shell", []Option{WithUI(build), WithTenantShell(nil)}, false},
		{"shell without ui", []Option{WithTenantShell(shell)}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, err := newUIOptions(tc.opts)
			if !tc.ok {
				require.ErrorIs(t, err, errOption)
				return
			}
			require.NoError(t, err)
			if o.shellSet {
				assert.NotNil(t, o.shell(nil))
			} else {
				assert.Nil(t, o.shell(nil))
			}
		})
	}
}
