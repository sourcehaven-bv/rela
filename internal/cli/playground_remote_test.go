//go:build postgres || memorybackend

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlaygroundRejectsNonlocalBackend(t *testing.T) {
	stdout, stderr, code := runCLIProcess(t, []string{"RELA_DATABASE_URL=invalid"}, "playground")
	require.NotZero(t, code, stdout)
	require.Contains(t, stderr, "filesystem or SQLite")
}
