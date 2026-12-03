package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// findViewByEntityType returns the registered ViewConfig whose entry.type
// matches entityType. Validation enforces that at most one view targets a
// given entity type, so the first match is the only match.
func findViewByEntityType(views map[string]ViewConfig, entityType string) (ViewConfig, bool) {
	for _, v := range views {
		if v.Entry.Type == entityType {
			return v, true
		}
	}
	return ViewConfig{}, false
}

// viewParam is the `_views` query parameter that names the view to run.
const viewParam = "view"

var (
	// errInvalidView marks an empty or repeated `view` parameter; HTTP 400.
	errInvalidView = errors.New("invalid view parameter")
	// errViewNotFound marks a `view` that names no configured view; HTTP 404.
	errViewNotFound = errors.New("view not found")
	// errViewTypeMismatch marks a `view` whose entry type is another type;
	// HTTP 400.
	errViewTypeMismatch = errors.New("view is for another entity type")
)

// selectView returns the view a `_views` request for entityType runs. With no
// `view` parameter it is the type's configured view, or the synthesized
// default. A named view must exist in views and have entityType as its entry
// type. View names are configuration, not secrets, so the errors name them.
// entityType must be declared in meta.
func selectView(
	views map[string]ViewConfig, meta *metamodel.Metamodel, entityType string, query map[string][]string,
) (ViewConfig, error) {
	names, named := query[viewParam]
	if !named {
		if v, found := findViewByEntityType(views, entityType); found {
			return v, nil
		}
		v, _ := buildDefaultViewConfig(meta, entityType)
		return v, nil
	}
	if len(names) != 1 || names[0] == "" {
		return ViewConfig{}, fmt.Errorf("%w: give one non-empty view name", errInvalidView)
	}
	v, found := views[names[0]]
	switch {
	case !found:
		return ViewConfig{}, fmt.Errorf("%w: %q", errViewNotFound, names[0])
	case v.Entry.Type != entityType:
		return ViewConfig{}, fmt.Errorf("%w: %q shows %q, not %q",
			errViewTypeMismatch, names[0], v.Entry.Type, entityType)
	}
	return v, nil
}

// writeSelectViewError maps a [selectView] error to its HTTP status and
// problem code.
func writeSelectViewError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errViewNotFound):
		writeV1Error(w, r, http.StatusNotFound, "view_not_found", err.Error(), viewParam)
	case errors.Is(err, errViewTypeMismatch):
		writeV1Error(w, r, http.StatusBadRequest, "view_type_mismatch", err.Error(), viewParam)
	default:
		writeV1Error(w, r, http.StatusBadRequest, "invalid_view", err.Error(), viewParam)
	}
}

// buildDefaultViewConfig synthesizes a ViewConfig for entityType when none is
// registered. Sections in order: the properties in PropertyOrder (editable,
// no heading, title left out; the ACL still decides writability), the
// markdown content, one section per outgoing relation from entityType, and one
// per incoming relation to it. Relations iterate alphabetically so the output
// is deterministic.
func buildDefaultViewConfig(meta *metamodel.Metamodel, entityType string) (ViewConfig, bool) {
	entDef, ok := meta.GetEntityDef(entityType)
	if !ok {
		return ViewConfig{}, false
	}

	view := ViewConfig{
		Title: entDef.Label,
		Entry: ViewEntry{Type: entityType},
	}

	primary := entDef.GetPrimaryProperty()
	fields := make([]ViewSectionField, 0, len(entDef.PropertyOrder))
	for _, prop := range entDef.PropertyOrder {
		if prop == primary {
			continue
		}
		fields = append(fields, ViewSectionField{Property: prop})
	}
	if len(fields) > 0 {
		view.Sections = append(view.Sections, ViewSection{
			Source:  "entry",
			Display: "properties",
			Render:  dataentryconfig.RenderInput,
			Fields:  fields,
		})
	}

	view.Sections = append(view.Sections, ViewSection{
		Source:  "entry",
		Display: "content",
	})

	relationNames := make([]string, 0, len(meta.Relations))
	for name := range meta.Relations {
		relationNames = append(relationNames, name)
	}
	slices.Sort(relationNames)

	for _, name := range relationNames {
		def := meta.Relations[name]
		if !slices.Contains(def.From, entityType) {
			continue
		}
		collectAs := "out_" + name
		view.Traverse = append(view.Traverse, ViewTraverse{
			From:      "entry",
			Follow:    name,
			CollectAs: collectAs,
		})
		view.Sections = append(view.Sections, ViewSection{
			Heading: def.Label,
			Source:  collectAs,
			Display: "cards",
		})
	}
	for _, name := range relationNames {
		def := meta.Relations[name]
		if def.Symmetric {
			continue
		}
		if !slices.Contains(def.To, entityType) {
			continue
		}
		collectAs := "in_" + name
		view.Traverse = append(view.Traverse, ViewTraverse{
			From:           "entry",
			FollowIncoming: name,
			CollectAs:      collectAs,
		})
		heading := def.Label
		if def.Inverse != nil && def.Inverse.GetLabel() != "" {
			heading = def.Inverse.GetLabel()
		}
		view.Sections = append(view.Sections, ViewSection{
			Heading: heading,
			Source:  collectAs,
			Display: "cards",
		})
	}

	return view, true
}
