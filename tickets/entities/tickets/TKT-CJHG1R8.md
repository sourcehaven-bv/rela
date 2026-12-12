---
id: TKT-CJHG1R8
type: ticket
title: Per-transform read-only project paths in the sandbox
kind: enhancement
priority: medium
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

A transform such as pandoc markdown-to-PDF runs in the cmdexec sandbox. It
cannot read project files such as a LaTeX header, a pandoc template, a Lua
filter, a reference docx or a logo. Today the workarounds are LaTeX inlined in
`schema.yaml` or `sh -c` writing files into the work dir. The operator read
paths cannot help: `CheckProjectNotExposed` refuses any path in the project, and
they apply to every transform.

Add a per-transform list of project-relative paths that the command may read:

```yaml
transforms:
  pdf:
    sandbox:
      read: [templates/pdf/]
    command: [pandoc, -H, "{project}/templates/pdf/header.tex", -o, "{out}", "{in}"]
```

## Design (option A: mount)

- `cmdexec.RunSpec.ReadOnly` carries per-run absolute paths. Linux binds each
read-only at its own path. macOS needs nothing new: reads are not confined there
and writes outside the work dir are denied.
- `{project}` is replaced by the project root, also inside an argument
(`--lua-filter={project}/x.lua`).
- Load time and run time: each entry is relative and clean, has no `..` and no
segment starting with `.`, is not the project root, and does not overlap a data
location (entities, relations, attachments, records, the database). The
symlink-resolved path must stay inside the project.
- A file served only from the database (packaged sqlite projects) has no path
and is out of scope.

## Threat model

Anyone who can write an entity body can make the converter embed any readable
file in an export (`\input{...}`). A mounted path is therefore readable by every
entity writer. Config is not secret; data and `.rela/` are. The checks keep data
and dot-directories out of the list. Only the operator (server) or the user
(desktop) can write the project directory, so a symlink swap between check and
bind is not a threat; the checks guard against mistakes.

## Acceptance

- A transform reads a listed project file.
- A read of a project file outside the list fails (Linux).
- A write to a listed file fails (Linux and macOS).
- Load rejects `..`, absolute paths, dot segments, data dirs and the root.
- `docs/transforms.md` documents the field.
