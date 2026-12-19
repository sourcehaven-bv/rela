package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// schemaHandler owns the configuration endpoints: /_schema, /_schema/...,
// /_config, the OpenAPI spec and /_templates/{type}. Everything it serves is
// operator-authored configuration, which is not a secret (root AGENTS.md), so
// none of it is filtered per principal. Extracted from App to take that
// cluster off the god-object.
//
// The collaborators are closures over App rather than captured values: tests
// and the wiring setters reassign App.store, App.gitOps, App.channels,
// App.versions, App.collab, App.palette and App.assets after construction,
// and a captured copy would go stale (the gitHandler idiom).
type schemaHandler struct {
	// schema is the reloadable snapshot. Each request takes it once.
	schema func() *Schema
	// store is the store the app was wired with; it fixes the advertised
	// capabilities (TKT-ZMPDZ3R).
	store func() store.Store
	// gitEnabled reports whether git operations are configured.
	gitEnabled func() bool
	// flowsEnabled reports whether the flows routes are served.
	flowsEnabled func() bool
	// channels describes the channel routes for /_schema/channels.
	channels func() channelDescriber
	// historyEnabled reports whether content versioning is wired.
	historyEnabled func() bool
	// collab is the co-editing relay; nil when co-editing is not served.
	collab func() *collabHandler
	// palette resolves the served palette.
	palette func() *paletteService
	// assets reads the project's apps/ directory.
	assets func() ProjectAssets
	// templater loads the entity templates for /_templates. Nil in tests
	// that never serve that route.
	templater templating.Templater
	// viewConditions compiles the lists' `condition:`, so a list's refresh
	// types cover the roll-ups its condition reads. Nil in tests that do
	// not wire one; such a list's condition then adds no roll-up.
	viewConditions func() ViewConditionFunc
}

// newSchemaHandler wires the handler to app's live collaborators.
func newSchemaHandler(app *App, templater templating.Templater) *schemaHandler {
	return &schemaHandler{
		schema:         app.State,
		store:          func() store.Store { return app.store },
		gitEnabled:     func() bool { return app.gitOps != nil },
		flowsEnabled:   func() bool { return app.flows != nil },
		channels:       func() channelDescriber { return app.channels.describer() },
		historyEnabled: func() bool { return app.versions != nil },
		collab:         func() *collabHandler { return app.collab },
		palette:        func() *paletteService { return app.palette },
		assets:         func() ProjectAssets { return app.assets },
		templater:      templater,
		viewConditions: func() ViewConditionFunc { return app.viewConditions },
	}
}

// scanAppsOrLog scans the project's apps/ directory, logging (not failing) on
// error so a transient scan problem degrades to "no apps" rather than breaking
// the whole config response.
func (h *schemaHandler) scanAppsOrLog(ctx context.Context) []appInfo {
	apps, err := scanApps(ctx, h.assets())
	if err != nil {
		slog.Warn("scanning apps directory failed", "error", err)
		return nil
	}
	return apps
}

//archplan:auth=required reason="metamodel; config is not a secret"
func (h *schemaHandler) handleV1Schema(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}

	s := h.schema()
	st := h.store()
	schema := v1.Schema{
		Entities:   make(map[string]v1.EntityType),
		Relations:  make(map[string]v1.RelationType),
		Types:      make(map[string]v1.CustomType),
		Worlds:     schemaWorlds(r.Context(), s.Meta),
		WorldOrder: metamodel.WorldOrderOf(s.Meta),
		Capabilities: v1.Capabilities{
			AtomicBatch: store.TxRollsBack(st),
			AsOf:        store.SupportsReadInstant(st),
			Git:         h.gitEnabled(),
			Flows:       h.flowsEnabled(),
		},
	}

	for name, def := range s.Meta.Entities {
		schema.Entities[name] = toV1EntityType(s.Meta, name, def)
	}

	for name, def := range s.Meta.Relations {
		rt := v1.RelationType{
			Label:       def.Label,
			Description: def.Description,
			From:        def.From,
			To:          def.To,
			Symmetric:   def.Symmetric,
			Owning:      def.Owning,
			MinOutgoing: def.MinOutgoing,
			MaxOutgoing: def.MaxOutgoing,
			MinIncoming: def.MinIncoming,
			MaxIncoming: def.MaxIncoming,
		}
		if def.Inverse != nil && def.Inverse.ID != "" {
			rt.Inverse = &v1.InverseDef{ID: def.Inverse.ID, Label: def.Inverse.Label}
		}
		if def.Scope.IsContent() {
			rt.Scope = "content"
		}
		if def.Within != "" {
			rt.Within = def.Within
			rt.OnChange = string(def.OnChange)
			rt.ScopeOwners = make(map[string]string, len(def.To))
			for _, to := range def.To {
				if owner, ok := metamodel.ScopeOwner(s.Meta, name, to); ok {
					rt.ScopeOwners[to] = owner
				}
			}
		}
		if len(def.Properties) > 0 {
			rt.Properties = make(map[string]v1.PropertyDef, len(def.Properties))
			for propName, propDef := range def.Properties {
				rt.Properties[propName] = toV1PropertyDef(s.Meta, propDef)
			}
		}
		if def.OutgoingOrderProperty() != "" || def.IncomingOrderProperty() != "" {
			rt.Orderable = &v1.RelationOrderable{
				Outgoing: def.OutgoingOrderProperty() != "",
				Incoming: def.IncomingOrderProperty() != "",
			}
		}
		schema.Relations[name] = rt
	}

	for name, def := range s.Meta.Types {
		schema.Types[name] = toV1CustomType(def)
	}

	schema.Abstract = toV1AbstractTypes(s.Meta)

	writeV1JSON(w, http.StatusOK, schema)
}

