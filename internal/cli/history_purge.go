package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/scheduler"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// HistoryPurgeCmd HARD-DELETES entity version snapshot rows for compliance
// redaction (TKT-BW6UUL) — the deliberate, audited, IRREVERSIBLE exception to
// append-only history. Operator-only: the trust boundary is shell +
// RELA_DATABASE_URL access (same as `rela db migrate` / `rela restore`), NOT an
// ACL permission — the CLI applies no per-invocation ACL. pgstore-build only.
//
// Safety: **dry-run is the DEFAULT**; nothing is deleted without --commit. A
// --commit requires typing the entity id to confirm (or --yes for scripts).
// Purge REFUSES when the live row still holds the content (the sweep would
// re-capture it) unless --force-live, and REFUSES a rename row (purging it would
// orphan lineage). Every purge is audited (op=purge-version) with the required
// --reason; the purged content is never logged.
type HistoryPurgeCmd struct {
	ID          string `arg:"" help:"Entity ID whose version history to purge."`
	Vseq        int64  `help:"Purge the single version row with this vseq (see 'rela history <id>')." default:"0"`
	ContentHash string `help:"Purge every version row in the lineage with this content hash (erase a value everywhere)." default:""`
	All         bool   `help:"Purge the entity's entire (fenced) version history."`
	Reason      string `help:"Required: operator justification, recorded in the audit trail. Do NOT put the secret being purged here (it is logged in cleartext)." default:""`
	Commit      bool   `help:"Actually delete. Without this, the command is a dry-run that only shows what WOULD be purged."`
	Yes         bool   `help:"Skip the type-the-id confirmation (for scripts). Requires --commit."`
	ForceLive   bool   `help:"Purge even though a live row still holds the content; writes a tombstone so the sweep won't re-capture it. Redact the live value first when possible."`
	ForceTags   bool   `help:"Purge rows that a version tag points at, deleting those tags too. Without it a tagged row refuses the purge."`
}

// Run dispatches `rela history-purge <id> ...`. A committed purge also drops
// the entity's superseded entries from every remote's conflict list
// ([purgeRemoteCopies]) and erases the proposals on it ([purgeProposals]),
// whether or not the backend keeps versions. The proposals are erased also when no
// version matches, so a purge that failed on them can be run again.
func (c *HistoryPurgeCmd) Run(ctx context.Context, svc *writeServices, ws scheduler.WorkspaceProvider) error {
	if err := validatePurgeFlags(c.Reason, c.Vseq, c.ContentHash, c.All); err != nil {
		return err
	}
	if svc.Versions == nil {
		out.WriteMessage("The active storage backend does not support version purge " +
			"(history purge needs the PostgreSQL or SQLite build).")
		return c.purgeWithoutVersions(ctx, svc, ws)
	}
	var purger store.VersionPurger = svc.Versions
	// ONE face's lineage: --all erases that face's history and no other.
	ref, err := historyAddress(ctx, svc.Store, svc.Meta, svc.Versions, c.ID)
	if err != nil {
		return err
	}
	target := ref.String()
	p := principal.From(ctx)
	req := store.VersionPurgeRequest{
		Ref:           ref,
		Selector:      store.PurgeSelector{Vseq: c.Vseq, ContentHash: c.ContentHash, All: c.All},
		Reason:        c.Reason,
		ForceLive:     c.ForceLive,
		ForceTags:     c.ForceTags,
		PrincipalUser: p.User,
		PrincipalTool: p.Tool,
	}

	// Always preview first (DryRun), so the operator sees exactly what will die
	// and any refusal BEFORE anything is deleted — even with --commit.
	preview := req
	preview.DryRun = true
	res, err := purger.PurgeVersions(ctx, preview)
	if err != nil {
		return fmt.Errorf("purge history for %q: %w", target, err)
	}
	force := purgeForce{live: c.ForceLive, tags: c.ForceTags}
	refused := reportPurgePreview(res, target, !c.Commit, force)
	if refused && len(res.Targets) > 0 {
		return nil
	}
	held, err := reportProposals(ctx, svc.Proposals, ref)
	if err != nil {
		return err
	}
	if !c.Commit || refused && held == 0 {
		return nil
	}
	if !c.Yes && !confirmPurge(target) {
		out.WriteMessage("Cancelled")
		return nil
	}
	if len(res.Targets) > 0 {
		if err := purgeEntityVersions(ctx, svc, ws, purger, req); err != nil {
			return err
		}
	}
	return purgeProposals(ctx, svc.Proposals, ref, c.Reason)
}

