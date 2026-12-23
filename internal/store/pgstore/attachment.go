package pgstore

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// AttachFamilyFile stores (or replaces) a file attachment on an entity. The
// entity must exist (store.ErrNotFound otherwise). The reader is consumed into
// memory up to the shared store.MaxAttachmentBytes backstop, the cap every
// backend enforces. A same-name re-attach replaces only that one row; sibling
// files are untouched.
//
// With a [BlobStore] the bytes go to object storage and the row names the
// object (see blob.go for the protocol); otherwise they go in the row.
// content_type keeps its empty default: the service layer derives it from
// the file name.
func (s attachments) AttachFamilyFile(ctx context.Context, entityID, property, fileName string, r io.Reader) error {
	if err := validateProperty(property); err != nil {
		return err
	}
	if err := store.ValidateFileName(fileName); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(r, store.MaxAttachmentBytes+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > store.MaxAttachmentBytes {
		return store.ErrAttachmentTooLarge
	}
	if s.blobs != nil {
		return s.blobs.attach(ctx, s.db, s.inTransaction(), entityID, property, fileName, data)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	if err := requireEntity(ctx, tx, entityID); err != nil {
		return err
	}
	const q = `
		INSERT INTO attachments (entity_id, property, file_name, bytes, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (entity_id, property, file_name)
		DO UPDATE SET bytes = excluded.bytes, object_sha256 = NULL, object_size = NULL, object_gen = NULL,
		             updated_at = now(), seq = nextval('rela_seq')`
	if _, err := tx.Exec(ctx, q, entityID, property, fileName, data); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// attach uploads data under a new key and records the row. Outside a
// [Store.Tx] the key is reserved first and the upload runs with no
// transaction open; inside one, the upload runs under the shared object lock.
func (b *blobBinding) attach(
	ctx context.Context, db DBTX, nested bool, entityID, property, fileName string, data []byte,
) error {
	scope, err := b.scopeFor(ctx, db)
	if err != nil {
		return err
	}
	sum := store.HashAttachment(data)
	var gen string
	if !nested {
		gen, err = reserveObject(ctx, db, b.store, scope, sum, data)
		if err != nil {
			return err
		}
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	if nested {
		err = lockObject(ctx, tx, scope.schema, sum, true)
	} else {
		err = claimReservation(ctx, tx, sum, gen)
	}
	if err != nil {
		return err
	}
	err = requireEntity(ctx, tx, entityID)
	if err != nil {
		return err
	}
	if nested {
		gen, err = putObject(ctx, b.store, scope, sum, data)
		if err != nil {
			return err
		}
	}
	const q = `
		INSERT INTO attachments (entity_id, property, file_name, bytes, object_sha256, object_size, object_gen,
		                         updated_at)
		VALUES ($1, $2, $3, NULL, $4, $5, $6, now())
		ON CONFLICT (entity_id, property, file_name)
		DO UPDATE SET bytes = NULL, object_sha256 = excluded.object_sha256,
		             object_size = excluded.object_size, object_gen = excluded.object_gen,
		             updated_at = now(), seq = nextval('rela_seq')`
	if _, err = tx.Exec(ctx, q, entityID, property, fileName, sum, int64(len(data)), gen); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// requireEntity returns store.ErrNotFound unless some face of id exists.
func requireEntity(ctx context.Context, tx pgx.Tx, id string) error {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT true FROM entities WHERE id = $1 LIMIT 1`, id).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

// ReadFamilyAttachment returns a reader over the stored bytes, or
// store.ErrNotFound. Bytes from object storage are verified against the
// recorded SHA-256 before the reader is returned.
func (s attachments) ReadFamilyAttachment(
	ctx context.Context, entityID, property, fileName string,
) (io.ReadCloser, error) {
	const q = `SELECT bytes, object_sha256, object_gen FROM attachments
	           WHERE entity_id = $1 AND property = $2 AND file_name = $3`
	var data []byte
	var sum, gen *string
	err := s.db.QueryRow(ctx, q, entityID, property, fileName).Scan(&data, &sum, &gen)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if sum != nil {
		data, err = readObject(ctx, s.blobs, s.db, *sum, gen)
		if err != nil {
			return nil, err
		}
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// DeleteFamilyAttachment removes an attachment. Returns store.ErrNotFound if absent.
func (s attachments) DeleteFamilyAttachment(ctx context.Context, entityID, property, fileName string) error {
	const q = `DELETE FROM attachments WHERE entity_id = $1 AND property = $2 AND file_name = $3`
	tag, err := s.db.Exec(ctx, q, entityID, property, fileName)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

// ListFamilyAttachments lists an entity's attachments. Returns store.ErrNotFound if
// the entity does not exist.
func (s attachments) ListFamilyAttachments(ctx context.Context, entityID string) ([]store.AttachmentInfo, error) {
	var exists bool
	err := s.db.QueryRow(ctx, `SELECT true FROM entities WHERE id = $1 LIMIT 1`, entityID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	const q = `SELECT entity_id, property, file_name, content_type,
	                  COALESCE(octet_length(bytes), object_size), COALESCE(sha256, object_sha256)
	           FROM attachments WHERE entity_id = $1 ORDER BY property ASC, file_name ASC`
	rows, err := s.db.Query(ctx, q, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []store.AttachmentInfo
	for rows.Next() {
		var info store.AttachmentInfo
		if err := rows.Scan(
			&info.EntityID, &info.Property, &info.FileName, &info.ContentType, &info.Size, &info.SHA256,
		); err != nil {
			return nil, err
		}
		result = append(result, info)
	}
	return result, rows.Err()
}
