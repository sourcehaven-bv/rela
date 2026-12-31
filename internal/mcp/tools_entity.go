// coverage-ignore: MCP tool handlers - tested via integration tests
package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

func (s *Server) handleListEntities(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	typeArg := args.GetString("type", "")
	filterExpr := strings.TrimSpace(args.GetString("filter", ""))
	limit := limitArg(args, defaultListLimit)
	offset := max(args.GetInt("offset", 0), 0)

	d := snap.deps
	ctx, world, refused := selectWorld(ctx, d, args)
	if refused != nil {
		return refused, nil
	}
	types := snap.handlers.types
	entityType := ""
	if typeArg != "" {
		resolved, _, err := types.resolveEntityType(typeArg)
		if err != nil {
			return toolErrorResult(ctx, err), nil
		}
		entityType = resolved
	}

	var prog *predicate.Program
	if filterExpr != "" {
		if entityType == "" {
			return errorResult("filter requires type"), nil
		}
		if d.Reads.Related.Conditions == nil {
			return errorResult(fmt.Sprintf("%v: this server cannot answer filters", errUnsupportedFilter)), nil
		}
		compiled, err := compileListFilter(d.Meta, entityType, filterExpr)
		if err != nil {
			return toolErrorResult(ctx, err), nil
		}
		prog = compiled
		// current_user binds to the caller.
		stamped, err := d.Reads.Related.Conditions.StampQueryIdentity(ctx)
		if err != nil {
			return toolErrorResult(ctx, err), nil
		}
		ctx = stamped
	}

	page := listPage{faces: store.InWorld(world), offset: offset, limit: limit}
	var (
		rows  []*entity.Entity
		total int
		err   error
	)
	if entityType == "" {
		rows, total, err = page.everyType(ctx, d)
	} else {
		rows, total, err = page.ofType(ctx, d, entityType, prog)
	}
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	summaries := make([]entitySummary, len(rows))
	for i, e := range rows {
		summaries[i] = convertStoreEntitySummary(ctx, d.Meta, e)
	}
	text, err := marshalJSON(struct {
		Total    int             `json:"total"`
		HasMore  bool            `json:"has_more"`
		Entities []entitySummary `json:"entities"`
	}{total, offset+len(summaries) < total, summaries})
	if err != nil { // coverage-ignore: defensive: summaries are string-only DTOs; json.Marshal cannot fail.
		return toolErrorResult(ctx, err), nil
	}
	return textResult(text), nil
}

// listPage is the page list_entities serves: rows offset to offset+limit of
// the readable rows at faces, in id order.
type listPage struct {
	faces         store.FaceSelection
	offset, limit int
}

// ofType reads the page of entityType and its gated total (TKT-D9UO9Y4).
// The store pages and counts, with or without a filter. A filter lowers
// exactly ([ConditionLowerer]): its comparisons as Props, its traversals as
// Traversals, which the reader gates (TKT-Z099FGY), and an `or`, a `not` or
// a nested condition as Where (TKT-8HY05WB). The reader answers a comparison
// on a property the caller cannot see on every row as Go would on the
// redacted row (TKT-9BKVQ9I). A filter that does not lower is refused with
// [errUnsupportedFilter], and one the reader cannot answer for the caller
// with [errFilterNotAnswerable]; nothing reads the whole type to answer it.
func (p listPage) ofType(
	ctx context.Context, d Deps, entityType string, prog *predicate.Program,
) ([]*entity.Entity, int, error) {
	q := visibility.PageQuery{Type: entityType, Faces: p.faces, Limit: p.limit, Offset: p.offset}
	if prog != nil {
		if d.Reads.Related.Conditions == nil { // handleListEntities refuses first; this guards a direct caller
			return nil, 0, fmt.Errorf("%w: this server cannot answer filters", errUnsupportedFilter)
		}
		filter, err := d.Reads.Related.Conditions.Lower(ctx, prog, entityType)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %w", errUnsupportedFilter, err)
		}
		q.Props, q.Traversals, q.Where = filter.Props, filter.Traversals, filter.Where
	}
	page, err := d.Reads.Store.ListEntityPage(ctx, q)
	if errors.Is(err, visibility.ErrPropsNotPushable) {
		return nil, 0, fmt.Errorf("%w: %w", errFilterNotAnswerable, err)
	}
	if err != nil {
		return nil, 0, err
	}
	return page.Rows, page.Total, nil
}

