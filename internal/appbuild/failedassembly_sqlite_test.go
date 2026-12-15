//go:build sqlite

package appbuild_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFailedAssemblyFreesTheDatabase pins that a project whose services cannot
// be built opens in the same process once the cause is gone. The database
// admits one opener at a time.
func TestFailedAssemblyFreesTheDatabase(t *testing.T) {
	root := writeMinimalProject(t)
	policy := filepath.Join(root, "acl.yaml")
	require.NoError(t, os.WriteFile(policy, []byte(`roles:
  reader:
    read: ["*"]
    visible:
      doc:
        - field: title
          when: "not (entity.title == 'x')"
assignments:
  bob: reader
`), 0o600))
	_, err := discover(t, root)
	require.ErrorContains(t, err, "visible")

	require.NoError(t, os.Remove(policy))
	svc, err := discover(t, root)
	require.NoError(t, err)
	require.NoError(t, svc.Close())
}
