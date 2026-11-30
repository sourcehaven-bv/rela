-- generate-docs.lua
-- Generate documentation from rela entities, replacing mdcomp templates.
-- Usage: cd docs-project && rela script ../scripts/generate-docs.lua --output-dir=../docs
--
-- This script generates:
-- - *.md from guide entities
-- - tutorials/*.md from tutorial entities
-- - scenarios/*.md from scenario entities
--
-- For README.md, run with --output-dir=.. and pass "readme" as first argument:
--   rela script generate-docs.lua --output-dir=.. readme

-- Directory under docs-project/entities/ that holds each type's files.
local entity_dirs = { guide = "guides", tutorial = "tutorials", scenario = "scenarios" }

-- Generate a single doc page (guide, tutorial, or scenario). The header names
-- the source file; site/hooks.py reads it to build the "Edit this page" link.
local function generate_doc_page(entity, output_path)
    local title = entity:prop("title", entity.id)
    local content = entity.content or ""
    local dir = entity_dirs[entity.type] or error("no entity directory for type " .. entity.type .. " (" .. entity.id .. ")")
    local source = "docs-project/entities/" .. dir .. "/" .. entity.id .. ".md"

    local doc = "<!-- This file is auto-generated from " .. source .. ". Do not edit directly. -->\n\n"
    doc = doc .. "# " .. title .. "\n\n"
    doc = doc .. content

    rela.write_file(output_path, doc, {ensure_newline = true})
end

-- Generate doc pages for an entity type
-- path_prefix: prepended to output path (e.g., "tutorials/" or "" for root)
local function generate_entity_type(entity_type, path_prefix)
    local entities = rela.list_entities(entity_type)

    for _, entity in ipairs(entities) do
        local slug = entity:strip_prefix()
        local output_path = path_prefix .. slug .. ".md"
        generate_doc_page(entity, output_path)
    end

    return #entities
end

-- Generate README.md with dynamic entity lists
local function generate_readme(output_path)
    local guides = rela.sort_entities(rela.list_entities("guide"), "order")
    local tutorials = rela.sort_entities(rela.list_entities("tutorial"), "id")
    local scenarios = rela.sort_entities(rela.list_entities("scenario"), "id")

    local readme = [[<!-- This file is auto-generated from docs-project/entities/. Do not edit directly. -->

# Rela

A schema-driven backend for typed data. Write one YAML schema and get typed entities and
relations, a REST API, a web app, a CLI and an MCP server. Access control, validation,
workflows and history are built in. Data starts as plain markdown files in git, and the
same project runs on SQLite or PostgreSQL when you need more.

Website and documentation: <https://sourcehaven-bv.github.io/rela/>

Anything with typed records and typed links fits: task and project trackers, content
and knowledge bases, CRMs, inventories, internal tools and documentation. rela handles
ID generation, two-way links, validation, access control, analysis and export.

## Quick Start

```bash
# Create a project
rela init

# Describe your data in schema.yaml (see docs/getting-started.md), then:
rela create project -P name="Website relaunch"
rela create task -P title="Build the landing page"
rela link TASK-001 belongs-to PROJ-001

# Look at it
rela show TASK-001
rela trace path TASK-001 PROJ-001

# Work with a project in a different directory
rela --project=/path/to/project list
export RELA_PROJECT=/path/to/project && rela list
```

## Features

- **Typed graph model** - Entity types, properties, enums and typed relations, checked on every write
- **REST API and web app** - Forms, lists, boards and documents configured in YAML
- **Access control and audit** - Roles, row and field-level visibility, and an audit log of every write
- **Workflows and automation** - Flows, triggers, scheduled tasks, webhooks, mail and Lua scripts
- **MCP Server** - Give AI assistants typed, validated access via the Model Context Protocol
- **Analysis and export** - Find orphans and gaps, trace paths, export views and graphs
- **Storage choice** - Markdown files in git, SQLite or PostgreSQL

## Installation

```bash
go install github.com/Sourcehaven-BV/rela/cmd/rela@latest
```

Or build from source:

```bash
git clone https://github.com/Sourcehaven-BV/rela.git
cd rela
go build -o rela ./cmd/rela
```

## Documentation

]]

    -- Add guide table
    readme = readme .. rela.md.entity_table(guides, {
        {"Document", function(e)
            return rela.md.link(e:prop("title", e.id), "docs/" .. e:strip_prefix() .. ".md")
        end},
        {"Description", "summary"}
    })

    readme = readme .. [[

### Tutorials

]]

    -- Add tutorial table
    readme = readme .. rela.md.entity_table(tutorials, {
        {"Tutorial", function(e)
            return rela.md.link(e:prop("title", e.id), "docs/tutorials/" .. e:strip_prefix() .. ".md")
        end},
        {"Description", "summary"}
    })

    readme = readme .. [[

### Scenarios

]]

    -- Add scenario table
    readme = readme .. rela.md.entity_table(scenarios, {
        {"Scenario", function(e)
            return rela.md.link(e:prop("title", e.id), "docs/scenarios/" .. e:strip_prefix() .. ".md")
        end},
        {"Description", "summary"}
    })

    readme = readme .. [[

### Examples

| Example | Description |
| -------- | -------- |
| [Ticket tracker — operator handbook](docs/examples/ticket-tracker-manual.md) | A generated operator handbook for the demo ticket tracker, built by `rela-docs` — field tables, a mermaid lifecycle, a role matrix, and an annotated screenshot, all derived from the project's schema so they can't drift. |

## Project Structure

After running `rela init`:

```text
your-project/
├── schema.yaml          # Entity types and relations config
├── entities/            # Markdown entity files (by type)
│   ├── projects/
│   ├── tasks/
│   └── ...
├── relations/           # Markdown relation files
├── templates/           # Optional: templates for new entities/relations
│   ├── entities/        # One template per entity type
│   └── relations/       # One template per relation type
└── .rela/               # Cache (gitignored)
```

## License

AGPL-3.0 - See [LICENSE](LICENSE) for details.
]]

    rela.write_file(output_path, readme, {ensure_newline = true})
end

-- Main execution
-- Files are written relative to --output-dir (defaults to {project}/output)
local mode = rela.args[1] or "docs"

if mode == "readme" then
    -- Generate only README.md (use --output-dir=.. to write to project root)
    generate_readme("README.md")
    rela.output({ readme = true })
else
    -- Generate docs (use --output-dir=../docs)
    rela.output({
        guides = generate_entity_type("guide", ""),
        tutorials = generate_entity_type("tutorial", "tutorials/"),
        scenarios = generate_entity_type("scenario", "scenarios/")
    })
end
