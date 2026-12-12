package visibility

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
)

// BatchRowGate is the OPTIONAL batch half of a [RowGate]: the row verdicts
// for ids of several types in one call, which [acl.ReadableFacesByType]
// answers in one store query. It follows [acl.ReadableFacesByType]'s error
// contract: the result holds every type that was answered, also on error.
//
// Optional, like [FaceGate], because every test double satisfies RowGate.
// Unlike FaceGate, a gate without it gives the same answers through
// [RowVerdictsByType]'s per-type fallback, only in more store calls. So a
// production gate that lost it would not fail any verdict test; the compile
// checks next to [DeclarativeGate] and the store-call budget tests guard it.
type BatchRowGate interface {
	ReadableFacesByType(ctx context.Context, idsByType map[string][]string) (map[string]acl.FaceVerdicts, error)
}

var _ BatchRowGate = DeclarativeGate{}

// RowVerdictsByType is [RowGate.ReadableFacesMany] for several types: the
// gate's [BatchRowGate] answer when it has one, else one ReadableFacesMany
// per type in sorted order. Either way the result holds every type that was
// answered, also on error; a type absent from it must be read as denied.
func RowVerdictsByType(
	ctx context.Context, gate RowGate, idsByType map[string][]string,
) (map[string]acl.FaceVerdicts, error) {
	if len(idsByType) == 0 {
		return map[string]acl.FaceVerdicts{}, nil
	}
	if bg, ok := gate.(BatchRowGate); ok {
		out, err := bg.ReadableFacesByType(ctx, idsByType)
		if out == nil {
			out = map[string]acl.FaceVerdicts{}
		}
		return out, err
	}
	out := make(map[string]acl.FaceVerdicts, len(idsByType))
	var errs []error
	for _, typ := range slices.Sorted(maps.Keys(idsByType)) {
		v, err := gate.ReadableFacesMany(ctx, typ, idsByType[typ])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", typ, err))
			continue
		}
		out[typ] = v
	}
	return out, errors.Join(errs...)
}

// Unanswered returns, sorted, the types of idsByType that verdicts holds no
// answer for: the types a [RowVerdictsByType] error left denied.
func Unanswered(idsByType map[string][]string, verdicts map[string]acl.FaceVerdicts) []string {
	var out []string
	for _, typ := range slices.Sorted(maps.Keys(idsByType)) {
		if _, ok := verdicts[typ]; !ok {
			out = append(out, typ)
		}
	}
	return out
}
