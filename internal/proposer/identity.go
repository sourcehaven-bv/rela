package proposer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// schedulePrefix starts the source label of a schedule.
const schedulePrefix = "schedule:"

// idBytes gives a changeset id of 16 characters.
const idBytes = 10

// ErrNoPrincipal reports a proposal by nobody: ctx has no principal, or only
// the default that says the caller is unknown.
var ErrNoPrincipal = errors.New("a proposal needs a known user")

// IdentityOf returns the key under which the changesets of p are kept. Two
// clients of one user with other rights get different keys, and so do two
// schedules, so that neither can read or change what the other proposes. A
// token refresh keeps the key.
//
// It returns [ErrNoPrincipal] for a p that names no user.
func IdentityOf(p principal.Principal, source string) (string, error) {
	if p.IsZero() || p.User == "" || p.User == principal.Unknown {
		return "", ErrNoPrincipal
	}
	scopes := append([]string{}, p.Scopes()...)
	slices.Sort(scopes)
	task, _ := strings.CutPrefix(source, schedulePrefix)
	if task == source {
		task = ""
	}
	raw, err := json.Marshal([]any{principal.Identity(p), p.PrincipalType(), slices.Compact(scopes), task})
	if err != nil {
		return "", fmt.Errorf("proposer: identity: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ScheduleSource returns the source label of a scheduled task. It refuses a
// name that does not fit, because a cut name could be that of another task.
func ScheduleSource(task string) (string, error) {
	source := schedulePrefix + task
	if task == "" {
		return "", errors.New("proposer: a scheduled task that proposes needs a name")
	}
	if err := proposals.CheckText("the task name", source, proposals.MaxLabelRunes); err != nil {
		return "", fmt.Errorf("proposer: a task that proposes has a name of at most %d characters "+
			"and no control characters: %w", proposals.MaxLabelRunes-utf8.RuneCountInString(schedulePrefix), err)
	}
	return source, nil
}

// RunChangesetID returns the changeset id of a scheduled run. A retry of the
// same run gets the same id, so it finds what an earlier attempt submitted.
func RunChangesetID(runID string) string {
	sum := sha256.Sum256([]byte("rela proposal of run\x00" + runID))
	return changesetID(sum[:idBytes])
}

func randomChangesetID() (string, error) {
	raw := make([]byte, idBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("proposer: changeset id: %w", err)
	}
	return changesetID(raw), nil
}

func changesetID(raw []byte) string {
	return "CS-" + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
}

// proposerOn returns who proposes on ctx, as the store records it.
func proposerOn(ctx context.Context, source string) (proposals.Proposer, error) {
	p, ok := principal.Stamped(ctx)
	if !ok {
		return proposals.Proposer{}, ErrNoPrincipal
	}
	identity, err := IdentityOf(p, source)
	if err != nil {
		return proposals.Proposer{}, err
	}
	return proposals.Proposer{
		Identity: identity,
		User:     cleanText(p.User, proposals.MaxLabelRunes),
		Tool:     cleanText(p.Tool, proposals.MaxLabelRunes),
	}, nil
}
