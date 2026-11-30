package records

import (
	"context"
	"fmt"
	"time"
)

// The caps of [Service.Rows].
const (
	MaxRowsOwners = 100
	MaxRowsRows   = 5000
)

// RowsResult is the rows of several owners in one read. Truncated is true
// when [MaxRowsRows] cut the result.
type RowsResult struct {
	Records   []Record `json:"records"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Rows returns the rows of type typ of the readable owners among owners, in
// [from, to). Hidden owners are left out, as [Service.Aggregate] does.
//
// SPIKE: the store lists one owner at a time. The feature adds an owner set
// to [ListQuery] in every backend.
func (s *Service) Rows(ctx context.Context, typ string, owners []string, from, to time.Time) (RowsResult, error) {
	if _, err := s.def(typ); err != nil {
		return RowsResult{}, err
	}
	if perr := s.canRead(ctx, typ); perr != nil {
		return RowsResult{}, perr
	}
	if len(owners) == 0 || len(owners) > MaxRowsOwners {
		return RowsResult{}, fmt.Errorf("%w: name between 1 and %d owners", ErrInvalid, MaxRowsOwners)
	}
	readable, err := s.owners.Readable(ctx, owners)
	if err != nil {
		return RowsResult{}, err
	}
	out := RowsResult{Records: []Record{}}
	seen := map[string]bool{}
	for _, o := range owners {
		if !readable[o] || seen[o] {
			continue
		}
		seen[o] = true
		if out.Truncated, err = s.appendOwnerRows(ctx, &out.Records, typ, o, from, to); err != nil || out.Truncated {
			return out, err
		}
	}
	return out, nil
}

func (s *Service) appendOwnerRows(
	ctx context.Context, dst *[]Record, typ, owner string, from, to time.Time,
) (bool, error) {
	q := ListQuery{Type: typ, Owner: owner, From: from, To: to, Limit: MaxPage}
	for {
		page, err := s.store.List(ctx, q)
		if err != nil {
			return false, err
		}
		for _, r := range page.Records {
			if len(*dst) >= MaxRowsRows {
				return true, nil
			}
			*dst = append(*dst, r)
		}
		if page.Next == "" {
			return false, nil
		}
		q.After = page.Next
	}
}
