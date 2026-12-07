package dataentryconfig

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

// UISection is one `ui.<name>:` block of data-entry.yaml, owned by the UI
// of that name. This package keeps it as raw YAML and leaves its shape and
// its checks to the UI, so the API does not depend on UI settings. Every
// decode of a [Config] captures it. The node is not changed after the
// decode. It has no JSON form: [Config] leaves it out.
type UISection struct {
	node *yaml.Node
}

// UnmarshalYAML keeps the raw node.
func (s *UISection) UnmarshalYAML(n *yaml.Node) error {
	c := *n
	s.node = &c
	return nil
}

// MarshalYAML writes the raw node back unchanged.
func (s UISection) MarshalYAML() (any, error) {
	return s.node, nil
}

// IsZero reports whether the block is absent or null.
func (s UISection) IsZero() bool {
	return s.node == nil || s.node.Tag == "!!null"
}

// Decode decodes the block into v. An absent block leaves v unchanged.
func (s UISection) Decode(v any) error {
	if s.IsZero() {
		return nil
	}
	return s.node.Decode(v)
}

// isMapping reports whether the block is a YAML mapping.
func (s UISection) isMapping() bool {
	return s.node != nil && s.node.Kind == yaml.MappingNode
}

// UIValidator checks one UI's `ui.<name>:` block. sec is zero when the
// file has none. cfg is the whole file, for cross-references. It returns
// one message per problem, each starting with a path relative to the
// block, such as "quick_entry: form is required", or with ":" for the
// block itself. rela prefixes "ui.<name>" (and a dot before a path).
type UIValidator func(sec UISection, cfg *Config) []string

// registeredUI is the UI linked into this build.
type registeredUI struct {
	name     string
	validate UIValidator
}

var linkedUI atomic.Pointer[registeredUI]

var uiNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// validUIName reports whether name may key a `ui:` block.
func validUIName(name string) bool { return uiNamePattern.MatchString(name) }

// RegisterUI links the UI called name into this build: [ValidateConfig]
// runs v on `ui.<name>:`. A UI's config package calls it once at init. It
// panics on a bad name, a nil v, or a second call.
//
// Nil: rejected — a nil check would let the UI's block through.
func RegisterUI(name string, v UIValidator) {
	if !validUIName(name) {
		panic(fmt.Sprintf("dataentryconfig: bad UI name %q", name))
	}
	if v == nil {
		panic("dataentryconfig: nil UIValidator")
	}
	if !linkedUI.CompareAndSwap(nil, &registeredUI{name: name, validate: v}) {
		panic("dataentryconfig: a UI is already registered")
	}
}

// movedUIKeys lists each key that moved under `ui:`, with its new place. The
// ui-sections migration moves them; one left behind means both places are
// set, so validation refuses it rather than pick one.
var movedUIKeys = []struct{ path, to string }{
	{"quick_entry", "ui.deck.quick_entry"},
	{"app.about", "ui.deck.about"},
}

// movedTopLevelKeys are the moved keys at the top level, which
// [checkUnknownKeys] leaves to [checkMovedUIKeys].
var movedTopLevelKeys = map[string]bool{"quick_entry": true}

// validateUISections checks the `ui:` blocks against the UI this build
// links, if any.
func validateUISections(data []byte, cfg *Config) []string {
	return checkUISections(linkedUI.Load(), data, cfg)
}

// checkUISections refuses the moved keys and bad UI names, and runs ui's
// validator on its own block. Blocks of other UIs are not checked. Nil ui:
// accepted, meaning no UI is linked.
func checkUISections(ui *registeredUI, data []byte, cfg *Config) []string {
	errs := checkMovedUIKeys(data)
	for _, name := range slices.Sorted(maps.Keys(cfg.UI)) {
		sec := cfg.UI[name]
		switch {
		case !validUIName(name):
			errs = append(errs, fmt.Sprintf("ui: UI name %q must match %s", name, uiNamePattern))
		case !sec.IsZero() && !sec.isMapping():
			errs = append(errs, fmt.Sprintf("ui.%s: must be a mapping", name))
		}
	}
	if ui == nil {
		return errs
	}
	sec := cfg.UI[ui.name]
	if !sec.IsZero() && !sec.isMapping() {
		return errs
	}
	for _, msg := range ui.validate(sec, cfg) {
		errs = append(errs, prefixUIMessage(ui.name, msg))
	}
	return errs
}

// prefixUIMessage puts the block's path before a message from the
// validator of the UI called name.
func prefixUIMessage(name, msg string) string {
	if strings.HasPrefix(msg, ":") {
		return "ui." + name + msg
	}
	return "ui." + name + "." + msg
}

// checkMovedUIKeys refuses each key of [movedUIKeys] that is still set.
func checkMovedUIKeys(data []byte) []string {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil
	}
	var errs []string
	for _, k := range movedUIKeys {
		if hasPath(raw, k.path) {
			errs = append(errs, fmt.Sprintf("%s: moved to %s; run 'rela migrate', or merge it there by hand "+
				"when both are set", k.path, k.to))
		}
	}
	return errs
}

// hasPath reports whether the dotted path of map keys is present in m.
func hasPath(m map[string]any, path string) bool {
	var cur any = m
	for key := range strings.SplitSeq(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		if cur, ok = mm[key]; !ok {
			return false
		}
	}
	return true
}

// uiSectionWarnings notes each `ui.<name>:` block this build does not
// check.
func uiSectionWarnings(cfg *Config) []string {
	return uncheckedUISections(linkedUI.Load(), cfg)
}

// uncheckedUISections lists the set blocks ui does not check: all of them
// when ui is nil, else every block of another name.
func uncheckedUISections(ui *registeredUI, cfg *Config) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(cfg.UI)) {
		switch {
		case cfg.UI[name].IsZero() || !validUIName(name):
		case ui == nil:
			out = append(out, fmt.Sprintf("ui.%s: not checked by this build", name))
		case ui.name != name:
			out = append(out, fmt.Sprintf("ui.%s: no UI named %s is linked; this block is not checked", name, name))
		}
	}
	return out
}

// UnknownKeysIn reports the keys of m that valid does not list, each
// prefixed with prefix, in the format every unknown-key check uses.
func UnknownKeysIn(prefix string, m map[string]any, valid []string) []string {
	return unknownKeysIn(prefix, m, valid)
}

// UnknownKeysInList applies [UnknownKeysIn] to every map in the YAML list
// v, naming each by its index.
func UnknownKeysInList(prefix string, v any, valid []string) []string {
	return unknownKeysInList(prefix, v, valid)
}
