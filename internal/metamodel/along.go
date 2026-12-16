package metamodel

import (
	"fmt"
	"slices"
	"strings"
)

// AlongStep is one resolved segment of an `along:` walk: the canonical
// relation, whether the walk runs from the relation's to side to its from
// side, whether the segment repeats, and the entity types it reaches.
type AlongStep struct {
	Relation   string
	SourceIsTo bool
	Repeat     bool
	Reaches    []string
}

// AlongRules are the rules that differ between the users of an `along:`
// walk. The zero value is the rule set of an `along:` roll-up.
type AlongRules struct {
	// FanOut lets a repeated segment walk a to-many side. A roll-up walks up
	// a tree, so its repeated segments must be to-one; an entity page tab
	// walks down to every descendant.
	FanOut bool
	// InferIncoming lets a canonical relation name walk from its to side
	// when no type the walk stands on is on its from side. Where a type is
	// on both sides, as on a self-relation, the canonical name walks from
	// the from side and the inverse name walks the other way. Types split
	// across the two sides are refused: one direction would miss edges.
	InferIncoming bool
}

// ResolveAlong resolves the segments of an `along:` walk over m that starts
// at entities of type from. reach holds every type a segment reaches.
// problems is nil when every segment resolved; each problem names its
// segment. A function, not a method: its types stay off the method set of
// [Metamodel], which the public packages reach.
func ResolveAlong(
	m *Metamodel, from string, along []string, rules AlongRules,
) (steps []AlongStep, reach map[string]bool, problems []string) {
	reach = map[string]bool{}
	repeats := make([]bool, len(along))
	for i, raw := range along {
		_, repeats[i] = ParseAlongSegment(raw)
	}
	reached := map[int][]string{-1: {from}}
	for j, raw := range along {
		name, repeat := ParseAlongSegment(raw)
		var before []string
		for s := -1; s <= j; s++ {
			if slices.Contains(AlongNextSteps(repeats, s), j) {
				before = append(before, reached[s]...)
			}
		}
		step, problem := resolveAlongStep(m, name, repeat, before, rules)
		if problem != "" {
			problems = append(problems, fmt.Sprintf("along segment %q: %s", raw, problem))
			continue
		}
		reached[j] = step.Reaches
		for _, t := range step.Reaches {
			reach[t] = true
		}
		steps = append(steps, step)
	}
	return steps, reach, problems
}

// AlongNextSteps returns the segments a walk standing after segment state
// may take next: state again when it repeats, and each later segment that
// only repeated segments separate from it. State -1 is the start. It is the
// rule of store.AlongNext, over the repeat flags alone.
func AlongNextSteps(repeats []bool, state int) []int {
	var out []int
	if state >= 0 && repeats[state] {
		out = append(out, state)
	}
	for j := state + 1; j < len(repeats); j++ {
		out = append(out, j)
		if !repeats[j] {
			break
		}
	}
	return out
}

// AlongEnds returns the segments a walk may end after: the last one, and
// each earlier one that only repeated segments follow.
func AlongEnds(repeats []bool) []int {
	var out []int
	for j := len(repeats) - 1; j >= 0; j-- {
		out = append(out, j)
		if !repeats[j] {
			break
		}
	}
	return out
}

// AlongStepEnds is [AlongEnds] over resolved steps.
func AlongStepEnds(steps []AlongStep) []int {
	repeats := make([]bool, len(steps))
	for i, s := range steps {
		repeats[i] = s.Repeat
	}
	return AlongEnds(repeats)
}

// resolveAlongStep resolves one segment name, standing on any of the types
// in before, or says why it cannot be walked.
func resolveAlongStep(
	m *Metamodel, name string, repeat bool, before []string, rules AlongRules,
) (step AlongStep, problem string) {
	relType, incoming := name, false
	def, ok := m.GetRelationDef(name)
	if !ok {
		owner, isInverse := m.InverseOwner(name)
		if !isInverse {
			return AlongStep{}, fmt.Sprintf("unknown relation %q", name)
		}
		relType, incoming = owner, true
		if def, ok = m.GetRelationDef(owner); !ok {
			return AlongStep{}, fmt.Sprintf("inverse %q names unknown relation %q", name, owner)
		}
	}
	standsOn := func(side []string) bool {
		return len(side) == 0 || slices.ContainsFunc(before, func(t string) bool { return slices.Contains(side, t) })
	}
	if rules.InferIncoming && !incoming {
		var problem string
		if incoming, problem = inferIncoming(def, relType, before); problem != "" {
			return AlongStep{}, problem
		}
	}
	near, far := def.From, def.To
	if incoming {
		near, far = def.To, def.From
	}
	switch {
	case def.Symmetric:
		return AlongStep{}, fmt.Sprintf("relation %q is symmetric; one direction would miss some edges", relType)
	case IsContentScoped(m, relType):
		return AlongStep{}, fmt.Sprintf("relation %q is content-scoped; a walk follows identity-scoped relations only",
			relType)
	case !standsOn(near):
		return AlongStep{}, fmt.Sprintf("its near side (%s) accepts none of %s", strings.Join(near, ", "),
			strings.Join(slices.Compact(slices.Sorted(slices.Values(before))), ", "))
	case len(far) == 0:
		return AlongStep{}, "it declares no type on the side it walks to"
	}
	for _, t := range far {
		if _, ok := m.Entities[t]; !ok {
			return AlongStep{}, fmt.Sprintf("it reaches %q, which is not an entity type", t)
		}
	}
	if repeat {
		if problem := repeatProblem(def, near, far, incoming, rules); problem != "" {
			return AlongStep{}, problem
		}
	}
	return AlongStep{Relation: relType, SourceIsTo: incoming, Repeat: repeat,
		Reaches: slices.Sorted(slices.Values(far))}, ""
}

// inferIncoming decides whether a canonical name walks from its to side
// (see [AlongRules.InferIncoming]), or says why the walk is refused.
func inferIncoming(def *RelationDef, name string, before []string) (incoming bool, problem string) {
	on := func(side []string) func(string) bool {
		return func(t string) bool { return len(side) == 0 || slices.Contains(side, t) }
	}
	onFrom, onTo := on(def.From), on(def.To)
	var toOnly []string
	for _, t := range before {
		if onTo(t) && !onFrom(t) {
			toOnly = append(toOnly, t)
		}
	}
	switch {
	case !slices.ContainsFunc(before, onFrom):
		return slices.ContainsFunc(before, onTo), ""
	case len(toOnly) > 0:
		return false, fmt.Sprintf("the types it starts from sit on different sides of %q (%s only on the to side); "+
			"split the walk or name the inverse", name,
			strings.Join(slices.Compact(slices.Sorted(slices.Values(toOnly))), ", "))
	}
	return false, ""
}

// repeatProblem says why a repeated segment cannot be walked, or "".
func repeatProblem(def *RelationDef, near, far []string, incoming bool, rules AlongRules) string {
	if len(near) > 0 && !slices.ContainsFunc(far, func(t string) bool { return slices.Contains(near, t) }) {
		return "a repeated segment must lead from a type back to the same type"
	}
	if rules.FanOut {
		return ""
	}
	toOne := def.MaxOutgoing
	if incoming {
		toOne = def.MaxIncoming
	}
	if toOne == nil || *toOne != 1 {
		return "a repeated segment must walk a side the schema declares to-one " +
			"(max_outgoing: 1, or max_incoming: 1 for an inverse)"
	}
	return ""
}
