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

// orderKeyAllowed runs the meta-field affordance gate on the order key prop
// for every source whose edge a reorder may rewrite: own on the outgoing
// side, the source of each edge in siblings on the incoming side, since a
// densify or a renumber there rewrites edges of other sources. It answers
// the refusal and returns false when the write must stop.
func orderKeyAllowed(
	w http.ResponseWriter, r *http.Request, h *writeHandler, relType string, own []relationSource,
	siblings []*entityPkg.Relation, incoming bool, prop string,
) bool {
	sources := own
	if incoming {
		var err error
		if sources, err = siblingSources(r.Context(), h.affordances, relType, siblings); err != nil {
			writeGateError(w, r, err)
			return false
		}
	}
	order := map[string]any{prop: 0.0}
	source, denial := h.affordances.relationMetaDenial(r.Context(), sources, relType, order, nil)
	if denial != nil {
		h.denyAfford(r.Context(), w, r, source, *denial)
		return false
	}
	return true
}

// renumberOrderAllowed is [orderKeyAllowed] for the renumber an explicit
// incoming order write in meta may cause (BUG-T0MFVJG). When the new value
// collapses a gap among the edges into the target that the principal can
// read, the manager renumbers them all, so the order key must be writable
// for the source of each, as for a move. The manager authorizes the updates
// and leaves the edges the principal cannot read alone.
func renumberOrderAllowed(
	w http.ResponseWriter, r *http.Request, h *writeHandler, key entityPkg.RelationKey, meta map[string]any,
) bool {
	prop := orderPropertyOf(h.schema().Meta, key.Type, true)
	value, set := meta[prop]
	if prop == "" || !set {
		return true
	}
	siblings, err := visibleSiblings(r.Context(), h, key, true)
	if err != nil {
		writeGateError(w, r, err)
		return false
	}
	if !entitymanager.RenumberFollows(siblings, key, prop, value) {
		return true
	}
	return orderKeyAllowed(w, r, h, key.Type, nil, siblings, true, prop)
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