// purgeWithoutVersions is the purge on a backend that keeps no versions: only the
// copies outside the graph can hold old content there. An id without a face is the
// whole entity to the proposals.
func (c *HistoryPurgeCmd) purgeWithoutVersions(
	ctx context.Context, svc *writeServices, ws scheduler.WorkspaceProvider,
) error {
	address, err := entity.ParseAddress(c.ID)
	if err != nil {
		return fmt.Errorf("purge history for %q: %w", c.ID, err)
	}
	ref, named := address.Named()
	if !named {
		ref = entity.Ref{ID: address.ID(), Face: entity.ImplicitFace}
	}
	if _, err := reportProposals(ctx, svc.Proposals, ref); err != nil {
		return err
	}
	if !c.Commit || !c.Yes && !confirmPurge(c.ID) {
		return nil
	}
	purgeRemoteCopies(ctx, ws, ref.ID)
	return purgeProposals(ctx, svc.Proposals, ref, c.Reason)
}

// purgeEntityVersions does the real, destructive purge that the operator
// confirmed, with the copies in remote conflicts and in pending jobs.
func purgeEntityVersions(
	ctx context.Context, svc *writeServices, ws scheduler.WorkspaceProvider, purger store.VersionPurger,
	req store.VersionPurgeRequest,
) error {
	ref, target := req.Ref, req.Ref.String()
	p := principal.From(ctx)
	final, err := purger.PurgeVersions(ctx, req)
	if err != nil {
		return fmt.Errorf("purge history for %q: %w", target, err)
	}
	if err := commitRefused(final, target); err != nil {
		return err
	}
	auditPurge(ctx, svc.Audit, p, audit.Subject{Kind: "entity", ID: ref.ID}, ref.Face, final, req.Reason)
	out.WriteSuccess("Purged %d version row(s) for %s. This is irreversible.", final.Purged, target)
	purgeAuditValues(ctx, svc.AuditLog, ref, req.Selector.All)
	purgeRemoteCopies(ctx, ws, ref.ID)
	// Pending `on.deleted` jobs hold the entity's last state too; erasing
	// their keys makes it unreadable (TKT-RJS3KKJ). The version purge stands
	// if this fails, so it is reported, not returned.
	if svc.State != nil && final.Purged > 0 {
		// An unreadable flows.yaml still erases the keys already written. The
		// guard against a job queued during the purge then fails closed: it
		// writes a new generation as if an `on.deleted` trigger existed.
		rules, rErr := appbuild.LoadTriggers(ctx, svc.Config, svc.Meta)
		if rErr != nil {
			out.WriteWarning("Could not read the flows.yaml triggers: %v", rErr)
		}
		guard := rErr != nil || appbuild.HasDeletedTriggers(rules)
		if err := appbuild.PurgeDeletedJobStates(ctx, svc.State, guard, ref.ID); err != nil {
			out.WriteWarning("Could not erase the deleted state of pending automation jobs for %s: %v", ref.ID, err)
		}
	}
	if final.TombstoneWritten {
		out.WriteInfo("Wrote a purge tombstone (a live row still held the content); the sweep will not re-capture it.")
	}
	return nil
}

// purgeAuditValues erases, with --all, the property values the audit log
// kept for ref's change list (TKT-60J7BMC); the records stay. A failure is
// reported, not returned: the version purge stands, and the command can be
// run again.
func purgeAuditValues(ctx context.Context, log auditLog, ref entity.Ref, all bool) {
	if !all || log == nil {
		return
	}
	n, err := log.PurgeValues(ctx, ref.ID, ref.Face.String())
	if err != nil {
		out.WriteWarning("Could not erase the change-log values of %s: %v", ref.String(), err)
		return
	}
	out.WriteInfo("Erased the change-log values of %d audit record(s).", n)
}

