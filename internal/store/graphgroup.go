package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

// MaxGroupBy is the largest number of [GroupSpec.By] keys.
const MaxGroupBy = 3

// MaxPerGroup is the largest [GroupSpec.PerGroup].
const MaxPerGroup = 100

// MaxGroupCount is the largest [GroupSpec.MaxGroups].
const MaxGroupCount = 200

// GroupSpec asks a grouped read (TKT-DHT6IZS) for the rows of a GraphQuery
// split by the values of one to [MaxGroupBy] properties.
//
// By names the group keys and their order with [OrderSpec] semantics, so a
// workflow enum groups in its declared order and a row without the property
// forms the absent group, last ascending. Like [GraphQuery.OrderBy], keys are
// meant for scalar string-shaped properties.
//
// PerGroup is how many rows of each group to return, 0 to [MaxPerGroup]; 0
// returns the counts only. MaxGroups is how many groups to return, 1 to
// [MaxGroupCount], in group order.
type GroupSpec struct {
	By        []OrderSpec
	PerGroup  int
	MaxGroups int
}

// GroupValue is one key of a group: the text form of the property, or
// Present false for a row without it (absent or JSON null).
type GroupValue struct {
	Value   string
	Present bool
}

// HeaderGroup is one group of a grouped read. Key is parallel to
// [GroupSpec.By]. Total counts every matched row of the group; Rows holds the
// first [GroupSpec.PerGroup] of them in the query's order.
type HeaderGroup struct {
	Key   []GroupValue
	Total int
	Rows  []EntityHeader
}

// GroupPage is a grouped read's answer. Truncated reports that more groups
// matched than [GroupSpec.MaxGroups].
type GroupPage struct {
	Groups    []HeaderGroup
	Truncated bool
}

// GroupPager answers a grouped read in the backend: every group's count and
// first rows from one statement, so a kanban board costs one read whatever
// its number of columns and lanes. OPTIONAL, type-asserted like
// [PositionQueryer], with [GraphGroupHeaders] as the generic fallback.
//
// q is gated like any list query; a group therefore counts only rows the
// query matches. q.Faces must be [InWorld]; q.Limit and q.Offset must be 0.
type GroupPager interface {
	GraphGroupHeaders(ctx context.Context, q GraphQuery, spec GroupSpec) (GroupPage, error)
}

// GraphGroupHeaders answers a grouped read on any GraphQueryer, using the
// backend's [GroupPager] when it has one. The fallback reads the matched rows
// once, ordered by the group keys and then q.OrderBy, and splits them in Go.
func GraphGroupHeaders(ctx context.Context, gq GraphQueryer, q GraphQuery, spec GroupSpec) (GroupPage, error) {
	if err := ValidateGroupQuery(q, spec); err != nil {
		return GroupPage{}, err
	}
	if gp, ok := gq.(GroupPager); ok {
		return gp.GraphGroupHeaders(ctx, q, spec)
	}
	q.OrderBy = GroupOrder(q, spec)
	var rows []EntityHeader
	for h, err := range GraphQueryHeaders(ctx, gq, q) {
		if err != nil {
			return GroupPage{}, err
		}
		rows = append(rows, h)
	}
	return GroupRows(rows, spec), nil
}

// ValidateGroupQuery reports [ErrInvalidQuery] for a grouped read the
// contract of [GroupPager] does not admit.
func ValidateGroupQuery(q GraphQuery, spec GroupSpec) error {
	if _, inWorld := q.Faces.World(); !inWorld {
		return fmt.Errorf("%w: a grouped read needs a world face selection", ErrInvalidQuery)
	}
	if q.Limit != 0 || q.Offset != 0 {
		return fmt.Errorf("%w: a grouped read takes no limit or offset", ErrInvalidQuery)
	}
	if len(spec.By) == 0 || len(spec.By) > MaxGroupBy {
		return fmt.Errorf("%w: group by %d keys, want 1..%d", ErrInvalidQuery, len(spec.By), MaxGroupBy)
	}
	for _, k := range spec.By {
		if k.Property == "" {
			return fmt.Errorf("%w: group key without a property", ErrInvalidQuery)
		}
	}
	if spec.PerGroup < 0 || spec.PerGroup > MaxPerGroup {
		return fmt.Errorf("%w: per group %d is outside 0..%d", ErrInvalidQuery, spec.PerGroup, MaxPerGroup)
	}
	if spec.MaxGroups < 1 || spec.MaxGroups > MaxGroupCount {
		return fmt.Errorf("%w: max groups %d is outside 1..%d", ErrInvalidQuery, spec.MaxGroups, MaxGroupCount)
	}
	return nil
}

