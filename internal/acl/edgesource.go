package acl

import "github.com/Sourcehaven-BV/rela/internal/entity"

// EdgeSource is one judgement a `relations:` rule makes about the source of
// an edge. Row is the source row, and the audit subject of a refusal. With
// HiddenFace set, Row stands for a face of its entity the caller cannot read,
// and the verdict is the one that holds whatever that face stores.
type EdgeSource struct {
	Row        *entity.Entity
	HiddenFace bool
}
