package appbuild

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"github.com/Sourcehaven-BV/rela/internal/storage"
)

// configTable is the database table of project files the sqlite recipe
// supplies (configsql.Loader).
type configTable interface {
	Load(ctx context.Context, name string) ([]byte, error)
	Put(ctx context.Context, name string, content []byte) error
	Delete(ctx context.Context, name string) error
}

// ConfigFiles is the project's editable configuration, as the Configure
// editor reads and writes it. Each write replaces one file atomically.
type ConfigFiles interface {
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, data []byte, perm os.FileMode) error
	Remove(path string) error
	MkdirAll(path string, perm os.FileMode) error
}

// ConfigFilesFor returns svc's editable configuration. On the sqlite build
// it layers the project directory over the database's project_files table,
// as the server reads them; elsewhere it is the project directory. A package
// function because Services is at its plimsoll cap.
func ConfigFilesFor(s *Services) (ConfigFiles, error) {
	disk, err := storage.NewRootedFS(s.fs, s.paths.Root)
	if err != nil {
		return nil, err
	}
	if s.base == nil || s.base.cfg.configTable == nil {
		return disk, nil
	}
	return &layeredConfigFiles{disk: disk, table: s.base.cfg.configTable}, nil
}

// layeredConfigFiles reads disk first, then the table. A write lands where
// the read resolves: a file on disk is replaced on disk, anything else in
// the table, so a table write is never hidden behind a file on disk.
type layeredConfigFiles struct {
	disk  *storage.RootedFS
	table configTable
}

func (l *layeredConfigFiles) onDisk(name string) (bool, error) {
	_, err := l.disk.Stat(name)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, err
	}
}

func (l *layeredConfigFiles) ReadFile(name string) ([]byte, error) {
	data, err := l.disk.ReadFile(name)
	if !errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	return l.table.Load(context.Background(), name)
}

func (l *layeredConfigFiles) WriteFile(name string, data []byte, perm os.FileMode) error {
	disk, err := l.onDisk(name)
	if err != nil {
		return err
	}
	if disk {
		return l.disk.WriteFile(name, data, perm)
	}
	return l.table.Put(context.Background(), name, data)
}

func (l *layeredConfigFiles) Remove(name string) error {
	disk, err := l.onDisk(name)
	if err != nil {
		return err
	}
	if disk {
		return l.disk.Remove(name)
	}
	return l.table.Delete(context.Background(), name)
}

// MkdirAll does nothing: the table has no directories, and a directory
// made on disk for a file the table will hold would only confuse a reader.
func (l *layeredConfigFiles) MkdirAll(string, os.FileMode) error { return nil }
