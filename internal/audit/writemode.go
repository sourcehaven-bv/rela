package audit

import (
	"context"
	"fmt"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// WriteModeRefusal returns the denied-write record for an operation that an
// edge refused because the caller is in proposal mode. operation names the
// tool, the script function, or the method and path of the request. A path can
// hold an entity id and text the client chose, so it is data to a reader.
// The entity manager records its own refusals with the same rule kind, so one
// filter finds them all.
func WriteModeRefusal(ctx context.Context, operation string) Record {
	return Stamp(ctx, Record{
		Time:        time.Now().UTC(),
		Op:          OpDeniedWrite,
		Principal:   principal.From(ctx),
		TriggeredBy: TriggeredByFrom(ctx),
		AssertedBy:  AssertedByFrom(ctx),
		Summary: fmt.Sprintf("denied: %s (rule_kind=%s rule_id=%s) attempted %s",
			writemode.Reason, writemode.RuleKind, writemode.Propose, operation),
	})
}

// RefusalRecorder records the writes a script attempted in proposal mode. It
// satisfies lua.RefusalRecorder, so lua does not depend on this package.
type RefusalRecorder struct{ sink Audit }

// NewRefusalRecorder returns a recorder over sink.
//
// Nil: a nil sink returns nil. Convert it before assigning to an interface
// field; see appbuild.NewRefusalAuditor.
func NewRefusalRecorder(sink Audit) *RefusalRecorder {
	if sink == nil {
		return nil
	}
	return &RefusalRecorder{sink: sink}
}

// RecordRefusedWrite records one refused call of the script function binding.
func (r *RefusalRecorder) RecordRefusedWrite(ctx context.Context, binding string) {
	r.sink.Record(WriteModeRefusal(ctx, "lua:"+binding))
}
