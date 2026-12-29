package cli

import (
	"context"
	"errors"
	"os"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/config"
	relaerrors "github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

type DoctorCmd struct{}

type healthCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func configurationHealth(ctx context.Context, r *projectsetup.ValidateResult) []healthCheck {
	checks := []healthCheck{}
	add := func(name string, err error, skip bool) {
		check := healthCheck{Name: name, Status: "ok"}
		switch {
		case err != nil:
			check.Status = "error"
			check.Detail = err.Error()
		case skip:
			check.Status = "skipped"
		}
		checks = append(checks, check)
	}
	add("schema", r.MetamodelError, false)
	blocked := r.Metamodel == nil
	add("app", r.DataEntryError, blocked || r.DataEntrySkipped)
	loader := config.NewFSLoader(storage.NewSafeFS(storage.NewOsFS()), r.ProjectRoot)
	data, err := loader.Load(ctx, "acl.yaml")
	missing := errors.Is(err, os.ErrNotExist)
	if missing {
		err = nil
	} else if err == nil {
		policy, parseErr := acl.ParsePolicy(data, "acl.yaml")
		err = parseErr
		if err == nil && !blocked {
			err = appbuild.ValidateACLPolicy(policy, r.Metamodel)
		}
	}
	add("acl", err, blocked || missing)
	add("mail templates", r.MailTemplatesError, blocked || !r.MailTemplatesPresent)
	schedulesBlocked := blocked || r.MailTemplatesError != nil
	add("schedules", r.SchedulesError, schedulesBlocked)
	add("connections", r.ConnectionsError, false)
	add("subscriptions", r.SubscriptionsError, schedulesBlocked || r.SchedulesError != nil)
	add("remotes", r.RemotesError, blocked)
	add("imports", r.ImportsError, blocked)
	add("transform read paths", r.TransformsError, blocked)
	return checks
}

func (c *DoctorCmd) Run(ctx context.Context) error {
	dir := projectPath
	if dir == "" {
		dir = os.Getenv("RELA_PROJECT")
	}
	result, err := projectsetup.Validate(ctx, dir)
	if err != nil {
		return err
	}
	checks := configurationHealth(ctx, result)
	failed := false
	for _, check := range checks {
		failed = failed || check.Status == "error"
		if out.Format != output.FormatJSON && (!quiet || check.Status == "error") {
			out.WriteMessage("%-8s %s %s", check.Status, check.Name, check.Detail)
		}
	}
	if out.Format == output.FormatJSON {
		if err := writeConfigJSON(checks); err != nil {
			return err
		}
	}
	if failed {
		return relaerrors.NewExitError(exitValidationFailed)
	}
	return nil
}