// errUnsupportedFilter reports a list_entities filter the store cannot
// answer. Its text names the shapes it can, so the caller can rewrite the
// filter; the reason after it names the part that does not lower.
var errUnsupportedFilter = errors.New("unsupported filter (supported: ==, ~=, <, <=, >, >= between " +
	"a string, enum or integer property and a value; a value in a list of strings; related(...); " +
	"current_user comparisons; and, or, not)")

// errFilterNotAnswerable reports a filter of a supported shape that the
// store cannot answer for this caller: most often a comparison on a field
// the caller's `visible:` grants show on some rows only, under a condition
// the store cannot apply. The reason after it says which.
var errFilterNotAnswerable = errors.New("filter cannot be answered for you")

// everyType reads the page over every type of the schema. Each type
// contributes its first offset+limit rows and its gated total, so the cost
// grows with the number of types and with offset+limit, not with the store.
// Rows of a type the schema does not declare are not listed.
func (p listPage) everyType(ctx context.Context, d Deps) ([]*entity.Entity, int, error) {
	var rows []*entity.Entity
	total := 0
	upTo := min(p.offset, math.MaxInt-p.limit) + p.limit // offset+limit, saturated
	for _, name := range slices.Sorted(maps.Keys(d.Meta.Entities)) {
		page, err := d.Reads.Store.ListEntityPage(ctx, visibility.PageQuery{
			Type: name, Faces: p.faces, Limit: upTo,
		})
		if err != nil {
			return nil, 0, err
		}
		rows = append(rows, page.Rows...)
		total += page.Total
	}
	slices.SortFunc(rows, compareEntityKey)
	return applyPagination(rows, p.offset, p.limit), total, nil
}

// compareEntityKey orders rows by id, then face, byte-wise: the order the
// store pages in.
func compareEntityKey(a, b *entity.Entity) int {
	return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Face, b.Face))
}

// compileListFilter compiles a list_entities filter expression against
// entityType, with current_user bound to the identity the
// [ConditionLowerer] stamps.
func compileListFilter(meta *metamodel.Metamodel, entityType, expr string) (*predicate.Program, error) {
	prog, err := predicatefns.NewEvaluator(meta).CompileWithCurrentUser(entityType, expr)
	if err != nil {
		return nil, refusef("invalid filter: %w", err)
	}
	// Compile accepts any constraint name; without this check a constraint on
	// a property the far type lacks matches nothing instead of failing.
	if err := predicatefns.ValidateTraversals(meta, entityType, prog); err != nil {
		return nil, refusef("invalid filter: %w", err)
	}
	return prog, nil
}

func (s *Server) handleShowEntity(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	id, err := args.RequireString("id")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	id = trimID(id)

	d := snap.deps
	ctx, world, refused := selectWorld(ctx, d, args)
	if refused != nil {
		return refused, nil
	}
	e, getErr := d.Reads.Store.Resolve(ctx, id)
	if getErr != nil {
		return entityReadFailed("entity", id, getErr), nil
	}

	view := entityView{relations: true, content: args.GetBool("content", true)}
	ej := buildEntityJSON(ctx, e, d.Reads.Store, d.Meta, view)
	ej.Properties = withRollups(ctx, d, e, world)
	ej.OtherFaces = otherFaces(ctx, d.Reads.Store, d.Meta, e)
	if mErr := addMentionedBy(ctx, d.Reads.Store, d.Meta, &ej); mErr != nil {
		return toolErrorResult(ctx, fmt.Errorf("read backlinks of %s: %w", e.ID, mErr)), nil
	}
	ej.Lease = entityLease(ctx, d.Leases, e.ID)
	text, err := marshalJSON(ej)
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	return textResult(text), nil
}

// showMentionLimit caps the backlinks show_entity lists.
const showMentionLimit = 50

