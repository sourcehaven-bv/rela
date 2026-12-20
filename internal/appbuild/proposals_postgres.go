//go:build postgres

package appbuild

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
)

// errOtherStore refuses a transaction of another tenant's store.
var errOtherStore = errors.New("appbuild: proposals: a transaction of another store asked for held ids")

// storeProposalsFor returns the database proposal store in the schema of st,
// so each tenant keeps its own. A store that is not a pgstore has no place
// for them: the proposal store is then off, with an error log, for the reason
// proposalBackend gives for a project without a cache directory.
func storeProposalsFor(st store.Store) (proposalsShared, bool, error) {
	db := pgstore.HandleFor(st)
	if db == nil {
		slog.Error("proposals: store is not a pgstore; the proposal store is off and nothing can be proposed")
		return proposalsShared{off: true}, true, nil
	}
	pool, err := pgproposals.New(db)
	if err != nil { // coverage-ignore: unreachable: db is non-nil here
		panic(err)
	}
	j := txProposals{pool: pool, home: st}
	return proposalsShared{store: pool, join: j.on}, true, nil
}

// txProposals gives the proposal store on the connection of a transaction of
// the entity store, so a create inside it needs no second connection.
type txProposals struct {
	pool proposals.Store
	home store.Store
}

// on returns the store on the transaction of view, or the pool's store when
// view is not in a transaction. It refuses a transaction of another store:
// that is another tenant's.
func (t txProposals) on(_ context.Context, view store.Store) (proposals.Store, error) {
	tx := pgstore.TxHandleFor(view)
	if tx == nil {
		return t.pool, nil
	}
	if !pgstore.SameStore(view, t.home) {
		return nil, errOtherStore
	}
	return pgproposals.New(tx)
}
