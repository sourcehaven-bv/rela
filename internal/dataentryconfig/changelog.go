package dataentryconfig

import (
	"fmt"
	"strings"
	"time"
)

// The bounds of [ChangeLogConfig.CombineWithin].
const (
	minChangeLogCombine = time.Second
	maxChangeLogCombine = 24 * time.Hour
)

// ChangeLogConfig shapes the change log on one entity type's page
// (TKT-60J7BMC). It is presentation only: it can leave records out or
// combine them, never show one the ACL hides.
//
// Nil: accepted. A nil *ChangeLogConfig shows every record the reader may
// see, one entry per record, with values.
type ChangeLogConfig struct {
	// CombineWithin combines consecutive updates of the entity by the same
	// user and tool into one entry while the entry spans at most this
	// duration. Empty or "0" means no combining.
	CombineWithin string `yaml:"combine_within,omitempty" json:"combine_within,omitempty"`

	// HideProperties are left out of update entries. An update that changed
	// only these properties is left out. A name the type does not declare
	// is allowed: undeclared properties change too.
	HideProperties []string `yaml:"hide_properties,omitempty" json:"hide_properties,omitempty"`

	// HideSystem leaves out writes by reserved identities: `system:*`,
	// `integration:*` and identity provider webhooks.
	HideSystem bool `yaml:"hide_system,omitempty" json:"hide_system,omitempty"`

	// ShowValues shows the old and new value of each changed property the
	// reader may see, where the audit log kept them. Nil means shown.
	ShowValues *bool `yaml:"show_values,omitempty" json:"show_values,omitempty"`
}

// CombineDuration returns the parsed [ChangeLogConfig.CombineWithin], or 0
// for none. The value was validated at load, so a parse error reads as 0.
func (c *ChangeLogConfig) CombineDuration() time.Duration {
	if c == nil || c.CombineWithin == "" || c.CombineWithin == "0" {
		return 0
	}
	d, err := time.ParseDuration(c.CombineWithin)
	if err != nil {
		return 0
	}
	return d
}

// ValuesShown reports whether entries carry old and new values.
func (c *ChangeLogConfig) ValuesShown() bool {
	return c == nil || c.ShowValues == nil || *c.ShowValues
}

// validateChangeLog checks one type's change_log block.
func validateChangeLog(entityType string, c *ChangeLogConfig) []string {
	if c == nil {
		return nil
	}
	var errs []string
	if c.CombineWithin != "" && c.CombineWithin != "0" {
		d, err := time.ParseDuration(c.CombineWithin)
		switch {
		case err != nil:
			errs = append(errs, fmt.Sprintf(
				"entity_views[%q]: change_log.combine_within %q is not a duration such as 10m",
				entityType, c.CombineWithin))
		case d < minChangeLogCombine || d > maxChangeLogCombine:
			errs = append(errs, fmt.Sprintf(
				"entity_views[%q]: change_log.combine_within must be from %s to %s, got %s",
				entityType, minChangeLogCombine, maxChangeLogCombine, c.CombineWithin))
		}
	}
	for _, prop := range c.HideProperties {
		if prop == "" || strings.HasPrefix(prop, "_") {
			errs = append(errs, fmt.Sprintf(
				"entity_views[%q]: change_log.hide_properties may not name %q: "+
					"managed properties are never listed", entityType, prop))
		}
	}
	return errs
}
