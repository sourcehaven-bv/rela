package sqlaudit

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/audit"
)

// Values returns the kept property values of the records with the given
// seqs ([audit.Record.Values]), by seq. A seq whose record kept none is
// absent. One query, whatever the number of seqs.
//
// It is ungated, like [Log.ForEntity]: the change list reads it through
// internal/visibility, which decides which values a reader may see.
func (l *Log) Values(ctx context.Context, seqs []int64) (map[int64][]audit.FieldChange, error) {
	out := map[int64][]audit.FieldChange{}
	if len(seqs) == 0 {
		return out, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(seqs)), ", ")
	args := make([]any, len(seqs))
	for i, s := range seqs {
		args[i] = s
	}
	rows, err := l.db.Query(ctx, `SELECT seq, doc FROM audit_values WHERE seq IN (`+marks+`)`, args...)
	if err != nil {
		return nil, l.errf("values: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			seq int64
			doc string
		)
		if err := rows.Scan(&seq, &doc); err != nil {
			return nil, l.errf("values: %w", err)
		}
		var vals []audit.FieldChange
		if err := json.Unmarshal([]byte(doc), &vals); err != nil {
			return nil, l.errf("values: seq %d: %w", seq, err)
		}
		out[seq] = vals
	}
	if err := rows.Err(); err != nil {
		return nil, l.errf("values: %w", err)
	}
	return out, nil
}

// PurgeValues erases the kept property values of every record that names
// entityID at face (or at no recorded face), and returns how many records
// lost theirs. The records themselves stay, so the hash chain still
// verifies. It is the audit log's part of erasing a face's content (`rela
// history-purge --all`).
func (l *Log) PurgeValues(ctx context.Context, entityID, face string) (int64, error) {
	n, err := l.db.Exec(ctx, `DELETE FROM audit_values
		WHERE seq IN (SELECT seq FROM audit_subjects WHERE entity_id = ? AND face IN (?, ''))`, entityID, face)
	if err != nil {
		return 0, l.errf("purge values: %w", err)
	}
	return n, nil
}
