//go:build postgres

package jobs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// StateCount describes retained jobs in one River state. Due counts waiting
// jobs whose scheduled time has arrived, including retries.
type StateCount struct {
	State string `json:"state"`
	Jobs  int64  `json:"jobs"`
	Due   int64  `json:"due"`
}

// PostgresCounts reads the selected schema without opening a producer or
// migrating River. The caller pins a tenant just as for other db commands.
func PostgresCounts(ctx context.Context, dsn string) ([]StateCount, error) {
	if dsn == "" {
		return nil, errors.New("jobs: database URL must not be empty")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("jobs: parse database URL")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		return nil, errors.New("jobs: cannot connect to the database")
	}
	defer conn.Close(ctx)
	var schema *string
	if err = conn.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		return nil, fmt.Errorf("jobs: resolve queue schema: %w", err)
	}
	if schema == nil {
		return nil, errors.New("jobs: no schema on the search_path exists")
	}
	table := pgx.Identifier{*schema, "river_job"}.Sanitize()
	rows, err := conn.Query(ctx, `SELECT state::text, count(*),
 count(*) FILTER (WHERE state IN ('available','scheduled','retryable') AND scheduled_at <= now())
 FROM `+table+` WHERE queue=$1 AND kind=$2 GROUP BY state ORDER BY state::text`, riverQueueName, riverArgs{}.Kind())
	if err != nil {
		return nil, fmt.Errorf("jobs: read queue counts: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[StateCount])
}
