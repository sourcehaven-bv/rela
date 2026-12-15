// Package bodyhunk splits a proposed change to an entity body into hunks and
// relocates them onto the live body when a reviewer accepts the proposal.
//
// [Diff] compares the body the proposal was made against (the base) with the
// proposed body. Each [Hunk] holds the replaced text, its replacement, and up
// to one line of exact context from the base on either side. [Apply] puts the
// hunks a reviewer keeps onto the live body, which may have changed since the
// base.
//
// Relocation is exact on purpose. A hunk applies only where its context and
// replaced text occur byte for byte exactly once in the live body; otherwise
// it is a conflict and the live body is left alone. Fuzzy matching suits
// anchoring a comment, where a wrong guess only misplaces a note, but it is
// wrong for a write: a near match can silently change text the proposer never
// saw. Hunks whose replaced spans overlap or touch are conflicts for the same
// reason, because their order would be a guess.
//
// The package has no dependencies outside the standard library.
package bodyhunk

import "errors"

// Caps on the work [Diff] does. Past any of them the body is too large to
// split, and callers treat it as one unit.
const (
	// MaxLines caps the number of lines in the base and in the proposed body.
	MaxLines = 20000
	// MaxHunks caps the number of hunks one diff returns.
	MaxHunks = 200
	// MaxEdits caps the edit distance, counted over the line pass and the
	// word pass together.
	MaxEdits = 2000
)

var (
	// ErrTooLarge reports that a diff passes one of the caps.
	ErrTooLarge = errors.New("bodyhunk: change exceeds the diff caps")
	// ErrLineEndings reports that base and proposed do not both use LF or
	// both use CRLF line endings.
	ErrLineEndings = errors.New("bodyhunk: base and proposed use different line endings")
	// ErrAmbiguous reports a hunk whose context and replaced text do not
	// occur exactly once in the base, so [Apply] could not place it even on
	// an unchanged body.
	ErrAmbiguous = errors.New("bodyhunk: a hunk does not occur exactly once in base")
)

// Hunk is one change to a body. Old is the replaced text and New its
// replacement; Old is empty for an insertion. Prefix and Suffix are the exact
// base text before and after Old: the rest of Old's first line plus the line
// before it, and the rest of Old's last line plus the line after it. They are
// shorter at the start and end of the text.
type Hunk struct {
	Old, New, Prefix, Suffix string
}

// State is the outcome of one hunk in [Apply].
type State int

const (
	// Applied means the hunk was located exactly once and spliced in.
	Applied State = iota + 1
	// Conflict means the hunk was not found, was found more than once, or
	// its replaced span overlaps or touches another kept hunk's span.
	Conflict
	// Skipped means the caller did not keep the hunk.
	Skipped
)

// String returns the lower-case name of the state.
func (s State) String() string {
	switch s {
	case Applied:
		return "applied"
	case Conflict:
		return "conflict"
	case Skipped:
		return "skipped"
	default:
		return "unknown"
	}
}
