package cli

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/output"
)

type PlaygroundCmd struct {
	Template string `enum:"tasks,crm,inventory,knowledge-base,isms,blank" default:"tasks" help:"Starter project to populate."`
}

type playgroundResult struct {
	Root    string   `json:"root"`
	Records []string `json:"records"`
}

func (c *PlaygroundCmd) Run(ctx context.Context) error {
	result, err := createPlayground(ctx, c.Template)
	if err != nil {
		return err
	}
	if out.Format == output.FormatJSON {
		return writeConfigJSON(result)
	}
	out.WriteSuccess("Created a temporary %s project in %s", c.Template, result.Root)
	out.WriteMessage("From that directory, try rela --project=. show %s", result.Records[0])
	out.WriteMessage("Remove the temporary directory when you are finished.")
	return nil
}
