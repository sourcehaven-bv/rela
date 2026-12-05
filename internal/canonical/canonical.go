// Package canonical hashes an [entity.Entity] or [entity.Relation] with the
// public view hash in pkg/viewhash. See that package for what the hash covers
// and why it is backend-independent.
package canonical

import (
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/pkg/viewhash"
)

// Digest is [viewhash.Digest].
type Digest = viewhash.Digest

// ParseDigest is [viewhash.ParseDigest].
func ParseDigest(s string) (Digest, error) { return viewhash.ParseDigest(s) }

// HashEntity returns [SumEntity] in hex.
func HashEntity(e entity.Entity) string { return SumEntity(e).String() }

// SumEntity returns the view hash of e. UpdatedAt, Inaccessible and Redacted
// are not content and are left out.
func SumEntity(e entity.Entity) Digest {
	return viewhash.SumEntity(viewhash.Entity{
		ID:         e.ID,
		Face:       string(e.Face),
		Type:       e.Type,
		Properties: e.Properties,
		Content:    e.Content,
	})
}

// HashRelation returns [SumRelation] in hex.
func HashRelation(r entity.Relation) string { return SumRelation(r).String() }

// SumRelation returns the view hash of r. UpdatedAt and Inaccessible are not
// content and are left out.
func SumRelation(r entity.Relation) Digest {
	return viewhash.SumRelation(viewhash.Relation{
		From:       r.From,
		FromFace:   string(r.FromFace),
		Type:       r.Type,
		To:         r.To,
		Properties: r.Properties,
		Content:    r.Content,
	})
}