// purgeRemoteCopies drops the superseded entries of entity id, with the
// losing local values they keep, from every remote's conflict list. A
// remote that fails is reported, not returned: the version purge stands,
// and the command can be run again.
func purgeRemoteCopies(ctx context.Context, ws scheduler.WorkspaceProvider, id string) {
	if ws == nil {
		return
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	n, err := scheduler.PurgeRemoteSuperseded(ctx, ws, id, logger)
	if n > 0 {
		out.WriteSuccess("Dropped %d superseded remote conflict entries for %s.", n, id)
	}
	if err != nil {
		out.WriteWarning("Could not drop the superseded remote conflict entries for %s; run the purge again: %v",
			id, err)
	}
}

// RelationHistoryPurgeCmd is the relation analog.
type RelationHistoryPurgeCmd struct {
	From         string `arg:"" help:"Source entity address (the relation's 'from'): ID, or ID@face for a faced tail."`
	Type         string `arg:"" help:"Relation type."`
	To           string `arg:"" help:"Target entity ID (the relation's 'to')."`
	Vseq         int64  `help:"Purge the single version row with this vseq." default:"0"`
	ContentHash  string `help:"Purge every version row in the lineage with this content hash." default:""`
	All          bool   `help:"Purge the relation's entire (fenced) version history."`
	Lifetime     int    `help:"Select which lifetime of a deleted-and-recreated key to purge (1 = newest; see 'relation-history --list-lifetimes')." default:"0"`
	AllLifetimes bool   `help:"Purge EVERY lifetime of a reused key (complete erasure). Mutually exclusive with --lifetime."`
	Reason       string `help:"Required: operator justification (logged cleartext — not the secret)." default:""`
	Commit       bool   `help:"Actually delete. Without this, a dry-run showing what WOULD be purged."`
	Yes          bool   `help:"Skip the confirmation (scripts). Requires --commit."`
	ForceLive    bool   `help:"Purge even though the live relation still holds the content (writes a tombstone)."`
}

// Run dispatches `rela relation-history-purge <from> <type> <to> ...`.
func (c *RelationHistoryPurgeCmd) Run(ctx context.Context, svc *writeServices) error {
	if err := validatePurgeFlags(c.Reason, c.Vseq, c.ContentHash, c.All); err != nil {
		return err
	}
	if svc.Versions == nil {
		out.WriteMessage("The active storage backend does not support relation version purge " +
			"(history purge needs the PostgreSQL or SQLite build).")
		return c.purgeWithoutVersions(ctx, svc)
	}
	var purger store.RelationVersionPurger = svc.Versions
	if c.Lifetime != 0 && c.AllLifetimes {
		return errors.New("--lifetime and --all-lifetimes are mutually exclusive")
	}
	from, fromFace, err := parseRelationFrom(c.From)
	if err != nil {
		return err
	}
	p := principal.From(ctx)
	key := fmt.Sprintf("%s--%s--%s", c.From, c.Type, c.To)

	// The tail face is part of the key: the purge reaches this tail's
	// lineages only, never a sibling tail's (BUG-4SYAA6).
	recordID, err := resolveLifetimeRecordID(
		ctx, svc.Versions, from, fromFace, c.Type, c.To, c.Lifetime)
	if err != nil {
		return err
	}
	req := store.RelationVersionPurgeRequest{
		Key:           entity.RelationKey{From: from, FromFace: fromFace, Type: c.Type, To: c.To},
		Selector:      store.PurgeSelector{Vseq: c.Vseq, ContentHash: c.ContentHash, All: c.All},
		RecordID:      recordID,
		AllLifetimes:  c.AllLifetimes,
		Reason:        c.Reason,
		ForceLive:     c.ForceLive,
		PrincipalUser: p.User,
		PrincipalTool: p.Tool,
	}

	preview := req
	preview.DryRun = true
	res, err := purger.PurgeRelationVersions(ctx, preview)
	if err != nil {
		return fmt.Errorf("purge relation history for %s: %w", key, err)
	}
	if res.MultiLifetimeRefused {
		out.WriteMessage("Refused: %s has %d lifetimes (a deleted-and-recreated key). "+
			"Purging without a selector would erase only the newest and leave older lifetimes' "+
			"content behind. Choose one with --lifetime K (see 'relation-history %s %s %s "+
			"--list-lifetimes'), or --all-lifetimes to erase every lifetime.",
			key, res.LifetimeCount, c.From, c.Type, c.To)
		return nil
	}
	refused := reportPurgePreview(res, key, !c.Commit, purgeForce{live: c.ForceLive})
	if refused && len(res.Targets) > 0 {
		return nil
	}
	if !c.Commit {
		noteRelationProposals(svc.Proposals)
		return nil
	}
	if refused && svc.Proposals == nil {
		return nil
	}
	if !c.Yes && !confirmPurge(key) {
		out.WriteMessage("Cancelled")
		return nil
	}
	if err := purgeRelationProposals(ctx, svc.Proposals, req.Key, c.Reason); err != nil {
		return err
	}
	if len(res.Targets) == 0 {
		return nil
	}
	return purgeRelationVersions(ctx, svc, purger, req, key)
}

// purgeWithoutVersions is the purge on a backend that keeps no versions.
func (c *RelationHistoryPurgeCmd) purgeWithoutVersions(ctx context.Context, svc *writeServices) error {
	if svc.Proposals == nil {
		return nil
	}
	from, fromFace, err := parseRelationFrom(c.From)
	if err != nil {
		return err
	}
	if !c.Commit {
		noteRelationProposals(svc.Proposals)
		return nil
	}
	if !c.Yes && !confirmPurge(fmt.Sprintf("%s--%s--%s", c.From, c.Type, c.To)) {
		return nil
	}
	return purgeRelationProposals(ctx, svc.Proposals,
		entity.RelationKey{From: from, FromFace: fromFace, Type: c.Type, To: c.To}, c.Reason)
}

// purgeRelationVersions does the real, destructive purge that the operator
// confirmed.
func purgeRelationVersions(
	ctx context.Context, svc *writeServices, purger store.RelationVersionPurger,
	req store.RelationVersionPurgeRequest, key string,
) error {
	p := principal.From(ctx)
	final, err := purger.PurgeRelationVersions(ctx, req)
	if err != nil {
		return fmt.Errorf("purge relation history for %s: %w", key, err)
	}
	if err := commitRefused(final, key); err != nil {
		return err
	}
	auditPurge(ctx, svc.Audit, p, audit.Subject{
		Kind: "relation", RelationType: req.Key.Type, FromID: req.Key.From, ToID: req.Key.To,
	}, req.Key.FromFace, final, req.Reason)
	out.WriteSuccess("Purged %d version row(s) for %s. This is irreversible.", final.Purged, key)
	if final.TombstoneWritten {
		out.WriteInfo("Wrote a purge tombstone (a live relation still held the content); the sweep will not re-capture it.")
	}
	return nil
}

// --- shared helpers ---

func validatePurgeFlags(reason string, vseq int64, hash string, all bool) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("--reason is required (recorded in the audit trail; do not include the secret)")
	}
	n := 0
	if vseq != 0 {
		n++
	}
	if hash != "" {
		n++
	}
	if all {
		n++
	}
	if n != 1 {
		return errors.New("specify exactly one of --vseq, --content-hash, or --all")
	}
	return nil
}

