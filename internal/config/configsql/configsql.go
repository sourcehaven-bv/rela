// Package configsql serves a project's operator-authored config — schema.yaml,
// app.yaml, acl.yaml, scripts/, templates/, custom/ — from a SQL table
// rather than from files on disk. It is what lets a single database file be a
// complete, shippable rela project rather than the data half of one.
//
// It is NOT part of any storage backend. Nothing here touches an entity, a
// relation or a graph; it takes a *sql.DB and reads rows keyed by path. That
// separation is the point: config and data merely share a file, and a store's
// job is the graph. Keeping this out of the store also keeps the backend the
// conformance suite describes — the minimal one — actually minimal.
//
// The handle is supplied by whoever opened the database; sqlitestore.Conn.DB
// hands one out before a store exists, which is the ordering config needs
// (the metamodel loads before anything that consumes a metamodel).
package configsql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/config"
)

// timeFmt is the on-disk timestamp format: RFC3339Nano, timezone retained.
// It differs from the store's fixed-width sqlitedb.TimeFormat on purpose: this
// column is only read back, never compared in SQL, so its width does not matter.
const timeFmt = time.RFC3339Nano

// Loader reads config from the project_files table. It implements
// [config.Loader], declared rather than merely structural — this package may
// import config, being a config package rather than a storage one.
//
// Nil: [New] rejects a nil handle; a nil *Loader is a programming error.
type Loader struct {
	db *sql.DB
}

var (
	_ config.Loader    = (*Loader)(nil)
	_ config.Stater    = (*Loader)(nil)
	_ config.DirLister = (*Loader)(nil)
)

// New returns a Loader over db.
//
// The caller owns db and must not hand over a handle it will close first —
// this borrows the connection, it does not take ownership of it.
func New(db *sql.DB) (*Loader, error) {
	if db == nil {
		return nil, errors.New("configsql: a non-nil database handle is required")
	}
	return &Loader{db: db}, nil
}

// Load returns the bytes stored at name.
//
// Errors: an absent row returns an [fs.ErrNotExist]-compatible error. That is
// the contract every config consumer branches on — a layered loader falls
// through to the next source on exactly this error and on nothing else, so a
// different error here would make a baked-in file shadow the one on disk.
func (l *Loader) Load(ctx context.Context, name string) ([]byte, error) {
	if err := validatePath(name); err != nil {
		return nil, err
	}
	var content []byte
	err := l.db.QueryRowContext(ctx,
		`SELECT content FROM project_files WHERE path = ?`, name,
	).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		if old, renamed := config.RenamedFrom(name); renamed {
			if _, oerr := l.Load(ctx, old); oerr == nil {
				return nil, config.RenamedStoredError(old, name)
			}
		}
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if err != nil {
		return nil, fmt.Errorf("configsql: read project file %q: %w", name, err)
	}
	return content, nil
}

// List returns the sorted names stored directly under dir, without the dir
// prefix and without descending into subdirectories.
//
// An absent directory lists EMPTY with a nil error, matching the filesystem
// loader. The asymmetry is load-bearing on the consuming side: a project
// legitimately has no scripts/, while an unreadable one reported as "nothing
// here" would silently drop operator-authored config — so only absence is
// forgiven and every real error surfaces.
//
// Paths are flat keys, so "directly under" is a literal prefix match with no
// further separator. A GLOB would be the obvious shortcut and is avoided
// deliberately: the caller's dir would become a pattern, so a directory named
// with a `*`, `?` or `[` would silently match the wrong rows.
func (l *Loader) List(ctx context.Context, dir string) ([]string, error) {
	if err := validatePath(dir); err != nil {
		return nil, err
	}
	prefix := dir + "/"
	rows, err := l.db.QueryContext(ctx,
		// Compared as bytes: substr on TEXT counts characters, len counts bytes.
		`SELECT path FROM project_files WHERE substr(CAST(path AS BLOB), 1, ?) = CAST(? AS BLOB)`,
		len(prefix), prefix)
	if err != nil {
		return nil, fmt.Errorf("configsql: list project files under %q: %w", dir, err)
	}
	defer func() { _ = rows.Close() }()

	var names []string
	for rows.Next() {
		var path string
		if scanErr := rows.Scan(&path); scanErr != nil {
			return nil, fmt.Errorf("configsql: list project files under %q: %w", dir, scanErr)
		}
		rest := path[len(prefix):]
		if strings.Contains(rest, "/") {
			continue // a deeper path, not an entry of this directory
		}
		names = append(names, rest)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("configsql: list project files under %q: %w", dir, err)
	}
	// Sorted here rather than by the query: the order is part of this method's
	// contract (a script chain's execution order depends on it), so it must
	// not rest on SQLite's collation happening to agree with Go's.
	slices.Sort(names)
	return names, nil
}

