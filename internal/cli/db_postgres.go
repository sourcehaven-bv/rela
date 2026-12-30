//go:build postgres

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	relaerrors "github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/queryplan"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
	"github.com/Sourcehaven-BV/rela/internal/tenant"
)

// dbTarget is the database a db command acts on.
type dbTarget struct {
	dsn string
	// root is the project the command runs in; "" outside a project.
	root string
	// release ends the command's hold on the target; callers defer it.
	release func()
}

// resolveDSN returns the database the db commands act on, for the project
// startDir belongs to and the tenant org names. The DSN is env-only (no
// flag) so the credential never appears in process listings or shell
// history.
//
// Without tenant mode it is $RELA_DATABASE_URL, as before, unless that
// database serves tenants ([tenant.CheckBareTarget]). In tenant mode
// it is the DSN of the tenant org names (TKT-M3SHYE0), and the tenant's
// schema is pinned first: checked to exist and locked shared until release,
// and watched like any tenant command ([watchTenant]).
// Without the check a schema that does not exist yet would be skipped by
// `search_path`, and a migration would create its tables in `public`.
func resolveDSN(startDir, org string) (dbTarget, error) {
	return resolveDSNContext(context.Background(), startDir, org)
}

func resolveDSNContext(ctx context.Context, startDir, org string) (dbTarget, error) {
	choice, err := selectTenantContext(ctx, startDir, org, os.Getenv)
	if err != nil {
		return dbTarget{}, err
	}
	if !choice.tenantMode {
		dsn := os.Getenv("RELA_DATABASE_URL")
		if dsn == "" {
			return dbTarget{}, errors.New("no database URL: set RELA_DATABASE_URL")
		}
		if guardErr := tenant.CheckBareTarget(ctx, dsn); guardErr != nil {
			return dbTarget{}, guardErr
		}
		return dbTarget{dsn: dsn, root: choice.root, release: func() {}}, nil
	}
	t := choice.tenant
	pin, err := tenant.Pin(ctx, t)
	if err != nil {
		return dbTarget{}, fmt.Errorf("tenant %q: %w", t.OrgID, err)
	}
	stop, err := watchTenant(ctx, t.OrgID)
	if err != nil {
		_ = pin.Close()
		return dbTarget{}, fmt.Errorf("tenant %q: %w", t.OrgID, err)
	}
	return dbTarget{dsn: t.DSN, root: choice.root, release: func() { stop(); _ = pin.Close() }}, nil
}

// runDBMigrate applies pending migrations (postgres build). Pool construction
// lives in pgstore (MigrateDSN/StatusDSN) so the CLI doesn't depend on pgx.
func runDBMigrate() error {
	db, err := resolveDSN(projectPath, tenantOrg)
	if err != nil {
		return err
	}
	defer db.release()
	resolved := db.dsn
	ctx := context.Background()
	before, target, err := pgstore.StatusDSN(ctx, resolved)
	if err != nil {
		return err
	}
	if before >= target {
		fmt.Printf("Database is up to date (schema version %d).\n", before)
		return nil
	}
	if err := pgstore.MigrateDSN(ctx, resolved); err != nil {
		return err
	}
	fmt.Printf("Applied migrations: schema version %d → %d.\n", before, target)
	return nil
}

