package search

import "slices"

// TypeLimit counts the hits of one search against [Query.LimitPerType].
type TypeLimit struct {
	limit int
	types []string
	hits  map[string]int
}

// NewTypeLimit returns the counter for q.
func NewTypeLimit(q Query) *TypeLimit {
	return &TypeLimit{limit: q.LimitPerType, types: slices.Clone(q.Types), hits: map[string]int{}}
}

// Add counts one returned hit of typ.
func (l *TypeLimit) Add(typ string) { l.hits[typ]++ }

// Full reports whether typ has all the hits it may have.
func (l *TypeLimit) Full(typ string) bool { return l.limit > 0 && l.hits[typ] >= l.limit }

// Open returns the types of the query that may have more hits. It is empty
// both for a query without types and when every type is full; see Done.
func (l *TypeLimit) Open() []string {
	return slices.DeleteFunc(slices.Clone(l.types), l.Full)
}

// Done reports whether every type the query names is full.
func (l *TypeLimit) Done() bool { return len(l.types) > 0 && len(l.Open()) == 0 }
