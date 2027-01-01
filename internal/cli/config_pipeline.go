package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/configpipe"
	"github.com/Sourcehaven-BV/rela/internal/configtree"
	"github.com/Sourcehaven-BV/rela/internal/output"
)

// ConfigCmd shows how the project's configuration is built from its steps
// (FEAT-39K5JBN). Every subcommand only reads.
type ConfigCmd struct {
	References ConfigReferencesCmd `cmd:"" help:"Trace direct configuration references to a property."`
	Impact     ConfigImpactCmd     `cmd:"" help:"Show configuration dependencies for each property of a type."`
	Unused     ConfigUnusedCmd     `cmd:"" help:"List properties with no known references in the inspected configuration."`
	Steps      ConfigStepsCmd      `cmd:"" help:"List the steps that build the configuration, with what each changed."`
	Diff       ConfigDiffCmd       `cmd:"" help:"List the changes one step made, classified editable, locked or protective."`
	Blame      ConfigBlameCmd      `cmd:"" help:"List the steps that wrote a path, in order. Path: <file>:<path> or a bare path."`
}

// ConfigStepsCmd is `rela config steps`.
type ConfigStepsCmd struct{}

// ConfigDiffCmd is `rela config diff <step>`.
type ConfigDiffCmd struct {
	Ref   string `help:"Compare host configuration with this Git revision and report schema compatibility."`
	Step  string `arg:"" help:"Step name, as 'rela config steps' lists it."`
	File  string `help:"Only changes in this file (e.g. app.yaml)."`
	Class string `help:"Only changes of this class." enum:",editable,locked,protective" default:""`
}

// ConfigBlameCmd is `rela config blame <path>`.
type ConfigBlameCmd struct {
	Path string `arg:"" help:"A config path, e.g. app.yaml:navigation.0.label or entities.ticket."`
}

func runConfigPipeline(ctx context.Context, svc *readServices) (*configpipe.Result, error) {
	host, err := configpipe.NewHostStep(svc.Config)
	if err != nil {
		return nil, err
	}
	return configpipe.Run(ctx, []configpipe.Step{host})
}

// stepSummary is one row of `rela config steps`.
type stepSummary struct {
	Name     string                   `json:"name"`
	Trust    configpipe.Trust         `json:"trust"`
	Kinds    map[configtree.Kind]int  `json:"kinds"`
	Classes  map[configtree.Class]int `json:"classes"`
	Problems []string                 `json:"problems,omitempty"`
}

func summarizeStep(s configpipe.StepResult) stepSummary {
	sum := stepSummary{
		Name: s.Name, Trust: s.Trust, Problems: s.Problems,
		Kinds: map[configtree.Kind]int{}, Classes: map[configtree.Class]int{},
	}
	for _, c := range s.Changes {
		sum.Kinds[c.Kind]++
		sum.Classes[c.Class]++
	}
	return sum
}

// Run executes `rela config steps`.
func (c *ConfigStepsCmd) Run(ctx context.Context, svc *readServices) error {
	res, err := runConfigPipeline(ctx, svc)
	if err != nil {
		return err
	}
	rows := make([]stepSummary, len(res.Steps))
	for i, s := range res.Steps {
		rows[i] = summarizeStep(s)
	}
	if out.Format == output.FormatJSON {
		return writeConfigJSON(rows)
	}
	for _, r := range rows {
		out.WriteMessage("%-20s %-8s +%d ~%d -%d %s  editable %d, locked %d, protective %d",
			r.Name, r.Trust, r.Kinds[configtree.Added], r.Kinds[configtree.Changed], r.Kinds[configtree.Removed],
			reorderNote(r.Kinds[configtree.Reordered]),
			r.Classes[configtree.Editable], r.Classes[configtree.Locked], r.Classes[configtree.Protective])
		for _, p := range r.Problems {
			out.WriteWarning("  %s", p)
		}
	}
	return nil
}

func reorderNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("↕%d", n)
}

// Run executes `rela config diff`.
func (c *ConfigDiffCmd) Run(ctx context.Context, svc *readServices) error {
	res, err := runConfigPipeline(ctx, svc)
	if err != nil {
		return err
	}
	step, ok := res.Step(c.Step)
	if !ok {
		return fmt.Errorf("no step %q; steps: %s", c.Step, strings.Join(res.StepNames(), ", "))
	}
	if c.Ref != "" {
		if c.Step != configpipe.HostStepName {
			return errors.New("--ref requires the host step")
		}
		return c.revisionDiff(ctx, svc, res.Files)
	}
	changes := c.filterChanges(step.Changes)
	if out.Format == output.FormatJSON {
		return writeConfigJSON(changes)
	}
	writeConfigChanges(changes)
	for _, p := range step.Problems {
		out.WriteWarning("%s", p)
	}
	return nil
}

func (c *ConfigDiffCmd) filterChanges(all []configtree.Change) []configtree.Change {
	var changes []configtree.Change
	for _, ch := range all {
		if (c.File == "" || string(ch.File) == c.File) && (c.Class == "" || string(ch.Class) == c.Class) {
			changes = append(changes, ch)
		}
	}
	return changes
}

func writeConfigChanges(changes []configtree.Change) {
	for _, ch := range changes {
		out.WriteMessage("%-10s %-9s %s:%s", ch.Class, ch.Kind, ch.File, ch.Ref)
	}
}

// Run executes `rela config blame`.
func (c *ConfigBlameCmd) Run(ctx context.Context, svc *readServices) error {
	res, err := runConfigPipeline(ctx, svc)
	if err != nil {
		return err
	}
	writes := res.Blame(c.Path)
	if out.Format == output.FormatJSON {
		return writeConfigJSON(writes)
	}
	if len(writes) == 0 {
		out.WriteMessage("No step wrote %s.", c.Path)
		return nil
	}
	for _, w := range writes {
		out.WriteMessage("%-20s %-10s %-9s %s:%s", w.Step, w.Change.Class, w.Change.Kind,
			w.Change.File, w.Change.Ref)
	}
	return nil
}

func writeConfigJSON(v any) error {
	enc := json.NewEncoder(out.Out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