// Stat reports the size and last write time of the file stored at name. An
// absent row is an [fs.ErrNotExist]-compatible error, as for [Loader.Load].
func (l *Loader) Stat(ctx context.Context, name string) (fs.FileInfo, error) {
	if err := validatePath(name); err != nil {
		return nil, err
	}
	var (
		size    int64
		updated string
	)
	err := l.db.QueryRowContext(ctx,
		`SELECT length(content), updated_at FROM project_files WHERE path = ?`, name,
	).Scan(&size, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	if err != nil {
		return nil, fmt.Errorf("configsql: stat project file %q: %w", name, err)
	}
	// An unparseable time is the zero time: it only feeds cache validators,
	// and a file that is otherwise readable must not fail over it.
	modTime, _ := time.Parse(timeFmt, updated)
	return fileInfo{name: path.Base(name), size: size, modTime: modTime}, nil
}

// Dirs returns the sorted names of the directories directly under dir: the
// next path segment of every stored path below dir that has one. An absent
// directory lists empty with a nil error.
func (l *Loader) Dirs(ctx context.Context, dir string) ([]string, error) {
	if err := validatePath(dir); err != nil {
		return nil, err
	}
	prefix := dir + "/"
	rows, err := l.db.QueryContext(ctx,
		// Compared as bytes: substr on TEXT counts characters, len counts bytes.
		`SELECT path FROM project_files WHERE substr(CAST(path AS BLOB), 1, ?) = CAST(? AS BLOB)`,
		len(prefix), prefix)
	if err != nil {
		return nil, fmt.Errorf("configsql: list directories under %q: %w", dir, err)
	}
	defer func() { _ = rows.Close() }()

	seen := map[string]bool{}
	for rows.Next() {
		var p string
		if scanErr := rows.Scan(&p); scanErr != nil {
			return nil, fmt.Errorf("configsql: list directories under %q: %w", dir, scanErr)
		}
		if sub, _, deeper := strings.Cut(p[len(prefix):], "/"); deeper {
			seen[sub] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("configsql: list directories under %q: %w", dir, err)
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

// fileInfo is the fs.FileInfo [Loader.Stat] reports.
type fileInfo struct {
	name    string
	size    int64
	modTime time.Time
}

func (f fileInfo) Name() string       { return f.name }
func (f fileInfo) Size() int64        { return f.size }
func (f fileInfo) Mode() fs.FileMode  { return readOnlyFileMode }
func (f fileInfo) ModTime() time.Time { return f.modTime }
func (f fileInfo) IsDir() bool        { return false }
func (f fileInfo) Sys() any           { return nil }

// readOnlyFileMode is the mode a stored file reports. Writes go through
// [Loader.Put] and [Loader.Delete], not through the file handle.
const readOnlyFileMode fs.FileMode = 0o444

// Put stores content at name, replacing whatever was there.
//
// `rela db load` uses [Loader.Replace] to load the whole set. The Configure
// editor writes single files with Put and removes them with [Loader.Delete],
// for config that lives in the table rather than on disk.
//
// Put is on the same type as Load rather than split behind a second
// interface: a caller that only reads config is handed a [config.Loader], and
// that interface has no Put, so the read-only view is already the default one.
func (l *Loader) Put(ctx context.Context, name string, content []byte) error {
	if err := validatePath(name); err != nil {
		return err
	}
	_, err := l.db.ExecContext(ctx,
		`INSERT INTO project_files (path, content, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(path) DO UPDATE SET content = excluded.content,
		                                 updated_at = excluded.updated_at`,
		name, content, time.Now().UTC().Format(timeFmt))
	if err != nil {
		return fmt.Errorf("configsql: write project file %q: %w", name, err)
	}
	return nil
}

// ErrNotStored is returned by [Loader.Rename] when the old name is not
// stored. It matches [fs.ErrNotExist].
var ErrNotStored = fmt.Errorf("configsql: project file not stored: %w", fs.ErrNotExist)

// ErrStoredExists is returned by [Loader.Rename] when the new name is
// already stored.
var ErrStoredExists = errors.New("configsql: project file already stored")

// Rename moves the stored file from to to, in one statement that never
// replaces a stored to. A from that is not stored returns [ErrNotStored],
// a stored to [ErrStoredExists].
func (l *Loader) Rename(ctx context.Context, from, to string) error {
	for _, name := range []string{from, to} {
		if err := validatePath(name); err != nil {
			return err
		}
	}
	res, err := l.db.ExecContext(ctx,
		`UPDATE project_files SET path = ?, updated_at = ?
		 WHERE path = ? AND NOT EXISTS (SELECT 1 FROM project_files WHERE path = ?)`,
		to, time.Now().UTC().Format(timeFmt), from, to)
	if err != nil {
		return fmt.Errorf("configsql: rename project file %q: %w", from, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("configsql: rename project file %q: %w", from, err)
	}
	if n == 1 {
		return nil
	}
	var one int
	err = l.db.QueryRowContext(ctx, `SELECT 1 FROM project_files WHERE path = ?`, from).Scan(&one)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: %q", ErrNotStored, from)
	case err != nil:
		return fmt.Errorf("configsql: rename project file %q: %w", from, err)
	}
	return fmt.Errorf("%w: %q", ErrStoredExists, to)
}

// Delete removes the stored file name. A name that is not stored is not
// an error. It backs the Configure editor, which puts back a file it added
// when a save fails.
func (l *Loader) Delete(ctx context.Context, name string) error {
	if err := validatePath(name); err != nil {
		return err
	}
	if _, err := l.db.ExecContext(ctx, `DELETE FROM project_files WHERE path = ?`, name); err != nil {
		return fmt.Errorf("configsql: delete project file %q: %w", name, err)
	}
	return nil
}

// Replace makes files the complete stored set, in one transaction: every
// path not in files is removed and every path in it is written. It backs
// `rela db load`.
//
// A set replace rather than a sequence of [Loader.Put] calls, because config
// is loaded as a set: a script deleted on disk must not live on in the
// database, where the layered loader would keep serving it. One transaction,
// because a half-replaced set would pair a new schema with old scripts.
//
// Every name is validated before anything is written, so an invalid name
// leaves the stored set untouched.
func (l *Loader) Replace(ctx context.Context, files map[string][]byte) (err error) {
	names := make([]string, 0, len(files))
	for name := range files {
		if vErr := validatePath(name); vErr != nil {
			return fmt.Errorf("%w: %q", vErr, name)
		}
		names = append(names, name)
	}
	slices.Sort(names)

	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("configsql: replace project files: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, `DELETE FROM project_files`); err != nil {
		return fmt.Errorf("configsql: replace project files: %w", err)
	}
	now := time.Now().UTC().Format(timeFmt)
	for _, name := range names {
		if _, err = tx.ExecContext(ctx,
			`INSERT INTO project_files (path, content, updated_at) VALUES (?, ?, ?)`,
			name, files[name], now); err != nil {
			return fmt.Errorf("configsql: write project file %q: %w", name, err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("configsql: replace project files: %w", err)
	}
	return nil
}

// Paths returns every stored path, sorted. It backs `rela db dump`.
func (l *Loader) Paths(ctx context.Context) ([]string, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT path FROM project_files`)
	if err != nil {
		return nil, fmt.Errorf("configsql: list project files: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var paths []string
	for rows.Next() {
		var path string
		if scanErr := rows.Scan(&path); scanErr != nil {
			return nil, fmt.Errorf("configsql: list project files: %w", scanErr)
		}
		paths = append(paths, path)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("configsql: list project files: %w", err)
	}
	slices.Sort(paths)
	return paths, nil
}

// validatePath applies the same rules the filesystem loader applies to
// a name, so the two backends accept and reject exactly the same set.
//
// A database key needs no traversal defense of its own — there is no ".." to
// resolve in a column — but the backends must AGREE, or a path that works on
// disk would fail once baked in: at load time, on a project that was fine the
// day before.
func validatePath(name string) error {
	if name == "" {
		return errors.New("configsql: project file name must not be empty")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return errors.New("configsql: control character (including NUL) not allowed")
		}
	}
	if strings.ContainsRune(name, '\\') {
		return errors.New("configsql: backslash not allowed (use forward slash)")
	}
	if strings.HasPrefix(name, "/") {
		return errors.New("configsql: project file name must be relative")
	}
	for seg := range strings.SplitSeq(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return errors.New("configsql: traversal or empty segment not allowed")
		}
		if strings.HasPrefix(seg, ".") {
			// No config file is hidden; refusing them keeps .rela/ and .git/
			// out of a database that may be shipped.
			return errors.New("configsql: hidden file or directory not allowed")
		}
	}
	if len(name) >= 2 && name[1] == ':' {
		return errors.New("configsql: drive letter not allowed")
	}
	return nil
}
