//go:build sqlite

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// databasePath locates the project's SQLite file the same way appbuild does.
func databasePath() (string, error) {
	paths, err := project.Discover("", storage.NewSafeFS(storage.NewOsFS()))
	if err != nil {
		return "", err
	}
	return appbuild.DatabasePath(paths), nil
}

// runDBMigrate carries the database forward to the shape this binary expects.
func runDBMigrate() error {
	path, err := databasePath()
	if err != nil {
		return err
	}
	ctx := context.Background()

	before, target, err := sqlitedb.Status(ctx, path)
	if err != nil {
		return err
	}
	if before >= target {
		fmt.Printf("Database is up to date (schema version %d).\n", before)
		return nil
	}

	// Connecting IS migrating: sqlitedb.Open runs the ladder. Going
	// through it rather than exposing a separate migrate entry point keeps one
	// migration path, so an operator running this command and a server
	// starting up execute exactly the same code and cannot drift apart.
	conn, err := sqlitedb.Open(ctx, sqlitedb.Options{Path: path})
	if err != nil {
		return err
	}
	if err := conn.Close(); err != nil {
		return err
	}

	// Report the target constant rather than re-reading. Connect succeeded, so
	// the database IS at that version; a third open would only add a TOCTOU
	// window and one more way for a command that already worked to return an
	// error.
	fmt.Printf("Applied migrations: schema version %d → %d.\n", before, target)
	return nil
}

// runDBStatus reports current vs expected schema version. Exits non-zero when
// the database is behind, so CI can gate on it — matching the postgres build.
//
// Status reads the stamp without migrating (it opens read-only and takes no
// single-writer lock), so "behind" is a state this can genuinely report — and
// reporting it does not require the server to be stopped.
func runDBStatus() error {
	path, err := databasePath()
	if err != nil {
		return err
	}
	current, target, err := sqlitedb.Status(context.Background(), path)
	if err != nil {
		return err
	}
	if current < target {
		fmt.Printf("Database is BEHIND: schema version %d, binary expects %d.\n", current, target)
		fmt.Println("Run 'rela db migrate' to apply pending migrations.")
		os.Exit(1)
	}
	fmt.Printf("Database is up to date (schema version %d).\n", current)
	return nil
}

// runDBReconcile converges (or, with dryRun, reports) the derived query and
// list indexes (TKT-B51CYD). A dry run with drift exits non-zero, matching the
// postgres build's CI gate. showValues has no effect: this build derives no
// unique constraints, so there are no duplicate values to show.
func runDBReconcile(dryRun, _ bool) error {
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover("", fs)
	if err != nil {
		return err
	}
	fmt.Printf("Reconciling derived indexes for %s\n", paths.Root)
	outcomes, err := appbuild.ReconcileDerivedIndexes(context.Background(), fs, paths,
		store.ReconcileOptions{DryRun: dryRun})
	if errors.Is(err, appbuild.ErrNoDatabase) {
		// Not drift: startup creates the database and its indexes together.
		fmt.Println("No database yet; startup will create it with its derived indexes.")
		return nil
	}
	if err != nil {
		return err
	}
	if printDerivedDrift(outcomes, dryRun) && dryRun {
		os.Exit(1)
	}
	return nil
}

// runDBLoad stores the config files under from (default: the project root)
// in the project's database, replacing what it carried. With data it first
// imports the markdown data under from.
func runDBLoad(ctx context.Context, from string, data, force bool) error {
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover("", fs)
	if err != nil {
		return err
	}
	if from == "" {
		from = paths.Root
	}
	// Collected before anything is written: an import that commits and is
	// then followed by a config refusal could not simply be re-run.
	files, err := appbuild.CollectProjectConfig(fs, from)
	if err != nil {
		return err
	}
	sink, err := audit.NewFilesystem(filepath.Join(paths.CacheDir, "audit"))
	if err != nil {
		return fmt.Errorf("build audit sink: %w", err)
	}
	if data {
		rep, importErr := appbuild.ImportMarkdownData(ctx, fs, paths, from,
			appbuild.DataImportOptions{Force: force, Audit: sink})
		printImportFindings(os.Stdout, rep)
		if importErr != nil {
			return importErr
		}
		fmt.Printf("Imported %s.\n", importedCounts(rep))
		fmt.Println("Run 'rela analyze': the import copies rows as they are and does not validate them.")
	}
	names, err := appbuild.StoreProjectConfig(ctx, paths, files,
		appbuild.ConfigImportOptions{Source: from, Audit: sink})
	if err != nil {
		return err
	}
	for _, name := range names {
		fmt.Println("  " + name)
	}
	fmt.Printf("Stored %d config files in %s.\n", len(names), appbuild.DatabasePath(paths))
	return nil
}

// runDBDump writes the config stored in the project's database into dir,
// and with data the entities, relations and attachments too.
//
// Config goes first because its dump checks every target before writing
// any; the data export then refuses on its own if dir already holds data.
func runDBDump(dir string, data, force bool) error {
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover("", fs)
	if err != nil {
		return err
	}
	ctx := context.Background()
	names, err := appbuild.DumpProjectConfig(ctx, fs, paths, dir, force)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		fmt.Println("The database carries no config files.")
	} else {
		for _, name := range names {
			fmt.Println("  " + name)
		}
		fmt.Printf("Wrote %d config files to %s.\n", len(names), dir)
	}
	if data {
		sum, err := appbuild.ExportMarkdownData(ctx, fs, paths, dir)
		if err != nil {
			return err
		}
		fmt.Printf("Wrote %s to %s.\n", sum, dir)
	}
	return nil
}
