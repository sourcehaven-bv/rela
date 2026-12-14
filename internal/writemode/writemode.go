// Package writemode carries the write mode of one operation on its context.
//
// An operation is live by default: its writes reach the graph. An operation
// in proposal mode may not write. The request edge sets the mode once, from
// the client's baseline in acl.yaml, the task in schedules.yaml or a flag of
// `rela mcp`, and every write path asks [Refuse] before it acts.
//
// The mode can only tighten: [With] never turns a proposing ctx back to
// live, so a layer below the edge cannot undo what the edge decided.
//
// The mode is not a per-row rule. It is one fact about the caller that holds
// for the whole operation. It lives on ctx because a project without an ACL
// policy has no other per-request object to hold it.
//
// The package is a leaf with no dependencies, so every layer may import it.
package writemode

import (
	"context"
	"fmt"
)

// Mode says what happens to the writes of an operation.
type Mode uint8

const (
	// Live writes reach the graph. It is the zero value.
	Live Mode = iota
	// Propose means the operation may not write live.
	Propose
)

// The names operators write in configuration.
const (
	liveName    = "live"
	proposeName = "propose"
)

// RuleKind names the write mode as the rule that refused a write, in an ACL
// decision and in the audit log.
const RuleKind = "write-mode"

// String returns the name [Parse] reads.
func (m Mode) String() string {
	if m == Live {
		return liveName
	}
	return proposeName
}

// Stricter returns the stricter of m and other. A value that is neither mode
// counts as [Propose].
func (m Mode) Stricter(other Mode) Mode {
	if m == Live && other == Live {
		return Live
	}
	return Propose
}

// Parse reads a configured mode. An empty string is [Live], the default; any
// other unknown value is an error.
func Parse(s string) (Mode, error) {
	switch s {
	case "", liveName:
		return Live, nil
	case proposeName:
		return Propose, nil
	default:
		return Propose, fmt.Errorf("unknown write mode %q (want %s or %s)", s, liveName, proposeName)
	}
}

type ctxKey struct{}

// With returns ctx in mode m. It only tightens: [Live] returns ctx as it is.
func With(ctx context.Context, m Mode) context.Context {
	if m == Live {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, Propose)
}

// From returns the mode of ctx.
//
// Nil: accepted; a nil ctx is live, like one that was never marked.
func From(ctx context.Context) Mode {
	if ctx == nil {
		return Live
	}
	m, _ := ctx.Value(ctxKey{}).(Mode)
	return m
}

// RefusedError reports a write that was refused because the operation is in
// proposal mode.
type RefusedError struct {
	// Operation names what was refused: a route, a tool or a script function.
	Operation string
}

// Error names the mode and the operation. It is safe to show to the caller.
func (e *RefusedError) Error() string {
	return e.Operation + ": " + Reason
}

// Reason is why a write in proposal mode is refused.
const Reason = "refused: this client is in proposal mode and may not write live"

// Refuse returns a [RefusedError] for operation when ctx is in proposal mode,
// and nil when it is live.
func Refuse(ctx context.Context, operation string) error {
	if From(ctx) == Live {
		return nil
	}
	return &RefusedError{Operation: operation}
}
