// Package uiconf is the part of data-entry.yaml a web UI reads, for code
// outside rela (DEC-QN21QLD). The types are aliases of rela's own, so the
// UI and the server parse one definition; rela keeps the parser and the
// validation entry point.
package uiconf

import "github.com/Sourcehaven-BV/rela/internal/dataentryconfig"

// ConfigFile is the name of the data-entry configuration file.
const ConfigFile = dataentryconfig.ConfigFile

// Limits on the account page text that the shell boot enforces again.
const (
	MaxAccountContactRunes  = dataentryconfig.MaxAccountContactRunes
	MaxAccountPageTextRunes = dataentryconfig.MaxAccountPageTextRunes
)

type (
	// Config is the parsed data-entry.yaml.
	Config = dataentryconfig.Config
	// AppConfig is the `app:` block.
	AppConfig = dataentryconfig.AppConfig
	// AccountConfig is the `account:` block.
	AccountConfig = dataentryconfig.AccountConfig
	// PaletteConfig is a color palette.
	PaletteConfig = dataentryconfig.PaletteConfig
	// UserDefaults are the create-form defaults saved on the settings page.
	UserDefaults = dataentryconfig.UserDefaults
	// DefaultOverride is one per-type entry of [UserDefaults].
	DefaultOverride = dataentryconfig.DefaultOverride
	// ThemeManifest is the manifest of an exported theme package.
	ThemeManifest = dataentryconfig.ThemeManifest
	// UISection is a raw block of keys the UI owns.
	UISection = dataentryconfig.UISection
	// UIValidator checks the keys the UI owns; see [RegisterUIValidator].
	UIValidator = dataentryconfig.UIValidator
)

// RegisterUIValidator sets the check rela runs on the UI sections when it
// validates data-entry.yaml. Call it once, from an init function. Nil:
// rejected, because a nil check would let any UI section through.
func RegisterUIValidator(v UIValidator) { dataentryconfig.RegisterUIValidator(v) }

// UnknownKeysIn reports the keys of m under prefix that valid lacks.
func UnknownKeysIn(prefix string, m map[string]any, valid []string) []string {
	return dataentryconfig.UnknownKeysIn(prefix, m, valid)
}

// UnknownKeysInList reports, for each map in the list v, the keys valid
// lacks.
func UnknownKeysInList(prefix string, v any, valid []string) []string {
	return dataentryconfig.UnknownKeysInList(prefix, v, valid)
}

// ValidAccountLink reports whether s is a link the account page may show.
func ValidAccountLink(s string) bool { return dataentryconfig.ValidAccountLink(s) }

// ValidContactEmail reports whether s is a contact address the account page
// may show.
func ValidContactEmail(s string) bool { return dataentryconfig.ValidContactEmail(s) }

// ValidateThemeManifest checks an imported theme manifest.
func ValidateThemeManifest(m *ThemeManifest) error { return dataentryconfig.ValidateThemeManifest(m) }
