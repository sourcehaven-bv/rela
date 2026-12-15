package projectsetup_test

import (
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

// A project whose app.yaml still has its old name is neither valid nor
// migrated: both commands would otherwise skip the file.
func TestRenamedConfigIsRefused(t *testing.T) {
	fs := atfProject(t, atfPrefix+atfSuffix, map[string]string{"data-entry.yaml": "version: \"1.0\"\n"})
	if _, err := projectsetup.MigrateWithFS(atfRoot, fs); !errors.Is(err, config.ErrRenamedFile) {
		t.Errorf("migrate: err = %v, want ErrRenamedFile", err)
	}
	res, err := projectsetup.ValidateWithFS(t.Context(), atfRoot, fs)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(res.DataEntryError, config.ErrRenamedFile) || res.DataEntrySkipped {
		t.Errorf("validate: error %v, skipped %v", res.DataEntryError, res.DataEntrySkipped)
	}
}
