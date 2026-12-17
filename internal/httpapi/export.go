package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/transform"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// exportHandler owns the view-export routes (transform list, entity export, list
// export) and their markdown-rendering helpers. Extracted from App (keeps App
// under its plimsoll method cap); constructed once in NewApp with closures over
// the App collaborators it needs. The ACL-coupled reads flow through the same
// seams the rest of httpapi uses (reader / visibleReader / gateReadOr /
// scopedSortedEntities), so export can never widen past an authorized view.
type exportHandler struct {
	meta            func() *metamodel.Metamodel
	cfg             func() *Config
	reader          entityReader
	documents       *documentService
	scopedEntities  func(ctx context.Context, typeName string, query map[string][]string) ([]*entityPkg.Entity, error)
	findListForType func(entityType string) string

	// viewCondition resolves a list's compiled `condition:`, so an export
	// renders the rows that list SHOWS.
	//
	// Injected rather than reached through App for the same reason
	// scopedEntities is. It is a SEPARATE step from scopedEntities because the
	// condition is applied above it (in listPageIn), so an export that only
	// called the shared read path emitted rows the list excludes.
	//
	// It returns nil when the list declares no condition. It returns
	// errViewConditionNotCompiled when the list declares one that has no
	// compiled matcher, including when no compiler is wired; the export then
	// fails. A nil seam applies no condition; only tests leave it nil.
	viewCondition func(listID string) (ViewConditionMatcher, error)

	// store answers a condition's `related(...)`, under the request's gate.
	store store.GraphQueryer

	// stampQueryIdentity stamps the query identity a `current_user` condition
	// needs. Separate from viewCondition because the two seams answer
	// different questions (which expression, and who is asking), and the
	// identity is request-scoped rather than list-scoped.
	//
	// Nil skips the binding, which only matters for a condition that names
	// current_user — such a condition then errors rather than matching
	// everything, which is the safe direction.
	stampQueryIdentity func(ctx context.Context, typeName string, query map[string][]string) (context.Context, error)

	// redactForCondition strips the properties this principal may not see,
	// so a `condition:` cannot decide row membership from a hidden value.
	// Same seam and same reason as the list path — see applyViewCondition.
	redactForCondition func(ctx context.Context, e *entityPkg.Entity) *entityPkg.Entity

	// visReader is the row-gating + field-redacting read seam (DEC-ZBI39P):
	// list-export rows go through Filter, and entity export through resolver,
	// which is built from the same gate and redactor and owns the stored-type
	// check (RR-SRZK6X). The entity's neighbors are resolved through it too,
	// so each is redacted exactly once, in one primed batch. A hidden field
	// therefore never reaches the markdown handed to a transform.
	visReader visibility.Reader
	resolver  addressResolver
	// redactor is the same field-verdict source, exposed for the list
	// export, which redacts raw neighbor rows itself.
	redactor visibility.FieldRedactor

	// visibleReader remains for the batched neighbor-ID gate
	// (visibleRelationIDs) shared with the serializer paths.
	visibleReader visibleReader

	// loadBodies fills the bodies of already-gated rows, in place. The list
	// read path is content-free (rowcontent.go), which is right for the
	// built-in column table — it renders properties — but WRONG for an
	// `export_render:` script, which reaches `row.content` and would
	// otherwise render every body as the empty string. That failure is
	// silent: the export succeeds and the bodies are simply absent.
	//
	// A seam rather than a store handle so the export handler keeps taking
	// only what it needs, and so the call site is one named thing a test can
	// assert on. Called on the OVERRIDE path only, and only after the ACL
	// scope, the field-redaction pass and the cap — so it loads at most
	// listExportCap bodies, for rows that already survived every gate.
	loadBodies func(ctx context.Context, rows []*entityPkg.Entity) error

	// engine is the SHARED transform engine. Sharing is load-bearing, not an
	// optimisation: the engine owns the bounded worker pool that caps concurrent
	// converter processes, so a per-request engine would give every request its
	// own pool and bound nothing. The engine holds no registry — each request
	// passes the current one to Run — so a metamodel live-reload needs no
	// rebuild.
	engine *transform.Engine
	// projectRoot is the project directory transform read paths resolve
	// against.
	projectRoot func() string
}

