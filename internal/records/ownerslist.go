package records

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// The caps of [Service.ListOwners].
const (
	MaxBatchOwners = 100
	MaxBatchRows   = 5000
)

// BatchResult is the rows of several owners in one read. Truncated is true
// when [MaxBatchRows] cut the result.
type BatchResult struct {
	Records   []Record `json:"records"`
	Truncated bool     `json:"truncated,omitempty"`
}

// ListOwners returns the rows of type typ of the readable owners among
// owners, in [from, to), ordered by (TS, ID). Repeated ids count once.
// Hidden owners are left out before the store is asked, so a hidden owner
// reads as one without rows, as in [Service.Aggregate].
// Each page of [MaxPage] rows is one store read.
// The pages are not one snapshot: a row whose TS changes between two reads
// may show twice or not at all.
func (s *Service) ListOwners(
	ctx context.Context, typ string, owners []string, from, to time.Time,
) (BatchResult, error) {
	if _, err := s.def(typ); err != nil {
		return BatchResult{}, err
	}
	if perr := s.canRead(ctx, typ); perr != nil {
		return BatchResult{}, perr
	}
	owners = slices.Compact(slices.Sorted(slices.Values(owners)))
	if len(owners) == 0 || len(owners) > MaxBatchOwners {
		return BatchResult{}, fmt.Errorf("%w: name between 1 and %d owners", ErrInvalid, MaxBatchOwners)
	}
	readable, err := s.owners.Readable(ctx, owners)
	if err != nil {
		return BatchResult{}, err
	}
	var set []string
	for _, o := range owners {
		if readable[o] {
			set = append(set, o)
		}
	}
	out := BatchResult{Records: []Record{}}
	if len(set) == 0 {
		return out, nil
	}
	q := ListQuery{Type: typ, Owners: set, From: from, To: to, Limit: MaxPage}
	for {
		page, err := s.store.List(ctx, q)
		if err != nil {
			return BatchResult{}, err
		}
		for _, r := range page.Records {
			if len(out.Records) == MaxBatchRows {
				out.Truncated = true
				return out, nil
			}
			out.Records = append(out.Records, r)
		}
		if page.Next == "" {
			return out, nil
		}
		q.After = page.Next
	}
}
