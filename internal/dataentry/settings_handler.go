package dataentry

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// appearanceAPI serves the settings, palette and theme routes over the
// App's shared look. It reads no entities: the settings page picks
// relation-default targets through the search endpoint (TKT-WJP6PBM).
type appearanceAPI struct {
	state         func() uihost.Snapshot
	internalError func(w http.ResponseWriter, r *http.Request, message string, err error)
	look          uihost.AppearanceReads
	edit          uihost.AppearanceWrites
}

// apiSettingsData contains all data needed for the settings page.
type apiSettingsData struct {
	UserDefaults  apiUserDefaults       `json:"userDefaults"`
	UserPalette   *uiconf.PaletteConfig `json:"userPalette,omitempty"`
	AllProperties []apiPropertyDef      `json:"allProperties"`
	AllRelations  []apiRelationDef      `json:"allRelations"`
	EntityTypes   []string              `json:"entityTypes"`
	// LogoURL is the cache-busted URL of the user-uploaded sidebar logo,
	// or nil when no logo is set. The SPA reads this on boot to render
	// the sidebar branding.
	LogoURL *string `json:"logoUrl,omitempty"`
}

// apiUserDefaults is the JSON representation of user defaults.
type apiUserDefaults struct {
	Defaults         map[string]string    `json:"defaults"`
	RelationDefaults map[string]string    `json:"relationDefaults"`
	Overrides        []apiDefaultOverride `json:"overrides"`
}

// apiDefaultOverride is the JSON representation of a default override.
type apiDefaultOverride struct {
	Types            []string          `json:"types"`
	Defaults         map[string]string `json:"defaults"`
	RelationDefaults map[string]string `json:"relationDefaults"`
}

// apiPropertyDef describes a property for the settings page.
type apiPropertyDef struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

// apiRelationDef describes a relation for the settings page.
//
// It carries the target types, not the targets: the page picks a default
// target through the search endpoint and reads the saved one by id, so a
// settings load reads no entity rows (TKT-WJP6PBM).
type apiRelationDef struct {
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
		uihost.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleAPIGetSettings returns the settings data for the settings page. It
// reads no entities; see apiRelationDef.
func (h *appearanceAPI) handleAPIGetSettings(w http.ResponseWriter, _ *http.Request) {
	s := h.state()
	ud := h.look.UserDefaults()
	if ud == nil {
		ud = &uiconf.UserDefaults{}
	}

	apiDefaults := apiUserDefaults{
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
		apiOverride := apiDefaultOverride{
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

	sum := s.Schema()
	allProperties := make([]apiPropertyDef, 0, len(sum.Properties))
	for _, p := range sum.Properties {
		allProperties = append(allProperties, apiPropertyDef{Name: p.Name, Type: p.Type, Values: p.Values})
	}
	allRelations := make([]apiRelationDef, 0, len(sum.Relations))
	for _, rel := range sum.Relations {
		rd := apiRelationDef{Name: rel.Name, Label: rel.Label, TargetTypes: append([]string{}, rel.TargetTypes...)}
		if len(rel.TargetTypes) > 0 {
			rd.TargetType = rel.TargetTypes[0]
		}
		allRelations = append(allRelations, rd)
	}

	data := apiSettingsData{
		UserDefaults:  apiDefaults,
		UserPalette:   h.look.UserPalette(),
		AllProperties: allProperties,
		AllRelations:  allRelations,
		EntityTypes:   sum.EntityTypes,
		LogoURL:       h.look.LogoURL(),
	}

	uihost.WriteJSON(w, data)
}

// refuseSettingsEdit answers 403 and returns true when the request's
// principal may not save the settings page. Everything that page saves (the
// create-form defaults, the palette, the logo, an imported theme) is one
// value shared by every principal, so under a policy a save needs
// [uihost.PermSettingsEdit], and a read-only instance never saves. The 403 names
// the permission, and action says what was refused, for example "Saving the
// palette". Call it before the body is read. The save itself refuses too
// ([uihost.ErrSettingsEditForbidden]).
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
	case errors.Is(err, uihost.ErrSettingsEditForbidden):
		writeEditForbidden(w, r, action)
		return
	case errors.Is(err, uihost.ErrLogoTooLarge):
		writeLogoTooLarge(w)
		return
	}
	h.internalError(w, r, message, err)
}

// maxSettingsBody caps the JSON body of a settings or palette save.
const maxSettingsBody = 1 << 20

func writeEditForbidden(w http.ResponseWriter, r *http.Request, action string) {
	uihost.WriteV1Error(w, r, http.StatusForbidden, "forbidden", "Forbidden",
		action+" needs the "+uihost.PermSettingsEdit+" permission.")
}

// handleAPISaveSettings saves the user defaults from JSON input. The
// settingsService persists and republishes atomically so concurrent readers
// see a coherent snapshot. A caller without [uihost.PermSettingsEdit] gets a 403
// (see refuseSettingsEdit).
//
//archplan:auth=authz
func (h *appearanceAPI) handleAPISaveSettings(w http.ResponseWriter, r *http.Request) {
	if h.refuseSettingsEdit(w, r, "Saving the default values") {
		return
	}
	var input apiUserDefaults
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSettingsBody)).Decode(&input); err != nil {
		uihost.WriteJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	ud := uiconf.UserDefaults{
		Defaults:         input.Defaults,
		RelationDefaults: input.RelationDefaults,
	}
	for _, o := range input.Overrides {
		ud.Overrides = append(ud.Overrides, uiconf.DefaultOverride{
			Types:            o.Types,
			Defaults:         o.Defaults,
			RelationDefaults: o.RelationDefaults,
		})
	}

	if err := h.edit.SaveDefaults(r.Context(), &ud); err != nil {
		h.writeSaveError(w, r, "Saving the default values", "failed to save settings", err)
		return
	}

	uihost.WriteJSON(w, map[string]bool{"ok": true})
}

// handleAPIPaletteCRUD routes /api/v1/_palette requests based on HTTP method.
func (h *appearanceAPI) handleAPIPaletteCRUD(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.handleAPIGetPalette(w, r)
	case http.MethodPut, http.MethodPost:
		h.handleAPISavePalette(w, r)
	default:
		uihost.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleAPIGetPalette returns the current user palette.
func (h *appearanceAPI) handleAPIGetPalette(w http.ResponseWriter, _ *http.Request) {
	p := h.look.UserPalette()
	if p == nil {
		p = &uiconf.PaletteConfig{}
	}
	uihost.WriteJSON(w, p)
}

// handleAPISavePalette validates and saves the user palette. A caller
// without [uihost.PermSettingsEdit] gets a 403.
//
//archplan:auth=authz
func (h *appearanceAPI) handleAPISavePalette(w http.ResponseWriter, r *http.Request) {
	if h.refuseSettingsEdit(w, r, "Saving the palette") {
		return
	}
	var input uiconf.PaletteConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSettingsBody)).Decode(&input); err != nil {
		uihost.WriteJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	if err := h.edit.SavePalette(r.Context(), &input); err != nil {
		if errors.Is(err, uihost.ErrInvalidPalette) {
			uihost.WriteJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.writeSaveError(w, r, "Saving the palette", "failed to save palette", err)
		return
	}

	uihost.WriteJSON(w, map[string]bool{"ok": true})
}
