// Package mcpwire wires MCP tool groups to services from appbuild. It sits
// outside both: appbuild cannot import mcp (mcp's tests import appbuild), and
// mcp declares consumer-side seams rather than importing services.
package mcpwire

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/mcp"
	"github.com/Sourcehaven-BV/rela/internal/piles"
)

// Piles registers the pile tools over the piles service of svc. Every owner,
// privacy and push rule stays in [piles.Service]; this only maps types.
func Piles(svc *appbuild.Services) mcp.Option {
	f := pileFuncs(svc.Piles())
	return mcp.WithPiles(f, f)
}

func pileFuncs(svc *piles.Service) *mcp.PileFuncs {
	info := func(p piles.Pile) mcp.PileInfo {
		return mcp.PileInfo{ID: p.ID, Name: p.Name, Icon: p.Icon, Items: p.Refs()}
	}
	return &mcp.PileFuncs{
		List: func(ctx context.Context) ([]mcp.PileInfo, error) {
			ps, err := svc.List(ctx)
			if err != nil {
				return nil, pileError(err)
			}
			out := make([]mcp.PileInfo, len(ps))
			for i, p := range ps {
				out[i] = info(p)
			}
			return out, nil
		},
		Find: func(ctx context.Context, nameOrID string) (mcp.PileInfo, error) {
			get := svc.ByName
			if piles.ValidID(nameOrID) {
				get = svc.Get
			}
			p, err := get(ctx, nameOrID)
			if err != nil {
				return mcp.PileInfo{}, pileError(err)
			}
			return info(p), nil
		},
		Push: func(ctx context.Context, p mcp.PilePush) (int, error) {
			n, err := svc.Push(ctx, piles.PushRequest{Owner: p.Owner, Pile: p.Pile, Refs: p.Refs, Create: p.Create})
			return n, pileError(err)
		},
		Remove: func(ctx context.Context, id string, refs []entity.Ref) error {
			return pileError(svc.Remove(ctx, id, refs))
		},
	}
}

// pileRefusals are the errors of [piles.Service] that refuse the request
// itself. Their text names no stored value.
var pileRefusals = []error{
	piles.ErrNotFound, piles.ErrNoOwner, piles.ErrUnknownOwner, piles.ErrLimit, piles.ErrNameTaken,
	piles.ErrInvalid, piles.ErrIDTaken, piles.ErrKeyTaken, piles.ErrLocked,
}

// pileError marks a pile refusal with [mcp.Refusal], so the tool result
// keeps its text. Any other error is a fault the tool hides.
func pileError(err error) error {
	for _, refusal := range pileRefusals {
		if errors.Is(err, refusal) {
			return mcp.Refusal(err)
		}
	}
	return err
}
