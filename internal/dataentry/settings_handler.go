package dataentry

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// appearanceAPI serves the settings, palette and theme routes over the
// App's shared look. It reads no entities: the settings page picks
// relation-default targets through the search endpoint (TKT-WJP6PBM).
type appearanceAPI struct {
	state func() *httpapi.Schema
	look  httpapi.AppearanceReads
	edit  httpapi.AppearanceWrites
}

// propertyValues returns the allowed values of a property: its own, else
// those of its custom type.
func propertyValues(prop metamodel.PropertyDef, meta *metamodel.Metamodel) []string {
	if len(prop.Values) > 0 {
		return prop.Values
	}
	if ct, ok := meta.Types[prop.Type]; ok {
		return ct.Values
	}
	return nil
}

// APISettingsData contains all data needed for the settings page.
type APISettingsData struct {
	UserDefaults  APIUserDefaults                `json:"userDefaults"`
	UserPalette   *dataentryconfig.PaletteConfig `json:"userPalette,omitempty"`
	AllProperties []APIPropertyDef               `json:"allProperties"`
	AllRelations  []APIRelationDef               `json:"allRelations"`
	EntityTypes   []string                       `json:"entityTypes"`
	// LogoURL is the cache-busted URL of the user-uploaded sidebar logo,
	// or nil when no logo is set. The SPA reads this on boot to render
	// the sidebar branding.
	LogoURL *string `json:"logoUrl,omitempty"`
}

// APIUserDefaults is the JSON representation of user defaults.
type APIUserDefaults struct {
	Defaults         map[string]string    `json:"defaults"`
	RelationDefaults map[string]string    `json:"relationDefaults"`
	Overrides        []APIDefaultOverride `json:"overrides"`
}

// APIDefaultOverride is the JSON representation of a default override.
type APIDefaultOverride struct {
	Types            []string          `json:"types"`
	Defaults         map[string]string `json:"defaults"`
	RelationDefaults map[string]string `json:"relationDefaults"`
}

// APIPropertyDef describes a property for the settings page.
type APIPropertyDef struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

// APIRelationDef describes a relation for the settings page.
//
// It carries the target types, not the targets: the page picks a default
// target through the search endpoint and reads the saved one by id, so a
// settings load reads no entity rows (TKT-WJP6PBM).
type APIRelationDef struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// TargetType is the first declared target type, kept for the label.
	TargetType string `json:"targetType"`
	// TargetTypes are all declared target types, which the picker searches.
	TargetTypes []string `json:"targetTypes"`
}

