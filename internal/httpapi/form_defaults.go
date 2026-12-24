package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// resolveFormDefaults answers `/_assign?form=`. It has the signature of
// [resolveAssign], so the handler treats both alike.
func resolveFormDefaults(
	ctx context.Context, a *App, s *Schema, req assignRequest, _ time.Time,
) (vals assignValues, status int, code string, err error) {
	if req.List != "" || req.Page != "" {
		return assignValues{}, http.StatusBadRequest, "bad_request",
			errors.New("name exactly one of list, page and form")
	}
	form, ok := s.Cfg.Forms[req.Form]
	if !ok {
		return assignValues{}, http.StatusNotFound, "form_not_found", fmt.Errorf("form %q does not exist", req.Form)
	}
	vals, err = formDefaults(ctx, a, s, form)
	if err != nil {
		return assignValues{}, http.StatusInternalServerError, "read_failed", err
	}
	return vals, 0, "", nil
}

// formDefaults resolves the relation defaults of form for the caller.
//
// A default is a suggestion: one that cannot be used is left out, so the form
// opens without it. A missing entity, one the caller cannot read and one of a
// type the field does not take are left out alike. A failed read of a fixed id
// is an error; for the row of the signed-in user the resolver logs it and finds
// nothing.
func formDefaults(ctx context.Context, a *App, s *Schema, form Form) (assignValues, error) {
	vals := assignValues{EntityType: form.EntityType, Relations: map[string]assignRelationOps{}}
	rels := form.DefaultRelations()
	peers, err := defaultPeers(ctx, a, rels)
	if err != nil {
		return assignValues{}, err
	}
	for _, rel := range rels {
		def, ok := s.Meta.GetRelationDef(rel.Relation)
		peer := peers[rel.Default]
		if !ok || peer.ID == "" || !fieldTakes(rel, def, peer.Type) {
			continue
		}
		vals.Relations[rel.Relation] = assignOps(def, peer)
	}
	return vals, nil
}

func fieldTakes(rel dataentryconfig.FormRelation, def *metamodel.RelationDef, typ string) bool {
	if rel.TargetType != "" && rel.TargetType != typ {
		return false
	}
	return metamodel.RelationEndCode(def, typ, false) == ""
}

// defaultPeers looks up the entity of each default the caller can read, in one
// batch for the fixed ids.
func defaultPeers(
	ctx context.Context, a *App, rels []dataentryconfig.FormRelation,
) (map[dataentryconfig.RelationDefault]assignPeer, error) {
	peers := map[dataentryconfig.RelationDefault]assignPeer{}
	var ids []string
	for _, rel := range rels {
		if rel.Default != dataentryconfig.AssignUser {
			ids = append(ids, string(rel.Default))
			continue
		}
		peer, fail := assignUserPeer(ctx, a)
		if fail != nil {
			return nil, fail.err
		}
		peers[rel.Default] = peer
	}
	if len(ids) == 0 {
		return peers, nil
	}
	types, err := a.visibleReader.readableTypes(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, typ := range types {
		peers[dataentryconfig.RelationDefault(id)] = assignPeer{ID: id, Type: typ}
	}
	return peers, nil
}
