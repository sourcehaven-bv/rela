package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
)

// schemaVersion is the shape of the tables this binary expects. Bump it
// whenever schemaSQL changes shape, and append the step that carries an
// existing database forward to [migrations].
const schemaVersion = 48

// SchemaVersion reports the table shape this binary expects, so the CLI can
// show a real number rather than prose.
func SchemaVersion() int { return schemaVersion }

// migration is one rung of the ladder.
type migration struct {
	// to is the version this step produces. Index i must produce i+2 —
	// TestMigrationLadderIsWellFormed enforces it.
	to int
	// apply runs on a connection already inside a BEGIN IMMEDIATE that also
	// carries the version bump, so a failure rolls the whole step back rather
	// than leaving a half-migrated shape stamped as complete.
	apply func(context.Context, *sql.Conn) error
}

func chain(steps ...func(context.Context, *sql.Conn) error) func(context.Context, *sql.Conn) error {
	return func(ctx context.Context, conn *sql.Conn) error {
		for _, step := range steps {
			if err := step(ctx, conn); err != nil {
				return err
			}
		}
		return nil
	}
}

// sqlSteps adapts plain statements to [migration.apply].
func sqlSteps(stmts ...string) func(context.Context, *sql.Conn) error {
	return func(ctx context.Context, conn *sql.Conn) error {
		for _, stmt := range stmts {
			if _, err := conn.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	}
}

// migrations carries a database forward one version at a time. Index i holds
// the step from version i+1 to version i+2, so len(migrations)+1 must equal
// [schemaVersion].
//
// Forward-only, like pgstore's ladder: there is no down step, because a
// rollback that has to guess what a dropped column contained is a data-loss
// path dressed up as a safety feature.
//
// A step takes a connection rather than a list of statements because the steps
// that matter are rarely pure DDL — a backfill reads rows, transforms them and
// writes them back, which does not fit a []string. [sqlSteps] keeps the simple
// case short.
//
// Steps should still tolerate a re-run. A step runs once per database (the
// version bump commits with it), but that guarantee is worth exactly one
// crash: re-running IS the recovery path when a step commits and the process
// dies before the next one starts.
var migrations = []migration{
	{
		// v1 → v2: project_files, the table that lets a database carry the
		// operator-authored config (schema.yaml, scripts/, templates/) that
		// used to live only beside it on disk.
		to:    2,
		apply: sqlSteps(projectFilesDDL),
	},
	{
		// v2 → v3: state_kv, the runtime state that used to live in files
		// under .rela/ — the render cache, user settings, the operator's logo
		// and theme, the CalDAV alias table. Beside the database rather than
		// inside it, those would be left behind when the file is shipped.
		to:    3,
		apply: sqlSteps(stateKVDDL),
	},
	{
		// v3 → v4: content versioning (TKT-4NU9ZD) — entity and relation
		// history, the content-addressed schema projection store, and the
		// surrogate relation-lineage id.
		//
		// Not sqlSteps: the lineage column needs a backfill, because SQLite's
		// ALTER TABLE ADD COLUMN takes only a CONSTANT default, so every
		// existing relation lands at the 0 sentinel and needs a DISTINCT id
		// assigned. This is the "a backfill is the shape a future step is most
		// likely to take" case the ladder was built for.
		to:    4,
		apply: migrateToVersion4,
	},
	{
		// v4 → v5: entity commentary (TKT-OGTVJW). Pure DDL, and pure
		// CREATE IF NOT EXISTS, so it is also a no-op on a database that
		// already picked the table up from schemaSQL — which every database
		// opened by this binary has, since schemaSQL runs before the ladder.
		//
		// The rung still earns its place: it is what moves the stamped version
		// forward, and the version stamp is how a database opened by an OLDER
		// binary is recognized as needing this shape at all.
		to:    5,
		apply: sqlSteps(commentsDDL),
	},
	{
		// v5 → v6: the data-migration record (TKT-XCJ0Y2), moved out of
		// state.KV because it describes the CONTENT rather than the machine.
		// Pure CREATE IF NOT EXISTS, so it is a no-op on a database that
		// already took the table from schemaSQL; the rung exists to move the
		// stamped version, which is how an older binary's database is
		// recognized as needing the shape.
		to:    6,
		apply: sqlSteps(migrationStateDDL),
	},
	{
		// v6 → v7: write attribution on live rows (BUG-07DNNY), pgstore's
		// TKT-ZIRMGM columns. Without them the version sweep has no author to
		// copy and attributes every create/update to its system principal.
		to:    7,
		apply: addColumns(editorColumns),
	},
	{
		// v7 → v8: rewrite stored timestamps in the fixed-width TimeFormat
		// (BUG-HEIAVS). The sweep compares them as strings, and the trimmed
		// RFC3339Nano values did not sort in time order.
		to:    8,
		apply: normalizeTimestamps,
	},
	{
		// v8 → v9: copy provenance on live entity rows (BUG-YC5Z07), pgstore's
		// migration 0013. The sweep captures create/update versions from the
		// live row, so without these columns a copied entity's version reads
		// as a direct edit. No backfill: NULL is the "direct edit" encoding.
		to:    9,
		apply: addColumns(originColumns),
	},
	{
		// v9 → v10: the soft-delete side tables behind the data-entry Undo.
		// Pure CREATE IF NOT EXISTS, a no-op where schemaSQL already made them.
		to:    10,
		apply: sqlSteps(softDeleteDDL),
	},
	{
		// v10 → v11: the type page index serves every face (TKT-KQXVF7).
		// schemaSQL has already created entities_type_id_face_idx by the
		// time this runs, so the rung's create is a no-op kept to state
		// what v11 means; the rung drops the (type) index it replaces and
		// moves the stamp. Both statements are IF [NOT] EXISTS, so a re-run
		// after a crash is a no-op.
		to: 11,
		apply: sqlSteps(
			`DROP INDEX IF EXISTS entities_type_idx`,
			entitiesTypeIDFaceIndexDDL,
		),
	},
	{
		// v11 → v12: the FTS5 search index (DEC-10Z731). schemaSQL has
		// already created its key table; the index itself is created after
		// the ladder in its v22 shape, so this rung only moves the stamp.
		to:    12,
		apply: sqlSteps(searchKeyDDL),
	},
	{
		// v12 → v13: key the search index by entity_search_key rather than
		// by the entities rowid, which VACUUM may renumber (RR-44YDTU). The
		// rung drops the v12 index and triggers; the index is created after
		// the ladder and filled by the store, as for v22.
		to:    13,
		apply: sqlSteps(dropSearchSQL),
	},
	{
		// v13 → v14: the content hash on live rows, which the version sweep
		// selects on (BUG-1DWMYO). The soft-delete tables carry it too, as
		// they carry every live column. No backfill: NULL means "not known",
		// and the sweep fills it in. init creates the triggers after the
		// ladder; see contentHashDDL.
		to:    14,
		apply: addColumns(contentHashColumns),
	},
	{
		// v14 → v15: a stored content_hash now also means the latest version
		// has that hash, so the sweep can select on NULL alone (TASK-Y73Y9 in
		// Atlas). Hashes written under v14 were held only to the weaker rule,
		// so the rung clears them and the sweep rehashes every row once. init
		// creates the new triggers and indexes after the ladder.
		to:    15,
		apply: sqlSteps(clearContentHashSQL),
	},
	{
		// v15 → v16: version tags (TKT-VO6VG9). Pure CREATE IF NOT EXISTS,
		// a no-op where schemaSQL already made the table.
		to:    16,
		apply: sqlSteps(versionTagsDDL),
	},
	{
		// v16 → v17: the backlink column (TKT-Q6AKUN). init creates the
		// index and triggers after the ladder. Existing rows keep a NULL
		// mention_targets; sqlitestore fills them in Go, because extracting
		// mentions needs a markdown parser this package does not have.
		to:    17,
		apply: addColumns(mentionColumns),
	},
	{
		// v17 → v18: realtime channels (TKT-DD8B6I). Pure CREATE IF NOT
		// EXISTS, a no-op where schemaSQL already made the tables.
		to:    18,
		apply: sqlSteps(channelsDDL),
	},
	{
		// v18 → v19: let rename history follow a conversion across face names.
		to: 19,
		apply: chain(
			addColumns([]addedColumn{{"entity_versions", "prev_face"}}),
			sqlSteps(
				`UPDATE entity_versions SET prev_face = face WHERE op = 'rename' AND prev_id IS NOT NULL`,
				`DROP INDEX entity_versions_prev_id_idx`,
				`CREATE INDEX entity_versions_prev_id_idx ON entity_versions (prev_id, (COALESCE(prev_face, face))) WHERE prev_id IS NOT NULL`,
			),
		),
	},
	{
		// v19 → v20: the ref properties of each channel type's record
		// (TKT-ZU7P13). Pure CREATE IF NOT EXISTS.
		to:    20,
		apply: sqlSteps(channelTypeRefsDDL),
	},
	{
		// v20 → v21: the cardinality of each recorded channel type
		// (BUG-DQLE0K). Existing rows take '', which the channel store
		// reads as "recorded before cardinality was kept".
		to:    21,
		apply: addChannelTypeCardinality,
	},
	{
		// v21 → v22: the search index matches Go-lowered text
		// (BUG-YG126C). The rung adds search_text and drops the index that
		// folded case itself; init creates the new one after the ladder.
		// Every row gets a NULL search_text, so it is out of the index until
		// sqlitestore's reindex pass fills it in Go. The rung sets that
		// NULL itself rather than trusting the new column's default, so a
		// re-run after a crash, with the index dropped, reindexes every row.
		to: 22,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			if err := addColumns(searchTextColumns)(ctx, conn); err != nil {
				return err
			}
			return sqlSteps(dropSearchSQL, `UPDATE entities SET search_text = NULL`)(ctx, conn)
		},
	},
	{
		// v22 → v23: what each tombstoned channel batch recorded, and the
		// indexes retention reads through, and the reopen time of each
		// channel (TKT-964SIS).
		to:    23,
		apply: addChannelRetention,
	},
	{
		// v23 → v24: the session snapshot of each channel (TKT-Y6NJ6U).
		to:    24,
		apply: addChannelSessionColumns,
	},
	{
		// v24 → v25: the session timer schedule of each channel
		// (TKT-INM3AZ). The due index is created after the ladder (see
		// channelTimersDDL).
		to: 25,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			return addChannelColumns(ctx, conn, channelTimerColumns)
		},
	},
	{
		// v25 → v26: the session reminder records of each channel
		// (TKT-36Z6X3). Reminders share the due index, so nothing runs
		// after the ladder.
		to: 26,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			return addChannelColumns(ctx, conn, channelReminderColumns)
		},
	},
	{
		// v26 → v27: the creator's user of each channel, for the inbox
		// (TKT-ZZ4PNX). The creator index is created after the ladder (see
		// channelCreatorDDL).
		to:    27,
		apply: addChannelCreator,
	},
	{
		// v27 → v28: read markers, the counts column of each message and
		// the last activity of each channel (TKT-2B2AIA). The indexes are
		// created after the ladder (see channelReadsIndexDDL).
		to:    28,
		apply: addChannelReads,
	},
	{
		// v28 → v29: the SHA-256 of each attachment (TKT-1TS55R).
		to:    29,
		apply: addAttachmentSHA256,
	},
	{
		// v29 → v30: the addressed rows of principal mentions and replies
		// (TKT-6RXAC0). A new table and its indexes; no backfill, because
		// messages stored before it were written under no mention rule.
		to:    30,
		apply: sqlSteps(channelMentionsDDL),
	},
	{
		// v30 → v31: the ids renames retired (TKT-J6GISC3). A new table; no
		// backfill, because renames before it rewrote nothing and left no
		// record of the old id.
		to:    31,
		apply: sqlSteps(retiredIDsDDL),
	},
	{
		// v31 → v32: the seq of the message that moved each channel's
		// session (TKT-V05706X). No backfill: a row stored before it reads
		// 0, as a timer move does.
		to: 32,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			return addChannelColumns(ctx, conn, channelCauseColumns)
		},
	},
	{
		// v32 → v33: the state each channel's session was in before its
		// current one (TKT-56TPOTE). No backfill: a row stored before it
		// reads empty until its next move to another state.
		to: 33,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			return addChannelColumns(ctx, conn, channelPreviousColumns)
		},
	},
	{
		// v33 → v34: the reconciliation element of each live row
		// (TKT-1G2XR1R). No backfill here: the rows read NULL, and the
		// version sweep fills them in batches (see elementDDL), so a large
		// database does not stall at open.
		to: 34,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			if err := addTableColumns(ctx, conn, "entities", elementColumns); err != nil {
				return err
			}
			return addTableColumns(ctx, conn, "relations", elementColumns)
		},
	},
	{
		// v34 → v35: the flow run store (TKT-PV9R0GK). New tables; nothing
		// to backfill.
		to:    35,
		apply: sqlSteps(flowRunsDDL),
	},
	{
		// v35 → v36: the bytes of channel message files (TKT-BYKOM3V). A
		// new table; nothing to backfill.
		to:    36,
		apply: sqlSteps(channelFilesDDL),
	},
	{
		// v36 → v37: the last reply time and the main-stream flag of each
		// message (TKT-ETL233O). The indexes are created after the ladder
		// (see channelThreadsIndexDDL).
		to:    37,
		apply: addChannelThreads,
	},
	{
		// v37 → v38: the asked questions of a channel's session span
		// (TKT-GR1MXL5). A row from before reads '', no questions.
		to: 38,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			return addChannelColumns(ctx, conn, channelAskedColumns)
		},
	},
	{
		// v38 → v39: the record store (TKT-J7Q9C4K). New tables; nothing
		// to backfill.
		to:    39,
		apply: sqlSteps(recordsDDL),
	},
	{
		// v39 → v40: record rows follow their owner through delete and
		// rename (see recordsOwnerDDL). The second step drops the rows a
		// failed post-commit hook, which the triggers replace, left behind.
		to: 40,
		apply: sqlSteps(recordsOwnerDDL, `DELETE FROM records
			WHERE owner NOT IN (SELECT id FROM entities UNION SELECT id FROM marked_entities)`,
			`DELETE FROM record_groups WHERE NOT EXISTS (
			SELECT 1 FROM records r WHERE r.type = record_groups.type AND r.grp = record_groups.grp)`),
	},
	{
		// v40 → v41: the last change of a mutable record row (TKT-ERO2X5G).
		// A row from before reads 0, never changed.
		to: 41,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			return addTableColumns(ctx, conn, "records", recordsMutableColumns)
		},
	},
	{
		// v41 → v42: the audit log (TKT-USQBMG6). New tables; nothing to
		// backfill. `rela audit import` brings in an existing JSONL log.
		to:    42,
		apply: sqlSteps(auditLogDDL),
	},
	{
		// v42 → v43: content_at is when a version's content became current, which
		// point-in-time reads order by (TKT-6KLUT3U). Older rows keep NULL
		// and fall back to created_at.
		to:    43,
		apply: addColumns([]addedColumn{{"entity_versions", "content_at"}, {"relation_versions", "content_at"}}),
	},
	{
		// v43 → v44: the face and lifecycle of each audit subject
		// (TKT-X1ZFO04). Rows from before get face '' (every face); starts
		// is backfilled from the record each row belongs to.
		to: 44,
		apply: func(ctx context.Context, conn *sql.Conn) error {
			if err := addTableColumns(ctx, conn, "audit_subjects", auditSubjectColumns); err != nil {
				return err
			}
			return sqlSteps(auditSubjectStartsBackfill)(ctx, conn)
		},
	},
	{
		// v44 → v45: id_since tells a row from a later one with the same id
		// (BUG-FMNA8LT). See [idSinceBackfill].
		to: 45,
		apply: chain(
			addColumns([]addedColumn{{"entities", "id_since"}, {"marked_entities", "id_since"}}),
			sqlSteps(idSinceBackfill("entities"), idSinceBackfill("marked_entities")),
		),
	},
	{
		// v45 → v46: who proposed a row's most recent write, and the write a
		// version captured (TKT-OS513VI). Older rows read as direct writes.
		to:    46,
		apply: addColumns(proposalColumns),
	},
	{
		// v46 → v47: the values of audited property changes (TKT-60J7BMC).
		// A new table; older records have no values.
		to:    47,
		apply: sqlSteps(auditValuesDDL),
	},
	{
		// v47 → v48: the last number of each sequence property (TKT-YGCBXGR).
		// A new table; a sequence without a row counts on from the stored
		// values.
		to:    48,
		apply: sqlSteps(sequenceCountersDDL),
	},
}

