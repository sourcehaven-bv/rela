package sqlitestore

import (
	"context"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search"
)

// searchTextReindexBatch is the rows reindexSearchText fills per
// transaction, so a large upgraded database does not hold the write lock for
// the whole backfill.
const searchTextReindexBatch = 500

// reindexSearchText fills entities.search_text for every row that has none:
// the rows written before the v22 rung (BUG-YG126C). Until it runs, such a
// row is out of the search index. [New] runs it, so a store never serves a
// search over a half-filled index. Each batch is one write transaction.
func reindexSearchText(ctx context.Context, s *session) error {
	for {
		var pending bool
		err := s.q().QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM entities WHERE search_text IS NULL)`).Scan(&pending)
		if err != nil || !pending {
			return err
		}
		err = s.inTx(ctx, reindexSearchTextBatch)
		if err != nil {
			return err
		}
	}
}

// reindexSearchTextBatch fills one batch inside the transaction view.
func reindexSearchTextBatch(ctx context.Context, view *session) error {
	batch, err := pendingSearchText(ctx, view)
	if err != nil {
		return err
	}
	for _, e := range batch {
		if _, err := view.write(ctx, `UPDATE entities SET search_text = ? WHERE id = ? AND face = ?`,
			search.IndexText(e), e.ID, string(e.Face)); err != nil {
			return err
		}
	}
	return nil
}

// pendingSearchText reads one batch of rows that have no search text. The
// rows are closed before the caller writes, since the view has one
// connection.
func pendingSearchText(ctx context.Context, view *session) ([]*entity.Entity, error) {
	rows, err := view.q().QueryContext(ctx,
		`SELECT id, face, properties, content FROM entities WHERE search_text IS NULL LIMIT ?`,
		searchTextReindexBatch)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var batch []*entity.Entity
	for rows.Next() {
		var id, face, props, content string
		if err := rows.Scan(&id, &face, &props, &content); err != nil {
			return nil, err
		}
		p, err := unmarshalProps(props)
		if err != nil {
			return nil, fmt.Errorf("entity %s face %q: %w", id, face, err)
		}
		batch = append(batch, &entity.Entity{ID: id, Face: entity.Face(face), Properties: p, Content: content})
	}
	return batch, rows.Err()
}
