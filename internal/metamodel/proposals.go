package metamodel

import (
	"fmt"
	"time"
)

// Default lifetimes of changesets, and the most either may be set to. The cap
// is the changeset store's own limit (proposals.MaxLifetime), so copied
// entity content cannot be kept without end.
const (
	DefaultOpenLifetime      = 7 * 24 * time.Hour
	DefaultSubmittedLifetime = 30 * 24 * time.Hour
	MaxProposalLifetime      = 366 * 24 * time.Hour
)

// ProposalsConfig is the top-level `proposals:` block. Both durations take the
// forms of [ParsePileDuration]; an empty one keeps its default.
type ProposalsConfig struct {
	// OpenFor is how long a changeset stays open before it is submitted.
	OpenFor string `yaml:"open_for,omitempty"`
	// SubmittedFor is how long a submitted changeset waits for review.
	SubmittedFor string `yaml:"submitted_for,omitempty"`
}

// ProposalLifetimes returns the open and submitted lifetimes of changesets,
// with the defaults for what the schema leaves out. Load rejects a value it
// cannot parse or that is over [MaxProposalLifetime].
func (m *Metamodel) ProposalLifetimes() (open, submitted time.Duration) {
	open, submitted = DefaultOpenLifetime, DefaultSubmittedLifetime
	if m == nil || m.Proposals == nil {
		return open, submitted
	}
	if d, err := ParsePileDuration(m.Proposals.OpenFor); err == nil && d > 0 {
		open = d
	}
	if d, err := ParsePileDuration(m.Proposals.SubmittedFor); err == nil && d > 0 {
		submitted = d
	}
	return open, submitted
}

// validateProposals checks the top-level `proposals:` block.
func validateProposals(m *Metamodel) []string {
	if m.Proposals == nil {
		return nil
	}
	var errs []string
	for _, f := range []struct{ key, v string }{
		{"open_for", m.Proposals.OpenFor}, {"submitted_for", m.Proposals.SubmittedFor},
	} {
		key, v := f.key, f.v
		d, err := ParsePileDuration(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Sprintf("proposals.%s: %v", key, err))
		case d > MaxProposalLifetime:
			errs = append(errs, fmt.Sprintf("proposals.%s: %s is longer than the cap of 366d", key, v))
		}
	}
	return errs
}
