//go:build sqlite

package appbuild

import (
	"github.com/Sourcehaven-BV/rela/internal/audit/sqliteaudit"
	"github.com/Sourcehaven-BV/rela/internal/channels/sqlitechannels"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/comments/sqlitecomments"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/config/configsql"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/datamigration/sqlitemigstate"
	"github.com/Sourcehaven-BV/rela/internal/flowrun/sqliteflowrun"
	"github.com/Sourcehaven-BV/rela/internal/records/sqliterecords"
	"github.com/Sourcehaven-BV/rela/internal/rootfs"
	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
	"github.com/Sourcehaven-BV/rela/internal/state"
	"github.com/Sourcehaven-BV/rela/internal/state/statesql"
)

// backendServices builds the overrides that come from the opened database:
// the project's runtime state, its migration record and its comments. The
// project's config comes from the same handle but is set on [Config] before
// [prepare], because the schema itself may live there (see [New]).
//
// All in one place because they share a handle and a rationale — each is
// something that would otherwise live in a file BESIDE the database, and so be
// left behind when the single file is shipped.
func backendServices(db *sqlitedb.DB) (backendOverrides, error) {
	data, err := openDBServices(db)
	if err != nil {
		return backendOverrides{}, err
	}
	// Channels go in the database for the reason comments do. They are not
	// in dbServices: rela db load and dump do not carry them yet.
	channelStore, err := sqlitechannels.New(db.DB())
	if err != nil { // coverage-ignore: unreachable: db.DB() is non-nil
		return backendOverrides{}, err
	}
	runs, err := sqliteflowrun.New(db.DB())
	if err != nil { // coverage-ignore: unreachable: db.DB() is non-nil
		return backendOverrides{}, err
	}
	recordStore, err := sqliterecords.New(db.DB())
	if err != nil { // coverage-ignore: unreachable: db.DB() is non-nil
		return backendOverrides{}, err
	}
	auditLog, err := sqliteaudit.New(db.DB())
	if err != nil { // coverage-ignore: unreachable: db.DB() is non-nil
		return backendOverrides{}, err
	}
	return backendOverrides{
		auditLog:     auditLog,
		flowRuns:     runs,
		recordStore:  recordStore,
		stateKV:      data.kv,
		migState:     data.migState,
		commentStore: data.comments,
		channelStore: channelStore,
	}, nil
}

// dbServices are the stores kept in a rela database file beside the entity
// graph. One struct so that [backendServices] and [OpenSQLiteData] cannot
// disagree about what the file holds.
type dbServices struct {
	kv       state.KV
	migState datamigration.StateStore
	comments comments.Store
}

func openDBServices(db *sqlitedb.DB) (dbServices, error) {
	return openDBServicesOn(db.DB())
}

// openDBServicesOn builds the stores over h: the pool, or the connection of
// an open transaction (sqlitestore.TxConn) when the caller writes these
// stores and the entity graph as one unit. The comment store asks the most
// of the handle, so its interface names what h must offer.
func openDBServicesOn(h sqlitecomments.DBTX) (dbServices, error) {
	raw, err := statesql.New(h)
	if err != nil {
		return dbServices{}, err
	}
	// The backend stores whatever key it is handed; ValidatedKV applies the
	// key rules FSKV gets from rooted.FS, so both backends accept exactly the
	// same keys and neither can drift.
	kv, err := state.NewValidatedKV(raw)
	if err != nil {
		return dbServices{}, err
	}

	// The migration record goes in the database for versioning's reason
	// (TKT-4NU9ZD), not state_kv's: it describes the CONTENT, so a record
	// beside the file would be left behind when rela.db is shipped and the
	// receiving copy would replay every migration (TKT-XCJ0Y2).
	migState, err := sqlitemigstate.New(h)
	if err != nil {
		return dbServices{}, err
	}

	// Comments go in the database rather than .rela/comments/ (TKT-OGTVJW), on
	// the same handle. The reasoning is versioning's (TKT-4NU9ZD), not
	// state.KV's: a comment is content ABOUT content, so it must travel with
	// the rows it annotates — an operator shipping rela.db would otherwise hand
	// over every entity and leave every remark behind.
	commentStore, err := sqlitecomments.New(h)
	if err != nil {
		return dbServices{}, err
	}
	return dbServices{kv: kv, migState: migState, comments: commentStore}, nil
}

// layerProjectConfig puts the project's FILES in front of the config baked
// into its database, so a project with both behaves exactly as it did before
// the database learned to carry any.
//
// That ordering is the design, not an implementation detail. A project holding
// both is a project being edited, and the file the operator just wrote must
// win over the copy baked in at package time; it is also what makes each
// consumer safe to convert one at a time, since a converted call site keeps
// reading the same bytes until the file is actually removed (FEAT-UP14BT).
//
// A database carrying no config layers to nothing, which is the ordinary case
// for every project that has never been packaged.
//
// The disk layer is a [rootfs.Dir], not a config.FSLoader, because the
// result also serves scripts/, actions/, custom/ and apps/: those readers
// open files through an os.Root per area, which refuses a symlink that
// leaves its directory, and the layered view must keep that.
func layerProjectConfig(root string, db *sqlitedb.DB) (config.Loader, error) {
	baked, err := configsql.New(db.DB())
	if err != nil {
		return nil, err
	}
	return config.NewLayered(rootfs.New(root), baked)
}