// addMentionedBy fills ej's backlinks: the first page of entities whose body
// mentions it, through the caller's gated reader.
func addMentionedBy(ctx context.Context, st GraphReader, meta *metamodel.Metamodel, ej *entityJSON) error {
	page, err := st.MentionedBy(ctx, ej.ID, "", showMentionLimit)
	if errors.Is(err, visibility.ErrMentionsUnsupported) { // coverage-ignore: every store backend keeps the index
		return nil
	}
	if err != nil {
		return err
	}
	for _, h := range page.Items {
		src := &entity.Entity{ID: h.ID, Type: h.Type, Face: h.Face, Properties: h.Properties}
		ej.MentionedBy = append(ej.MentionedBy, convertStoreEntitySummary(ctx, meta, src))
	}
	ej.MentionedByTruncated = page.Next != "" || page.Truncated
	return nil
}

func (s *Server) handleSearchEntities(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	query, err := args.RequireString("query")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	entityType := args.GetString("type", "")
	limit := limitArg(args, defaultSearchLimit)

	d := snap.deps
	ctx, world, refused := selectWorld(ctx, d, args)
	if refused != nil {
		return refused, nil
	}
	q := search.Query{Text: query, Limit: limit, World: world}
	if entityType != "" {
		resolved, _, resolveErr := snap.handlers.types.resolveEntityType(entityType)
		if resolveErr != nil {
			return toolErrorResult(ctx, resolveErr), nil
		}
		q.Types = []string{resolved}
	}

	var hits []search.Hit
	for hit, searchErr := range d.Reads.Searcher.Search(ctx, q) {
		if searchErr != nil {
			return toolErrorResult(ctx, fmt.Errorf("search failed: %w", searchErr)), nil
		}
		hits = append(hits, hit)
	}
	summaries, err := hydrateHits(ctx, d.Reads.Store, d.Meta, hits)
	if err != nil {
		return toolErrorResult(ctx, fmt.Errorf("search failed: %w", err)), nil
	}

	text, err := marshalJSON(summaries)
	if err != nil { // coverage-ignore: defensive: summaries are string-only DTOs; json.Marshal cannot fail.
		return toolErrorResult(ctx, err), nil
	}
	return textResult(text), nil
}

// hydrateHits builds the search summaries from the store, in hit order. The
// hits are read in ONE query over every face, because a faced type has no
// default row and a per-hit GetEntity would miss it. A hit the store does not
// return is dropped. The title comes from the stored entity, which the gated
// store has redacted, and not from the index, which holds the raw value.
func hydrateHits(
	ctx context.Context, st GraphReader, meta *metamodel.Metamodel, hits []search.Hit,
) ([]entitySummary, error) {
	summaries := make([]entitySummary, 0, len(hits))
	if len(hits) == 0 {
		return summaries, nil
	}
	ids := make([]string, 0, len(hits))
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	found := make(map[entity.Ref]*entity.Entity, len(hits))
	for e, err := range st.ListEntities(ctx, store.EntityQuery{IDs: ids, Faces: store.AllFaces()}) {
		if err != nil {
			return nil, err
		}
		if e != nil {
			found[e.Ref()] = e
		}
	}
	for _, h := range hits {
		e, ok := found[entity.Ref{ID: h.ID, Face: h.Face}]
		if !ok {
			continue
		}
		summaries = append(summaries, convertStoreEntitySummary(ctx, meta, e))
	}
	return summaries, nil
}

func (s *Server) handleCreateEntity(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	typeName, err := args.RequireString("type")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	content := args.GetString("content", "")
	customID := args.GetString("id", "")
	face := entity.Face(args.GetString("face", ""))

	// Resolve type
	resolvedType, _, resolveErr := snap.handlers.types.resolveEntityType(typeName)
	if resolveErr != nil {
		return toolErrorResult(ctx, resolveErr), nil
	}

	// Parse properties from the request
	properties := extractProperties(request)

	// Validate property names early for better error messages
	if errResult := snap.handlers.types.validatePropertyNames(resolvedType, properties); errResult != nil {
		return errResult, nil
	}

	result, createErr := snap.deps.Writes.EntityManager.CreateEntity(ctx,
		&entity.Entity{
			Type:       resolvedType,
			Properties: properties,
			Content:    content,
		},
		entity.CreateOptions{ID: customID, Face: face},
	)
	if createErr != nil {
		return toolErrorResult(ctx, createErr), nil
	}
	created := result.Entity

	d := snap.deps
	e, _ := d.Reads.Store.Resolve(ctx, created.Ref().String())
	if e == nil {
		// Fallback: return minimal info
		return textResult(prefixWarnings(result.Warnings) + typeNotice(d.Meta, resolvedType) +
			fmt.Sprintf("Created %s %s", resolvedType, created.ID)), nil
	}

	// The caller just wrote the body; echoing it back only costs context.
	text, err := convertStoreEntity(ctx, e, d.Reads.Store, d.Meta, entityView{})
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	body := fmt.Sprintf("Created %s %s\n\n%s", resolvedType, created.ID, text)
	return textResult(prefixWarnings(result.Warnings) + typeNotice(d.Meta, resolvedType) + body), nil
}