// proposalColumns hold a write's store.Proposal, matching pgstore migration
// 0059. The marked tables carry it through a soft delete and restore.
var proposalColumns = []addedColumn{
	{"entities", "proposal"}, {"relations", "proposal"},
	{"marked_entities", "proposal"}, {"marked_relations", "proposal"},
	{"entity_versions", "proposal"}, {"relation_versions", "proposal"},
}

// idSinceBackfill dates the rows of table that have no id_since. Nothing
// recorded the insert, and a rename left updated_at alone, so a row gets the
// latest of its last write, its last rename version and the last id retired
// into its id. That can be too late, which hides past from a reader who
// depends on a relation. It is too early only for a rename that left neither
// record: a rename whose version was not stored, and that either changed only
// the case of the id or came before retired_ids existed.
func idSinceBackfill(table string) string {
	return `UPDATE ` + table + ` AS e SET id_since = max(e.updated_at,
		COALESCE((SELECT max(v.created_at) FROM entity_versions v WHERE v.entity_id = e.id AND v.op = 'rename'), ''),
		COALESCE((SELECT max(r.retired_at) FROM retired_ids r WHERE r.successor = e.id), ''))
		WHERE e.id_since IS NULL`
}

// auditSubjectColumns are the face and lifecycle columns of audit_subjects,
// matching auditLogDDL and pgstore migration 0053.
var auditSubjectColumns = []struct{ name, def string }{
	{"face", "TEXT NOT NULL DEFAULT ''"},
	{"starts", "INTEGER NOT NULL DEFAULT 0"},
}

