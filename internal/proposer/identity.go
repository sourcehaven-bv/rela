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

// SourceRemoteMCP is the source label of the changesets that a client of the
// remote MCP endpoint proposes. The proposer routes of the HTTP API read the
// changesets of this source.
const SourceRemoteMCP = "mcp"

// idBytes gives a changeset id of 16 characters.
const idBytes = 10

// ErrNoPrincipal reports a proposal by nobody: ctx has no principal, or only
// the default that says the caller is unknown.
var ErrNoPrincipal = errors.New("a proposal needs a known user")

// errName refuses a principal whose hash would also be that of another one,
// because encoding/json replaces what is not UTF-8. It is an [ErrNoPrincipal]:
// such a name names no user that rela can tell apart.
var errName = fmt.Errorf("%w: the names of the user and the client must be valid UTF-8 text", ErrNoPrincipal)

// IdentityOf returns the key under which the changesets of p are kept. Two
// clients of one user with other rights get different keys, and so do two
// schedules, so that neither can read or change what the other proposes. A
// token refresh keeps the key.
//
// It returns [ErrNoPrincipal] for a p that names no user.
func IdentityOf(p principal.Principal, source string) (string, error) {
	if err := checkPrincipal(p); err != nil {
		return "", err
	}
	scopes := append([]string{}, p.Scopes()...)
	slices.Sort(scopes)
	task, _ := strings.CutPrefix(source, proposals.SchedulePrefix)
	if task == source {
		task = ""
	}
	return hashOf(principal.Identity(p), p.PrincipalType(), slices.Compact(scopes), task)
}

// UserKeyOf returns the key of the user of p, whatever client, scopes or
// claims it comes in with: a hash of the user and the organization.
// [principal.Identity] also has the client and the name before resolution.
//
// Errors are those of [IdentityOf].
func UserKeyOf(p principal.Principal) (string, error) {
	if err := checkPrincipal(p); err != nil {
		return "", err
	}
	return UserKey(p.User, p.OrgID())
}

// UserKey is [UserKeyOf] for a caller that has no principal of that user, such as an
// erasure of the person. user is the resolved user, and orgID is empty for one
// without an organization. The key goes to [proposals.Upkeep.PurgeProposer].
func UserKey(user, orgID string) (string, error) {
	if user == "" || user == principal.Unknown {
		return "", ErrNoPrincipal
	}
	if !utf8.ValidString(user) || !utf8.ValidString(orgID) {
		return "", errName
	}
	return hashOf("user", user, orgID)
}

func hashOf(parts ...any) (string, error) {
	raw, err := json.Marshal(parts)
	if err != nil {
		return "", fmt.Errorf("proposer: identity: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func checkPrincipal(p principal.Principal) error {
	if p.IsZero() || p.User == "" || p.User == principal.Unknown {
		return ErrNoPrincipal
	}
	for _, text := range append(p.Scopes(), p.User, p.Tool, p.RawUser, p.OrgID(), p.PrincipalType()) {
		if !utf8.ValidString(text) {
			return errName
		}
	}
	return nil
}

// ScheduleSource returns the source label of a scheduled task. It refuses a
// name that does not fit, because a cut name could be that of another task.
func ScheduleSource(task string) (string, error) {
	source := proposals.SchedulePrefix + task
	if task == "" {
		return "", errors.New("proposer: a scheduled task that proposes needs a name")
	}
	if err := proposals.CheckText("the task name", source, proposals.MaxLabelRunes); err != nil {
		return "", fmt.Errorf("proposer: a task that proposes has a name of at most %d characters "+
			"and no control characters: %w", proposals.MaxLabelRunes-utf8.RuneCountInString(proposals.SchedulePrefix), err)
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
	userKey, err := UserKeyOf(p)
	if err != nil {
		return proposals.Proposer{}, err
	}
	return proposals.Proposer{
		Identity: identity,
		UserKey:  userKey,
		User:     cleanText(p.User, proposals.MaxLabelRunes),
		Tool:     cleanText(p.Tool, proposals.MaxLabelRunes),
	}, nil
}