// purgeForce is the operator's --force-* overrides of a purge refusal.
type purgeForce struct{ live, tags bool }

// reportPurgePreview prints the resolved targets of a dry-run preview and any
// refusal the real purge would hit. Returns true if the purge is REFUSED
// (rename row present, live row without --force-live, or a tagged row without
// --force-tags) so the caller stops. In dry-run mode it always prints the
// preview and the caller returns without deleting.
//
// res always comes from a dry run, which reports a live row and tags whether
// or not the request forces past them, so the overrides are checked here.
func reportPurgePreview(res *store.PurgeResult, target string, dryRun bool, force purgeForce) (refused bool) {
	if len(res.Targets) == 0 {
		out.WriteMessage("Nothing to purge for %s (no matching version rows).", target)
		return true
	}
	if dryRun {
		out.WriteInfo("DRY RUN — would purge %d version row(s) for %s:", len(res.Targets), target)
	}
	for _, t := range res.Targets {
		line := fmt.Sprintf("  vseq %d  %s  %s", t.Vseq, t.Op, t.CreatedAt.Format("2006-01-02 15:04:05"))
		if t.IsRename {
			line += "  [RENAME — refused: purging it would orphan lineage]"
		}
		out.WriteInfo("%s", line)
	}
	if res.RenameInTargets {
		out.WriteMessage("Refused: the target set contains a rename row. " +
			"Purging a rename row orphans lineage; select non-rename rows (by --vseq or --content-hash).")
		return true
	}
	reportTaggedTargets(res.TaggedTargets)
	if len(res.TaggedTargets) > 0 && !force.tags {
		if !dryRun {
			out.WriteMessage("Refused: a version tag points at a target row. Move or delete the tag " +
				"first ('rela history-tag --delete'), or pass --force-tags to delete it with the row.")
			return true
		}
		out.WriteInfo("NOTE: a version tag points at a target row. A --commit will REFUSE " +
			"unless you also pass --force-tags (which deletes the tag with the row).")
	}
	if res.LiveRowExists && !force.live && !dryRun {
		// --commit without --force-live: the store would refuse and delete
		// nothing.
		out.WriteMessage("Refused: the live entity/relation still holds this content — the sweep would " +
			"re-capture it. Redact the live value (or delete it) first, or pass --force-live.")
		return true
	}
	if res.LiveRowExists && !force.live && dryRun {
		out.WriteInfo("NOTE: a live row still holds this content. A --commit will REFUSE " +
			"unless you also pass --force-live (which writes a sweep-suppressing tombstone).")
	}
	return false
}

