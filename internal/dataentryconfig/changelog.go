package dataentryconfig

import (
	"fmt"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/pkg/uihost/viewconfig"
)

// The bounds of [viewconfig.ChangeLog.CombineWithin].
const (
	minChangeLogCombine = time.Second
	maxChangeLogCombine = 24 * time.Hour
)

// validateChangeLog checks one type's change_log block.
func validateChangeLog(entityType string, c *viewconfig.ChangeLog) []string {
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
