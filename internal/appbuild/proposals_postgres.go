//go:build postgres

package appbuild

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
)

// storeProposalsFor returns the database proposal store in the schema of st,
// so each tenant keeps its own. A store that is not a pgstore gets one in
// memory and an error log, for the reason storePilesFor gives. It reads the
// schema once, here, so that no later call needs a second connection.
func storeProposalsFor(st store.Store) (proposalsShared, bool, error) {
	db := pgstore.HandleFor(st)
	if db == nil {
		slog.Error("proposals: store is not a pgstore; proposals are kept in memory and lost on restart")
		return proposalsShared{store: memoryProposals()}, true, nil
	}
	schema, err := currentSchema(context.Background(), db)
	if err != nil {
		return proposalsShared{}, true, err
	}
	pool, err := pgproposals.New(db)
	if err != nil { // coverage-ignore: unreachable: db is non-nil here
		panic(err)
	}
	j := txProposals{pool: pool, schema: schema}
	return proposalsShared{store: pool, join: j.on}, true, nil
}

// txProposals gives the proposal store on the connection of a transaction of
// the entity store, so a create inside it needs no second connection.
type txProposals struct {
	pool   proposals.Store
	schema string
}

// on returns the store on the transaction of view, or the pool's store when
// view is not in a transaction. It refuses a transaction in another schema:
// that is another tenant's.
func (t txProposals) on(ctx context.Context, view store.Store) (proposals.Store, error) {
	tx := pgstore.TxHandleFor(view)
	if tx == nil {
		return t.pool, nil
	}
	theirs, err := currentSchema(ctx, tx)
	if err != nil {
		return nil, err
	}
	if theirs != t.schema {
		return nil, fmt.Errorf("appbuild: proposals: a transaction in schema %q asked the store of schema %q",
			theirs, t.schema)
	}
	return pgproposals.New(tx)
}

// schemaQuerier is what currentSchema needs of a connection.
type schemaQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func currentSchema(ctx context.Context, db schemaQuerier) (string, error) {
	var schema string
	if err := db.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		return "", fmt.Errorf("appbuild: proposals: current schema: %w", err)
	}
	return schema, nil
}