// auditSubjectStartsBackfill marks the subject rows whose record begins a
// lifecycle of that id: a create of it, a copy that created its face, or a
// rename or conversion into it.
const auditSubjectStartsBackfill = `UPDATE audit_subjects SET starts = 1
WHERE starts = 0 AND EXISTS (SELECT 1 FROM audit_log l WHERE l.seq = audit_subjects.seq AND (
	(l.op = 'create-entity' AND json_extract(l.doc, '$.subject.id') = audit_subjects.entity_id)
	OR (l.op = 'copy-state' AND json_extract(l.doc, '$.subject.id') = audit_subjects.entity_id
		AND json_extract(l.doc, '$.summary') LIKE '% (created=true)')
	OR (l.op IN ('rename-entity', 'convert-entity') AND json_extract(l.doc, '$.after.id') = audit_subjects.entity_id)))`

// recordsMutableColumns are the change columns of records, matching
// recordsDDL and pgstore migration 0050.
var recordsMutableColumns = []struct{ name, def string }{
	{"updated_at", "INTEGER NOT NULL DEFAULT 0"},
	{"updated_by", "TEXT NOT NULL DEFAULT ''"},
	{"revision", "INTEGER NOT NULL DEFAULT 0"},
}

// messageThreadColumns are the thread columns of channel_messages.
var messageThreadColumns = []struct{ name, def string }{
	{"last_reply_at", "INTEGER NOT NULL DEFAULT 0"},
	{"in_stream", "INTEGER NOT NULL DEFAULT 1"},
}

