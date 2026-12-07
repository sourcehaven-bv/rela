//go:build !postgres

package cli

import (
	"context"
	"errors"
	"time"
)

// errBlobsPostgresOnly is returned by `rela db blobs` outside the postgres
// build, the only one that can keep attachment bytes in object storage.
var errBlobsPostgresOnly = errors.New("'db blobs' manages attachment bytes in S3 object storage, " +
	"which only the PostgreSQL build (rela-postgres) supports")

func runDBBlobsStatus(context.Context) error { return errBlobsPostgresOnly }

func runDBBlobsMigrate(context.Context, string) error { return errBlobsPostgresOnly }

func runDBBlobsGC(context.Context, bool, *time.Duration) error { return errBlobsPostgresOnly }