//archplan:auth=required reason="metamodel; config is not a secret"
func (h *schemaHandler) handleV1SchemaRoutes(w http.ResponseWriter, r *http.Request) {
	s := h.schema()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/_schema/")

	switch {
	case path == "types":
		names := make([]string, 0, len(s.Meta.Entities))
		for name := range s.Meta.Entities {
			names = append(names, name)
		}
		slices.Sort(names)
		writeV1JSON(w, http.StatusOK, names)

	case strings.HasPrefix(path, "types/"):
		typeName := strings.TrimPrefix(path, "types/")
		def, ok := s.Meta.Entities[typeName]
		if !ok {
			detail := ""
			if err := metamodel.CheckConcreteType(s.Meta, typeName); err != nil {
				detail = err.Error()
			}
			writeV1Error(w, r, http.StatusNotFound, "not_found", "Entity type not found", detail)
			return
		}
		writeV1JSON(w, http.StatusOK, toV1EntityType(s.Meta, typeName, def))

	case path == "relations":
		writeV1JSON(w, http.StatusOK, s.Meta.Relations)

	case path == "channels":
		serveChannelSchema(w, r, h.channels())

	default:
		writeV1Error(w, r, http.StatusNotFound, "not_found", "Resource not found", "")
	}
}

// resolveFormRelations returns a copy of rels with server-derived defaults
// filled in, for the flat and wizard-step relation lists in configWire.
// An empty Widget becomes "cards" when the relation type has edge
// properties or content. An absent `direction:` is inferred from the
// metamodel here, not in the browser, because the SPA widgets test
// `direction === 'incoming'` literally. The ambiguous case is rejected by
// ValidateConfig at load.
func resolveFormRelations(
	s *Schema, entityType string, rels []dataentryconfig.FormRelation,
) []dataentryconfig.FormRelation {
	resolved := make([]dataentryconfig.FormRelation, len(rels))
	copy(resolved, rels)
	for i := range resolved {
		if resolved[i].Widget == "" {
			if def, ok := s.Meta.GetRelationDef(resolved[i].Relation); ok && def.HasAdvancedFeatures() {
				resolved[i].Widget = WidgetCards
			}
		}
		resolved[i].Direction = resolveConfigDirection(
			s, entityType, resolved[i].Relation, resolved[i].Direction)
	}
	return resolved
}

// resolveConfigDirection fills in an absent `direction:` from the metamodel,
// for any relation binding anchored to entityType.
//
// Unrelated to [resolveDirection], which maps a PATCH wire key to a canonical
// relation name; this one is about config bindings served to the SPA.
//
// Every SPA consumer of a direction tests the literal string (`direction ===
// 'incoming'` in RelationCards, RelationPicker, FilterBar, EntityList and
// KanbanView), so an inferred direction has to be materialized here or the
// browser silently falls back to outgoing. Validation rejects the ambiguous
// case at load, so only Resolved changes anything; everything else keeps the
// historical reading, which is also what the SPA would have assumed.
func resolveConfigDirection(
	s *Schema, entityType, relation string, dir dataentryconfig.Direction,
) dataentryconfig.Direction {
	if dir != "" || relation == "" {
		return dir
	}
	inferred, res := dataentryconfig.InferDirection(entityType, relation, s.Meta)
	switch res {
	case dataentryconfig.DirectionResolved:
		return inferred
	case dataentryconfig.DirectionAmbiguous:
		slog.Warn("relation binding direction is ambiguous but reached the config handler; serving outgoing",
			"entity_type", entityType, "relation", relation)
	case dataentryconfig.DirectionNoSide, dataentryconfig.DirectionUnknown:
	}
	return dataentryconfig.DirectionOutgoing
}

