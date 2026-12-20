package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// relationPositionWire is the `position` body of a relation PATCH: move the
// edge among its siblings on one order side. Exactly one field is set. On
// the outgoing side Before and After name a sibling by its target id; with
// `direction: incoming` they name it by its source address, and the
// siblings are every edge into the path entity. Step moves one place up
// (-1) or down (1).
//
// The server computes the order value. A client that sent one would need
// the neighbors on either side, which a paged or filtered list does not
// have, and it would race any other writer.
type relationPositionWire struct {
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Step   int    `json:"step,omitempty"`
}

// relationPositionRequest is a position PATCH after the handler's gates:
// the path entity and the peer are readable, and key names the stored edge
// at its source's tail.
type relationPositionRequest struct {
	key       entityPkg.RelationKey
	position  relationPositionWire
	incoming  bool
	sources   []relationSource
	metaGiven bool
}

// writeRelationPosition answers a position PATCH. It runs the meta-field
// affordance gate on the order key, the same gate an explicit
// `meta: {_order_out: n}` meets, so a field the operator made read-only
// cannot be written through a move either. On the incoming side the gate
// runs for the source of every edge the move may write, since a densify
// rewrites edges of other sources; the manager authorizes those writes. A
// sibling the principal cannot read and one that is not a sibling at all get
// the same 404 a hidden peer gets, so the position is no existence oracle.
//
// A package function taking the handler, not a writeHandler method: the
// handler is at its plimsoll method line.
func writeRelationPosition(w http.ResponseWriter, r *http.Request, h *writeHandler, req relationPositionRequest) {
	if req.metaGiven {
		writeV1Error(w, r, http.StatusBadRequest, "order_position_invalid",
			"position cannot be combined with meta", "")
		return
	}
	prop := orderPropertyOf(h.schema().Meta, req.key.Type, req.incoming)
	if prop == "" {
		writeV1Error(w, r, http.StatusBadRequest, "relation_not_orderable",
			notOrderableTitle(req.incoming), req.key.Type)
		return
	}
	pos := entityPkg.OrderPosition{
		Before: req.position.Before, After: req.position.After, Step: req.position.Step, Incoming: req.incoming,
	}
	if pos.Before != "" && pos.After != "" {
		writeV1Error(w, r, http.StatusBadRequest, "order_position_invalid",
			"name exactly one of before, after and step", "")
		return
	}
	if ref := pos.Before + pos.After; ref != "" && !familyReadableOr404(w, r, h.visible, relationTargetID(ref)) {
		return
	}

	siblings, err := visibleSiblings(r.Context(), h, req.key, req.incoming)
	if err != nil {
		writeGateError(w, r, err)
		return
	}
	if !orderKeyAllowed(w, r, h, req.key.Type, req.sources, siblings, req.incoming, prop) {
		return
	}
	pos.Among = make([]entityPkg.RelationKey, 0, len(siblings))
	for _, rel := range siblings {
		pos.Among = append(pos.Among, rel.Identity())
	}

	_, err = h.manager.UpdateRelation(r.Context(), req.key, entityPkg.RelationOptions{Position: &pos})
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case writeForbiddenIfACLDenied(w, r, err):
	case writeFieldWriteRefused(w, r, err):
	case errors.Is(err, entitymanager.ErrOrderRefNotSibling):
		writeV1Error(w, r, http.StatusNotFound, "not_found", entityNotFoundTitle, "")
	case errors.Is(err, entitymanager.ErrInvalidOrderPosition):
		writeV1Error(w, r, http.StatusBadRequest, "order_position_invalid", "Invalid order position", err.Error())
	case errors.Is(err, entitymanager.ErrRelationNotOrderable):
		writeV1Error(w, r, http.StatusBadRequest, "relation_not_orderable",
			notOrderableTitle(req.incoming), req.key.Type)
	case errors.Is(err, entitymanager.ErrRelationNotFound):
		writeV1Error(w, r, http.StatusNotFound, "relation_not_found", "Relation not found", "")
	default:
		slog.ErrorContext(r.Context(), "relation move failed", "relation", req.key.Type, "err", err)
		writeV1Error(w, r, http.StatusInternalServerError, "internal_error", "Could not move the relation", "")
	}
}

// orderKeyDenial runs the meta-field affordance gate on the order key prop
// for every source whose edge a reorder may rewrite: own on the outgoing
// side, the source of each edge in siblings on the incoming side, since a
// densify or a renumber there rewrites edges of other sources. It returns
// the source row that refused and the refusal, or a read fault.
func orderKeyDenial(
	ctx context.Context, h *writeHandler, relType string, own []relationSource,
	siblings []*entityPkg.Relation, incoming bool, prop string,
) (*entityPkg.Entity, *AffordanceDenialError, error) {
	sources := own
	if incoming {
		var err error
		if sources, err = siblingSources(ctx, h.affordances, relType, siblings); err != nil {
			return nil, nil, err
		}
	}
	order := map[string]any{prop: 0.0}
	source, denial := h.affordances.relationMetaDenial(ctx, sources, relType, order, nil)
	return source, denial, nil
}