// addChannelThreads is the v36 to v37 rung. It adds last_reply_at and
// in_stream to channel_messages and takes every reply out of the main
// stream except one that moved its session, as channels.ReplyInline
// decides for a new reply. A reply that answered a choice cannot be told
// from its row and joins its thread. A property may also be named
// moved_session, so the test reads the top-level member of the doc; a doc
// that is not valid JSON counts as not moved. last_reply_at starts at 0;
// the next reply sets it. The rung runs once, before the store writes any
// reply with in_stream set.
func addChannelThreads(ctx context.Context, conn *sql.Conn) error {
	if err := addTableColumns(ctx, conn, "channel_messages", messageThreadColumns); err != nil {
		return err
	}
	return sqlSteps(`UPDATE channel_messages SET in_stream = 0
		WHERE in_stream = 1 AND reply_to <> 0
		AND (CASE WHEN json_valid(doc) THEN json_extract(doc, '$.moved_session') END) IS NOT 1`)(ctx, conn)
}

// elementColumns are the reconciliation element columns of entities and
// relations.
var elementColumns = []struct{ name, def string }{
	{"element_hash", "TEXT"},
	{"element_fp0", "INTEGER"},
	{"element_fp1", "INTEGER"},
	{"element_fp2", "INTEGER"},
	{"element_fp3", "INTEGER"},
}

