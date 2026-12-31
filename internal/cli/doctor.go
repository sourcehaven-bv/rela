package cli

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/config"
	relaerrors "github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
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
	var compilerErr error
	if !blocked {
		if problems := appbuild.CheckSchemaCompiles(r.Metamodel, memstore.New()); len(problems) > 0 {
			compilerErr = errors.New(strings.Join(problems, "\n"))
		}
	}
	add("schema expressions", compilerErr, blocked)
	add("app", r.DataEntryError, blocked || r.DataEntrySkipped)
	var policy *acl.Policy
	loader := config.NewFSLoader(storage.NewSafeFS(storage.NewOsFS()), r.ProjectRoot)
	meta := r.Metamodel
	flowData, flowErr := loader.Load(ctx, flowcfg.FileName)
	absent := errors.Is(flowErr, os.ErrNotExist)
	if absent {
		flowErr = nil
	} else if flowErr == nil && !blocked {
		augmented, augmentErr := appbuild.WithFlowRuns(flowData, meta)
		flowErr = augmentErr
		if flowErr == nil {
			meta = augmented
		}
	}
	data, err := loader.Load(ctx, "acl.yaml")
	missing := errors.Is(err, os.ErrNotExist)
	if missing {
		err = nil
	} else if err == nil {
		policy, err = acl.ParsePolicy(data, "acl.yaml")
		if err == nil && !blocked {
			err = appbuild.ValidateACLPolicy(policy, meta)
		}
	}
	add("acl", err, blocked || missing)
	flowsBlocked := blocked || absent || err != nil
	var warnings []string
	if !flowsBlocked && flowErr == nil {
		warnings, flowErr = workflowHealth(ctx, loader, meta, policy, flowData)
	}
	add("flows", flowErr, flowsBlocked)
	if len(warnings) > 0 {
		flowCheck := &checks[len(checks)-1]
		flowCheck.Detail = strings.TrimSpace(flowCheck.Detail + "\nwarning: " + strings.Join(warnings, "\nwarning: "))
	}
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

// workflowHealth compiles one copy of flows.yaml without executing a step.
func workflowHealth(
	ctx context.Context, loader config.Loader, meta *metamodel.Metamodel, policy *acl.Policy, data []byte,
) ([]string, error) {
	flows, err := flowcfg.Parse(data, meta, policy)
	if err != nil {
		return nil, err
	}
	triggerErr := appbuild.CheckTriggerData(data, meta, nil, policy) //nolint:contextcheck // Compiler bounds git.
	warnings, hookErr := appbuild.CheckHookData(ctx, data, meta, policy, loader)
	for _, warning := range flows.Warnings() {
		warnings = append(warnings, warning.String())
	}
	stepErr := appbuild.CheckFlowDataEntry(ctx, flows, loader, meta)
	return warnings, errors.Join(triggerErr, hookErr, stepErr)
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
