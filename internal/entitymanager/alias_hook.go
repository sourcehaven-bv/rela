package entitymanager

import (
	"context"
	"log/slog"
	"maps"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// AliasRewriter is notified when an entity's identity changes, so a subsystem
// that stores references BY ENTITY ID can rewrite them.
//
// Declared here at the consumer rather than next to its implementation
// (internal/caldavalias): Manager depends on exactly the two methods it calls.
// The wiring site supplies a CalDAV alias service when one is configured, and
// leaves this nil otherwise.
//
// # Why a hook and not an observer
//
// [store.EntityObserver.EntityRenamed] carries the same information, but every
// store fires it as `_ = o.EntityRenamed(...)` — the error is discarded, so a
// failed rewrite is silent. That is the right trade for a search index, which
// can be rebuilt. It is the wrong trade here: a lost CalDAV alias makes a
// client re-create the resource as a NEW entity, silently duplicating a user's
// to-do with no signal anywhere.
//
// # Best-effort, unlike the alias service itself
//
// A rewrite failure is LOGGED, not propagated: a rename that already touched
// the store cannot be unwound here, so failing the call would report an error
// for a write that did happen. The alias service returns its errors so this
// hook can surface them; the hook stops short of failing the rename. The
// residual risk — a rename that succeeds while its alias rewrite fails — leaves
// an orphaned alias that a client sees as a delete plus a create.
type AliasRewriter interface {
	// EntityRenamed rewrites references from oldID to newID.
	EntityRenamed(ctx context.Context, oldID, newID string) error
	// EntityDeleted NOTIFIES that an entity has left the graph.
	//
	// It deliberately does NOT require the implementation to drop its
	// references. The CalDAV alias service keeps them on purpose: an alias
	// pointing at a missing entity is the evidence that the entity was
	// deleted after being served, which is what lets a stale client PUT be
	// refused instead of silently resurrecting it. Dropping the reference
	// would destroy that evidence and the next write would read as a create.
	EntityDeleted(ctx context.Context, entityID string) error
	// EntityFaceDeleted NOTIFIES that one non-default face of an entity was
	// deleted while the entity itself remains.
	//
	// Separate from EntityDeleted because the scope differs: a subscriber
	// keyed per face (comments) must drop only that face's references, and
	// one keyed per entity (CalDAV) has nothing to do. Without it a face's
	// references outlive the face and resurface when a face of that name is
	// created again (BUG-R1PQY9).
	EntityFaceDeleted(ctx context.Context, entityID string, face entity.Face) error
}

// aliasHookWait bounds one alias notification.
const aliasHookWait = 30 * time.Second

// aliasHookContext is the context an alias notification runs on. The write
// it reports has committed, so a client that disconnects must not cancel the
// notification: a cancelled create hook would let a new entity inherit what
// a deleted one left under its id. The timeout keeps a stuck subscriber from
// holding the request forever.
func aliasHookContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), aliasHookWait)
}

// rewriteAliasesForRename notifies the alias rewriter of a completed rename.
// No-op when none is wired.
func (m *Manager) rewriteAliasesForRename(ctx context.Context, oldID, newID string) {
	if m.deps.AliasRewriter == nil {
		return
	}
	ctx, cancel := aliasHookContext(ctx)
	defer cancel()
	if err := m.deps.AliasRewriter.EntityRenamed(ctx, oldID, newID); err != nil {
		// Logged rather than returned: see the AliasRewriter doc. What the
		// miss costs depends on the subscriber (a duplicated CalDAV entry, a
		// comment or lease left on the old id); the error names which failed.
		slog.Error("entitymanager: rewriting references by entity id failed after rename",
			"old_id", oldID, "new_id", newID, "error", err)
	}
}

// notifyAliasesOfDelete notifies the alias rewriter of a completed delete.
// No-op when none is wired.
//
// Named for notification, not removal: what the implementation does with the
// news is its own business, and the CalDAV one deliberately retains the alias.
func (m *Manager) notifyAliasesOfDelete(ctx context.Context, id string) {
	if m.deps.AliasRewriter == nil {
		return
	}
	ctx, cancel := aliasHookContext(ctx)
	defer cancel()
	if err := m.deps.AliasRewriter.EntityDeleted(ctx, id); err != nil {
		slog.Error("entitymanager: alias delete-notification failed",
			"id", id, "error", err)
	}
}

// notifyAliasesOfFaceDelete notifies rw of a completed face delete. No-op when
// rw is nil; failures are logged, as for a whole-entity delete.
//
// A function rather than a Manager method only to keep Manager under its
// method load line; it reads nothing else from the Manager.
func notifyAliasesOfFaceDelete(ctx context.Context, rw AliasRewriter, id string, face entity.Face) {
	if rw == nil {
		return
	}
	ctx, cancel := aliasHookContext(ctx)
	defer cancel()
	if err := rw.EntityFaceDeleted(ctx, id, face); err != nil {
		slog.Error("entitymanager: alias face-delete notification failed",
			"id", id, "face", face, "error", err)
	}
}

