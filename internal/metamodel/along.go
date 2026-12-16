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
	// when the previous step cannot stand on its from side but can stand on
	// its to side, as a one-relation `scope:` infers its direction.
	InferIncoming bool
}

// ResolveAlong resolves the segments of an `along:` walk over m that starts
// at entities of type from. A function, not a method: its types stay off the
// method set of [Metamodel], which the public packages reach. reach holds every type a segment reaches. problems
// is nil when every segment resolved; each problem names its segment.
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
	if rules.InferIncoming && !incoming && !standsOn(def.From) && standsOn(def.To) {
		incoming = true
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
