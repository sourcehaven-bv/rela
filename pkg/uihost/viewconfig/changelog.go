// Package viewconfig holds the presentation settings shared by entity views and their readers.
package viewconfig

import "time"

// ChangeLog shapes the change log on one entity type's page
// (TKT-60J7BMC). It is presentation only: it can leave records out or
// combine them, never show one the ACL hides.
//
// Nil: accepted. A nil *ChangeLog shows every record the reader may
// see, one entry per record, with values.
type ChangeLog struct {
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

// CombineDuration returns the parsed [ChangeLog.CombineWithin], or 0
// for none. The value was validated at load, so a parse error reads as 0.
func (c *ChangeLog) CombineDuration() time.Duration {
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
func (c *ChangeLog) ValuesShown() bool {
	return c == nil || c.ShowValues == nil || *c.ShowValues
}