// CreateNotifier is the optional half of an [AliasRewriter] that learns an
// entity id came into use. A subscriber that keeps references after the
// entity is gone (realtime channels kept for retention) implements it, so a
// new entity reusing the id does not inherit them.
//
// Optional, and type-asserted on Deps.AliasRewriter, because most
// subscribers have nothing to do on a create.
type CreateNotifier interface {
	// EntityCreated notifies that the face of entity id was created. face
	// is empty for an entity without faces.
	EntityCreated(ctx context.Context, id string, face entity.Face) error
}

// FaceMover is implemented by subscribers whose references are keyed by
// face, such as comment threads. A conversion that maps faces to others
// calls FacesMoved once for the converted id under its new type, with every
// face that moved. One call, because the moves may swap or chain faces:
// a subscriber that moved them one by one would move a reference twice.
type FaceMover interface {
	FacesMoved(ctx context.Context, entityType, entityID string, moves map[entity.Face]entity.Face) error
}

// notifyAliasesOfFaceMoves tells rw that the faces of entity id, now of type
// typ, moved per faceMap. A face that maps to itself is left out. Failures
// are logged: the conversion happened.
func notifyAliasesOfFaceMoves(
	ctx context.Context, rw AliasRewriter, typ, id string, faceMap map[entity.Face]entity.Face,
) {
	mover, ok := rw.(FaceMover)
	moves := maps.Clone(faceMap)
	maps.DeleteFunc(moves, func(from, to entity.Face) bool { return from == to })
	if !ok || len(moves) == 0 {
		return
	}
	ctx, cancel := aliasHookContext(ctx)
	defer cancel()
	if err := mover.FacesMoved(ctx, typ, id, moves); err != nil {
		slog.Error("entitymanager: alias face-move notification failed", "id", id, "error", err)
	}
}

// notifyAliasesOfCreate notifies rw of a completed create when it
// implements [CreateNotifier]. Failures are logged, as for a delete: the
// create already happened.
//
// A function rather than a Manager method for the reason
// notifyAliasesOfFaceDelete is one.
func notifyAliasesOfCreate(ctx context.Context, rw AliasRewriter, id string, face entity.Face) {
	n, ok := rw.(CreateNotifier)
	if !ok {
		return
	}
	ctx, cancel := aliasHookContext(ctx)
	defer cancel()
	if err := n.EntityCreated(ctx, id, face); err != nil {
		slog.Error("entitymanager: alias create notification failed",
			"id", id, "face", face, "error", err)
	}
}

// DeleteNotifier is the optional half of an [AliasRewriter] that needs what a
// delete removed rather than only its id: the automation job service runs
// `on.deleted` triggers on it (TKT-Q0AQ840).
//
// Optional, and type-asserted on Deps.AliasRewriter, for the reason
// [CreateNotifier] is.
type DeleteNotifier interface {
	// EntityStateDeleted notifies that one face of an entity was deleted,
	// soft or hard, after the delete committed. last is the face's raw
	// stored state just before the delete; the subscriber must not mutate
	// it. A purge of a soft-deleted entity does not notify again.
	EntityStateDeleted(ctx context.Context, last *entity.Entity) error
}

// notifyDeletedStates notifies rw of every deleted face in rows when it
// implements [DeleteNotifier]. Failures are logged: the delete happened.
//
// A function rather than a Manager method for the reason
// notifyAliasesOfFaceDelete is one.
func notifyDeletedStates(ctx context.Context, rw AliasRewriter, rows []*entity.Entity) {
	n, ok := rw.(DeleteNotifier)
	if !ok || len(rows) == 0 {
		return
	}
	ctx, cancel := aliasHookContext(ctx)
	defer cancel()
	for _, e := range rows {
		if e == nil {
			continue
		}
		if err := n.EntityStateDeleted(ctx, e); err != nil {
			slog.Error("entitymanager: delete notification failed",
				"id", e.ID, "face", e.Face, "error", err)
		}
	}
}

// PurgeNotifier is the optional half of an [AliasRewriter] that keeps data
// about an entity outside its rows and must erase it when the entity is
// purged for good: the automation job service erases the sealed last states
// that pending `on.deleted` jobs hold (TKT-RJS3KKJ).
//
// Optional, and type-asserted on Deps.AliasRewriter, for the reason
// [CreateNotifier] is.
type PurgeNotifier interface {
	// EntityPurged notifies that the soft-deleted entity id was purged,
	// after the purge committed.
	EntityPurged(ctx context.Context, id string) error
}

// notifyPurged notifies rw of a purge when it implements [PurgeNotifier].
// A failure is logged: the purge happened.
func notifyPurged(ctx context.Context, rw AliasRewriter, id string) {
	n, ok := rw.(PurgeNotifier)
	if !ok {
		return
	}
	ctx, cancel := aliasHookContext(ctx)
	defer cancel()
	if err := n.EntityPurged(ctx, id); err != nil {
		slog.Error("entitymanager: purge notification failed", "id", id, "error", err)
	}
}
