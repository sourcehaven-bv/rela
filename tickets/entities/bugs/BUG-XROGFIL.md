---
id: BUG-XROGFIL
type: bug
title: Restore file watching in the extracted local backend
description: Follow-up to BUG-FODX82 after the desktop split. The shared local backend now owns starting and stopping the file watcher and event bridge.
priority: medium
effort: s
status: backlog
---

## Reproduction

Open a local project and edit its files outside the app. Updates are missing
until reload.

## Fix

Start watching with the local backend workers and stop watching before closing
services. The package builds. Runtime verification remains outstanding.