// addressResolver is the single-entity read the export handler needs.
type addressResolver interface {
	Address(ctx context.Context, w visibility.World, entityType, addr string) (visibility.Resolved, bool, error)
	ResolveIDsErr(ctx context.Context, w visibility.World, ids []string) (map[string]store.EntityHeader, error)
}

// newExportHandler builds the export handler with closures over the App
// collaborators it needs. Called from both NewApp and the test app builder so
// the wiring lives in one place.
func newExportHandler(app *App) (*exportHandler, error) {
	redactor := appRedactor(app)
	visReader, err := visibility.NewPolicyReader(ctxRowGate{}, redactor, app.store,
		familiesOption(app))
	if err != nil {
		return nil, fmt.Errorf("dataentry: newExportHandler: %w", err)
	}
	return &exportHandler{
		meta:          app.Meta,
		cfg:           func() *Config { return app.State().Cfg },
		reader:        app.reader,
		visibleReader: app.visibleReader,
		loadBodies: func(ctx context.Context, rows []*entityPkg.Entity) error {
			return loadRowContent(ctx, app.Services().Store, rows)
		},
		visReader:      visReader,
		resolver:       visReader.Resolver(),
		redactor:       redactor,
		documents:      app.documents,
		scopedEntities: app.lists.scopedSortedEntities,
		viewCondition: func(listID string) (ViewConditionMatcher, error) {
			return viewCondition(app.viewConditions, app.State(), viewKindList, listID)
		},
		store: app.store,
		stampQueryIdentity: func(
			ctx context.Context, typeName string, query map[string][]string,
		) (context.Context, error) {
			name, err := queryScopeParam(query)
			if err != nil {
				return ctx, err
			}
			scope, err := viewQueryScope(app.queryScopes, app.Cfg(), app.Meta(), typeName, name)
			if err != nil {
				return ctx, err
			}
			return bindQueryIdentity(ctx, scope)
		},
		redactForCondition: func(ctx context.Context, e *entityPkg.Entity) *entityPkg.Entity {
			return redactedForSuggestion(ctx, app.affordances, e)
		},
		findListForType: func(entityType string) string {
			s := app.State()
			for _, tree := range dataentryconfig.NavigationTrees(s.Cfg) {
				if list := findListByEntityType(s, tree.Entries, entityType); list != "" {
					return list
				}
			}
			return ""
		},
		engine:      transform.NewEngine(),
		projectRoot: app.ProjectRoot,
	}, nil
}

// transformInfo is the wire shape for GET /api/v1/_transforms: the export
// formats a client can offer, derived from the metamodel `transforms:` registry
// (markdown-input transforms only).
type transformInfo struct {
	Name     string `json:"name"`
	Produces string `json:"produces"`
}

// probeTransforms checks, at startup, that every registered transform's command
// binary is resolvable on PATH, warning (never failing) for any that are
// missing — so an operator learns a typo or an uninstalled converter at boot
// rather than on the first export. Mirrors probeAttachmentCommands.
func (h *exportHandler) probeTransforms() {
	for name, perr := range h.engine.Probe(transform.RegistryFromMetamodel(h.meta())) {
		if perr != nil {
			slog.Warn("transforms: configured command not found", "transform", name, "err", perr)
		}
	}
}

// handleV1Transforms serves GET /api/v1/_transforms — the list of registered
// export formats. It is public metadata (which formats exist), carries no
// entity data, and drives the SPA "Export as" menu.
//
//archplan:auth=required reason="transform names"
func (h *exportHandler) handleV1Transforms(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	reg := transform.RegistryFromMetamodel(h.meta())
	list := make([]transformInfo, 0, len(reg))
	for _, nd := range reg.FromMarkdown() {
		list = append(list, transformInfo{Name: nd.Name, Produces: nd.Def.Produces})
	}
	writeV1JSON(w, http.StatusOK, list)
}

