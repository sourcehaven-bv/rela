//go:build sqlite

package localproject

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/fsimport"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

// hasProjectDatabase reports whether dir holds a project database. A project
// whose config lives in its database has no schema file on disk, so this is
// what makes such a directory recognizable as a project.
func hasProjectDatabase(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	info, err := os.Lstat(appbuild.DatabasePath(&project.Context{CacheDir: filepath.Join(abs, project.CacheDir)}))
	return err == nil && info.Mode().IsRegular()
}

// databaseOp is one import or export against a project's database. It
// returns a one-line summary for the user.
type databaseOp func(ctx context.Context, fsys storage.FS, paths *project.Context) (string, error)

// RunDatabaseOp runs the named import or export against the closed project
// opened from path, with dir as the folder it reads or writes.
func RunDatabaseOp(ctx context.Context, op DatabaseOp, path, dir string) (string, error) {
	build, ok := databaseOps[op]
	if !ok {
		return "", fmt.Errorf("unknown database action %d", op)
	}
	fsys, paths, err := discoverProject(path)
	if err != nil {
		return "", err
	}
	summary, err := build(dir)(ctx, fsys, paths)
	return summary, inUse(err)
}

// databaseOps builds each [DatabaseOp].
var databaseOps = map[DatabaseOp]func(dir string) databaseOp{
	ImportConfigOp: importConfig,
	ExportConfigOp: exportConfig,
	ImportDataOp:   importData,
	ExportDataOp:   exportData,
}

// importConfig stores the config files in dir in the project's database,
// replacing the config it carried.
func importConfig(dir string) databaseOp {
	return func(ctx context.Context, fsys storage.FS, paths *project.Context) (string, error) {
		names, err := appbuild.LoadProjectConfig(ctx, fsys, paths, dir,
			appbuild.ConfigImportOptions{Audit: desktopAudit})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Stored %d config files in the database.", len(names)), nil
	}
}

// exportConfig writes the config the database carries into dir, refusing to
// overwrite a file that is already there.
func exportConfig(dir string) databaseOp {
	return func(ctx context.Context, fsys storage.FS, paths *project.Context) (string, error) {
		names, err := appbuild.DumpProjectConfig(ctx, fsys, paths, dir, false)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Wrote %d config files to %s.", len(names), dir), nil
	}
}

// importData copies the markdown data in dir into the project's database,
// which must hold no entities yet.
func importData(dir string) databaseOp {
	return func(ctx context.Context, fsys storage.FS, paths *project.Context) (string, error) {
		rep, err := appbuild.ImportMarkdownData(ctx, fsys, paths, dir, appbuild.DataImportOptions{Audit: desktopAudit})
		if err != nil {
			return "", importError(rep, err)
		}
		msg := fmt.Sprintf("Imported %d entities, %d relations, %d attachments and %d comments.",
			rep.Entities, rep.Relations, rep.Attachments, rep.Comments)
		if n := len(rep.Skipped); n > 0 {
			msg += fmt.Sprintf(" %d files were not copied.", n)
		}
		return msg, nil
	}
}

// exportData writes the database's data as a markdown project into dir.
func exportData(dir string) databaseOp {
	return func(ctx context.Context, fsys storage.FS, paths *project.Context) (string, error) {
		sum, err := appbuild.ExportMarkdownData(ctx, fsys, paths, dir)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Exported %s to %s.", sum, dir), nil
	}
}

// importError adds the import's problems to err, so the dialog says what to
// fix rather than only that the import failed.
func importError(rep *fsimport.Report, err error) error {
	if rep == nil || len(rep.Errors) == 0 {
		return err
	}
	const shown = 10
	list, more := rep.Errors, ""
	if len(list) > shown {
		more = fmt.Sprintf("\n…and %d more", len(list)-shown)
		list = list[:shown]
	}
	return fmt.Errorf("%w:\n- %s%s", err, strings.Join(list, "\n- "), more)
}
