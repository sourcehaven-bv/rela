package appbuild_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
)

func TestFailedAssemblyStopsWorkers(t *testing.T) {
	root := writeFlowProject(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "app.yaml"), []byte("forms: {}\n"), 0600))
	mailDir := filepath.Join(root, ".rela")
	require.NoError(t, os.MkdirAll(mailDir, 0700))
	mail := []byte("transport: memory\nfrom: rela@example.com\n")
	require.NoError(t, os.WriteFile(filepath.Join(mailDir, "mail.yaml"), mail, 0600))
	ignore := goleak.IgnoreCurrent()
	for range 3 {
		svc, err := appbuild.NewInMemory(root)
		if svc != nil {
			require.NoError(t, svc.Close())
		}
		require.ErrorContains(t, err, "collect_documents")
	}
	goleak.VerifyNone(t, ignore)
}
