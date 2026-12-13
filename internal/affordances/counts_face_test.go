package affordances_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// edgeLookup counts a fixed edge list through the shared tail rule.
type edgeLookup struct {
	edges []*entity.Relation
	err   error
}

func (l edgeLookup) OutgoingCounts(_ context.Context, from entity.Ref) (map[string]int, error) {
	if l.err != nil {
		return nil, l.err
	}
	counts := map[string]int{}
	for _, r := range l.edges {
		if from.OwnsEdge(r) {
			counts[r.Type]++
		}
	}
	return counts, nil
}

func (edgeLookup) HasEdge(context.Context, string, string, string) bool { return false }

// status is writable only on a ticket row that implements a feature.
const hasRelationPolicy = `
roles:
  triager:
    fields:
      ticket:
        - field: status
          when: "has_relation(entity, 'implements')"
assignments:
  alice: triager
`

func facedTicket(face string) *entity.Entity {
	e := ticket("T-1", nil)
	e.Face = entity.Face(face)
	return e
}

// has_relation counts the judged face's content edges and identity edges,
// never another face's, and a lookup error denies the grant.
func TestResolver_HasRelationPerFace(t *testing.T) {
	t.Parallel()
	draftEdge := []*entity.Relation{{From: "T-1", FromFace: "draft", Type: "implements", To: "F-1"}}
	identityEdge := []*entity.Relation{{From: "T-1", Type: "implements", To: "F-1"}}
	for _, tc := range []struct {
		name       string
		negated    bool
		historical bool
		lookup     edgeLookup
		face       string
		want       bool
	}{
		{"draft edge on draft", false, false, edgeLookup{edges: draftEdge}, "draft", true},
		{"draft edge on published", false, false, edgeLookup{edges: draftEdge}, "published", false},
		{"identity edge on published", false, false, edgeLookup{edges: identityEdge}, "published", true},
		{"negated, draft edge on published", true, false, edgeLookup{edges: draftEdge}, "published", true},
		{"lookup error", false, false, edgeLookup{edges: identityEdge, err: errors.New("store down")}, "draft", false},
		{"negated lookup error", true, false, edgeLookup{err: errors.New("store down")}, "draft", false},
		{"negated on historical subject", true, true, edgeLookup{}, "published", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			policy := hasRelationPolicy
			if tc.negated {
				policy = strings.Replace(policy, `"has_relation`, `"not has_relation`, 1)
			}
			r, err := affordances.New(testMeta(t), tc.lookup, declFor(t, policyFromYAML(t, policy)))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			ctx := ctxFor(t, r, "alice")
			if tc.historical {
				ctx = affordances.WithHistoricalSubject(ctx)
			}
			if got := statusWritable(r.FieldVerdicts(ctx, facedTicket(tc.face))); got != tc.want {
				t.Fatalf("status writable = %v, want %v", got, tc.want)
			}
		})
	}
}
