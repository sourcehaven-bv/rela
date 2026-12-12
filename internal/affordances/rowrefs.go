package affordances

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// ruleKindRowRefs attributes a rows property hidden because it holds a
// reference to an entity the reader cannot read (TKT-9KSM2MR).
const ruleKindRowRefs = "row-refs"

type rowRefMemoKey struct{}

// rowRefMemo holds, per target type and id, whether the request may read
// the entity. It lives on ctx for one operation, primed per page.
type rowRefMemo struct {
	req      *acl.Request
	mu       sync.Mutex
	readable map[string]map[string]bool
}

// hideUnreadableRowRefs marks a rows property with refs not visible when any
// id it holds names an entity req may not read. The whole value is hidden,
// not the cell: a blanked cell would read as never set, and a form save of
// it would erase the reference. A missing id counts as unreadable for a
// row-gated target type, so a dangling reference hides the value from such
// readers until it is edited. History subjects are judged against the live
// graph, the only one the gate can answer.
func hideUnreadableRowRefs(
	ctx context.Context, meta *metamodel.Metamodel, req *acl.Request, e *entity.Entity, out *FieldVerdicts,
) {
	if meta == nil {
		return
	}
	for _, ref := range meta.RowRefsOf(e.Type) {
		if visible, set := out.Visible[ref.Property]; set && !visible {
			continue
		}
		ids := metamodel.RowRefTargets(e.Properties[ref.Property], ref.Fields)
		if len(ids) == 0 || rowRefsReadable(ctx, req, ref.Target, ids) {
			continue
		}
		if out.Visible == nil {
			out.Visible = map[string]bool{}
		}
		out.Visible[ref.Property] = false
		out.Attribution = recordAttribution(out.Attribution, ref.Property, ruleKindRowRefs, "")
	}
}

// rowRefsReadable reports whether req may read every id, from the primed
// memo where it can and one gate call for the rest. A gate error is
// unreadable: a read-ACL failure never widens what is shown.
func rowRefsReadable(ctx context.Context, req *acl.Request, typ string, ids []string) bool {
	memo, _ := ctx.Value(rowRefMemoKey{}).(*rowRefMemo)
	var missing []string
	if memo != nil && memo.req == req {
		memo.mu.Lock()
		for _, id := range ids {
			readable, known := memo.readable[typ][id]
			if known && !readable {
				memo.mu.Unlock()
				return false
			}
			if !known {
				missing = append(missing, id)
			}
		}
		memo.mu.Unlock()
	} else {
		missing = ids
	}
	if len(missing) == 0 {
		return true
	}
	verdicts := readableRefs(ctx, req, typ, missing)
	for _, id := range missing {
		if !verdicts[id] {
			return false
		}
	}
	return true
}

func readableRefs(ctx context.Context, req *acl.Request, typ string, ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	v, err := req.ReadableFacesMany(ctx, typ, ids)
	if err != nil {
		slog.WarnContext(ctx, "affordances: row ref read check failed; hiding", "type", typ, "err", err)
		return out
	}
	for _, id := range ids {
		out[id] = !v.For(id).None()
	}
	return out
}

// primeRowRefs answers the row ref reads of rows with one gate call for
// every target type and returns ctx carrying the answers. A type the call
// left unanswered is not primed, so a later read asks again and fails closed
// on its own error.
func primeRowRefs(
	ctx context.Context, meta *metamodel.Metamodel, decl *acl.Declarative, rows []*entity.Entity,
) context.Context {
	if meta == nil || decl == nil {
		return ctx
	}
	byType := map[string][]string{}
	for _, e := range rows {
		if e == nil {
			continue
		}
		for _, ref := range meta.RowRefsOf(e.Type) {
			for _, id := range metamodel.RowRefTargets(e.Properties[ref.Property], ref.Fields) {
				if !slices.Contains(byType[ref.Target], id) {
					byType[ref.Target] = append(byType[ref.Target], id)
				}
			}
		}
	}
	if len(byType) == 0 {
		return ctx
	}
	req, err := decl.RequestFrom(ctx)
	if err != nil {
		return ctx
	}
	memo, ok := ctx.Value(rowRefMemoKey{}).(*rowRefMemo)
	if !ok || memo.req != req {
		memo = &rowRefMemo{req: req, readable: map[string]map[string]bool{}}
		ctx = context.WithValue(ctx, rowRefMemoKey{}, memo)
	}
	verdicts, err := acl.ReadableFacesByType(ctx, req, byType)
	if err != nil {
		slog.WarnContext(ctx, "affordances: row ref read check failed; unanswered types stay unprimed",
			"types", len(byType), "answered", len(verdicts), "err", err)
	}
	memo.mu.Lock()
	for typ, v := range verdicts {
		if memo.readable[typ] == nil {
			memo.readable[typ] = map[string]bool{}
		}
		for _, id := range byType[typ] {
			memo.readable[typ][id] = !v.For(id).None()
		}
	}
	memo.mu.Unlock()
	return ctx
}
