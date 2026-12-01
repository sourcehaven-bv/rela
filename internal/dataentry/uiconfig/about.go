package uiconfig

import (
	"fmt"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
)

// AboutConfig is `app.about:` in data-entry.yaml: what the About dialog in
// the sidebar footer shows besides the app name and description. Both keys
// are optional. The About button shows when the description, the version or
// a link is set, so a deployment with none of them has no empty dialog.
//
// It is display data the operator writes for every user, served on
// `/api/v1/_config` like the rest of the configuration. rela adds no build
// version of its own: what the operator puts here is what users see.
type AboutConfig struct {
	// Version is a free-text version of the deployment, such as "2026.11"
	// or a release name. Empty shows no version line.
	Version string `yaml:"version,omitempty"`
	// Links are shown in order, each opening in a new tab: help pages,
	// terms, a privacy statement, a support address.
	Links []AboutLink `yaml:"links,omitempty"`
}

// AboutLink is one link of [AboutConfig]. URL is a root-relative path or an
// https URL, checked at load like the account links.
type AboutLink struct {
	Label string `yaml:"label"`
	URL   string `yaml:"url"`
}

// aboutKeys and aboutLinkKeys are the keys `app.about:` and each of its
// links accept.
var (
	aboutKeys     = []string{"version", "links"}
	aboutLinkKeys = []string{"label", "url"}
)

// validateAbout checks `app.about:`: every link has a label and a URL that
// is a path on this host or an https URL
// ([dataentryconfig.ValidAccountLink]).
func validateAbout(a AboutConfig) []string {
	var errs []string
	for i, l := range a.Links {
		if strings.TrimSpace(l.Label) == "" {
			errs = append(errs, fmt.Sprintf("app.about.links[%d]: label is required", i))
		}
		if !dataentryconfig.ValidAccountLink(l.URL) {
			errs = append(errs, fmt.Sprintf("app.about.links[%d].url: %q must be a path starting with / "+
				"or an https:// URL", i, l.URL))
		}
	}
	return errs
}

// ServedLinks returns the links that pass the load-time rule. A config
// built without validation can still hold a bad link, and the About dialog
// puts each URL in an href, so a link that fails is dropped rather than
// served.
func (a AboutConfig) ServedLinks() []AboutLink {
	var out []AboutLink
	for _, l := range a.Links {
		if strings.TrimSpace(l.Label) != "" && dataentryconfig.ValidAccountLink(l.URL) {
			out = append(out, l)
		}
	}
	return out
}
