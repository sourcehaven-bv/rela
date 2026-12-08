//go:build postgres

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/s3blob"
	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3cfg"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
)

// errNoObjectStorage is returned when a blobs command needs the bucket and
// $RELA_S3_BUCKET is unset.
var errNoObjectStorage = errors.New("no object storage configured: set " + s3cfg.EnvBucket +
	" (and the other RELA_S3_* variables)")

// withBlobMaintenance resolves the database like the other db commands and
// runs fn on a maintenance engine and the object storage configuration.
// With needObjects, a missing bucket configuration is an error; without it
// the engine gets no bucket.
func withBlobMaintenance(
	ctx context.Context, needObjects bool, fn func(*pgstore.BlobMaintenance, s3cfg.Config) error,
) error {
	cfg, ok, err := s3cfg.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	if needObjects && !ok {
		return errNoObjectStorage
	}
	//nolint:contextcheck // resolveDSN bounds its own lookups, as for every db command.
	db, err := resolveDSN(projectPath, tenantOrg)
	if err != nil {
		return err
	}
	defer db.release()
	var objects pgstore.BlobCollector
	if needObjects {
		client, newErr := s3blob.New(ctx, cfg)
		if newErr != nil {
			return newErr
		}
		fmt.Printf("Object storage: %s\n", client)
		objects = client
	}
	return pgstore.WithBlobMaintenanceDSN(ctx, db.dsn, objects, func(m *pgstore.BlobMaintenance) error {
		return fn(m, cfg)
	})
}

func runDBBlobsStatus(ctx context.Context) error {
	return withBlobMaintenance(ctx, false, func(m *pgstore.BlobMaintenance, _ s3cfg.Config) error {
		st, err := m.Status(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("Schema %s\n", st.Schema)
		fmt.Printf("  in database:       %d attachments, %d bytes\n", st.DBRows, st.DBBytes)
		fmt.Printf("  in object storage: %d attachments, %d bytes\n", st.ObjectRows, st.ObjectBytes)
		return nil
	})
}

func runDBBlobsMigrate(ctx context.Context, to string) error {
	return withBlobMaintenance(ctx, true, func(m *pgstore.BlobMaintenance, _ s3cfg.Config) error {
		move, label := m.MoveToObjects, "object storage"
		if to == "db" {
			move, label = m.MoveToDatabase, "the database"
		}
		res, err := move(ctx, func(done int, _ pgstore.BlobMoveResult) {
			if done%100 == 0 {
				fmt.Printf("  %d attachments handled\n", done)
			}
		})
		fmt.Printf("Moved %d attachments (%d bytes) to %s; skipped %d changed while running.\n",
			res.Moved, res.Bytes, label, res.Skipped)
		if err != nil {
			return fmt.Errorf("migration stopped; run the command again to resume: %w", err)
		}
		if res.Skipped > 0 {
			fmt.Println("Run the command again to move the skipped attachments.")
		}
		if to == "db" && res.Moved > 0 {
			fmt.Println("The objects are still in the bucket; run 'rela db blobs gc --min-age 0s' to delete them all.")
		}
		return nil
	})
}

func runDBBlobsGC(ctx context.Context, dryRun bool, minAge *time.Duration) error {
	return withBlobMaintenance(ctx, true, func(m *pgstore.BlobMaintenance, cfg s3cfg.Config) error {
		age := cfg.GCMinAge
		if minAge != nil {
			age = *minAge
		}
		res, err := m.CollectGarbage(ctx, pgstore.BlobGCOptions{DryRun: dryRun, MinAge: age})
		verb := "Deleted"
		if dryRun {
			verb = "Would delete"
		}
		fmt.Printf("Scanned %d objects older than %s. %s %d unreferenced objects.\n", res.Scanned, age, verb, res.Deleted)
		if res.Busy > 0 {
			fmt.Printf("Left %d objects a writer was using; the next run checks them again.\n", res.Busy)
		}
		if res.Foreign > 0 {
			fmt.Printf("Left %d keys that are not attachment objects alone.\n", res.Foreign)
		}
		return err
	})
}
