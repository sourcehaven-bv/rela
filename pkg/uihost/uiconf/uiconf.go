// Package uiconf is the part of data-entry.yaml a web UI reads, for code
// outside rela (DEC-QN21QLD). [Config] is an opaque handle on the parsed
// file with only the reads the UI needs; the section types are aliases of
// rela's own, so the UI and the server parse one definition. rela keeps the
// parser and the validation entry point.
package uiconf

import (
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
)

// ConfigFile is the name of the data-entry configuration file.
const ConfigFile = dataentryconfig.ConfigFile

// Limits on the account page text that the shell boot enforces again.
const (
	MaxAccountContactRunes  = dataentryconfig.MaxAccountContactRunes
	MaxAccountPageTextRunes = dataentryconfig.MaxAccountPageTextRunes
)

type (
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
)

// UIValidator checks the keys the UI owns. data is the file as decoded
// into cfg. It returns one message per problem; see [RegisterUIValidator].
type UIValidator func(data []byte, cfg *Config) []string

// RegisterUIValidator sets the check rela runs on the UI sections when it
// validates data-entry.yaml. Call it once, from an init function.
//
// Nil: rejected, because a nil check would let any UI section through.
func RegisterUIValidator(v UIValidator) {
	if v == nil {
		dataentryconfig.RegisterUIValidator(nil)
		return
	}
	dataentryconfig.RegisterUIValidator(func(data []byte, cfg *dataentryconfig.Config) []string {
		return v(data, New(cfg))
	})
}

// Source is what a [Config] reads. rela's parsed data-entry.yaml
// implements it.
type Source interface {
	AppSection() AppConfig
	AccountSection() *AccountConfig
	PaletteSection() *PaletteConfig
	QuickEntrySection() UISection
	FormEntityType(name string) (entityType string, ok bool)
	ListAssign(name string) (entityType string, hasAssign, ok bool)
	ActionKeys() map[string]string
}

// Config is the parsed data-entry.yaml, as a web UI sees it. Its zero
// value is a file with no sections.
type Config struct {
	src Source
}

// New returns the Config that reads src.
//
// Nil: accepted, and gives the zero Config.
func New(src Source) *Config { return &Config{src: src} }

// UnmarshalYAML decodes a data-entry.yaml document, without validating it.
func (c *Config) UnmarshalYAML(node *yaml.Node) error {
	var cfg dataentryconfig.Config
	if err := node.Decode(&cfg); err != nil {
		return err
	}
	c.src = &cfg
	return nil
}

// App is the `app:` block.
func (c *Config) App() AppConfig {
	if c == nil || c.src == nil {
		return AppConfig{}
	}
	return c.src.AppSection()
}

// Account is the `account:` block. Nil: when the file has none.
func (c *Config) Account() *AccountConfig {
	if c == nil || c.src == nil {
		return nil
	}
	return c.src.AccountSection()
}

// Palette is the `palette:` block. Nil: when the file has none.
func (c *Config) Palette() *PaletteConfig {
	if c == nil || c.src == nil {
		return nil
	}
	return c.src.PaletteSection()
}

// QuickEntry is the raw `quick_entry:` block; zero when the file has none.
func (c *Config) QuickEntry() UISection {
	if c == nil || c.src == nil {
		return UISection{}
	}
	return c.src.QuickEntrySection()
}

// FormEntityType is the entity type the named form creates, and whether
// the form exists.
func (c *Config) FormEntityType(name string) (entityType string, ok bool) {
	if c == nil || c.src == nil {
		return "", false
	}
	return c.src.FormEntityType(name)
}

// ListAssign is the entity type of the named list, whether it has an
// `assign:` block, and whether the list exists.
func (c *Config) ListAssign(name string) (entityType string, hasAssign, ok bool) {
	if c == nil || c.src == nil {
		return "", false, false
	}
	return c.src.ListAssign(name)
}

// ActionKeys maps each action id to its keyboard key.
func (c *Config) ActionKeys() map[string]string {
	if c == nil || c.src == nil {
		return nil
	}
	return c.src.ActionKeys()
}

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
