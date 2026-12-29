package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

type PackageCmd struct {
	New     PackageNewCmd     `cmd:"" help:"Create a versioned schema package in a new directory."`
	Inspect PackageInspectCmd `cmd:"" help:"Validate a standalone schema package and show its qualified names."`
}
type PackageNewCmd struct {
	Name      string `arg:"" help:"Package namespace."`
	Directory string `arg:"" help:"New directory."`
}
type PackageInspectCmd struct {
	Directory string `arg:"" help:"Package directory."`
}

func (c *PackageNewCmd) Run() error {
	return projectsetup.NewPackage(c.Directory, c.Name)
}
func (c *PackageInspectCmd) Run(ctx context.Context) error {
	info, err := projectsetup.InspectPackage(ctx, c.Directory)
	if err != nil {
		return errors.New(printable(err.Error()))
	}
	if out.Format == output.FormatJSON {
		data, marshalErr := json.MarshalIndent(info, "", "  ")
		if marshalErr != nil {
			return marshalErr
		}
		return writeJSONLine(data)
	}
	out.WriteMessage("%s %s", info.Package, info.Version)
	out.WriteMessage("Entities: %s", printable(strings.Join(info.Entities, ", ")))
	out.WriteMessage("Relations: %s", printable(strings.Join(info.Relations, ", ")))
	out.WriteMessage("Types: %s", printable(strings.Join(info.Types, ", ")))
	return nil
}
