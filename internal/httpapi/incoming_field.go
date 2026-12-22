package httpapi

import (
	"context"
	"log/slog"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// incomingFieldVerdicts reports whether the principal may add relType edges
// that end at e, and remove the ones from shown, the sources on screen
// (TKT-ROK3IMR). Each verdict asks the two gates of the PATCH that writes the
// edge: the affordance gate and the ACL. It is a hint; the write authorizes
// again.
//
// Both are false when the PATCH cannot name the relation, when the field cannot
// show its edges ([incomingWritable]), for a past version, and when a source
// cannot be read. A source the reader does not see is not
// judged, because the verdict would then tell that it exists.
func incomingFieldVerdicts(
	ctx context.Context, svc affordanceService, e *entityPkg.Entity, relType string, shown []v1.SectionFieldTarget,
) (creatable, removable bool) {
	if _, past := asOfFromContext(ctx); past || !incomingWritable(svc.meta(), relType) {
		return false, false
	}
	creatable = anySourceAllows(ctx, svc, relType, RelationOpCreate)
	if len(shown) == 0 {
		return creatable, anySourceAllows(ctx, svc, relType, RelationOpRemove)
	}
	return creatable, shownRemovable(ctx, svc, e, relType, shown)
}

// incomingWritable reports whether a PATCH of the edge's target can name
// relType (the schema declares an inverse, and that key means incoming) and the
// field can show the result. It cannot show a content-scoped edge from a type
// with faces, which config validation refuses in a view.
func incomingWritable(meta *metamodel.Metamodel, relType string) bool {
	def, ok := meta.GetRelationDef(relType)
	if !ok || def.Inverse == nil || def.Inverse.ID == "" {
		return false
	}
	hasFaces := func(typ string) bool { return len(metamodel.FacesOf(meta, typ)) > 0 }
	if def.Scope.IsContent() && slices.ContainsFunc(def.From, hasFaces) {
		return false
	}
	canonical, incoming, ok := resolveDirection(meta, def.Inverse.ID)
	return ok && incoming && canonical == relType
}

// anySourceAllows reports whether the policy allows op on a relType edge
// whichever entity it starts at. The source is not known before a pick, so
// every source type must allow it, without help from a `when:` or a role held
// on one entity. The edge has no face; see [incomingWritable].
func anySourceAllows(ctx context.Context, svc affordanceService, relType string, op RelationOp) bool {
	meta := svc.meta()
	def, ok := meta.GetRelationDef(relType)
	if !ok || len(def.From) == 0 {
		return false
	}
	for _, typ := range def.From {
		src := relationSource{row: &entityPkg.Entity{Type: typ}, unconditional: true}
		if svc.validateRelationOp(ctx, src, relType, op) != nil {
			return false
		}
		req := relationOpRequest(meta, op, relType, typ, "", entityPkg.ImplicitFace)
		if !everyRowAllows(ctx, svc.acl(), req) {
			return false
		}
	}
	return true
}

// relationOpRequest is the request the manager authorizes op with.
func relationOpRequest(
	meta *metamodel.Metamodel, op RelationOp, relType, fromType, fromID string, tail entityPkg.Face,
) acl.WriteRequest {
	if op == RelationOpCreate {
		return translateRelationCreate(meta, relType, fromType, fromID, tail)
	}
	return translateRelationDelete(meta, relType, fromType, fromID, tail)
}

// everyRowAllows reports whether a authorizes req, a relation write without a
// source id, for every stored source. AuthorizeWrite reads such a create as an
// edge from a new entity, on which conditional grants count, so a policy is
// also asked for its reach over stored rows.
func everyRowAllows(ctx context.Context, a acl.ACL, req acl.WriteRequest) bool {
	if !a.AuthorizeWrite(ctx, req).Allow {
		return false
	}
	d, ok := a.(*acl.Declarative)
	if !ok {
		return true
	}
	scope, err := d.RequestFrom(ctx)
	if err != nil {
		return false
	}
	subject, ok := req.Subject.(acl.RelationSubject)
	if !ok {
		return false
	}
	every, _ := acl.RelationWriteReach(scope, req.Op, subject)
	return every
}

// shownRemovable reports whether the principal may remove every relType edge
// into e from the sources in shown. The sources are read in one batch.
func shownRemovable(
	ctx context.Context, svc affordanceService, e *entityPkg.Entity, relType string, shown []v1.SectionFieldTarget,
) bool {
	edges, err := shownIncomingEdges(ctx, svc, e, relType, shown)
	if err != nil {
		slog.WarnContext(ctx, "relation field: reading edges failed; not removable", "relation", relType, "err", err)
		return false
	}
	groups, err := incomingSources(ctx, svc, relType, edges)
	if err != nil || len(groups) == 0 {
		return false
	}
	var rows []*entityPkg.Entity
	for _, g := range groups {
		if len(g.sources) == 0 || g.sources[0].row == nil {
			return false
		}
		rows = append(rows, g.sources[0].row)
	}
	ctx = primeVerdicts(ctx, svc.resolver(), rows)
	for _, g := range groups {
		if _, denial := svc.relationOpDenial(ctx, g.sources, relType, RelationOpRemove); denial != nil {
			return false
		}
		req := relationOpRequest(svc.meta(), RelationOpRemove, relType, g.sources[0].row.Type, g.from, g.tail)
		if !svc.acl().AuthorizeWrite(ctx, req).Allow {
			return false
		}
	}
	return true
}

// shownIncomingEdges returns the relType edges into e that the field shows:
// those from shown, at the face [viewsHandler.relationColumnTargets] serves
// them.
func shownIncomingEdges(
	ctx context.Context, svc affordanceService, e *entityPkg.Entity, relType string, shown []v1.SectionFieldTarget,
) ([]*entityPkg.Relation, error) {
	visible := make(map[string]bool, len(shown))
	for _, t := range shown {
		visible[t.ID] = true
	}
	var out []*entityPkg.Relation
	q := store.RelationQuery{EntityIDs: []string{e.ID}, Type: relType, Direction: store.DirectionIncoming}
	for r, err := range svc.store.ListRelations(ctx, q) {
		if err != nil {
			return nil, err
		}
		if visible[r.From] && ownedByFace(svc.meta(), r, incomingSourceFace(r, e.Face)) {
			out = append(out, r)
		}
	}
	return out, nil
}
