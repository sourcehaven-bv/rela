package projectsetup

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlaygroundCleanup(t *testing.T) {
	_, err := Playground("tasks", nil)
	require.Error(t, err)
	fail := errors.New("seed failed")
	var path string
	seed := func(root string, _ StarterExample) error { path = root; return fail }
	_, err = Playground("../bad", seed)
	require.Error(t, err)
	require.Empty(t, path)
	_, err = Playground("tasks", seed)
	require.ErrorIs(t, err, fail)
	require.NotEmpty(t, path)
	require.NoDirExists(t, path)
}
