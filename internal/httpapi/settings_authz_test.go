package httpapi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// settingsEditModes are the ACL modes the settings:edit gate distinguishes.
// Under a policy a save needs settings:edit, a read-only instance never
// saves, and without acl.yaml everyone may, as before the gate existed.
var settingsEditModes = []struct {
	name    string
	mode    string // "none", "read-only" or "policy"
	holds   bool
	refused bool
}{
	{name: "no acl.yaml", mode: "none"},
	{name: "read-only", mode: "read-only", holds: true, refused: true},
	{name: "policy, lacks settings:edit", mode: "policy", refused: true},
	{name: "policy, holds settings:edit", mode: "policy", holds: true},
}

// newSettingsEditApp builds a test app in the given ACL mode and a request
// context whose read gate holds every permission or none.
func newSettingsEditApp(t *testing.T, mode string, holds bool) (*App, context.Context) {
	t.Helper()
	app := newTestAppV1(t)
	switch mode {
	case "none":
		setTestACL(t, app, acl.NopACL{})
	case "read-only":
		setTestACL(t, app, acl.ReadOnlyACL{})
	case "policy":
		d, err := acl.NewDeclarative(&acl.Policy{}, aclstore.MustNewGraph(app.store), app.store)
		require.NoError(t, err)
		setTestACL(t, app, d)
	default:
		t.Fatalf("unknown mode %q", mode)
	}
	return app, withReadGate(context.Background(), fakeGate{holdsPermission: holds})
}

// TestAppearanceWrites_Gate pins who may save the shared look through the
// capabilities NewRouter hands the UI. A refused save persists nothing, and
// PermitsEdit agrees with the saves.
func TestAppearanceWrites_Gate(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nlogo")
	saves := []struct {
		name  string
		save  func(ctx context.Context, w AppearanceWrites) error
		check func(t *testing.T, app *App, refused bool)
	}{
		{"defaults", func(ctx context.Context, w AppearanceWrites) error {
			return w.SaveDefaults(ctx, &UserDefaults{Defaults: map[string]string{"status": "open"}})
		}, func(t *testing.T, app *App, refused bool) {
			t.Helper()
			require.Equal(t, refused, app.settings.UserDefaults() == nil)
		}},
		{"palette", func(ctx context.Context, w AppearanceWrites) error {
			return w.SavePalette(ctx, &PaletteConfig{PaletteColors: dataentryconfig.PaletteColors{Accent: "#e11d48"}})
		}, func(t *testing.T, app *App, refused bool) {
			t.Helper()
			require.Equal(t, refused, app.palette.UserPalette() == nil)
		}},
		{"logo", func(ctx context.Context, w AppearanceWrites) error {
			_, err := w.SaveLogo(ctx, png, "png")
			return err
		}, func(t *testing.T, app *App, refused bool) {
			t.Helper()
			_, ext, _ := app.logo.Get()
			require.Equal(t, refused, ext == "")
		}},
		{"delete logo", func(ctx context.Context, w AppearanceWrites) error {
			return w.DeleteLogo(ctx)
		}, func(t *testing.T, app *App, refused bool) {
			t.Helper()
			_, ext, _ := app.logo.Get()
			require.Equal(t, refused, ext == "png")
		}},
	}
	for _, tc := range settingsEditModes {
		for _, s := range saves {
			t.Run(tc.name+", "+s.name, func(t *testing.T) {
				app, ctx := newSettingsEditApp(t, tc.mode, tc.holds)
				if s.name == "delete logo" {
					require.NoError(t, app.logo.Save(context.Background(), png, "png"))
				}
				edit := newUIHost(app).Edit
				require.Equal(t, !tc.refused, edit.PermitsEdit(ctx))
				err := s.save(ctx, edit)
				if tc.refused {
					require.ErrorIs(t, err, uihost.ErrSettingsEditForbidden)
				} else {
					require.NoError(t, err)
				}
				s.check(t, app, tc.refused)
			})
		}
	}
}

// TestAppearanceWrites_LogoTooLarge pins the size cap SaveLogo enforces.
func TestAppearanceWrites_LogoTooLarge(t *testing.T) {
	app, ctx := newSettingsEditApp(t, "none", false)
	_, err := newUIHost(app).Edit.SaveLogo(ctx, make([]byte, uihost.MaxUserLogoBytes+1), "png")
	require.ErrorIs(t, err, uihost.ErrLogoTooLarge)
	_, ext, _ := app.logo.Get()
	require.Empty(t, ext)
}

// TestMe_CanEditSettings pins that `_me` reports the settings:edit gate the
// saves enforce, in every mode, so the settings page offers a control exactly
// when its save would be accepted.
func TestMe_CanEditSettings(t *testing.T) {
	for _, tc := range settingsEditModes {
		t.Run(tc.name, func(t *testing.T) {
			app, ctx := newSettingsEditApp(t, tc.mode, tc.holds)
			require.Equal(t, !tc.refused, decodeMe(t, meAs(ctx, t, app)).CanEditSettings)
		})
	}
}
