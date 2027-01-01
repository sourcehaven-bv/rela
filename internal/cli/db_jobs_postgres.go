//go:build postgres

package cli

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/output"
)

func runDBJobs(ctx context.Context) error {
	db, err := resolveDSNContext(ctx, projectPath, tenantOrg)
	if err != nil {
		return err
	}
	defer db.release()
	const reportTimeout = 30 * time.Second
	ctx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()
	counts, err := appbuild.PostgresJobCounts(ctx, db.dsn)
	if err != nil {
		return err
	}
	if out.Format == output.FormatJSON {
		return json.NewEncoder(out.Out).Encode(counts)
	}
	if len(counts) == 0 {
		out.WriteMessage("No retained jobs.")
		return nil
	}
	out.WriteMessage("%-16s %10s %10s", "State", "Jobs", "Due")
	for _, row := range counts {
		out.WriteMessage("%-16s %10d %10d", row.State, row.Jobs, row.Due)
	}
	return nil
}
