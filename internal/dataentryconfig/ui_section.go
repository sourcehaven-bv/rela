package dataentryconfig

import (
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

// UISection is a block of data-entry.yaml whose values only the web UI
// reads, such as `quick_entry:`. This package keeps it as raw YAML and
// leaves its shape and its checks to the UI, so the API does not depend on
// UI settings. Every decode of a [Config] captures it. The node is not
// changed after the decode. It has no JSON form: [Config] leaves it out.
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

// UIValidator checks the UI sections of a data-entry.yaml. data is the
// file as decoded into cfg. It returns one message per problem.
type UIValidator func(data []byte, cfg *Config) []string

var uiValidator atomic.Pointer[UIValidator]

// RegisterUIValidator sets the check [ValidateConfig] runs on the UI
// sections. The web UI's config package calls it once at init.
//
// Nil: rejected — a nil check would let any UI section through.
func RegisterUIValidator(v UIValidator) {
	if v == nil {
		panic("dataentryconfig: nil UIValidator")
	}
	if !uiValidator.CompareAndSwap(nil, &v) {
		panic("dataentryconfig: UIValidator registered twice")
	}
}

// uiSections names each UI section of cfg by its YAML path.
func uiSections(cfg *Config) map[string]UISection {
	return map[string]UISection{
		"quick_entry": cfg.QuickEntry,
		"app.about":   cfg.App.About,
	}
}

// validateUISections runs the registered [UIValidator]. Without one, a set
// UI section is an error rather than accepted unchecked.
func validateUISections(data []byte, cfg *Config) []string {
	if v := uiValidator.Load(); v != nil {
		return (*v)(data, cfg)
	}
	var errs []string
	for path, s := range uiSections(cfg) {
		if !s.IsZero() {
			errs = append(errs, path+": this build has no web UI to check this key")
		}
	}
	return errs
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