func (s *Server) handleUpdateEntity(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	id, err := args.RequireString("id")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	id = trimID(id)

	d := snap.deps
	st := d.Reads.Store
	target, targetErr := st.WriteTarget(ctx, id)
	if amb, ok := errors.AsType[*visibility.AmbiguousAddressError](targetErr); ok {
		return toolErrorResult(ctx, amb), nil
	}
	if targetErr != nil {
		return errorResult("entity not found: " + id), nil
	}
	e, getErr := st.Resolve(ctx, target.String())
	if getErr != nil {
		return entityReadFailed("entity", id, getErr), nil
	}

	properties := extractPropertiesAllowNil(request)
	content := args.GetString("content", "")
	var rows map[string][]entity.RowOp
	if raw, ok := args.GetArguments()["rows"]; ok && raw != nil {
		var rowsErr error
		if rows, rowsErr = rowOpsArg(raw); rowsErr != nil {
			return toolErrorResult(ctx, fmt.Errorf("rows: %w", rowsErr)), nil
		}
	}

	if len(properties) == 0 && content == "" && len(rows) == 0 {
		return errorResult("no updates specified"), nil
	}

	// Validate property names early for better error messages
	if errResult := snap.handlers.types.validatePropertyNames(e.Type, properties); errResult != nil {
		return errResult, nil
	}

	// Translate the wire shape into a targeted patch: MCP's in-band nil
	// sentinel means "delete", anything else upserts. Everything not named
	// is preserved by PatchEntity, so this tool can no longer clobber a
	// property it did not mention (TKT-80EWGM).
	patch := entity.Patch{Properties: make(map[string]any, len(properties)), Rows: rows}
	for k, v := range properties {
		if v == nil {
			patch.MetaUnset = append(patch.MetaUnset, k)
			continue
		}
		patch.Properties[k] = v
	}
	// Deletion order does not affect the result, but a stable slice keeps
	// audit summaries and test expectations deterministic.
	slices.Sort(patch.MetaUnset)
	// Deliberately NOT a pointer-to-"": MCP has no sentinel for "clear the
	// body", and inventing one here would silently change the tool's
	// contract. An empty content string means "leave the body alone", as
	// the `content == ""` guard above already implies.
	if content != "" {
		patch.Content = &content
	}

	updateResult, updateErr := snap.deps.Writes.EntityManager.PatchEntity(ctx, target.String(), patch)
	if errors.Is(updateErr, entitymanager.ErrRowOp) {
		return errorResult("rows: " + updateErr.Error() + "; nothing was written"), nil
	}
	if updateErr != nil {
		return toolErrorResult(ctx, updateErr), nil
	}

	// Re-read the face that was written, by its explicit address.
	updated, _ := st.Resolve(ctx, e.Ref().String())
	if updated == nil {
		return textResult(prefixWarnings(updateResult.Warnings) + typeNotice(snap.deps.Meta, e.Type) + "Updated " + id), nil
	}

	// Relations are unchanged by an update and the body was just written by
	// the caller, so only the properties are echoed back.
	text, convertErr := convertStoreEntity(ctx, updated, st, d.Meta, entityView{})
	if convertErr != nil {
		return toolErrorResult(ctx, convertErr), nil
	}
	body := fmt.Sprintf("Updated %s\n\n%s", id, text)
	return textResult(prefixWarnings(updateResult.Warnings) + typeNotice(snap.deps.Meta, e.Type) + body), nil
}

// typeNotice formats the schema's `notice:` for typeName as a section of a
// write result, after any warnings so a result still starts with
// `WARNINGS (` when there are some. An agent that skipped the schema tool
// learns of the notice on its first write. Empty when the type has none.
//
//	NOTICE: <text>
//	---
func typeNotice(meta *metamodel.Metamodel, typeName string) string {
	notice := noticeOf(meta, typeName)
	if notice == "" {
		return ""
	}
	return "NOTICE: " + notice + "\n---\n"
}

