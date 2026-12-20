---
id: BUG-AVHQA6
type: bug
title: CLI rename runs without a principal
description: An ID rename can lose the CLI audit identity.
priority: low
effort: s
why1: The command created a fresh background context.
why2: Rename did not receive the context Kong binds.
why3: The command only requested write services.
why4: The manager reads the actor from its caller context.
why5: Existing CLI attribution tests exercised creation but not rename.
prevention: Test a manual ID rename with an asserted job identity through the CLI.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

`rela rename` passes `context.Background()` (internal/cli/rename.go:194), so the
write carries no principal. The policy ACL treats it as unstamped and the audit
log has no author.

## Fix

Use the command context with the CLI principal, as the other CLI write commands
do.

Found during TKT-NXRFDU.