// GroupOrder is the row order a grouped read is split from: the group keys,
// then q's own order. A fresh slice; q is not changed.
func GroupOrder(q GraphQuery, spec GroupSpec) []OrderSpec {
	return append(slices.Clone(spec.By), q.OrderBy...)
}

// GroupKey returns the group key of a row's properties under by.
func GroupKey(props map[string]any, by []OrderSpec) []GroupValue {
	key := make([]GroupValue, len(by))
	for i, spec := range by {
		if v, ok := props[spec.Property]; ok && v != nil {
			key[i] = GroupValue{Value: fmt.Sprint(v), Present: true}
		}
	}
	return key
}

// CompareGroupKeys orders two group keys with [OrderSpec] semantics, so it
// agrees with a backend that sorts by the same keys.
func CompareGroupKeys(a, b []GroupValue, by []OrderSpec) int {
	for i, spec := range by {
		c := compareGroupValue(a[i], b[i], spec)
		if c != 0 {
			return c
		}
	}
	return 0
}

func compareGroupValue(a, b GroupValue, spec OrderSpec) int {
	var c int
	switch {
	case a.Present != b.Present && a.Present:
		c = -1
	case a.Present != b.Present:
		c = 1
	case !a.Present:
		return 0
	default:
		c = CompareOrderValues(a.Value, b.Value, spec.Values)
	}
	if spec.Descending {
		return -c
	}
	return c
}

// CompareOrderValues ranks two text values by their position in the declared
// order values when it is set, and byte-wise otherwise. A value values does
// not list sorts after every listed one, matching the ELSE arm a SQL backend
// emits for the same [OrderSpec].
func CompareOrderValues(a, b string, values []string) int {
	if len(values) == 0 {
		return strings.Compare(a, b)
	}
	ia, ib := slices.Index(values, a), slices.Index(values, b)
	switch {
	case ia >= 0 && ib >= 0:
		return cmp.Compare(ia, ib)
	case ia >= 0:
		return -1
	case ib >= 0:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// GroupRows splits rows into groups. A stable sort by the group keys runs
// first, so rows keep their order inside a group; rows already in
// [GroupOrder] are not moved.
func GroupRows(rows []EntityHeader, spec GroupSpec) GroupPage {
	keys := make(map[string][]GroupValue, len(rows))
	keyOf := func(h EntityHeader) []GroupValue {
		k, ok := keys[h.ID+"\x00"+h.Face.String()]
		if !ok {
			k = GroupKey(h.Properties, spec.By)
			keys[h.ID+"\x00"+h.Face.String()] = k
		}
		return k
	}
	sorted := slices.Clone(rows)
	slices.SortStableFunc(sorted, func(a, b EntityHeader) int {
		return CompareGroupKeys(keyOf(a), keyOf(b), spec.By)
	})
	var page GroupPage
	for _, h := range sorted {
		k := keyOf(h)
		n := len(page.Groups)
		if n == 0 || CompareGroupKeys(page.Groups[n-1].Key, k, spec.By) != 0 {
			if n == spec.MaxGroups {
				page.Truncated = true
				break
			}
			page.Groups = append(page.Groups, HeaderGroup{Key: k})
			n++
		}
		g := &page.Groups[n-1]
		g.Total++
		if len(g.Rows) < spec.PerGroup {
			g.Rows = append(g.Rows, h)
		}
	}
	return page
}

// GroupedRow is one row of a backend's grouped statement: the header, its
// group's total and the group's 1-based rank in group order.
type GroupedRow struct {
	Header EntityHeader
	Total  int
	Rank   int
}

// FoldGroupedRows folds grouped rows, ordered by rank and then by their
// order inside the group, into a [GroupPage]. A row of rank MaxGroups+1
// marks the page truncated.
func FoldGroupedRows(rows []GroupedRow, spec GroupSpec) GroupPage {
	var page GroupPage
	last := 0
	for _, r := range rows {
		if r.Rank > spec.MaxGroups {
			page.Truncated = true
			break
		}
		if r.Rank != last {
			last = r.Rank
			page.Groups = append(page.Groups, HeaderGroup{Key: GroupKey(r.Header.Properties, spec.By), Total: r.Total})
		}
		g := &page.Groups[len(page.Groups)-1]
		if len(g.Rows) < spec.PerGroup {
			g.Rows = append(g.Rows, r.Header)
		}
	}
	return page
}
