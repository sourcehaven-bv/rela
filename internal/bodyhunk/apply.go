package bodyhunk

import (
	"cmp"
	"slices"
	"strings"
)

type span struct {
	hunk, start, end int
}

// Apply splices the hunks that chosen keeps into live and reports a [State] per hunk.
// Every kept hunk is located on the original live text: Prefix+Old+Suffix
// must occur byte for byte exactly once, and the replaced span is the Old
// part. Kept hunks whose replaced spans overlap or touch are all conflicts.
// The applied hunks are then spliced in at their located spans, so no hunk
// can match text that another one inserted. Text outside the applied spans
// is never changed.
//
// Nil chosen: accepted, and keeps every hunk.
func Apply(live string, hunks []Hunk, chosen func(i int) bool) (string, []State) {
	states := make([]State, len(hunks))
	spans := locateKept(live, hunks, chosen, states)
	markTouching(spans, states)
	return splice(live, hunks, spans, states), states
}

func locateKept(live string, hunks []Hunk, chosen func(i int) bool, states []State) []span {
	var spans []span
	for i, h := range hunks {
		if chosen != nil && !chosen(i) {
			states[i] = Skipped
			continue
		}
		start, ok := locate(live, h)
		if !ok {
			states[i] = Conflict
			continue
		}
		states[i] = Applied
		spans = append(spans, span{hunk: i, start: start, end: start + len(h.Old)})
	}
	return spans
}

// locate returns the start of h's replaced span in text when its pattern,
// Prefix+Old+Suffix, occurs exactly once. Overlapping occurrences count, and
// an empty pattern is never located.
func locate(text string, h Hunk) (int, bool) {
	pattern := h.Prefix + h.Old + h.Suffix
	if pattern == "" {
		return 0, false
	}
	at := strings.Index(text, pattern)
	if at < 0 || strings.Contains(text[at+1:], pattern) {
		return 0, false
	}
	return at + len(h.Prefix), true
}

// markTouching sorts spans by position and marks every span that overlaps or
// touches another one as a conflict. Spans are closed intervals here, so an
// insertion at either end of another span touches it.
func markTouching(spans []span, states []State) {
	slices.SortFunc(spans, func(a, b span) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end))
	})
	for i := 0; i < len(spans); {
		j, reach := i+1, spans[i].end
		for j < len(spans) && spans[j].start <= reach {
			reach = max(reach, spans[j].end)
			j++
		}
		if j-i > 1 {
			for _, s := range spans[i:j] {
				states[s.hunk] = Conflict
			}
		}
		i = j
	}
}

func splice(live string, hunks []Hunk, spans []span, states []State) string {
	var b strings.Builder
	b.Grow(len(live))
	at := 0
	for _, s := range spans {
		if states[s.hunk] != Applied {
			continue
		}
		b.WriteString(live[at:s.start])
		b.WriteString(hunks[s.hunk].New)
		at = s.end
	}
	b.WriteString(live[at:])
	return b.String()
}
