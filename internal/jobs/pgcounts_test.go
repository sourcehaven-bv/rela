//go:build postgres

package jobs_test

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/jobs"
)

func TestPostgresCounts(t *testing.T) {
	admin := os.Getenv("RELA_TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("requires PostgreSQL")
	}
	ctx := context.Background()
	dsn := schemaPinnedDSN(t, admin, "rela_job_counts_test")
	producer, err := jobs.NewPostgresProducer(ctx, discardLogger(), dsn)
	require.NoError(t, err)
	defer producer.Close(ctx)
	empty, err := jobs.PostgresCounts(ctx, dsn+"&pool_max_conns=3")
	require.NoError(t, err)
	require.Equal(t, []jobs.StateCount{}, empty)
	require.NoError(t, producer.Register("probe", func(context.Context, jobs.Job) error { return nil }))
	require.NoError(t, producer.Start(ctx))
	for range 4 {
		require.NoError(t, producer.Enqueue(ctx, jobs.Job{Kind: "probe", Retry: jobs.RetryBounded, Payload: map[string]any{"secret": "not in output"}}))
	}
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `UPDATE river_job SET state='retryable', scheduled_at=now()+interval '1 hour' WHERE id=(SELECT min(id) FROM river_job);
 UPDATE river_job SET queue='other' WHERE id=(SELECT max(id) FROM river_job);
 UPDATE river_job SET kind='other' WHERE id=(SELECT max(id) FROM river_job WHERE queue='rela')`)
	require.NoError(t, err)
	rows, err := jobs.PostgresCounts(ctx, dsn)
	require.NoError(t, err)
	require.Equal(t, []jobs.StateCount{{State: "available", Jobs: 1, Due: 1}, {State: "retryable", Jobs: 1}}, rows)
	other := schemaPinnedDSN(t, admin, "rela_job_counts_other")
	u, err := url.Parse(other)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", "rela_job_counts_other,rela_job_counts_test")
	u.RawQuery = q.Encode()
	_, err = jobs.PostgresCounts(ctx, u.String())
	require.Error(t, err)
}

func TestPostgresCountsBadDSN(t *testing.T) {
	for _, dsn := range []string{"", "postgres://secret%"} {
		_, err := jobs.PostgresCounts(context.Background(), dsn)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "secret")
	}
}
