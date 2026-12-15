package entitymanager

import (
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/bodyhunk"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// rowStates is the judgement of the selected values of one stored row: a
// [CheckState] per property, and the body. Check reports it; Apply refuses
// what it calls a conflict.
type rowStates struct {
	props map[string]CheckState
	body  *BodyCheck
	// text is the body to write when the body applies.
	text string
	// masked holds the keys of [foldedRow.by] that are conflicts because the
	// reviewer may not read or write them.
	masked map[string]bool
	// keptLive holds the keys that a keep-live resolution left out.
	keptLive   []string
	resolvedBy []string
}

func (st *rowStates) reason(key string) string {
	if st.masked[key] {
		return reasonUnreadable
	}
	return reasonChanged
}

// judgeValues compares the selected values of row with stored. A key in
// masked is a conflict before any comparison, so its stored value cannot
// change the outcome. A resolution counts while stored is at its version.
func judgeValues(row *foldedRow, stored *entity.Entity, masked map[string]bool) *rowStates {
	st := &rowStates{props: map[string]CheckState{}, masked: masked}
	version := string(store.VersionOf(stored))
	for name := range row.chain {
		st.props[name] = st.judgeProperty(row, name, stored, version)
	}
	if row.patch.Content != nil {
		st.judgeBody(row, stored.Content, version)
	}
	slices.Sort(st.resolvedBy)
	st.resolvedBy = slices.Compact(st.resolvedBy)
	return st
}

func (st *rowStates) judgeProperty(row *foldedRow, name string, stored *entity.Entity, version string) CheckState {
	live := stored.Properties[name]
	r, resolved := resolutionOf(row, name, 0, version)
	switch {
	case st.masked[name]:
		return CheckConflict
	case resolved && r.Choice == KeepLive:
		st.use(r)
		st.keptLive = append(st.keptLive, name)
		return CheckAlready
	case entity.SameValue(live, row.patch.Properties[name]):
		return CheckAlready
	case slices.ContainsFunc(row.chain[name], func(base any) bool { return entity.SameValue(live, base) }):
		return CheckApplies
	case resolved && r.Choice == TakeProposed:
		st.use(r)
		return CheckApplies
	}
	return CheckConflict
}

// judgeBody judges the body as a whole first: live equal to the proposed text
// is already there, live equal to a base applies whole. Else it judges hunks.
func (st *rowStates) judgeBody(row *foldedRow, live, version string) {
	final := *row.patch.Content
	r, resolved := resolutionOf(row, bodyKey, 0, version)
	switch {
	case st.masked[bodyKey]:
		st.body = &BodyCheck{State: CheckConflict}
	case resolved && r.Choice == KeepLive:
		st.use(r)
		st.keptLive = append(st.keptLive, bodyKey)
		st.body = &BodyCheck{State: CheckAlready}
	case live == final:
		st.body = &BodyCheck{State: CheckAlready}
	case slices.Contains(row.bodies, live):
		st.body, st.text = &BodyCheck{State: CheckApplies}, final
	case resolved && r.Choice == TakeProposed:
		st.use(r)
		st.body, st.text = &BodyCheck{State: CheckApplies}, final
	default:
		st.judgeHunks(row, live, version)
	}
}

// judgeHunks relocates the hunks from the first selected base to the final
// text onto live. A body that bodyhunk cannot split, or whose line endings
// differ, is one conflict. A hunk resolution counts only when one selected op
// changes the body, because the hunks of a chain depend on the selection.
func (st *rowStates) judgeHunks(row *foldedRow, live, version string) {
	base, final := row.bodies[0], *row.patch.Content
	hunks, err := bodyhunk.Diff(base, final)
	if err != nil || !bodyhunk.SameLineEndings(live, base) || !bodyhunk.SameLineEndings(live, final) {
		st.body = &BodyCheck{State: CheckConflict}
		return
	}
	kept := map[int]Resolution{}
	for i := range hunks {
		if r, ok := resolutionOf(row, bodyKey, i+1, version); ok && r.Choice == KeepLive && len(row.by[bodyKey]) == 1 {
			kept[i] = r
		}
	}
	text, states := bodyhunk.Apply(live, hunks, func(i int) bool { _, skip := kept[i]; return !skip })
	body := &BodyCheck{State: CheckAlready, Hunks: make([]CheckState, len(states))}
	for i, s := range states {
		switch s {
		case bodyhunk.Applied:
			body.Hunks[i] = CheckApplies
		case bodyhunk.Skipped:
			st.use(kept[i])
			body.Hunks[i] = CheckAlready
		default:
			body.Hunks[i] = CheckConflict
		}
	}
	switch {
	case slices.Contains(body.Hunks, CheckConflict):
		body.State = CheckConflict
	case slices.Contains(body.Hunks, CheckApplies):
		body.State, st.text = CheckApplies, text
	}
	st.body = body
}

func (st *rowStates) use(r Resolution) { st.resolvedBy = append(st.resolvedBy, r.By) }

// resolutionOf returns the resolution of key and hunk that row holds for the
// row at version.
func resolutionOf(row *foldedRow, key string, hunk int, version string) (Resolution, bool) {
	for _, r := range row.resolved[key] {
		if r.Hunk == hunk && r.Version != "" && r.Version == version {
			return r, true
		}
	}
	return Resolution{}, false
}
