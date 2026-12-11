// Package doccapture is the seam between rela-docs and the browser that
// renders its screenshot{} and page{} islands.
//
// rela-docs owns the document's scratch project and server: it seeds them
// and serves the API and a UI at a base URL. A [Capturer] owns only the
// browser. It opens a [Shot] at that URL and knows the UI's routes and page
// markup, so it ships with the UI (DEC-QN21QLD); rela itself links none.
package doccapture

import "context"

// RoleHeader is the request header the scratch server maps to a principal
// holding that role in acl.yaml. A Capturer sets it on every request the
// page makes, so a figure renders what that role sees.
const RoleHeader = "X-Rela-Docs-Role"

// Annotation kinds.
const (
	// AnnotationArrow draws an arrow (with optional Text label) into the target.
	AnnotationArrow = "arrow"
	// AnnotationBox draws an outline box around the target.
	AnnotationBox = "box"
)

// Annotation is one mark drawn on the capture, anchored to a form field
// (At="<property>" → #field-<property>) or an ARIA/control target
// (At="@button:save" / "@role:..."). Kind selects the mark ("arrow" default,
// "box"); Text rides an arrow.
type Annotation struct {
	At   string
	Text string
	Side string // "left"|"right"|"top"|"bottom"; default right
	Kind string // "arrow" (default) | "box"
}

// Shot names one screen of the UI and how to capture it. rela-docs has
// validated it: the view is known, its arguments are present, the world is
// declared and the role is assigned.
type Shot struct {
	// View is the screen kind: form, create, entity, list, kanban, calendar,
	// search, dashboard, analyze or history.
	View string
	// Type is the entity type; Entity is the entity id to render.
	Type   string
	Entity string
	// Form is the data-entry.yaml form id; empty means edit_<type> or
	// new_<type>.
	Form string
	// List is the data-entry.yaml list id.
	List string
	// Query is the search term for View=="search".
	Query string
	// World is the `?world=` the page is opened in; empty is the default.
	World string
	// As is the role sent in [RoleHeader]; empty is the default principal.
	As string
	// Clip bounds the capture: empty is the full page, a CSS selector is that
	// element, "focus" is the box around every annotated target.
	Clip string
	// Pad is the padding in CSS px added around a Clip region.
	Pad int
	// Arrows are drawn before capture.
	Arrows []Annotation
	// AwaitVersions is how many version rows the history API must list for
	// the entity before a View=="history" capture. Zero captures at once.
	AwaitVersions int
	// OutPath is the absolute PNG path to write.
	OutPath string
}

// Capturer drives a browser against a running scratch server.
type Capturer interface {
	// Capture renders s from the server at baseURL and writes the PNG to
	// s.OutPath, returning that path.
	Capture(ctx context.Context, baseURL string, s Shot) (string, error)
	// Inspect renders s and returns the trimmed, whitespace-collapsed text of
	// every element of region (one of [RegionNames]), in document order.
	Inspect(ctx context.Context, baseURL string, s Shot, region string) ([]string, error)
	// Close tears down the browser.
	Close() error
}

// RegionNames is the closed vocabulary a page{} island may address a part of
// the rendered page by. A manual names a region, never a selector; each UI
// maps the names to its own markup. It returns a fresh copy.
func RegionNames() []string {
	return append([]string(nil), regionNames[:]...)
}

var regionNames = [...]string{
	"menu",
	"main",
	"list",
	"table-row",
	"kanban",
	"kanban-column",
	"kanban-card",
	"detail",
	"detail-section",
	"search-results",
	"search-result",
	"analyze",
	"dashboard",
	"next-action",
	"banner",
	"badge",
}
