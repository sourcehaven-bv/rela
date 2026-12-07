// Package reconcile builds elements of rela's reconciliation protocol from
// [entity.Entity] and [entity.Relation] views. The protocol itself (element,
// fingerprint, range, ordering and the rules that bind callers) is defined in
// pkg/reconcile; read its package doc before listing or summing elements.
package reconcile

import (
	"github.com/Sourcehaven-BV/rela/internal/canonical"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	pubrecon "github.com/Sourcehaven-BV/rela/pkg/reconcile"
)

type (
	// Kind is [pubrecon.Kind].
	Kind = pubrecon.Kind
	// Element is [pubrecon.Element].
	Element = pubrecon.Element
	// Fingerprint is [pubrecon.Fingerprint].
	Fingerprint = pubrecon.Fingerprint
	// Range is [pubrecon.Range].
	Range = pubrecon.Range
	// Columns is [pubrecon.Columns].
	Columns = pubrecon.Columns
)

// The two element kinds.
const (
	KindEntity   = pubrecon.KindEntity
	KindRelation = pubrecon.KindRelation
)

// ParseKind is [pubrecon.ParseKind].
func ParseKind(b byte) (Kind, error) { return pubrecon.ParseKind(b) }

// ParseFingerprint is [pubrecon.ParseFingerprint].
func ParseFingerprint(s string) (Fingerprint, error) { return pubrecon.ParseFingerprint(s) }

// FingerprintFromLimbSums is [pubrecon.FingerprintFromLimbSums].
func FingerprintFromLimbSums(sums [4]uint64) Fingerprint {
	return pubrecon.FingerprintFromLimbSums(sums)
}

// EntityElement returns the element for view, the entity as the reader sees
// it. Hidden values must already be gone from view.
func EntityElement(view entity.Entity) Element {
	return Element{
		Kind:    KindEntity,
		Address: EntityAddress(view.Type, view.Ref()),
		Hash:    canonical.SumEntity(view),
	}
}

// RelationElement returns the element for view, the relation as the reader
// sees it. Hidden values must already be gone from view, and both endpoints
// must be readable and in scope.
func RelationElement(view entity.Relation) Element {
	return Element{
		Kind:    KindRelation,
		Address: view.Identity().String(),
		Hash:    canonical.SumRelation(view),
	}
}

// EntityAddress returns the address of the entity face row ref of type
// typeName: "type/id", or "type/id@face" for a non-implicit face.
func EntityAddress(typeName string, ref entity.Ref) string {
	return pubrecon.EntityAddress(typeName, ref.ID, string(ref.Face))
}