// channelPreviousColumns are the session previous-state column of channels.
var channelPreviousColumns = []struct{ name, def string }{
	{"session_previous", "TEXT NOT NULL DEFAULT ''"},
}

// channelAskedColumns are the session asked-questions column of channels.
var channelAskedColumns = []struct{ name, def string }{
	{"session_asked", "TEXT NOT NULL DEFAULT ''"},
}

// channelCauseColumns are the session cause column of channels.
var channelCauseColumns = []struct{ name, def string }{
	{"session_cause", "INTEGER NOT NULL DEFAULT 0"},
}

// channelLastAtColumns are the last-activity column of channels.
var channelLastAtColumns = []struct{ name, def string }{
	{"last_at", "INTEGER NOT NULL DEFAULT 0"},
}

// messageCountsColumns are the counts column of channel_messages.
var messageCountsColumns = []struct{ name, def string }{
	{"counts", "INTEGER NOT NULL DEFAULT 1"},
}

// addChannelReads is the v27 to v28 rung. It creates channel_reads, adds
// channel_messages.counts and sets it to 0 on removed messages and session
// notices (channels.Counts), and adds channels.last_at, set to the latest
// lifecycle time of each channel until its next message or lifecycle move. A doc that is not
// valid JSON, or holds a NUL escape, keeps 1: it counts, which shows one
// extra unread at worst and never hides a message. The 'session:' literal
// is channels.SessionMarker (TestChannelReadsMigrations_SessionMarker).
// Only rows still at their default are written, so running it again
// changes nothing.
func addChannelReads(ctx context.Context, conn *sql.Conn) error {
	if err := sqlSteps(channelReadsDDL)(ctx, conn); err != nil {
		return err
	}
	if err := addTableColumns(ctx, conn, "channel_messages", messageCountsColumns); err != nil {
		return err
	}
	if err := addChannelColumns(ctx, conn, channelLastAtColumns); err != nil {
		return err
	}
	return sqlSteps(
		`UPDATE channel_messages SET counts = 0
		WHERE counts = 1 AND json_valid(doc) AND instr(doc, '\u0000') = 0
		AND (json_type(doc, '$.removed') IS NOT NULL
			OR substr(json_extract(doc, '$.triggered_by'), 1, 8) = 'session:')`,
		`UPDATE channels SET last_at = max(created_at, closed_at, archived_at, reopened_at) WHERE last_at = 0`,
	)(ctx, conn)
}

// channelCreatorColumns are the creator column of channels.
var channelCreatorColumns = []struct{ name, def string }{
	{"created_by_user", "TEXT NOT NULL DEFAULT ''"},
}

// addChannelCreator is the v26 to v27 rung: it adds created_by_user and
// fills it from the user of the created_by JSON. A row whose created_by
// is not valid JSON, or holds a NUL escape, keeps the empty string: its creator gets no
// creator entry, and nobody else does either. Only rows still empty are
// written, so running it again changes nothing.
func addChannelCreator(ctx context.Context, conn *sql.Conn) error {
	if err := addChannelColumns(ctx, conn, channelCreatorColumns); err != nil {
		return err
	}
	return sqlSteps(`UPDATE channels SET created_by_user = COALESCE(json_extract(created_by, '$.user'), '')
		WHERE created_by_user = '' AND json_valid(created_by) AND instr(created_by, '\u0000') = 0
		AND json_type(created_by, '$.user') = 'text'`)(ctx, conn)
}

// addChannelRetention is the v22 to v23 rung: channelRetentionDDL, and
// channels.reopened_at when it is missing. channelsDDL already has the
// column, so a database that took the v17 to v18 rung from this release
// has it.
func addChannelRetention(ctx context.Context, conn *sql.Conn) error {
	var n int
	if err := conn.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('channels') WHERE name = 'reopened_at'`,
	).Scan(&n); err != nil {
		return fmt.Errorf("probe channels.reopened_at: %w", err)
	}
	if n == 0 {
		if _, err := conn.ExecContext(ctx,
			`ALTER TABLE channels ADD COLUMN reopened_at INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("add channels.reopened_at: %w", err)
		}
	}
	return sqlSteps(channelRetentionDDL)(ctx, conn)
}

// channelSessionColumns are the session columns of channels, with the
// definition each is added with.
var channelSessionColumns = []struct{ name, def string }{
	{"session_state", "TEXT NOT NULL DEFAULT ''"},
	{"session_gen", "INTEGER NOT NULL DEFAULT 0"},
	{"session_entered_at", "INTEGER NOT NULL DEFAULT 0"},
}

// channelTimerColumns are the session timer columns of channels.
var channelTimerColumns = []struct{ name, def string }{
	{"session_next_due_at", "INTEGER NOT NULL DEFAULT 0"},
	{"session_restarts", "TEXT NOT NULL DEFAULT ''"},
}

// channelReminderColumns are the session reminder columns of channels.
var channelReminderColumns = []struct{ name, def string }{
	{"session_reminders", "TEXT NOT NULL DEFAULT ''"},
}

// addChannelSessionColumns is the v23 to v24 rung. It probes each column
// like [addChannelRetention] and adds the missing ones, so running it again
// is harmless.
func addChannelSessionColumns(ctx context.Context, conn *sql.Conn) error {
	return addChannelColumns(ctx, conn, channelSessionColumns)
}