// handleV1ExportEntity serves GET /api/v1/{plural}/{id}/_export?transform=<name>.
//
// It is a READ affordance downstream of the same ACL gate as the entity view:
// the entity is resolved via the visibility resolver (404 on deny,
// indistinguishable from a real miss), then rendered to markdown and converted
// by the named transform. A request may only choose a registered transform name
// — never a command, flag, or path. The response is hardened like an attachment
// download (nosniff + sandbox CSP + no-store + sanitized filename) because a
// transform emits attacker-influenceable bytes (a PDF/DOCX built from user
// content).
//
//archplan:auth=authz
func (h *exportHandler) handleV1ExportEntity(w http.ResponseWriter, r *http.Request, typeName, entityID string) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	ctx := r.Context()

	name, reg, ok := h.resolveTransform(w, r)
	if !ok {
		return
	}

	res, found, err := h.resolver.Address(ctx, worldFromContext(ctx).visibility(), typeName, entityID)
	if err != nil {
		writeGateError(w, r, err)
		return
	}
	if !found {
		writeV1Error(w, r, http.StatusNotFound, "not_found", entityNotFoundTitle, "")
		return
	}
	entity := res.Entity
	entityID = entityPkg.FormatStateRef(entity.ID, entity.Face)

	renderer, ok := h.exportRenderer(w, r, typeName, entityID, entity)
	if !ok {
		return
	}

	h.convertAndWrite(w, r, reg, name, renderer, entityID, "entity", entityID)
}

// resolveTransform parses ?transform=<name> and validates it against the
// current registry, writing the 400/404 response itself on failure. The
// returned registry is the one the name was validated against; pass it to the
// engine so validation and execution cannot see different registries.
func (h *exportHandler) resolveTransform(
	w http.ResponseWriter, r *http.Request,
) (name string, reg transform.Registry, ok bool) {
	name = r.URL.Query().Get("transform")
	if name == "" {
		writeV1Error(w, r, http.StatusBadRequest, "missing_transform",
			"A transform is required", "pass ?transform=<name>")
		return "", nil, false
	}
	reg = transform.RegistryFromMetamodel(h.meta())
	if _, exists := reg[name]; !exists {
		writeV1Error(w, r, http.StatusNotFound, "unknown_transform",
			"Unknown transform", "no such export format is configured")
		return "", nil, false
	}
	return name, reg, true
}

// convertAndWrite runs renderer through the shared engine and writes the
// hardened download response. Any failure maps to a logged 500: a transform
// failure (missing binary, non-zero exit, timeout) is a server/config problem,
// not caller input — don't leak the command line. logAttrs adds handler-specific
// log context ("entity", id / "type", name).
func (h *exportHandler) convertAndWrite(
	w http.ResponseWriter, r *http.Request,
	reg transform.Registry, name string, renderer transform.Renderer, baseName string,
	logAttrs ...any,
) {
	res, err := h.engine.Run(r.Context(), h.projectRoot(), reg, name, renderer)
	if err != nil {
		slog.Warn("dataentry: transform export failed",
			append([]any{"err", err, "transform", name}, logAttrs...)...)
		writeV1Error(w, r, http.StatusInternalServerError, "export_failed",
			"Export failed", "check server logs")
		return
	}
	writeExportResponse(w, res, exportFilename(baseName, res.Produces))
}

// exportRenderer selects the renderer for an entity export: the type's
// `export_render:` Lua script when configured, otherwise
// [transform.EntityRenderer].
//
// The caller has already passed the ACL read gate, and the script is a fixed
// config value rather than request input, so the override runs only for a
// face the caller may read. On failure it writes the response and returns
// ok=false.
func (h *exportHandler) exportRenderer(
	w http.ResponseWriter, r *http.Request, typeName, entityID string, entity *entityPkg.Entity,
) (transform.Renderer, bool) {
	script := h.exportRenderScriptFor(typeName)
	if script == "" {
		groups, err := h.entityRelationGroups(r.Context(), entity)
		if err != nil {
			writeGateError(w, r, err)
			return nil, false
		}
		return transform.EntityRenderer{Entity: entity, Meta: h.meta(), Relations: groups}, true
	}

	if !isSafeStateRefSegment(entityID) {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_entity", "Invalid entity id", "")
		return nil, false
	}

	renderCfg := documentRenderConfig{ConfigID: "export:" + typeName, Script: script}
	return transform.RendererFunc(func(ctx context.Context) ([]byte, error) {
		md, err := h.documents.RenderMarkdown(ctx, entityID, renderCfg)
		if err != nil {
			return nil, err
		}
		return []byte(md), nil
	}), true
}

