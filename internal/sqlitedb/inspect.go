package sqlitedb

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// InspectConfig reads a closed project's configuration without initializing,
// locking for writes or migrating the database. A pre-config schema is empty.
func InspectConfig(ctx context.Context, path string) (map[string][]byte, error) {
	name := filepath.ToSlash(path)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	uri := url.URL{Scheme: "file", Path: name, RawQuery: "mode=ro&_pragma=trusted_schema(OFF)"}
	// Do not create WAL sidecars next to downloaded, closed documents.
	if stat, err := os.Stat(path + "-wal"); os.IsNotExist(err) || (err == nil && stat.Size() == 0) {
		uri.RawQuery += "&immutable=1"
	}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var exists bool
	if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='project_files')").Scan(&exists); err != nil || !exists {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, "SELECT path, CASE WHEN EXISTS(SELECT 1 FROM project_files WHERE path='preview.json') OR path IN ('app.yaml','data-entry.yaml','preview.json') THEN content END FROM project_files")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := map[string][]byte{}
	for rows.Next() {
		var key string
		var data []byte
		if err := rows.Scan(&key, &data); err != nil {
			return nil, err
		}
		files[key] = data
	}
	return files, rows.Err()
}