// resolveListDirections returns a copy of lists with relation-column and
// filter-control directions materialized, empty column labels filled from
// the schema (withSchemaLabels), and the refresh types of the roll-ups each
// list reads set ([listRollupReads]). Copy-on-serve, like
// resolveFormRelations: the in-memory config keeps what the operator wrote.
//
// Nil conditionReads: accepted; no list's condition then reads a roll-up.
func resolveListDirections(
	s *Schema, lists map[string]dataentryconfig.List, conditionReads func(listID string) map[string]bool,
) map[string]v1.List {
	var operator map[string]dataentryconfig.OperatorColor
	if s.Cfg != nil {
		operator = s.Cfg.OperatorColors()
	}
	out := make(map[string]v1.List, len(lists))
	for id, list := range lists {
		l := list
		l.GroupBy = dataentryconfig.ResolveListGroupClasses(l.GroupBy, operator)
		if len(l.Columns) > 0 {
			cols := make([]dataentryconfig.ListColumn, len(l.Columns))
			copy(cols, l.Columns)
			for i := range cols {
				cols[i].Direction = resolveConfigDirection(s, l.EntityType, cols[i].Relation, cols[i].Direction)
			}
			l.Columns = withSchemaLabels(s.Meta, l.RowTypes(), cols)
		}
		l.FilterControls = resolveFilterControlDirections(s, l.EntityType, l.FilterControls)
		out[id] = v1.List{List: l, RefreshTypes: listRefreshTypes(s, id, list, conditionReads)}
	}
	return out
}

// listRefreshTypes is the union over the list's row types of the types a
// change to which can change a roll-up the list reads, sorted.
func listRefreshTypes(
	s *Schema, id string, list dataentryconfig.List, conditionReads func(listID string) map[string]bool,
) []string {
	types := list.RowTypes()
	refresh := make([]string, 0, len(types))
	for _, t := range types {
		var cond map[string]bool
		if conditionReads != nil {
			condID := id
			if list.IsMultiType() {
				condID = dataentryconfig.ListConditionID(id, t)
			}
			cond = conditionReads(condID)
		}
		reads := listRollupReads(s.Meta, t, list, cond)
		refresh = append(refresh, s.rollups.ReadTypes(t, func(p string) bool { return reads[p] })...)
	}
	slices.Sort(refresh)
	return slices.Compact(refresh)
}

// listRollupReads is the set of roll-ups of rowType, one of l's row types,
// that l shows, sorts on or filters on, plus cond, the ones its condition
// reads. A roll-up the list does not read cannot change what it renders, so
// it adds no refresh.
func listRollupReads(
	meta *metamodel.Metamodel, rowType string, l dataentryconfig.List, cond map[string]bool,
) map[string]bool {
	if meta == nil {
		return cond
	}
	names := meta.RollupNames(rowType)
	reads := maps.Clone(cond)
	if reads == nil {
		reads = map[string]bool{}
	}
	mark := func(p string) {
		if slices.Contains(names, p) {
			reads[p] = true
		}
	}
	for _, c := range l.Columns {
		mark(c.Property)
	}
	for _, o := range l.Sort {
		mark(o.Property)
	}
	for _, f := range l.Filters {
		mark(f.Property)
	}
	for _, fc := range l.FilterControls {
		mark(fc.Property)
	}
	return reads
}

// listConditionReads returns, per list id, the roll-ups that list's
// condition reads, compiled once against s. Nil when no compiler is wired.
func (h *schemaHandler) listConditionReads(s *Schema) func(listID string) map[string]bool {
	if h.viewConditions == nil || h.viewConditions() == nil {
		return nil
	}
	lookup, _ := h.viewConditions()(s.Cfg, s.Meta)
	if lookup == nil {
		return nil
	}
	return func(listID string) map[string]bool {
		m, ok := lookup(viewKindList, listID)
		if !ok {
			return nil
		}
		return conditionRollups(s.Meta, m)
	}
}

// resolveFilterControlDirections materializes directions on a filter-control
// list. Shared by lists and kanbans, which carry the same control type.
func resolveFilterControlDirections(
	s *Schema, entityType string, controls []dataentryconfig.FilterControl,
) []dataentryconfig.FilterControl {
	if len(controls) == 0 {
		return controls
	}
	out := make([]dataentryconfig.FilterControl, len(controls))
	copy(out, controls)
	for i := range out {
		out[i].Direction = resolveConfigDirection(s, entityType, out[i].Relation, out[i].Direction)
	}
	return out
}

