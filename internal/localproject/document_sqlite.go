//go:build sqlite

package localproject

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

// Rela documents.
//
// A document is a single <name>.rela file: the project database, carrying the
// config and the data. It opens from wherever the user keeps it, like any
// other document.
//
// Each document also gets a private workspace under the user's config
// directory. It is the project root, and it holds no config files, so nothing
// on disk can shadow the config inside the document. Secrets live in the
// keychain and settings in the document (see hostconfig.go); the workspace
// is read only for a secrets.yaml, mail.yaml or ai.yaml an older version left
// there. SQLite's own lock and WAL files stay beside the document. Opening the file from its own folder instead
// would let a stray schema.yaml next to it win.

// documentExt is the extension of a rela document.
const documentExt = ".rela"

// workspaceMode keeps a document's workspace, which may hold an older
// secrets.yaml,
// private to the user.
const workspaceMode = 0o700

// documentsRoot is where document workspaces live. A variable so tests can
// point it at a temporary directory.
var documentsRoot = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Rela Desktop", "documents"), nil
}

// IsDocument reports whether path is a rela document: a regular file
// named *.rela. A *.rela directory is a project bundle, handled as a folder.
func IsDocument(path string) bool {
	if !strings.EqualFold(filepath.Ext(path), documentExt) {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// DocumentName is the name a document shows: its file name without .rela.
func DocumentName(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

// DocumentContext returns the project context for the document at path,
// creating its workspace. The file itself need not exist yet, which is what
// lets New from Template create one. The workspace is keyed by the
// document's path, so reopening a document finds its secrets and index again.
func DocumentContext(path string) (*project.Context, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err := documentsRoot()
	if err != nil {
		return nil, fmt.Errorf("locate document workspaces: %w", err)
	}
	sum := sha256.Sum256([]byte(abs))
	ws := filepath.Join(root, hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(filepath.Join(ws, project.CacheDir), workspaceMode); err != nil {
		return nil, fmt.Errorf("create document workspace: %w", err)
	}
	paths, atErr := project.At(ws, storage.NewSafeFS(storage.NewOsFS()))
	if atErr != nil {
		return nil, atErr
	}
	paths.DatabaseFile = abs
	return paths, nil
}

// HasMarkdownData reports whether dir holds entities to import.
func HasMarkdownData(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "entities"))
	return err == nil && info.IsDir()
}

// RemoveDatabaseFiles deletes a database this process just created, with
// SQLite's companion files.
func RemoveDatabaseFiles(path string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(path + suffix)
	}
}
