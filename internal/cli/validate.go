package cli

import (
	"context"
	stderrors "errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/analysis"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
	"github.com/Sourcehaven-BV/rela/internal/schema"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

// metamodelAccessor is the narrow consumer-side interface validate
// needs from a metamodel.
type metamodelAccessor interface {
	HasEntityType(entityType string) bool
	HasValidationRule(ruleName string) bool
}

// Known check types.
const (
	checkCardinality = "cardinality"
	checkProperties  = "properties"
	checkValidations = "validations"
	checkAll         = "all"
)

// Exit codes for `rela validate`. The three outcomes are distinct
// because they call for different actions, and conflating the last two
// is what BUG-NEQRY2 / BUG-4KPN2M were about: a run that could not read
// its input used to be indistinguishable from a clean one.
//
//	0 — every rule was evaluated over the whole project, and all passed.
//	1 — every rule was evaluated, and at least one violation was found.
//	2 — some input could not be read, so the run is INCOMPLETE. Whether
//	    the entities that were read are clean is not the question: rules
//	    that never saw the unreadable entities cannot have passed on
//	    them. Fix the named files and re-run.
//
// Exit 2 takes precedence over exit 1: an incomplete run cannot report a
// trustworthy violation count, so the incompleteness is the finding to
// act on first.
const (
	exitValidationFailed  = 1
	exitValidationPartial = 2
)

// ValidateCmd validates project configuration files.
type ValidateCmd struct {
	Check []string `help:"Run validation checks: cardinality, properties, validations, all, or validations:filter."`
}

// Run dispatches `rela validate`.
func (c *ValidateCmd) Run(ctx context.Context) error {
	startDir := projectPath
	if startDir == "" {
		startDir = os.Getenv("RELA_PROJECT")
	}

	result, err := projectsetup.Validate(ctx, startDir)
	if err != nil {
		return err
	}

	hasErrors := false
	if !quiet {
		fmt.Println("Validating schema...")
	}
	if result.MetamodelError != nil {
		fmt.Printf("  ✗ %v\n", result.MetamodelError)
		hasErrors = true
	} else if !quiet {
		fmt.Println("  ✓ schema is valid")
	}
	hasErrors = reportDataEntryValidation(result, hasErrors)
	hasErrors = reportRealtimeValidation(ctx, result, hasErrors)
	hasErrors = reportFlowsValidation(ctx, result, hasErrors)
	for _, item := range []struct {
		name string
		err  error
	}{
		{"mail templates", result.MailTemplatesError}, {"schedules", result.SchedulesError},
		{"connections", result.ConnectionsError}, {"subscriptions", result.SubscriptionsError},
		{"remotes", result.RemotesError}, {"imports", result.ImportsError},
		{"transform read paths", result.TransformsError},
	} {
		if item.err != nil {
			fmt.Printf("  ✗ %s: %v\n", item.name, item.err)
			hasErrors = true
		} else if !quiet {
			fmt.Printf("  ✓ %s are valid\n", item.name)
		}
	}
	hasErrors = reportClassificationValidation(result, hasErrors)
	if result.MailTemplatesPresent && !hasErrors {
		failed, mailErr := validateMailRecipients(ctx, result.ProjectRoot)
		if mailErr != nil {
			return mailErr
		}
		hasErrors = failed
	}

	if len(c.Check) == 0 {
		if hasErrors {
			fmt.Println("\nValidation failed.")
			return errors.NewExitError(1)
		}
		if !quiet {
			fmt.Println("\nAll configuration files are valid.")
		}
		return nil
	}

	if result.MetamodelError != nil {
		fmt.Println("\nSkipping entity checks (metamodel has errors)")
		return errors.NewExitError(1)
	}

	//nolint:contextcheck // openProject does not take ctx; matches rela-server bootstrap
	checkSvc, checkCloser, err := openProject(startDir, tenantOrg)
	if err != nil {
		return fmt.Errorf("failed to initialize project services: %w", err)
	}
	defer checkCloser.Close()
	bind, err := appbuild.IdentityBinder(checkSvc)
	if err != nil {
		return err
	}
	ctx = appbuild.BindOrWarn(ctx, bind)
	rows, err := appbuild.ServicesEntityRowPicker(checkSvc)
	if err != nil {
		return fmt.Errorf("initialize analysis service: %w", err)
	}
	checkAnalysis, err := analysis.New(analysis.Deps{
		Store:       checkSvc.Store(),
		Meta:        checkSvc.Meta(),
		Tracer:      checkSvc.Tracer(),
		LuaReadDeps: checkSvc.LuaReadDeps(),
		LuaCache:    checkSvc.ScriptEngine().LuaCache(),
		FS:          checkSvc.FS(),
		Paths:       checkSvc.Paths(),
		EntityRows:  rows,
	})
	if err != nil { // coverage-ignore: defensive: analysis.New only fails on nil deps; openProject on a valid
		// project always supplies them
		return fmt.Errorf("initialize analysis service: %w", err)
	}

	outcome, err := runValidationChecks(ctx, checkSvc, checkAnalysis, out, result.Metamodel, c.Check)
	if err != nil {
		return err
	}
	return finishValidate(outcome, hasErrors || outcome.hasErrors)
}

// validateMailRecipients checks the scheduled mail recipients against the
// project's data. In tenant mode without --tenant the data is not reachable,
// so the step is reported as skipped rather than run against any store; an
// unknown tenant is still an error.
func validateMailRecipients(ctx context.Context, root string) (failed bool, err error) {
	//nolint:contextcheck // openProject does not take ctx; matches the entity-check path
	mailSvc, mailCloser, err := openProject(root, tenantOrg)
	if noTenantToOpen(err) {
		// Printed even with -q: a skipped check must not read as a passed one.
		fmt.Printf("  - scheduled mail recipients: skipped (%v)\n", err)
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("validate scheduled mail recipients: %w", err)
	}
	defer mailCloser.Close()
	bind, err := appbuild.IdentityBinder(mailSvc)
	if err != nil {
		return false, err
	}
	validateErr := mailSvc.Scheduler().ValidateScheduledMailRecipients(appbuild.BindOrWarn(ctx, bind))
	if validateErr != nil {
		fmt.Printf("  ✗ scheduled mail recipients: %v\n", validateErr)
		return true, nil
	}
	if !quiet {
		fmt.Println("  ✓ scheduled mail recipients are valid")
	}
	return false, nil
}

// finishValidate maps the run's outcome onto the documented exit codes
// and prints the matching verdict.
//
// Incompleteness outranks violations: a run that could not read all its
// input cannot support any claim about the rules, including the claim
// that the violations it found are all of them.
func finishValidate(outcome checkOutcome, hasErrors bool) error {
	if outcome.incomplete() {
		reportIncompleteScan(outcome.scanErr, hasErrors)
		return errors.NewExitError(exitValidationPartial)
	}
	if hasErrors {
		if !quiet {
			fmt.Println("\nValidation failed.")
		}
		return errors.NewExitError(exitValidationFailed)
	}
	if !quiet {
		fmt.Println("\nAll validations passed.")
	}
	return nil
}

// reportIncompleteScan explains why the run is not a pass and names the
// files that could not be read, so the operator can fix them rather
// than re-run hoping for a different answer.
//
// This prints on stdout unconditionally — not gated on !quiet — because
// it is the reason for a non-zero exit, and a silent non-zero exit is
// the failure mode this pair of bugs is about in the other direction.
func reportIncompleteScan(scanErr error, hasErrors bool) {
	fmt.Println("\nValidation INCOMPLETE: some entities could not be read.")
	files := analysis.IncompleteScanFiles(scanErr)
	if len(files) > 0 {
		fmt.Println("\nFiles that could not be read:")
		for _, f := range files {
			fmt.Printf("  ✗ %s\n", f)
		}
	}
	// The full error text follows the file list: a backend that does not
	// name a path leaves the message as the only detail, and the yaml
	// error names the line even when the path was recovered.
	for line := range strings.SplitSeq(scanErr.Error(), "\n") {
		if line != "" {
			fmt.Printf("  %s\n", line)
		}
	}
	if hasErrors {
		fmt.Println("\nViolations were also found in the entities that could be read;" +
			" the list above is not necessarily complete.")
	}
	remedy := "Fix the errors above and re-run."
	if len(files) > 0 {
		remedy = "Fix the files above and re-run."
	}
	fmt.Println("\nRules were not evaluated over the whole project, so this run is not a pass. " + remedy)
}

// checkOutcome is what a set of entity checks concluded. The two fields
// are independent: a run can find violations, fail to read its input, or
// both, and the caller must be able to tell which.
type checkOutcome struct {
	// hasErrors reports that a check found a violation in the input it
	// managed to read.
	hasErrors bool
	// scanErr is non-nil when some input could not be read. Every check
	// contributes, so the operator sees all unreadable files at once
	// rather than one per re-run.
	scanErr error
}

// incomplete reports whether any check ran over input it could not
// fully read.
func (o checkOutcome) incomplete() bool { return o.scanErr != nil }

func runValidationChecks(
	ctx context.Context,
	checkSvc *appbuild.Services,
	checkAnalysis *analysis.Service,
	checkOut *output.Writer,
	meta metamodelAccessor,
	validateChecks []string,
) (checkOutcome, error) {
	checks, err := parseChecks(validateChecks, meta)
	if err != nil {
		return checkOutcome{}, err
	}
	opts := analysis.Options{}
	outcome := checkOutcome{}
	var scanErrs []error
	if checks.cardinality {
		found, scanErr, err := runCardinalityCheck(ctx, checkAnalysis, checkOut, opts)
		if err != nil {
			return checkOutcome{}, err
		}
		scanErrs = append(scanErrs, scanErr)
		if found {
			outcome.hasErrors = true
		}
	}
	if checks.properties {
		found, scanErr := runPropertiesCheck(ctx, checkSvc, checkOut, opts)
		scanErrs = append(scanErrs, scanErr)
		if found {
			outcome.hasErrors = true
		}
	}
	if checks.validations {
		found, scanErr := runValidationsCheck(ctx, checkAnalysis, checkOut, opts, checks.validationFilters)
		scanErrs = append(scanErrs, scanErr)
		if found {
			outcome.hasErrors = true
		}
	}
	outcome.scanErr = stderrors.Join(scanErrs...)
	return outcome, nil
}

// runCardinalityCheck runs cardinality validation. Returns true if
// violations were found; a store error aborts the check before any
// VIOLATION output is written (never report a fabricated violation —
// see the CheckCardinality error policy). The section header above the
// error return is the pre-existing plain-stdout banner every validate
// check prints on !quiet, including in JSON mode.
func runCardinalityCheck(
	ctx context.Context, checkAnalysis *analysis.Service, checkOut *output.Writer, opts analysis.Options,
) (found bool, scanErr, err error) {
	if !quiet {
		fmt.Println("\nChecking cardinality constraints...")
	}
	violations, err := checkAnalysis.CheckCardinality(ctx, opts)
	if err != nil {
		// An incomplete scan is reported to the caller, not returned as a
		// hard error: other checks still run, and the operator gets every
		// unreadable file in one pass.
		if analysis.IsIncompleteScan(err) {
			if !quiet && checkOut.Format != output.FormatJSON {
				checkOut.WriteError("Cardinality NOT checked: could not read all entities")
			}
			return false, err, nil
		}
		return false, nil, err
	}
	if len(violations) == 0 {
		if !quiet && checkOut.Format != output.FormatJSON {
			checkOut.WriteSuccess("All cardinality constraints satisfied")
		}
		return false, nil, nil
	}
	if checkOut.Format == output.FormatJSON {
		_ = checkOut.WriteAnalysisResult(output.AnalysisResult{
			Status:  "error",
			Message: fmt.Sprintf("Found %d cardinality violations", len(violations)),
			Count:   len(violations), Details: violations,
		})
	} else {
		for _, v := range violations {
			checkOut.WriteWarning("%s %s", v.EntityID, v.Message())
		}
	}
	return true, nil, nil
}

// runPropertiesCheck runs property validation. Returns whether errors
// were found, plus a non-nil scanErr when some entity could not be read
// — in which case "all properties are valid" is not a claim this check
// can make, whatever the entities it did read looked like.
func runPropertiesCheck(
	ctx context.Context, checkSvc *appbuild.Services, checkOut *output.Writer, opts analysis.Options,
) (bool, error) {
	if !quiet {
		fmt.Println("\nValidating entity properties...")
	}
	propErrors, scanErr := schema.ValidateEntityProperties(ctx, checkSvc.Store(), checkSvc.Meta())
	if scanErr != nil {
		scanErr = &analysis.IncompleteScanError{Op: "validate entity properties", Err: scanErr}
		if !quiet && checkOut.Format != output.FormatJSON {
			checkOut.WriteError("Entity properties NOT fully checked: could not read all entities")
		}
	}
	if opts.Scope != nil {
		filtered := propErrors[:0]
		for _, pe := range propErrors {
			if opts.Scope[pe.EntityID] {
				filtered = append(filtered, pe)
			}
		}
		propErrors = filtered
	}
	errorCount := 0
	for _, pe := range propErrors {
		errorCount += len(pe.Errors)
	}
	if errorCount == 0 {
		if !quiet && checkOut.Format != output.FormatJSON && scanErr == nil {
			checkOut.WriteSuccess("All entity properties are valid")
		}
		return false, scanErr
	}
	if checkOut.Format == output.FormatJSON {
		var results []output.PropertyValidationResult
		for _, ee := range propErrors {
			errStrings := make([]string, len(ee.Errors))
			for i, err := range ee.Errors {
				errStrings[i] = err.Message
			}
			results = append(results, output.PropertyValidationResult{
				EntityID: ee.EntityID, EntityType: ee.EntityType, Errors: errStrings,
			})
		}
		_ = checkOut.WriteAnalysisResult(output.AnalysisResult{
			Status:  "error",
			Message: fmt.Sprintf("Found %d property errors", errorCount),
			Count:   errorCount, Details: results,
		})
	} else {
		checkOut.WriteError("Found %d property errors across %d entities:", errorCount, len(propErrors))
		for _, ee := range propErrors {
			checkOut.WriteMessage("")
			checkOut.WriteMessage("  %s (%s):", ee.EntityID, ee.EntityType)
			for _, err := range ee.Errors {
				checkOut.WriteMessage("    - %s", err.Error())
			}
		}
	}
	return true, scanErr
}

// runValidationsCheck runs the custom Lua validation rules. Returns
// whether errors were found, plus a non-nil scanErr when the rules ran
// over an entity set the scan could not fully read — the exact case
// BUG-4KPN2M describes, where a rule reports a pass on an entity it
// never saw.
func runValidationsCheck(
	ctx context.Context,
	checkAnalysis *analysis.Service,
	checkOut *output.Writer,
	opts analysis.Options,
	filters []analysis.ValidationFilter,
) (bool, error) {
	if !quiet {
		fmt.Println("\nRunning custom validations...")
	}
	var result analysis.ValidationResult
	var scanErr error
	if len(filters) > 0 {
		result, scanErr = checkAnalysis.RunValidationsFiltered(ctx, opts, filters)
	} else {
		result, scanErr = checkAnalysis.RunValidations(ctx, opts)
	}
	if scanErr != nil && !quiet && checkOut.Format != output.FormatJSON {
		checkOut.WriteError("Validation rules NOT evaluated over all entities: could not read all input")
	}
	violations := result.Violations
	errorCount, warningCount := analysis.CountValidationsBySeverity(violations)
	if len(violations) == 0 && !result.HasErrors() {
		// Only claim a pass when the rules actually saw everything.
		if !quiet && checkOut.Format != output.FormatJSON && scanErr == nil {
			checkOut.WriteSuccess("All validation rules passed")
		}
		return false, scanErr
	}
	if checkOut.Format == output.FormatJSON {
		status := "warning"
		if errorCount > 0 || result.HasErrors() {
			status = "error"
		}
		message := fmt.Sprintf("Found %d errors, %d warnings", errorCount, warningCount)
		message += notRunSuffix(result)
		_ = checkOut.WriteAnalysisResult(output.AnalysisResult{
			Status: status, Message: message,
			Count: errorCount + warningCount, Details: violations, Errors: ruleErrorsJSON(result),
		})
	} else {
		if len(violations) > 0 {
			outputValidationViolations(checkOut, violations, errorCount, warningCount)
		}
		renderValidationErrorsTo(checkOut, result)
	}
	return errorCount > 0 || result.HasErrors(), scanErr
}

// notRunSuffix is the summary tail for rule failures and unread rows, counted
// apart: an unread row is one row, not a rule that did not run.
func notRunSuffix(result analysis.ValidationResult) string {
	var out string
	if n := len(result.ScriptErrors) + len(result.LoadErrors); n > 0 {
		out += fmt.Sprintf("; %d rules did not run", n)
	}
	if n := len(result.Unread); n > 0 {
		out += fmt.Sprintf("; %d rows not checked", n)
	}
	return out
}

// renderValidationErrorsTo lists the rules that did not run, and the rows a
// rule could not read (TKT-C9CCC13), after the violations.
func renderValidationErrorsTo(checkOut *output.Writer, result analysis.ValidationResult) {
	if len(result.ScriptErrors) > 0 {
		checkOut.WriteError("Validation script errors (%d):", len(result.ScriptErrors))
		for _, se := range result.ScriptErrors {
			checkOut.WriteMessage("%s", formatScriptError(se))
		}
	}
	if len(result.LoadErrors) > 0 {
		checkOut.WriteError("Validation load errors (%d):", len(result.LoadErrors))
		for _, le := range result.LoadErrors {
			checkOut.WriteMessage("  %s: %s", le.RuleName, le.Message)
		}
	}
	if len(result.Unread) > 0 {
		checkOut.WriteError("Rows not checked, content could not be read (%d):", len(result.Unread))
		for _, u := range result.Unread {
			checkOut.WriteMessage("  %s: %s", u.RuleName, entity.FormatStateRef(u.EntityID, entity.Face(u.Face)))
		}
	}
}

func outputValidationViolations(
	checkOut *output.Writer,
	violations []analysis.ValidationViolation,
	errorCount, warningCount int,
) {
	ruleViolations := make(map[string][]analysis.ValidationViolation)
	ruleDescriptions := make(map[string]string)
	ruleSeverities := make(map[string]string)
	// Description is the rule's own text, identical across every violation
	// of the rule, so taking it from the last one is well-defined. (It was
	// not while Lua violations carried their per-entity message here — the
	// heading then showed one arbitrary entity's message as if it were the
	// rule.)
	for _, v := range violations {
		ruleViolations[v.RuleName] = append(ruleViolations[v.RuleName], v)
		ruleDescriptions[v.RuleName] = v.Description
		ruleSeverities[v.RuleName] = v.Severity
	}
	ruleNames := make([]string, 0, len(ruleViolations))
	for ruleName := range ruleViolations {
		ruleNames = append(ruleNames, ruleName)
	}
	slices.Sort(ruleNames)
	for _, ruleName := range ruleNames {
		vs := ruleViolations[ruleName]
		if ruleSeverities[ruleName] == "error" {
			checkOut.WriteError("%s (%d):", ruleDescriptions[ruleName], len(vs))
		} else {
			checkOut.WriteWarning("%s (%d):", ruleDescriptions[ruleName], len(vs))
		}
		for _, v := range vs {
			checkOut.WriteMessage("%s", formatValidationViolationLine(v))
		}
	}
	if errorCount > 0 {
		checkOut.WriteError("Found %d errors, %d warnings", errorCount, warningCount)
	} else {
		checkOut.WriteWarning("Found %d warnings", warningCount)
	}
}

type parsedChecks struct {
	cardinality       bool
	properties        bool
	validations       bool
	validationFilters []analysis.ValidationFilter
}

func parseChecks(checks []string, meta metamodelAccessor) (*parsedChecks, error) {
	result := &parsedChecks{}
	for _, check := range checks {
		switch {
		case check == checkAll:
			result.cardinality = true
			result.properties = true
			result.validations = true
		case check == checkCardinality:
			result.cardinality = true
		case check == checkProperties:
			result.properties = true
		case check == checkValidations:
			result.validations = true
		case strings.HasPrefix(check, checkValidations+":"):
			result.validations = true
			filterStr := strings.TrimPrefix(check, checkValidations+":")
			if filterStr == "" {
				return nil, fmt.Errorf("empty validation filter in --check %s", check)
			}
			filter, err := parseValidationFilter(filterStr, meta)
			if err != nil {
				return nil, err
			}
			result.validationFilters = append(result.validationFilters, filter)
		default:
			return nil, fmt.Errorf("unknown check type: %s (valid: cardinality, properties, validations, all)", check)
		}
	}
	return result, nil
}

func parseValidationFilter(filterStr string, meta metamodelAccessor) (analysis.ValidationFilter, error) {
	if after, ok := strings.CutPrefix(filterStr, "@"); ok {
		entityType := after
		if entityType == "" {
			return analysis.ValidationFilter{}, stderrors.New("empty entity type in validation filter")
		}
		if !meta.HasEntityType(entityType) {
			return analysis.ValidationFilter{}, fmt.Errorf("unknown entity type in validation filter: %s", entityType)
		}
		return analysis.ValidationFilter{EntityType: entityType}, nil
	}
	if !meta.HasValidationRule(filterStr) {
		return analysis.ValidationFilter{}, fmt.Errorf("unknown validation rule: %s", filterStr)
	}
	return analysis.ValidationFilter{RuleName: filterStr}, nil
}

// realtimeFile is the realtime configuration's file name.
const realtimeFile = "realtime.yaml"

// reportRealtimeValidation loads realtime.yaml whenever the project has
// one, compiled against the schema the earlier check loaded and acl.yaml,
// as boot and Configure's write check do: that includes the session
// run_as grant check. It then checks data-entry.yaml's `channels:`
// section, kanban `busy:` card fields and list `busy:` columns against it,
// when one exists and data-entry.yaml is valid. It builds no store or
// index. A realtime.yaml or acl.yaml that does not load is a ✗ line, so
// the checks after this one still run. It needs a schema that loaded. It
// returns hasErrors, set when a check failed.
func reportRealtimeValidation(ctx context.Context, result *projectsetup.ValidateResult, hasErrors bool) bool {
	if result.Metamodel == nil {
		return hasErrors
	}
	root := result.ProjectRoot
	var channelsData []byte
	if result.DataEntryValid {
		// #nosec G703 -- path is <discovered project root>/data-entry.yaml,
		// which the data-entry check above has already read.
		data, err := os.ReadFile(filepath.Join(root, dataentryconfig.ConfigFile))
		// An unreadable file was already reported by the data-entry check.
		if err == nil && projectsetup.HasRealtimePresentation(data) {
			channelsData = data
		}
	}
	// #nosec G703 -- path is <discovered project root>/realtime.yaml.
	if _, err := os.Stat(filepath.Join(root, realtimeFile)); err != nil && channelsData == nil {
		return hasErrors
	}
	if !quiet {
		fmt.Printf("Validating %s...\n", realtimeFile)
	}
	policy, err := acl.LoadPolicy(filepath.Join(root, "acl.yaml"))
	if err != nil && !stderrors.Is(err, fs.ErrNotExist) {
		fmt.Printf("  ✗ %s: acl.yaml: %v\n", realtimeFile, err)
		return true
	}
	// Expand abstract type names to their variants, as the server does.
	// The acl.yaml check reports any error. Expansion runs before any check
	// that can fail, so the policy is expanded even when one does.
	if policy != nil && result.Metamodel != nil {
		_ = appbuild.ValidateACLPolicy(policy, result.Metamodel)
	}
	loader := config.NewFSLoader(storage.NewSafeFS(storage.NewOsFS()), root)
	rt, err := appbuild.LoadRealtime(ctx, loader, result.Metamodel, policy)
	if err != nil {
		fmt.Printf("  ✗ %v\n", err)
		return true
	}
	for _, w := range rt.Warnings() {
		fmt.Printf("  ⚠ %s: %s: %s\n", realtimeFile, w.Key, w.Reason)
	}
	if rt != nil && !quiet {
		fmt.Printf("  ✓ %s is valid\n", realtimeFile)
	}
	if channelsData == nil {
		return hasErrors
	}
	errs, warnings := projectsetup.CheckChannels(channelsData, appbuild.RealtimeChannelSchema(rt))
	for _, w := range warnings {
		fmt.Printf("  ⚠ %s\n", w)
	}
	for _, e := range errs {
		fmt.Printf("  ✗ %s: %s\n", dataentryconfig.ConfigFile, e)
	}
	if len(errs) == 0 && !quiet {
		fmt.Println("  ✓ channels presentation matches realtime.yaml")
	}
	return hasErrors || len(errs) > 0
}

func reportDataEntryValidation(result *projectsetup.ValidateResult, hasErrors bool) bool {
	if result.DataEntrySkipped {
		if quiet {
			return hasErrors
		}
		if result.MetamodelError != nil {
			fmt.Println("  ⚠ Skipping data-entry validation (metamodel has errors)")
		} else {
			fmt.Printf("Skipping %s (file not found)\n", dataentryconfig.ConfigFile)
		}
		return hasErrors
	}
	if !quiet {
		fmt.Printf("Validating %s...\n", dataentryconfig.ConfigFile)
	}
	if result.DataEntryError != nil {
		fmt.Printf("  ✗ %v\n", result.DataEntryError)
		return true
	}
	if !quiet {
		fmt.Printf("  ✓ %s is valid\n", dataentryconfig.ConfigFile)
	}
	return hasErrors
}