// commitRefused returns an error when the committing purge deleted nothing
// although it resolved targets. The preview passing does not guarantee the
// commit runs: a tag or a live row can appear between the two calls, and the
// store then refuses under its lock. Such a purge is not audited, because
// nothing was purged.
func commitRefused(res *store.PurgeResult, target string) error {
	if res.Refusal != "" {
		return fmt.Errorf("purge of %s refused: %s; nothing was deleted", target, res.Refusal)
	}
	if res.Purged == 0 && len(res.Targets) > 0 {
		return fmt.Errorf("purge of %s deleted none of its %d target row(s)", target, len(res.Targets))
	}
	return nil
}

// reportTaggedTargets lists the version tags that point at purge targets.
func reportTaggedTargets(tags []store.PurgeTag) {
	for _, t := range tags {
		out.WriteInfo("  vseq %d  tagged %q", t.Vseq, t.Name)
	}
}

func confirmPurge(target string) bool {
	fmt.Printf("This IRREVERSIBLY deletes version history for %s.\nType the id/key to confirm: ", target)
	reader := bufio.NewReader(os.Stdin)
	response, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	return strings.TrimSpace(response) == target
}

// auditPurge records the forensic purge event through the audit sink. It records
// identity + count + reason + the vseqs/hash targeted — NEVER the purged content.
// face is the purged lineage's face (for a relation, its source face); the
// audit subject has no face field, so a non-zero one is named in the summary.
func auditPurge(
	ctx context.Context, sink audit.Audit, p principal.Principal, subj audit.Subject, face entity.Face,
	res *store.PurgeResult, reason string,
) {
	// Summarize the targeted vseqs compactly (count + range), not an enumeration.
	summary := fmt.Sprintf("purged=%d reason=%q", res.Purged, reason)
	if !face.IsImplicit() {
		summary += fmt.Sprintf(" face=%q", face)
	}
	if len(res.Targets) > 0 {
		summary += fmt.Sprintf(" vseq_range=[%d,%d]",
			res.Targets[0].Vseq, res.Targets[len(res.Targets)-1].Vseq)
	}
	if res.TombstoneWritten {
		summary += " tombstone=true"
	}
	if res.Purged > 0 && len(res.TaggedTargets) > 0 {
		summary += fmt.Sprintf(" tags_deleted=%d", len(res.TaggedTargets))
	}
	sink.Record(audit.Record{
		Time:       time.Now().UTC(),
		Op:         audit.OpPurgeVersion,
		Subject:    &subj,
		Principal:  p,
		AssertedBy: audit.AssertedByFrom(ctx),
		Summary:    summary,
	})
}