// resolveKanbanDirections returns a copy of kanbans with card-field and
// filter-control directions materialized, and each cell color's style class.
func resolveKanbanDirections(s *Schema, kanbans map[string]dataentryconfig.Kanban) map[string]dataentryconfig.Kanban {
	var operator map[string]dataentryconfig.OperatorColor
	if s.Cfg != nil {
		operator = s.Cfg.OperatorColors()
	}
	out := make(map[string]dataentryconfig.Kanban, len(kanbans))
	for id, kanban := range kanbans {
		k := kanban
		k.CellColors = dataentryconfig.ResolveKanbanCellClasses(k.CellColors, operator)
		if len(k.Card.Fields) > 0 {
			fields := make([]dataentryconfig.KanbanCardField, len(k.Card.Fields))
			copy(fields, k.Card.Fields)
			for i := range fields {
				fields[i].Direction = resolveConfigDirection(s, k.EntityType, fields[i].Relation, fields[i].Direction)
			}
			k.Card.Fields = fields
		}
		k.FilterControls = resolveFilterControlDirections(s, k.EntityType, k.FilterControls)
		out[id] = k
	}
	return out
}

// resolveCalendarDirections fills in each calendar's relation directions, the
// same treatment resolveKanbanDirections gives a board (TKT-QXY8CQ).
//
// Calendars need it for the same reason: an event chip's relation field is
// resolved client-side against the relation's inverse key, and an unresolved
// direction leaves the SPA computing the wrong key and rendering nothing. The
// per-source entity type is what a field resolves against, so a chip field is
// resolved once per source rather than once per calendar — a calendar may
// project several types, and a relation's direction is only meaningful
// relative to one of them.
func resolveCalendarDirections(
	s *Schema, calendars map[string]dataentryconfig.Calendar,
) map[string]dataentryconfig.Calendar {
	out := make(map[string]dataentryconfig.Calendar, len(calendars))
	for id, calendar := range calendars {
		c := calendar
		if len(c.Event.Fields) > 0 {
			fields := make([]dataentryconfig.KanbanCardField, len(c.Event.Fields))
			copy(fields, c.Event.Fields)
			for i := range fields {
				fields[i].Direction = resolveCalendarFieldDirection(s, c.Sources, fields[i])
			}
			c.Event = dataentryconfig.CalendarEvent{Fields: fields}
		}
		if len(c.Sources) > 0 && len(c.FilterControls) > 0 {
			c.FilterControls = resolveFilterControlDirections(s, c.Sources[0].EntityType, c.FilterControls)
		}
		out[id] = c
	}
	return out
}

// resolveCalendarFieldDirection resolves one chip field's direction against the
// calendar's sources, taking the first that yields a direction.
//
// Nil: an empty result is returned unchanged when no source declares the
// relation — the field simply renders nothing for those sources, which is the
// documented best-effort behavior for a heterogeneous calendar.
func resolveCalendarFieldDirection(
	s *Schema, sources []dataentryconfig.CalendarSource, field dataentryconfig.KanbanCardField,
) dataentryconfig.Direction {
	if field.Relation == "" {
		return field.Direction
	}
	for _, src := range sources {
		if d := resolveConfigDirection(s, src.EntityType, field.Relation, field.Direction); d != "" {
			return d
		}
	}
	return field.Direction
}

// aboutDescription is the deployment description shown by the SPA's global
// "About" help (TKT-DUQBD0). The app.yaml `app.description` wins when set
// (it is the UI-app-specific text); otherwise it falls back to the metamodel's
// top-level `description` (the schema-level prose added in TKT-0YBFT8). Empty
// when neither is set — the SPA hides the About button.
//
// This is a SEPARATE field from AppConfig.Description on the wire: that field is
// also rendered by SettingsView as a plain one-line value, and pushing the
// (possibly multi-paragraph markdown) metamodel description into it would
// regress that view. The About surface gets its own field, `about_description`.
func aboutDescription(s *Schema) string {
	if s.Cfg != nil && s.Cfg.App.Description != "" {
		return s.Cfg.App.Description
	}
	if s.Meta != nil {
		return s.Meta.Description
	}
	return ""
}

