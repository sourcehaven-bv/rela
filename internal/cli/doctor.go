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
	Name      string `json:"name"`
	Status    string `json:"status"`
	Detail    string `json:"detail,omitempty"`
	Hint      string `json:"hint,omitempty"`
	BlockedBy string `json:"blocked_by,omitempty"`
}

func configurationHealth(ctx context.Context, r *projectsetup.ValidateResult) []healthCheck {
	checks := []healthCheck{}
	add := func(name string, err error, absent bool, blockedBy, hint string) {
		check := healthCheck{Name: name, Status: "ok"}
		switch {
		case err != nil:
			check.Status = "error"
			check.Detail = err.Error()
			check.Hint = hint
		case absent || blockedBy != "":
			if !absent {
				check.BlockedBy = blockedBy
			}
			check.Status = "skipped"
		}
		checks = append(checks, check)
	}
	add("schema", r.MetamodelError, false, "",
		"Check YAML syntax and type declarations in schema.yaml (metamodel.yaml in older projects).")
	schemaBlock := ""
	if r.Metamodel == nil {
		schemaBlock = "schema"
	}
	blocked := schemaBlock != ""
	var compilerErr error
	if !blocked {
		if problems := appbuild.CheckSchemaCompiles(r.Metamodel, memstore.New()); len(problems) > 0 {
			compilerErr = errors.New(strings.Join(problems, "\n"))
		}
	}
	add("schema expressions", compilerErr, false, schemaBlock,
		"Check field names and operand types in the failing schema.yaml expression.")
	add("app", r.DataEntryError, r.DataEntrySkipped && !blocked, schemaBlock,
		"Check the reported app.yaml entry and its references to schema.yaml.")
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
	add("acl", err, missing, schemaBlock,
		"Check acl.yaml role grants against the declared types, faces and properties.")
	flowBlock := schemaBlock
	if flowBlock == "" && err != nil {
		flowBlock = "acl"
	}

	var warnings []string
	if !absent && flowBlock == "" && flowErr == nil {
		warnings, flowErr = workflowHealth(ctx, loader, meta, policy, flowData)
	}
	add("flows", flowErr, absent, flowBlock,
		"Check flows.yaml against schema.yaml and run rela flow validate for individual problems.")
	if len(warnings) > 0 {
		flowCheck := &checks[len(checks)-1]
		flowCheck.Detail = strings.TrimSpace(flowCheck.Detail + "\nwarning: " + strings.Join(warnings, "\nwarning: "))
	}
	add("mail templates", r.MailTemplatesError, !r.MailTemplatesPresent, schemaBlock,
		"Check mail-templates.yaml and the referenced template files.")
	scheduleBlock := schemaBlock
	if r.SchedulerBlocks.SchedulesBlockedByMail {
		scheduleBlock = "mail templates"
	}
	add("schedules", r.SchedulesError, false, scheduleBlock,
		"Check schedules.yaml task definitions and referenced mail template names.")
	add("connections", r.ConnectionsError, false, "",
		"Check connection names and required settings in connections.yaml.")
	subscriptionBlock := schemaBlock
	if r.SchedulerBlocks.SubscriptionsBlockedBySchedules {
		subscriptionBlock = "schedules"
	}
	add("subscriptions", r.SubscriptionsError, false, subscriptionBlock,
		"Check subscriptions.yaml feed mappings, entity types and template references.")
	add("remotes", r.RemotesError, false, schemaBlock,
		"Check remotes.yaml for invalid source URLs and missing mapping references.")
	add("imports", r.ImportsError, false, schemaBlock,
		"Check the mapping in imports/ against the target types and properties in schema.yaml.")
	add("transform read paths", r.TransformsError, false, schemaBlock,
		"Check that sandbox.read paths in schema.yaml exist within the allowed project directories.")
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
			if check.Hint != "" {
				out.WriteMessage("         %s", check.Hint)
			}
			if check.BlockedBy != "" {
				out.WriteMessage("         Fix %s first and rerun rela doctor.", check.BlockedBy)
			}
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