// noticeOf is the schema's `notice:` for typeName, or empty.
func noticeOf(meta *metamodel.Metamodel, typeName string) string {
	if def, ok := meta.GetEntityDef(typeName); ok {
		return def.Notice
	}
	return ""
}

// prefixWarnings formats DEC-HWZHA soft-validation warnings as a
// leading section in MCP tool result text. Returns the empty string
// when there are no warnings (caller concatenates unconditionally).
//
// Format:
//
//	WARNINGS (n):
//	  <code>: <detail> (<path>)
//	  ...
//	---
//
// AI agents reading the tool result can detect warnings by checking
// for the literal "WARNINGS (" prefix without parsing the body. The
// tool's registered description documents this convention.
func prefixWarnings(warnings []entity.Warning) string {
	if len(warnings) == 0 {
		return ""
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "WARNINGS (%d):\n", len(warnings))
	for _, w := range warnings {
		fmt.Fprintf(&sb, "  %s: %s (%s)\n", w.Code, w.Detail, w.Path)
	}
	sb.WriteString("---\n")
	return sb.String()
}

func (s *Server) handleDeleteEntity(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	id, err := args.RequireString("id")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	id = trimID(id)
	cascade := args.GetBool("cascade", false)

	// The id resolves as every write does: a bare id deletes a faceless
	// entity and names the faces of a faced one; `ID@face` deletes that face
	// and the edges tailed at it (BUG-J3PBFN).
	st := snap.deps.Reads.Store
	ref, targetErr := st.WriteTarget(ctx, id)
	if amb, ok := errors.AsType[*visibility.AmbiguousAddressError](targetErr); ok {
		return toolErrorResult(ctx, amb), nil
	}
	if targetErr != nil {
		return errorResult("entity not found: " + id), nil
	}

	// Every count reported here is of the relations the caller can see. The
	// manager's own counts include edges to hidden entities, so reporting
	// them would disclose how many hidden neighbors the entity has.
	//
	// cascade guards every delete that removes the entity: the family, or
	// its last face (RR-2466U1). The edges tailed at a face that is not the
	// last are that face's content, so such a delete always takes them,
	// including any to a target the caller cannot see (the manager
	// authorizes each). "Last" is judged on the faces the caller can read,
	// so a hidden sibling only makes the check stricter, never an oracle;
	// the manager applies the same rule to the stored family.
	wholeEntity := wholeEntityDelete(ctx, st, ref)
	visible := visibleDeleteScopeCount(ctx, st, ref, wholeEntity)
	if !cascade && wholeEntity && visible > 0 {
		return errorResult(
			fmt.Sprintf("entity %s has %d relation(s); set cascade=true to delete them too", id, visible)), nil
	}

	// Counted before the delete, which takes the owned entities along.
	owned := 0
	if wholeEntity {
		owned = visibleOwnedCount(ctx, st, snap.deps.Meta, ref.ID)
	}

	var delErr error
	if ref.Face.IsImplicit() {
		_, delErr = snap.deps.Writes.EntityManager.DeleteEntity(ctx, ref.ID, cascade)
	} else {
		_, delErr = snap.deps.Writes.EntityManager.DeleteEntityFace(ctx, ref.ID, ref.Face, cascade)
	}
	if delErr != nil {
		return writeErrorResult(ctx, delErr), nil
	}

	msg := "Deleted " + id
	if owned > 0 {
		msg += fmt.Sprintf(", the %d entit(ies) it owns", owned)
	}
	if (cascade || !wholeEntity) && visible > 0 {
		msg += fmt.Sprintf(" and %d relation(s)", visible)
	}
	return textResult(msg), nil
}