// configWire is the API part of `/api/v1/_config` for snapshot s. The UI
// serves the route and adds the keys it owns. See [uihost.Snapshot.APIConfig].
func (h *schemaHandler) configWire(r *http.Request, s *Schema) v1.Config {
	collab := h.collab()
	forms := make(map[string]dataentryconfig.Form, len(s.Cfg.Forms))
	for id, form := range s.Cfg.Forms {
		f := form
		f.Relations = resolveFormRelations(s, form.EntityType, f.Relations)
		if len(f.Steps) > 0 {
			steps := make([]dataentryconfig.FormStep, len(f.Steps))
			copy(steps, f.Steps)
			for i := range steps {
				steps[i].Relations = resolveFormRelations(s, form.EntityType, steps[i].Relations)
			}
			f.Steps = steps
		}
		forms[id] = f
	}

	return v1.Config{
		NextActionBands: s.Cfg.NextActionBands,
		Piles:           pilesWire(s.Cfg.Piles),
		RelationToggles: relationTogglesWire(s.Cfg.RelationToggles, s.Meta),
		App: v1.AppConfig{
			Name:              s.Cfg.App.Name,
			Description:       s.Cfg.App.Description,
			Language:          s.Cfg.App.Language,
			Languages:         s.Cfg.App.Languages,
			TimeZone:          s.Cfg.App.TimeZone,
			PlantUMLServerURL: s.Cfg.App.PlantUMLServerURL,
			DefaultWorld:      declaredDefaultWorld(s.Meta),
			WorldSwitcher:     worldSwitcherWire(s.Cfg.App.WorldSwitcher),
			HistoryEnabled:    h.historyEnabled(),
			CollabEnabled:     collab != nil,
			CollabEpoch:       collabEpoch(collab),
		},
		AboutDescription: aboutDescription(s),
		Styles:           s.StyleMap,
		Forms:            forms,
		Channels:         s.Cfg.Channels,
		Lists:            resolveListDirections(s, s.Cfg.Lists, h.listConditionReads(s)),
		Views:            s.Cfg.Views,
		EntityViews:      s.Cfg.EntityViews,
		Kanbans:          resolveKanbanDirections(s, s.Cfg.Kanbans),
		Calendars:        resolveCalendarDirections(s, s.Cfg.Calendars),
		Gantts:           s.Cfg.Gantts,
		Sankeys:          s.Cfg.Sankeys,
		Grids:            s.Cfg.Grids,
		Dashboard:        s.Cfg.Dashboard,
		Dashboards:       s.Cfg.Dashboards,
		Actions:          s.Cfg.Actions,
		Navigation:       s.Cfg.Navigation,
		Spaces:           s.Cfg.Spaces,
		PrimarySpace:     s.Cfg.PrimarySpace,
		Builtins:         s.Cfg.Builtins,
		Pages:            s.Cfg.Pages,
		Documents:        s.Cfg.Documents,
		Apps:             appsToV1(h.scanAppsOrLog(r.Context())),
		Palette:          h.palette().Resolved(),
	}
}

// handleV1Templates returns templates for an entity type.
// GET /api/v1/_templates/{entityType}
//
//archplan:auth=required
func (h *schemaHandler) handleV1Templates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/_templates/")
	entityType := strings.TrimSuffix(path, "/")

	if entityType == "" {
		writeV1Error(w, r, http.StatusBadRequest, "missing_entity_type", "Entity type is required", "")
		return
	}

	meta := h.schema().Meta
	if _, ok := meta.Entities[entityType]; !ok {
		writeV1Error(w, r, http.StatusNotFound, "entity_type_not_found",
			fmt.Sprintf("Entity type '%s' not found", entityType), "")
		return
	}

	templates, _ := templating.EntityTemplatesFor(r.Context(), h.templater, meta, entityType)
	result := make([]v1.Template, 0, len(templates))

	for _, t := range templates {
		relations := make([]v1.TemplateRelation, 0, len(t.Relations))
		for _, rel := range t.Relations {
			relations = append(relations, v1.TemplateRelation{
				Relation: rel.Type,
				Target:   rel.Target,
			})
		}
		result = append(result, v1.Template{
			Name:       t.Name,
			Properties: t.Properties,
			Content:    t.Content,
			Relations:  relations,
		})
	}

	writeV1JSON(w, http.StatusOK, result)
}

// --- OpenAPI Spec ---

// handleV1OpenAPI serves the OpenAPI 3.1 specification.
//
//archplan:auth=required reason="API description"
func (h *schemaHandler) handleV1OpenAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}

	data, err := h.schema().OpenAPIGen.GenerateJSON()
	if err != nil {
		writeInternalError(w, r, "generation_failed", "Failed to generate OpenAPI spec", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
