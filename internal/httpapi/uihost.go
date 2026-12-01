package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/access"
	"github.com/Sourcehaven-BV/rela/internal/acl"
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

// APIRoute is one API route of the UI whose handler httpapi builds. These
// handlers run on the list pipeline that /api/v1/{plural} also uses, or
// share its filters, so their code stays here; the UI decides whether the
// route is served.
type APIRoute struct {
	Pattern string
	Handler http.Handler
}

// AppearanceReads reads the shared look of the UI: the uploaded logo, the
// user palette and the create-form defaults. Every field is set by
// NewRouter.
type AppearanceReads struct {
	// Logo returns the logo bytes and extension; ext is "" when none is set.
	Logo         func() (b []byte, ext string)
	LogoURL      func() *string
	UserPalette  func() *PaletteConfig
	UserDefaults func() *UserDefaults
}

// AppearanceWrites saves the shared look of the UI. The look is one value
// for every principal, so each save refuses with [ErrSettingsEditForbidden]
// unless PermitsEdit allows the principal on ctx. A handler checks
// PermitsEdit first to refuse before it reads the body. Every field is set
// by NewRouter.
type AppearanceWrites struct {
	PermitsEdit func(ctx context.Context) bool
	// SaveLogo returns the URL of the logo it saved.
	SaveLogo     func(ctx context.Context, b []byte, ext string) (url string, err error)
	DeleteLogo   func(ctx context.Context) error
	SavePalette  func(ctx context.Context, p *PaletteConfig) error
	SaveDefaults func(ctx context.Context, ud *UserDefaults) error
}

// ErrSettingsEditForbidden is the error of a save in [AppearanceWrites] by
// a principal without [acl.PermSettingsEdit], or on a read-only instance.
var ErrSettingsEditForbidden = errors.New("saving the settings needs the " + acl.PermSettingsEdit + " permission")

// ErrLogoTooLarge is the error of [AppearanceWrites.SaveLogo] for more than
// [MaxUserLogoBytes].
var ErrLogoTooLarge = fmt.Errorf("logo exceeds %d bytes", MaxUserLogoBytes)

// newUIHost builds the [UIHost] of a. The closures read a's collaborators
// per call, because tests swap the ACL after construction.
func newUIHost(a *App) UIHost {
	edit := func(ctx context.Context) bool { return permitsSettingsEdit(ctx, a.acl) }
	guard := func(ctx context.Context, save func() error) error {
		if !edit(ctx) {
			return ErrSettingsEditForbidden
		}
		return save()
	}
	return UIHost{
		Files: a.assets,
		State: a.State,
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
					if len(b) > MaxUserLogoBytes {
						return ErrLogoTooLarge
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
		Routes: uiRoutes(a),
		Config: a.schemaAPI.configWire,
	}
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
