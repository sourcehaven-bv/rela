package httpapi

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// ctxRowGate adapts the httpapi per-request read gate to
// [visibility.RowGate]. Each call resolves the gate FROM CTX
// (readGateFromContext), so the wrapper inherits exactly the per-request
// nop/acl selection attachACLRequest sets up: under no ACL policy the nop
// gate permits everything (byte-parity), and under a policy the
// ctx-attached acl.Request provides the amortized per-request scope
// (RR-JJYW / RR-MXKD2O — httpapi already binds one Request per request,
// so no separate Bind call is needed here).
type ctxRowGate struct{}

// PermitsRead implements [visibility.RowGate].
func (ctxRowGate) PermitsRead(ctx context.Context, entityType, id string) (bool, error) {
	return readGateFromContext(ctx).PermitsRead(ctx, entityType, id)
}

// ReadableFacesMany implements [visibility.RowGate].
func (ctxRowGate) ReadableFacesMany(
	ctx context.Context, entityType string, ids []string,
) (acl.FaceVerdicts, error) {
	return readGateFromContext(ctx).ReadableFacesMany(ctx, entityType, ids)
}

// ReadableFacesByType implements [visibility.BatchRowGate] over the
// ctx-resolved gate: one store call under an ACL policy, through
// [visibility.RowVerdictsByType].
func (ctxRowGate) ReadableFacesByType(
	ctx context.Context, idsByType map[string][]string,
) (map[string]acl.FaceVerdicts, error) {
	return visibility.RowVerdictsByType(ctx, readGateFromContext(ctx), idsByType)
}

var (
	_ visibility.BatchRowGate = ctxRowGate{}
	_ visibility.BatchRowGate = aclReadGate{}
)

// PermittedFaces implements [visibility.FaceGate], from the same ctx-resolved
// gate the two row methods use.
//
// Without this the wrapper would row-gate but not face-gate, which was a
// cross-principal content leak: the view surface served a draft body to a
// principal granted only `policy@published` (TKT-O7R2A1).
func (ctxRowGate) PermittedFaces(ctx context.Context, entityType string) ([]entityPkg.Face, error) {
	return readGateFromContext(ctx).ReadQuery(ctx, entityType).Faces, nil
}

// ReadableFaces implements [visibility.FaceSetGate] from the same read scope,
// so a type this principal may not read is the empty set, not every face.
func (ctxRowGate) ReadableFaces(ctx context.Context, entityType string) (visibility.FaceSet, error) {
	return visibility.FaceSetOf(readGateFromContext(ctx).ReadQuery(ctx, entityType)), nil
}

// affRedactor adapts the httpapi affordance service to
// [visibility.FieldRedactor]. The aff closure (not a captured value)
// keeps test builders free to swap App.affordances after construction.
// Under the Nop resolver hiddenProperties returns nil — nothing hidden —
// which is the correct no-policy parity, not a fail-open (the resolver's
// own failure modes resolve fail-closed inside affordances).
type affRedactor struct {
	aff func() affordanceService
}

// HiddenProperties implements [visibility.FieldRedactor].
func (a affRedactor) HiddenProperties(ctx context.Context, e *entityPkg.Entity) map[string]struct{} {
	return a.aff().hiddenProperties(ctx, e)
}

// PrimeTraversals implements [visibility.TraversalPrimer], so a
// [visibility.PolicyReader] over this redactor answers the page's grant
// traversals in one batch.
func (a affRedactor) PrimeTraversals(ctx context.Context, rows []*entityPkg.Entity) context.Context {
	return primeVerdicts(ctx, a.aff().resolver(), rows)
}
