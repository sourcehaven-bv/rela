package visibility

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Binder attaches a per-operation ACL scope to a ctx. [DeclarativeGate]
// implements it. Optional on [ScriptReader]: when supplied, every read
// binds once and reuses that scope for both the row gate and the field
// redactor.
type Binder interface {
	Bind(ctx context.Context) (context.Context, error)
}

// addressReader answers the reads that name entities by id or address, for
// [ScriptReader] and [UnrestrictedReader]. The row gate and the redaction are
// those of res, so the two readers differ only in the [Resolver] they are
// built with. It is unexported, and both readers embed it by value, so code
// outside this package reaches it only through a constructed reader.
type addressReader struct {
	res   *Resolver
	world World

	// binder: see [Binder]. Nil: accepted; the ctx is then used as it is.
	// Always nil on an [UnrestrictedReader], which has no gate to bind for.
	binder Binder
}

// bind opens (or reuses) the per-operation ACL scope. A bind failure —
// notably an unstamped principal — is NOT swallowed here: the caller
// proceeds with the original ctx, and the gate then denies on its own
// terms, so a failure can never widen visibility.
func (a *addressReader) bind(ctx context.Context) context.Context {
	if a.binder == nil {
		return ctx
	}
	bound, err := a.binder.Bind(ctx)
	if err != nil {
		return ctx
	}
	return bound
}

// GetAddress reads the face addr names (`ID@face`), or the face the reader's
// world resolves a bare id to, gated and redacted by the reader's resolver.
// Every miss, including a denied entity and an address the grammar refuses, is
// [store.ErrNotFound], so a script cannot tell hidden from absent. A gate
// failure is logged and answered the same way, because it can only occur for
// an id that exists.
func (a *addressReader) GetAddress(ctx context.Context, addr string) (*entity.Entity, error) {
	return a.res.addressAny(a.bind(ctx), worldIn(ctx, a.world), addr)
}

// WriteTarget resolves addr to the one face a face-level write edits (see
// [Resolver.WriteTarget]). Every miss is [store.ErrNotFound]; a bare id on a
// faced type is an [*AmbiguousAddressError] naming the faces the caller may
// read.
//
// It uses the world the reader was built with and ignores a per-operation
// read world ([WithReadWorld]): the world a caller reads in must not change
// which face a write lands on. The reader's world still refuses when the
// wiring never set one.
func (a *addressReader) WriteTarget(ctx context.Context, addr string) (entity.Ref, error) {
	return a.res.writeTargetAny(a.bind(ctx), a.world, addr)
}

// Family reports which faces of the entity id the caller may read, reading
// headers only. It answers the entity-level question a write asks before it
// names an id: does a readable face of it exist. See [Resolver.Family].
func (a *addressReader) Family(ctx context.Context, id string) (Family, bool, error) {
	return a.res.familyAny(a.bind(ctx), id)
}

// ResolveHeaders answers a batch of addresses from headers only, gated and
// redacted by the reader's resolver, with the reader's world for bare ids. See
// [Resolver.ResolveHeaders].
func (a *addressReader) ResolveHeaders(ctx context.Context, refs []entity.Ref) map[entity.Ref]ResolvedHeader {
	return a.res.ResolveHeaders(a.bind(ctx), worldIn(ctx, a.world), refs)
}

// ResolveHeadersErr is ScriptReader.ResolveHeaders with a failed header
// read, or an unset world, returned instead of answered as misses. See
// [Resolver.ResolveHeadersErr].
func (a *addressReader) ResolveHeadersErr(
	ctx context.Context, refs []entity.Ref,
) (map[entity.Ref]ResolvedHeader, error) {
	return a.res.ResolveHeadersErr(a.bind(ctx), worldIn(ctx, a.world), refs)
}

// MentionedBy pages the entities whose body mentions target that the caller
// may read, gated and redacted by the reader's resolver, in the reader's
// world. See [Resolver.MentionedBy].
func (a *addressReader) MentionedBy(
	ctx context.Context, target, after string, limit int,
) (MentionPage, error) {
	return a.res.MentionedBy(a.bind(ctx), worldIn(ctx, a.world), target, after, limit)
}

// ResolveIDsStrict resolves bare ids with the same principal and world as
// GetAddress. Any gate failure invalidates the entire batch.
func (a *addressReader) ResolveIDsStrict(ctx context.Context, ids []string) (map[string]store.EntityHeader, error) {
	return a.res.ResolveIDsStrict(a.bind(ctx), worldIn(ctx, a.world), ids)
}
