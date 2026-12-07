package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// UpdateCmd updates an existing entity.
type UpdateCmd struct {
	ID string `arg:"" help:"Entity ID."`
	// Title writes the literal "title" property. Unlike the removed
	// `create -t` flag (which wrote GetPrimaryProperty()'s resolved
	// property), update never targeted the display property — so it stays.
	// `create` deliberately has no -t: the display property may be a derived
	// multi-property template (TKT-2SVA3L); use `-P <prop>=` there instead.
	Title       string   `short:"t" help:"New title."`
	Status      string   `short:"s" help:"New status."`
	Priority    string   `short:"p" help:"New priority."`
	Description string   `short:"d" help:"New description."`
	Property    []string `short:"P" help:"Set a property (format: key=value, can be repeated)."`
	// Unset removes a property outright. Distinct from `-P key=`, which
	// sets the EMPTY STRING and always has — changing that silently would
	// break existing scripts, so removal gets its own flag.
	Unset     []string `short:"U" help:"Remove a property entirely (can be repeated). Differs from -P key=, which sets an empty value."`
	Body      string   `short:"b" help:"Markdown body content for the entity."`
	BodyFile  string   `name:"body-file" short:"B" help:"Read body content from file (use - for stdin)."`
	ClearBody bool     `name:"clear-body" help:"Remove the entity's markdown body."`
	Strict    bool     `help:"Exit with status 1 if soft validation warnings are surfaced."`
	Rows      string   `help:"Row ops for rows properties as JSON: {\"prop\":[{\"op\":\"update\",\"key\":\"k\",\"values\":{...}}]}."`
	RowsFile  string   `name:"rows-file" help:"Read the --rows JSON from a file (use - for stdin)."`
}

// Run dispatches `rela update <id>`.
func (c *UpdateCmd) Run(ctx context.Context, svc *writeServices) error {
	// A targeted patch: name only the flags the operator passed. Properties
	// that go unmentioned are preserved by the manager, so `rela update` can
	// no longer clobber state it never read (TKT-80EWGM).
	patch := entity.Patch{Properties: map[string]any{}}

	for _, prop := range c.Property {
		key, value, parseErr := parsePropertyFlag(prop)
		if parseErr != nil {
			return parseErr
		}
		patch.Properties[key] = value
	}
	patch.MetaUnset = append(patch.MetaUnset, c.Unset...)

	for key, value := range map[string]string{
		"title":       c.Title,
		"status":      c.Status,
		"priority":    c.Priority,
		"description": c.Description,
	} {
		if value != "" {
			patch.Properties[key] = value
		}
	}

	// Check the FLAGS, not the resolved content: `--clear-body -B empty.md`
	// is just as contradictory as `--clear-body -b text`, and testing the
	// content would let the empty-file case through silently.
	if c.ClearBody && (c.Body != "" || c.BodyFile != "") {
		return errors.New("--clear-body cannot be combined with -b/--body or -B/--body-file")
	}

	if c.Rows != "" || c.RowsFile != "" {
		rows, err := c.rowOps(patch)
		if err != nil {
			return err
		}
		patch.Rows = rows
	}

	bodyContent, err := c.getBodyContent()
	if err != nil {
		return err
	}
	switch {
	case c.ClearBody:
		patch.Content = new("")
	case c.BodyFile != "":
		// An explicitly-supplied file wins even when it is empty or all
		// whitespace: the operator named a source, so honor it rather than
		// silently degrading to "no updates specified". Use --clear-body to
		// clear deliberately.
		patch.Content = &bodyContent
	case bodyContent != "":
		patch.Content = &bodyContent
	}

	if patch.IsEmpty() {
		return errors.New("no updates specified")
	}

	ref, err := writeTarget(ctx, svc.Store, svc.Families, svc.World, c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return &entityNotFoundError{ID: c.ID}
	}
	if err != nil {
		return err
	}
	result, err := svc.EntityManager.PatchEntity(ctx, entity.FormatStateRef(ref.ID, ref.Face), patch)
	if err != nil {
		if errors.Is(err, entitymanager.ErrEntityNotFound) {
			return &entityNotFoundError{ID: c.ID}
		}
		if errors.Is(err, entitymanager.ErrRowOp) {
			return fmt.Errorf("--rows: %w; nothing was written", err)
		}
		return err
	}

	printValidationWarnings(result.Warnings)
	for _, warning := range result.AutomationWarnings {
		out.WriteWarning("Automation: %s", warning)
	}
	for _, errMsg := range result.AutomationErrors {
		out.WriteWarning("Automation error: %s", errMsg)
	}
	for _, rel := range result.RelationsCreated {
		out.WriteInfo("Automation created relation: %s --%s--> %s", rel.From, rel.Type, rel.To)
	}

	out.WriteSuccess("Updated %s", c.ID)

	if c.Strict && len(result.Warnings) > 0 {
		return errStrictWarnings
	}
	return nil
}

func (c *UpdateCmd) getBodyContent() (string, error) {
	if c.Body != "" && c.BodyFile != "" {
		return "", errors.New("cannot specify both --body and --body-file")
	}
	if c.Body != "" {
		return c.Body, nil
	}
	if c.BodyFile != "" {
		var content []byte
		var err error
		if c.BodyFile == "-" {
			content, err = io.ReadAll(os.Stdin)
		} else {
			content, err = os.ReadFile(c.BodyFile)
		}
		if err != nil {
			return "", fmt.Errorf("failed to read body file: %w", err)
		}
		return strings.TrimSpace(string(content)), nil
	}
	return "", nil
}

// rowOps reads --rows or --rows-file. A property named by both the row ops
// and -P/-U is refused here too, before any read, so the message names the
// flags; the manager enforces the same rule for every surface.
// --rows-file - may not share stdin with --body-file -.
func (c *UpdateCmd) rowOps(patch entity.Patch) (map[string][]entity.RowOp, error) {
	if c.Rows != "" && c.RowsFile != "" {
		return nil, errors.New("cannot specify both --rows and --rows-file")
	}
	if c.RowsFile == "-" && c.BodyFile == "-" {
		return nil, errors.New("--rows-file - and --body-file - cannot both read stdin")
	}
	data := []byte(c.Rows)
	switch {
	case c.RowsFile == "-":
		var err error
		if data, err = io.ReadAll(os.Stdin); err != nil {
			return nil, fmt.Errorf("read rows from stdin: %w", err)
		}
	case c.RowsFile != "":
		var err error
		if data, err = os.ReadFile(c.RowsFile); err != nil {
			return nil, fmt.Errorf("read rows file: %w", err)
		}
	}
	rows, err := entity.DecodeRowOpsJSON(data)
	if err != nil {
		return nil, fmt.Errorf("--rows: %w", err)
	}
	for name := range rows {
		if _, set := patch.Properties[name]; set || slices.Contains(patch.MetaUnset, name) {
			return nil, fmt.Errorf("--rows: %q is also set or unset by -P/-U", name)
		}
	}
	return rows, nil
}