// orderKeyAllowed is [orderKeyDenial] that answers a refusal or a read
// fault itself, and reports whether the write may continue.
func orderKeyAllowed(
	w http.ResponseWriter, r *http.Request, h *writeHandler, relType string, own []relationSource,
	siblings []*entityPkg.Relation, incoming bool, prop string,
) bool {
	source, denial, err := orderKeyDenial(r.Context(), h, relType, own, siblings, incoming, prop)
	return orderGateAnswered(w, r, h, source, denial, err)
}

// renumberOrderDenial is [orderKeyDenial] for the renumber an explicit
// incoming order write in meta may cause (BUG-T0MFVJG): when the new value
// collapses a gap among the edges into the target that the principal can
// read, the order key must be writable for the source of each. It is an
// early 403 only. The manager judges the renumber again from its own read,
// with the update ACL and the order key, and that plan is the decision.
func renumberOrderDenial(
	ctx context.Context, h *writeHandler, key entityPkg.RelationKey, meta map[string]any,
) (*entityPkg.Entity, *AffordanceDenialError, error) {
	prop := orderPropertyOf(h.schema().Meta, key.Type, true)
	value, set := meta[prop]
	if prop == "" || !set {
		return nil, nil, nil
	}
	siblings, err := visibleSiblings(ctx, h, key, true)
	if err != nil {
		return nil, nil, err
	}
	if !entitymanager.RenumberFollows(siblings, key, prop, value) {
		return nil, nil, nil
	}
	return orderKeyDenial(ctx, h, key.Type, nil, siblings, true, prop)
}

// renumberOrderAllowed is [renumberOrderDenial] for the single-relation
// PATCH: it answers a refusal or a read fault itself, and reports whether
// the write may continue.
func renumberOrderAllowed(
	w http.ResponseWriter, r *http.Request, h *writeHandler, key entityPkg.RelationKey, meta map[string]any,
) bool {
	source, denial, err := renumberOrderDenial(r.Context(), h, key, meta)
	return orderGateAnswered(w, r, h, source, denial, err)
}

// bulkRenumberGate is [renumberOrderDenial] for the relations wrapper of an
// entity PATCH. It returns the refusal as an error, and a read fault as a
// gateFaultError, as [affordanceService.validateRelationOps] reports them.
func bulkRenumberGate(h *writeHandler) renumberGate {
	return func(ctx context.Context, key entityPkg.RelationKey, meta map[string]any) error {
		_, denial, err := renumberOrderDenial(ctx, h, key, meta)
		switch {
		case err != nil:
			return &gateFaultError{err: err}
		case denial != nil:
			return denial
		}
		return nil
	}
}

// orderGateAnswered answers a refusal with 403 and a read fault with the
// gate error, and reports whether the write may continue.
func orderGateAnswered(
	w http.ResponseWriter, r *http.Request, h *writeHandler, source *entityPkg.Entity,
	denial *AffordanceDenialError, err error,
) bool {
	switch {
	case err != nil:
		writeGateError(w, r, err)
		return false
	case denial != nil:
		h.denyAfford(r.Context(), w, r, source, *denial)
		return false
	}
	return true
}

// orderPropertyOf returns the order property of relType's side, or "" when
// that side is not orderable.
func orderPropertyOf(meta *metamodel.Metamodel, relType string, incoming bool) string {
	def, ok := meta.Relations[relType]
	switch {
	case !ok:
		return ""
	case incoming:
		return def.IncomingOrderProperty()
	}
	return def.OutgoingOrderProperty()
}

func notOrderableTitle(incoming bool) string {
	return "Relation is not orderable on the " + directionLabel(incoming) + " side"
}

// visibleSiblings lists the edges the move may consider, whose endpoints
// the principal may read. On the outgoing side these are the source's
// edges of the type on the moved edge's own tail; on the incoming side,
// every edge of the type into the target. The manager plans the move among
// these only, so neither a step nor a new value depends on an edge the
// principal cannot see. A failed read or gate is returned, never folded
// into a shorter list.
func visibleSiblings(
	ctx context.Context, h *writeHandler, key entityPkg.RelationKey, incoming bool,
) ([]*entityPkg.Relation, error) {
	q := store.RelationQuery{From: key.From, Type: key.Type}
	if incoming {
		q = store.RelationQuery{To: key.To, Type: key.Type}
	}
	var rels []*entityPkg.Relation
	for rel, err := range h.store.ListRelations(ctx, q) {
		if err != nil {
			return nil, err
		}
		if incoming || rel.FromFace == key.FromFace {
			rels = append(rels, rel)
		}
	}
	return h.visible.readableRelations(ctx, rels)
}
