package entitymanager

import (
	"context"
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// familyRows returns every stored face of the entity family id, in the
// store's stable order. An empty result means the family does not exist.
//
// IDs-scoped, never a full scan, like lookupFamily.
func familyRows(ctx context.Context, st store.Store, id string) ([]*entity.Entity, error) {
	return store.Family(ctx, st, id)
}

// familyAuthorization is the set of (type, face) subjects one family-wide
// operation (delete or rename) has already authorized. The type is part of
// the key because it is part of the ACL subject: a state stored under a
// different type is a different subject and is authorized on its own.
type familyAuthorization map[familyFace]bool

type familyFace struct {
	typ  string
	face entity.Face
	// family marks the one family-level subject a faced type is renamed
	// under ([acl.NewFamilySubject]); face is then zero.
	family bool
}

// faceReadGate is the read verdict a whole-family write asks so that its
// answer depends only on rows the caller may read. [*acl.Declarative]
// implements it; an ACL that does not (NopACL, ReadOnlyACL, test fakes)
// expresses no read policy, so every row counts as readable. It is an
// optional capability of [Deps.ACL], like the store's, rather than a Deps
// field: the read policy and the write policy are the same compiled object.
//
// It is asked about a whole set of rows at once, so a check over many rows
// of a relation-scoped type costs one store call, not one per row.
type faceReadGate interface {
	ReadableFacesByType(ctx context.Context, idsByType map[string][]string) (map[string]acl.FaceVerdicts, error)
}

var _ faceReadGate = (*acl.Declarative)(nil)

// readableFaceSet is the answer of a [faceReadGate] for a set of rows.
type readableFaceSet map[string]acl.FaceVerdicts

// readable reports whether the caller may read the row of id at face. A type
// the gate did not answer reads nothing.
func (s readableFaceSet) readable(typ, id string, face entity.Face) bool {
	v, ok := s[typ]
	return ok && v.For(id).Contains(face)
}

// askFaceGate asks gate once about every id in idsByType. A gate error is
// returned: the caller must not decide on a guess.
func askFaceGate(ctx context.Context, gate faceReadGate, idsByType map[string][]string) (readableFaceSet, error) {
	vs, err := gate.ReadableFacesByType(ctx, idsByType)
	if err != nil {
		return nil, fmt.Errorf("read gate: %w", err)
	}
	return vs, nil
}

// idsByType groups the distinct ids of rows by type, the shape
// [faceReadGate] asks about.
func idsByType[R any](rows []R, key func(R) (typ, id string)) map[string][]string {
	out := map[string][]string{}
	seen := map[[2]string]bool{}
	for _, r := range rows {
		typ, id := key(r)
		if seen[[2]string{typ, id}] {
			continue
		}
		seen[[2]string{typ, id}] = true
		out[typ] = append(out[typ], id)
	}
	return out
}

// faceGateOf returns the read gate m's whole-family writes consult, or nil
// when every row counts as readable: an ACL without a read policy, or
// bypass_acl and automation cascades, which skip authorization altogether
// (see Manager.authorizeAndAudit).
func faceGateOf(m *Manager) faceReadGate {
	gate, ok := m.deps.ACL.(faceReadGate)
	if !ok || m.bypassACL || m.cascadeWrite {
		return nil
	}
	return gate
}

// readableRows returns the rows of family gate admits, in order; all of them
// for a nil gate. The gate is asked once for every row. A gate error is
// returned: the caller must not decide on a guess.
func readableRows(ctx context.Context, gate faceReadGate, family []*entity.Entity) ([]*entity.Entity, error) {
	if gate == nil {
		return family, nil
	}
	if len(family) == 0 {
		return nil, nil
	}
	set, err := askFaceGate(ctx, gate,
		idsByType(family, func(e *entity.Entity) (string, string) { return e.Type, e.ID }))
	if err != nil {
		return nil, err
	}
	out := make([]*entity.Entity, 0, len(family))
	for _, e := range family {
		if set.readable(e.Type, e.ID, e.Face) {
			out = append(out, e)
		}
	}
	return out, nil
}

// visibleEndpoint reports whether the caller can see fam as an endpoint of an
// edge whose tail on fam is face: some readable face for the implicit tail,
// that face for a named one. It is the read path's edge rule
// (visibility.EndpointsReadable), applied to a family already looked up. A
// nil gate sees every endpoint; a gate error is returned. A family without
// the face asked for is not visible, and the gate is not asked.
func visibleEndpoint(ctx context.Context, gate faceReadGate, fam entityFamily, face entity.Face) (bool, error) {
	if gate == nil {
		return true, nil
	}
	if len(fam.faces) == 0 || !face.IsImplicit() && !slices.Contains(fam.faces, face) {
		return false, nil
	}
	set, err := askFaceGate(ctx, gate, map[string][]string{fam.typ: {fam.id}})
	if err != nil {
		return false, err
	}
	for _, f := range fam.faces {
		if !face.IsImplicit() && f != face {
			continue
		}
		if set.readable(fam.typ, fam.id, f) {
			return true, nil
		}
	}
	return false, nil
}

// endpointGate answers [visibleEndpoint] for the endpoints of many edges: it
// reads their families in one header query and asks the gate once per
// distinct endpoint and face.
type endpointGate struct {
	gate     faceReadGate
	families map[string]entityFamily
	seen     map[endpointFace]bool
}

type endpointFace struct {
	id   string
	face entity.Face
}

// newEndpointGate reads the families of ids. Without a face gate it reads
// them only when withFamilies asks, since every endpoint is then visible.
func newEndpointGate(ctx context.Context, m *Manager, ids []string, withFamilies bool) (*endpointGate, error) {
	g := &endpointGate{gate: faceGateOf(m), seen: map[endpointFace]bool{}}
	if g.gate == nil && !withFamilies {
		return g, nil
	}
	families, err := lookupFamilies(ctx, m.deps.Store, ids)
	if err != nil {
		return nil, err
	}
	g.families = families
	return g, nil
}

// family is the family of id read by newEndpointGate; zero when id is
// missing or the families were not read.
func (g *endpointGate) family(id string) entityFamily { return g.families[id] }

// endpointVisible reports whether the caller can see id as an edge endpoint
// whose tail is face. A missing family has no face, so a gate finds it
// unreadable.
func (g *endpointGate) endpointVisible(ctx context.Context, id string, face entity.Face) (bool, error) {
	key := endpointFace{id: id, face: face}
	if ok, done := g.seen[key]; done {
		return ok, nil
	}
	ok, err := visibleEndpoint(ctx, g.gate, g.families[id], face)
	if err != nil {
		return false, err
	}
	g.seen[key] = ok
	return ok, nil
}

// lookupSource looks up the source family of a relation write. A source the
// caller cannot see comes back exactly like a missing one: the zero family and
// store.ErrNotFound. Every check after it, the ACL included, then answers as
// it does for a missing source (BUG-K6FEVB order kept). On any error the
// family is zero, whose empty type matches no grant, so a gate error can never
// make the source count as readable.
func lookupSource(ctx context.Context, m *Manager, from string, tail entity.Face) (entityFamily, error) {
	source, err := lookupFamily(ctx, endpointReader(ctx, m), from)
	if err != nil {
		return entityFamily{}, err
	}
	ok, err := visibleEndpoint(ctx, faceGateOf(m), source, tail)
	if err != nil {
		return entityFamily{}, err
	}
	if !ok {
		return entityFamily{}, store.ErrNotFound
	}
	return source, nil
}

// endpointReader is the store a relation write reads its endpoints from:
// the open transaction's view when ctx carries one, so a write nested in a
// transaction sees an entity that transaction created, and m's store
// otherwise.
func endpointReader(ctx context.Context, m *Manager) store.EntityLister {
	if view := store.TxView(ctx); view != nil {
		return view
	}
	return m.deps.Store
}

// requireVisibleTarget reports store.ErrNotFound when the caller cannot see
// the head to of a relation write, so it is refused like a missing one.
func requireVisibleTarget(ctx context.Context, m *Manager, to string) (entityFamily, error) {
	target, err := lookupFamily(ctx, endpointReader(ctx, m), to)
	if err != nil {
		return entityFamily{}, err
	}
	ok, gErr := visibleEndpoint(ctx, faceGateOf(m), target, entity.ImplicitFace)
	if gErr != nil {
		return entityFamily{}, gErr
	}
	if !ok {
		return entityFamily{}, store.ErrNotFound
	}
	return target, nil
}

// requireReadableRow reports [ErrEntityNotFound] when family holds rows but
// gate admits none of them, so a hidden entity is refused exactly like an
// absent one. An empty family passes: the caller's own not-found path
// reports it. addr is how that path names the entity or the face.
func requireReadableRow(ctx context.Context, gate faceReadGate, addr string, family []*entity.Entity) error {
	if len(family) == 0 {
		return nil
	}
	readable, err := readableRows(ctx, gate, family)
	if err != nil {
		return err
	}
	if len(readable) == 0 {
		return fmt.Errorf("%w: %s", ErrEntityNotFound, addr)
	}
	return nil
}

// authorizeFamily checks each remaining subject under the addressed ID,
// recording allowed subjects for reuse. A rename still checks the original ID
// after moving rows. Each bypass is audited separately. The first denial
// ends the operation and produces a single denied-write record.
func (m *Manager) authorizeFamily(
	ctx context.Context, op acl.Op, id string, family []*entity.Entity, authorized familyAuthorization,
) error {
	for _, e := range family {
		key := familyFace{typ: e.Type, face: e.Face}
		if authorized[key] {
			continue
		}
		if err := m.authorizeAndAudit(ctx, acl.WriteRequest{
			Op:      op,
			Subject: acl.NewEntitySubject(e.Type, id, e.Face),
		}); err != nil {
			return err
		}
		authorized[key] = true
	}
	return nil
}
