//go:build postgres

package docssite

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
)

// scratchDropTimeout bounds the scratch-schema DROP at cleanup.
const scratchDropTimeout = 30 * time.Second

// scratchBackend creates a PRIVATE, empty PostgreSQL schema for one docs build
// and returns the appbuild options that pin the stood-up temp project to it,
// plus a cleanup that drops it.
//
// A manual's seed is a fixture. Without this, the postgres build would write
// it into whatever $RELA_DATABASE_URL names. The schema is named for this
// process, migrated by pgstore on first open, and dropped CASCADE at
// teardown; nothing outside it is written or read.
//
// Nil: the returned cleanup is never nil — standUp calls it on every path.
func scratchBackend(ctx context.Context, _ string) ([]appbuild.Option, func(), error) {
	base := os.Getenv("RELA_DATABASE_URL")
	if base == "" {
		return nil, func() {}, errors.New(
			"the postgres docs build needs a database to build a scratch schema in: " +
				"set RELA_DATABASE_URL (env-only, never a flag)")
	}

	admin, err := pgstore.ConnectDirect(ctx, base)
	if err != nil {
		return nil, func() {}, fmt.Errorf("connect to RELA_DATABASE_URL: %w", err)
	}

	schema, err := scratchSchemaName()
	if err != nil {
		_ = admin.Close(ctx)
		return nil, func() {}, err
	}
	// nosemgrep: go.lang.security.audit.sqli.pgx-sqli.pgx-sqli -- minted hex schema, quoted; DDL has no binds
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		_ = admin.Close(ctx)
		return nil, func() {}, fmt.Errorf("create scratch schema %s: %w", schema, err)
	}

	cleanup := func() {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), scratchDropTimeout)
		defer cancel()
		// nosemgrep: go.lang.security.audit.sqli.pgx-sqli.pgx-sqli -- minted hex schema, quoted; DDL has no binds
		if _, derr := admin.Exec(bg, "DROP SCHEMA "+quoteIdent(schema)+" CASCADE"); derr != nil {
			slog.Warn("docssite: could not drop scratch schema",
				"schema", schema, "error", derr)
		}
		_ = admin.Close(bg)
	}

	dsn, err := dsnWithSearchPath(base, schema)
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	return []appbuild.Option{appbuild.WithDatabaseURL(dsn)}, cleanup, nil
}

// scratchSchemaName mints a collision-free schema name. The random suffix (not
// just a PID) is what makes two concurrent docs builds against one database
// safe — a PID is reused, and a stale schema left by a killed build would
// otherwise be adopted by a later one and serve its fixtures.
func scratchSchemaName() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("mint scratch schema name: %w", err)
	}
	return "reladocs_" + hex.EncodeToString(b[:]), nil
}

// dsnWithSearchPath pins search_path to the scratch schema, keeping public on
// the path for pg_trgm, and keeps every other setting of base, TLS included
// (BUG-BR9CXF).
func dsnWithSearchPath(base, schema string) (string, error) {
	dsn, err := pgstore.PinSearchPath(base, schema)
	if err != nil {
		return "", fmt.Errorf("RELA_DATABASE_URL: %w", err)
	}
	return dsn, nil
}

// quoteIdent renders the generated schema name as a quoted identifier. The
// name is built from a hex-encoded random suffix so it cannot contain a quote;
// the doubling is belt-and-braces.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
