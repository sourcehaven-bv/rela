//go:build sqlite

package localbackend

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/config/configsql"
	"github.com/Sourcehaven-BV/rela/internal/fsimport"
	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

// NewDocument creates a document at dest from the project in
// templateDir: its config, and its markdown data when it has any. dest must
// not exist. The template is read before the file exists, so a bad
// template creates nothing; a failed creation removes what it wrote.
func NewDocument(ctx context.Context, templateDir, dest string) (err error) {
	if _, statErr := os.Lstat(dest); statErr == nil {
		return fmt.Errorf("%s already exists; choose a new name", filepath.Base(dest))
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}
	paths, err := localproject.DocumentContext(dest)
	if err != nil {
		return err
	}
	fsys := storage.NewSafeFS(storage.NewOsFS())

	files, err := appbuild.CollectProjectConfig(fsys, templateDir)
	if err != nil {
		return err
	}
	if _, ok := files["schema.yaml"]; !ok {
		return fmt.Errorf("%s has no schema.yaml to start from", templateDir)
	}

	defer func() {
		if err != nil {
			localproject.RemoveDatabaseFiles(dest)
		}
	}()
	if localproject.HasMarkdownData(templateDir) {
		rep, importErr := appbuild.ImportMarkdownData(ctx, fsys, paths, templateDir,
			appbuild.DataImportOptions{Audit: desktopAudit})
		if importErr != nil {
			err = importError(rep, importErr)
			return err
		}
	}
	_, err = appbuild.StoreProjectConfig(ctx, paths, files,
		appbuild.ConfigImportOptions{Source: templateDir, Audit: desktopAudit})
	return err
}

// storeDocumentConfig stores one config file inside the document at path.
func storeDocumentConfig(ctx context.Context, path, name string, content []byte) error {
	paths, err := localproject.DocumentContext(path)
	if err != nil {
		return err
	}
	return appbuild.PutProjectConfigFile(ctx, paths, name, content)
}

// RenameOldConfig renames each config file that the database of the closed
// project opened from path stores under its old name only, such as
// data-entry.yaml to app.yaml. It reports whether it renamed one. A project
// without a database has nothing to rename, and a file on disk under the old
// name is left to the user, because the disk copy is read first.
func RenameOldConfig(ctx context.Context, path string) (bool, error) {
	_, paths, err := localproject.DiscoverProject(path)
	if err != nil {
		return false, err
	}
	renamed := false
	for _, name := range config.RenamedNames() {
		old, _ := config.RenamedFrom(name)
		if err := config.CheckRenamed(paths.Root, name); err != nil {
			return false, err
		}
		err := appbuild.RenameProjectConfigFile(ctx, paths, old, name)
		switch {
		case err == nil:
			renamed = true
		case errors.Is(err, appbuild.ErrNoDatabase):
			return false, nil
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, configsql.ErrStoredExists):
		default:
			return renamed, localproject.InUse(err)
		}
	}
	return renamed, nil
}

// databaseOp is one import or export against a project's database. It
// returns a one-line summary for the user.
type databaseOp func(ctx context.Context, fsys storage.FS, paths *project.Context) (string, error)

// runDatabaseOp runs build against the closed project opened from path,
// with dir as the folder it reads or writes. The project's exclusive lock
// refuses a project still open with [localproject.ErrInUse].
func runDatabaseOp(ctx context.Context, build func(dir string) databaseOp, path, dir string) (string, error) {
	fsys, paths, err := localproject.DiscoverProject(path)
	if err != nil {
		return "", err
	}
	summary, err := build(dir)(ctx, fsys, paths)
	return summary, localproject.InUse(err)
}

// The database actions of the File menu, each run against the closed
// project opened from path.
func ImportConfig(ctx context.Context, path, dir string) (string, error) {
	return runDatabaseOp(ctx, importConfig, path, dir)
}

func ExportConfig(ctx context.Context, path, dir string) (string, error) {
	return runDatabaseOp(ctx, exportConfig, path, dir)
}

func ImportData(ctx context.Context, path, dir string) (string, error) {
	return runDatabaseOp(ctx, importData, path, dir)
}

func ExportData(ctx context.Context, path, dir string) (string, error) {
	return runDatabaseOp(ctx, exportData, path, dir)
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
