package appbuild

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/audit"
)

// jobProposal is the proposal a background job records for a save made under
// ctx. Who edited the proposed value or resolved a conflict is left out: that says something about
// the saved change, not about what the job writes.
func jobProposal(ctx context.Context) audit.Proposal {
	p := audit.ProposalFrom(ctx)
	p.EditedBy, p.ResolvedBy = "", ""
	return p
}

// encodeProposal returns p as JSON for a job payload, or "" when there is
// none.
func encodeProposal(p audit.Proposal) string {
	if p.IsZero() {
		return ""
	}
	raw, err := json.Marshal(p)
	if err != nil { // coverage-ignore: a struct of strings always marshals
		return ""
	}
	return string(raw)
}

// decodeProposal reads [encodeProposal]. A value it cannot read is logged and
// gives no proposal: the job still runs, and nobody is named by mistake.
func decodeProposal(s string) audit.Proposal {
	if s == "" {
		return audit.Proposal{}
	}
	var p audit.Proposal
	if err := json.Unmarshal([]byte(s), &p); err != nil {
		slog.Warn("automation job: proposal not readable", "error", err)
		return audit.Proposal{}
	}
	return p
}

// formatToken builds a trigger token: `<nonce>.<changeset>/<hops>`. It holds
// the changeset id and not the proposer, because nothing ever deletes a
// token. The id stands before the only slash, so an older binary still reads
// the hop count.
func formatToken(nonce, changeset string, hops int) []byte {
	return fmt.Appendf(nil, "%s.%s/%d", nonce, base64.RawURLEncoding.EncodeToString([]byte(changeset)), hops)
}

// tokenChangeset returns the changeset of the save that wrote token, or ""
// for a direct save and for a save by a binary that does not record it.
func tokenChangeset(token string) string {
	head, _, _ := strings.Cut(token, "/")
	_, encoded, _ := strings.Cut(head, ".")
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		slog.Warn("automation job: changeset of a trigger not readable", "error", err)
		return ""
	}
	return string(raw)
}

// proposalOfRun returns the proposal that a run handling token records. The
// payload p comes from the save that queued the job; token may come from a
// later one. When they differ, the run names the later save's changeset
// alone, and the records of that changeset name its proposer.
func proposalOfRun(p audit.Proposal, token string) audit.Proposal {
	if token == "" {
		return p
	}
	if changeset := tokenChangeset(token); changeset != p.Changeset {
		return audit.Proposal{Changeset: changeset}
	}
	return p
}
