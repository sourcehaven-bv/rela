package acl

import "github.com/Sourcehaven-BV/rela/internal/store"

// DepthCap bounds every transitive walk the resolver performs
// (member-of for groups, inherit_roles_through for containment). It is
// [store.MaxRelationDepth], so a predicate the resolver builds is never
// refused by the store. Visited-set dedup terminates cycles; the cap keeps
// pathological hierarchies cheap to abort.
const DepthCap = store.MaxRelationDepth

// depthCap is the unexported alias kept for the resolver's existing
// call sites. New code outside this package should reference
// [DepthCap].
const depthCap = DepthCap
