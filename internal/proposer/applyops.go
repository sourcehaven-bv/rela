package proposer

import (
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// ApplyOpsOf returns the ops of cs as [entitymanager.Changesets.Apply] and
// Check take them, with the pending ops in selected marked selected. It
// carries the stored base, the reviewer who edited each op and the reviewers'
// resolutions. A TakeAlong digest is the reviewer's, so the caller sets it.
// It refuses a selected seq whose op is not pending; a seq the changeset does
// not have selects nothing.
func ApplyOpsOf(cs proposals.Changeset, selected []int) ([]entitymanager.ApplyOp, error) {
	out := make([]entitymanager.ApplyOp, 0, len(cs.Ops))
	for _, op := range cs.Ops {
		change, err := decodeOp(op)
		if err != nil {
			return nil, err
		}
		a := entitymanager.ApplyOp{
			ChangeOp: change, State: applyState(op), BaseVersion: op.BaseVersion, EditedBy: op.EditedBy,
			Resolved: resolutionsOf(op.Resolved),
		}
		if slices.Contains(selected, op.Seq) {
			if op.State != proposals.OpPending || op.Erased {
				return nil, fmt.Errorf("proposer: change %d is not pending", op.Seq)
			}
			a.State = entitymanager.ChangeSelected
		}
		if a.Base, err = basesOf(op); err != nil {
			return nil, err
		}
		if op.Body != nil && op.Kind == proposals.OpPatch {
			a.BaseContent = &op.Body.Base
		}
		out = append(out, a)
	}
	return out, nil
}

func applyState(op proposals.Op) entitymanager.ChangeState {
	if op.State == proposals.OpAccepted {
		return entitymanager.ChangeAccepted
	}
	return entitymanager.ChangeOther
}

// basesOf returns the stored bases of a patch. Nil: returned for another
// kind, and for a patch without bases.
func basesOf(op proposals.Op) (map[string]any, error) {
	var out map[string]any
	if op.Kind != proposals.OpPatch {
		return out, nil
	}
	for _, v := range op.Values {
		if len(v.Base) == 0 {
			continue
		}
		decoded, err := decodeJSON(v.Base)
		if err != nil {
			return nil, fmt.Errorf("proposer: change %d holds invalid JSON", op.Seq)
		}
		if out == nil {
			out = map[string]any{}
		}
		out[v.Property] = decoded
	}
	return out, nil
}

func resolutionsOf(rs []proposals.Resolution) []entitymanager.Resolution {
	if len(rs) == 0 {
		return nil
	}
	out := make([]entitymanager.Resolution, 0, len(rs))
	for _, r := range rs {
		out = append(out, entitymanager.Resolution{
			Conflict: entitymanager.Conflict{Property: r.Property, Hunk: r.Hunk},
			Choice:   entitymanager.ResolveChoice(r.Choice),
			Version:  r.Version, By: r.By,
		})
	}
	return out
}
