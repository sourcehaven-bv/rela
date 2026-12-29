package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"modernc.org/sqlite"
)

const (
	backupMode       = 0600
	backupChunkPages = 256
)

// CopyVerified copies committed pages, including WAL data, without migrating
// the source. It checks the standalone copy before publishing a new file.
// The destination directory must be trusted and support hard links.
func CopyVerified(ctx context.Context, source, destination string) error {
	src, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	dst, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if checkErr := unusedDestination(dst); checkErr != nil {
		return checkErr
	}
	dir, err := os.MkdirTemp(filepath.Dir(dst), ".rela-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	staged := filepath.Join(dir, "copy.db")
	if checkErr := copyPages(ctx, src, staged); checkErr != nil {
		return fmt.Errorf("copy SQLite pages: %w", checkErr)
	}
	if checkErr := verifyCopy(ctx, staged); checkErr != nil {
		return fmt.Errorf("verify SQLite copy: %w", checkErr)
	}
	if checkErr := os.Chmod(staged, backupMode); checkErr != nil {
		return checkErr
	}
	if checkErr := ctx.Err(); checkErr != nil {
		return checkErr
	}
	if checkErr := unusedDestination(dst); checkErr != nil {
		return checkErr
	}
	return os.Link(staged, dst)
}

func unusedDestination(path string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal", ".lock"} {
		if strings.HasSuffix(strings.ToLower(path), suffix) {
			return errors.New("reserved destination sidecar name")
		}
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal", ".lock"} {
		if _, err := os.Lstat(path + suffix); err == nil {
			return fmt.Errorf("destination or sidecar %q: %w", path+suffix, os.ErrExist)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func copyURI(path, query string) string {
	name := filepath.ToSlash(path)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	u := url.URL{Scheme: "file", Path: name, RawQuery: query}
	return u.String()
}

type backupSource interface {
	NewBackup(string) (*sqlite.Backup, error)
}

func copyPages(ctx context.Context, source, destination string) error {
	db, err := sql.Open("sqlite", copyURI(source, "mode=ro&_pragma=trusted_schema(OFF)"))
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driverConn any) (err error) {
		src, ok := driverConn.(backupSource)
		if !ok {
			return errors.New("SQLite driver has no online backup support")
		}
		b, err := src.NewBackup(copyURI(destination, "mode=rwc"))
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, b.Finish()) }()
		for more := true; more; {
			if checkErr := ctx.Err(); checkErr != nil {
				return checkErr
			}
			more, err = b.Step(backupChunkPages)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func verifyCopy(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", copyURI(path, "mode=ro&immutable=1&_pragma=trusted_schema(OFF)"))
	if err != nil {
		return err
	}
	defer db.Close()
	var version, tables int
	if checkErr := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); checkErr != nil {
		return checkErr
	}
	if checkErr := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema
 WHERE type='table' AND name IN ('entities','relations')`).Scan(&tables); checkErr != nil {
		return checkErr
	}
	if version < 1 || version > SchemaVersion() || tables != 2 {
		return errors.New("expected a versioned rela database")
	}
	var shape int
	if checkErr := db.QueryRowContext(ctx, `SELECT count(*) FROM (
 SELECT id, type, content FROM entities WHERE 0
 UNION ALL SELECT from_id, rel_type, to_id FROM relations WHERE 0)`).Scan(&shape); checkErr != nil {
		return fmt.Errorf("invalid rela database columns: %w", checkErr)
	}
	var result string
	if checkErr := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); checkErr != nil {
		return checkErr
	}
	if result != "ok" {
		return errors.New("SQLite integrity check failed")
	}
	return nil
}