func (s *Server) handleRenameEntity(
	ctx context.Context, request *mcpgo.CallToolRequest,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	args := newToolRequest(request)
	oldID, err := args.RequireString("id")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	oldID = trimID(oldID)
	if refused := wholeEntityRef(oldID); refused != nil {
		return refused, nil
	}

	newID, err := args.RequireString("new_id")
	if err != nil {
		return toolErrorResult(ctx, err), nil
	}
	newID = trimID(newID)

	dryRun := args.GetBool("dry_run", false)

	// Gate the source id first: the write path answers "forbidden" for an
	// entity that exists but is hidden, which would confirm it exists.
	if !readable(ctx, snap.deps.Reads.Store, oldID) {
		return errorResult("entity not found: " + oldID), nil
	}

	// Pause watcher during rename
	snap.deps.Watcher.Pause()
	defer snap.deps.Watcher.Resume()

	result, renameErr := snap.deps.Writes.EntityManager.RenameEntity(
		ctx, oldID, newID, entity.RenameOptions{DryRun: dryRun})
	if renameErr != nil {
		return writeErrorResult(ctx, renameErr), nil
	}

	verb := "Renamed"
	if dryRun {
		verb = "Dry run — would rename"
	}
	return textResult(
		fmt.Sprintf("%s: %s → %s (%d relations updated)", verb, result.OldID, result.NewID, result.RelationsUpdated)), nil
}

// writeErrorResult is the error result of a refused delete or rename. A
// channel guard refusal is a conflict, the MCP form of the 409 the HTTP API
// returns, and says which channel type to resolve; every other error is
// passed through as text.
func writeErrorResult(ctx context.Context, err error) *mcpgo.CallToolResult {
	if blocked, ok := errors.AsType[*entitymanager.AnchorBlockedError](err); ok {
		return errorResult(fmt.Sprintf("conflict: a %s channel is attached to this entity, and its type "+
			"sets on_entity_delete: block; close or remove the channel first", blocked.ChannelType))
	}
	if errors.Is(err, entitymanager.ErrConcurrentChange) {
		return errorResult("conflict: the entity changed while the request ran; nothing was written, retry: " +
			err.Error())
	}
	return toolErrorResult(ctx, err)
}

// visibleRelationCount counts id's relations through st. On the gated store
// that is the edges whose both endpoints the caller may read. A read error
// ends the count early: the number is informational, and the write that
// follows reports its own errors.
func visibleRelationCount(ctx context.Context, st GraphReader, id string) int {
	n := 0
	for _, err := range st.ListRelations(ctx, store.RelationQuery{EntityID: id, Direction: store.DirectionBoth}) {
		if err != nil {
			break
		}
		n++
	}
	return n
}

// wholeEntityDelete reports whether a delete of ref removes the entity: a
// bare id always does, a face does when it is the only face the caller can
// read.
func wholeEntityDelete(ctx context.Context, st GraphReader, ref entity.Ref) bool {
	if ref.Face.IsImplicit() {
		return true
	}
	fam, found, err := st.Family(ctx, ref.ID)
	return err != nil || !found || len(fam.Faces) <= 1
}

// visibleDeleteScopeCount counts the visible edges a delete of ref removes:
// every incident edge when the entity goes, the outgoing edges tailed at the
// face otherwise.
func visibleDeleteScopeCount(ctx context.Context, st GraphReader, ref entity.Ref, wholeEntity bool) int {
	if wholeEntity {
		return visibleRelationCount(ctx, st, ref.ID)
	}
	face := ref.Face
	n := 0
	q := store.RelationQuery{EntityID: ref.ID, Direction: store.DirectionOutgoing, FromFace: &face}
	for _, err := range st.ListRelations(ctx, q) {
		if err != nil {
			break
		}
		n++
	}
	return n
}

// visibleOwnedCount counts the entities id owns through an `owning:`
// relation (TKT-QO14GB) that the caller can see.
func visibleOwnedCount(ctx context.Context, st GraphReader, meta *metamodel.Metamodel, id string) int {
	n := 0
	q := store.RelationQuery{EntityID: id, Direction: store.DirectionOutgoing}
	for r, err := range st.ListRelations(ctx, q) {
		if err != nil {
			break
		}
		if metamodel.IsOwning(meta, r.Type) {
			n++
		}
	}
	return n
}

// rowOpsArg decodes update_entity's `rows` argument, given as an object or
// as a JSON string like `properties`.
func rowOpsArg(raw any) (map[string][]entity.RowOp, error) {
	data, isStr := raw.(string)
	if !isStr {
		b, err := json.Marshal(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", entity.ErrRowOpsShape, err)
		}
		data = string(b)
	}
	return entity.DecodeRowOpsJSON([]byte(data))
}
