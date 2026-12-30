package proposer

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// hiddenTarget stands for an entity that the caller cannot read, or that does
// not exist any more. The two look the same, see [proposals.End].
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
	Target        string
	PropertyNames []string
	ChangesBody   bool
	State         proposals.OpState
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
	ends := proposals.Ends(cs.Ops)
	seen, err := readableRows(ctx, rows, lookups(ends))
	if err != nil {
		return Summary{}, nil, failed(ctx, "the proposal could not be read; try again later", err)
	}
	out := make([]Change, len(cs.Ops))
	for i, op := range cs.Ops {
		out[i] = proposerChange(op, ends[i], seen)
	}
	return summarize(cs), out, nil
}

// readableRows returns those of refs that rows reads. A ref without a face is
// the entity.
func readableRows(ctx context.Context, rows RowReader, refs []entity.Ref) (map[entity.Ref]bool, error) {
	found, err := rows.ResolveHeadersErr(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := make(map[entity.Ref]bool, len(refs))
	for _, ref := range refs {
		h := found[ref]
		out[ref] = h.Served() || ref.Face.IsImplicit() && h.Family
	}
	return out, nil
}

func proposerChange(op proposals.Op, ends []proposals.End, seen map[entity.Ref]bool) Change {
	out := operationSummary(op, ends, seen)
	values := op.Values
	if op.Relation != nil {
		values = op.Relation.Values
	}
	for _, v := range values {
		out.PropertyNames = append(out.PropertyNames, v.Property)
	}
	return out
}

func operationSummary(op proposals.Op, ends []proposals.End, seen map[entity.Ref]bool) Change {
	out := Change{Op: op.Seq, Kind: string(op.Kind), Type: op.Type, ChangesBody: op.Body != nil, State: op.State}
	texts := make([]string, len(ends))
	for i, end := range ends {
		texts[i] = end.Ref.String()
		if !available(end, seen) {
			texts[i], out.State = hiddenTarget, ""
		}
	}
	out.Target = texts[0]
	if r := op.Relation; r != nil {
		out.Type, out.Target = r.Type, texts[0]+" "+r.Type+" "+texts[1]
	}
	return out
}
