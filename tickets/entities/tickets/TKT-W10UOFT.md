---
id: TKT-W10UOFT
type: ticket
title: Correct the CheckProjectNotExposed godoc on which secrets files it checks
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The godoc of `CheckProjectNotExposed` says the check refuses when the project's
"active secrets file" lies under a readable path. The code checks every file
that `secrets.ProjectFiles` returns: `.rela/secrets.yaml` and the systemd
credential, including a `secrets.yaml` left behind after a move to a credential
(GitHub issue 388). The godoc now says "a secrets file of the project".

## Acceptance criteria

1. The `CheckProjectNotExposed` godoc names both files and does not say "active".
2. No other Go comment or doc under `docs-project/` or `docs/` has the wording.