// addChannelColumns adds each of cols that channels lacks.
func addChannelColumns(ctx context.Context, conn *sql.Conn, cols []struct{ name, def string }) error {
	return addTableColumns(ctx, conn, "channels", cols)
}

// addTableColumns adds each of cols that table lacks. table and the
// column definitions come from this file, never from input.
func addTableColumns(ctx context.Context, conn *sql.Conn, table string, cols []struct{ name, def string }) error {
	for _, col := range cols {
		var n int
		if err := conn.QueryRowContext(ctx,
			`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, table, col.name,
		).Scan(&n); err != nil {
			return fmt.Errorf("probe %s.%s: %w", table, col.name, err)
		}
		if n > 0 {
			continue
		}
		if _, err := conn.ExecContext(ctx,
			"ALTER TABLE "+table+" ADD COLUMN "+col.name+" "+col.def); err != nil {
			return fmt.Errorf("add %s.%s: %w", table, col.name, err)
		}
	}
	return nil
}

// addChannelTypeCardinality adds channel_types.cardinality when it is
// missing. It probes like [addColumns], for the same reasons, but is separate
// because this column is NOT NULL with a default rather than nullable.
func addChannelTypeCardinality(ctx context.Context, conn *sql.Conn) error {
	var n int
	if err := conn.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('channel_types') WHERE name = 'cardinality'`,
	).Scan(&n); err != nil {
		return fmt.Errorf("probe channel_types.cardinality: %w", err)
	}
	if n > 0 {
		return nil
	}
	if _, err := conn.ExecContext(ctx,
		`ALTER TABLE channel_types ADD COLUMN cardinality TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("add channel_types.cardinality: %w", err)
	}
	return nil
}

// searchTextColumns are the search text columns, on the live and the marked
// table.
var searchTextColumns = []addedColumn{
	{"entities", "search_text"}, {"marked_entities", "search_text"},
}

// mentionColumns are the backlink columns, on the live and the marked table.
var mentionColumns = []addedColumn{
	{"entities", "mention_targets"}, {"marked_entities", "mention_targets"},
}

// clearContentHashSQL marks every live row's hash as not known.
const clearContentHashSQL = `
UPDATE entities SET content_hash = NULL WHERE content_hash IS NOT NULL;
UPDATE relations SET content_hash = NULL WHERE content_hash IS NOT NULL;`

// contentHashColumns are the content_hash columns of the v14 rung.
var contentHashColumns = []addedColumn{
	{"entities", "content_hash"}, {"relations", "content_hash"},
	{"marked_entities", "content_hash"}, {"marked_relations", "content_hash"},
}

// editorColumns are the attribution columns, on both tables that carry them.
var editorColumns = []addedColumn{
	{"entities", "last_edited_by_user"}, {"entities", "last_edited_by_tool"},
	{"relations", "last_edited_by_user"}, {"relations", "last_edited_by_tool"},
}

// originColumns record how an entity row's most recent write was produced
// (store.Origin). Entities only: a copy writes entity faces, never relations.
var originColumns = []addedColumn{
	{"entities", "origin_kind"}, {"entities", "origin_source"},
	{"entities", "origin_source_face"}, {"entities", "origin_source_type"},
	{"entities", "origin_definition"},
}

// addedColumn is one nullable TEXT column a rung adds to an existing table.
type addedColumn struct{ table, column string }

// addColumns returns a rung that adds each missing column as nullable TEXT.
// Existing rows keep NULL, which every such column reads as "not recorded".
//
// Probed per column rather than run blind: ALTER TABLE ADD COLUMN has no
// IF NOT EXISTS form, and schemaSQL, which runs before the ladder, already
// created the columns on a fresh database. The probe also keeps a re-run
// safe, as the ladder asks of every step.
func addColumns(cols []addedColumn) func(context.Context, *sql.Conn) error {
	return func(ctx context.Context, conn *sql.Conn) error {
		for _, c := range cols {
			var n int
			// table and column come from the literals above, never from
			// input; pragma_table_info takes its table name as a bind parameter.
			if err := conn.QueryRowContext(ctx,
				`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, c.table, c.column,
			).Scan(&n); err != nil {
				return fmt.Errorf("probe %s.%s: %w", c.table, c.column, err)
			}
			if n > 0 {
				continue
			}
			if _, err := conn.ExecContext(ctx,
				fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s TEXT", c.table, c.column)); err != nil {
				return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
			}
		}
		return nil
	}
}

// migrateToVersion4 installs the content-versioning schema on an existing
// database.
//
// Only the column is added here; the tables and indexes came from schemaSQL,
// which runs on every open before the ladder does. That ordering is why this
// step cannot simply re-run versionSchemaSQL: it indexes
// relations(rel_record_id), so schemaSQL would already have failed on a
// pre-v4 database before the ladder got a turn — see [ensureRelRecordIDColumn],
// which is called from the open path for exactly that reason.
//
// What is left for the step is the part schemaSQL genuinely cannot do: the
// backfill. CREATE TABLE IF NOT EXISTS reaches an existing database happily,
// but assigning a distinct lineage id to every relation already in it is data,
// not shape.
func migrateToVersion4(ctx context.Context, conn *sql.Conn) error {
	return backfillRelRecordIDs(ctx, conn)
}

