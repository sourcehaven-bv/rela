package relaserver

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// serverMainEnv, when set to 1, makes TestServerMainSubprocess run Main.
const serverMainEnv = "RELA_SERVER_TEST_MAIN"

// TestServerMainSubprocess runs Main for TestServer_RefusesRunAsEnv, in a
// process of its own because Main sets process-wide state.
func TestServerMainSubprocess(t *testing.T) {
	if os.Getenv(serverMainEnv) != "1" {
		t.Skip("run by TestServer_RefusesRunAsEnv")
	}
	os.Exit(Main(context.Background(), []string{"rela-server", "-project", t.TempDir()}))
}

// TestServer_RefusesRunAsEnv pins that rela-server exits non-zero at startup
// when RELA_RUN_AS is set, before it opens the project.
func TestServer_RefusesRunAsEnv(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestServerMainSubprocess$")
	cmd.Env = append(os.Environ(), serverMainEnv+"=1", principal.RunAsEnv+"=system:ci")
	got, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit, string(got))
	assert.Equal(t, 1, exit.ExitCode())
	assert.Contains(t, string(got), principal.RunAsEnv)
	assert.Contains(t, string(got), "refusing to start")
}

// TestMain_UsageErrors pins the exit codes of -h, an unknown flag, a stray
// argument and a refused option. Each returns before Main sets any
// process-wide state, so it runs in this process.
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

func TestProjectCheckBeforeDiscovery(t *testing.T) {
	dir := t.TempDir()
	refused := errors.New("incompatible runtime")
	ui, err := newUIOptions([]Option{WithProjectCheck(func(_ context.Context, path string) error {
		require.Equal(t, dir, path)
		return refused
	})})
	require.NoError(t, err)
	_, err = discoverProject(&serverFlags{ui: ui, projectDir: dir})
	require.ErrorIs(t, err, refused)
}
