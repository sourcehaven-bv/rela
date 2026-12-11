// Package docscli is the command layer for the standalone `rela-docs` binary:
// it resolves a Markdown manual's rela Lua islands (field tables, lifecycles,
// relation graphs, role matrices, and live `screenshot{}` captures) against a
// project's metamodel + acl.yaml.
//
// It lives outside internal/cli on purpose: it stands up a scratch server
// (internal/docssite), which the `rela` CLI does not need. The screenshot{}
// and page{} islands need a UI and a browser. Both come from the binary that
// links them, through [Root.Use]; rela itself links neither (DEC-QN21QLD).
package docscli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/docs"
	"github.com/Sourcehaven-BV/rela/internal/docssite"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// Project is the minimal read-only view docs build needs: the resolved
// metamodel and the project paths (to locate acl.yaml and the on-disk schema
// the capture server copies). appbuild.Services satisfies this via its Meta()
// and Paths() accessors — the binary supplies it at the wiring site.
type Project interface {
	Meta() *metamodel.Metamodel
	Paths() *project.Context
}

// Root is the root struct whose tags the rela-docs CLI parser reads (see
// pkg/reladocs).
type Root struct {
	Build BuildCmd `cmd:"" help:"Render a manual (Markdown with rela Lua islands) to resolved Markdown."`
}

// Use links a UI and a browser for screenshot{} and page{}. Without them
// those islands fail with the reason; api{} and every other island work.
func (r *Root) Use(ui uihost.Builder, newBrowser func() (doccapture.Capturer, error)) {
	r.Build.ui = ui
	r.Build.newBrowser = newBrowser
}

// BuildCmd is `rela-docs build <manual.md>`. It resolves the manual's Lua
// islands against the project's metamodel + acl.yaml (and a seeded in-memory
// graph the manual populates) and writes the resulting Markdown.
type BuildCmd struct {
	Manual string `arg:"" help:"Path to the manual (Markdown with rela Lua islands)."`
	Output string `name:"out" help:"Write resolved Markdown here (default: stdout)."`
	Strict bool   `help:"Fail the build if any island resolves to nothing."`

	// ui is mounted by the scratch server next to the API; nil serves none.
	ui uihost.Builder
	// newBrowser builds the browser for screenshot{} and page{}; nil means
	// this binary links none.
	newBrowser func() (doccapture.Capturer, error)

	// newCapturer overrides the capturer; set by tests, so they inject a stub
	// or force the "no browser" path without a shared global (and stay
	// t.Parallel()-safe).
	newCapturer func(*docssite.SharedProject) (docs.Capturer, error)

	// newAPIClient overrides the api{} client; set by tests.
	newAPIClient func(*docssite.SharedProject) (docs.APIClient, error)
}

// errNoBrowser is why screenshot{} and page{} cannot run in a binary that
// links no browser.
var errNoBrowser = errors.New("this rela-docs links no UI or browser, so screenshot{} and page{} " +
	"cannot run; build the manual with a rela-docs that links both")

// capturer returns the capturer: the test seam if set, otherwise the linked
// browser over the document's scratch site.
func (c *BuildCmd) capturer(shared *docssite.SharedProject) (docs.Capturer, error) {
	if c.newCapturer != nil {
		return c.newCapturer(shared)
	}
	if c.newBrowser == nil || c.ui == nil {
		return nil, errNoBrowser
	}
	browser, err := c.newBrowser()
	if err != nil {
		return nil, err
	}
	return docssite.NewCapturer(shared, browser)
}

// apiClient returns the api{} client: the test seam if set, otherwise one
// over the document's scratch site.
func (c *BuildCmd) apiClient(shared *docssite.SharedProject) (docs.APIClient, error) {
	if c.newAPIClient != nil {
		return c.newAPIClient(shared)
	}
	return docssite.NewAPIClient(shared), nil
}

// outputDir is the directory screenshot{} PNGs are written into: the output
// file's directory, or the current directory when writing to stdout.
func outputDir(out string) string {
	if out == "" {
		return "."
	}
	return filepath.Dir(out)
}

