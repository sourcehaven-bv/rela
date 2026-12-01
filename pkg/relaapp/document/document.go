// Package document works with rela documents (a project in one .rela
// file) and moves config and data between a project database and plain
// files. Documents need the sqlite build; [Supported] says whether this
// build has it.
//
// The import and export functions open the project themselves and take
// its exclusive lock, so the caller closes an open project first. A
// project still open fails with [ErrInUse].
package document

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/localproject"
)

// ErrInUse is returned when another window or process holds the project.
var ErrInUse = localproject.ErrInUse

// Report is the outcome of an import or export.
type Report struct {
	// Summary says what was moved, for the user.
	Summary string
}

// Supported reports whether this build can open .rela documents.
func Supported() bool { return localproject.DocumentsSupported() }

// IsDocument reports whether path is a .rela document.
func IsDocument(path string) bool { return localproject.IsDocument(path) }

// Name is the name of the document at path, for titles and menus.
func Name(path string) string { return localproject.DocumentName(path) }

// Create makes a new document at dest from the project in templateDir. It
// refuses a dest that exists and removes what it made when it fails.
func Create(ctx context.Context, templateDir, dest string) error {
	return localproject.NewDocumentFromTemplate(ctx, templateDir, dest)
}

// ImportConfig reads schema and config files from dir into the database of
// the project at opened.
func ImportConfig(ctx context.Context, opened, dir string) (Report, error) {
	return run(ctx, localproject.ImportConfigOp, opened, dir)
}

// ExportConfig writes the config of the project at opened to dir as files.
func ExportConfig(ctx context.Context, opened, dir string) (Report, error) {
	return run(ctx, localproject.ExportConfigOp, opened, dir)
}

// ImportData reads entity and relation files from dir into the project at
// opened.
func ImportData(ctx context.Context, opened, dir string) (Report, error) {
	return run(ctx, localproject.ImportDataOp, opened, dir)
}

// ExportData writes the entities and relations of the project at opened
// to dir as files.
func ExportData(ctx context.Context, opened, dir string) (Report, error) {
	return run(ctx, localproject.ExportDataOp, opened, dir)
}

// run runs op and wraps its summary.
func run(ctx context.Context, op localproject.DatabaseOp, opened, dir string) (Report, error) {
	summary, err := localproject.RunDatabaseOp(ctx, op, opened, dir)
	return Report{Summary: summary}, err
}