// handleAPISettingsCRUD routes /api/v1/_settings requests based on HTTP method.
func (h *appearanceAPI) handleAPISettingsCRUD(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.handleAPIGetSettings(w, r)
	case http.MethodPut, http.MethodPost:
		h.handleAPISaveSettings(w, r)
	default:
		httpapi.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleAPIGetSettings returns the settings data for the settings page. It
// reads no entities; see [APIRelationDef].
//
//nolint:gocognit // assembles the settings response from many independent optional sources; each block guards a distinct setting, with no shared structure to factor out.
func (h *appearanceAPI) handleAPIGetSettings(w http.ResponseWriter, _ *http.Request) {
	s := h.state()
	ud := h.look.UserDefaults()
	if ud == nil {
		ud = &dataentryconfig.UserDefaults{}
	}

	apiDefaults := APIUserDefaults{
		Defaults:         ud.Defaults,
		RelationDefaults: ud.RelationDefaults,
	}
	if apiDefaults.Defaults == nil {
		apiDefaults.Defaults = make(map[string]string)
	}
	if apiDefaults.RelationDefaults == nil {
		apiDefaults.RelationDefaults = make(map[string]string)
	}
	for _, o := range ud.Overrides {
		apiOverride := APIDefaultOverride{
			Types:            o.Types,
			Defaults:         o.Defaults,
			RelationDefaults: o.RelationDefaults,
		}
		if apiOverride.Defaults == nil {
			apiOverride.Defaults = make(map[string]string)
		}
		if apiOverride.RelationDefaults == nil {
			apiOverride.RelationDefaults = make(map[string]string)
		}
		apiDefaults.Overrides = append(apiDefaults.Overrides, apiOverride)
	}

	propMap := make(map[string]APIPropertyDef)
	for _, entTypeName := range s.Meta.EntityTypes() {
		entDef, ok := s.Meta.GetEntityDef(entTypeName)
		if !ok {
			continue
		}
		for propName, propDef := range entDef.Properties {
			if _, exists := propMap[propName]; !exists {
				propMap[propName] = APIPropertyDef{
					Name:   propName,
					Type:   propDef.Type,
					Values: propertyValues(propDef, s.Meta),
				}
			} else {
				existing := propMap[propName]
				seen := make(map[string]bool)
				for _, v := range existing.Values {
					seen[v] = true
				}
				for _, v := range propertyValues(propDef, s.Meta) {
					if !seen[v] {
						existing.Values = append(existing.Values, v)
						seen[v] = true
					}
				}
				propMap[propName] = existing
			}
		}
	}
	allProperties := make([]APIPropertyDef, 0, len(propMap))
	for _, p := range propMap {
		allProperties = append(allProperties, p)
	}

	allRelations := make([]APIRelationDef, 0)
	for _, relName := range s.Meta.RelationTypes() {
		relDef, ok := s.Meta.GetRelationDef(relName)
		if !ok {
			continue
		}
		rd := APIRelationDef{
			Name:        relName,
			Label:       relDef.Label,
			TargetTypes: append([]string{}, relDef.To...),
		}
		if len(relDef.To) > 0 {
			rd.TargetType = relDef.To[0]
		}
		allRelations = append(allRelations, rd)
	}

	data := APISettingsData{
		UserDefaults:  apiDefaults,
		UserPalette:   h.look.UserPalette(),
		AllProperties: allProperties,
		AllRelations:  allRelations,
		EntityTypes:   s.Meta.EntityTypes(),
		LogoURL:       h.look.LogoURL(),
	}

	httpapi.WriteJSON(w, data)
}

// refuseSettingsEdit answers 403 and returns true when the request's
// principal may not save the settings page. Everything that page saves (the
// create-form defaults, the palette, the logo, an imported theme) is one
// value shared by every principal, so under a policy a save needs
// [acl.PermSettingsEdit], and a read-only instance never saves. The 403 names
// the permission, and action says what was refused, for example "Saving the
// palette". Call it before the body is read. The save itself refuses too
// ([httpapi.ErrSettingsEditForbidden]).
//
//archplan:guard=authz reason="checks the settings:edit permission; read-only refuses"
func (h *appearanceAPI) refuseSettingsEdit(w http.ResponseWriter, r *http.Request, action string) bool {
	if h.edit.PermitsEdit(r.Context()) {
		return false
	}
	writeEditForbidden(w, r, action)
	return true
}

// writeSaveError answers a failed save: 403 when the save refused the
// principal, 413 for a logo over the cap, 500 otherwise.
func (h *appearanceAPI) writeSaveError(w http.ResponseWriter, r *http.Request, action, message string, err error) {
	switch {
	case errors.Is(err, httpapi.ErrSettingsEditForbidden):
		writeEditForbidden(w, r, action)
		return
	case errors.Is(err, httpapi.ErrLogoTooLarge):
		writeLogoTooLarge(w)
		return
	}
	httpapi.WriteInternalJSONError(w, r, message, err)
}

// maxSettingsBody caps the JSON body of a settings or palette save.
const maxSettingsBody = 1 << 20

func writeEditForbidden(w http.ResponseWriter, r *http.Request, action string) {
	httpapi.WriteV1Error(w, r, http.StatusForbidden, "forbidden", "Forbidden",
		action+" needs the "+acl.PermSettingsEdit+" permission.")
}

// handleAPISaveSettings saves the user defaults from JSON input. The
// settingsService persists and republishes atomically so concurrent readers
// see a coherent snapshot. A caller without [acl.PermSettingsEdit] gets a 403
// (see refuseSettingsEdit).
//
//archplan:auth=authz
func (h *appearanceAPI) handleAPISaveSettings(w http.ResponseWriter, r *http.Request) {
	if h.refuseSettingsEdit(w, r, "Saving the default values") {
		return
	}
	var input APIUserDefaults
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSettingsBody)).Decode(&input); err != nil {
		httpapi.WriteJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	ud := dataentryconfig.UserDefaults{
		Defaults:         input.Defaults,
		RelationDefaults: input.RelationDefaults,
	}
	for _, o := range input.Overrides {
		ud.Overrides = append(ud.Overrides, dataentryconfig.DefaultOverride{
			Types:            o.Types,
			Defaults:         o.Defaults,
			RelationDefaults: o.RelationDefaults,
		})
	}

	if err := h.edit.SaveDefaults(r.Context(), &ud); err != nil {
		h.writeSaveError(w, r, "Saving the default values", "failed to save settings", err)
		return
	}

	httpapi.WriteJSON(w, map[string]bool{"ok": true})
}

// handleAPIPaletteCRUD routes /api/v1/_palette requests based on HTTP method.
func (h *appearanceAPI) handleAPIPaletteCRUD(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.handleAPIGetPalette(w, r)
	case http.MethodPut, http.MethodPost:
		h.handleAPISavePalette(w, r)
	default:
		httpapi.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleAPIGetPalette returns the current user palette.
func (h *appearanceAPI) handleAPIGetPalette(w http.ResponseWriter, _ *http.Request) {
	p := h.look.UserPalette()
	if p == nil {
		p = &dataentryconfig.PaletteConfig{}
	}
	httpapi.WriteJSON(w, p)
}

// handleAPISavePalette validates and saves the user palette. A caller
// without [acl.PermSettingsEdit] gets a 403.
//
//archplan:auth=authz
func (h *appearanceAPI) handleAPISavePalette(w http.ResponseWriter, r *http.Request) {
	if h.refuseSettingsEdit(w, r, "Saving the palette") {
		return
	}
	var input dataentryconfig.PaletteConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSettingsBody)).Decode(&input); err != nil {
		httpapi.WriteJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	if err := h.edit.SavePalette(r.Context(), &input); err != nil {
		if errors.Is(err, httpapi.ErrInvalidPalette) {
			httpapi.WriteJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.writeSaveError(w, r, "Saving the palette", "failed to save palette", err)
		return
	}

	httpapi.WriteJSON(w, map[string]bool{"ok": true})
}