// Run resolves the manual and writes the output.
func (c *BuildCmd) Run(ctx context.Context, proj Project) error {
	// The manual is an operator-supplied path (a document, not a project
	// script), typically outside the project root — read it directly, same
	// trust boundary as `pandoc in.md -o out`.
	src, err := os.ReadFile(c.Manual)
	if err != nil {
		return fmt.Errorf("read manual: %w", err)
	}

	// Reject an --out that points at a directory up front, before any
	// (potentially expensive, browser-driven) build work — otherwise a manual
	// with screenshot{} would spin up headless Chrome and drop stray PNGs only
	// to fail at the final write.
	if info, statErr := os.Stat(c.Output); c.Output != "" && statErr == nil && info.IsDir() {
		return fmt.Errorf("--out %q is a directory", c.Output)
	}

	// acl.yaml is optional; roles_matrix degrades to a note when absent.
	var policy *acl.Policy
	policyPath := filepath.Join(proj.Paths().Root, "acl.yaml")
	if p, perr := acl.LoadPolicy(policyPath); perr == nil {
		// Validated like every other loader, so a manual cannot document a
		// role model the server refuses to boot with.
		if vErr := appbuild.ValidateACLPolicy(p, proj.Meta()); vErr != nil {
			return fmt.Errorf("acl.yaml invalid for this project: %w", vErr)
		}
		policy = p
	} else if !errors.Is(perr, os.ErrNotExist) {
		return fmt.Errorf("load acl.yaml: %w", perr)
	}

	opts := docs.Options{
		Meta:       proj.Meta(),
		Policy:     policy,
		Strict:     c.Strict,
		ProjectDir: proj.Paths().Root,
		OutDir:     outputDir(c.Output),
	}
	// ONE temp project for THIS document, shared by the api{} client and the
	// screenshot{}/page{} capturer. That sharing is what lets a figure
	// photograph what an earlier api{} island wrote — with a project each, a
	// write on one side was invisible to the other.
	//
	// It is created per Run (per document), not per process, so two manuals
	// built in the same run cannot see each other's writes. Closed here on
	// EVERY path including the error path: on the postgres build the project
	// owns a scratch schema, and a failed build must not leave one behind.
	shared := docssite.NewSharedProject(proj.Paths().Root, c.ui)
	defer func() { _ = shared.Close() }()

	// Wire a browser capturer for screenshot{} islands. If no browser is
	// available (or this build can't host the capture server — see the build-
	// tagged NewCapturer), leave it nil but keep the specific reason: a manual
	// WITHOUT screenshot{} still builds; one WITH it fails loud with the
	// actionable message. No graceful degradation.
	if capturer, capErr := c.capturer(shared); capErr == nil {
		opts.Capturer = capturer
	} else {
		opts.CapturerErr = capErr.Error()
	}
	// Same contract for api{} assertions: available or loudly absent, never
	// silently skipped. A skipped assertion looks exactly like a passing one.
	if client, apiErr := c.apiClient(shared); apiErr == nil {
		opts.APIClient = client
	} else {
		opts.APIClientErr = apiErr.Error()
	}

	rendered, err := docs.Build(ctx, string(src), opts)
	if err != nil {
		return err
	}

	if c.Output == "" {
		fmt.Print(rendered)
		return nil
	}
	// The directory check ran up front (before the build). filepath.Dir never
	// returns "" (a bare filename yields "."), so the MkdirAll is unconditional;
	// on a bare name it no-ops on the cwd.
	if mkErr := os.MkdirAll(filepath.Dir(c.Output), 0o755); mkErr != nil {
		return fmt.Errorf("create output dir: %w", mkErr)
	}
	// #nosec G703 -- c.Output is the operator-typed `--out` flag of a local CLI,
	// not request data: the trust boundary is the operator's own shell, exactly
	// as with `pandoc in.md -o out`. There is no root to contain it to — writing
	// outside any project dir is the documented purpose of the flag.
	if err := os.WriteFile(c.Output, []byte(rendered), 0o644); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	return nil
}
