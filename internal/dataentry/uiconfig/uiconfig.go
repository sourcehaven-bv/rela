// Package uiconfig reads Deck's block of data-entry.yaml, `ui.deck:`, which
// holds `quick_entry:` and `about:`. The API config package keeps the block
// as a raw [uiconf.UISection]; this package gives it its shape and its
// checks, and registers those checks with [uiconf.RegisterUI] under the
// name "deck" so the one validation entry point still covers every key.
package uiconfig

import (
	"fmt"
	"strings"

	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// UIName is the name Deck registers under: its block is `ui.deck:`.
const UIName = "deck"

func init() {
	uiconf.RegisterUI(UIName, validate)
}

// Config is Deck's part of one data-entry.yaml.
type Config struct {
	// QuickEntry is nil when `ui.deck.quick_entry:` is not set.
	QuickEntry *QuickEntry
	About      AboutConfig
}

// deckKeys are the keys `ui.deck:` accepts.
var deckKeys = []string{"quick_entry", "about"}

// block is `ui.deck:` with each key still raw.
type block struct {
	QuickEntry uiconf.UISection `yaml:"quick_entry"`
	About      uiconf.UISection `yaml:"about"`
}

// Of decodes `ui.deck:` of cfg. The block passed validation when cfg
// loaded, so an error here means cfg was built without validation.
//
// Nil: accepted, and gives the zero Config.
func Of(cfg *uiconf.Config) (Config, error) {
	if cfg == nil {
		return Config{}, nil
	}
	return FromSection(cfg.UI(UIName))
}

// FromSection decodes sec, the `ui.deck:` block, as [Of] does.
func FromSection(sec uiconf.UISection) (Config, error) {
	out, err := decode(sec)
	if err != nil {
		sep := "."
		if strings.HasPrefix(err.Error(), ":") {
			sep = ""
		}
		return Config{}, fmt.Errorf("ui.%s%s%w", UIName, sep, err)
	}
	return out, nil
}

// decode decodes sec. An error names the key it is about, relative to
// `ui.deck:`, or starts with ":" when it is about the block.
func decode(sec uiconf.UISection) (Config, error) {
	var out Config
	var b block
	if err := sec.Decode(&b); err != nil {
		return Config{}, fmt.Errorf(": %w", err)
	}
	if !b.QuickEntry.IsZero() {
		var q QuickEntry
		if err := b.QuickEntry.Decode(&q); err != nil {
			return Config{}, fmt.Errorf("quick_entry: %w", err)
		}
		out.QuickEntry = &q
	}
	if err := b.About.Decode(&out.About); err != nil {
		return Config{}, fmt.Errorf("about: %w", err)
	}
	return out, nil
}

// validate is the [uiconf.UIValidator] of this package. Its messages are
// relative to `ui.deck:`.
func validate(sec uiconf.UISection, cfg *uiconf.Config) []string {
	ui, err := decode(sec)
	if err != nil {
		return []string{err.Error()}
	}
	errs := unknownKeys(sec)
	errs = append(errs, validateQuickEntry(ui.QuickEntry, cfg)...)
	return append(errs, validateAbout(ui.About)...)
}

// unknownKeys reports keys under `ui.deck:`, its `quick_entry:`, its
// `about:` and each about link that this package does not define. The
// decoder ignores unknown keys, so a typo such as `vers:` would silently
// show nothing.
func unknownKeys(sec uiconf.UISection) []string {
	var raw map[string]any
	if err := sec.Decode(&raw); err != nil {
		return nil
	}
	errs := uiconf.UnknownKeysIn("", raw, deckKeys)
	if q, ok := raw["quick_entry"].(map[string]any); ok {
		errs = append(errs, uiconf.UnknownKeysIn("quick_entry", q, quickEntryKeys)...)
	}
	about, _ := raw["about"].(map[string]any)
	errs = append(errs, uiconf.UnknownKeysIn("about", about, aboutKeys)...)
	return append(errs, uiconf.UnknownKeysInList("about.links", about["links"], aboutLinkKeys)...)
}
