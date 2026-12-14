package proposer

import (
	"context"
	"errors"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// hiddenTarget stands for an entity that the caller cannot read, or that does
// not exist any more. The two look the same.
const hiddenTarget = "(not available)"

// RowReader answers which entities the caller may read, from headers only.
// The read handle of the caller's transport implements it.
type RowReader interface {
	ResolveHeadersErr(ctx context.Context, refs []entity.Ref) (map[entity.Ref]visibility.ResolvedHeader, error)
}

// Change is one op of a changeset as its proposer may see it later. It holds
// no values, because those can be stored ones or a reviewer's edit.
type Change struct {
	Op   int
	Kind string
	Type string
	// Target names the entity, or both ends of the relation. An entity that
	// the caller cannot read now is replaced by a fixed text, and State is then
	// empty: a rename or a delete would show in them.
	Target     string
	Properties []string
	Body       bool
	State      proposals.OpState
}

// Describe returns one changeset of the caller and its changes. rows decides
// which entities it names.
//
// Nil: rejected for rows.
func (w *Writer) Describe(ctx context.Context, rows RowReader, source, id string) (Summary, []Change, error) {
	if rows == nil {
		return Summary{}, nil, errors.New("proposer: Describe: the reader is required")
	}
	p, err := proposerOn(ctx, source)
	if err != nil {
		return Summary{}, nil, err
	}
	cs, err := w.own(ctx, p, source, id)
	if err != nil {
		return Summary{}, nil, asRefusal(ctx, err)
	}
	named, err := namedRows(ctx, rows, cs)
	if err != nil {
		return Summary{}, nil, failed(ctx, "the proposal could not be read; try again later", err)
	}
	out := make([]Change, len(cs.Ops))
	for i, op := range cs.Ops {
		out[i] = changeOf(op, named)
	}
	sum := summarize(cs)
	for _, seen := range named {
		if !seen {
			return veiled(sum, hasStale(cs)), out, nil
		}
	}
	return sum, out, nil
}

// hasStale reports whether an op of cs went stale.
func hasStale(cs proposals.Changeset) bool {
	for _, op := range cs.Ops {
		if op.State == proposals.OpStale {
			return true
		}
	}
	return false
}

// veiled is sum for a caller that may not read every entity the changeset
// names. An entity that is gone makes its ops stale, and that can finish the
// review, which changes the status and the expiry. So a changeset with a stale
// op looks submitted, as it does while the entity is still there undecided, and
// one that was submitted shows no expiry at all.
func veiled(sum Summary, stale bool) Summary {
	if sum.Status == proposals.StatusOpen || sum.Status == proposals.StatusWithdrawn {
		return sum
	}
	if stale {
		sum.Status = proposals.StatusSubmitted
	}
	sum.Expires = time.Time{}
	return sum
}

// refsOf returns the rows that op names: its target, or both ends.
func refsOf(op proposals.Op) []entity.Ref {
	if r := op.Relation; r != nil {
		return []entity.Ref{r.From, {ID: r.To, Face: entity.ImplicitFace}}
	}
	return []entity.Ref{op.Target}
}

// namedRows returns the rows of cs that its proposer may see: those that rows
// reads, and those that cs itself still has to create. A create whose id was
// changed by a rename of a stored entity is not the latter.
func namedRows(ctx context.Context, rows RowReader, cs proposals.Changeset) (map[entity.Ref]bool, error) {
	refs := make([]entity.Ref, 0, 2*len(cs.Ops))
	own := map[entity.Ref]bool{}
	for _, op := range cs.Ops {
		refs = append(refs, refsOf(op)...)
		if op.Kind == proposals.OpCreate && op.State != proposals.OpAccepted && !op.Renamed {
			own[op.Target], own[entity.Ref{ID: op.Target.ID, Face: entity.ImplicitFace}] = true, true
		}
	}
	found, err := rows.ResolveHeadersErr(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := make(map[entity.Ref]bool, len(refs))
	for _, ref := range refs {
		h := found[ref]
		out[ref] = own[ref] || h.Served() || ref.Face.IsImplicit() && h.Family
	}
	return out, nil
}

func changeOf(op proposals.Op, named map[entity.Ref]bool) Change {
	out := Change{Op: op.Seq, Kind: string(op.Kind), Type: op.Type, Body: op.Body != nil, State: op.State}
	refs := refsOf(op)
	texts := make([]string, len(refs))
	for i, ref := range refs {
		texts[i] = ref.String()
		if !named[ref] {
			texts[i], out.State = hiddenTarget, ""
		}
	}
	out.Target = texts[0]
	values := op.Values
	if r := op.Relation; r != nil {
		out.Type, out.Target, values = r.Type, texts[0]+" "+r.Type+" "+texts[1], r.Values
	}
	for _, v := range values {
		out.Properties = append(out.Properties, v.Property)
	}
	return out
}
