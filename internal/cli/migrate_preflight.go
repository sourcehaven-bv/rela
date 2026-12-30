package cli

import (
	"encoding/json"

	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	relaerrors "github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

type migrationPreflight struct {
	Status           datamigration.GateStatus `json:"status"`
	Files            int                      `json:"files"`
	Pending          []string                 `json:"pending"`
	MigrationChanges int                      `json:"migration_changes"`
	DriftChanges     int                      `json:"drift_changes"`
	Ready            bool                     `json:"ready"`
}

func migrationReadiness(v *datamigration.Verdict, files []*datamigration.File) migrationPreflight {
	report := migrationPreflight{
		Status: v.Status, Files: len(files), Pending: v.PendingNames(files),
		MigrationChanges: len(v.Report.ByTier(metamodel.TierMigration)),
		DriftChanges:     len(v.Report.ByTier(metamodel.TierDrift)),
	}
	report.Ready = !report.blocked(true)
	return report
}

func (p migrationPreflight) blocked(checkPending bool) bool {
	return p.Status == datamigration.StatusNeedsMigration || p.Status == datamigration.StatusUnbaselined ||
		(checkPending && len(p.Pending) > 0)
}

func (p migrationPreflight) writeJSON(checkPending bool) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := writeJSONLine(data); err != nil {
		return err
	}
	if p.blocked(checkPending) {
		return relaerrors.NewExitError(1)
	}
	return nil
}
