package docssite

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/docs"
	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
)

// Capturer implements docs.Capturer and docs.PageInspector over the
// document's [SharedProject] and a browser. It acquires the scratch site
// (seeded up to the island), checks the role, and hands the browser the
// site's URL and a [doccapture.Shot].
type Capturer struct {
	shared  *SharedProject
	browser doccapture.Capturer
}

var (
	_ docs.Capturer      = (*Capturer)(nil)
	_ docs.PageInspector = (*Capturer)(nil)
)

// NewCapturer joins the document's shared project to a browser.
//
// Nil: shared and browser are rejected — a capturer without either cannot
// render anything.
func NewCapturer(shared *SharedProject, browser doccapture.Capturer) (*Capturer, error) {
	if shared == nil {
		return nil, errors.New("docssite.NewCapturer: a SharedProject is required — it is the " +
			"document-scoped temp project the api{} client also uses")
	}
	if browser == nil {
		return nil, errors.New("docssite.NewCapturer: a browser capturer is required")
	}
	return &Capturer{shared: shared, browser: browser}, nil
}

// Capture renders one screenshot and writes the PNG, returning its path.
func (c *Capturer) Capture(ctx context.Context, spec docs.CaptureSpec) (string, error) {
	base, err := c.shared.Site(ctx, spec)
	if err != nil {
		return "", err
	}
	return c.browser.Capture(ctx, base, spec.Shot())
}

// Inspect renders the page spec describes and returns the text of every
// element in the named region.
func (c *Capturer) Inspect(ctx context.Context, spec docs.CaptureSpec, region string) ([]string, error) {
	base, err := c.shared.Site(ctx, spec)
	if err != nil {
		return nil, err
	}
	return c.browser.Inspect(ctx, base, spec.Shot(), region)
}

// Close tears down the browser only. The project belongs to the document's
// SharedProject, which the api{} client may still use; the wiring site
// closes it when the document finishes.
func (c *Capturer) Close() error {
	return c.browser.Close()
}
