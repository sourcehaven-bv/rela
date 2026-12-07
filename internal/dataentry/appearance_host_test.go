package dataentry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"sync"
	"testing"

	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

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
	user *uiconf.PaletteConfig
}

func (p *fakePalette) UserPalette() *uiconf.PaletteConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.user
}

// fakeAccentRe is the one rule fakePalette checks, the hex forms rela
// accepts: enough for the handler's 400. The full palette rules are rela's.
var fakeAccentRe = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

func (p *fakePalette) save(in *uiconf.PaletteConfig) error {
	if in != nil && in.Accent != "" && !fakeAccentRe.MatchString(in.Accent) {
		return fmt.Errorf("%w: accent %q is not a hex color", uihost.ErrInvalidPalette, in.Accent)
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
	defaults   *uiconf.UserDefaults
	permits    bool
	saves      int
	// saveErr, when set, is what every save returns after the permission
	// check passed.
	saveErr error
}

func newHandlerTestApp(t *testing.T) *testApp {
	t.Helper()
	s := uihost.Snapshot{Config: &uiconf.Config{}, Schema: func() uihost.SchemaSummary { return testSchemaSummary }}
	app := &testApp{logo: &fakeLogo{}, palette: &fakePalette{}, permits: true}
	h := app.host(func() uihost.Snapshot { return s })
	app.appearance = &appearanceAPI{state: h.State, look: h.Look, edit: h.Edit, internalError: h.InternalError}
	return app
}

// testSchemaSummary is the summary of a schema with ticket, feature and
// epic types and the implements and tracked-by relations.
var testSchemaSummary = uihost.SchemaSummary{
	EntityTypes: []string{"epic", "feature", "ticket"},
	Properties: []uihost.PropertySummary{
		{Name: "title", Type: "string"},
		{Name: "status", Type: "enum", Values: []string{"open", "closed"}},
	},
	Relations: []uihost.RelationSummary{
		{Name: "implements", Label: "implements", TargetTypes: []string{"feature"}},
		{Name: "tracked-by", Label: "tracked by", TargetTypes: []string{"epic", "ticket"}},
	},
}

func (a *testApp) host(state func() uihost.Snapshot) uihost.Host {
	guard := func(save func() error) error {
		if !a.permits {
			return uihost.ErrSettingsEditForbidden
		}
		a.saves++
		if a.saveErr != nil {
			return a.saveErr
		}
		return save()
	}
	return uihost.Host{
		State: func() uihost.Snapshot {
			s := state()
			if s.APIConfig == nil {
				s.APIConfig = func(*http.Request) v1.Config {
					return v1.Config{App: v1.AppConfig{Name: "api part"}}
				}
			}
			return s
		},
		InternalError: func(w http.ResponseWriter, _ *http.Request, message string, _ error) {
			uihost.WriteJSONError(w, http.StatusInternalServerError, message)
		},
		Look: uihost.AppearanceReads{
			Logo: func() ([]byte, string) {
				b, ext, _ := a.logo.Get()
				return b, ext
			},
			LogoURL:      a.logo.URL,
			UserPalette:  a.palette.UserPalette,
			UserDefaults: func() *uiconf.UserDefaults { return a.defaults },
		},
		Edit: uihost.AppearanceWrites{
			PermitsEdit: func(context.Context) bool { return a.permits },
			SaveLogo: func(_ context.Context, b []byte, ext string) (string, error) {
				err := guard(func() error {
					if len(b) > uihost.MaxUserLogoBytes {
						return uihost.ErrLogoTooLarge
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
			SavePalette: func(_ context.Context, p *uiconf.PaletteConfig) error {
				return guard(func() error { return a.palette.save(p) })
			},
			SaveDefaults: func(_ context.Context, ud *uiconf.UserDefaults) error {
				return guard(func() error { a.defaults = ud; return nil })
			},
		},
	}
}

// testHost returns a complete Host over files whose config is cfg.
func testHost(t *testing.T, files projectAssets, cfg *uiconf.Config) uihost.Host {
	t.Helper()
	app := &testApp{logo: &fakeLogo{}, palette: &fakePalette{}, permits: true}
	h := app.host(func() uihost.Snapshot { return uihost.Snapshot{Config: cfg} })
	h.Files = files
	return h
}

// customFS reads root/custom/ like the server's Host.Files, without its
// name checks, so the dataentry tests pin dataentry's own refusals. Like
// Host.Files it opens custom/ as a root of its own, so a name or symlink
// that leaves custom/ is refused even when it stays inside the project, and
// it opens regular files only. It opens the roots per call, so a test may
// create custom/ later.
func customFS(root string) projectAssets { return customDir{root: root} }

type customDir struct{ root string }

// customDirName is the project directory that holds the operator's custom/
// files.
const customDirName = "custom"

func (c customDir) Open(_ context.Context, name string) (fs.File, error) {
	project, err := os.OpenRoot(c.root)
	if err != nil {
		return nil, err
	}
	defer project.Close()
	custom, err := project.OpenRoot(customDirName)
	if err != nil {
		return nil, err
	}
	defer custom.Close()
	info, err := custom.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", name)
	}
	return custom.Open(name)
}

// Stat opens the file, as rela's Host.Files does, so a file that cannot be
// read does not stat either.
func (c customDir) Stat(ctx context.Context, name string) (fs.FileInfo, error) {
	f, err := c.Open(ctx, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}