// ensureRelRecordIDColumn adds the relation-lineage column when it is missing.
//
// This runs from the OPEN path, before schemaSQL, rather than from the ladder
// rung that conceptually owns it. The ordering forces it: schemaSQL runs on
// every open and creates an index on relations(rel_record_id), so on a
// pre-v4 database it would fail with "no such column" before the ladder could
// add it.
//
// Guarded by a pragma probe rather than executed unconditionally, because
// ALTER TABLE ADD COLUMN is the one statement in the versioning schema with no
// IF NOT EXISTS form: running it twice fails with "duplicate column name",
// which would make every second open of a migrated database an error.
//
// Checking the column rather than the schema version is deliberate. A v1
// database has no relations table at all, so schemaSQL creates it complete
// (rel_record_id included) and there is nothing to add — a version-gated ALTER
// would then fail on exactly the databases furthest behind. The column's own
// presence is the only question that has a correct answer on every path.
func (c *DB) ensureRelRecordIDColumn(ctx context.Context) error {
	// Two counts in one probe: how many columns the table has at all, and how
	// many of them are rel_record_id. The first distinguishes "no relations
	// table yet" — where schemaSQL is about to create it complete, and an
	// ALTER would fail — from "a table that predates the column".
	var columns, wanted int
	if err := c.db.QueryRowContext(ctx,
		`SELECT count(*), count(*) FILTER (WHERE name = 'rel_record_id')
		 FROM pragma_table_info('relations')`,
	).Scan(&columns, &wanted); err != nil {
		return fmt.Errorf("sqlitedb: probe relations for rel_record_id: %w", err)
	}
	if columns == 0 || wanted > 0 {
		return nil
	}
	// A relations table with no rel_record_id and no rows is still worth the
	// ALTER: the column is part of the shape, and the backfill below is a
	// no-op rather than a second condition to get right.
	if _, err := c.db.ExecContext(ctx, relRecordIDColumnDDL); err != nil {
		return fmt.Errorf("sqlitedb: add rel_record_id: %w", err)
	}
	return nil
}

// backfillRelRecordIDs assigns a distinct lineage id to every relation that
// predates the column.
//
// Every relation needs its OWN id, because rel_record_id is what separates two
// relations' histories. Leaving them all at the 0 sentinel would merge every
// pre-existing relation into one lineage — the exact bug the surrogate exists
// to prevent.
//
// Runs inside the migration's transaction, so either every relation gets an id
// or none do. Re-running is safe: a second pass finds no rows at 0.
func backfillRelRecordIDs(ctx context.Context, conn *sql.Conn) error {
	// rowid is stable within this transaction and unique per row, so it orders
	// the backfill deterministically without needing the composite key.
	rowids, err := relationRowidsNeedingID(ctx, conn)
	if err != nil {
		return err
	}
	if len(rowids) == 0 {
		return nil
	}

	// One reservation for the whole batch: the backfill stays two statements
	// plus one UPDATE per row regardless of relation count, and allocation
	// keeps the same shape as the single-id path so the two cannot drift.
	var first int64
	if err := conn.QueryRowContext(ctx,
		`UPDATE rel_record_seq SET next = next + ? WHERE id = 1 RETURNING next - ?`,
		len(rowids), len(rowids)).Scan(&first); err != nil {
		return fmt.Errorf("reserve %d relation lineage ids: %w", len(rowids), err)
	}
	for i, rowid := range rowids {
		if _, err := conn.ExecContext(ctx,
			`UPDATE relations SET rel_record_id = ? WHERE rowid = ?`,
			first+int64(i), rowid); err != nil {
			return fmt.Errorf("assign lineage id to relation rowid %d: %w", rowid, err)
		}
	}
	return nil
}

// relationRowidsNeedingID collects the rows still at the 0 sentinel.
//
// Read fully into memory before the UPDATEs rather than updated while the
// cursor is open: mutating the table a live query is walking is undefined
// under SQLite's ISOLATION rules, and the row count here is bounded by the
// relations a single-process database holds.
func relationRowidsNeedingID(ctx context.Context, conn *sql.Conn) ([]int64, error) {
	rows, err := conn.QueryContext(ctx,
		`SELECT rowid FROM relations WHERE rel_record_id = 0 ORDER BY rowid`)
	if err != nil {
		return nil, fmt.Errorf("scan relations for lineage backfill: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var rowids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan relation rowid: %w", err)
		}
		rowids = append(rowids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan relations for lineage backfill: %w", err)
	}
	return rowids, nil
}

