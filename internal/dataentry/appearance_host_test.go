package dataentry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
	"testing"

	v1 "github.com/Sourcehaven-BV/rela/internal/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

const testSchemaYAML = `version: "1"
entities:
  ticket:
    label: Ticket
    id_prefix: TKT
    properties:
      title:
        type: string
        required: true
      status:
        type: enum
        values: [open, closed]
  feature:
    label: Feature
    id_prefix: FEAT
    properties:
      title:
        type: string
  epic:
    label: Epic
    id_prefix: EPIC
    properties:
      title:
        type: string
relations:
  implements:
    label: implements
    from: [ticket]
    to: [feature]
  tracked-by:
    label: tracked by
    from: [ticket]
    to: [epic, ticket]
`

// fakeLogo stands in for the logo store httpapi wires into AppearanceReads.
type fakeLogo struct {
	mu        sync.Mutex
	b         []byte
	ext, hash string
}

func (l *fakeLogo) Get() (b []byte, ext, hash string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b, l.ext, l.hash
}

func (l *fakeLogo) URL() *string {
	_, _, h := l.Get()
	if h == "" {
		return nil
	}
	u := "/api/v1/_theme/logo?v=" + h
	return &u
}

func (l *fakeLogo) set(b []byte, ext string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b, l.ext, l.hash = b, ext, ""
	if ext != "" {
		sum := sha256.Sum256(b)
		l.hash = hex.EncodeToString(sum[:8])
	}
}

// fakePalette stands in for the palette service; it validates like it.
type fakePalette struct {
	mu   sync.Mutex
	user *dataentryconfig.PaletteConfig
}

func (p *fakePalette) UserPalette() *dataentryconfig.PaletteConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.user
}

func (p *fakePalette) save(in *dataentryconfig.PaletteConfig) error {
	if err := dataentryconfig.ValidatePalette(in); err != nil {
		return fmt.Errorf("%w: %w", httpapi.ErrInvalidPalette, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.user = in
	return nil
}

// testApp is a fake UIHost with the appearance handlers built on it.
type testApp struct {
	appearance *appearanceAPI
	logo       *fakeLogo
	palette    *fakePalette
	defaults   *dataentryconfig.UserDefaults
	permits    bool
	saves      int
	// saveErr, when set, is what every save returns after the permission
	// check passed.
	saveErr error
}

func newHandlerTestApp(t *testing.T) *testApp {
	t.Helper()
	meta, err := metamodel.Parse([]byte(testSchemaYAML))
	if err != nil {
		t.Fatalf("parse schema: %v", err)
	}
	s := &httpapi.Schema{Cfg: &httpapi.Config{}, Meta: meta}
	app := &testApp{logo: &fakeLogo{}, palette: &fakePalette{}, permits: true}
	h := app.host(func() *httpapi.Schema { return s })
	app.appearance = &appearanceAPI{state: h.State, look: h.Look, edit: h.Edit}
	return app
}

func (a *testApp) host(state func() *httpapi.Schema) httpapi.UIHost {
	guard := func(save func() error) error {
		if !a.permits {
			return httpapi.ErrSettingsEditForbidden
		}
		a.saves++
		if a.saveErr != nil {
			return a.saveErr
		}
		return save()
	}
	return httpapi.UIHost{
		State: state,
		Config: func(*http.Request, *httpapi.Schema) v1.Config {
			return v1.Config{App: v1.AppConfig{Name: "api part"}}
		},
		Look: httpapi.AppearanceReads{
			Logo: func() ([]byte, string) {
				b, ext, _ := a.logo.Get()
				return b, ext
			},
			LogoURL:      a.logo.URL,
			UserPalette:  a.palette.UserPalette,
			UserDefaults: func() *dataentryconfig.UserDefaults { return a.defaults },
		},
		Edit: httpapi.AppearanceWrites{
			PermitsEdit: func(context.Context) bool { return a.permits },
			SaveLogo: func(_ context.Context, b []byte, ext string) (string, error) {
				err := guard(func() error {
					if len(b) > httpapi.MaxUserLogoBytes {
						return httpapi.ErrLogoTooLarge
					}
					a.logo.set(b, ext)
					return nil
				})
				if err != nil {
					return "", err
				}
				return *a.logo.URL(), nil
			},
			DeleteLogo: func(context.Context) error {
				return guard(func() error { a.logo.set(nil, ""); return nil })
			},
			SavePalette: func(_ context.Context, p *dataentryconfig.PaletteConfig) error {
				return guard(func() error { return a.palette.save(p) })
			},
			SaveDefaults: func(_ context.Context, ud *dataentryconfig.UserDefaults) error {
				return guard(func() error { a.defaults = ud; return nil })
			},
		},
	}
}

// testHost returns a complete UIHost over files whose config is cfg.
func testHost(t *testing.T, files httpapi.ProjectAssets, cfg *httpapi.Config) httpapi.UIHost {
	t.Helper()
	app := &testApp{logo: &fakeLogo{}, palette: &fakePalette{}, permits: true}
	h := app.host(func() *httpapi.Schema { return &httpapi.Schema{Cfg: cfg} })
	h.Files = files
	return h
}
