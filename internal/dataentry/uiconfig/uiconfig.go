// Package uiconfig reads the keys of data-entry.yaml that only the web UI
// uses: `quick_entry:` and `app.about:`. The API config package keeps them
// as raw [uiconf.UISection] blocks; this package gives them their
// shape and their checks, and registers those checks with
// [uiconf.RegisterUIValidator] so the one validation entry point
// still covers every key.
package uiconfig

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

func init() {
	uiconf.RegisterUIValidator(validate)
}

// Config is the UI part of one data-entry.yaml.
type Config struct {
	// QuickEntry is nil when `quick_entry:` is not set.
	QuickEntry *QuickEntry
	About      AboutConfig
}

// Of decodes the UI sections of cfg. The sections passed validation when
// cfg loaded, so an error here means cfg was built without
// [uiconf.ValidateConfig].
func Of(cfg *uiconf.Config) (Config, error) {
	var out Config
	if cfg == nil {
		return out, nil
	}
	if qe := cfg.QuickEntry(); !qe.IsZero() {
		var q QuickEntry
		if err := qe.Decode(&q); err != nil {
			return Config{}, fmt.Errorf("quick_entry: %w", err)
		}
		out.QuickEntry = &q
	}
	if err := cfg.App().About.Decode(&out.About); err != nil {
		return Config{}, fmt.Errorf("app.about: %w", err)
	}
	return out, nil
}

// validate is the [uiconf.UIValidator] of this package.
func validate(data []byte, cfg *uiconf.Config) []string {
	ui, err := Of(cfg)
	if err != nil {
		return []string{err.Error()}
	}
	errs := validateQuickEntry(ui.QuickEntry, cfg)
	errs = append(errs, validateAbout(ui.About)...)
	return append(errs, aboutUnknownKeys(data)...)
}

// aboutUnknownKeys reports keys under `app.about:` that it does not define.
// The decoder ignores unknown nested keys, so a typo such as `vers:`
// would silently show nothing.
func aboutUnknownKeys(data []byte) []string {
	var raw struct {
		App struct {
			About map[string]any `yaml:"about"`
		} `yaml:"app"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil
	}
	errs := uiconf.UnknownKeysIn("app.about", raw.App.About, aboutKeys)
	return append(errs, uiconf.UnknownKeysInList("app.about.links", raw.App.About["links"], aboutLinkKeys)...)
}