// exportRenderScriptFor returns the configured per-type export render override
// script (the entity type's view.ExportRender), or "" when the type uses the
// built-in renderer.
func (h *exportHandler) exportRenderScriptFor(typeName string) string {
	if v, ok := findViewByEntityType(h.cfg().Views, typeName); ok {
		return v.ExportRender
	}
	return ""
}

// writeExportResponse writes converted bytes as a hardened forced download
// (the shared header block attachment downloads use), plus no-store because the
// bytes are per-request and may embed user data.
func writeExportResponse(w http.ResponseWriter, res transform.Result, filename string) {
	setHardenedDownloadHeaders(w.Header(), res.Produces, filename)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(res.Data); err != nil {
		slog.Warn("dataentry: streaming export failed", "err", err)
	}
}

// exportFilename builds a download name from the (sanitized-downstream) entity
// id and an extension inferred from the produced content-type. Falls back to a
// bare id when no extension is known.
func exportFilename(entityID, produces string) string {
	if exts, err := mime.ExtensionsByType(produces); err == nil && len(exts) > 0 {
		return entityID + exts[0]
	}
	return entityID
}

// entityRelationGroups resolves an entity's outgoing and incoming relations into
// display groups (relation label + VISIBLE neighbor titles) for the entity
// renderer. Each neighbor is read once, in the request's world, through the
// row and face gates, so its title is the face the page would show and a
// neighbor the caller may not read, or the world excludes, is not listed. The
// title is derived after redaction. Grouped by relation display label, in
// label order.
func (h *exportHandler) entityRelationGroups(
	ctx context.Context, e *entityPkg.Entity,
) ([]transform.RelationGroup, error) {
	meta := h.meta()
	outgoing := edgesOwnedBy(meta, h.reader.outgoingRelations(ctx, e.ID), e.Face)
	incoming := incomingOwnedAtZero(meta, h.reader.incomingRelations(ctx, e.ID), e)

	rows, err := h.resolver.ResolveIDsErr(ctx, worldFromContext(ctx).visibility(),
		neighborIDsOf(outgoing, incoming))
	if err != nil {
		return nil, err
	}

	byLabel := map[string][]string{}
	addNeighbor := func(label, neighborID string) {
		row, ok := rows[neighborID]
		if !ok {
			return
		}
		title := transform.DisplayTitle(meta, &entityPkg.Entity{ID: row.ID, Type: row.Type, Properties: row.Properties})
		byLabel[label] = append(byLabel[label], title)
	}

	for _, rel := range outgoing {
		addNeighbor(relationDisplayLabel(meta, rel.Type, false), rel.To)
	}
	for _, rel := range incoming {
		addNeighbor(relationDisplayLabel(meta, rel.Type, true), rel.From)
	}

	labels := make([]string, 0, len(byLabel))
	for l := range byLabel {
		labels = append(labels, l)
	}
	slices.Sort(labels)

	groups := make([]transform.RelationGroup, 0, len(labels))
	for _, l := range labels {
		groups = append(groups, transform.RelationGroup{Label: l, Neighbors: byLabel[l]})
	}
	return groups, nil
}

// relationDisplayLabel returns a human label for a relation type in the given
// direction: the relation's Label (outgoing) or its inverse label (incoming),
// falling back to the raw type / inverse key.
func relationDisplayLabel(meta *metamodel.Metamodel, relType string, incoming bool) string {
	def, ok := meta.GetRelationDef(relType)
	if !ok {
		return relType
	}
	if incoming {
		if def.Inverse != nil && def.Inverse.Label != "" {
			return def.Inverse.Label
		}
		return inverseRelationKey(relType, *def)
	}
	if def.Label != "" {
		return def.Label
	}
	return relType
}
