package cli

import (
	"os"

	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

// InitCmd initializes a new rela project.
type InitCmd struct {
	Template string `enum:"architecture,tasks,crm,inventory,knowledge-base,isms,blank" default:"architecture"`
}

// Run executes `rela init`.
func (c *InitCmd) Run() error {
	targetDir := projectPath
	if targetDir == "" {
		targetDir = os.Getenv("RELA_PROJECT")
	}

	result, err := projectsetup.InitializeStarter(targetDir, c.Template)
	if err != nil {
		return err
	}

	out.WriteSuccess("Initialized rela project in %s", result.Root)
	out.WriteMessage("  Created schema.yaml")
	out.WriteMessage("  Created entities/ directory")
	out.WriteMessage("  Created relations/ directory")
	out.WriteMessage("  Created .rela/ directory (gitignored)")
	out.WriteMessage("")
	out.WriteMessage("Next steps:")
	out.WriteMessage("  rela doctor")
	if c.Template != "" && c.Template != "architecture" {
		out.WriteMessage("  rela test --require-tests tests/starter.test.lua")
		out.WriteMessage("  See START_HERE.md for examples and app.yaml for forms and lists")
	}
	switch c.Template {
	case "blank":
		out.WriteMessage("  Customize the item type in schema.yaml")
	case "architecture", "":
		out.WriteMessage("  rela create requirement -P title=Example")
	default:
		kind := map[string]string{
			"tasks": "task", "crm": "contact", "inventory": "asset",
			"knowledge-base": "article", "isms": "risk",
		}[c.Template]
		out.WriteMessage("  rela create %s -P title=Example", kind)
		out.WriteMessage("  rela list %s", kind)
	}

	return nil
}
