package httpapi

import (
	"context"
	"io/fs"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/access"
	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// The names under /api/v1/ of the routes only the UI calls whose handlers
// httpapi builds. world.go and asof.go judge two of them by name.
const (
	sidebarRoute       = "_sidebar"
	sidePanelRoute     = "_sidepanel/"
	navStatusRoute     = "_nav_status"
	navItemsRoute      = "_nav_items"
	pageStatusRoute    = "_page_status"
	dashboardRoute     = "_dashboard"
	dashboardCardRoute = "_dashboard/card"
)

// The UI contract lives in [uihost]; these aliases keep httpapi's own
// names for it.
type (
	APIRoute         = uihost.APIRoute
	AppearanceReads  = uihost.AppearanceReads
	AppearanceWrites = uihost.AppearanceWrites
)

// newUIHost builds the [UIHost] of a. The closures read a's collaborators
// per call, because tests swap the ACL after construction.
func newUIHost(a *App) UIHost {
	edit := func(ctx context.Context) bool { return permitsSettingsEdit(ctx, a.acl) }
	guard := func(ctx context.Context, save func() error) error {
		if !edit(ctx) {
			return uihost.ErrSettingsEditForbidden
		}
		return save()
	}
	return UIHost{
		Files: customFiles{a.assets},
		State: func() uihost.Snapshot { return uiSnapshot(a, a.State()) },
		Look: AppearanceReads{
			Logo: func() ([]byte, string) {
				b, ext, _ := a.logo.Get()
				return b, ext
			},
			LogoURL:      a.logo.URL,
			UserPalette:  a.palette.UserPalette,
			UserDefaults: a.settings.UserDefaults,
		},
		Edit: AppearanceWrites{
			PermitsEdit: edit,
			SaveLogo: func(ctx context.Context, b []byte, ext string) (string, error) {
				err := guard(ctx, func() error {
					if len(b) > uihost.MaxUserLogoBytes {
						return uihost.ErrLogoTooLarge
					}
					return a.logo.Save(ctx, b, ext)
				})
				if err != nil {
					return "", err
				}
				return logoURLForHash(hashLogoBytes(b)), nil
			},
			DeleteLogo: func(ctx context.Context) error {
				return guard(ctx, func() error { return a.logo.Delete(ctx) })
			},
			SavePalette: func(ctx context.Context, p *PaletteConfig) error {
				return guard(ctx, func() error { return a.palette.Save(ctx, a.State().Cfg.Palette, p) })
			},
			SaveDefaults: func(ctx context.Context, ud *UserDefaults) error {
				return guard(ctx, func() error { return a.settings.Save(ctx, ud) })
			},
		},
		Routes:        uiRoutes(a),
		API:           newUILoopback(a),
		Watch:         liveWatch{hub: a.live, broker: a.broker}.watch,
		StreamKey:     streamKey,
		InternalError: writeInternalJSONError,
	}
}

// anonymousStreamKey is the [uihost.Host.StreamKey] of every caller without
// a named user.
const anonymousStreamKey = "anonymous"

// streamKey is [uihost.Host.StreamKey]: the user of the principal the
// transport stamped on ctx, as liveWatch.watch reads it. It refuses a
// context that did not pass the /api/ edge.
func streamKey(ctx context.Context) (string, error) {
	if _, ok := apiEdgeFrom(ctx); !ok {
		return "", errWatchNoEdge
	}
	owner, ok := replayPrincipalFrom(ctx)
	if !ok {
		return "", errWatchNoEdge
	}
	if owner.User == principal.Unknown || owner.User == "" {
		return anonymousStreamKey, nil
	}
	return "user:" + owner.User, nil
}

// uiRoutes returns the UI's API routes whose handlers httpapi builds.
func uiRoutes(a *App) []APIRoute {
	route := func(name string, h http.HandlerFunc) APIRoute {
		return APIRoute{Pattern: "/api/v1/" + name, Handler: h}
	}
	return []APIRoute{
		route(sidePanelRoute, a.views.handleV1SidePanel),
		route(sidebarRoute, a.views.handleV1Sidebar),
		route(navStatusRoute, func(w http.ResponseWriter, r *http.Request) { handleV1NavStatus(a, w, r) }),
		route(navItemsRoute, func(w http.ResponseWriter, r *http.Request) { handleV1NavItems(a, w, r) }),
		route(pageStatusRoute, func(w http.ResponseWriter, r *http.Request) { handleV1PageStatus(a, w, r) }),
		route(dashboardRoute, a.views.handleV1Dashboard),
		route(dashboardCardRoute, func(w http.ResponseWriter, r *http.Request) { handleV1DashboardCard(a, w, r) }),
	}
}

// permitsSettingsEdit reports whether the principal on ctx may save the
// settings page: [acl.PermSettingsEdit] under a policy, and never on a
// read-only instance. [AppearanceWrites] enforces it; `_me` reports it as
// can_edit_settings so the page leaves out the controls a save would refuse.
func permitsSettingsEdit(ctx context.Context, impl acl.ACL) bool {
	return access.ModeOf(impl).PermitsProjectWrite(ctx, readGateFromContext(ctx), acl.PermSettingsEdit)
}

// uiSnapshot is the [uihost.Snapshot] of s.
func uiSnapshot(a *App, s *Schema) uihost.Snapshot {
	return uihost.Snapshot{
		Config:    uiConfigOf(s.Cfg),
		Schema:    func() uihost.SchemaSummary { return schemaSummary(s.Meta) },
		APIConfig: func(r *http.Request) v1.Config { return a.schemaAPI.configWire(r, s) },
	}
}

// uiConfigOf is cfg as a web UI sees it; nil when cfg is.
func uiConfigOf(cfg *Config) *uiconf.Config {
	if cfg == nil {
		return nil
	}
	return uiconf.New(cfg)
}

// schemaSummary lists meta's entity types, its properties merged by name
// with their allowed values, and its relation types, each sorted by name.
func schemaSummary(meta *metamodel.Metamodel) uihost.SchemaSummary {
	out := uihost.SchemaSummary{
		EntityTypes: slices.Sorted(slices.Values(meta.EntityTypes())),
		Relations:   []uihost.RelationSummary{},
	}
	index := map[string]int{}
	for _, typeName := range out.EntityTypes {
		def, ok := meta.GetEntityDef(typeName)
		if !ok {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(def.Properties)) {
			prop := def.Properties[name]
			i, seen := index[name]
			if !seen {
				index[name] = len(out.Properties)
				out.Properties = append(out.Properties, uihost.PropertySummary{Name: name, Type: prop.Type})
				i = index[name]
			}
			p := &out.Properties[i]
			for _, v := range allowedValues(prop, meta) {
				if !slices.Contains(p.Values, v) {
					p.Values = append(p.Values, v)
				}
			}
		}
	}
	slices.SortFunc(out.Properties, func(a, b uihost.PropertySummary) int { return strings.Compare(a.Name, b.Name) })
	for _, name := range slices.Sorted(slices.Values(meta.RelationTypes())) {
		def, ok := meta.GetRelationDef(name)
		if !ok {
			continue
		}
		out.Relations = append(out.Relations, uihost.RelationSummary{
			Name: name, Label: def.Label, TargetTypes: slices.Clone(def.To),
		})
	}
	return out
}

// allowedValues returns the allowed values of prop: its own, else those of
// its custom type.
func allowedValues(prop metamodel.PropertyDef, meta *metamodel.Metamodel) []string {
	if len(prop.Values) > 0 {
		return prop.Values
	}
	if ct, ok := meta.Types[prop.Type]; ok {
		return ct.Values
	}
	return nil
}

// customFiles roots [ProjectAssets] at custom/ for [uihost.ProjectFiles].
// It refuses, before the read, a name that is not an [fs.ValidPath] or that
// has a segment starting with a dot, so a UI cannot serve custom/.env.
type customFiles struct{ files ProjectAssets }

func (c customFiles) Open(ctx context.Context, name string) (fs.File, error) {
	if !servableCustomName(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	return c.files.Open(ctx, project.CustomDir+"/"+name)
}

func (c customFiles) Stat(ctx context.Context, name string) (fs.FileInfo, error) {
	if !servableCustomName(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	return c.files.Stat(ctx, project.CustomDir+"/"+name)
}

// servableCustomName reports whether name may be read from custom/.
func servableCustomName(name string) bool {
	if !fs.ValidPath(name) || name == "." {
		return false
	}
	for seg := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

// SchemaSummaryOf is the [uihost.SchemaSummary] of meta, for a host that
// shows the schema before the app is built.
func SchemaSummaryOf(meta *metamodel.Metamodel) uihost.SchemaSummary { return schemaSummary(meta) }