// migrate stamps a fresh database, carries an older one forward, and refuses
// one written by a newer binary.
//
// fresh reports whether this database had no rela tables before schemaSQL ran;
// it MUST be measured before that, because schemaSQL is CREATE TABLE IF NOT
// EXISTS and afterwards the two cases are indistinguishable. A fresh database
// is already at the current shape, so it takes the stamp directly rather than
// replaying a ladder whose steps describe changes it never needed. Replaying
// it happens to work today only because the single step is IF NOT EXISTS; the
// first ordinary ALTER TABLE step would break every new install.
//
// The user_version marker matters more than it looks. schemaSQL being a silent
// NO-OP against an existing table of a DIFFERENT shape is exactly why: without
// a version an old database opens happily and then fails at the first query
// with "no such column", at runtime, on user data, with nothing pointing at
// the schema.
//
// Fail-loud on a newer version, matching pgstore.Migrate: a database from a
// newer binary is refused rather than opened and silently mis-read.
func (c *DB) migrate(ctx context.Context, fresh bool) error {
	found, err := c.userVersion(ctx)
	if err != nil {
		return err
	}

	switch {
	case found == schemaVersion:
		return nil
	case found > schemaVersion:
		return fmt.Errorf(
			"sqlitedb: %s was written by a newer rela (schema version %d, "+
				"this binary understands %d); upgrade rela rather than "+
				"downgrading the database",
			c.opts.Path, found, schemaVersion)
	case fresh:
		return c.setUserVersion(ctx, schemaVersion)
	}

	// An unstamped database with tables in it predates the marker, which is
	// version 1 by definition — that was the only shape shipped before
	// stamping existed.
	if found == 0 {
		found = 1
	}
	for _, m := range migrations[found-1:] {
		if err := c.applyMigration(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// isFresh reports whether this database has no rela tables yet.
//
// Must be called BEFORE schemaSQL — see the migrate method below.
//
// Checked against entities rather than project_files: entities has existed
// since v1, so its absence means "nothing has ever been created here", whereas
// project_files is absent on every pre-v2 database as well.
//
// An unreadable sqlite_master is an error rather than a guess in either
// direction. Assuming "not fresh" would replay the ladder over a database that
// may already be current, which is only safe while every step happens to be
// idempotent.
func (c *DB) isFresh(ctx context.Context) (bool, error) {
	var n int
	if err := c.db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='entities'`,
	).Scan(&n); err != nil {
		return false, fmt.Errorf("sqlitedb: inspect schema: %w", err)
	}
	return n == 0, nil
}

// applyMigration runs one step and its version bump in a single transaction.
//
// BEGIN IMMEDIATE on a pinned connection, matching sqlitestore's transactions
// and for the same
// measured reason: a DEFERRED transaction that reads before it writes has to
// upgrade its lock mid-flight, and that upgrade returns SQLITE_BUSY regardless
// of busy_timeout. The current step is write-only, but a backfill is the shape
// a future step is most likely to take, and mid-migration on user data is the
// worst possible moment to discover the rule.
//
// The deferred ROLLBACK is load-bearing for the same reason it is there: a
// connection returned to the pool with a transaction still open poisons every
// later use of it. It runs on WithoutCancel so a cancelled context still
// releases the transaction rather than abandoning it open.
func (c *DB) applyMigration(ctx context.Context, m migration) error {
	fail := func(err error) error {
		return fmt.Errorf("sqlitedb: migrate to v%d: %w", m.to, err)
	}

	conn, err := c.db.Conn(ctx)
	if err != nil {
		return fail(err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
		_ = conn.Close()
	}()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fail(err)
	}
	if err := m.apply(ctx, conn); err != nil {
		return fail(err)
	}
	// PRAGMA user_version takes no bind parameter, so the value is
	// interpolated. It comes from the ladder above, never from input.
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.to)); err != nil {
		return fail(fmt.Errorf("stamp version: %w", err))
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fail(err)
	}
	committed = true
	return nil
}

// userVersion reads the schema version stamped on the database.
func (c *DB) userVersion(ctx context.Context) (int, error) {
	var v int
	if err := c.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("sqlitedb: read user_version: %w", err)
	}
	return v, nil
}

// setUserVersion stamps the schema version on the database.
func (c *DB) setUserVersion(ctx context.Context, v int) error {
	// Interpolated for the same reason as in applyMigration: PRAGMA takes no
	// bind parameter, and v is a package constant.
	if _, err := c.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", v)); err != nil {
		return fmt.Errorf("sqlitedb: stamp user_version: %w", err)
	}
	return nil
}

// Status reports the version a database is stamped with and the version this
// binary expects, WITHOUT migrating it.
//
// Deliberately not implemented via [Open]: connecting runs the ladder, so
// it could only ever report "already current" and `rela db status` would have
// nothing to say. This opens read-only and takes no single-writer lock, so it
// can answer while a server is running.
//
// A database file that does not exist reports version 0 rather than an error:
// "not created yet" is a meaningful answer to "what version is it". A
// zero-byte file — a crash artifact — reports 0 too, and the two are
// deliberately conflated, because both mean "there is no usable schema here",
// which is what the caller is asking.
func Status(ctx context.Context, path string) (found, want int, err error) {
	if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
		return 0, schemaVersion, nil
	}
	db, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return 0, schemaVersion, fmt.Errorf("sqlitedb: open %s: %w", path, err)
	}
	defer func() { _ = db.Close() }()

	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&found); err != nil {
		return 0, schemaVersion, fmt.Errorf("sqlitedb: read user_version for %s: %w", path, err)
	}
	return found, schemaVersion, nil
}

// readOnlyDSN builds a read-only URI DSN for path.
//
// The `file:` scheme is REQUIRED to pass mode=ro, and it is also what makes
// escaping mandatory: in URI mode SQLite reads '#' as a fragment and '%' as a
// percent-escape, so a concatenated path containing either silently addresses
// a DIFFERENT file. Measured: a project at "…/a#b.db" opened (and, under this
// driver, CREATED) "…/a", read no schema from it and reported version 0 — a
// fabricated "database is behind" with a junk file left behind.
func readOnlyDSN(path string) string {
	u := url.URL{Scheme: "file", Opaque: (&url.URL{Path: path}).EscapedPath()}
	u.RawQuery = "mode=ro"
	return u.String()
}