// runDBStatus reports current vs target schema version. Exits non-zero when the
// database is behind, so CI can gate on it.
func runDBStatus() error {
	db, err := resolveDSN(projectPath, tenantOrg)
	if err != nil {
		return err
	}
	defer db.release()
	resolved := db.dsn
	current, target, err := pgstore.StatusDSN(context.Background(), resolved)
	if err != nil {
		return err
	}
	if current < target {
		fmt.Printf("Database is BEHIND: schema version %d, binary expects %d.\n", current, target)
		fmt.Println("Run 'rela db migrate' to apply pending migrations.")
		return relaerrors.NewExitError(1)
	}
	fmt.Printf("Database is up to date (schema version %d).\n", current)

	// Also report derived-schema drift (unique indexes vs the metamodel). This
	// is INFORMATIONAL: it never changes the exit code (a config edit against
	// dirty data must not brick a health check). The strict gate lives on
	// `rela db reconcile --dry-run`.
	if specs, _, ok := loadDerivedSpecs(db.root); ok {
		outcomes, err := pgstore.ReconcileDSN(
			context.Background(), resolved, specs, store.ReconcileOptions{DryRun: true})
		switch {
		case errors.Is(err, pgstore.ErrReconcileBusy):
			fmt.Println("Derived schema: a reconcile is in progress; skipped.")
			return nil
		case err != nil:
			fmt.Printf("Derived schema: could not check (%v).\n", err)
			return nil
		}
		printDerivedDrift(outcomes, false)
	}
	return nil
}

// runDBReconcile converges (or, with dryRun, reports) the derived schema:
// partial unique indexes synthesized from the metamodel's `unique: true`
// properties. On --dry-run it exits non-zero if the live schema differs from
// the metamodel, so it can gate a deploy/CI step.
func runDBReconcile(dryRun, showValues bool) error {
	db, err := resolveDSN(projectPath, tenantOrg)
	if err != nil {
		return err
	}
	defer db.release()
	resolved := db.dsn
	specs, schemaPath, ok := loadDerivedSpecs(db.root)
	if !ok {
		return errors.New("could not load project configuration to derive database indexes; " +
			"run this from a project directory")
	}
	// Echo which schema the constraints are derived from: reconcile mutates the
	// shared database toward THIS file, so an operator running from the wrong
	// checkout must be able to see it (RR-0USU3N).
	fmt.Printf("Reconciling derived schema from %s\n", schemaPath)
	outcomes, err := pgstore.ReconcileDSN(context.Background(), resolved, specs,
		store.ReconcileOptions{DryRun: dryRun, ShowValues: showValues})
	if errors.Is(err, pgstore.ErrReconcileBusy) {
		fmt.Println("Another reconcile is in progress for this schema; try again shortly.")
		return nil
	}
	if err != nil {
		return err
	}
	drift := printDerivedDrift(outcomes, dryRun)
	if dryRun && drift {
		return relaerrors.NewExitError(1)
	}
	return nil
}

// loadDerivedSpecs returns, for the project at root, unique constraints plus
// indexes derived from valid static data-entry queries. ok is false when the
// complete desired set cannot be loaded; callers must not reconcile a partial
// set because that could drop still-desired owned indexes.
func loadDerivedSpecs(root string) (specs []store.DerivedObjectSpec, schemaPath string, ok bool) {
	if root == "" {
		return nil, "", false
	}
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fs)
	if err != nil {
		return nil, "", false
	}
	meta, _, err := metamodel.NewFSLoader(fs, paths.SchemaPath).Load(context.Background())
	if err != nil {
		return nil, "", false
	}
	specs = append(specs, queryplan.UniqueSpecs(meta)...)
	configPath := filepath.Join(paths.Root, dataentryconfig.ConfigFile)
	data, err := fs.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) && config.CheckRenamed(paths.Root, dataentryconfig.ConfigFile) == nil {
			return specs, paths.SchemaPath, true
		}
		return nil, "", false
	}
	querySpecs, err := queryplan.LoadStaticIndexSpecs(data, meta)
	if err != nil {
		return nil, "", false
	}
	specs = append(specs, querySpecs...)
	return specs, paths.SchemaPath, true
}

// errDBConfigSQLiteOnly is returned by the config commands on the postgres
// build: carrying config in the database is a SQLite feature (FEAT-UP14BT);
// the postgres counterpart is TKT-9VYDPY.
var errDBConfigSQLiteOnly = errors.New(
	"'db load' and 'db dump' carry project config in a SQLite database; " +
		"use the SQLite build (rela-sqlite)")

func runDBLoad(context.Context, string, bool, bool) error { return errDBConfigSQLiteOnly }

func runDBDump(string, bool, bool) error { return errDBConfigSQLiteOnly }
